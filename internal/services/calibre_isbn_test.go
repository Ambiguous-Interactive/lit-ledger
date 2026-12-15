package services_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

func TestCalibreSyncPreservesISBNForEnrichmentServiceDBContract(t *testing.T) {
	t.Parallel()
	const (
		novelISBN = "9780312932084"
		otherISBN = "9780156030083"
	)
	for _, tc := range []struct {
		name, curated, replacementUUID, catalogDate, want                         string
		isbns                                                                     []string
		alreadyMapped, legacy, historical, replaceFile, failOnce, missingOriginal bool
		partialFormats, emptyWrite, orphanFormat                                  bool
	}{
		{name: "new import", isbns: []string{novelISBN}, want: novelISBN},
		{name: "ISBN sync ignores orphan format rows", orphanFormat: true, isbns: []string{novelISBN}, want: novelISBN},
		{name: "partial format evidence cannot join a short work", partialFormats: true, isbns: []string{novelISBN}, want: novelISBN},
		{name: "empty ISBN observation", alreadyMapped: true, emptyWrite: true},
		{name: "mapped import with equivalent forms", alreadyMapped: true, isbns: []string{"0-312-93208-1", novelISBN}, want: novelISBN},
		{name: "mapped legacy row", alreadyMapped: true, legacy: true, isbns: []string{novelISBN}, want: novelISBN},
		{name: "reused UUID-less row with new bytes", alreadyMapped: true, legacy: true, replaceFile: true, isbns: []string{novelISBN}},
		{name: "UUID-less row originally had no readable files", alreadyMapped: true, legacy: true, missingOriginal: true, isbns: []string{novelISBN}},
		{name: "new UUID-less import retries a failed ISBN write", legacy: true, failOnce: true, isbns: []string{novelISBN}, want: novelISBN},
		{name: "historical mapped UUID", alreadyMapped: true, historical: true, isbns: []string{novelISBN}, want: novelISBN},
		{name: "historical mapping with conflicting catalog year", alreadyMapped: true, historical: true, catalogDate: "1977-08-01", isbns: []string{novelISBN}},
		{name: "existing curated ISBN", alreadyMapped: true, isbns: []string{novelISBN}, curated: otherISBN, want: otherISBN},
		{name: "conflicting source ISBNs", isbns: []string{novelISBN, otherISBN}},
		{name: "invalid source ISBN", isbns: []string{"9780312932085"}},
		{name: "reused Calibre source ID", alreadyMapped: true, replacementUUID: "replacement-novel", isbns: []string{novelISBN}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			services.RunServiceDBContractForTest(t, "calibre-isbn", func(t *testing.T, database *db.DB) {
				ctx := t.Context()
				service := newSyncService(t, database)
				root, source := seedCalibreISBNWorks(t, ctx, !tc.legacy)
				if tc.orphanFormat {
					if _, err := source.ExecContext(ctx, `INSERT INTO data (book, format, name, uncompressed_size)
						VALUES (999, 'EPUB', 'orphan', 'not-a-number')`); err != nil {
						t.Fatal(err)
					}
				}
				if tc.partialFormats {
					if _, err := source.ExecContext(ctx, `UPDATE books SET pubdate = NULL WHERE id = 1;
						INSERT INTO data (book, format, name, uncompressed_size) VALUES (2, 'AZW3', 'missing', 0)`); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(root, "novel", "book.epub"), []byte("short story"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				library, err := service.AddLibrary(ctx, "Works", root)
				if err != nil {
					t.Fatal(err)
				}
				mappings := db.NewCalibreRepository(database)
				books := db.NewBookRepository(database)
				metadataRepo := db.NewMetadataRepository(database)
				lookupMapping := func(id int64) *models.CalibreBookMapping {
					t.Helper()
					mapping, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, id)
					if err != nil {
						t.Fatal(err)
					}
					return mapping
				}
				var original *models.CalibreBookMapping
				if tc.alreadyMapped {
					novelPath := filepath.Join(root, "novel", "book.epub")
					if tc.missingOriginal {
						if err := os.Rename(novelPath, novelPath+".held"); err != nil {
							t.Fatal(err)
						}
					}
					if _, err := service.Sync(ctx, library.ID); err != nil {
						t.Fatal(err)
					}
					original = lookupMapping(2)
					if tc.emptyWrite {
						sourceRoot, err := db.NormalizeCalibreSourceRoot(root)
						if err != nil {
							t.Fatal(err)
						}
						added, err := mappings.FillMappedISBN(ctx, original.ID, db.CalibreISBNObservation{
							Root: root, UUID: original.SourceBookUUID, CatalogDate: "1985-01-15",
							SourceKey: db.CalibreSourceKey(sourceRoot, 2, original.SourceBookUUID),
						})
						if err != nil || added {
							t.Fatalf("empty ISBN inserted = %v, err = %v", added, err)
						}
					}
					if tc.missingOriginal {
						if err := os.Rename(novelPath+".held", novelPath); err != nil {
							t.Fatal(err)
						}
					}
					if tc.historical {
						if _, err := database.Writer().ExecContext(ctx, database.Dialect().RewritePlaceholders("DELETE FROM calibre_source_keys WHERE book_id = ?"), original.BookID); err != nil {
							t.Fatal(err)
						}
					}
					if tc.catalogDate != "" {
						if _, err := database.Writer().ExecContext(ctx, database.Dialect().RewritePlaceholders("UPDATE books SET publication_date = ? WHERE id = ?"), tc.catalogDate, original.BookID); err != nil {
							t.Fatal(err)
						}
					}
					if tc.curated != "" {
						if _, err := metadataRepo.CreateIdentifier(ctx, &models.Identifier{BookID: original.BookID, Type: "isbn13", Value: tc.curated}); err != nil {
							t.Fatal(err)
						}
					}
				}
				if tc.replacementUUID != "" {
					if _, err := source.ExecContext(ctx, "UPDATE books SET uuid = ? WHERE id = 2", tc.replacementUUID); err != nil {
						t.Fatal(err)
					}
					if _, err := source.ExecContext(ctx, "UPDATE data SET uncompressed_size = 'not-a-number' WHERE book = 2"); err != nil {
						t.Fatal(err)
					}
				}
				if tc.replaceFile {
					if err := os.WriteFile(filepath.Join(root, "novel", "book.epub"), []byte("different work at the same Calibre coordinates"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				for _, isbn := range tc.isbns {
					if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', ?)", isbn); err != nil {
						t.Fatal(err)
					}
				}
				if tc.failOnce {
					rejectWrite, allowWrite := `CREATE TRIGGER reject_calibre_isbn
					BEFORE INSERT ON identifiers BEGIN SELECT RAISE(ABORT, 'reject_calibre_isbn'); END`, `DROP TRIGGER reject_calibre_isbn`
					if database.Dialect().Name() == dialect.NamePostgres {
						rejectWrite = `ALTER TABLE identifiers ADD CONSTRAINT reject_calibre_isbn CHECK (false)`
						allowWrite = `ALTER TABLE identifiers DROP CONSTRAINT reject_calibre_isbn`
					}
					if _, err := database.Writer().ExecContext(ctx, rejectWrite); err != nil {
						t.Fatal(err)
					}
					if _, err := service.Sync(ctx, library.ID); err == nil || !strings.Contains(err.Error(), "reject_calibre_isbn") {
						t.Fatalf("sync error = %v, want identifier write failure", err)
					}
					if _, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 2); !errors.Is(err, db.ErrNotFound) {
						t.Fatalf("failed import left an ISBN-less mapping, lookup err = %v", err)
					}
					if _, err := database.Writer().ExecContext(ctx, allowWrite); err != nil {
						t.Fatal(err)
					}
				}
				for syncNumber := range 2 {
					log, err := service.Sync(ctx, library.ID)
					if err != nil {
						t.Fatal(err)
					}
					if tc.alreadyMapped && tc.want != "" && tc.curated == "" {
						wantUpdates := 1 - syncNumber
						if log.BooksUpdated != wantUpdates {
							t.Fatalf("sync %d counted %d catalog updates, want %d", syncNumber+1, log.BooksUpdated, wantUpdates)
						}
					}
					if count, err := books.CountTotal(ctx); err != nil || count != 2 {
						t.Fatalf("catalog book count = %d, err = %v, want 2", count, err)
					}
					novel, short := lookupMapping(2), lookupMapping(1)
					if tc.partialFormats {
						rows, err := mappings.ListPresenceForLastCompletedSync(ctx, library.ID)
						if err != nil {
							t.Fatal(err)
						}
						index := slices.IndexFunc(rows, func(row models.CalibreBookPresence) bool {
							return row.CalibreBookID == 2
						})
						if index < 0 || rows[index].FileHash != nil {
							t.Fatalf("partial source presence = %+v, want the listed source with no matching hash", rows)
						}
					}
					if novel.BookID == short.BookID {
						t.Fatal("novel and short story share a catalog book")
					}
					if original == nil {
						original = novel
					}
					if novel.ID != original.ID || novel.BookID != original.BookID {
						t.Fatalf("novel mapping changed from %+v to %+v", original, novel)
					}
					shortIDs, err := metadataRepo.GetIdentifiersByBookID(ctx, short.BookID)
					if err != nil || len(shortIDs) != 0 {
						t.Fatalf("short story identifiers = %+v, err = %v", shortIDs, err)
					}
					novelIDs, err := metadataRepo.GetIdentifiersByBookID(ctx, novel.BookID)
					if err != nil {
						t.Fatal(err)
					}
					if tc.want == "" {
						if len(novelIDs) != 0 {
							t.Fatalf("novel identifiers = %+v, want none", novelIDs)
						}
					} else if len(novelIDs) != 1 || novelIDs[0].Type != "isbn13" || novelIDs[0].Value != tc.want {
						t.Fatalf("novel identifiers = %+v, want one isbn13 %q", novelIDs, tc.want)
					}
				}
				if tc.want != "" {
					provider := &calibreISBNLookupProvider{}
					enrichment := services.NewEnrichmentService(metadata.NewEnricher(provider), metadataRepo, books, db.NewAuthorRepository(database))
					if _, err := enrichment.EnrichBook(ctx, original.BookID); err != nil {
						t.Fatal(err)
					}
					if provider.requested != tc.want {
						t.Fatalf("ISBN looked up by enrichment = %q, want %q", provider.requested, tc.want)
					}
				}
			})
		})
	}
}

func TestCalibreMappedISBNRequiresVerifiedOriginalFileServiceDBContract(t *testing.T) {
	services.RunServiceDBContractForTest(t, "calibre-isbn-original-file", func(t *testing.T, database *db.DB) {
		ctx := t.Context()
		repo := db.NewCalibreRepository(database)
		library := &models.CalibreLibrary{Name: "Legacy Calibre", LibraryPath: t.TempDir(), IsActive: true}
		if _, err := repo.CreateLibrary(ctx, library); err != nil {
			t.Fatal(err)
		}
		const title, date = "Same title", "1985-01-15"
		bookID, err := db.NewBookRepository(database).Create(ctx, &models.Book{
			LibraryID: library.OwnerLibraryID, Title: title, PublicationDate: date,
			Source: "calibre", MediaType: models.MediaTypeDigital,
		})
		if err != nil {
			t.Fatal(err)
		}
		mapping := &models.CalibreBookMapping{LibraryID: library.ID, CalibreBookID: 1, BookID: bookID}
		if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatal(err)
		}
		logID, err := repo.CreateSyncLog(ctx, &models.CalibreSyncLog{LibraryID: library.ID, Status: "completed"})
		if err != nil {
			t.Fatal(err)
		}
		hash := strings.Repeat("1", 64)
		if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
			SyncLogID: logID, LibraryID: library.ID, CalibreBookID: mapping.CalibreBookID, BookID: &bookID, FileHash: &hash,
		}); err != nil {
			t.Fatal(err)
		}
		added, err := repo.FillMappedISBN(ctx, mapping.ID, db.CalibreISBNObservation{
			Root: library.LibraryPath, SourceTitle: title, CatalogDate: date, SameKnownYear: true,
			ISBN13: "9780312932084", FileHash: &hash,
		})
		if err != nil || added {
			t.Fatalf("ISBN fill from unverified original observation = %t, %v, want no catalog update", added, err)
		}
	})
}

func seedCalibreISBNWorks(t *testing.T, ctx context.Context, withUUID bool) (string, *sql.DB) {
	t.Helper()
	root := t.TempDir()
	const title = "Ender's Game"
	createTestCalibreDBWithFormats(t, root, []seedBookWithFormats{
		{id: 1, title: title, relPath: "short", formats: []seedFormat{{format: "epub", name: "book", content: "short story"}}},
		{id: 2, title: title, relPath: "novel", formats: []seedFormat{{format: "epub", name: "book", content: "novel"}}},
	})
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if withUUID {
		if _, err := source.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT;
			UPDATE books SET uuid = 'source-' || id`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := source.ExecContext(ctx, `UPDATE books SET pubdate = '1977-08-01' WHERE id = 1;
		UPDATE books SET pubdate = '1985-01-15' WHERE id = 2;
		INSERT INTO authors (id, name) VALUES (1, 'Orson Scott Card');
		INSERT INTO books_authors_link (book, author) VALUES (1, 1), (2, 1)`); err != nil {
		t.Fatal(err)
	}
	return root, source
}

type calibreISBNLookupProvider struct{ requested string }

func (*calibreISBNLookupProvider) Name() string { return "openlibrary" }

func (p *calibreISBNLookupProvider) SearchByISBN(_ context.Context, isbn string) (*metadata.BookMetadata, string, error) {
	p.requested = isbn
	return nil, "", nil
}

func (*calibreISBNLookupProvider) SearchByTitle(context.Context, string, string) ([]metadata.Candidate, string, error) {
	return nil, "", nil
}

func TestCalibreSyncLeavesArchivedCoalescedISBNForReview(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	root, source := seedCalibreISBNWorks(t, ctx, true)
	if _, err := source.ExecContext(ctx, "UPDATE books SET pubdate = NULL WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	library, err := service.AddLibrary(ctx, "Coalesced works", root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	mappings := db.NewCalibreRepository(database)
	short, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	// Reconstruct the historical title-only association before archiving the registration.
	if _, err := database.Writer().ExecContext(ctx, "DELETE FROM calibre_source_keys"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(ctx, "UPDATE books SET work_key = 'title:historical-coalescence' WHERE id = ?", short.BookID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(ctx, `UPDATE calibre_book_mappings SET book_id = ?
		WHERE library_id = ? AND calibre_book_id = 2`, short.BookID, library.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteLibrary(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', '9780312932084')"); err != nil {
		t.Fatal(err)
	}
	library, err = service.AddLibrary(ctx, "Coalesced works", root)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := service.Sync(ctx, library.ID); err != nil {
			t.Fatal(err)
		}
		identifiers, err := db.NewMetadataRepository(database).GetIdentifiersByBookID(ctx, short.BookID)
		if err != nil || len(identifiers) != 0 {
			t.Fatalf("short story identifiers = %+v, err = %v", identifiers, err)
		}
	}
}

func TestCalibreSyncIgnoresISBNFromRowReplacedDuringRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, replacement     string
		withUUID, alreadyISBN bool
	}{
		{name: "UUID changes", withUUID: true, replacement: "UPDATE books SET uuid = 'replacement' WHERE id = 2"},
		{name: "UUID-less path changes", replacement: "UPDATE books SET path = 'replacement' WHERE id = 2"},
		{name: "UUID-less row is replaced in place", replacement: "UPDATE books SET last_modified = '2026-11-28' WHERE id = 2"},
		{name: "existing UUID changes metadata", withUUID: true, alreadyISBN: true, replacement: "UPDATE books SET title = 'Revised title' WHERE id = 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			database := setupTestDB(t)
			service := newSyncService(t, database)
			root, source := seedCalibreISBNWorks(t, ctx, tc.withUUID)
			library, err := service.AddLibrary(ctx, "Changing source", root)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.Sync(ctx, library.ID); err != nil {
				t.Fatal(err)
			}
			mapping, err := db.NewCalibreRepository(database).GetBookMappingByCalibreID(ctx, library.ID, 2)
			if err != nil {
				t.Fatal(err)
			}
			if tc.alreadyISBN {
				if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', '9780156030083')"); err != nil {
					t.Fatal(err)
				}
			}
			syncWhileCalibreChanges(t, service, root, library.ID, "list", func(ctx context.Context) {
				if _, err := source.ExecContext(ctx, tc.replacement); err != nil {
					t.Fatal(err)
				}
				if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', '9780312932084')"); err != nil {
					t.Fatal(err)
				}
			})
			identifiers, err := db.NewMetadataRepository(database).GetIdentifiersByBookID(ctx, mapping.BookID)
			if err != nil || len(identifiers) != 0 {
				t.Fatalf("old work identifiers = %+v, err = %v", identifiers, err)
			}
			if tc.alreadyISBN {
				mappings := db.NewCalibreRepository(database)
				presence, err := mappings.ListPresenceForLastCompletedSync(ctx, library.ID)
				if err != nil {
					t.Fatal(err)
				}
				var observed *models.CalibreBookPresence
				for i := range presence {
					if presence[i].CalibreBookID == 2 {
						observed = &presence[i]
					}
				}
				if observed == nil || observed.BookID == nil || *observed.BookID != mapping.BookID || observed.FileHash != nil {
					t.Fatalf("mapped source presence = %+v, want book %d and no new file hash", observed, mapping.BookID)
				}
				if tombstone, err := mappings.GetTombstone(ctx, library.ID, 2); !errors.Is(err, db.ErrNotFound) {
					t.Fatalf("still-present source tombstone = %+v, err = %v", tombstone, err)
				}
			}
		})
	}
}

func TestCalibreSyncDefersISBNWhenSourceChangesAfterSnapshot(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	root, source := seedCalibreISBNWorks(t, ctx, true)
	if _, err := source.ExecContext(ctx, `UPDATE books SET pubdate = NULL WHERE id = 1;
		INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', '9780312932084')`); err != nil {
		t.Fatal(err)
	}
	library, err := service.AddLibrary(ctx, "Changing source", root)
	if err != nil {
		t.Fatal(err)
	}
	syncWhileCalibreChanges(t, service, root, library.ID, "list", func(ctx context.Context) {
		if err := os.WriteFile(filepath.Join(root, "novel", "book.epub"), []byte("short story"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'replacement', last_modified = '2026-11-28T23:30:00+00:00' WHERE id = 2;
			DELETE FROM identifiers WHERE book = 2`); err != nil {
			t.Fatal(err)
		}
	})
	mappings := db.NewCalibreRepository(database)
	short, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	identifiers, err := db.NewMetadataRepository(database).GetIdentifiersByBookID(ctx, short.BookID)
	if err != nil || len(identifiers) != 0 {
		t.Fatalf("short work identifiers = %+v, err = %v", identifiers, err)
	}
	if mapping, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 2); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("mixed version mapping = %+v, err = %v", mapping, err)
	}
	presence, err := mappings.ListPresenceForLastCompletedSync(ctx, library.ID)
	if err != nil {
		t.Fatal(err)
	}
	var deferred *models.CalibreBookPresence
	for i := range presence {
		if presence[i].CalibreBookID == 2 {
			deferred = &presence[i]
		}
	}
	if deferred == nil || deferred.BookID != nil || deferred.FileHash != nil {
		t.Fatalf("deferred source presence = %+v, want source-only presence", deferred)
	}

	if _, err := newSyncService(t, database).Sync(t.Context(), library.ID); err != nil {
		t.Fatal(err)
	}
	replacement, err := mappings.GetBookMappingByCalibreID(t.Context(), library.ID, 2)
	if err != nil || replacement.SourceBookUUID != "replacement" {
		t.Fatalf("replacement mapping = %+v, err = %v", replacement, err)
	}
}

func TestCalibreSyncDefersISBNWhenFormatEvidenceChanges(t *testing.T) {
	t.Parallel()
	const recheckNovel = "file recheck 2"
	for _, tc := range []struct {
		name, filename, stage, changedBytes string
		changeEntry                         bool
	}{
		{name: "Calibre selects a different format file", filename: "replacement.epub", stage: recheckNovel, changedBytes: "replacement novel bytes", changeEntry: true},
		{name: "file changes after hashing", filename: "book.epub", stage: recheckNovel, changedBytes: "replacement novel bytes"},
		{name: "file changes after snapshot and before hashing", filename: "book.epub", stage: "list", changedBytes: "short story"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			database := setupTestDB(t)
			service := newSyncService(t, database)
			root, source := seedCalibreISBNWorks(t, ctx, true)
			if _, err := source.ExecContext(ctx, `UPDATE books SET pubdate = NULL WHERE id = 1;
				INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', '9780312932084')`); err != nil {
				t.Fatal(err)
			}
			novelPath := filepath.Join(root, "novel", "book.epub")
			if tc.stage == recheckNovel {
				if err := os.WriteFile(novelPath, []byte("short story"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			library, err := service.AddLibrary(ctx, "Changing format", root)
			if err != nil {
				t.Fatal(err)
			}
			syncWhileCalibreChanges(t, service, root, library.ID, tc.stage, func(ctx context.Context) {
				if err := os.WriteFile(filepath.Join(root, "novel", tc.filename), []byte(tc.changedBytes), 0o600); err != nil {
					t.Fatal(err)
				}
				if tc.changeEntry {
					if _, err := source.ExecContext(ctx, "UPDATE data SET name = 'replacement' WHERE book = 2"); err != nil {
						t.Fatal(err)
					}
				}
			})
			mappings := db.NewCalibreRepository(database)
			short, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 1)
			if err != nil {
				t.Fatal(err)
			}
			metadataRepo := db.NewMetadataRepository(database)
			shortIDs, err := metadataRepo.GetIdentifiersByBookID(ctx, short.BookID)
			if err != nil || len(shortIDs) != 0 {
				t.Fatalf("short work identifiers = %+v, err = %v", shortIDs, err)
			}
			if mapping, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 2); !errors.Is(err, db.ErrNotFound) {
				t.Fatalf("deferred format mapping = %+v, err = %v", mapping, err)
			}

			if tc.stage == "list" {
				if err := os.WriteFile(novelPath, []byte("replacement novel bytes"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := newSyncService(t, database).Sync(t.Context(), library.ID); err != nil {
				t.Fatal(err)
			}
			novel, err := mappings.GetBookMappingByCalibreID(t.Context(), library.ID, 2)
			if err != nil {
				t.Fatal(err)
			}
			if novel.BookID == short.BookID {
				t.Fatalf("replacement novel mapped onto short work %d", short.BookID)
			}
			novelIDs, err := metadataRepo.GetIdentifiersByBookID(t.Context(), novel.BookID)
			if err != nil || len(novelIDs) != 1 || novelIDs[0].Value != "9780312932084" {
				t.Fatalf("stable novel identifiers = %+v, err = %v", novelIDs, err)
			}
		})
	}
}

func syncWhileCalibreChanges(t *testing.T, service *services.CalibreSyncService, root string, libraryID int64, stage string, change func(context.Context)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	entered, release := pauseCalibreReader(t, service, root, stage)
	defer release()
	done := make(chan error, 1)
	go func() {
		_, err := service.Sync(ctx, libraryID)
		done <- err
	}()
	waitForCalibreRead(t, ctx, entered)
	change(ctx)
	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestCalibreSyncWithdrawsReplacedAssetWhenAnotherISBNFormatIsUnreadable(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	root, source := seedCalibreISBNWorks(t, ctx, true)
	library, err := service.AddLibrary(ctx, "Changing source", root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	mappings := db.NewCalibreRepository(database)
	short, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("short", "book.epub")
	locations, managed, err := mappings.ListMediaLocations(ctx, short.BookID, "epub", "", path, int64(len("short story")))
	if err != nil || !managed || len(locations) != 1 {
		t.Fatalf("original asset locations = %+v, managed = %v, err = %v", locations, managed, err)
	}
	if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'replacement' WHERE id = 1;
		INSERT INTO identifiers (book, type, val) VALUES (2, 'isbn', '9780312932084');
		UPDATE data SET uncompressed_size = 'not-a-number' WHERE book = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, library.ID); err == nil || !strings.Contains(err.Error(), "scanning calibre format row") {
		t.Fatalf("sync error = %v, want a format read error", err)
	}
	locations, managed, err = mappings.ListMediaLocations(ctx, short.BookID, "epub", "", path, int64(len("short story")))
	if err != nil || !managed || len(locations) != 0 {
		t.Fatalf("replaced asset locations = %+v, managed = %v, err = %v", locations, managed, err)
	}
}

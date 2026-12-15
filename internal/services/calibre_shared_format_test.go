package services_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

func seedCalibreSharedFormatLibrary(t *testing.T, repo *db.CalibreRepository, name, year, epub, azw3 string, owner int64) (*models.CalibreLibrary, string) {
	t.Helper()
	formats := []seedFormat{{format: "epub", name: name, content: epub}}
	if azw3 != "" {
		formats = append(formats, seedFormat{format: "azw3", name: name, content: azw3})
	}
	root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{{
		id: 1, title: "One Title", relPath: name, formats: formats,
	}})
	source := openCalibreSharedFormatSource(t, root)
	if _, err := source.ExecContext(t.Context(), `ALTER TABLE books ADD COLUMN uuid TEXT;
		INSERT INTO authors (id, name) VALUES (1, 'One Author');
		INSERT INTO books_authors_link (book, author) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(t.Context(), `UPDATE books SET uuid = ?, pubdate = ? WHERE id = 1`, name, year); err != nil {
		t.Fatal(err)
	}
	library := &models.CalibreLibrary{OwnerLibraryID: owner, Name: name, LibraryPath: root, IsActive: true}
	if _, err := repo.CreateLibrary(t.Context(), library); err != nil {
		t.Fatal(err)
	}
	return library, filepath.Join(name, name+".epub")
}

func openCalibreSharedFormatSource(t *testing.T, root string) *sql.DB {
	t.Helper()
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	return source
}

func syncCalibreSharedFormatLibrary(t *testing.T, service *services.CalibreSyncService, repo *db.CalibreRepository, library *models.CalibreLibrary) *models.CalibreBookMapping {
	t.Helper()
	if _, err := service.Sync(t.Context(), library.ID); err != nil {
		t.Fatal(err)
	}
	mapping, err := repo.GetBookMappingByCalibreID(t.Context(), library.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	return mapping
}

func TestCalibreSyncChecksISBNAndFileEvidenceServiceDBContract(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, incomingEPUB string
		wantISBNMatch      bool
	}{
		{name: "ISBN and file identify different books", incomingEPUB: "other edition"},
		{name: "ISBN and file identify the same book", incomingEPUB: "ISBN edition", wantISBNMatch: true},
		{name: "ISBN identifies the only candidate", incomingEPUB: "new file bytes", wantISBNMatch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			services.RunServiceDBContractForTest(t, "calibre-isbn-file-evidence", func(t *testing.T, database *db.DB) {
				ctx := t.Context()
				service := newSyncService(t, database)
				repo := db.NewCalibreRepository(database)
				const year = "1985-01-01"
				addISBN := func(library *models.CalibreLibrary) {
					t.Helper()
					source := openCalibreSharedFormatSource(t, library.LibraryPath)
					if _, err := source.ExecContext(ctx, `INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', '9780312932084')`); err != nil {
						t.Fatal(err)
					}
				}

				isbnRoot, _ := seedCalibreSharedFormatLibrary(t, repo, "isbn", year, "ISBN edition", "", 0)
				addISBN(isbnRoot)
				isbnBook := syncCalibreSharedFormatLibrary(t, service, repo, isbnRoot)
				otherRoot, _ := seedCalibreSharedFormatLibrary(t, repo, "other", year, "other edition", "", 0)
				otherBook := syncCalibreSharedFormatLibrary(t, service, repo, otherRoot)
				if otherBook.BookID == isbnBook.BookID {
					t.Fatalf("test requires two distinct catalog books, got %d", isbnBook.BookID)
				}

				incoming, _ := seedCalibreSharedFormatLibrary(t, repo, "incoming", year, tc.incomingEPUB, "new AZW3 bytes", 0)
				addISBN(incoming)
				captured := syncCalibreSharedFormatLibrary(t, service, repo, incoming)
				if matchedISBN := captured.BookID == isbnBook.BookID; matchedISBN != tc.wantISBNMatch || captured.BookID == otherBook.BookID {
					t.Fatalf("incoming book = %d, ISBN book = %d, other book = %d, want ISBN match = %t", captured.BookID, isbnBook.BookID, otherBook.BookID, tc.wantISBNMatch)
				}
				if repeat := syncCalibreSharedFormatLibrary(t, service, repo, incoming); repeat.ID != captured.ID || repeat.BookID != captured.BookID {
					t.Fatalf("repeat mapped to %d/%d, want %d/%d", repeat.ID, repeat.BookID, captured.ID, captured.BookID)
				}
			})
		})
	}
}

func TestCalibreSyncMatchesSharedFormatServiceDBContract(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name                                              string
		reverse, conflictingYear, ambiguous               bool
		removeAmbiguousFormat, otherOwner, differentBytes bool
	}{
		{name: "shared EPUB under different representative hashes"},
		{name: "EPUB-only source imported first", reverse: true},
		{name: "conflicting publication year", conflictingYear: true},
		{name: "digest identifies more than one catalog book", ambiguous: true},
		{name: "digest stays ambiguous after its other EPUB is removed", ambiguous: true, removeAmbiguousFormat: true},
		{name: "same digest in another owner library", otherOwner: true},
		{name: "matching title and author with different bytes", differentBytes: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			services.RunServiceDBContractForTest(t, "calibre-shared-format", func(t *testing.T, database *db.DB) {
				ctx := t.Context()
				service := newSyncService(t, database)
				repo := db.NewCalibreRepository(database)
				const shared = "shared EPUB bytes"
				seed := func(name, year, epub, azw3 string, owner int64) (*models.CalibreLibrary, string) {
					t.Helper()
					return seedCalibreSharedFormatLibrary(t, repo, name, year, epub, azw3, owner)
				}
				sync := func(library *models.CalibreLibrary) *models.CalibreBookMapping {
					t.Helper()
					return syncCalibreSharedFormatLibrary(t, service, repo, library)
				}

				firstAZW3, secondAZW3 := "first AZW3 bytes", ""
				if tc.reverse {
					firstAZW3, secondAZW3 = secondAZW3, firstAZW3
				}
				secondYear := "1985-02-01"
				if tc.conflictingYear {
					secondYear = "1990-02-01"
				}
				secondEPUB := shared
				if tc.differentBytes {
					secondEPUB = "different EPUB bytes"
				}
				var secondOwner int64
				if tc.otherOwner {
					var err error
					secondOwner, err = db.NewLibraryRepository(database).Create(ctx, &models.Library{Name: "Other owner"})
					if err != nil {
						t.Fatal(err)
					}
				}
				first, firstPath := seed("first", "1985-01-01", shared, firstAZW3, 0)
				second, secondPath := seed("second", secondYear, secondEPUB, secondAZW3, secondOwner)
				firstMapping := sync(first)
				var thirdMapping *models.CalibreBookMapping
				if tc.ambiguous {
					third, thirdPath := seed("third", "1990-01-01", shared, "third AZW3 bytes", 0)
					thirdMapping = sync(third)
					if thirdMapping.BookID == firstMapping.BookID {
						t.Fatalf("conflicting-year prerequisites unexpectedly mapped to book %d", thirdMapping.BookID)
					}
					if tc.removeAmbiguousFormat {
						if err := os.Remove(filepath.Join(third.LibraryPath, thirdPath)); err != nil {
							t.Fatal(err)
						}
						if repeat := sync(third); repeat.BookID != thirdMapping.BookID {
							t.Fatalf("removing an EPUB changed catalog book %d to %d", thirdMapping.BookID, repeat.BookID)
						}
						locations, managed, err := repo.ListMediaLocations(ctx, thirdMapping.BookID, "epub", "", "", 0)
						if err != nil || !managed || len(locations) != 0 {
							t.Fatalf("removed EPUB = %+v, managed %t, %v, want no download", locations, managed, err)
						}
					}
				}
				secondMapping := sync(second)
				if thirdMapping != nil && secondMapping.BookID == thirdMapping.BookID {
					t.Fatalf("ambiguous candidate mapped to the other book %d", thirdMapping.BookID)
				}
				wantMatch := !tc.ambiguous && !tc.conflictingYear && !tc.otherOwner && !tc.differentBytes
				if matched := firstMapping.BookID == secondMapping.BookID; matched != wantMatch {
					t.Fatalf("first and second mapped to %d and %d, want match = %t", firstMapping.BookID, secondMapping.BookID, wantMatch)
				}
				for _, pair := range []struct {
					library *models.CalibreLibrary
					mapping *models.CalibreBookMapping
				}{{first, firstMapping}, {second, secondMapping}} {
					if repeat := sync(pair.library); repeat.ID != pair.mapping.ID || repeat.BookID != pair.mapping.BookID {
						t.Fatalf("repeat sync mapping = %d/%d, want %d/%d", repeat.ID, repeat.BookID, pair.mapping.ID, pair.mapping.BookID)
					}
				}
				overlap, err := repo.ListOverlap(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if wantMatch {
					if len(overlap) != 1 || overlap[0].BookID != firstMapping.BookID || !slices.Equal(overlap[0].LibraryIDs, []int64{first.ID, second.ID}) {
						t.Fatalf("overlap = %+v, want one shared book across both roots", overlap)
					}
					locations, managed, err := repo.ListMediaLocations(ctx, firstMapping.BookID, "epub", "", "", 0)
					if err != nil || !managed || len(locations) != 2 {
						t.Fatalf("EPUB download locations = %+v, managed %t, %v, want two source paths", locations, managed, err)
					}
					if locations[0].Root != first.LibraryPath || filepath.FromSlash(locations[0].Path) != firstPath ||
						locations[1].Root != second.LibraryPath || filepath.FromSlash(locations[1].Path) != secondPath {
						t.Fatalf("EPUB download paths = %+v, want original source paths %q and %q", locations, firstPath, secondPath)
					}
				} else if len(overlap) != 0 {
					t.Fatalf("overlap = %+v, want none", overlap)
				}
			})
		})
	}
}

func TestCalibreSyncWithdrawsReplacedSharedFormatSourceServiceDBContract(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, incomingAZW3 string
		removeAZW3         bool
	}{
		{name: "replacement retains multiple formats"},
		{name: "replacement drops the original representative format", incomingAZW3: "distinct AZW3 bytes", removeAZW3: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			services.RunServiceDBContractForTest(t, "calibre-shared-format-replaced", func(t *testing.T, database *db.DB) {
				ctx := t.Context()
				service := newSyncService(t, database)
				repo := db.NewCalibreRepository(database)
				const year = "1985-01-01"
				const replacement = "replacement EPUB bytes"
				first, path := seedCalibreSharedFormatLibrary(t, repo, "first", year, "original EPUB bytes", "AZW3 bytes", 0)
				original := syncCalibreSharedFormatLibrary(t, service, repo, first)
				syncWhileCalibreChanges(t, service, first.LibraryPath, first.ID, "list", func(ctx context.Context) {
					source := openCalibreSharedFormatSource(t, first.LibraryPath)
					if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'replacement' WHERE id = 1`); err != nil {
						t.Fatal(err)
					}
					if _, err := source.ExecContext(ctx, `UPDATE data SET uncompressed_size = ? WHERE book = 1 AND format = 'EPUB'`, len(replacement)); err != nil {
						t.Fatal(err)
					}
					if tc.removeAZW3 {
						if _, err := source.ExecContext(ctx, `DELETE FROM data WHERE book = 1 AND format = 'AZW3'`); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.WriteFile(filepath.Join(first.LibraryPath, path), []byte(replacement), 0o600); err != nil {
						t.Fatal(err)
					}
				})
				locations, managed, err := repo.ListMediaLocations(ctx, original.BookID, "epub", "", "", 0)
				if err != nil || !managed || len(locations) != 0 {
					t.Fatalf("replaced EPUB = %+v, managed %t, %v, want no download", locations, managed, err)
				}
				second, _ := seedCalibreSharedFormatLibrary(t, repo, "second", year, replacement, tc.incomingAZW3, 0)
				newMapping := syncCalibreSharedFormatLibrary(t, newSyncService(t, database), repo, second)
				if newMapping.BookID == original.BookID {
					t.Fatalf("replacement bytes mapped to original catalog book %d", original.BookID)
				}
			})
		})
	}
}

func TestCalibreSyncSkipsUnverifiedSecondaryWorkKeyServiceDBContract(t *testing.T) {
	t.Parallel()
	services.RunServiceDBContractForTest(t, "calibre-shared-format-failed", func(t *testing.T, database *db.DB) {
		ctx := t.Context()
		repo := db.NewCalibreRepository(database)
		const year = "1985-01-01"
		const shared = "shared EPUB bytes"
		failed, _ := seedCalibreSharedFormatLibrary(t, repo, "failed", year, shared, "", 0)
		finish := models.Now()
		if _, err := repo.CreateSyncLog(ctx, &models.CalibreSyncLog{
			LibraryID: failed.ID, Status: "failed", StartedAt: finish, CompletedAt: &finish,
		}); err != nil {
			t.Fatal(err)
		}
		// A sync can commit its catalog identity before saving the source mapping.
		digest := sha256.Sum256([]byte(shared))
		root, err := db.NormalizeCalibreSourceRoot(failed.LibraryPath)
		if err != nil {
			t.Fatal(err)
		}
		pending, err := db.NewBookRepository(database).CreateCalibreImport(ctx, &models.Book{
			LibraryID: failed.OwnerLibraryID, Title: "One Title", PublicationDate: year,
			Source: "calibre", MediaType: models.MediaTypeDigital,
		}, db.CalibreFileWorkKey(hex.EncodeToString(digest[:])), db.CalibreSourceKey(root, 1, failed.Name), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		incoming, _ := seedCalibreSharedFormatLibrary(t, repo, "incoming", year, shared, "AZW3 bytes", 0)
		mapping := syncCalibreSharedFormatLibrary(t, newSyncService(t, database), repo, incoming)
		if mapping.BookID == pending.ID {
			t.Fatalf("secondary EPUB digest mapped to incomplete catalog book %d", pending.ID)
		}
	})
}

func TestCalibreSyncExcludesEmptyFormatsFromMatchingServiceDBContract(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, firstEPUB, secondEPUB, firstAZW3, secondAZW3 string
		emptyFirstAZW3, wantMatch                          bool
	}{
		{name: "distinct AZW3 files with empty EPUBs", firstAZW3: "first AZW3", secondAZW3: "second AZW3"},
		{name: "shared EPUB with earlier empty AZW3", firstEPUB: "shared EPUB", secondEPUB: "shared EPUB",
			firstAZW3: "original AZW3", emptyFirstAZW3: true, wantMatch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			services.RunServiceDBContractForTest(t, "calibre-empty-format", func(t *testing.T, database *db.DB) {
				repo := db.NewCalibreRepository(database)
				service := newSyncService(t, database)
				const year = "1985-01-01"
				first, _ := seedCalibreSharedFormatLibrary(t, repo, "first", year, tc.firstEPUB, tc.firstAZW3, 0)
				if tc.emptyFirstAZW3 {
					emptyCalibreSharedAZW3(t, first)
				}
				second, _ := seedCalibreSharedFormatLibrary(t, repo, "second", year, tc.secondEPUB, tc.secondAZW3, 0)
				firstMapping := syncCalibreSharedFormatLibrary(t, service, repo, first)
				secondMapping := syncCalibreSharedFormatLibrary(t, service, repo, second)
				if matched := firstMapping.BookID == secondMapping.BookID; matched != tc.wantMatch {
					t.Fatalf("first and second mapped to %d and %d, want match = %t", firstMapping.BookID, secondMapping.BookID, tc.wantMatch)
				}
			})
		})
	}
}

func emptyCalibreSharedAZW3(t *testing.T, library *models.CalibreLibrary) {
	t.Helper()
	source := openCalibreSharedFormatSource(t, library.LibraryPath)
	if _, err := source.ExecContext(t.Context(), `UPDATE data SET uncompressed_size = 0 WHERE book = 1 AND format = 'AZW3'`); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(library.LibraryPath, library.Name, library.Name+".azw3"), 0); err != nil {
		t.Fatal(err)
	}
}

func TestCalibreSyncWithdrawsStaleSharedFormatPathServiceDBContract(t *testing.T) {
	t.Parallel()
	services.RunServiceDBContractForTest(t, "calibre-shared-format-moved", func(t *testing.T, database *db.DB) {
		ctx := t.Context()
		service := newSyncService(t, database)
		repo := db.NewCalibreRepository(database)
		library, priorPath := seedCalibreSharedFormatLibrary(t, repo, "original", "1985-01-01", "verified EPUB", "other format", 0)
		original := syncCalibreSharedFormatLibrary(t, service, repo, library)
		const nextDir = "moved"
		syncWhileCalibreChanges(t, service, library.LibraryPath, library.ID, "file recheck 1", func(ctx context.Context) {
			previousDir := filepath.Join(library.LibraryPath, filepath.Dir(priorPath))
			if err := os.Rename(previousDir, filepath.Join(library.LibraryPath, nextDir)); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(previousDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(library.LibraryPath, priorPath), []byte("unrelated EPUB"), 0o600); err != nil {
				t.Fatal(err)
			}
			source := openCalibreSharedFormatSource(t, library.LibraryPath)
			if _, err := source.ExecContext(ctx, `UPDATE books SET path = ? WHERE id = 1`, nextDir); err != nil {
				t.Fatal(err)
			}
		})
		locations, managed, err := repo.ListMediaLocations(ctx, original.BookID, "epub", "", "", 0)
		if err != nil || !managed || len(locations) != 0 {
			t.Fatalf("EPUB download during move = %+v, managed %t, %v, want no download", locations, managed, err)
		}
		stable := syncCalibreSharedFormatLibrary(t, newSyncService(t, database), repo, library)
		if stable.ID != original.ID || stable.BookID != original.BookID || stable.SourceBookUUID != original.SourceBookUUID {
			t.Fatalf("stable move changed original source mapping %+v to %+v", original, stable)
		}
		locations, managed, err = repo.ListMediaLocations(ctx, original.BookID, "epub", "", "", 0)
		nextPath := filepath.Join(nextDir, filepath.Base(priorPath))
		if err != nil || !managed || len(locations) != 1 || locations[0].Root != library.LibraryPath || filepath.FromSlash(locations[0].Path) != nextPath {
			t.Fatalf("EPUB download after stable move = %+v, managed %t, %v, want %q", locations, managed, err, nextPath)
		}
	})
}

func TestCalibreSyncRejectsEmptyLegacyOwnershipEvidenceServiceDBContract(t *testing.T) {
	t.Parallel()
	services.RunServiceDBContractForTest(t, "calibre-empty-legacy-format", func(t *testing.T, database *db.DB) {
		ctx := t.Context()
		repo := db.NewCalibreRepository(database)
		const year = "1985-01-01"
		library, _ := seedCalibreSharedFormatLibrary(t, repo, "replacement", year, "unrelated EPUB", "previous AZW3", 0)
		emptyCalibreSharedAZW3(t, library)
		bookID, err := db.NewBookRepository(database).Create(ctx, &models.Book{
			LibraryID: library.OwnerLibraryID, Title: "One Title", PublicationDate: year,
			Source: "calibre", MediaType: models.MediaTypeDigital,
		})
		if err != nil {
			t.Fatal(err)
		}
		mappingID, err := repo.CreateBookMapping(ctx, &models.CalibreBookMapping{
			LibraryID: library.ID, CalibreBookID: 1, BookID: bookID,
		})
		if err != nil {
			t.Fatal(err)
		}
		finish := models.Now()
		logID, err := repo.CreateSyncLog(ctx, &models.CalibreSyncLog{
			LibraryID: library.ID, Status: "completed", StartedAt: finish, CompletedAt: &finish,
		})
		if err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(nil)
		emptyHash := hex.EncodeToString(digest[:])
		if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
			SyncLogID: logID, LibraryID: library.ID, CalibreBookID: 1, BookID: &bookID, FileHash: &emptyHash,
		}); err != nil {
			t.Fatal(err)
		}
		mapping := syncCalibreSharedFormatLibrary(t, newSyncService(t, database), repo, library)
		if mapping.ID != mappingID || mapping.BookID != bookID || mapping.SourceBookUUID != "" {
			t.Fatalf("empty digest authenticated a replacement source: %+v", mapping)
		}
		locations, managed, err := repo.ListMediaLocations(ctx, bookID, "epub", "", "", 0)
		if err != nil || !managed || len(locations) != 0 {
			t.Fatalf("unverified replacement EPUB = %+v, managed %t, %v, want no download", locations, managed, err)
		}
	})
}

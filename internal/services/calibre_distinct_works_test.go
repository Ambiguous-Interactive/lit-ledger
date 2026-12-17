package services_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestCalibreSyncDistinguishesSameTitleWorks(t *testing.T) {
	t.Parallel()

	const novelISBN = "9780312932084"
	type sourceBook struct{ date, isbn, extraISBN string }
	short := sourceBook{date: "1977-08-01"}
	novel := sourceBook{date: "1985-01-15", isbn: novelISBN}
	tests := []struct {
		name      string
		first     sourceBook
		second    sourceBook
		wantBooks int
	}{
		{name: "short work first", first: short, second: novel, wantBooks: 2},
		{name: "novel first", first: novel, second: short, wantBooks: 2},
		{name: "sparse source rows", wantBooks: 2},
		{name: "shared invalid ISBN", first: sourceBook{isbn: "9780312932085"}, second: sourceBook{isbn: "9780312932085"}, wantBooks: 2},
		{name: "conflicting source ISBNs", first: novel, second: sourceBook{date: novel.date, isbn: novelISBN, extraISBN: "0-15-603008-X"}, wantBooks: 2},
		{name: "ISBN with conflicting years", first: sourceBook{date: short.date, isbn: novelISBN}, second: novel, wantBooks: 2},
		{name: "same edition ISBN", first: novel, second: sourceBook{date: novel.date, isbn: "0-312-93208-1"}, wantBooks: 1},
		{name: "same edition with undefined Calibre date", first: novel, second: sourceBook{date: "0101-01-01", isbn: novelISBN}, wantBooks: 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			database := setupTestDB(t)
			service := newSyncService(t, database)
			root := t.TempDir()
			const title = "Ender's Game"
			createTestCalibreDBWithFormats(t, root, []seedBookWithFormats{
				{id: 1, title: title, relPath: "first", formats: []seedFormat{{format: "epub", name: "book", content: "first source bytes"}}},
				{id: 2, title: title, relPath: "second", formats: []seedFormat{{format: "epub", name: "book", content: "second source bytes"}}},
			})
			source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = source.Close() })
			if _, err := source.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT;
				UPDATE books SET uuid = 'source-book-' || id;
				INSERT INTO authors (id, name) VALUES (1, 'Orson Scott Card');
				INSERT INTO books_authors_link (book, author) VALUES (1, 1), (2, 1)`); err != nil {
				t.Fatal(err)
			}
			for i, book := range []sourceBook{tc.first, tc.second} {
				if _, err := source.ExecContext(ctx, "UPDATE books SET pubdate = ? WHERE id = ?", book.date, i+1); err != nil {
					t.Fatal(err)
				}
				for _, isbn := range []string{book.isbn, book.extraISBN} {
					if isbn == "" {
						continue
					}
					if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (?, 'isbn', ?)", i+1, isbn); err != nil {
						t.Fatal(err)
					}
				}
			}
			library, err := service.AddLibrary(ctx, "Works", root)
			if err != nil {
				t.Fatal(err)
			}
			mappings := db.NewCalibreRepository(database)
			books := db.NewBookRepository(database)
			editions := db.NewEditionsRepository(database)
			type observedCopy struct{ mappingID, bookID, editionID, fileID int64 }
			var firstSync [2]observedCopy
			for syncNumber := 1; syncNumber <= 2; syncNumber++ {
				if _, err := service.Sync(ctx, library.ID); err != nil {
					t.Fatal(err)
				}
				count, err := books.CountTotal(ctx)
				if err != nil || count != tc.wantBooks {
					t.Fatalf("sync %d catalog count = %d, %v, want %d", syncNumber, count, err, tc.wantBooks)
				}
				for i, want := range []sourceBook{tc.first, tc.second} {
					id := int64(i + 1)
					mapping, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, id)
					if err != nil {
						t.Fatal(err)
					}
					if wantUUID := fmt.Sprintf("source-book-%d", id); mapping.SourceBookUUID != wantUUID {
						t.Fatalf("source %d mapping UUID = %q, want %q", id, mapping.SourceBookUUID, wantUUID)
					}
					book, err := books.GetByID(ctx, mapping.BookID)
					if err != nil {
						t.Fatal(err)
					}
					wantDate := want.date
					if tc.wantBooks == 1 {
						wantDate = tc.first.date
					}
					if book.Title != title || book.PublicationDate != wantDate {
						t.Fatalf("source %d mapped title/date = %q/%q, want %q/%q", id, book.Title, book.PublicationDate, title, wantDate)
					}
					items, err := editions.ListByBookID(ctx, book.ID)
					if err != nil || len(items) != 1 || items[0].Format != "epub" {
						t.Fatalf("source %d editions = %+v, %v, want one EPUB", id, items, err)
					}
					if tc.wantBooks == 2 && items[0].ExternalID != fmt.Sprint(id) {
						t.Fatalf("source %d edition external ID = %q", id, items[0].ExternalID)
					}
					var copy observedCopy
					copy.mappingID, copy.bookID = mapping.ID, book.ID
					var path string
					if err := database.Reader().QueryRowContext(ctx, `SELECT id, edition_id, file_path FROM digital_files
						WHERE calibre_mapping_id = ? AND calibre_format = 'epub'`, mapping.ID).
						Scan(&copy.fileID, &copy.editionID, &path); err != nil {
						t.Fatal(err)
					}
					wantPath := filepath.Join([]string{"first", "second"}[i], "book.epub")
					if copy.editionID != items[0].ID || filepath.FromSlash(path) != wantPath {
						t.Fatalf("source %d asset = edition %d path %q, want edition %d path %q", id, copy.editionID, path, items[0].ID, wantPath)
					}
					locations, managed, err := mappings.ListMediaLocations(ctx, book.ID, "epub", "", "", 0)
					wantLocations := 1
					if tc.wantBooks == 1 {
						wantLocations = 2
					}
					if err != nil || !managed || len(locations) != wantLocations || !slices.ContainsFunc(locations, func(location db.CalibreMediaLocation) bool {
						return location.Root == root && filepath.FromSlash(location.Path) == wantPath
					}) {
						t.Fatalf("source %d download locations = %+v, managed %t, %v, want %q in %d matching locations", id, locations, managed, err, wantPath, wantLocations)
					}
					if syncNumber == 1 {
						firstSync[i] = copy
					} else if copy != firstSync[i] {
						t.Fatalf("source %d changed on repeat sync: %+v, originally %+v", id, copy, firstSync[i])
					}
				}
				if sameBook := firstSync[0].bookID == firstSync[1].bookID; sameBook != (tc.wantBooks == 1) {
					t.Fatalf("source mappings share a book = %t, want %t", sameBook, tc.wantBooks == 1)
				}
			}
		})
	}
}

func TestCalibreSyncSourceLookupAcrossRegistrations(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	mappings := db.NewCalibreRepository(database)

	importAt := func(root string) (libraryID, bookID int64) {
		t.Helper()
		library, err := service.AddLibrary(ctx, "Legacy Calibre library", root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Sync(ctx, library.ID); err != nil {
			t.Fatal(err)
		}
		mapping, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		return library.ID, mapping.BookID
	}

	firstRoot := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{
		{id: 1, title: "First source", relPath: "first"},
	})
	secondRoot := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{
		{id: 1, title: "Second source", relPath: "second"},
	})
	firstLibrary, firstBook := importAt(firstRoot)
	if err := service.DeleteLibrary(ctx, firstLibrary); err != nil {
		t.Fatal(err)
	}
	_, secondBook := importAt(secondRoot)
	if firstBook == secondBook {
		t.Fatalf("two Calibre roots with the same row ID mapped to book %d", firstBook)
	}
	reconnectedLibrary, reconnectedBook := importAt(firstRoot)
	if reconnectedBook != firstBook {
		t.Fatalf("reconnecting the original root mapped to book %d, want %d", reconnectedBook, firstBook)
	}

	if err := service.DeleteLibrary(ctx, reconnectedLibrary); err != nil {
		t.Fatal(err)
	}
	source, err := sql.Open(db.DriverName(), filepath.Join(firstRoot, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, "UPDATE books SET title = 'Replacement source' WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	_, replacementBook := importAt(firstRoot)
	if replacementBook == firstBook {
		t.Fatalf("different legacy title at the original root and row ID reused book %d", firstBook)
	}
}

func TestCalibreSyncImportsWithUnreadableIdentifiers(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{
		{id: 1, title: "Ender's Game", relPath: "novel"},
	})
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', NULL)"); err != nil {
		t.Fatal(err)
	}
	library, err := service.AddLibrary(ctx, "Works", root)
	if err != nil {
		t.Fatal(err)
	}
	books := db.NewBookRepository(database)
	calibreRepo := db.NewCalibreRepository(database)
	if _, err := service.Sync(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	first, err := calibreRepo.GetBookMappingByCalibreID(ctx, library.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	// Re-enter import after both the bad ISBN row and registration are repaired.
	if err := service.DeleteLibrary(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, "UPDATE identifiers SET val = '9780312932084' WHERE book = 1"); err != nil {
		t.Fatal(err)
	}
	library, err = service.AddLibrary(ctx, "Works", root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	second, err := calibreRepo.GetBookMappingByCalibreID(ctx, library.ID, 1)
	if err != nil || second.BookID != first.BookID {
		t.Fatalf("repaired identifiers mapped to %+v, %v, want book %d", second, err, first.BookID)
	}
	if count, err := books.CountTotal(ctx); err != nil || count != 1 {
		t.Fatalf("retry catalog count = %d, %v, want 1", count, err)
	}
}

func TestCalibreSyncFirstISBNMatchFillsOnlyMissingLinks(t *testing.T) {
	t.Parallel()

	for _, populate := range []bool{false, true} {
		name := "missing links"
		if populate {
			name = "curated links"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			database := setupTestDB(t)
			books := db.NewBookRepository(database)
			authors := db.NewAuthorRepository(database)
			tags := db.NewTagRepository(database)
			service := newSyncService(t, database)
			const title = "Matched Edition"
			bookID, err := books.Create(ctx, &models.Book{Title: title})
			if err != nil {
				t.Fatal(err)
			}
			if err := books.SetWorkKey(ctx, bookID, "isbn:9780312932084"); err != nil {
				t.Fatal(err)
			}
			wantAuthor, wantTag := "Source Author", "Source Tag"
			if populate {
				wantAuthor, wantTag = "Curator Author", "Curator Tag"
				authorID, err := authors.Create(ctx, &models.Author{Name: wantAuthor})
				if err != nil {
					t.Fatal(err)
				}
				if err := books.SetBookAuthors(ctx, bookID, []int64{authorID}); err != nil {
					t.Fatal(err)
				}
				tagID, err := tags.Create(ctx, &models.Tag{Name: wantTag})
				if err != nil {
					t.Fatal(err)
				}
				if err := books.SetBookTags(ctx, bookID, []int64{tagID}); err != nil {
					t.Fatal(err)
				}
			}
			root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{
				{id: 1, title: title, relPath: "edition"},
			})
			source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = source.Close() })
			if _, err := source.ExecContext(ctx, `INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', '9780312932084');
				INSERT INTO authors (id, name) VALUES (1, 'Source Author');
				INSERT INTO books_authors_link (book, author) VALUES (1, 1);
				INSERT INTO tags (id, name) VALUES (1, 'Source Tag');
				INSERT INTO books_tags_link (book, tag) VALUES (1, 1)`); err != nil {
				t.Fatal(err)
			}
			library, err := service.AddLibrary(ctx, "Matched source", root)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.Sync(ctx, library.ID); err != nil {
				t.Fatal(err)
			}
			mapping, err := db.NewCalibreRepository(database).GetBookMappingByCalibreID(ctx, library.ID, 1)
			if err != nil || mapping.BookID != bookID {
				t.Fatalf("first ISBN match = %+v, %v, want book %d", mapping, err, bookID)
			}
			authorLinks, err := books.GetBookAuthors(ctx, bookID)
			if err != nil || len(authorLinks) != 1 {
				t.Fatalf("author links = %+v, %v, want one", authorLinks, err)
			}
			author, err := authors.GetByID(ctx, authorLinks[0].AuthorID)
			if err != nil || author.Name != wantAuthor {
				t.Fatalf("author = %+v, %v, want %q", author, err, wantAuthor)
			}
			tagIDs, err := books.GetBookTags(ctx, bookID)
			if err != nil || len(tagIDs) != 1 {
				t.Fatalf("tag links = %v, %v, want one", tagIDs, err)
			}
			tag, err := tags.GetByID(ctx, tagIDs[0])
			if err != nil || tag.Name != wantTag {
				t.Fatalf("tag = %+v, %v, want %q", tag, err, wantTag)
			}
		})
	}
}

func TestCalibreSyncKeepsIdenticalFilesInOverlap(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name         string
		firstWorkKey string
		secondISBN   string
	}{
		{name: "current digest key"},
		{name: "previously imported copy", firstWorkKey: "ta:identical edition|author"},
		{name: "identical copy adds ISBN evidence", secondISBN: "9780312932084"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			database := setupTestDB(t)
			service := newSyncService(t, database)
			calibreRepo := db.NewCalibreRepository(database)
			var bookIDs [2]int64

			for i := range bookIDs {
				root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{{
					id: 1, title: "Identical Edition", relPath: "edition",
					formats: []seedFormat{{format: "epub", name: "book", content: "identical source bytes"}},
				}})
				source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = source.Close() })
				if _, err := source.ExecContext(ctx, "ALTER TABLE books ADD COLUMN uuid TEXT"); err != nil {
					t.Fatal(err)
				}
				if _, err := source.ExecContext(ctx, "UPDATE books SET uuid = ?", fmt.Sprintf("source-%d", i)); err != nil {
					t.Fatal(err)
				}
				if i == 1 && test.secondISBN != "" {
					if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', ?)", test.secondISBN); err != nil {
						t.Fatal(err)
					}
				}
				library, err := service.AddLibrary(ctx, "Copies", root)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := service.Sync(ctx, library.ID); err != nil {
					t.Fatal(err)
				}
				mapping, err := calibreRepo.GetBookMappingByCalibreID(ctx, library.ID, 1)
				if err != nil {
					t.Fatal(err)
				}
				bookIDs[i] = mapping.BookID
				if i == 0 && test.firstWorkKey != "" {
					if err := db.NewBookRepository(database).SetWorkKey(ctx, mapping.BookID, test.firstWorkKey); err != nil {
						t.Fatal(err)
					}
				}
			}
			if bookIDs[0] != bookIDs[1] {
				t.Fatalf("identical files in two roots mapped to books %v", bookIDs)
			}
			overlap, err := calibreRepo.ListOverlap(ctx)
			if err != nil || len(overlap) != 1 || overlap[0].BookID != bookIDs[0] || len(overlap[0].LibraryIDs) != 2 {
				t.Fatalf("overlap = %+v, %v, want book %d in two Calibre libraries", overlap, err, bookIDs[0])
			}
		})
	}
}

func TestCalibreSyncIgnoresLegacyISBNKeyForDifferentYear(t *testing.T) {
	t.Parallel()

	const title = "Ender's Game"
	const isbn = "9780312932084"
	ctx := context.Background()
	database := setupTestDB(t)
	books := db.NewBookRepository(database)
	short := &models.Book{Title: title, PublicationDate: "1977-08-01", Source: "calibre", Description: "Curated short story"}
	shortID, err := books.Create(ctx, short)
	if err != nil {
		t.Fatal(err)
	}
	if err := books.SetWorkKey(ctx, shortID, "isbn:"+isbn); err != nil {
		t.Fatal(err)
	}

	root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{
		{id: 1, title: title, relPath: "novel"},
	})
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, "UPDATE books SET pubdate = '1985-01-15'"); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', ?)", isbn); err != nil {
		t.Fatal(err)
	}
	service := newSyncService(t, database)
	library, err := service.AddLibrary(ctx, "Works", root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	mapping, err := db.NewCalibreRepository(database).GetBookMappingByCalibreID(ctx, library.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if mapping.BookID == shortID {
		t.Fatalf("novel mapped to existing short work %d using its legacy ISBN key", shortID)
	}
	retained, err := books.GetByID(ctx, shortID)
	if err != nil {
		t.Fatal(err)
	}
	if retained.PublicationDate != short.PublicationDate || retained.Description != short.Description {
		t.Fatalf("original short work lost curated metadata: %+v", retained)
	}
}

func TestCalibreSyncReconnectsUpdatedSourceToOriginalBook(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		existing      bool
		clearMetadata bool
	}{
		{name: "new source binding", clearMetadata: true},
		{name: "pre-upgrade mapping", existing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertCalibreReconnection(t, tc.existing, tc.clearMetadata)
		})
	}
}

func assertCalibreReconnection(t *testing.T, existing, clearMetadata bool) {
	t.Helper()

	ctx := context.Background()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	mappings := db.NewCalibreRepository(database)
	books := db.NewBookRepository(database)
	root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{{
		id: 1, title: "A revised book", relPath: "work",
		formats: []seedFormat{{format: "epub", name: "book", content: "original bytes"}},
	}})
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT;
		UPDATE books SET uuid = 'source-book-1';
		INSERT INTO authors (id, name) VALUES (1, 'Source Author');
		INSERT INTO books_authors_link (book, author) VALUES (1, 1);
		INSERT INTO tags (id, name) VALUES (1, 'Source Tag');
		INSERT INTO books_tags_link (book, tag) VALUES (1, 1);
		INSERT INTO comments (book, text) VALUES (1, 'Source description')`); err != nil {
		t.Fatal(err)
	}
	importSource := func() (int64, int64) {
		t.Helper()
		library, err := service.AddLibrary(ctx, "Copies", root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Sync(ctx, library.ID); err != nil {
			t.Fatal(err)
		}
		mapping, err := mappings.GetBookMappingByCalibreID(ctx, library.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		return library.ID, mapping.BookID
	}

	libraryID, bookID := importSource()
	book, err := books.GetByID(ctx, bookID)
	if err != nil {
		t.Fatal(err)
	}
	var curatorAuthors, curatorTags []int64
	if clearMetadata {
		book.Description = ""
	} else {
		book.Description = "Curator's description"
		id, err := db.NewAuthorRepository(database).Create(ctx, &models.Author{Name: "Curator Author"})
		if err != nil {
			t.Fatal(err)
		}
		curatorAuthors = []int64{id}
		id, err = db.NewTagRepository(database).Create(ctx, &models.Tag{Name: "Curator Tag"})
		if err != nil {
			t.Fatal(err)
		}
		curatorTags = []int64{id}
	}
	if err := books.Update(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := books.SetBookAuthors(ctx, bookID, curatorAuthors); err != nil {
		t.Fatal(err)
	}
	if err := books.SetBookTags(ctx, bookID, curatorTags); err != nil {
		t.Fatal(err)
	}
	if existing {
		if _, err := database.Writer().ExecContext(ctx, "DELETE FROM calibre_source_keys WHERE book_id = ?", bookID); err != nil {
			t.Fatal(err)
		}
	}

	if err := service.DeleteLibrary(ctx, libraryID); err != nil {
		t.Fatal(err)
	}
	const revised = "revised EPUB bytes"
	if err := os.WriteFile(filepath.Join(root, "work", "book.epub"), []byte(revised), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, "UPDATE data SET uncompressed_size = ? WHERE book = 1", len(revised)); err != nil {
		t.Fatal(err)
	}
	_, reconnectedID := importSource()
	if reconnectedID != bookID {
		t.Fatalf("reconnecting the updated source mapped to book %d, want original book %d", reconnectedID, bookID)
	}
	retained, err := books.GetByID(ctx, reconnectedID)
	if err != nil || retained.Description != book.Description {
		t.Fatalf("reconnected book = %+v, %v, want curator description %q", retained, err, book.Description)
	}
	authors, err := books.GetBookAuthors(ctx, reconnectedID)
	if err != nil {
		t.Fatal(err)
	}
	var authorIDs []int64
	for _, author := range authors {
		authorIDs = append(authorIDs, author.AuthorID)
	}
	if !slices.Equal(authorIDs, curatorAuthors) {
		t.Fatalf("reconnected author IDs = %v, want %v", authorIDs, curatorAuthors)
	}
	tags, err := books.GetBookTags(ctx, reconnectedID)
	if err != nil || !slices.Equal(tags, curatorTags) {
		t.Fatalf("reconnected tag IDs = %v, %v, want %v", tags, err, curatorTags)
	}
	locations, managed, err := mappings.ListMediaLocations(ctx, bookID, "epub", "", "", 0)
	if err != nil || !managed || len(locations) != 1 || locations[0].Size != int64(len(revised)) {
		t.Fatalf("reconnected download = %+v, managed %t, %v, want one revised EPUB", locations, managed, err)
	}
}

package db

import (
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func calibreFieldContractFloat(v float64) *float64 { return &v }

func calibreFieldContractAuthors(names ...string) []CalibreSourceAuthor {
	authors := make([]CalibreSourceAuthor, 0, len(names))
	for _, name := range names {
		authors = append(authors, CalibreSourceAuthor{Name: name, Sort: name})
	}
	return authors
}

// Field ownership for the second Calibre sync: a mapped book's fields the
// curator never touched follow the source, fields both sides changed record
// a conflict, and a legacy mapping without a baseline adopts equal values
// and reports unequal ones — the same decision refreshMappedTitle makes for
// titles, on every dialect.
func TestCalibreMappedFieldOwnershipContract(t *testing.T) {
	runRepositoryContract(t, "calibre_field_ownership", func(t *testing.T, database *DB) {
		ctx := t.Context()
		repo := NewCalibreRepository(database)
		books := NewBookRepository(database)
		owner := &models.Library{Name: "Field ownership library"}
		if _, err := NewLibraryRepository(database).Create(ctx, owner); err != nil {
			t.Fatal(err)
		}
		source := &models.CalibreLibrary{OwnerLibraryID: owner.ID, Name: "Field ownership source", LibraryPath: t.TempDir(), IsActive: true}
		if _, err := repo.CreateLibrary(ctx, source); err != nil {
			t.Fatal(err)
		}
		newMappedBook := func(t *testing.T, title string, fields *string, seed func(*models.Book)) (*models.Book, *models.CalibreBookMapping) {
			t.Helper()
			book := &models.Book{LibraryID: owner.ID, Title: title, Source: "calibre", MediaType: models.MediaTypeDigital}
			if seed != nil {
				seed(book)
			}
			if _, err := books.Create(ctx, book); err != nil {
				t.Fatal(err)
			}
			mapping := &models.CalibreBookMapping{LibraryID: source.ID, CalibreBookID: book.ID, BookID: book.ID, SourceBookUUID: title + "-uuid", SourceFieldsBaseline: fields}
			if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
				t.Fatal(err)
			}
			return book, mapping
		}
		observed := func() CalibreSourceFields {
			return CalibreSourceFields{Observed: true}
		}
		linkAuthors := func(t *testing.T, bookID int64, names ...string) {
			t.Helper()
			for _, name := range names {
				var authorID int64
				//#nosec G701 -- fixed fixture SQL with bound author values
				if err := database.Writer().QueryRowContext(ctx,
					database.Dialect().RewritePlaceholders(`INSERT INTO authors (name, sort_name) VALUES (?, ?) RETURNING id`), name, name).Scan(&authorID); err != nil {
					//#nosec G701 -- fixed fixture SQL with a bound author name
					if err := database.Writer().QueryRowContext(ctx, database.Dialect().RewritePlaceholders(`SELECT id FROM authors WHERE name = ?`), name).Scan(&authorID); err != nil {
						t.Fatal(err)
					}
				}
				//#nosec G701 -- fixed fixture SQL with bound link values
				if _, err := database.Writer().ExecContext(ctx,
					database.Dialect().RewritePlaceholders(`INSERT INTO book_authors (book_id, author_id, role) VALUES (?, ?, 'author')`), bookID, authorID); err != nil {
					t.Fatal(err)
				}
			}
		}
		readBook := func(t *testing.T, bookID int64) *models.Book {
			t.Helper()
			book, err := books.GetByID(ctx, bookID)
			if err != nil {
				t.Fatal(err)
			}
			return book
		}
		authorsOf := func(t *testing.T, bookID int64) []string {
			t.Helper()
			//#nosec G701 -- fixed fixture SQL with a bound book ID
			rows, err := database.Reader().QueryContext(ctx,
				database.Dialect().RewritePlaceholders(`SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
				 WHERE ba.book_id = ? AND ba.role = 'author' ORDER BY a.name`), bookID)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var names []string
			for rows.Next() {
				var name string
				if err := rows.Scan(&name); err != nil {
					t.Fatal(err)
				}
				names = append(names, name)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			return names
		}
		linkTags := func(t *testing.T, bookID int64, names ...string) {
			t.Helper()
			for _, name := range names {
				var tagID int64
				//#nosec G701 -- fixed fixture SQL with a bound tag value
				if err := database.Writer().QueryRowContext(ctx,
					database.Dialect().RewritePlaceholders(`INSERT INTO tags (name) VALUES (?) RETURNING id`), name).Scan(&tagID); err != nil {
					//#nosec G701 -- fixed fixture SQL with a bound tag name
					if err := database.Writer().QueryRowContext(ctx, database.Dialect().RewritePlaceholders(`SELECT id FROM tags WHERE name = ?`), name).Scan(&tagID); err != nil {
						t.Fatal(err)
					}
				}
				//#nosec G701 -- fixed fixture SQL with bound link values
				if _, err := database.Writer().ExecContext(ctx,
					database.Dialect().RewritePlaceholders(`INSERT INTO book_tags (book_id, tag_id) VALUES (?, ?)`), bookID, tagID); err != nil {
					t.Fatal(err)
				}
			}
		}
		tagsOf := func(t *testing.T, bookID int64) []string {
			t.Helper()
			//#nosec G701 -- fixed fixture SQL with a bound book ID
			rows, err := database.Reader().QueryContext(ctx,
				database.Dialect().RewritePlaceholders(`SELECT t.name FROM book_tags bt JOIN tags t ON t.id = bt.tag_id
				 WHERE bt.book_id = ? ORDER BY t.name`), bookID)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var names []string
			for rows.Next() {
				var name string
				if err := rows.Scan(&name); err != nil {
					t.Fatal(err)
				}
				names = append(names, name)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			return names
		}

		t.Run("refresh follows untouched fields", func(t *testing.T) {
			baseline := `{"authors":["Ada Lovelace"],"rating":4.5,"description":"Imported","language":"en","publisher":"Imported Press","series":"Imported Series","seriesPosition":2}`
			book, mapping := newMappedBook(t, "Untouched fields", &baseline, func(b *models.Book) {
				rating, position := 4.5, float64(2)
				b.Rating, b.Description, b.Language = &rating, "Imported", "en"
				publisherID, err := books.UpsertPublisher(ctx, nil, "Imported Press")
				if err != nil {
					t.Fatal(err)
				}
				seriesID, err := books.UpsertSeries(ctx, nil, "Imported Series", "")
				if err != nil {
					t.Fatal(err)
				}
				b.PublisherID, b.SeriesID, b.SeriesPosition = &publisherID, &seriesID, &position
			})
			linkAuthors(t, book.ID, "Ada Lovelace")
			fields := observed()
			fields.Authors = calibreFieldContractAuthors("Ada Lovelace")
			fields.Rating = calibreFieldContractFloat(5)
			fields.Description = "Calibre edited"
			fields.Language = "de"
			fields.Publisher = "New Publisher"
			fields.Series = "New Series"
			fields.SeriesPosition = calibreFieldContractFloat(7)
			title, conflicts, _, changed, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
			if err != nil || len(conflicts) != 0 {
				t.Fatalf("refresh = conflicts %+v, changed %t, err %v, want clean field refresh", conflicts, changed, err)
			}
			if title.Updated {
				t.Fatal("title should not have changed")
			}
			got := readBook(t, book.ID)
			if got.Description != "Calibre edited" || got.Language != "de" || got.PublisherID == nil || got.SeriesID == nil {
				t.Fatalf("book fields = %+v, want the source's edited values", got)
			}
			if got.Rating == nil || *got.Rating != 5 {
				t.Fatalf("rating = %v, want 5", got.Rating)
			}
			if got.SeriesPosition == nil || *got.SeriesPosition != 7 {
				t.Fatalf("series position = %v, want 7", got.SeriesPosition)
			}
			if names := authorsOf(t, book.ID); len(names) != 1 || names[0] != "Ada Lovelace" {
				t.Fatalf("authors = %v, want the unchanged source set", names)
			}
			if got.UpdatedAt.Time.Equal(book.UpdatedAt.Time) {
				t.Fatal("the refreshed book kept its stale updated_at")
			}
		})

		t.Run("conflicts fields the curator touched", func(t *testing.T) {
			baseline := `{"rating":3,"description":"Imported","language":"en"}`
			book, mapping := newMappedBook(t, "Curated fields", &baseline, func(b *models.Book) {
				rating := float64(3)
				b.Rating, b.Description, b.Language = &rating, "Imported", "en"
			})
			book.Description = "Curator wrote this"
			if err := books.Update(ctx, book); err != nil {
				t.Fatal(err)
			}
			fields := observed()
			fields.Description = "Calibre rewrote it"
			fields.Rating = calibreFieldContractFloat(2)
			fields.Language = "en"
			title, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
			if err != nil || len(conflicts) != 1 {
				t.Fatalf("refresh = conflicts %+v, err %v, want exactly the description conflict", conflicts, err)
			}
			if conflicts[0].Field != models.CalibreFieldDescription ||
				conflicts[0].SourceValue != "Calibre rewrote it" || conflicts[0].CatalogValue != "Curator wrote this" {
				t.Fatalf("conflict = %+v, want the source and catalog descriptions", conflicts[0])
			}
			got := readBook(t, book.ID)
			if got.Description != "Curator wrote this" || title.Updated {
				t.Fatal("a conflicted field must keep the catalog's value")
			}
			// The rating had no catalog edit: the source wins it.
			gotRating := readBook(t, book.ID)
			if gotRating.Rating == nil || *gotRating.Rating != 2 {
				t.Fatalf("rating = %v, want the source's 2", gotRating.Rating)
			}
		})

		t.Run("adopts a legacy mapping's equal values and reports unequal ones", func(t *testing.T) {
			book, mapping := newMappedBook(t, "Legacy mapping", nil, func(b *models.Book) {
				b.Language = "en"
			})
			book.Language = "en"
			if err := books.Update(ctx, book); err != nil {
				t.Fatal(err)
			}
			linkAuthors(t, book.ID, "Legacy Author")
			fields := observed()
			fields.Authors = calibreFieldContractAuthors("Legacy Author")
			fields.Language = "en"
			fields.Publisher = "Legacy Publisher"
			title, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
			if err != nil || len(conflicts) != 1 || title.Updated {
				t.Fatalf("refresh = conflicts %+v, title %+v, err %v, want one publisher conflict", conflicts, title, err)
			}
			if conflicts[0].Field != models.CalibreFieldPublisher {
				t.Fatalf("conflict field = %q, want publisher", conflicts[0].Field)
			}
			if names := authorsOf(t, book.ID); len(names) != 1 || names[0] != "Legacy Author" {
				t.Fatalf("authors = %v, want the equal-value adoption", names)
			}
			var baseline string
			//#nosec G701 -- fixed fixture SQL with a bound mapping ID
			if err := database.Reader().QueryRowContext(ctx,
				database.Dialect().RewritePlaceholders(`SELECT source_fields_baseline FROM calibre_book_mappings WHERE id = ?`), mapping.ID).Scan(&baseline); err != nil || baseline == "" {
				t.Fatalf("adopted baseline = %q, err %v, want the observed JSON", baseline, err)
			}
		})

		t.Run("unobserved fields stay untouched", func(t *testing.T) {
			book, mapping := newMappedBook(t, "Unobserved fields", nil, nil)
			if _, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, CalibreSourceFields{}); err != nil || len(conflicts) != 0 {
				t.Fatalf("unobserved refresh = conflicts %+v, err %v", conflicts, err)
			}
		})

		t.Run("author identity survives a reorder and grows with new names", func(t *testing.T) {
			baseline := `{"authors":["Ada Lovelace","Grace Hopper"]}`
			book, mapping := newMappedBook(t, "Reordered authors", &baseline, nil)
			linkAuthors(t, book.ID, "Ada Lovelace", "Grace Hopper")
			fields := observed()
			fields.Authors = calibreFieldContractAuthors("Grace Hopper", "Ada Lovelace", "New Person")
			if _, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields); err != nil || len(conflicts) != 0 {
				t.Fatalf("reorder refresh = conflicts %+v, err %v, want a clean author update", conflicts, err)
			}
			names := authorsOf(t, book.ID)
			if len(names) != 3 {
				t.Fatalf("authors = %v, want the reordered set plus the new author", names)
			}
			var sortName *string
			if err := database.Reader().QueryRowContext(ctx,
				`SELECT sort_name FROM authors WHERE name = 'New Person'`).Scan(&sortName); err != nil || sortName == nil || *sortName != "New Person" {
				t.Fatalf("new author sort name = %v, err %v, want the source spelling", sortName, err)
			}
		})

		t.Run("tag identity survives a reorder and grows with new names", func(t *testing.T) {
			baseline := `{"tags":["Sci-Fi","Imported"]}`
			book, mapping := newMappedBook(t, "Reordered tags", &baseline, nil)
			linkTags(t, book.ID, "Imported", "Sci-Fi")
			fields := observed()
			fields.Tags = []string{"Space Opera", "Sci-Fi", "Imported"}
			if _, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields); err != nil || len(conflicts) != 0 {
				t.Fatalf("reorder refresh = conflicts %+v, err %v, want a clean tag update", conflicts, err)
			}
			names := tagsOf(t, book.ID)
			if len(names) != 3 || names[0] != "Imported" || names[2] != "Space Opera" {
				t.Fatalf("tags = %v, want the reordered set plus the new tag", names)
			}
		})

		t.Run("follows a source removal and an observed empty set", func(t *testing.T) {
			baseline := `{"tags":["Stale","Older"]}`
			book, mapping := newMappedBook(t, "Removed tags", &baseline, nil)
			linkTags(t, book.ID, "Stale", "Older")
			fields := observed()
			fields.Tags = []string{"Stale"}
			if _, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields); err != nil || len(conflicts) != 0 {
				t.Fatalf("removal refresh = conflicts %+v, err %v, want the removal applied", conflicts, err)
			}
			if names := tagsOf(t, book.ID); len(names) != 1 || names[0] != "Stale" {
				t.Fatalf("tags = %v, want only the surviving source tag", names)
			}
			fields.Tags = []string{}
			if _, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields); err != nil || len(conflicts) != 0 {
				t.Fatalf("empty-set refresh = conflicts %+v, err %v, want the links cleared", conflicts, err)
			}
			if names := tagsOf(t, book.ID); len(names) != 0 {
				t.Fatalf("tags = %v, want an observed empty source set to clear the links", names)
			}
		})

		t.Run("keeps curator-added tags without a conflict", func(t *testing.T) {
			baseline := `{"tags":["Imported"]}`
			book, mapping := newMappedBook(t, "Curated tags", &baseline, nil)
			linkTags(t, book.ID, "Imported", "Curator Pick")
			fields := observed()
			fields.Tags = []string{"Imported"}
			title, conflicts, fieldsUpdated, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
			if err != nil || len(conflicts) != 0 || title.Updated || fieldsUpdated {
				t.Fatalf("curator-only tags = conflicts %+v, updated %t/%t, err %v, want a quiet sync", conflicts, title.Updated, fieldsUpdated, err)
			}
			if names := tagsOf(t, book.ID); len(names) != 2 || names[0] != "Curator Pick" || names[1] != "Imported" {
				t.Fatalf("tags = %v, want the curator's tag kept", names)
			}
		})

		t.Run("conflicts when both sides edit tags", func(t *testing.T) {
			baseline := `{"tags":["Imported"]}`
			book, mapping := newMappedBook(t, "Tag conflict", &baseline, nil)
			linkTags(t, book.ID, "Imported", "Curator Pick")
			fields := observed()
			fields.Tags = []string{"Imported", "Source Pick"}
			_, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
			if err != nil || len(conflicts) != 1 {
				t.Fatalf("tag conflict refresh = conflicts %+v, err %v, want exactly the tags conflict", conflicts, err)
			}
			if conflicts[0].Field != models.CalibreFieldTags ||
				conflicts[0].SourceValue != "Imported\x00Source Pick" || conflicts[0].CatalogValue != "Curator Pick\x00Imported" {
				t.Fatalf("conflict = %+v, want the sorted set strings on both sides", conflicts[0])
			}
			if names := tagsOf(t, book.ID); len(names) != 2 {
				t.Fatalf("tags = %v, want the conflicted links kept", names)
			}
			// The stored baseline survives a conflict so the conflict keeps
			// reporting until the librarian reconciles the two sides.
			var baselineJSON string
			//#nosec G701 -- fixed fixture SQL with a bound mapping ID
			if err := database.Reader().QueryRowContext(ctx,
				database.Dialect().RewritePlaceholders(`SELECT source_fields_baseline FROM calibre_book_mappings WHERE id = ?`), mapping.ID).Scan(&baselineJSON); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(baselineJSON, `"tags":["Imported"]`) {
				t.Fatalf("baseline = %q, want the conflicted tags value preserved", baselineJSON)
			}
		})

		t.Run("reports an observed-empty set against a tags-less baseline instead of clearing", func(t *testing.T) {
			// A document without a tags key (a recovery path that seeded
			// the baseline while the tag read had failed, or any legacy
			// mapping) has no tags baseline: an observed empty source set
			// then REPORTS the difference like any legacy field instead
			// of silently clearing the links.
			baseline := `{"language":"en"}`
			book, mapping := newMappedBook(t, "Tags-less baseline", &baseline, nil)
			linkTags(t, book.ID, "Imported")
			fields := observed()
			fields.Tags = []string{}
			_, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
			if err != nil || len(conflicts) != 1 || conflicts[0].Field != models.CalibreFieldTags {
				t.Fatalf("empty set vs tags-less baseline = conflicts %+v, err %v, want one tags conflict", conflicts, err)
			}
			if names := tagsOf(t, book.ID); len(names) != 1 || names[0] != "Imported" {
				t.Fatalf("tags = %v, want the conflicted links kept", names)
			}
		})

		t.Run("skips tag ownership when the source tags were not observed", func(t *testing.T) {
			baseline := `{"tags":["Imported"]}`
			book, mapping := newMappedBook(t, "Unobserved tags", &baseline, nil)
			linkTags(t, book.ID, "Imported")
			fields := observed()
			fields.Tags = nil
			if _, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields); err != nil || len(conflicts) != 0 {
				t.Fatalf("nil-tags refresh = conflicts %+v, err %v, want tags skipped without a removal conflict", conflicts, err)
			}
			if names := tagsOf(t, book.ID); len(names) != 1 || names[0] != "Imported" {
				t.Fatalf("tags = %v, want the failed read to leave the links alone", names)
			}
		})

		t.Run("keeps a curator-only edit without a conflict", func(t *testing.T) {
			baseline := `{"language":"en","description":"Imported"}`
			book, mapping := newMappedBook(t, "Curator only", &baseline, func(b *models.Book) {
				b.Description, b.Language = "Imported", "en"
			})
			book.Language = "fr"
			if err := books.Update(ctx, book); err != nil {
				t.Fatal(err)
			}
			fields := observed()
			fields.Language = "en"
			fields.Description = "Imported"
			title, conflicts, fieldsUpdated, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
			if err != nil || len(conflicts) != 0 || title.Updated || fieldsUpdated {
				t.Fatalf("curator-only edit = conflicts %+v, updated %t/%t, err %v, want a quiet sync", conflicts, title.Updated, fieldsUpdated, err)
			}
			if got := readBook(t, book.ID); got.Language != "fr" {
				t.Fatalf("language = %q, want the curator's fr kept", got.Language)
			}
		})

		t.Run("clears a removed publisher and never clobbers a curated position", func(t *testing.T) {
			baseline := `{"publisher":"Imported Press","series":"Imported Series","seriesPosition":2}`
			book, mapping := newMappedBook(t, "Removals", &baseline, func(b *models.Book) {
				position := float64(2)
				b.Description, b.Language = "", ""
				publisherID, err := books.UpsertPublisher(ctx, nil, "Imported Press")
				if err != nil {
					t.Fatal(err)
				}
				seriesID, err := books.UpsertSeries(ctx, nil, "Imported Series", "")
				if err != nil {
					t.Fatal(err)
				}
				b.PublisherID, b.SeriesID, b.SeriesPosition = &publisherID, &seriesID, &position
			})
			// The curator moved the book to position 9 in Lit Ledger; Calibre
			// renamed the series and dropped the publisher.
			book.SeriesPosition = calibreFieldContractFloat(9)
			if err := books.Update(ctx, book); err != nil {
				t.Fatal(err)
			}
			fields := observed()
			fields.Publisher = ""
			fields.Series = "Renamed Series"
			fields.SeriesPosition = calibreFieldContractFloat(2)
			_, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
			if err != nil || len(conflicts) != 0 {
				t.Fatalf("removals = conflicts %+v, err %v, want a clean refresh that keeps the curated position", conflicts, err)
			}
			got := readBook(t, book.ID)
			if got.PublisherID != nil {
				t.Fatalf("publisher = %+v, want the removal applied", got.PublisherID)
			}
			if got.SeriesID == nil {
				t.Fatal("series reference should follow the renamed source")
			}
			if got.SeriesPosition == nil || *got.SeriesPosition != 9 {
				t.Fatalf("series position = %v, want the curated 9 untouched by the series refresh", got.SeriesPosition)
			}
		})

		t.Run("re-anchors an observed empty baseline when Calibre supplies the value", func(t *testing.T) {
			baseline := `{"publisher":"","rating":null,"description":"","language":"","series":"","seriesPosition":null,"authors":[]}`
			book, mapping := newMappedBook(t, "Empty then filled", &baseline, nil)
			fields := observed()
			fields.Publisher = "Now Published"
			if _, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields); err != nil || len(conflicts) != 0 {
				t.Fatalf("fill after empty baseline = conflicts %+v, err %v, want a clean refresh", conflicts, err)
			}
			if got := readBook(t, book.ID); got.PublisherID == nil {
				t.Fatal("publisher should have followed the source that filled it")
			}
		})

		t.Run("keeps reporting a conflict until the sides agree", func(t *testing.T) {
			baseline := `{"description":"Imported"}`
			book, mapping := newMappedBook(t, "Standing conflict", &baseline, func(b *models.Book) {
				b.Description = "Imported"
			})
			book.Description = "Curator wrote this"
			if err := books.Update(ctx, book); err != nil {
				t.Fatal(err)
			}
			fields := observed()
			fields.Description = "Calibre rewrote it"
			for range 2 {
				_, conflicts, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields)
				if err != nil || len(conflicts) != 1 {
					t.Fatalf("standing conflict round = conflicts %+v, err %v, want the same conflict every sync", conflicts, err)
				}
			}
			if got := readBook(t, book.ID); got.Description != "Curator wrote this" {
				t.Fatalf("description = %q, want the curator's value preserved across syncs", got.Description)
			}
		})

		t.Run("an unreadable baseline fails the refresh closed", func(t *testing.T) {
			book, mapping := newMappedBook(t, "Broken baseline", calibreFieldContractStrPtr("{not json"), nil)
			fields := observed()
			fields.Description = "anything"
			if _, _, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, source.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, fields); err == nil {
				t.Fatal("a corrupt baseline must fail the refresh, not silently rewrite fields")
			}
		})
	})
}

func calibreFieldContractStrPtr(s string) *string { return &s }

package services_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

func TestCalibreSyncRefreshesMappedTitles(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	services.WithBus(bus)(service)
	_, bookEvents, unsubscribe := bus.Subscribe([]string{eventbus.TopicBooks}, 8)
	t.Cleanup(unsubscribe)
	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{id: 1, title: "Original", relPath: "Original (1)"},
		{id: 2, title: "Local original", relPath: "Local original (2)", formats: []seedFormat{
			{format: "epub", name: "Original", content: "original bytes"},
		}},
	})
	source, err := sql.Open(db.DriverName(), filepath.Join(dir, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT;
		UPDATE books SET uuid = 'book-uuid-' || id`); err != nil {
		t.Fatal(err)
	}
	library, err := service.AddLibrary(ctx, "Title refresh", dir)
	if err != nil {
		t.Fatal(err)
	}
	run := func() *models.CalibreSyncLog {
		t.Helper()
		log, err := service.Sync(ctx, library.ID)
		if err != nil {
			t.Fatal(err)
		}
		return log
	}
	run()

	calibreRepo := db.NewCalibreRepository(database)
	bookRepo := db.NewBookRepository(database)
	book := func(calibreID int64) *models.Book {
		t.Helper()
		mapping, err := calibreRepo.GetBookMappingByCalibreID(ctx, library.ID, calibreID)
		if err != nil {
			t.Fatal(err)
		}
		book, err := bookRepo.GetByID(ctx, mapping.BookID)
		if err != nil {
			t.Fatal(err)
		}
		return book
	}
	changeSource := func(id int64, title string) {
		t.Helper()
		if _, err := source.ExecContext(ctx,
			"UPDATE books SET title = ?, last_modified = '2026-11-23' WHERE id = ?", title, id,
		); err != nil {
			t.Fatal(err)
		}
	}
	editCatalog := func(id int64, title string) {
		t.Helper()
		edited := book(id)
		edited.Title = title
		if err := bookRepo.Update(ctx, edited); err != nil {
			t.Fatal(err)
		}
	}

	changeSource(1, "Source correction")
	editCatalog(2, "Curator correction")
	log := run()
	if updated, kept := book(1).Title, book(2).Title; updated != "Source correction" || kept != "Curator correction" ||
		log.BooksAdded != 0 || log.BooksUpdated != 1 || log.BooksSkipped != 1 {
		t.Fatalf("repeat sync = titles %q and %q; added=%d updated=%d skipped=%d",
			updated, kept, log.BooksAdded, log.BooksUpdated, log.BooksSkipped)
	}
	select {
	case event := <-bookEvents:
		if event.Action != eventbus.ActionUpdated || !slices.ContainsFunc(event.Invalidate, func(key []string) bool {
			return slices.Equal(key, []string{"books"})
		}) {
			t.Fatalf("book event = %+v, want catalog invalidation", event)
		}
	default:
		t.Fatal("book title update did not invalidate the catalog")
	}

	changeSource(2, "Different source correction")
	wantConflict := models.CalibreTitleConflict{
		CalibreBookID: 2, BookID: book(2).ID,
		SourceTitle: "Different source correction", CatalogTitle: "Curator correction",
	}
	for range 2 {
		log = run()
		if log.BooksUpdated != 0 || log.BooksSkipped != 1 || len(log.TitleConflicts) != 1 ||
			log.TitleConflicts[0] != wantConflict || book(2).Title != wantConflict.CatalogTitle {
			t.Fatalf("divergent sync = %+v, catalog title %q", log, book(2).Title)
		}
		history, _, err := service.GetSyncHistory(ctx, library.ID, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(history) != 1 || history[0].ID != log.ID ||
			len(history[0].TitleConflicts) != 1 || history[0].TitleConflicts[0] != wantConflict {
			t.Fatalf("history did not persist the conflict: %+v", history)
		}
	}
	for range 5 {
		if _, err := calibreRepo.CreateSyncLog(ctx, &models.CalibreSyncLog{LibraryID: library.ID, Status: "failed"}); err != nil {
			t.Fatal(err)
		}
	}
	libraryDetails, err := service.GetLibrary(ctx, library.ID)
	if err != nil || len(libraryDetails.CurrentTitleConflicts) != 1 || libraryDetails.CurrentTitleConflicts[0] != wantConflict {
		t.Fatalf("current title conflict after failed runs = %+v, err=%v", libraryDetails, err)
	}

	changeSource(2, wantConflict.CatalogTitle)
	for range 2 {
		log = run()
		if log.BooksUpdated != 0 || log.BooksSkipped != 2 || len(log.TitleConflicts) != 0 {
			t.Fatalf("converged sync = %+v", log)
		}
	}
	changeSource(2, "After convergence")
	if log = run(); log.BooksUpdated != 1 || book(2).Title != "After convergence" {
		t.Fatalf("sync after establishing the new baseline = %+v, title %q", log, book(2).Title)
	}

	writer := database.Writer()
	if _, err := writer.ExecContext(ctx, `
		UPDATE calibre_book_mappings SET source_title_baseline = NULL WHERE library_id = ?`, library.ID); err != nil {
		t.Fatal(err)
	}
	changeSource(1, "Legacy disagreement")
	if log = run(); log.BooksUpdated != 0 || log.BooksSkipped != 1 || len(log.TitleConflicts) != 1 ||
		book(1).Title != "Source correction" {
		t.Fatalf("legacy sync = %+v, catalog title %q", log, book(1).Title)
	}

	// Fail after rewriting the book but before saving its new baseline.
	if _, err := writer.ExecContext(ctx, `
		CREATE TRIGGER fail_title_baseline BEFORE UPDATE OF source_title_baseline ON calibre_book_mappings
		FOR EACH ROW WHEN NEW.source_title_baseline = 'Retry correction'
		BEGIN SELECT RAISE(ABORT, 'injected title baseline failure'); END`); err != nil {
		t.Fatal(err)
	}
	changeSource(2, "Retry correction")
	failed, err := service.Sync(ctx, library.ID)
	if err == nil || failed == nil || failed.Status != "failed" || book(2).Title != "After convergence" {
		t.Fatalf("interrupted sync = %+v, err=%v, title %q", failed, err, book(2).Title)
	}
	if _, err := writer.ExecContext(ctx, `DROP TRIGGER fail_title_baseline`); err != nil {
		t.Fatal(err)
	}
	before := book(2)
	log = run()
	after := book(2)
	if log.BooksUpdated != 1 || log.BooksAdded != 0 || after.ID != before.ID || after.Title != "Retry correction" {
		t.Fatalf("retried sync = %+v, catalog title %q", log, after.Title)
	}
	if log = run(); log.BooksUpdated != 0 || !book(2).UpdatedAt.Time.Equal(after.UpdatedAt.Time) {
		t.Fatalf("unchanged repeat mutated the catalog: %+v", log)
	}

	replacementDir := t.TempDir()
	createTestCalibreDBWithFormats(t, replacementDir, []seedBookWithFormats{
		{id: 2, title: "Unrelated book", relPath: "Unrelated (2)", formats: []seedFormat{
			{format: "epub", name: "Unrelated", content: "unrelated bytes"},
		}},
	})
	replacement, err := sql.Open(db.DriverName(), filepath.Join(replacementDir, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = replacement.Close() })
	if _, err := replacement.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT DEFAULT 'unrelated-uuid'`); err != nil {
		t.Fatal(err)
	}
	library.LibraryPath = replacementDir
	if err := service.UpdateLibrary(ctx, library); err != nil {
		t.Fatal(err)
	}
	log = run()
	if log.BooksUpdated != 0 || len(log.TitleConflicts) != 1 ||
		!log.TitleConflicts[0].SourceIdentityChanged || book(2).Title != "Retry correction" {
		t.Fatalf("repointed sync = %+v, catalog title %q", log, book(2).Title)
	}
	versions, err := calibreRepo.ListVersionsForBook(ctx, book(2).ID)
	if err != nil || len(versions) != 1 {
		t.Fatalf("book has unrelated versions after repointing: %+v, err=%v", versions, err)
	}
	presence, err := calibreRepo.ListPresenceForLastCompletedSync(ctx, library.ID)
	if err != nil || len(presence) != 0 {
		t.Fatalf("latest presence contains an unattributed replacement: %+v, err=%v", presence, err)
	}
}

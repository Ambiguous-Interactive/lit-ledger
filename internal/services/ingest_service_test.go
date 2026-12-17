package services

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

func TestIngestLibraryScopeServiceDBContract(t *testing.T) {
	t.Parallel()

	runServiceDBContract(t, "ingest_library_scope", testIngestLibraryScope)
}

func testIngestLibraryScope(t *testing.T, database *db.DB) {
	t.Helper()

	ctx := context.Background()
	syncRepo := db.NewSyncRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	svc := NewIngestService(syncRepo, bookRepo, authorRepo)

	library := &models.Library{Name: "Ingest Service Scoped Library"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, library); err != nil {
		t.Fatalf("creating library: %v", err)
	}
	cfg := &models.EbookSyncConfig{
		LibraryID:    library.ID,
		Name:         "Scoped Ingest Config",
		Method:       "folder_watch",
		FolderPath:   "/srv/inbox/scoped",
		FilePatterns: "*.epub",
		IsActive:     true,
	}
	if _, err := syncRepo.CreateConfig(ctx, cfg); err != nil {
		t.Fatalf("creating sync config: %v", err)
	}

	tests := []struct {
		name      string
		wantLibID int64
		run       func() (*models.EbookSyncEvent, error)
	}{
		{
			name:      "webhook config scoped",
			wantLibID: library.ID,
			run: func() (*models.EbookSyncEvent, error) {
				return svc.ProcessWebhook(ctx, cfg.ID, "Scoped Webhook Book", "Author One", "epub", "/srv/inbox/scoped/webhook.epub")
			},
		},
		{
			name:      "folder watch config scoped",
			wantLibID: library.ID,
			run: func() (*models.EbookSyncEvent, error) {
				return svc.IngestFile(ctx, "/srv/inbox/scoped/file.epub", &IngestMetadata{
					Title:  "Scoped Folder Watch Book",
					Author: "Author Two",
				}, cfg.ID, "folder_watch")
			},
		},
		{
			name:      "webhook without config defaults",
			wantLibID: models.DefaultLibraryID,
			run: func() (*models.EbookSyncEvent, error) {
				return svc.ProcessWebhook(ctx, 0, "Default Webhook Book", "", "pdf", "/srv/inbox/default/webhook.pdf")
			},
		},
		{
			name:      "folder watch without config defaults",
			wantLibID: models.DefaultLibraryID,
			run: func() (*models.EbookSyncEvent, error) {
				return svc.IngestFile(ctx, "/srv/inbox/default/file.mobi", nil, 0, "folder_watch")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			evt, err := tt.run()
			if err != nil {
				t.Fatalf("ingest returned error: %v", err)
			}
			if evt.LibraryID != tt.wantLibID {
				t.Fatalf("event LibraryID = %d, want %d", evt.LibraryID, tt.wantLibID)
			}
			if evt.BookID == nil {
				t.Fatal("event BookID is nil, want linked book")
			}

			gotEvt, err := syncRepo.GetEvent(ctx, evt.ID)
			if err != nil {
				t.Fatalf("GetEvent(%d): %v", evt.ID, err)
			}
			if gotEvt.LibraryID != tt.wantLibID {
				t.Fatalf("stored event LibraryID = %d, want %d", gotEvt.LibraryID, tt.wantLibID)
			}

			book, err := bookRepo.GetByID(ctx, *evt.BookID)
			if err != nil {
				t.Fatalf("GetByID(book %d): %v", *evt.BookID, err)
			}
			if book.LibraryID != tt.wantLibID {
				t.Fatalf("book LibraryID = %d, want %d", book.LibraryID, tt.wantLibID)
			}
			assertIngestEventBookLibraryMatch(t, database, evt.ID, tt.wantLibID)
		})
	}
}

func TestIngestService_ConfigBackedIngestMissingConfigFailsClosed(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestDB(t)
	syncRepo := db.NewSyncRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	svc := NewIngestService(syncRepo, bookRepo, authorRepo)

	beforeEvents := countIngestRows(t, database, "ebook_sync_events")
	beforeBooks := countIngestRows(t, database, "books")
	missingConfigID := int64(987_654_321)

	if _, err := svc.ProcessWebhook(ctx, missingConfigID, "Missing Config Webhook", "", "epub", "/tmp/missing-webhook.epub"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("ProcessWebhook(missing config) error = %v, want ErrNotFound", err)
	}
	if _, err := svc.IngestFile(ctx, "/tmp/missing-file.epub", &IngestMetadata{Title: "Missing Config File"}, missingConfigID, "folder_watch"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("IngestFile(missing config) error = %v, want ErrNotFound", err)
	}

	if got := countIngestRows(t, database, "ebook_sync_events"); got != beforeEvents {
		t.Fatalf("ebook_sync_events count after missing-config ingests = %d, want unchanged %d", got, beforeEvents)
	}
	if got := countIngestRows(t, database, "books"); got != beforeBooks {
		t.Fatalf("books count after missing-config ingests = %d, want unchanged %d", got, beforeBooks)
	}
}

func TestIngestService_RetryAfterCompletionFailureCreatesOneBook(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestDB(t)
	syncRepo := db.NewSyncRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, bookEvents, unsubscribe := bus.Subscribe([]string{eventbus.TopicBooks}, 8)
	defer unsubscribe()
	svc := NewIngestService(syncRepo, bookRepo, authorRepo, WithBus(bus))
	beforeBooks := countIngestRows(t, database, "books")

	writer := database.Writer()
	if _, err := writer.ExecContext(ctx, `CREATE TRIGGER fail_ingest_completion
		BEFORE UPDATE OF status ON ebook_sync_events WHEN NEW.status = 'completed'
		BEGIN SELECT RAISE(ABORT, 'injected ingest completion failure'); END`); err != nil {
		t.Fatal(err)
	}
	const file = "/library/inbox/Retry.epub"
	evt, err := svc.ProcessWebhook(ctx, 0, "Retry", "Author", "epub", file)
	if err == nil || evt == nil {
		t.Fatalf("interrupted import = %+v, err = %v, want an event and an error", evt, err)
	}
	if got := countIngestRows(t, database, "books"); got != beforeBooks {
		t.Fatalf("interrupted import left %d books, want %d", got, beforeBooks)
	}
	select {
	case event := <-bookEvents:
		t.Fatalf("interrupted import published a catalog event: %+v", event)
	default:
	}
	failed, err := syncRepo.GetEvent(ctx, evt.ID)
	if err != nil || failed.Status != "failed" || failed.BookID != nil || failed.ErrorMessage == "" {
		t.Fatalf("stored interrupted import = %+v, err = %v, want failed without a linked book and with a diagnostic", failed, err)
	}
	if _, err := writer.ExecContext(ctx, `DROP TRIGGER fail_ingest_completion`); err != nil {
		t.Fatal(err)
	}

	retried, err := svc.ProcessWebhook(ctx, 0, "Retry", "Author", "epub", file)
	if err != nil || retried.Status != "completed" || retried.BookID == nil {
		t.Fatalf("retried import = %+v, err = %v, want a linked book", retried, err)
	}
	if got := countIngestRows(t, database, "books"); got != beforeBooks+1 {
		t.Fatalf("retry left %d books, want %d", got, beforeBooks+1)
	}
	assertIngestEventBookLibraryMatch(t, database, retried.ID, models.DefaultLibraryID)
	authors, err := bookRepo.GetBookAuthors(ctx, *retried.BookID)
	if err != nil || len(authors) != 1 {
		t.Fatalf("retried book authors = %+v, err = %v, want one author link", authors, err)
	}
	author, err := authorRepo.GetByID(ctx, authors[0].AuthorID)
	if err != nil || author.Name != "Author" {
		t.Fatalf("retried book author = %+v, err = %v, want the submitted author", author, err)
	}
}

func TestIngestService_CanceledImportRecordsFailure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestDB(t)
	syncRepo := db.NewSyncRepository(database)
	svc := NewIngestService(syncRepo, db.NewBookRepository(database), db.NewAuthorRepository(database))
	evt := &models.EbookSyncEvent{
		Source:   "folder_watch",
		FileName: "Interrupted.epub",
		Format:   "epub",
		Status:   "processing",
	}
	if _, err := syncRepo.CreateEvent(ctx, evt); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if result, err := svc.ingestBook(canceled, evt, "Interrupted", ""); !errors.Is(err, context.Canceled) || result.Status != "failed" {
		t.Fatalf("canceled import = %+v, err = %v, want failed and context canceled", result, err)
	}
	failed, err := syncRepo.GetEvent(ctx, evt.ID)
	if err != nil || failed.Status != "failed" || failed.BookID != nil || failed.CompletedAt == nil {
		t.Fatalf("stored canceled import = %+v, err = %v, want a finished failure without a book", failed, err)
	}
}

func TestIngestService_ReconcilesOnlyMatchingCompletedBook(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestDB(t)
	syncRepo := db.NewSyncRepository(database)
	bookRepo := db.NewBookRepository(database)
	svc := NewIngestService(syncRepo, bookRepo, db.NewAuthorRepository(database))
	evt, err := svc.ProcessWebhook(ctx, 0, "Committed", "", "epub", "/inbox/Committed.epub")
	if err != nil || evt.BookID == nil {
		t.Fatalf("committed import = %+v, err = %v", evt, err)
	}

	// The transaction committed, but the service did not receive confirmation.
	ingestErr := errors.New("commit response unavailable")
	pending := &models.EbookSyncEvent{ID: evt.ID, Status: "processing"}
	if err := svc.resolveIngestFailure(ctx, pending, *evt.BookID, ingestErr); err != nil {
		t.Fatalf("reconciling the matching completion: %v", err)
	}
	if err := svc.resolveIngestFailure(ctx, pending, *evt.BookID+1, ingestErr); !errors.Is(err, ingestErr) || errors.Is(err, db.ErrNotFound) {
		t.Fatalf("reconciling a different book = %v, want the original error class", err)
	}
	stored, err := syncRepo.GetEvent(ctx, evt.ID)
	if err != nil || stored.Status != "completed" || stored.BookID == nil || *stored.BookID != *evt.BookID {
		t.Fatalf("stored import = %+v, err = %v, want the original completed import", stored, err)
	}
}

func assertIngestEventBookLibraryMatch(t *testing.T, database *db.DB, eventID, wantLibID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		SELECT e.library_id, b.library_id
		FROM ebook_sync_events e
		JOIN books b ON b.id = e.book_id
		WHERE e.id = ?`)
	var eventLibraryID, bookLibraryID int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; eventID is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, eventID).Scan(&eventLibraryID, &bookLibraryID); err != nil {
		t.Fatalf("probing stored ingest event/book library ids for event %d: %v", eventID, err)
	}
	if eventLibraryID != wantLibID || bookLibraryID != wantLibID {
		t.Fatalf("stored ingest library mismatch for event %d: event.library_id=%d book.library_id=%d want both %d",
			eventID, eventLibraryID, bookLibraryID, wantLibID)
	}
}

func countIngestRows(t *testing.T, database *db.DB, table string) int64 {
	t.Helper()

	var query string
	switch table {
	case "books":
		query = "SELECT COUNT(*) FROM books"
	case "ebook_sync_events":
		query = "SELECT COUNT(*) FROM ebook_sync_events"
	default:
		t.Fatalf("unsupported ingest row count table %q", table)
	}
	var count int64
	//#nosec G701 -- query is selected from a fixed test-owned allowlist above and contains no caller-controlled text
	if err := database.Reader().QueryRowContext(context.Background(), query).Scan(&count); err != nil {
		t.Fatalf("counting %s: %v", table, err)
	}
	return count
}

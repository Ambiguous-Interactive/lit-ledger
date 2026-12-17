package db

import (
	"context"
	"testing"
)

func TestMigration042SyncEventTriggerRepairsEventAndBookLibrary(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	ctx := context.Background()
	if err := runMigrationsThrough(ctx, writer, "042_sync_library_scope.sql"); err != nil {
		t.Fatalf("runMigrationsThrough(042): %v", err)
	}

	now := int64(1_700_000_000_000)
	libRes, err := writer.ExecContext(ctx,
		`INSERT INTO libraries (name, created_at, updated_at) VALUES (?, ?, ?)`,
		"Migration 042 Sync Library", now, now)
	if err != nil {
		t.Fatalf("insert library: %v", err)
	}
	libraryID, err := libRes.LastInsertId()
	if err != nil {
		t.Fatalf("library LastInsertId: %v", err)
	}
	cfgRes, err := writer.ExecContext(ctx,
		`INSERT INTO ebook_sync_configs
		   (library_id, name, method, file_patterns, is_active, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		libraryID, "Migration 042 Config", "folder_watch", "*.epub", 1, now, now)
	if err != nil {
		t.Fatalf("insert sync config: %v", err)
	}
	configID, err := cfgRes.LastInsertId()
	if err != nil {
		t.Fatalf("config LastInsertId: %v", err)
	}
	bookRes, err := writer.ExecContext(ctx,
		`INSERT INTO books (library_id, title, source, media_type, created_at, updated_at)
		 VALUES (1, ?, 'ebook_sync', 'digital', ?, ?)`,
		"Migration 042 Ebook", now, now)
	if err != nil {
		t.Fatalf("insert default-library ebook_sync book: %v", err)
	}
	bookID, err := bookRes.LastInsertId()
	if err != nil {
		t.Fatalf("book LastInsertId: %v", err)
	}

	eventRes, err := writer.ExecContext(ctx,
		`INSERT INTO ebook_sync_events
		   (config_id, source, file_path, file_name, format, status, book_id, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		configID, "folder_watch", "/tmp/migration-042.epub", "migration-042.epub", "epub", "completed", bookID, now)
	if err != nil {
		t.Fatalf("insert old-binary sync event: %v", err)
	}
	eventID, err := eventRes.LastInsertId()
	if err != nil {
		t.Fatalf("event LastInsertId: %v", err)
	}

	var eventLibraryID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT library_id FROM ebook_sync_events WHERE id = ?`, eventID).Scan(&eventLibraryID); err != nil {
		t.Fatalf("select event library_id: %v", err)
	}
	if eventLibraryID != libraryID {
		t.Fatalf("event library_id = %d, want config library %d", eventLibraryID, libraryID)
	}
	var bookLibraryID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT library_id FROM books WHERE id = ?`, bookID).Scan(&bookLibraryID); err != nil {
		t.Fatalf("select book library_id: %v", err)
	}
	if bookLibraryID != libraryID {
		t.Fatalf("book library_id = %d, want event/config library %d", bookLibraryID, libraryID)
	}
}

func TestMigration042SyncEventBookAttachRepairsBookLibrary(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	ctx := context.Background()
	if err := runMigrationsThrough(ctx, writer, "042_sync_library_scope.sql"); err != nil {
		t.Fatalf("runMigrationsThrough(042): %v", err)
	}

	now := int64(1_700_000_000_000)
	libRes, err := writer.ExecContext(ctx,
		`INSERT INTO libraries (name, created_at, updated_at) VALUES (?, ?, ?)`,
		"Migration 042 Attach Library", now, now)
	if err != nil {
		t.Fatalf("insert library: %v", err)
	}
	libraryID, err := libRes.LastInsertId()
	if err != nil {
		t.Fatalf("library LastInsertId: %v", err)
	}
	cfgRes, err := writer.ExecContext(ctx,
		`INSERT INTO ebook_sync_configs
		   (library_id, name, method, file_patterns, is_active, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		libraryID, "Migration 042 Attach Config", "folder_watch", "*.epub", 1, now, now)
	if err != nil {
		t.Fatalf("insert sync config: %v", err)
	}
	configID, err := cfgRes.LastInsertId()
	if err != nil {
		t.Fatalf("config LastInsertId: %v", err)
	}

	eventRes, err := writer.ExecContext(ctx,
		`INSERT INTO ebook_sync_events
		   (config_id, source, file_path, file_name, format, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		configID, "folder_watch", "/tmp/migration-042-attach.epub", "migration-042-attach.epub", "epub", "processing", now)
	if err != nil {
		t.Fatalf("insert old-binary sync event without book: %v", err)
	}
	eventID, err := eventRes.LastInsertId()
	if err != nil {
		t.Fatalf("event LastInsertId: %v", err)
	}

	var eventLibraryID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT library_id FROM ebook_sync_events WHERE id = ?`, eventID).Scan(&eventLibraryID); err != nil {
		t.Fatalf("select event library_id: %v", err)
	}
	if eventLibraryID != libraryID {
		t.Fatalf("event library_id after insert = %d, want config library %d", eventLibraryID, libraryID)
	}

	bookRes, err := writer.ExecContext(ctx,
		`INSERT INTO books (library_id, title, source, media_type, created_at, updated_at)
		 VALUES (1, ?, 'ebook_sync', 'digital', ?, ?)`,
		"Migration 042 Attached Ebook", now, now)
	if err != nil {
		t.Fatalf("insert default-library ebook_sync book: %v", err)
	}
	bookID, err := bookRes.LastInsertId()
	if err != nil {
		t.Fatalf("book LastInsertId: %v", err)
	}

	if _, err := writer.ExecContext(ctx,
		`UPDATE ebook_sync_events SET book_id = ?, status = 'completed' WHERE id = ?`,
		bookID, eventID); err != nil {
		t.Fatalf("attach old-binary sync event book: %v", err)
	}

	var bookLibraryID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT library_id FROM books WHERE id = ?`, bookID).Scan(&bookLibraryID); err != nil {
		t.Fatalf("select book library_id: %v", err)
	}
	if bookLibraryID != libraryID {
		t.Fatalf("book library_id after event book attach = %d, want event/config library %d", bookLibraryID, libraryID)
	}
}

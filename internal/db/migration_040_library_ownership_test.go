package db

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const migration040Name = "040_library_ownership.sql"

func TestMigration040BackfillsOwnershipAndRepairsLegacyInserts(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	runSQLiteMigrationsBefore(t, ctx, writer, migration040Name)

	now := int64(1_800_000_000_000)
	bookID := insertMigration040LegacyBook(t, ctx, writer, "migration-040-legacy-book", "migration-040-work-key", now)
	sourceConfigID := insertMigration040LegacySourceConfig(t, ctx, writer)
	importHistoryID := insertMigration040LegacyImportHistory(t, ctx, writer, now)
	calibreLibraryID := insertMigration040LegacyCalibreLibrary(t, ctx, writer, now)

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration040Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration040Name, err)
	}

	assertMigration040Int64(t, writer, `SELECT library_id FROM books WHERE id = ?`, bookID, models.DefaultLibraryID)
	assertMigration040Int64(t, writer, `SELECT library_id FROM source_configs WHERE id = ?`, sourceConfigID, models.DefaultLibraryID)
	assertMigration040Int64(t, writer, `SELECT library_id FROM import_history WHERE id = ?`, importHistoryID, models.DefaultLibraryID)
	assertMigration040Int64(t, writer, `SELECT owner_library_id FROM calibre_libraries WHERE id = ?`, calibreLibraryID, models.DefaultLibraryID)

	legacyAfterBookID := insertMigration040LegacyBook(t, ctx, writer, "migration-040-post-trigger-book", "migration-040-post-trigger-work-key", now+1)
	legacyAfterSourceConfigID := insertMigration040LegacySourceConfigWithLabel(t, ctx, writer, "post-trigger")
	legacyAfterImportHistoryID := insertMigration040LegacyImportHistory(t, ctx, writer, now+1)
	legacyAfterCalibreLibraryID := insertMigration040LegacyCalibreLibraryWithPath(t, ctx, writer, "/tmp/migration-040-post-trigger", now+1)

	assertMigration040Int64(t, writer, `SELECT library_id FROM books WHERE id = ?`, legacyAfterBookID, models.DefaultLibraryID)
	assertMigration040Int64(t, writer, `SELECT library_id FROM source_configs WHERE id = ?`, legacyAfterSourceConfigID, models.DefaultLibraryID)
	assertMigration040Int64(t, writer, `SELECT library_id FROM import_history WHERE id = ?`, legacyAfterImportHistoryID, models.DefaultLibraryID)
	assertMigration040Int64(t, writer, `SELECT owner_library_id FROM calibre_libraries WHERE id = ?`, legacyAfterCalibreLibraryID, models.DefaultLibraryID)

	if _, err := writer.ExecContext(ctx, `
		INSERT INTO books (title, source, media_type, work_key, created_at, updated_at)
		VALUES (?, 'manual', 'unknown', ?, ?, ?)`,
		"migration-040-duplicate-default-library", "migration-040-work-key", now+2, now+2); err == nil {
		t.Fatal("legacy duplicate work_key insert in the default library succeeded, want UNIQUE failure")
	}

	libraryID := insertMigration040Library(t, ctx, writer, "Migration 040 Second Library", now+3)
	if _, err := writer.ExecContext(ctx, `
		INSERT INTO books (library_id, title, source, media_type, work_key, created_at, updated_at)
		VALUES (?, ?, 'manual', 'unknown', ?, ?, ?)`,
		libraryID, "migration-040-second-library-book", "migration-040-work-key", now+3, now+3); err != nil {
		t.Fatalf("same work_key in a second library should be allowed: %v", err)
	}

	if _, err := writer.ExecContext(ctx, `
		INSERT INTO source_configs (source_id, label, settings, enabled)
		VALUES ('librarything', 'shared-label', '{}', 1)`); err != nil {
		t.Fatalf("default-library source config insert: %v", err)
	}
	if _, err := writer.ExecContext(ctx, `
		INSERT INTO source_configs (library_id, source_id, label, settings, enabled)
		VALUES (?, 'librarything', 'shared-label', '{}', 1)`, libraryID); err != nil {
		t.Fatalf("same source config label in another library should be allowed: %v", err)
	}
	if _, err := writer.ExecContext(ctx, `
		INSERT INTO source_configs (library_id, source_id, label, settings, enabled)
		VALUES (?, 'librarything', 'shared-label', '{}', 1)`, libraryID); err == nil {
		t.Fatal("same source config label in the same library succeeded, want UNIQUE failure")
	}
}

func runSQLiteMigrationsBefore(t *testing.T, ctx context.Context, writer *sql.DB, beforeName string) {
	t.Helper()

	if err := createMigrationsTableWithDialect(ctx, writer, dialect.NewSQLite()); err != nil {
		t.Fatalf("createMigrationsTableWithDialect returned error: %v", err)
	}
	names, err := migrationNames(migrationFS, "migrations")
	if err != nil {
		t.Fatalf("migrationNames(sqlite) returned error: %v", err)
	}
	for _, name := range names {
		if name >= beforeName {
			break
		}
		if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", name); err != nil {
			t.Fatalf("running migration %q returned error: %v", name, err)
		}
	}
}

func insertMigration040LegacyBook(t *testing.T, ctx context.Context, writer *sql.DB, title, workKey string, now int64) int64 {
	t.Helper()

	var id int64
	if err := writer.QueryRowContext(ctx, `
		INSERT INTO books (title, source, media_type, work_key, created_at, updated_at)
		VALUES (?, 'manual', 'unknown', ?, ?, ?)
		RETURNING id`,
		title, workKey, now, now).Scan(&id); err != nil {
		t.Fatalf("seeding legacy book %q: %v", title, err)
	}
	return id
}

func insertMigration040LegacySourceConfig(t *testing.T, ctx context.Context, writer *sql.DB) int64 {
	t.Helper()

	return insertMigration040LegacySourceConfigWithLabel(t, ctx, writer, "legacy")
}

func insertMigration040LegacySourceConfigWithLabel(t *testing.T, ctx context.Context, writer *sql.DB, label string) int64 {
	t.Helper()

	var id int64
	if err := writer.QueryRowContext(ctx, `
		INSERT INTO source_configs (source_id, label, settings, enabled)
		VALUES ('librarything', ?, '{}', 1)
		RETURNING id`,
		label).Scan(&id); err != nil {
		t.Fatalf("seeding legacy source_config %q: %v", label, err)
	}
	return id
}

func insertMigration040LegacyImportHistory(t *testing.T, ctx context.Context, writer *sql.DB, now int64) int64 {
	t.Helper()

	var id int64
	if err := writer.QueryRowContext(ctx, `
		INSERT INTO import_history (source, filename, record_count, imported_at, status)
		VALUES ('librarything', ?, 1, ?, 'completed')
		RETURNING id`,
		"migration-040.tsv", now).Scan(&id); err != nil {
		t.Fatalf("seeding legacy import_history: %v", err)
	}
	return id
}

func insertMigration040LegacyCalibreLibrary(t *testing.T, ctx context.Context, writer *sql.DB, now int64) int64 {
	t.Helper()

	return insertMigration040LegacyCalibreLibraryWithPath(t, ctx, writer, "/tmp/migration-040-legacy", now)
}

func insertMigration040LegacyCalibreLibraryWithPath(t *testing.T, ctx context.Context, writer *sql.DB, path string, now int64) int64 {
	t.Helper()

	var id int64
	if err := writer.QueryRowContext(ctx, `
		INSERT INTO calibre_libraries (name, library_path, is_active, created_at, updated_at)
		VALUES (?, ?, 1, ?, ?)
		RETURNING id`,
		"Migration 040 "+path, path, now, now).Scan(&id); err != nil {
		t.Fatalf("seeding legacy calibre_libraries row %q: %v", path, err)
	}
	return id
}

func insertMigration040Library(t *testing.T, ctx context.Context, writer *sql.DB, name string, now int64) int64 {
	t.Helper()

	var id int64
	if err := writer.QueryRowContext(ctx, `
		INSERT INTO libraries (name, created_at, updated_at)
		VALUES (?, ?, ?)
		RETURNING id`,
		name, now, now).Scan(&id); err != nil {
		t.Fatalf("seeding library %q: %v", name, err)
	}
	return id
}

func assertMigration040Int64(t *testing.T, writer *sql.DB, query string, id, want int64) {
	t.Helper()

	var got int64
	if err := writer.QueryRow(query, id).Scan(&got); err != nil {
		t.Fatalf("querying ownership value with %q id=%d: %v", query, id, err)
	}
	if got != want {
		t.Fatalf("ownership value for id %d = %d, want %d", id, got, want)
	}
}

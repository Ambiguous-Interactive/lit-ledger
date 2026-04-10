package db

import (
	"context"
	"path/filepath"
	"testing"
)

// newTestDB is a test helper that creates a fresh SQLite database for testing.
func newTestDB(t *testing.T) *DB {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "migrate-test.db")
	database, err := NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})
	return database
}

func TestRunMigrationsCreatesSchemaTable(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()

	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	// Verify schema_migrations table exists.
	var tableName string
	err := writer.QueryRow(
		"SELECT name FROM sqlite_master WHERE type='table' AND name='schema_migrations'",
	).Scan(&tableName)
	if err != nil {
		t.Fatalf("schema_migrations table not found: %v", err)
	}
	if tableName != "schema_migrations" {
		t.Errorf("table name = %q, want %q", tableName, "schema_migrations")
	}
}

func TestRunMigrationsIdempotent(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()

	// Run migrations twice; the second call should be a no-op.
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() first call returned unexpected error: %v", err)
	}
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() second call returned unexpected error: %v", err)
	}
}

func TestRunMigrationsAppliesAllFiles(t *testing.T) {
	t.Parallel()

	// The embedded migrations directory contains real migration SQL files.
	// RunMigrations should apply all of them successfully.
	database := newTestDB(t)
	writer := database.Writer()

	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	// Verify all migrations were recorded.
	var count int
	if err := writer.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("counting migrations: %v", err)
	}
	if count != 11 {
		t.Errorf("migration count = %d, want 11", count)
	}
}

func TestRunMigrationsRecordsMigrations(t *testing.T) {
	t.Parallel()

	// This test verifies that all SQL files in the embedded migrations directory
	// are recorded in schema_migrations after running.
	database := newTestDB(t)
	writer := database.Writer()

	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	applied, err := appliedMigrations(context.Background(), writer)
	if err != nil {
		t.Fatalf("appliedMigrations() returned unexpected error: %v", err)
	}

	// We expect all eleven migration files to be recorded.
	if len(applied) != 11 {
		t.Errorf("applied migrations count = %d, want 11", len(applied))
	}
	expectedMigrations := []string{
		"001_initial_schema.sql",
		"002_seed_categories.sql",
		"003_backup_history.sql",
		"004_calibre_sync.sql",
		"005_llm_embeddings.sql",
		"006_ebook_sync.sql",
		"007_mega_library_backup.sql",
		"008_notifications.sql",
		"009_user_reviews_ratings.sql",
		"010_push_subscriptions.sql",
		"011_device_registrations.sql",
	}
	for _, name := range expectedMigrations {
		if !applied[name] {
			t.Errorf("%s was not recorded as applied", name)
		}
	}
}

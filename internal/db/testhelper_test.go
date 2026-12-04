package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

var migratedSQLiteFixture = sync.OnceValues(snapshotMigratedSQLite)

// newTestDBWithMigrations opens a private copy of the fully migrated database.
func newTestDBWithMigrations(t *testing.T) *DB {
	t.Helper()
	data, err := migratedSQLiteFixture()
	if err != nil {
		t.Fatalf("preparing migrated SQLite fixture: %v", err)
	}
	path := filepath.Join(t.TempDir(), "migrate-test.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("writing migrated SQLite fixture: %v", err)
	}
	return openTestDB(t, path)
}

func snapshotMigratedSQLite() (data []byte, err error) {
	dir, err := os.MkdirTemp("", "lit-ledger-db-fixture-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()
	path := filepath.Join(dir, "fixture.db")
	database, err := NewDB(path, 1)
	if err != nil {
		return nil, err
	}
	migrateErr := RunMigrations(context.Background(), database.Writer())
	if err := errors.Join(migrateErr, database.Close()); err != nil {
		return nil, err
	}
	// Closing the last connection checkpoints WAL. Check that the main file
	// can be copied on its own before passing its bytes to other tests.
	wal, err := os.Stat(path + "-wal")
	if err == nil && wal.Size() != 0 {
		return nil, fmt.Errorf("SQLite fixture WAL still has %d bytes after close", wal.Size())
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return os.ReadFile(path)
}

func TestMigratedSQLiteFixtureIsolated(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	first := newTestDBWithMigrations(t)
	if _, err := first.Writer().ExecContext(ctx, `CREATE TABLE fixture_marker (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("creating marker in the first database: %v", err)
	}

	second := newTestDBWithMigrations(t)
	var migrations int
	if err := second.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrations); err != nil {
		t.Fatalf("reading migrations in the second database: %v", err)
	}
	if want := expectedSQLiteMigrationCount(t); migrations != want {
		t.Errorf("migration count = %d, want %d", migrations, want)
	}
	var markers int
	if err := second.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE name = 'fixture_marker'`).Scan(&markers); err != nil {
		t.Fatalf("checking marker in the second database: %v", err)
	}
	if markers != 0 {
		t.Errorf("marker tables in the second database = %d, want 0", markers)
	}
}

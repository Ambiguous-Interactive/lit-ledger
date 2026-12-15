package services

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

var serviceSQLiteFixture struct {
	once sync.Once
	data []byte
	err  error
}

// OpenSQLiteTestFixture gives each test a private database without serializing
// every setup on the migration lock.
func OpenSQLiteTestFixture(t *testing.T, name string) *db.DB {
	t.Helper()
	serviceSQLiteFixture.once.Do(func() {
		path := filepath.Join(t.TempDir(), "service-schema.db")
		serviceSQLiteFixture.data, serviceSQLiteFixture.err = snapshotServiceSchema(path)
	})
	if serviceSQLiteFixture.err != nil || len(serviceSQLiteFixture.data) == 0 {
		t.Fatalf("preparing migrated service fixture: %v", serviceSQLiteFixture.err)
	}

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, serviceSQLiteFixture.data, 0o600); err != nil {
		t.Fatalf("writing service fixture: %v", err)
	}
	database, err := db.NewDB(path, 1)
	if err != nil {
		t.Fatalf("opening service fixture: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("closing service fixture: %v", err)
		}
	})
	return database
}

func snapshotServiceSchema(path string) ([]byte, error) {
	database, err := db.NewDB(path, 1)
	if err != nil {
		return nil, err
	}
	migrateErr := db.RunMigrations(context.Background(), database.Writer())
	// SQLite checkpoints WAL when the last connection closes. Check that the
	// main file is self-contained before saving its bytes for independent copies.
	if err := errors.Join(migrateErr, database.Close()); err != nil {
		return nil, err
	}
	wal, err := os.Stat(path + "-wal")
	if err == nil && wal.Size() != 0 {
		return nil, fmt.Errorf("service fixture WAL still has %d bytes after close", wal.Size())
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return os.ReadFile(path)
}

func TestServiceSQLiteFixtureIsolated(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	first := OpenSQLiteTestFixture(t, "catalog.db")
	var migrations int
	if err := first.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrations); err != nil || migrations == 0 {
		t.Fatalf("applied migrations = %d, err = %v", migrations, err)
	}
	if _, err := first.Writer().ExecContext(ctx, `CREATE TABLE fixture_marker (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	second := OpenSQLiteTestFixture(t, "catalog.db")
	var markers int
	if err := second.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE name = 'fixture_marker'`).Scan(&markers); err != nil || markers != 0 {
		t.Fatalf("marker tables in another fixture = %d, err = %v", markers, err)
	}
}

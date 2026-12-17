package api_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

var (
	apiSQLiteFixture     = sync.OnceValues(snapshotAPISQLite)
	apiSQLiteFixtureCopy sync.Mutex
)

func openAPITestDB(t *testing.T, path string) *db.DB {
	t.Helper()
	prepared, err := copyAPISQLiteFixture(path)
	if err != nil {
		t.Fatalf("preparing API test database: %v", err)
	}
	database, err := db.NewDB(path, 1)
	if err != nil {
		t.Fatalf("opening API test database: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("closing API test database: %v", err)
		}
	})
	// Restart and restore tests pass an existing database and exercise the
	// same idempotent migration path as an ordinary startup.
	if !prepared {
		if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
			t.Fatalf("migrating API test database: %v", err)
		}
	}
	return database
}

func copyAPISQLiteFixture(path string) (bool, error) {
	if !isNativeAPISQLitePath(path) || !isNativeAPISQLitePath(filepath.Clean(os.TempDir())) {
		return false, nil
	}
	apiSQLiteFixtureCopy.Lock()
	defer apiSQLiteFixtureCopy.Unlock()
	// Let SQLite handle existing files, including journals left without a main
	// file. A seeded main file could cause it to replay an orphaned WAL.
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	data, err := apiSQLiteFixture()
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return false, errors.Join(err, os.Remove(path))
	}
	return true, nil
}

func isNativeAPISQLitePath(path string) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	resolved, err := db.ResolveLocalDBPath(db.BuildFileURI(path))
	return err == nil && filepath.Clean(resolved) == path
}

func snapshotAPISQLite() (data []byte, err error) {
	dir, err := os.MkdirTemp(filepath.Clean(os.TempDir()), "lit-ledger-api-fixture-*")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	path := filepath.Join(dir, "catalog.db")
	database, err := db.NewDB(path, 1)
	if err != nil {
		return nil, err
	}
	migrateErr := db.RunMigrations(context.Background(), database.Writer())
	if err := errors.Join(migrateErr, database.Close()); err != nil {
		return nil, err
	}
	// Closing the last connection checkpoints SQLite's WAL. Copy only a
	// self-contained database so every test gets the complete migration state.
	if wal, err := os.Stat(path + "-wal"); err == nil && wal.Size() != 0 {
		return nil, fmt.Errorf("API fixture WAL contains %d bytes after close", wal.Size())
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return os.ReadFile(path)
}

func TestAPISQLiteFixtureKeepsExistingCatalogAndIsolatesCopies(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "catalog.db")
	first := openAPITestDB(t, path)
	if _, err := first.Writer().ExecContext(t.Context(), `CREATE TABLE api_fixture_marker (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	fresh := openAPITestDB(t, filepath.Join(t.TempDir(), "catalog.db"))
	reopened := openAPITestDB(t, path)
	for _, tc := range []struct {
		name string
		db   *db.DB
		want int
	}{
		{name: "fresh", db: fresh, want: 0},
		{name: "reopened", db: reopened, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var markers int
			if err := tc.db.Reader().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM sqlite_schema WHERE name = 'api_fixture_marker'`).Scan(&markers); err != nil || markers != tc.want {
				t.Fatalf("marker tables = %d, want %d: %v", markers, tc.want, err)
			}
		})
	}
}

func TestAPISQLiteFixtureLeavesOrphanedCompanionsForSQLite(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		t.Run(suffix, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "catalog.db")
			companion := path + suffix
			if err := os.WriteFile(companion, []byte("companion"), 0o600); err != nil {
				t.Fatal(err)
			}
			if copied, err := copyAPISQLiteFixture(path); copied || err != nil {
				t.Fatalf("copy with existing %s = %t, %v", suffix, copied, err)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("main database should remain absent: %v", err)
			}
			if data, err := os.ReadFile(companion); err != nil || string(data) != "companion" {
				t.Fatalf("companion changed: %q, %v", data, err)
			}
		})
	}
}

func TestAPISQLiteFixtureCopiesFreshDatabase(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "catalog.db")
	if !isNativeAPISQLitePath(path) || !isNativeAPISQLitePath(filepath.Clean(os.TempDir())) {
		t.Skip("temporary directory does not round-trip through SQLite's file URI")
	}
	if copied, err := copyAPISQLiteFixture(path); !copied || err != nil {
		t.Fatalf("copy to a fresh path = %t, %v", copied, err)
	}
}

func TestAPISQLiteFixtureMigratesNormalizedPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses a backslash as a path separator")
	}
	t.Parallel()
	path := filepath.Join(t.TempDir(), `literal\slash`, "catalog.db")
	resolved, err := db.ResolveLocalDBPath(db.BuildFileURI(path))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o700); err != nil {
		t.Fatal(err)
	}
	database := openAPITestDB(t, path)
	var migrations int
	if err := database.Reader().QueryRowContext(t.Context(), `SELECT COUNT(*) FROM schema_migrations`).Scan(&migrations); err != nil || migrations == 0 {
		t.Fatalf("normalized database migrations = %d, %v", migrations, err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fixture was written to the literal path: %v", err)
	}
}

func TestAPISQLiteFixtureSkipsNonNativeTempRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses a backslash as a path separator")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", filepath.Join(dir, `literal\slash`))
	if copied, err := copyAPISQLiteFixture(filepath.Join(dir, "catalog.db")); copied || err != nil {
		t.Fatalf("copy with non-native temporary root = %t, %v", copied, err)
	}
}

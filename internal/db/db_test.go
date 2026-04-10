package db

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func assertOwnerOnlyDirMode(t *testing.T, dir string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		return
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat(%q) returned error: %v", dir, err)
	}

	perm := info.Mode().Perm()
	if perm&0o077 != 0 {
		t.Fatalf("directory %q mode = %04o, want owner-only permissions", dir, perm)
	}
}

func TestNewDB(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := NewDB(dbPath, 4)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	if database.Writer() == nil {
		t.Error("Writer() returned nil")
	}
	if database.Reader() == nil {
		t.Error("Reader() returned nil")
	}
}

func TestNewDBCreatesMissingParentDirectory(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dbPath := filepath.Join(root, "nested", "deeper", "test.db")
	dbDir := filepath.Dir(dbPath)

	if _, err := os.Stat(dbDir); !os.IsNotExist(err) {
		t.Fatalf("expected %q to not exist before NewDB, err=%v", dbDir, err)
	}

	database, err := NewDB(dbPath, 2)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	info, err := os.Stat(dbDir)
	if err != nil {
		t.Fatalf("expected db parent %q to exist after NewDB: %v", dbDir, err)
	}
	if !info.IsDir() {
		t.Fatalf("expected %q to be a directory", dbDir)
	}
	assertOwnerOnlyDirMode(t, dbDir)
}

func TestNewDBWriterPoolHasOneConnection(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := NewDB(dbPath, 4)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	stats := database.Writer().Stats()
	if stats.MaxOpenConnections != 1 {
		t.Errorf("writer MaxOpenConnections = %d, want 1", stats.MaxOpenConnections)
	}
}

func TestNewDBReaderPoolSize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		readers int
	}{
		{name: "1 reader", readers: 1},
		{name: "4 readers", readers: 4},
		{name: "8 readers", readers: 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dbPath := filepath.Join(t.TempDir(), "test.db")
			database, err := NewDB(dbPath, tt.readers)
			if err != nil {
				t.Fatalf("NewDB(%d readers) returned unexpected error: %v", tt.readers, err)
			}
			t.Cleanup(func() {
				if err := database.Close(); err != nil {
					t.Errorf("Close() returned unexpected error: %v", err)
				}
			})

			stats := database.Reader().Stats()
			if stats.MaxOpenConnections != tt.readers {
				t.Errorf("reader MaxOpenConnections = %d, want %d", stats.MaxOpenConnections, tt.readers)
			}
		})
	}
}

func TestNewDBPragmasApplied(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := NewDB(dbPath, 2)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	// Verify WAL journal mode on the reader pool.
	var journalMode string
	if err := database.Reader().QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("querying journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Errorf("journal_mode = %q, want %q", journalMode, "wal")
	}

	// Verify foreign keys are enabled.
	var foreignKeys int
	if err := database.Reader().QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("querying foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Errorf("foreign_keys = %d, want 1", foreignKeys)
	}

	// Verify busy_timeout.
	var busyTimeout int
	if err := database.Reader().QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("querying busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busyTimeout)
	}
}

func TestNewDBInvalidPath(t *testing.T) {
	t.Parallel()

	// sql.Open succeeds lazily; the error surfaces on first Ping.
	// Use a path under a non-existent directory so the file cannot be created.
	dbPath := "/nonexistent/deeply/nested/dir/test.db"
	database, err := NewDB(dbPath, 2)
	if err != nil {
		// Some drivers return errors on Open; that's fine.
		return
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	// The real validation happens when we try to use the connection.
	if err := database.Writer().Ping(); err == nil {
		t.Fatal("Writer().Ping() with invalid path should return error")
	}
}

func TestNewDBReturnsDiagnosticWhenParentPathIsInvalid(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("creating blocker file: %v", err)
	}

	_, err := NewDB(filepath.Join(blocker, "nested", "test.db"), 1)
	if err == nil {
		t.Fatal("NewDB() expected error when parent path cannot be created")
	}
	if !strings.Contains(err.Error(), "creating database parent directory") {
		t.Fatalf("NewDB() error = %q, want parent directory diagnostic", err.Error())
	}
}

func TestClose(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := NewDB(dbPath, 2)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}

	// Ping both pools to ensure connections are established.
	if err := database.Writer().Ping(); err != nil {
		t.Fatalf("Writer().Ping() error: %v", err)
	}
	if err := database.Reader().Ping(); err != nil {
		t.Fatalf("Reader().Ping() error: %v", err)
	}

	if err := database.Close(); err != nil {
		t.Errorf("Close() returned unexpected error: %v", err)
	}
}

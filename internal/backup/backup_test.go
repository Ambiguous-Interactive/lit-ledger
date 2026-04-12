package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dbpkg "github.com/wallstop/lit-ledger/internal/db"
)

// newTestDB creates a temporary SQLite database with some test data.
func newTestDB(t *testing.T, dir string) (*sql.DB, string) {
	t.Helper()

	dbPath := filepath.Join(dir, "test.db")
	db, err := sql.Open(dbpkg.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	_, err = db.Exec(`CREATE TABLE books (id INTEGER PRIMARY KEY, title TEXT NOT NULL)`)
	if err != nil {
		t.Fatalf("creating test table: %v", err)
	}
	_, err = db.Exec(`INSERT INTO books (title) VALUES ('Test Book 1'), ('Test Book 2')`)
	if err != nil {
		t.Fatalf("inserting test data: %v", err)
	}

	return db, dbPath
}

func TestCreateBackup(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	backupDir := filepath.Join(tmpDir, "backups")
	db, dbPath := newTestDB(t, tmpDir)

	engine := NewEngine(dbPath, backupDir)
	ctx := context.Background()

	filename, sizeBytes, err := engine.CreateBackup(ctx, db)
	if err != nil {
		t.Fatalf("CreateBackup() returned unexpected error: %v", err)
	}
	if filename == "" {
		t.Error("CreateBackup() returned empty filename")
	}
	if sizeBytes <= 0 {
		t.Errorf("CreateBackup() returned sizeBytes = %d, want > 0", sizeBytes)
	}

	// Verify file exists on disk.
	archivePath := filepath.Join(backupDir, filename)
	info, err := os.Stat(archivePath)
	if err != nil {
		t.Fatalf("backup file does not exist: %v", err)
	}
	if info.Size() != sizeBytes {
		t.Errorf("file size = %d, want %d", info.Size(), sizeBytes)
	}

	// Verify the archive contains a valid database.
	if err := engine.VerifyBackup(ctx, filename); err != nil {
		t.Fatalf("VerifyBackup() returned unexpected error: %v", err)
	}
}

func TestListBackups(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	backupDir := filepath.Join(tmpDir, "backups")
	db, dbPath := newTestDB(t, tmpDir)

	engine := NewEngine(dbPath, backupDir)
	ctx := context.Background()

	// Create multiple backups.
	var filenames []string
	for i := 0; i < 3; i++ {
		filename, _, err := engine.CreateBackup(ctx, db)
		if err != nil {
			t.Fatalf("CreateBackup() #%d returned unexpected error: %v", i, err)
		}
		filenames = append(filenames, filename)
	}

	backups, err := engine.ListBackups()
	if err != nil {
		t.Fatalf("ListBackups() returned unexpected error: %v", err)
	}
	if len(backups) != 3 {
		t.Fatalf("ListBackups() returned %d backups, want 3", len(backups))
	}

	// Verify every created backup is listed.
	seen := make(map[string]struct{}, len(backups))
	for _, backup := range backups {
		seen[backup.Filename] = struct{}{}
	}
	for _, filename := range filenames {
		if _, ok := seen[filename]; !ok {
			t.Errorf("ListBackups() missing created backup %q", filename)
		}
	}

	// Verify sorted newest first (or at minimum all files present).
	for i := 1; i < len(backups); i++ {
		if backups[i].CreatedAt.After(backups[i-1].CreatedAt) {
			t.Errorf("backups not sorted newest first: [%d] %v > [%d] %v",
				i, backups[i].CreatedAt, i-1, backups[i-1].CreatedAt)
		}
	}
}

func TestDeleteBackup(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	backupDir := filepath.Join(tmpDir, "backups")
	db, dbPath := newTestDB(t, tmpDir)

	engine := NewEngine(dbPath, backupDir)
	ctx := context.Background()

	filename, _, err := engine.CreateBackup(ctx, db)
	if err != nil {
		t.Fatalf("CreateBackup() returned unexpected error: %v", err)
	}

	if err := engine.DeleteBackup(filename); err != nil {
		t.Fatalf("DeleteBackup() returned unexpected error: %v", err)
	}

	// Verify file is gone.
	archivePath := filepath.Join(backupDir, filename)
	if _, err := os.Stat(archivePath); !os.IsNotExist(err) {
		t.Errorf("backup file still exists after delete")
	}
}

func TestVerifyBackup(t *testing.T) {
	t.Parallel()

	t.Run("valid backup", func(t *testing.T) {
		t.Parallel()

		tmpDir := t.TempDir()
		backupDir := filepath.Join(tmpDir, "backups")
		db, dbPath := newTestDB(t, tmpDir)

		engine := NewEngine(dbPath, backupDir)
		ctx := context.Background()

		filename, _, err := engine.CreateBackup(ctx, db)
		if err != nil {
			t.Fatalf("CreateBackup() returned unexpected error: %v", err)
		}

		if err := engine.VerifyBackup(ctx, filename); err != nil {
			t.Fatalf("VerifyBackup() returned unexpected error: %v", err)
		}
	})

	t.Run("corrupted backup", func(t *testing.T) {
		t.Parallel()

		tmpDir := t.TempDir()
		backupDir := filepath.Join(tmpDir, "backups")
		if err := os.MkdirAll(backupDir, 0o755); err != nil {
			t.Fatalf("creating backup dir: %v", err)
		}

		// Write a corrupted file with a valid backup filename.
		corruptedName := "lit-ledger-backup-20260101-120000.tar.gz"
		corruptedPath := filepath.Join(backupDir, corruptedName)
		if err := os.WriteFile(corruptedPath, []byte("this is not a valid archive"), 0o644); err != nil {
			t.Fatalf("writing corrupted file: %v", err)
		}

		engine := NewEngine(filepath.Join(tmpDir, "nonexistent.db"), backupDir)
		ctx := context.Background()

		err := engine.VerifyBackup(ctx, corruptedName)
		if err == nil {
			t.Fatal("VerifyBackup() expected error for corrupted backup, got nil")
		}
	})
}

func TestPathTraversal(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	backupDir := filepath.Join(tmpDir, "backups")
	engine := NewEngine(filepath.Join(tmpDir, "test.db"), backupDir)

	tests := []struct {
		name     string
		filename string
	}{
		{
			name:     "parent directory traversal",
			filename: "../../../etc/passwd",
		},
		{
			name:     "absolute path",
			filename: "/etc/passwd",
		},
		{
			name:     "backslash traversal",
			filename: "..\\..\\etc\\passwd",
		},
		{
			name:     "embedded double dot",
			filename: "foo/../bar.tar.gz",
		},
		{
			name:     "non-matching pattern",
			filename: "evil-file.tar.gz",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := engine.DeleteBackup(tc.filename)
			if err == nil {
				t.Error("DeleteBackup() expected error for path traversal, got nil")
			}

			err = engine.VerifyBackup(context.Background(), tc.filename)
			if err == nil {
				t.Error("VerifyBackup() expected error for path traversal, got nil")
			}
		})
	}
}

func TestSanitizeArchiveEntryName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		input  string
		want   string
		wantOK bool
	}{
		{name: "valid file", input: "lit-ledger.db", want: "lit-ledger.db", wantOK: true},
		{name: "reject parent traversal", input: "../lit-ledger.db", wantOK: false},
		{name: "reject windows traversal", input: `..\\..\\lit-ledger.db`, wantOK: false},
		{name: "reject absolute unix path", input: "/tmp/lit-ledger.db", wantOK: false},
		{name: "reject windows drive path", input: `C:\\tmp\\lit-ledger.db`, wantOK: false},
		{name: "trim surrounding whitespace", input: "  lit-ledger.db  ", want: "lit-ledger.db", wantOK: true},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := sanitizeArchiveEntryName(tc.input)
			if ok != tc.wantOK {
				t.Fatalf("sanitizeArchiveEntryName(%q) ok = %v, want %v", tc.input, ok, tc.wantOK)
			}
			if got != tc.want {
				t.Fatalf("sanitizeArchiveEntryName(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestRestoreBackup(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	backupDir := filepath.Join(tmpDir, "backups")
	db, dbPath := newTestDB(t, tmpDir)

	engine := NewEngine(dbPath, backupDir)
	ctx := context.Background()

	// Create a backup.
	filename, _, err := engine.CreateBackup(ctx, db)
	if err != nil {
		t.Fatalf("CreateBackup() returned unexpected error: %v", err)
	}

	// Modify the database after backup.
	if _, err := db.Exec(`DELETE FROM books`); err != nil {
		t.Fatalf("deleting test data: %v", err)
	}

	// Close the database before restore.
	db.Close()

	// Restore the backup.
	if err := engine.RestoreBackup(ctx, filename); err != nil {
		t.Fatalf("RestoreBackup() returned unexpected error: %v", err)
	}

	// Reopen and verify the data was restored.
	restoredDB, err := sql.Open(dbpkg.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("reopening database: %v", err)
	}
	defer restoredDB.Close()

	var count int
	if err := restoredDB.QueryRow("SELECT COUNT(*) FROM books").Scan(&count); err != nil {
		t.Fatalf("counting books: %v", err)
	}
	if count != 2 {
		t.Errorf("restored database has %d books, want 2", count)
	}
}

func TestExtractDBFromTarGzTraversalGuards(t *testing.T) {
	t.Parallel()

	t.Run("skips traversal entries and extracts valid database entry", func(t *testing.T) {
		t.Parallel()

		tmpDir := t.TempDir()
		archivePath := filepath.Join(tmpDir, "backup.tar.gz")
		destPath := filepath.Join(tmpDir, "restored.db")

		entries := []tarEntry{
			{name: "../../lit-ledger.db", content: []byte("malicious")},
			{name: dbFilenameInArchive, content: []byte("valid-db-content")},
		}
		if err := writeTarGzArchive(archivePath, entries); err != nil {
			t.Fatalf("writeTarGzArchive() returned unexpected error: %v", err)
		}

		if err := extractDBFromTarGz(archivePath, destPath); err != nil {
			t.Fatalf("extractDBFromTarGz() returned unexpected error: %v", err)
		}

		data, err := os.ReadFile(destPath)
		if err != nil {
			t.Fatalf("ReadFile(%q) returned unexpected error: %v", destPath, err)
		}
		if string(data) != "valid-db-content" {
			t.Fatalf("extracted data = %q, want %q", string(data), "valid-db-content")
		}
	})

	t.Run("returns not found when only traversal entries exist", func(t *testing.T) {
		t.Parallel()

		tmpDir := t.TempDir()
		archivePath := filepath.Join(tmpDir, "backup.tar.gz")
		destPath := filepath.Join(tmpDir, "restored.db")

		entries := []tarEntry{
			{name: "../lit-ledger.db", content: []byte("malicious")},
			{name: "../../var/lib/lit-ledger.db", content: []byte("malicious")},
		}
		if err := writeTarGzArchive(archivePath, entries); err != nil {
			t.Fatalf("writeTarGzArchive() returned unexpected error: %v", err)
		}

		err := extractDBFromTarGz(archivePath, destPath)
		if err == nil {
			t.Fatal("extractDBFromTarGz() expected error, got nil")
		}
		if !strings.Contains(err.Error(), "database file not found in archive") {
			t.Fatalf("extractDBFromTarGz() error = %q, want database file not found diagnostic", err.Error())
		}
	})
}

type tarEntry struct {
	name    string
	content []byte
}

func writeTarGzArchive(path string, entries []tarEntry) error {
	archiveFile, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("creating archive file: %w", err)
	}
	defer archiveFile.Close()

	gzipWriter := gzip.NewWriter(archiveFile)
	defer gzipWriter.Close()

	tarWriter := tar.NewWriter(gzipWriter)
	defer tarWriter.Close()

	for _, entry := range entries {
		header := &tar.Header{
			Name: entry.name,
			Mode: 0o644,
			Size: int64(len(entry.content)),
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return fmt.Errorf("writing tar header for %q: %w", entry.name, err)
		}
		if _, err := io.Copy(tarWriter, bytes.NewReader(entry.content)); err != nil {
			return fmt.Errorf("writing tar entry body for %q: %w", entry.name, err)
		}
	}

	if err := tarWriter.Close(); err != nil {
		return fmt.Errorf("closing tar writer: %w", err)
	}
	if err := gzipWriter.Close(); err != nil {
		return fmt.Errorf("closing gzip writer: %w", err)
	}

	return nil
}

package services_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/services"
)

// calibreSchema is the minimal Calibre metadata.db schema needed for testing.
const calibreSchema = `
CREATE TABLE books (
	id INTEGER PRIMARY KEY,
	title TEXT NOT NULL,
	sort TEXT,
	timestamp TEXT,
	pubdate TEXT,
	series_index REAL,
	author_sort TEXT,
	isbn TEXT,
	lccn TEXT,
	path TEXT,
	has_cover INTEGER,
	last_modified TEXT
);
CREATE TABLE authors (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	sort TEXT,
	link TEXT
);
CREATE TABLE books_authors_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	author INTEGER
);
CREATE TABLE tags (
	id INTEGER PRIMARY KEY,
	name TEXT
);
CREATE TABLE books_tags_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	tag INTEGER
);
CREATE TABLE series (
	id INTEGER PRIMARY KEY,
	name TEXT,
	sort TEXT
);
CREATE TABLE books_series_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	series INTEGER
);
CREATE TABLE publishers (
	id INTEGER PRIMARY KEY,
	name TEXT,
	sort TEXT
);
CREATE TABLE books_publishers_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	publisher INTEGER
);
CREATE TABLE identifiers (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	type TEXT,
	val TEXT
);
CREATE TABLE data (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	format TEXT,
	uncompressed_size INTEGER,
	name TEXT
);
CREATE TABLE comments (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	text TEXT
);
`

// setupTestDB creates a fresh lit-ledger database with all migrations applied.
func setupTestDB(t *testing.T) *db.DB {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("opening test db: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("running migrations: %v", err)
	}
	return database
}

// createTestCalibreDB creates a minimal Calibre metadata.db at dir and returns the directory path.
func createTestCalibreDB(t *testing.T, dir string) string {
	t.Helper()

	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("opening test calibre db: %v", err)
	}
	defer cdb.Close()

	if _, err := cdb.Exec(calibreSchema); err != nil {
		t.Fatalf("creating calibre schema: %v", err)
	}

	return dir
}

// createTestCalibreDBWithBooks creates a Calibre metadata.db with seed books and authors.
func createTestCalibreDBWithBooks(t *testing.T, dir string) string {
	t.Helper()

	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("opening test calibre db: %v", err)
	}
	defer cdb.Close()

	if _, err := cdb.Exec(calibreSchema); err != nil {
		t.Fatalf("creating calibre schema: %v", err)
	}

	seedSQL := `
		INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, isbn, lccn, path, has_cover, last_modified)
		VALUES
			(1, 'The Go Programming Language', 'Go Programming Language, The', '2015-10-26T00:00:00+00:00', '2015-10-26T00:00:00+00:00', 0.0, 'Donovan, Alan A.A.', '9780134190440', '', 'Alan A.A. Donovan/The Go Programming Language (1)', 1, '2024-01-15T10:30:00+00:00'),
			(2, 'Effective Java', 'Effective Java', '2018-01-06T00:00:00+00:00', '2018-01-06', 0.0, 'Bloch, Joshua', '', '', 'Joshua Bloch/Effective Java (2)', 0, '2024-01-10T08:00:00+00:00');

		INSERT INTO authors (id, name, sort, link)
		VALUES
			(1, 'Alan A.A. Donovan', 'Donovan, Alan A.A.', ''),
			(2, 'Brian W. Kernighan', 'Kernighan, Brian W.', ''),
			(3, 'Joshua Bloch', 'Bloch, Joshua', '');

		INSERT INTO books_authors_link (id, book, author)
		VALUES
			(1, 1, 1),
			(2, 1, 2),
			(3, 2, 3);

		INSERT INTO comments (id, book, text)
		VALUES
			(1, 1, 'A comprehensive guide to the Go programming language.'),
			(2, 2, 'Best practices for the Java platform.');
	`
	if _, err := cdb.Exec(seedSQL); err != nil {
		t.Fatalf("seeding calibre data: %v", err)
	}

	return dir
}

// newSyncService creates a CalibreSyncService backed by the given test database.
func newSyncService(t *testing.T, database *db.DB) *services.CalibreSyncService {
	t.Helper()

	calibreRepo := db.NewCalibreRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	return services.NewCalibreSyncService(calibreRepo, bookRepo, authorRepo)
}

func TestCalibreSyncService_AddLibrary(t *testing.T) {
	t.Parallel()

	t.Run("valid library", func(t *testing.T) {
		t.Parallel()

		database := setupTestDB(t)
		svc := newSyncService(t, database)
		ctx := context.Background()

		dir := t.TempDir()
		createTestCalibreDB(t, dir)

		lib, err := svc.AddLibrary(ctx, "Test Library", dir)
		if err != nil {
			t.Fatalf("AddLibrary() returned unexpected error: %v", err)
		}
		if lib == nil {
			t.Fatal("AddLibrary() returned nil library")
		}
		if lib.ID <= 0 {
			t.Errorf("lib.ID = %d, want > 0", lib.ID)
		}
		if lib.Name != "Test Library" {
			t.Errorf("lib.Name = %q, want %q", lib.Name, "Test Library")
		}
		if lib.LibraryPath != dir {
			t.Errorf("lib.LibraryPath = %q, want %q", lib.LibraryPath, dir)
		}
		if !lib.IsActive {
			t.Error("lib.IsActive = false, want true")
		}
	})

	t.Run("missing metadata.db", func(t *testing.T) {
		t.Parallel()

		database := setupTestDB(t)
		svc := newSyncService(t, database)
		ctx := context.Background()

		// A directory without metadata.db.
		dir := t.TempDir()

		_, err := svc.AddLibrary(ctx, "Bad Library", dir)
		if err == nil {
			t.Fatal("AddLibrary() should return error for directory without metadata.db")
		}
	})

	t.Run("empty name", func(t *testing.T) {
		t.Parallel()

		database := setupTestDB(t)
		svc := newSyncService(t, database)
		ctx := context.Background()

		_, err := svc.AddLibrary(ctx, "", "/some/path")
		if err == nil {
			t.Fatal("AddLibrary() should return error for empty name")
		}
	})

	t.Run("whitespace-only name", func(t *testing.T) {
		t.Parallel()

		database := setupTestDB(t)
		svc := newSyncService(t, database)
		ctx := context.Background()

		_, err := svc.AddLibrary(ctx, "   ", "/some/path")
		if err == nil {
			t.Fatal("AddLibrary() should return error for whitespace-only name")
		}
	})

	t.Run("empty path", func(t *testing.T) {
		t.Parallel()

		database := setupTestDB(t)
		svc := newSyncService(t, database)
		ctx := context.Background()

		_, err := svc.AddLibrary(ctx, "Library", "")
		if err == nil {
			t.Fatal("AddLibrary() should return error for empty path")
		}
	})

	t.Run("non-existent path", func(t *testing.T) {
		t.Parallel()

		database := setupTestDB(t)
		svc := newSyncService(t, database)
		ctx := context.Background()

		_, err := svc.AddLibrary(ctx, "Library", "/nonexistent/path/to/library")
		if err == nil {
			t.Fatal("AddLibrary() should return error for non-existent path")
		}
	})
}

func TestCalibreSyncService_Sync(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithBooks(t, dir)

	lib, err := svc.AddLibrary(ctx, "Sync Test Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary() returned unexpected error: %v", err)
	}

	syncLog, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("Sync() returned unexpected error: %v", err)
	}

	if syncLog == nil {
		t.Fatal("Sync() returned nil sync log")
	}
	if syncLog.Status != "completed" {
		t.Errorf("syncLog.Status = %q, want %q", syncLog.Status, "completed")
	}
	if syncLog.BooksAdded != 2 {
		t.Errorf("syncLog.BooksAdded = %d, want 2", syncLog.BooksAdded)
	}
	if syncLog.BooksSkipped != 0 {
		t.Errorf("syncLog.BooksSkipped = %d, want 0", syncLog.BooksSkipped)
	}
	if syncLog.ErrorMessage != "" {
		t.Errorf("syncLog.ErrorMessage = %q, want empty", syncLog.ErrorMessage)
	}
	if syncLog.CompletedAt == nil {
		t.Error("syncLog.CompletedAt is nil, want non-nil")
	}

	// Verify books were created in our DB by checking mappings.
	calibreRepo := db.NewCalibreRepository(database)

	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings() returned unexpected error: %v", err)
	}
	if len(mappings) != 2 {
		t.Errorf("ListBookMappings() returned %d mappings, want 2", len(mappings))
	}

	// Verify each mapping points to a valid book.
	bookRepo := db.NewBookRepository(database)
	for _, m := range mappings {
		book, err := bookRepo.GetByID(ctx, m.BookID)
		if err != nil {
			t.Errorf("GetByID(%d) returned error: %v", m.BookID, err)
			continue
		}
		if book.Title == "" {
			t.Errorf("book %d has empty title", m.BookID)
		}
	}
}

func TestCalibreSyncService_SyncIdempotent(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithBooks(t, dir)

	lib, err := svc.AddLibrary(ctx, "Idempotent Sync Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary() returned unexpected error: %v", err)
	}

	// First sync: should add 2 books.
	syncLog1, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("Sync() first call returned unexpected error: %v", err)
	}
	if syncLog1.BooksAdded != 2 {
		t.Fatalf("first sync BooksAdded = %d, want 2", syncLog1.BooksAdded)
	}
	if syncLog1.BooksSkipped != 0 {
		t.Fatalf("first sync BooksSkipped = %d, want 0", syncLog1.BooksSkipped)
	}

	// Second sync: should skip all books.
	syncLog2, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("Sync() second call returned unexpected error: %v", err)
	}
	if syncLog2.BooksAdded != 0 {
		t.Errorf("second sync BooksAdded = %d, want 0", syncLog2.BooksAdded)
	}
	if syncLog2.BooksSkipped != 2 {
		t.Errorf("second sync BooksSkipped = %d, want 2", syncLog2.BooksSkipped)
	}
	if syncLog2.Status != "completed" {
		t.Errorf("second sync Status = %q, want %q", syncLog2.Status, "completed")
	}

	// Verify total mappings remain at 2.
	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings() returned unexpected error: %v", err)
	}
	if len(mappings) != 2 {
		t.Errorf("ListBookMappings() returned %d mappings after two syncs, want 2", len(mappings))
	}
}

func TestCalibreSyncService_DeleteLibrary(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDB(t, dir)

	lib, err := svc.AddLibrary(ctx, "To Delete", dir)
	if err != nil {
		t.Fatalf("AddLibrary() returned unexpected error: %v", err)
	}

	// Verify the library exists.
	got, err := svc.GetLibrary(ctx, lib.ID)
	if err != nil {
		t.Fatalf("GetLibrary() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetLibrary() returned nil before delete")
	}

	// Delete it.
	if err := svc.DeleteLibrary(ctx, lib.ID); err != nil {
		t.Fatalf("DeleteLibrary() returned unexpected error: %v", err)
	}

	// Verify it no longer exists.
	_, err = svc.GetLibrary(ctx, lib.ID)
	if err == nil {
		t.Fatal("GetLibrary() should return error after deletion")
	}
}

func TestCalibreSyncService_GetSyncHistory(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithBooks(t, dir)

	lib, err := svc.AddLibrary(ctx, "History Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary() returned unexpected error: %v", err)
	}

	// Before any sync, history should be empty.
	logs, total, err := svc.GetSyncHistory(ctx, lib.ID, 10, 0)
	if err != nil {
		t.Fatalf("GetSyncHistory() returned unexpected error: %v", err)
	}
	if total != 0 {
		t.Errorf("total before sync = %d, want 0", total)
	}
	if len(logs) != 0 {
		t.Errorf("logs before sync = %d, want 0", len(logs))
	}

	// Run sync.
	_, err = svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("Sync() returned unexpected error: %v", err)
	}

	// After sync, there should be one history entry.
	logs, total, err = svc.GetSyncHistory(ctx, lib.ID, 10, 0)
	if err != nil {
		t.Fatalf("GetSyncHistory() after sync returned unexpected error: %v", err)
	}
	if total != 1 {
		t.Errorf("total after sync = %d, want 1", total)
	}
	if len(logs) != 1 {
		t.Fatalf("logs after sync = %d, want 1", len(logs))
	}
	if logs[0].Status != "completed" {
		t.Errorf("logs[0].Status = %q, want %q", logs[0].Status, "completed")
	}
	if logs[0].BooksAdded != 2 {
		t.Errorf("logs[0].BooksAdded = %d, want 2", logs[0].BooksAdded)
	}
	if logs[0].LibraryID != lib.ID {
		t.Errorf("logs[0].LibraryID = %d, want %d", logs[0].LibraryID, lib.ID)
	}
}

func TestCalibreSyncService_GetSyncStatus(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithBooks(t, dir)

	lib, err := svc.AddLibrary(ctx, "Status Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary() returned unexpected error: %v", err)
	}

	// Before sync, GetSyncStatus should return an error.
	_, err = svc.GetSyncStatus(ctx, lib.ID)
	if err == nil {
		t.Fatal("GetSyncStatus() should return error before any sync")
	}

	// Run sync.
	_, err = svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("Sync() returned unexpected error: %v", err)
	}

	// After sync, GetSyncStatus should return the latest status.
	status, err := svc.GetSyncStatus(ctx, lib.ID)
	if err != nil {
		t.Fatalf("GetSyncStatus() returned unexpected error: %v", err)
	}
	if status.Status != "completed" {
		t.Errorf("status.Status = %q, want %q", status.Status, "completed")
	}
}

func TestCalibreSyncService_ListLibraries(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	// Initially empty.
	libs, err := svc.ListLibraries(ctx)
	if err != nil {
		t.Fatalf("ListLibraries() returned unexpected error: %v", err)
	}
	if len(libs) != 0 {
		t.Errorf("ListLibraries() returned %d, want 0", len(libs))
	}

	// Add two libraries (each needs its own directory with metadata.db).
	for _, name := range []string{"Library A", "Library B"} {
		dir := t.TempDir()
		createTestCalibreDB(t, dir)
		if _, err := svc.AddLibrary(ctx, name, dir); err != nil {
			t.Fatalf("AddLibrary(%q) returned unexpected error: %v", name, err)
		}
	}

	libs, err = svc.ListLibraries(ctx)
	if err != nil {
		t.Fatalf("ListLibraries() returned unexpected error: %v", err)
	}
	if len(libs) != 2 {
		t.Errorf("ListLibraries() returned %d, want 2", len(libs))
	}
}

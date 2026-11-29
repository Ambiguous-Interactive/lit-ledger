package services_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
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
CREATE TABLE languages (
	id INTEGER PRIMARY KEY,
	lang_code TEXT NOT NULL
);
CREATE TABLE books_languages_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	lang_code INTEGER,
	item_order INTEGER DEFAULT 0
);
CREATE TABLE ratings (
	id INTEGER PRIMARY KEY,
	rating INTEGER
);
CREATE TABLE books_ratings_link (
	id INTEGER PRIMARY KEY,
	book INTEGER,
	rating INTEGER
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
	cdb, err := sql.Open(db.DriverName(), dbPath)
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
	cdb, err := sql.Open(db.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening test calibre db: %v", err)
	}
	defer cdb.Close()

	if _, err := cdb.Exec(calibreSchema); err != nil {
		t.Fatalf("creating calibre schema: %v", err)
	}

	seedSQL := `
		INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified)
		VALUES
			(1, 'The Go Programming Language', 'Go Programming Language, The', '2015-10-26T00:00:00+00:00', '2015-10-26T00:00:00+00:00', 0.0, 'Donovan, Alan A.A.', 'Alan A.A. Donovan/The Go Programming Language (1)', 1, '2024-01-15T10:30:00+00:00'),
			(2, 'Effective Java', 'Effective Java', '2018-01-06T00:00:00+00:00', '2018-01-06', 0.0, 'Bloch, Joshua', 'Joshua Bloch/Effective Java (2)', 0, '2024-01-10T08:00:00+00:00');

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
// editionsRepo is wired by default so tests exercise the same code path as
// production (cmd/server/main.go wires it unconditionally); without the wire
// the post-migration-021 dedup fix would leave digital_files writes without
// a resolved edition id to attach to.
func newSyncService(t *testing.T, database *db.DB, opts ...services.Option) *services.CalibreSyncService {
	t.Helper()

	calibreRepo := db.NewCalibreRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	bookFormatRepo := db.NewBookFormatRepository(database)
	editionsRepo := db.NewEditionsRepository(database)
	return services.NewCalibreSyncService(
		calibreRepo, bookRepo, authorRepo, tagRepo, bookFormatRepo, calibre.NewHasher(), opts...,
	).WithEditions(editionsRepo)
}

// TestSyncRequiresEditionsRepository pins the defensive guard at
// calibre_sync_service.go:414 — Sync must return a clean error (not
// panic) when the service was constructed without .WithEditions(...).
// All production call sites wire editionsRepo, but the guard protects
// against a misconfiguration sneaking past code review. The error
// message is part of the contract (it names WithEditions so an operator
// can grep it and find the fix).
//
// Note: we deliberately build the service WITHOUT the newSyncService
// helper, because that helper wires editionsRepo unconditionally. Only
// this one test skips WithEditions; every other test in this file
// exercises the fully-wired path.
func TestSyncRequiresEditionsRepository(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	ctx := context.Background()

	// Build the service WITHOUT WithEditions — everything else matches
	// newSyncService.
	calibreRepo := db.NewCalibreRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	bookFormatRepo := db.NewBookFormatRepository(database)
	svc := services.NewCalibreSyncService(
		calibreRepo, bookRepo, authorRepo, tagRepo, bookFormatRepo, calibre.NewHasher(),
	)

	// AddLibrary uses the same service — it does not touch editionsRepo,
	// so we can register a library and then call Sync. The Sync path
	// retrieves the library, acquires the per-library lock, creates a
	// sync_log row, and then calls doSync where the nil-guard fires.
	dir := t.TempDir()
	createTestCalibreDB(t, dir)
	lib, err := svc.AddLibrary(ctx, "NoEditions", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}

	syncLog, err := svc.Sync(ctx, lib.ID)
	if err == nil {
		t.Fatal("Sync() returned nil error, want editionsRepo guard to fire")
	}
	if !strings.Contains(err.Error(), "editionsRepo") {
		t.Errorf("Sync() error = %q, want substring %q", err.Error(), "editionsRepo")
	}

	// Finalization must still land: the deferred block in Sync writes
	// sync_log.status='failed' with the error message. Verify the guard
	// did not short-circuit bookkeeping.
	if syncLog == nil {
		t.Fatal("Sync() returned nil syncLog; expected the finalized failed log")
	}
	if syncLog != nil && syncLog.Status != "failed" {
		t.Errorf("syncLog.Status = %q, want %q", syncLog.Status, "failed")
	}
	if syncLog != nil && !strings.Contains(syncLog.ErrorMessage, "editionsRepo") {
		t.Errorf("syncLog.ErrorMessage = %q, want substring %q", syncLog.ErrorMessage, "editionsRepo")
	}

	// No editions rows should have been written.
	var editionsCount int
	if scanErr := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions`).Scan(&editionsCount); scanErr != nil {
		t.Fatalf("count editions: %v", scanErr)
	}
	if editionsCount != 0 {
		t.Errorf("editions rows written = %d, want 0 (guard must fire before any write)", editionsCount)
	}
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
		if lib != nil && lib.ID <= 0 {
			t.Errorf("lib.ID = %d, want > 0", lib.ID)
		}
		if lib != nil && lib.Name != "Test Library" {
			t.Errorf("lib.Name = %q, want %q", lib.Name, "Test Library")
		}
		if lib != nil && lib.LibraryPath != dir {
			t.Errorf("lib.LibraryPath = %q, want %q", lib.LibraryPath, dir)
		}
		if lib != nil && !lib.IsActive {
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
	if syncLog != nil && syncLog.Status != "completed" {
		t.Errorf("syncLog.Status = %q, want %q", syncLog.Status, "completed")
	}
	if syncLog != nil && syncLog.BooksAdded != 2 {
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

	// Verify each mapping points to a valid book stamped with source="calibre".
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
		if book.Source != "calibre" {
			t.Errorf("book %d source = %q, want %q", m.BookID, book.Source, "calibre")
		}
	}
}

func TestCalibreSyncService_SyncStampsImportedBooksWithCalibreOwnerLibrary(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		ownerFor func(t *testing.T, ctx context.Context, database *db.DB) int64
		wantID   func(t *testing.T, ownerID int64) int64
	}{
		{
			name: "omitted owner uses default library",
			ownerFor: func(t *testing.T, ctx context.Context, database *db.DB) int64 {
				t.Helper()
				return 0
			},
			wantID: func(t *testing.T, ownerID int64) int64 {
				t.Helper()
				return models.DefaultLibraryID
			},
		},
		{
			name: "explicit owner uses non-default library",
			ownerFor: func(t *testing.T, ctx context.Context, database *db.DB) int64 {
				t.Helper()

				owner := &models.Library{Name: "Calibre Sync Owner " + t.Name()}
				if _, err := db.NewLibraryRepository(database).Create(ctx, owner); err != nil {
					t.Fatalf("Create(owner library): %v", err)
				}
				if owner.ID == models.DefaultLibraryID {
					t.Fatalf("owner library ID = default library ID %d; test requires a non-default owner", owner.ID)
				}
				return owner.ID
			},
			wantID: func(t *testing.T, ownerID int64) int64 {
				t.Helper()
				return ownerID
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			database := setupTestDB(t)
			svc := newSyncService(t, database)
			ctx := context.Background()

			dir := t.TempDir()
			createTestCalibreDBWithBooks(t, dir)

			ownerID := tt.ownerFor(t, ctx, database)
			wantOwnerID := tt.wantID(t, ownerID)

			calibreRepo := db.NewCalibreRepository(database)
			lib := &models.CalibreLibrary{
				OwnerLibraryID: ownerID,
				Name:           "Owner Stamp Sync " + tt.name,
				LibraryPath:    dir,
				IsActive:       true,
			}
			if _, err := calibreRepo.CreateLibrary(ctx, lib); err != nil {
				t.Fatalf("CreateLibrary: %v", err)
			}
			if lib.OwnerLibraryID != wantOwnerID {
				t.Fatalf("created CalibreLibrary.OwnerLibraryID = %d, want %d", lib.OwnerLibraryID, wantOwnerID)
			}

			syncLog, err := svc.Sync(ctx, lib.ID)
			if err != nil {
				t.Fatalf("Sync: %v", err)
			}
			if syncLog == nil {
				t.Fatal("Sync returned nil sync log")
			}
			if syncLog.Status != "completed" {
				t.Fatalf("syncLog.Status = %q, want completed; log=%+v", syncLog.Status, syncLog)
			}
			if syncLog.BooksAdded != 2 {
				t.Fatalf("syncLog.BooksAdded = %d, want 2; log=%+v", syncLog.BooksAdded, syncLog)
			}

			mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
			if err != nil {
				t.Fatalf("ListBookMappings: %v", err)
			}
			if len(mappings) != 2 {
				t.Fatalf("ListBookMappings returned %d mappings, want 2: %+v", len(mappings), mappings)
			}

			bookRepo := db.NewBookRepository(database)
			for _, mapping := range mappings {
				book, err := bookRepo.GetByID(ctx, mapping.BookID)
				if err != nil {
					t.Fatalf("GetByID(mapped book %d for calibre book %d): %v", mapping.BookID, mapping.CalibreBookID, err)
				}
				if book.LibraryID != wantOwnerID {
					t.Errorf(
						"mapped book id=%d calibreBookID=%d title=%q LibraryID=%d, want CalibreLibrary.OwnerLibraryID=%d (calibreLibraryID=%d defaultLibraryID=%d rawOwnerInput=%d)",
						book.ID,
						mapping.CalibreBookID,
						book.Title,
						book.LibraryID,
						wantOwnerID,
						lib.ID,
						models.DefaultLibraryID,
						ownerID,
					)
				}
			}
		})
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

// ---------------------------------------------------------------------------
// Phase 3 presence + hash + tombstone tests
// ---------------------------------------------------------------------------

// createTestCalibreDBWithFormats builds a Calibre library whose metadata.db
// references format files on disk. It writes actual (small) files under the
// library so calibre.Hasher can digest them. Returns the library dir.
func createTestCalibreDBWithFormats(t *testing.T, dir string, books []seedBookWithFormats) string {
	t.Helper()

	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open(db.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening test calibre db: %v", err)
	}
	defer cdb.Close()

	if _, err := cdb.Exec(calibreSchema); err != nil {
		t.Fatalf("creating calibre schema: %v", err)
	}

	for _, sb := range books {
		if _, err := cdb.Exec(
			`INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified)
			 VALUES (?, ?, '', '2020-01-01', '2020-01-01', 0.0, '', ?, 0, '2024-01-01')`,
			sb.id, sb.title, sb.relPath,
		); err != nil {
			t.Fatalf("seed book %d: %v", sb.id, err)
		}
		bookDir := filepath.Join(dir, sb.relPath)
		if err := os.MkdirAll(bookDir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", bookDir, err)
		}
		for _, fm := range sb.formats {
			if _, err := cdb.Exec(
				`INSERT INTO data (book, format, uncompressed_size, name) VALUES (?, ?, ?, ?)`,
				sb.id, strings.ToUpper(fm.format), len(fm.content), fm.name,
			); err != nil {
				t.Fatalf("seed data %d/%s: %v", sb.id, fm.format, err)
			}
			if !fm.skipFile {
				abs := filepath.Join(bookDir, fm.name+"."+fm.format)
				if err := os.WriteFile(abs, []byte(fm.content), 0o644); err != nil {
					t.Fatalf("write %s: %v", abs, err)
				}
			}
		}
	}

	return dir
}

type seedBookWithFormats struct {
	id      int64
	title   string
	relPath string
	formats []seedFormat
}

type seedFormat struct {
	format   string // lowercase extension, e.g. "epub"
	name     string // filename stem
	content  string // bytes written to <relPath>/<name>.<format>
	skipFile bool   // when true, the metadata.db entry exists but no file is on disk
}

// removeBookFromCalibreDB deletes a book (and its data/authors) from a
// metadata.db so a second sync observes the disappearance.
func removeBookFromCalibreDB(t *testing.T, dir string, bookID int64) {
	t.Helper()
	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open(db.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("open metadata.db: %v", err)
	}
	defer cdb.Close()
	if _, err := cdb.Exec(`DELETE FROM books WHERE id = ?`, bookID); err != nil {
		t.Fatalf("delete book %d: %v", bookID, err)
	}
	if _, err := cdb.Exec(`DELETE FROM data WHERE book = ?`, bookID); err != nil {
		t.Fatalf("delete data %d: %v", bookID, err)
	}
}

// reinsertBookIntoCalibreDB adds a previously-deleted book back, so a sync
// observes re-appearance and clears its tombstone.
func reinsertBookIntoCalibreDB(t *testing.T, dir string, sb seedBookWithFormats) {
	t.Helper()
	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open(db.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("open metadata.db: %v", err)
	}
	defer cdb.Close()
	if _, err := cdb.Exec(
		`INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified)
		 VALUES (?, ?, '', '2020-01-01', '2020-01-01', 0.0, '', ?, 0, '2024-01-01')`,
		sb.id, sb.title, sb.relPath,
	); err != nil {
		t.Fatalf("reinsert book %d: %v", sb.id, err)
	}
	for _, fm := range sb.formats {
		if _, err := cdb.Exec(
			`INSERT INTO data (book, format, uncompressed_size, name) VALUES (?, ?, ?, ?)`,
			sb.id, strings.ToUpper(fm.format), len(fm.content), fm.name,
		); err != nil {
			t.Fatalf("reinsert data %d: %v", sb.id, err)
		}
	}
}

// TestSyncPopulatesPresenceAndHash verifies a single sync over a library
// with real format files populates calibre_book_presence with a canonical
// hash, stamps digital_files.file_hash, and transitions the sync log to
// status='completed'.
func TestSyncPopulatesPresenceAndHash(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{
			id:      1,
			title:   "Book One",
			relPath: "Author1/Book One (1)",
			formats: []seedFormat{
				{format: "epub", name: "Book One - Author1", content: "epub-bytes-one"},
			},
		},
		{
			id:      2,
			title:   "Book Two",
			relPath: "Author2/Book Two (2)",
			formats: []seedFormat{
				{format: "pdf", name: "Book Two - Author2", content: "pdf-bytes-two"},
			},
		},
	})

	lib, err := svc.AddLibrary(ctx, "Hash Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}

	syncLog, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if syncLog.Status != "completed" {
		t.Fatalf("status = %q, want completed", syncLog.Status)
	}

	// Two presence rows with canonical lowercase-hex hash.
	calibreRepo := db.NewCalibreRepository(database)
	presences, err := calibreRepo.ListPresenceForLastCompletedSync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("list presence: %v", err)
	}
	if len(presences) != 2 {
		t.Fatalf("presence rows = %d, want 2", len(presences))
	}
	for _, p := range presences {
		if p.FileHash == nil {
			t.Errorf("presence calibre_book_id=%d has nil FileHash", p.CalibreBookID)
			continue
		}
		if !db.IsCanonicalSHA256Hex(*p.FileHash) {
			t.Errorf("presence FileHash %q not canonical lowercase-hex", *p.FileHash)
		}
	}

	// digital_files.file_hash populated for both editions.
	writer := database.Writer()
	var hashCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM digital_files WHERE file_hash IS NOT NULL`,
	).Scan(&hashCount); err != nil {
		t.Fatalf("count digital_files hashes: %v", err)
	}
	if hashCount != 2 {
		t.Errorf("digital_files with hash = %d, want 2", hashCount)
	}
}

// TestCalibreSyncService_PersistsFormats asserts that a sync over a
// library with a book carrying two formats writes two rows into
// book_formats keyed by the lit-ledger book id that MapBook+Create
// produced, sorted alphabetically by format.
func TestCalibreSyncService_PersistsFormats(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{
			id:      1,
			title:   "Dual Format",
			relPath: "Author/Dual Format (1)",
			formats: []seedFormat{
				{format: "epub", name: "Dual Format - Author", content: "epub-bytes"},
				{format: "pdf", name: "Dual Format - Author", content: "pdf-bytes"},
			},
		},
	})

	lib, err := svc.AddLibrary(ctx, "Formats Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings: %v", err)
	}
	if len(mappings) != 1 {
		t.Fatalf("mappings = %d, want 1", len(mappings))
	}
	bookID := mappings[0].BookID

	repo := db.NewBookFormatRepository(database)
	formats, err := repo.ListByBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListByBook: %v", err)
	}
	if len(formats) != 2 {
		t.Fatalf("formats = %d, want 2", len(formats))
	}
	if formats[0].Format != "epub" || formats[1].Format != "pdf" {
		t.Errorf("order = [%s,%s], want [epub,pdf]", formats[0].Format, formats[1].Format)
	}
	// Relative path should be Calibre-relative and NOT absolute.
	for _, f := range formats {
		if filepath.IsAbs(f.RelativePath) {
			t.Errorf("format %s relative_path %q is absolute", f.Format, f.RelativePath)
		}
		if f.RelativePath == "" {
			t.Errorf("format %s relative_path unexpectedly empty", f.Format)
		}
	}

	// PR-3 guardrail: a Calibre book with digital formats MUST land with
	// MediaType="digital" stamped at ingest time. A missing stamp would
	// silently fall back to "unknown" and disappear from the library's
	// media-type filter / dashboard strip.
	bookRepo := db.NewBookRepository(database)
	got, err := bookRepo.GetByID(ctx, bookID)
	if err != nil {
		t.Fatalf("GetByID(%d): %v", bookID, err)
	}
	if got.MediaType != "digital" {
		t.Errorf("MediaType = %q, want %q", got.MediaType, "digital")
	}
}

// TestSyncEmitsTombstoneOnDisappearance: after two syncs where a book drops
// from the library between them, the repo records a tombstone whose
// first_seen_at matches the original presence observation and whose
// removed_at is populated.
func TestSyncEmitsTombstoneOnDisappearance(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{id: 1, title: "Keeper", relPath: "A/Keeper (1)", formats: []seedFormat{
			{format: "epub", name: "Keeper - A", content: "keeper-bytes"},
		}},
		{id: 2, title: "Vanisher", relPath: "A/Vanisher (2)", formats: []seedFormat{
			{format: "epub", name: "Vanisher - A", content: "vanisher-bytes"},
		}},
	})

	lib, err := svc.AddLibrary(ctx, "Tombstone Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	removeBookFromCalibreDB(t, dir, 2)

	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("second Sync: %v", err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	ts, err := calibreRepo.GetTombstone(ctx, lib.ID, 2)
	if err != nil {
		t.Fatalf("GetTombstone: %v", err)
	}
	if ts.RemovedAt == nil {
		t.Error("tombstone removed_at = nil, want non-nil")
	}
	if ts.FirstSeenAt.Time.IsZero() {
		t.Error("first_seen_at is zero")
	}
	// Keeper must NOT have a tombstone.
	if _, err := calibreRepo.GetTombstone(ctx, lib.ID, 1); !errors.Is(err, db.ErrNotFound) {
		t.Errorf("tombstone for Keeper error = %v, want ErrNotFound", err)
	}
}

// TestSyncClearsTombstoneOnReappearance: a book that disappeared in sync 2
// then re-appeared in sync 3 must have its tombstone row with
// removed_at=NULL after the third sync.
func TestSyncClearsTombstoneOnReappearance(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	bookX := seedBookWithFormats{
		id: 1, title: "X", relPath: "A/X (1)", formats: []seedFormat{
			{format: "epub", name: "X - A", content: "x-bytes"},
		},
	}
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{bookX})

	lib, err := svc.AddLibrary(ctx, "Reappear Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	removeBookFromCalibreDB(t, dir, 1)
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("second Sync: %v", err)
	}

	// Recreate the file (it was NOT deleted — removeBookFromCalibreDB only
	// drops the DB row; format file still on disk from initial seed).
	reinsertBookIntoCalibreDB(t, dir, bookX)

	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("third Sync: %v", err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	ts, err := calibreRepo.GetTombstone(ctx, lib.ID, 1)
	if err != nil {
		t.Fatalf("GetTombstone after reappearance: %v", err)
	}
	if ts.RemovedAt != nil {
		t.Errorf("removed_at = %v, want NULL after re-appearance", ts.RemovedAt)
	}
}

// TestSyncIdempotenceWithPresence: two back-to-back syncs on an unchanged
// library produce two presence snapshots with the same hashes and no
// tombstones.
func TestSyncIdempotenceWithPresence(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{id: 1, title: "Stable", relPath: "A/Stable (1)", formats: []seedFormat{
			{format: "epub", name: "Stable - A", content: "stable-bytes"},
		}},
	})

	lib, err := svc.AddLibrary(ctx, "Idempotent Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	// Grab the first snapshot's canonical hash from presence.
	calibreRepo := db.NewCalibreRepository(database)
	first, err := calibreRepo.ListPresenceForLastCompletedSync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("list first presence: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("first snapshot len = %d, want 1", len(first))
	}

	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	second, err := calibreRepo.ListPresenceForLastCompletedSync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("list second presence: %v", err)
	}
	if len(second) != 1 {
		t.Fatalf("second snapshot len = %d, want 1", len(second))
	}
	if first[0].FileHash == nil || second[0].FileHash == nil {
		t.Fatalf("nil hash: first=%v second=%v", first[0].FileHash, second[0].FileHash)
	}
	if *first[0].FileHash != *second[0].FileHash {
		t.Errorf("hash drift: first=%q second=%q", *first[0].FileHash, *second[0].FileHash)
	}

	// No tombstones.
	var count int
	if err := database.Writer().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM calibre_book_tombstones WHERE library_id = ?`, lib.ID,
	).Scan(&count); err != nil {
		t.Fatalf("count tombstones: %v", err)
	}
	if count != 0 {
		t.Errorf("tombstones = %d, want 0 on idempotent re-sync", count)
	}
}

// TestSyncSkipsUnreadableFormat: when a format file is declared in
// metadata.db but missing on disk the sync still completes; the presence
// row for that book has a nil FileHash (the skipped format was the only
// one) and status = 'completed'.
func TestSyncSkipsUnreadableFormat(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{
			id:      1,
			title:   "Ghost",
			relPath: "A/Ghost (1)",
			formats: []seedFormat{
				{format: "epub", name: "Ghost - A", content: "never-written", skipFile: true},
			},
		},
	})

	lib, err := svc.AddLibrary(ctx, "Ghost Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	syncLog, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if syncLog.Status != "completed" {
		t.Errorf("status = %q, want completed even with unreadable format", syncLog.Status)
	}

	calibreRepo := db.NewCalibreRepository(database)
	presences, err := calibreRepo.ListPresenceForLastCompletedSync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("list presence: %v", err)
	}
	if len(presences) != 1 {
		t.Fatalf("presence count = %d, want 1", len(presences))
	}
	if presences[0].FileHash != nil {
		t.Errorf("FileHash = %q, want nil for unhashable format", *presences[0].FileHash)
	}
}

// TestSyncEmptyLibraryTombstonesAllPrior verifies that when every previously
// present book disappears between two syncs, all prior books receive a
// tombstone with removed_at set rather than the sync silently succeeding
// with no diff output.
func TestSyncEmptyLibraryTombstonesAllPrior(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{id: 1, title: "A", relPath: "X/A (1)", formats: []seedFormat{
			{format: "epub", name: "A - X", content: "a-bytes"},
		}},
		{id: 2, title: "B", relPath: "X/B (2)", formats: []seedFormat{
			{format: "epub", name: "B - X", content: "b-bytes"},
		}},
	})
	lib, err := svc.AddLibrary(ctx, "Empty-After Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	removeBookFromCalibreDB(t, dir, 1)
	removeBookFromCalibreDB(t, dir, 2)

	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("second Sync: %v", err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	for _, cbID := range []int64{1, 2} {
		ts, err := calibreRepo.GetTombstone(ctx, lib.ID, cbID)
		if err != nil {
			t.Fatalf("GetTombstone(cb=%d): %v", cbID, err)
		}
		if ts.RemovedAt == nil {
			t.Errorf("tombstone(cb=%d) removed_at = nil, want non-nil", cbID)
		}
	}
}

// TestSyncIdempotentWhenBookManuallyDeleted captures current behavior when
// the books row is deleted out-of-band between two syncs. The mapping
// references a now-missing book; the second sync must not crash. This pins
// the contract so future refactors cannot regress it silently.
func TestSyncIdempotentWhenBookManuallyDeleted(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{id: 1, title: "Orphan", relPath: "A/Orphan (1)", formats: []seedFormat{
			{format: "epub", name: "Orphan - A", content: "orphan-bytes"},
		}},
	})
	lib, err := svc.AddLibrary(ctx, "Manual Delete Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil || len(mappings) != 1 {
		t.Fatalf("mappings after first sync: %v len=%d", err, len(mappings))
	}
	bookID := mappings[0].BookID

	// Delete the book out-of-band via raw SQL (cascades drop editions etc.
	// via FK, but the mapping row keeps book_id pointing to a now-gone row).
	if _, err := database.Writer().ExecContext(ctx,
		`DELETE FROM books WHERE id = ?`, bookID,
	); err != nil {
		t.Fatalf("raw delete book: %v", err)
	}

	syncLog, err := svc.Sync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("second Sync returned error: %v", err)
	}
	if syncLog.Status != "completed" {
		t.Errorf("second sync status = %q, want completed", syncLog.Status)
	}
	// Current behavior: mapping row survives; the sync classifies the book
	// as "skipped" via GetBookMappingByCalibreID. Pinning that here so any
	// future change to detect the dangling mapping fails this test loudly.
	mappingsAfter, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings after: %v", err)
	}
	if len(mappingsAfter) != 1 {
		t.Errorf("mappings after resync = %d, want 1 (current behavior pin)", len(mappingsAfter))
	}
}

// TestSyncTwoLibrariesInParallel verifies that concurrent Sync() calls for
// distinct libraries do not cross-contaminate presence/sync_log state. Each
// library's sync must observe and persist only its own books.
func TestSyncTwoLibrariesInParallel(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dirA := t.TempDir()
	dirB := t.TempDir()
	createTestCalibreDBWithFormats(t, dirA, []seedBookWithFormats{
		{id: 1, title: "A1", relPath: "A/A1 (1)", formats: []seedFormat{
			{format: "epub", name: "A1 - A", content: "a1-bytes"},
		}},
	})
	createTestCalibreDBWithFormats(t, dirB, []seedBookWithFormats{
		{id: 1, title: "B1", relPath: "B/B1 (1)", formats: []seedFormat{
			{format: "epub", name: "B1 - B", content: "b1-bytes"},
		}},
	})
	libA, err := svc.AddLibrary(ctx, "ParallelA", dirA)
	if err != nil {
		t.Fatalf("AddLibrary A: %v", err)
	}
	libB, err := svc.AddLibrary(ctx, "ParallelB", dirB)
	if err != nil {
		t.Fatalf("AddLibrary B: %v", err)
	}

	errs := make(chan error, 2)
	go func() {
		_, err := svc.Sync(ctx, libA.ID)
		errs <- err
	}()
	go func() {
		_, err := svc.Sync(ctx, libB.ID)
		errs <- err
	}()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("parallel sync error: %v", err)
		}
	}

	calibreRepo := db.NewCalibreRepository(database)
	for _, lib := range []*struct {
		id    int64
		title string
	}{{libA.ID, "A1"}, {libB.ID, "B1"}} {
		presences, err := calibreRepo.ListPresenceForLastCompletedSync(ctx, lib.id)
		if err != nil {
			t.Fatalf("list presence lib=%d: %v", lib.id, err)
		}
		if len(presences) != 1 {
			t.Errorf("lib=%d presence count = %d, want 1 (no cross-contamination)", lib.id, len(presences))
		}
	}
}

// TestSyncIdempotencePresenceSnapshotsMatch verifies that two no-change
// syncs produce presence snapshots that match on (library_id,
// calibre_book_id, file_hash) triples and have the same row count.
func TestSyncIdempotencePresenceSnapshotsMatch(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{id: 1, title: "S1", relPath: "A/S1 (1)", formats: []seedFormat{
			{format: "epub", name: "S1 - A", content: "s1"},
		}},
		{id: 2, title: "S2", relPath: "A/S2 (2)", formats: []seedFormat{
			{format: "pdf", name: "S2 - A", content: "s2"},
		}},
	})
	lib, err := svc.AddLibrary(ctx, "Snapshot Match Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	first, err := calibreRepo.ListPresenceForLastCompletedSync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("list first: %v", err)
	}

	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	second, err := calibreRepo.ListPresenceForLastCompletedSync(ctx, lib.ID)
	if err != nil {
		t.Fatalf("list second: %v", err)
	}

	if len(first) != len(second) {
		t.Fatalf("row count drift: first=%d second=%d", len(first), len(second))
	}

	type key struct {
		libraryID, calibreBookID int64
		hash                     string
	}
	mk := func(ps []models.CalibreBookPresence) map[key]int {
		m := make(map[key]int, len(ps))
		for _, p := range ps {
			h := ""
			if p.FileHash != nil {
				h = *p.FileHash
			}
			m[key{p.LibraryID, p.CalibreBookID, h}]++
		}
		return m
	}
	firstSet, secondSet := mk(first), mk(second)
	for k, v := range firstSet {
		if secondSet[k] != v {
			t.Errorf("tuple drift for %+v: first=%d second=%d", k, v, secondSet[k])
		}
	}
}

// panickingReader is a test stub for calibreReader that panics on ListBooksForSync.
type panickingReader struct{}

func (panickingReader) ListBooksForSync(ctx context.Context, includeFormats func(*calibre.CalibreBook) bool, observe func(*calibre.CalibreBook)) ([]calibre.CalibreBook, error) {
	panic("simulated reader panic")
}
func (panickingReader) GetBookForSync(context.Context, int64) (*calibre.CalibreBook, error) {
	return nil, nil
}
func (panickingReader) GetBookAuthors(ctx context.Context, bookID int64) ([]calibre.CalibreAuthor, error) {
	return nil, nil
}
func (panickingReader) GetBookTags(ctx context.Context, bookID int64) ([]string, error) {
	return nil, nil
}
func (panickingReader) GetBookSeries(ctx context.Context, bookID int64) (*calibre.CalibreSeries, error) {
	return nil, nil
}
func (panickingReader) GetBookPublisher(ctx context.Context, bookID int64) (string, error) {
	return "", nil
}
func (panickingReader) GetBookLanguage(ctx context.Context, bookID int64) (string, error) {
	return "", nil
}
func (panickingReader) GetBookRating(ctx context.Context, bookID int64) (*float64, error) {
	return nil, nil
}
func (panickingReader) GetBookFormats(ctx context.Context, bookID int64) ([]calibre.CalibreFormat, error) {
	return nil, nil
}
func (panickingReader) Close() error { return nil }

// TestSyncPanicRecoveryMarksFailed: a panic inside doSync must surface as a
// sync_log in 'failed' status with a non-empty error_message, not as a
// process crash.
func TestSyncPanicRecoveryMarksFailed(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDB(t, dir)

	lib, err := svc.AddLibrary(ctx, "Panic Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}

	svc.SetReaderOpenerForTest(func(libraryPath string) (services.CalibreReaderForTest, error) {
		return panickingReader{}, nil
	})

	syncLog, err := svc.Sync(ctx, lib.ID)
	if err == nil {
		t.Fatal("Sync returned nil error, want panic-converted error")
	}
	if syncLog == nil {
		t.Fatal("syncLog = nil")
	}
	if syncLog != nil && syncLog.Status != "failed" {
		t.Errorf("status = %q, want failed", syncLog.Status)
	}
	if syncLog != nil && syncLog.ErrorMessage == "" {
		t.Error("error_message is empty, want populated")
	}
}

// erroringReader is a test stub that returns a hand-crafted error from
// ListBooks mimicking an inner wrap like reader.ListBooks does in production.
type erroringReader struct {
	listErr error
}

func (r erroringReader) ListBooksForSync(ctx context.Context, includeFormats func(*calibre.CalibreBook) bool, observe func(*calibre.CalibreBook)) ([]calibre.CalibreBook, error) {
	return nil, r.listErr
}
func (erroringReader) GetBookForSync(context.Context, int64) (*calibre.CalibreBook, error) {
	return nil, nil
}
func (erroringReader) GetBookAuthors(ctx context.Context, bookID int64) ([]calibre.CalibreAuthor, error) {
	return nil, nil
}
func (erroringReader) GetBookFormats(ctx context.Context, bookID int64) ([]calibre.CalibreFormat, error) {
	return nil, nil
}
func (erroringReader) GetBookTags(ctx context.Context, bookID int64) ([]string, error) {
	return nil, nil
}
func (erroringReader) GetBookSeries(ctx context.Context, bookID int64) (*calibre.CalibreSeries, error) {
	return nil, nil
}
func (erroringReader) GetBookPublisher(ctx context.Context, bookID int64) (string, error) {
	return "", nil
}
func (erroringReader) GetBookLanguage(ctx context.Context, bookID int64) (string, error) {
	return "", nil
}
func (erroringReader) GetBookRating(ctx context.Context, bookID int64) (*float64, error) {
	return nil, nil
}
func (erroringReader) Close() error { return nil }

// TestSyncErrorWrapDoesNotDoubleAndIncludesLibraryLabel verifies that the
// outer wrap around reader.ListBooksForSync no longer collides with the reader's
// own "listing calibre books" prefix, and that the returned error names the
// library so operators know which one failed.
func TestSyncErrorWrapDoesNotDoubleAndIncludesLibraryLabel(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	const libLabel = "Primary Library"
	dir := t.TempDir()
	createTestCalibreDB(t, dir)

	lib, err := svc.AddLibrary(ctx, libLabel, dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}

	// Mimic reader.go's inner wrap so the composed message matches what
	// production code produces end-to-end.
	innerErr := errors.New("listing calibre books: SQL logic error: no such column: b.isbn")
	svc.SetReaderOpenerForTest(func(libraryPath string) (services.CalibreReaderForTest, error) {
		return erroringReader{listErr: innerErr}, nil
	})

	syncLog, err := svc.Sync(ctx, lib.ID)
	if err == nil {
		t.Fatal("Sync returned nil error, want reader failure propagated")
	}
	msg := err.Error()
	if strings.Contains(msg, "listing calibre books: listing calibre books") {
		t.Errorf("error message contains doubled wrap prefix: %q", msg)
	}
	if !strings.Contains(msg, libLabel) {
		t.Errorf("error message %q does not include library label %q", msg, libLabel)
	}
	if syncLog == nil {
		t.Fatal("syncLog = nil, want populated failure record")
	}
	if syncLog != nil && syncLog.Status != "failed" {
		t.Errorf("status = %q, want failed", syncLog.Status)
	}
	if syncLog != nil && strings.Contains(syncLog.ErrorMessage, "listing calibre books: listing calibre books") {
		t.Errorf("sync_log.error_message contains doubled wrap prefix: %q", syncLog.ErrorMessage)
	}
	if !strings.Contains(syncLog.ErrorMessage, libLabel) {
		t.Errorf("sync_log.error_message %q does not include library label %q", syncLog.ErrorMessage, libLabel)
	}
}

// createTestCalibreDBWithEnrichment seeds a Calibre metadata.db that
// exercises the full enrichment surface the Wave-3 importer cares about:
// multi-author books, tags, publishers, series, language, and rating.
// Book 10 has two authors so the two-authors attribution assertion can
// use a real row instead of synthesizing one.
func createTestCalibreDBWithEnrichment(t *testing.T, dir string) string {
	t.Helper()

	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open(db.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening test calibre db: %v", err)
	}
	defer cdb.Close()

	if _, err := cdb.Exec(calibreSchema); err != nil {
		t.Fatalf("creating calibre schema: %v", err)
	}

	seed := `
		INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified)
		VALUES
			(10, 'Co-Authored Book', 'Co-Authored Book', '2021-01-01T00:00:00+00:00', '2021-01-01T00:00:00+00:00', 2.0, 'Adams, Jane & Brown, John', 'Jane Adams/Co-Authored Book (10)', 0, '2024-01-15T10:30:00+00:00');

		INSERT INTO authors (id, name, sort, link) VALUES
			(10, 'Jane Adams', 'Adams, Jane', ''),
			(11, 'John Brown', 'Brown, John', '');
		INSERT INTO books_authors_link (id, book, author) VALUES
			(100, 10, 10),
			(101, 10, 11);

		INSERT INTO tags (id, name) VALUES
			(50, 'fiction'),
			(51, 'classic');
		INSERT INTO books_tags_link (id, book, tag) VALUES
			(500, 10, 50),
			(501, 10, 51);

		INSERT INTO publishers (id, name, sort) VALUES
			(60, 'Penguin Classics', 'Penguin Classics');
		INSERT INTO books_publishers_link (id, book, publisher) VALUES
			(600, 10, 60);

		INSERT INTO series (id, name, sort) VALUES
			(70, 'The Chronicles', 'Chronicles, The');
		INSERT INTO books_series_link (id, book, series) VALUES
			(700, 10, 70);

		INSERT INTO languages (id, lang_code) VALUES (80, 'eng');
		INSERT INTO books_languages_link (id, book, lang_code, item_order) VALUES
			(800, 10, 80, 0);

		INSERT INTO ratings (id, rating) VALUES (90, 8);
		INSERT INTO books_ratings_link (id, book, rating) VALUES
			(900, 10, 90);

		INSERT INTO comments (id, book, text) VALUES
			(1000, 10, 'A long-form description from Calibre comments.');
	`
	if _, err := cdb.Exec(seed); err != nil {
		t.Fatalf("seeding enrichment data: %v", err)
	}
	return dir
}

// TestCalibreSyncService_EnrichmentEndToEnd verifies Slice-B: a full sync
// populates every Wave-3 column on the resulting *models.Book, links both
// authors with role='author', persists tags via SetBookTags, resolves the
// publisher / series to ids (not empty strings), and carries the series
// position across. This is the backstop that catches any future regression
// where a field stops being surfaced to the book-detail page.
func TestCalibreSyncService_EnrichmentEndToEnd(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithEnrichment(t, dir)

	lib, err := svc.AddLibrary(ctx, "Enrichment Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	bookRepo := db.NewBookRepository(database)
	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings: %v", err)
	}
	if len(mappings) != 1 {
		t.Fatalf("ListBookMappings returned %d, want 1", len(mappings))
	}
	book, err := bookRepo.GetByID(ctx, mappings[0].BookID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}

	if book.Language != "eng" {
		t.Errorf("Language = %q, want \"eng\"", book.Language)
	}
	if book.Rating == nil || *book.Rating != 4.0 {
		var got any = book.Rating
		if book.Rating != nil {
			got = *book.Rating
		}
		t.Errorf("Rating = %v, want 4.0 (calibre 8/10)", got)
	}
	if book.PublisherID == nil {
		t.Error("PublisherID is nil, want publisher FK populated")
	} else {
		pub, err := bookRepo.GetPublisherByID(ctx, *book.PublisherID)
		if err != nil {
			t.Errorf("GetPublisherByID: %v", err)
		} else if pub.Name != "Penguin Classics" {
			t.Errorf("publisher name = %q, want %q", pub.Name, "Penguin Classics")
		}
	}
	if book.SeriesID == nil {
		t.Error("SeriesID is nil, want series FK populated")
	} else {
		series, err := bookRepo.GetSeriesByID(ctx, *book.SeriesID)
		if err != nil {
			t.Errorf("GetSeriesByID: %v", err)
		} else if series.Name != "The Chronicles" {
			t.Errorf("series name = %q, want %q", series.Name, "The Chronicles")
		}
	}
	if book.SeriesPosition == nil || *book.SeriesPosition != 2.0 {
		var got any = book.SeriesPosition
		if book.SeriesPosition != nil {
			got = *book.SeriesPosition
		}
		t.Errorf("SeriesPosition = %v, want 2.0", got)
	}

	// Authors: both linked with role='author'.
	bookAuthors, err := bookRepo.GetBookAuthors(ctx, book.ID)
	if err != nil {
		t.Fatalf("GetBookAuthors: %v", err)
	}
	if len(bookAuthors) != 2 {
		t.Fatalf("GetBookAuthors returned %d rows, want 2", len(bookAuthors))
	}
	for _, ba := range bookAuthors {
		if ba.Role != "author" {
			t.Errorf("book_author role = %q, want %q", ba.Role, "author")
		}
	}

	// Tags: both survive the sync. We deliberately do not hit the internal
	// tag cache — re-query via TagRepository so the assertion exercises the
	// same read path the UI would.
	tagRepo := db.NewTagRepository(database)
	tagIDs, err := bookRepo.GetBookTags(ctx, book.ID)
	if err != nil {
		t.Fatalf("GetBookTags: %v", err)
	}
	if len(tagIDs) != 2 {
		t.Fatalf("GetBookTags returned %d ids, want 2", len(tagIDs))
	}
	gotTags := make(map[string]struct{})
	for _, id := range tagIDs {
		tag, err := tagRepo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("tagRepo.GetByID(%d): %v", id, err)
		}
		gotTags[tag.Name] = struct{}{}
	}
	for _, want := range []string{"fiction", "classic"} {
		if _, ok := gotTags[want]; !ok {
			t.Errorf("tag %q missing from book_tags after sync; got %v", want, gotTags)
		}
	}

	_ = strings.Contains // keep import live across slices
}

// TestCalibreSyncService_TwoAuthorsBothLinked is the focused attribution
// regression test requested in Wave-3 Slice-B: a two-author book lands
// with exactly two book_authors rows, both role='author', even when the
// same sync touches enrichment (tags, publisher, etc). Small and targeted
// so a failure points directly at the author-link path.
func TestCalibreSyncService_TwoAuthorsBothLinked(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithEnrichment(t, dir)

	lib, err := svc.AddLibrary(ctx, "Two Authors Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings: %v", err)
	}
	if len(mappings) != 1 {
		t.Fatalf("want 1 mapping, got %d", len(mappings))
	}
	bookID := mappings[0].BookID

	bookAuthors, err := bookRepo.GetBookAuthors(ctx, bookID)
	if err != nil {
		t.Fatalf("GetBookAuthors: %v", err)
	}
	if len(bookAuthors) != 2 {
		t.Fatalf("got %d book_authors rows, want 2", len(bookAuthors))
	}
	names := make(map[string]struct{})
	for _, ba := range bookAuthors {
		if ba.Role != "author" {
			t.Errorf("role = %q, want %q", ba.Role, "author")
		}
		a, err := authorRepo.GetByID(ctx, ba.AuthorID)
		if err != nil {
			t.Fatalf("authorRepo.GetByID(%d): %v", ba.AuthorID, err)
		}
		names[a.Name] = struct{}{}
	}
	for _, want := range []string{"Jane Adams", "John Brown"} {
		if _, ok := names[want]; !ok {
			t.Errorf("missing author %q in book_authors; got %v", want, names)
		}
	}

	// Also assert the companion invariants: enrichment from the same sync
	// didn't regress the author link step (e.g. by clobbering book_authors
	// during tag/publisher writes).
	tagIDs, err := bookRepo.GetBookTags(ctx, bookID)
	if err != nil {
		t.Fatalf("GetBookTags: %v", err)
	}
	if len(tagIDs) == 0 {
		t.Errorf("tags were not persisted alongside authors; len=0")
	}
}

// TestCalibreSyncService_NoPublisherOrSeriesLeavesFKsNil is the m1 negative
// test: a book with NO books_publishers_link and NO books_series_link rows
// must land with PublisherID, SeriesID, and SeriesPosition all nil.
// Without this guard a future change that conflates "empty publisher
// string" with "no publisher at all" could silently attach an "unnamed"
// publisher or a phantom series to every book.
func TestCalibreSyncService_NoPublisherOrSeriesLeavesFKsNil(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open(db.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening test calibre db: %v", err)
	}
	if _, err := cdb.Exec(calibreSchema); err != nil {
		cdb.Close()
		t.Fatalf("creating calibre schema: %v", err)
	}
	seed := `
		INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified)
		VALUES (20, 'No Publisher No Series', 'No Publisher No Series', '2021-01-01T00:00:00+00:00', '2021-01-01T00:00:00+00:00', 1.0, 'Solo, Han', 'Han Solo/No Publisher No Series (20)', 0, '2024-01-15T10:30:00+00:00');

		INSERT INTO authors (id, name, sort, link) VALUES (20, 'Han Solo', 'Solo, Han', '');
		INSERT INTO books_authors_link (id, book, author) VALUES (200, 20, 20);
	`
	if _, err := cdb.Exec(seed); err != nil {
		cdb.Close()
		t.Fatalf("seeding no-publisher/series data: %v", err)
	}
	cdb.Close()

	lib, err := svc.AddLibrary(ctx, "No Publisher Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	bookRepo := db.NewBookRepository(database)
	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings: %v", err)
	}
	if len(mappings) != 1 {
		t.Fatalf("want 1 mapping, got %d", len(mappings))
	}
	book, err := bookRepo.GetByID(ctx, mappings[0].BookID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if book.PublisherID != nil {
		t.Errorf("PublisherID = %v, want nil", *book.PublisherID)
	}
	if book.SeriesID != nil {
		t.Errorf("SeriesID = %v, want nil", *book.SeriesID)
	}
	if book.SeriesPosition != nil {
		t.Errorf("SeriesPosition = %v, want nil", *book.SeriesPosition)
	}
}

// TestCalibreSyncService_SeriesPositionZeroIsPersisted is the m4
// regression: Calibre models prequels as position 0.0 on a series. The
// old `cb.SeriesIndex != 0` guard silently dropped that legitimate
// position. This test seeds a book with series_index=0.0 AND a real
// series row, then asserts the persisted book carries
// SeriesPosition == 0.0 rather than nil.
func TestCalibreSyncService_SeriesPositionZeroIsPersisted(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "metadata.db")
	cdb, err := sql.Open(db.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening test calibre db: %v", err)
	}
	if _, err := cdb.Exec(calibreSchema); err != nil {
		cdb.Close()
		t.Fatalf("creating calibre schema: %v", err)
	}
	seed := `
		INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified)
		VALUES (30, 'Prequel', 'Prequel', '2021-01-01T00:00:00+00:00', '2021-01-01T00:00:00+00:00', 0.0, 'Author, A.', 'A Author/Prequel (30)', 0, '2024-01-15T10:30:00+00:00');

		INSERT INTO authors (id, name, sort, link) VALUES (30, 'A. Author', 'Author, A.', '');
		INSERT INTO books_authors_link (id, book, author) VALUES (300, 30, 30);

		INSERT INTO series (id, name, sort) VALUES (31, 'Prequel Series', 'Prequel Series');
		INSERT INTO books_series_link (id, book, series) VALUES (301, 30, 31);
	`
	if _, err := cdb.Exec(seed); err != nil {
		cdb.Close()
		t.Fatalf("seeding prequel series data: %v", err)
	}
	cdb.Close()

	lib, err := svc.AddLibrary(ctx, "Prequel Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	bookRepo := db.NewBookRepository(database)
	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings: %v", err)
	}
	if len(mappings) != 1 {
		t.Fatalf("want 1 mapping, got %d", len(mappings))
	}
	book, err := bookRepo.GetByID(ctx, mappings[0].BookID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if book.SeriesID == nil {
		t.Fatal("SeriesID is nil, want populated (book is in a series)")
	}
	if book.SeriesPosition == nil {
		t.Fatal("SeriesPosition is nil, want 0.0 (prequel position must not be dropped)")
	}
	if *book.SeriesPosition != 0.0 {
		t.Errorf("SeriesPosition = %v, want 0.0", *book.SeriesPosition)
	}
}

// TestCalibreSyncService_RejectsFormatNameTraversal asserts that a poisoned
// Calibre data.name carrying a `..` parent-traversal token is REJECTED at
// the calibre.SafeFilenameSegment chokepoint inside hashFormatsForBook /
// buildBookFormatRows (CRITICAL-2 in PR-C2 review).
//
// We seed the metadata.db with a legitimate book entry but rewrite its
// data.name column to "../../etc/passwd" via a direct SQL UPDATE. We also
// place a sentinel file at the path the malicious join would resolve to —
// outside the library root — so that if the validator is removed and the
// hasher actually opens that file, the resulting digital_files row would
// carry the sentinel hash. The assertion is two-fold: (1) book_formats
// MUST land with a NULL/empty relative_path (no malicious join leaked),
// and (2) no digital_files row exists with the sentinel hash for the book.
func TestCalibreSyncService_RejectsFormatNameTraversal(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	libRoot := t.TempDir()
	createTestCalibreDBWithFormats(t, libRoot, []seedBookWithFormats{
		{
			id:      1,
			title:   "Poisoned",
			relPath: "Author/Poisoned (1)",
			formats: []seedFormat{
				// Seed with a benign name first so the on-disk file is
				// written under bookDir; we'll mutate the metadata.db to
				// substitute the malicious name post-seed.
				{format: "epub", name: "Poisoned - Author", content: "epub-bytes"},
			},
		},
	})

	// Plant a sentinel file outside libRoot at the location the malicious
	// `../../<malicious>.epub` join WOULD resolve to. If the validator is
	// removed and the hasher follows the traversal, the resulting hash
	// will match this sentinel's content.
	sentinelDir := filepath.Dir(libRoot)
	sentinelName := "lit-ledger-evil-sentinel"
	sentinelPath := filepath.Join(sentinelDir, sentinelName+".epub")
	if err := os.WriteFile(sentinelPath, []byte("evil-sentinel-bytes"), 0o600); err != nil {
		t.Fatalf("planting sentinel: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(sentinelPath) })

	// Mutate metadata.db: rewrite data.name on the seed row so the next
	// sync sees the poisoned name. cb.Path is "Author/Poisoned (1)"
	// (depth 2 under libRoot), so three `..` segments escape libRoot
	// entirely and resolve into sentinelDir, where the sentinel lives.
	maliciousName := "../../../" + sentinelName
	cdb, err := sql.Open(db.DriverName(), filepath.Join(libRoot, "metadata.db"))
	if err != nil {
		t.Fatalf("open poisoned metadata.db: %v", err)
	}
	if _, err := cdb.Exec(`UPDATE data SET name = ? WHERE book = 1 AND format = 'EPUB'`, maliciousName); err != nil {
		cdb.Close()
		t.Fatalf("poisoning data.name: %v", err)
	}
	cdb.Close()

	lib, err := svc.AddLibrary(ctx, "Traversal Library", libRoot)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	mappings, err := calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		t.Fatalf("ListBookMappings: %v", err)
	}
	if len(mappings) != 1 {
		t.Fatalf("mappings = %d, want 1", len(mappings))
	}
	bookID := mappings[0].BookID

	// (1) book_formats MUST NOT have built a relative_path from the
	//     poisoned name. The format row is allowed (the FORMAT itself is
	//     valid metadata); only the path must be sanitized away.
	bookFormatRepo := db.NewBookFormatRepository(database)
	formats, err := bookFormatRepo.ListByBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListByBook: %v", err)
	}
	for _, f := range formats {
		if f.RelativePath == "" {
			continue
		}
		if strings.Contains(f.RelativePath, "..") {
			t.Errorf("book_formats relative_path %q contains parent-traversal token; validator failed to reject malicious name", f.RelativePath)
		}
		if strings.Contains(f.RelativePath, sentinelName) {
			t.Errorf("book_formats relative_path %q references sentinel %q; malicious name leaked into persisted path", f.RelativePath, sentinelName)
		}
	}

	// (2) No digital_files row should carry the sentinel's SHA-256.
	//     If the validator is removed, hashFormatsForBook would open and
	//     digest the sentinel and persist its hash here.
	// SHA-256 of literal "evil-sentinel-bytes" (matches the file written
	// above). If the validator allows traversal, hashFormatsForBook would
	// open the sentinel and persist this digest.
	const sentinelHash = "5f2ff81dbab7b97021d9bfe3043f44b58d22e0334aa971f96bd4e0832d0e82c3"
	row := database.Reader().QueryRow(
		`SELECT COUNT(1) FROM digital_files df
		 INNER JOIN editions e ON df.edition_id = e.id
		 WHERE e.book_id = ? AND df.file_hash = ?`,
		bookID, sentinelHash,
	)
	var n int
	if err := row.Scan(&n); err != nil {
		// Schema-level failure (column rename, etc.) — surface loudly so
		// a future migration drift does not silently neuter this guard.
		t.Fatalf("query digital_files for sentinel hash: %v", err)
	}
	if n != 0 {
		t.Errorf("digital_files contains %d rows whose hash matches the sentinel; the traversal escaped libRoot", n)
	}

	// Defense in depth: also assert no digital_files row references a
	// path containing `..`. This catches any traversal that landed on a
	// different on-disk file than the sentinel (different content => the
	// hash check above would not fire, but the persisted path WOULD show
	// the traversal token).
	rows, err := database.Reader().Query(
		`SELECT df.file_path FROM digital_files df
		 INNER JOIN editions e ON df.edition_id = e.id
		 WHERE e.book_id = ?`,
		bookID,
	)
	if err != nil {
		t.Fatalf("query digital_files paths: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var rp string
		if err := rows.Scan(&rp); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if strings.Contains(rp, "..") || strings.Contains(rp, sentinelName) {
			t.Errorf("digital_files relative_path %q indicates traversal leaked through the validator", rp)
		}
	}
}

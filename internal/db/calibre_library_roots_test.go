package db

import (
	"context"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// seedLibraryRootFixture inserts a Calibre library and returns its id.
func seedLibraryRootFixture(t *testing.T, database *DB, name, path string, active bool) int64 {
	t.Helper()
	isActive := 0
	if active {
		isActive = 1
	}
	res, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO calibre_libraries (name, library_path, is_active, created_at, updated_at)
		 VALUES (?, ?, ?, 1000, 1000)`,
		name, path, isActive,
	)
	if err != nil {
		t.Fatalf("insert calibre_libraries(%q): %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}
	return id
}

func seedBookForLibraryRoot(t *testing.T, database *DB, title string) int64 {
	t.Helper()
	res, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO books (title, source, created_at, updated_at)
		 VALUES (?, 'calibre', 1000, 1000)`,
		title,
	)
	if err != nil {
		t.Fatalf("insert books(%q): %v", title, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}
	return id
}

func mapBookToLibrary(t *testing.T, repo *CalibreRepository, libraryID, calibreBookID, bookID int64) {
	t.Helper()
	if _, err := repo.CreateBookMapping(context.Background(), &models.CalibreBookMapping{
		LibraryID:     libraryID,
		CalibreBookID: calibreBookID,
		BookID:        bookID,
		LastSyncAt:    models.UnixTime{},
	}); err != nil {
		t.Fatalf("CreateBookMapping: %v", err)
	}
}

// A book's format paths are relative to the library it synced from, so the
// resolver must answer per book. Before this was per-book, every book resolved
// against the first active library and anything in a second library 404'd
// (Ambiguous-Interactive/lit-ledger#74).
func TestListLibraryRootsForBookScopesRootsToTheBook(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	firstID := seedLibraryRootFixture(t, database, "first", "/libraries/first", true)
	secondID := seedLibraryRootFixture(t, database, "second", "/libraries/second", true)

	inFirst := seedBookForLibraryRoot(t, database, "Book In First")
	inSecond := seedBookForLibraryRoot(t, database, "Book In Second")
	mapBookToLibrary(t, repo, firstID, 101, inFirst)
	mapBookToLibrary(t, repo, secondID, 202, inSecond)

	first, err := repo.ListLibraryRootsForBook(ctx, inFirst)
	if err != nil {
		t.Fatalf("ListLibraryRootsForBook(first): %v", err)
	}
	if len(first.ActiveRoots) != 1 || first.ActiveRoots[0] != "/libraries/first" {
		t.Fatalf("roots for book in first library = %v, want [/libraries/first]", first.ActiveRoots)
	}
	if !first.Mapped {
		t.Fatal("book in first library reported as unmapped")
	}

	second, err := repo.ListLibraryRootsForBook(ctx, inSecond)
	if err != nil {
		t.Fatalf("ListLibraryRootsForBook(second): %v", err)
	}
	if len(second.ActiveRoots) != 1 || second.ActiveRoots[0] != "/libraries/second" {
		t.Fatalf("roots for book in second library = %v, want [/libraries/second]", second.ActiveRoots)
	}
}

func TestListLibraryRootsForBookOverlapOrderingAndFiltering(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	// Ids are assigned in insert order, so "second" sorts after "first".
	firstID := seedLibraryRootFixture(t, database, "first", "/libraries/first", true)
	secondID := seedLibraryRootFixture(t, database, "second", "/libraries/second", true)
	inactiveID := seedLibraryRootFixture(t, database, "retired", "/libraries/retired", false)
	blankID := seedLibraryRootFixture(t, database, "blank", "   ", true)

	bookID := seedBookForLibraryRoot(t, database, "Shared Book")
	// The same book present in several libraries is the documented overlap
	// case; it may also map twice into one library under two calibre ids.
	mapBookToLibrary(t, repo, secondID, 1, bookID)
	mapBookToLibrary(t, repo, firstID, 2, bookID)
	mapBookToLibrary(t, repo, firstID, 3, bookID)
	mapBookToLibrary(t, repo, inactiveID, 4, bookID)
	mapBookToLibrary(t, repo, blankID, 5, bookID)

	got, err := repo.ListLibraryRootsForBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListLibraryRootsForBook: %v", err)
	}

	// Ordered by library id (deterministic), deduplicated, inactive and
	// blank-path libraries excluded.
	want := []string{"/libraries/first", "/libraries/second"}
	if len(got.ActiveRoots) != len(want) {
		t.Fatalf("roots = %v, want %v", got.ActiveRoots, want)
	}
	for i := range want {
		if got.ActiveRoots[i] != want[i] {
			t.Fatalf("roots = %v, want %v", got.ActiveRoots, want)
		}
	}
	if !got.Mapped {
		t.Fatal("mapped book reported as unmapped")
	}
}

// A book whose libraries have all been deactivated has no active roots but is
// still mapped. Callers need both facts: reporting only the empty slice would
// make it indistinguishable from a manual/import book, and the caller's
// first-active-library fallback would then serve an unrelated library's file.
func TestListLibraryRootsForBookReportsMappedWhenEveryLibraryIsInactive(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)

	activeID := seedLibraryRootFixture(t, database, "active", "/libraries/active", true)
	retiredID := seedLibraryRootFixture(t, database, "retired", "/libraries/retired", false)
	_ = activeID

	bookID := seedBookForLibraryRoot(t, database, "Retired Library Book")
	mapBookToLibrary(t, repo, retiredID, 1, bookID)

	got, err := repo.ListLibraryRootsForBook(context.Background(), bookID)
	if err != nil {
		t.Fatalf("ListLibraryRootsForBook: %v", err)
	}
	if len(got.ActiveRoots) != 0 {
		t.Fatalf("active roots = %v, want none (its only library is inactive)", got.ActiveRoots)
	}
	if !got.Mapped {
		t.Fatal("book mapped to an inactive library reported as unmapped")
	}
}

func TestListLibraryRootsForBookReturnsNothingForUnmappedBook(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)

	seedLibraryRootFixture(t, database, "only", "/libraries/only", true)
	unmapped := seedBookForLibraryRoot(t, database, "Manual Book")

	got, err := repo.ListLibraryRootsForBook(context.Background(), unmapped)
	if err != nil {
		t.Fatalf("ListLibraryRootsForBook: %v", err)
	}
	if len(got.ActiveRoots) != 0 {
		t.Fatalf("roots for unmapped book = %v, want none (the caller applies its own fallback)", got.ActiveRoots)
	}
	if got.Mapped {
		t.Fatal("book with no calibre_book_mappings row reported as mapped")
	}
}

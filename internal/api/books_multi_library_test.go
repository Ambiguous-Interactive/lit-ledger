package api_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// seedSecondCalibreLibrary adds another ACTIVE Calibre library and returns its
// id and on-disk root. setupCoverTestServer already seeded the first one.
func seedSecondCalibreLibrary(t *testing.T, database *db.DB, name string) (int64, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "metadata.db"), []byte("fake"), 0o644); err != nil {
		t.Fatalf("seed metadata.db: %v", err)
	}
	query := database.Dialect().RewritePlaceholders(
		`INSERT INTO calibre_libraries (name, library_path, is_active, created_at, updated_at)
		 VALUES (?, ?, 1, 1000, 1000)`)
	res, err := database.Writer().ExecContext(context.Background(), query, name, root)
	if err != nil {
		t.Fatalf("insert calibre_libraries(%q): %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}
	return id, root
}

func deactivateCalibreLibrary(t *testing.T, database *db.DB, libraryID int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"UPDATE calibre_libraries SET is_active = 0 WHERE id = ?")
	if _, err := database.Writer().ExecContext(context.Background(), query, libraryID); err != nil {
		t.Fatalf("deactivating calibre library %d: %v", libraryID, err)
	}
}

func mapBookToCalibreLibrary(t *testing.T, database *db.DB, libraryID, calibreBookID, bookID int64) {
	t.Helper()
	if _, err := db.NewCalibreRepository(database).CreateBookMapping(
		context.Background(),
		&models.CalibreBookMapping{
			LibraryID:     libraryID,
			CalibreBookID: calibreBookID,
			BookID:        bookID,
			LastSyncAt:    models.UnixTime{},
		},
	); err != nil {
		t.Fatalf("CreateBookMapping: %v", err)
	}
}

func writeLibraryFile(t *testing.T, root, rel string, contents []byte) {
	t.Helper()
	abs := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q): %v", filepath.Dir(abs), err)
	}
	if err := os.WriteFile(abs, contents, 0o644); err != nil {
		t.Fatalf("WriteFile(%q): %v", abs, err)
	}
}

// book_formats.relative_path is relative to the library a book synced from,
// and the row does not record which one. Resolving every book against the
// first active library made covers and downloads 404 for anything living in a
// second library — the reported "download links just don't work"
// (Ambiguous-Interactive/lit-ledger#74). Both surfaces must resolve per book.
func TestBookMediaResolvesAgainstTheBooksOwnCalibreLibrary(t *testing.T) {
	t.Parallel()

	e, firstRoot, database := setupCoverTestServer(t)
	secondID, secondRoot := seedSecondCalibreLibrary(t, database, "second")

	relCover := filepath.Join("Author", "Book", "cover.jpg")
	relFormat := filepath.Join("Author", "Book", "book.epub")
	// The files exist ONLY under the second library. Under the old
	// instance-wide resolver both requests resolved against firstRoot.
	writeLibraryFile(t, secondRoot, relCover, []byte{0xff, 0xd8, 0xff, 0xe0})
	writeLibraryFile(t, secondRoot, relFormat, []byte("second library epub"))
	if _, err := os.Stat(filepath.Join(firstRoot, relFormat)); !os.IsNotExist(err) {
		t.Fatalf("fixture invalid: format must not exist under the first library root")
	}

	bookID := seedBookRow(t, database, &models.Book{
		Title:          "Book In Second Library",
		CoverImagePath: relCover,
		Source:         "calibre",
	})
	mapBookToCalibreLibrary(t, database, secondID, 1, bookID)
	seedBookFormats(t, database, bookID, []models.BookFormat{
		{BookID: bookID, Format: "epub", RelativePath: relFormat, SizeBytes: 19},
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", bookID), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("cover status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookID), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "second library epub" {
		t.Fatalf("download body = %q, want the second library's file", got)
	}
}

// A book whose mapped library does not hold the file still 404s: probing the
// book's own roots must not fall back to scanning unrelated libraries.
func TestBookDownloadDoesNotFallBackToAnotherLibrarysFile(t *testing.T) {
	t.Parallel()

	e, firstRoot, database := setupCoverTestServer(t)
	secondID, _ := seedSecondCalibreLibrary(t, database, "second")

	rel := filepath.Join("Author", "Book", "book.epub")
	// The file exists only under the FIRST library, which this book is not
	// mapped to. Serving it would leak another library's bytes.
	writeLibraryFile(t, firstRoot, rel, []byte("first library epub"))

	bookID := seedBookRow(t, database, &models.Book{
		Title:  "Mapped To Empty Library",
		Source: "calibre",
	})
	mapBookToCalibreLibrary(t, database, secondID, 2, bookID)
	seedBookFormats(t, database, bookID, []models.BookFormat{
		{BookID: bookID, Format: "epub", RelativePath: rel, SizeBytes: 18},
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookID), nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("download status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); len(got) > 0 && got == "first library epub" {
		t.Fatal("download served a file from a library the book is not mapped to")
	}
}

// A book mapped ONLY to deactivated libraries is still a mapped book. Treating
// its empty active-root set as "never mapped" would fall back to the first
// active library and serve that library's file at the same relative path.
func TestBookDownloadDoesNotFallBackWhenEveryMappedLibraryIsInactive(t *testing.T) {
	t.Parallel()

	e, firstRoot, database := setupCoverTestServer(t)
	inactiveID, inactiveRoot := seedSecondCalibreLibrary(t, database, "retired")
	deactivateCalibreLibrary(t, database, inactiveID)

	rel := filepath.Join("Author", "Book", "book.epub")
	// The same relative layout exists in both libraries — the collision that
	// makes a wrong-root resolution serve real bytes instead of 404ing.
	writeLibraryFile(t, firstRoot, rel, []byte("first library epub"))
	writeLibraryFile(t, inactiveRoot, rel, []byte("retired library epub"))

	bookID := seedBookRow(t, database, &models.Book{
		Title:  "Mapped Only To A Retired Library",
		Source: "calibre",
	})
	mapBookToCalibreLibrary(t, database, inactiveID, 3, bookID)
	seedBookFormats(t, database, bookID, []models.BookFormat{
		{BookID: bookID, Format: "epub", RelativePath: rel, SizeBytes: 18},
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookID), nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("download status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got == "first library epub" {
		t.Fatal("download served a file from a library the book is not mapped to")
	}
}

// Books with no Calibre mapping (manual / import sources) keep the historical
// first-active-library behaviour rather than losing their media.
func TestBookMediaFallsBackToFirstActiveLibraryForUnmappedBooks(t *testing.T) {
	t.Parallel()

	e, firstRoot, database := setupCoverTestServer(t)
	seedSecondCalibreLibrary(t, database, "second")

	rel := filepath.Join("Author", "Manual", "book.epub")
	writeLibraryFile(t, firstRoot, rel, []byte("manual epub"))

	bookID := seedBookRow(t, database, &models.Book{
		Title:  "Unmapped Book",
		Source: "manual",
	})
	seedBookFormats(t, database, bookID, []models.BookFormat{
		{BookID: bookID, Format: "epub", RelativePath: rel, SizeBytes: 11},
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookID), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "manual epub" {
		t.Fatalf("download body = %q, want %q", got, "manual epub")
	}
}

func TestMixedCalibreDownloadVerifiesLegacyBytes(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	e, legacyRoot, database := setupCoverTestServer(t)
	trackedID, trackedRoot := seedSecondCalibreLibrary(t, database, "tracked")
	bookID := seedBookRow(t, database, &models.Book{Title: "Mixed copies", Source: "calibre"})
	repo := db.NewCalibreRepository(database)
	legacy, err := repo.GetLibraryByPath(ctx, legacyRoot)
	if err != nil {
		t.Fatal(err)
	}
	mapBookToCalibreLibrary(t, database, legacy.ID, 1, bookID)
	tracked := &models.CalibreBookMapping{LibraryID: trackedID, CalibreBookID: 2, BookID: bookID, SourceBookUUID: "tracked-uuid"}
	if _, err := repo.CreateBookMapping(ctx, tracked); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := repo.RefreshMappedBook(ctx, tracked.ID, trackedRoot, "Mixed copies", tracked.SourceBookUUID, "", nil, db.CalibreSourceFields{}); err != nil {
		t.Fatal(err)
	}
	editionID, err := db.NewEditionsRepository(database).UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID: bookID, SourceID: "calibre", Format: "epub",
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("Book", "original.epub")
	original := []byte("observed epub bytes")
	hash := fmt.Sprintf("%x", sha256.Sum256(original))
	if _, err := repo.InsertDigitalFileForEdition(ctx, editionID, path, hash, 1); err != nil {
		t.Fatal(err)
	}
	for _, copy := range []struct {
		location string
		content  []byte
		status   int
	}{
		{location: legacyRoot, content: original, status: http.StatusOK},
		{location: t.TempDir(), content: []byte("unrelated epub bytes"), status: http.StatusNotFound},
	} {
		legacy.LibraryPath = copy.location
		if err := repo.UpdateLibrary(ctx, legacy); err != nil {
			t.Fatal(err)
		}
		writeLibraryFile(t, copy.location, path, copy.content)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookID), nil))
		if rec.Code != copy.status || (copy.status == http.StatusOK && rec.Body.String() != string(original)) {
			t.Fatalf("download status = %d, want %d. body = %q", rec.Code, copy.status, rec.Body.String())
		}
	}
}

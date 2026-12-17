package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
	"github.com/labstack/echo/v5"
)

// setupCoverTestServer mirrors setupTestServer but additionally seeds a
// Calibre library row so the cover handler's library-root resolver can
// find a root. The caller gets back the echo instance, the library root
// on disk, and the DB handle.
func setupCoverTestServer(t *testing.T) (*echo.Echo, string, *db.DB) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "cover-test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// A valid Calibre library directory must exist on disk for AddLibrary
	// to accept it. The cover handler only needs the directory to be
	// resolvable; the metadata.db content is irrelevant.
	libraryRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(libraryRoot, "metadata.db"), []byte("fake"), 0o644); err != nil {
		t.Fatalf("seed metadata.db: %v", err)
	}
	_, err = database.Writer().ExecContext(context.Background(),
		`INSERT INTO calibre_libraries (name, library_path, is_active, created_at, updated_at)
		 VALUES ('test', ?, 1, 1000, 1000)`,
		libraryRoot,
	)
	if err != nil {
		t.Fatalf("insert calibre_libraries: %v", err)
	}

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	installDefaultAuthHeaderMiddlewareForTest(t, e)
	cfg := &config.Config{
		DBPath:  dbPath,
		DataDir: t.TempDir(),
	}
	svcs := api.RegisterRoutes(e, database, cfg, nil, nil, nil, nil)
	t.Cleanup(svcs.StopBackground)
	return e, libraryRoot, database
}

// seedBookRow writes a books row directly (skipping the service layer so
// the test can set cover_image_path / cover_image_url without any
// validation shenanigans) and returns the new id.
func seedBookRow(t *testing.T, database *db.DB, book *models.Book) int64 {
	t.Helper()
	if book.Source == "" {
		book.Source = "manual"
	}
	result, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO books (title, cover_image_path, cover_image_url, source, created_at, updated_at)
		 VALUES (?, ?, ?, ?, 1000, 1000)`,
		book.Title, book.CoverImagePath, book.CoverImageURL, book.Source,
	)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}
	return id
}

func TestBookCover_ContentTypeByExtension(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		ext      string
		wantMIME string
	}{
		{"jpg", ".jpg", "image/jpeg"},
		{"jpeg", ".jpeg", "image/jpeg"},
		{"png", ".png", "image/png"},
		{"webp", ".webp", "image/webp"},
		{"gif", ".gif", "image/gif"},
		{"unknown", ".xyz", "application/octet-stream"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e, libraryRoot, database := setupCoverTestServer(t)

			relPath := filepath.Join("Author", "Book (1)", "cover"+tc.ext)
			abs := filepath.Join(libraryRoot, relPath)
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			payload := []byte{0xFF, 0xD8, 0xFF, 0xE0, 'J', 'F', 'I', 'F'}
			if err := os.WriteFile(abs, payload, 0o644); err != nil {
				t.Fatalf("write cover: %v", err)
			}

			id := seedBookRow(t, database, &models.Book{
				Title:          "Test",
				CoverImagePath: relPath,
			})

			req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", id), nil)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get(echo.HeaderContentType); got != tc.wantMIME {
				t.Errorf("Content-Type = %q, want %q", got, tc.wantMIME)
			}
			if !bytes.Equal(rec.Body.Bytes(), payload) {
				t.Errorf("body mismatch: got %v, want %v", rec.Body.Bytes(), payload)
			}
			if got := rec.Header().Get("Cache-Control"); got != "private, max-age=3600" {
				t.Errorf("Cache-Control = %q, want private, max-age=3600", got)
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
		})
	}
}

func TestBookCover_AbsoluteSymlinkStaysWithinLibrary(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		outside bool
		status  int
	}{
		{name: "inside", status: http.StatusOK},
		{name: "outside", outside: true, status: http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			e, root, database := setupCoverTestServer(t)
			target := filepath.Join(root, "target")
			if test.outside {
				target = t.TempDir()
			}
			writeLibraryFile(t, target, "cover.jpg", []byte("cover bytes"))
			testutil.RequireSymlink(t, target, filepath.Join(root, "link"))
			id := seedBookRow(t, database, &models.Book{Title: "Link", CoverImagePath: filepath.Join("link", "cover.jpg")})

			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", id), nil))
			if rec.Code != test.status || (test.status == http.StatusOK && rec.Body.String() != "cover bytes") {
				t.Fatalf("cover status = %d, want %d. body=%s", rec.Code, test.status, rec.Body.String())
			}
		})
	}
}

func TestBookCover_RejectsMalformedURL(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		url  string
	}{
		{"scheme_only", "https:"},
		{"malformed_http", "http:/malformed"},
		{"scheme_relative", "//evil.com/cover.jpg"},
		{"https_opaque", "https:opaque"},
		{"embedded_credentials", "https://user:password@example.com/cover.jpg"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e, _, database := setupCoverTestServer(t)
			id := seedBookRow(t, database, &models.Book{
				Title:         "Test",
				CoverImageURL: tc.url,
			})

			req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", id), nil)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Errorf("status = %d, want 404 for url %q; body=%s",
					rec.Code, tc.url, rec.Body.String())
			}
		})
	}
}

func TestSanitizeDownloadFilename_StripsBIDIOverride(t *testing.T) {
	t.Parallel()

	// Download this handler via a real HTTP request so we exercise the
	// full path and can assert the outbound Content-Disposition header.
	e, libraryRoot, database := setupCoverTestServer(t)

	relPath := filepath.Join("Author", "DL", "dl.epub")
	abs := filepath.Join(libraryRoot, relPath)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, []byte("payload"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	// The BIDI override U+202E inside the title would otherwise render
	// "evil.gpj" as "gpj.live" in a right-to-left-aware UI. The
	// sanitizer must drop the override rune entirely.
	title := "\u202eevil.gpj"
	id := seedBookRow(t, database, &models.Book{Title: title})
	seedBookFormats(t, database, id, []models.BookFormat{
		{BookID: id, Format: "epub", RelativePath: relPath, SizeBytes: 7},
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	disp := rec.Header().Get("Content-Disposition")
	if disp == "" {
		t.Fatalf("Content-Disposition missing")
	}
	if strings.ContainsRune(disp, '\u202e') {
		t.Errorf("Content-Disposition contains RTL override rune: %q", disp)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

func TestBookCover_RedirectsWhenURLPresent(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{
		Title:         "Test",
		CoverImageURL: "https://example.com/cover.jpg",
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302; body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "https://example.com/cover.jpg" {
		t.Errorf("Location = %q, want https://example.com/cover.jpg", got)
	}
}

func TestBookCover_Returns404WhenNoCoverConfigured(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Test"})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

func TestBookCover_RejectsPathTraversal(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{
		Title:          "Test",
		CoverImagePath: "../etc/passwd",
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code == http.StatusOK {
		t.Fatalf("status = 200, must NOT serve traversal path; body=%s", rec.Body.String())
	}
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 or 404", rec.Code)
	}
}

func TestBookCover_RejectsAbsolutePath(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{
		Title:          "Test",
		CoverImagePath: "/etc/passwd",
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("status = 200, must NOT serve absolute path; body=%s", rec.Body.String())
	}
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 or 404", rec.Code)
	}
}

func TestBookCover_RejectsNonHTTPSchemeURL(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{
		Title:         "Test",
		CoverImageURL: "file:///etc/passwd",
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("status = 200, must NOT redirect to file:// URL; body=%s", rec.Body.String())
	}
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 or 404", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// Formats endpoints
// ---------------------------------------------------------------------------

func seedBookFormats(t *testing.T, database *db.DB, bookID int64, formats []models.BookFormat) {
	t.Helper()
	repo := db.NewBookFormatRepository(database)
	if err := repo.Replace(context.Background(), bookID, formats); err != nil {
		t.Fatalf("Replace formats: %v", err)
	}
}

func TestBookFormats_ReturnsList(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Test"})
	seedBookFormats(t, database, id, []models.BookFormat{
		{BookID: id, Format: "epub", RelativePath: "a/b.epub", SizeBytes: 100},
		{BookID: id, Format: "pdf", RelativePath: "a/b.pdf", SizeBytes: 200},
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []models.BookFormat `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("got %d formats, want 2", len(resp.Data))
	}
	if resp.Data[0].Format != "epub" || resp.Data[1].Format != "pdf" {
		t.Errorf("formats order = [%s,%s], want [epub,pdf]", resp.Data[0].Format, resp.Data[1].Format)
	}
	if resp.Meta.Total != 2 {
		t.Errorf("meta.total = %d, want 2", resp.Meta.Total)
	}
}

func TestBookDetail_IncludesFormats(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Test"})
	seedBookFormats(t, database, id, []models.BookFormat{
		{BookID: id, Format: "epub", RelativePath: "a/b.epub", SizeBytes: 100},
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var resp struct {
		Data struct {
			ID      int64               `json:"id"`
			Formats []models.BookFormat `json:"formats"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data.Formats) != 1 || resp.Data.Formats[0].Format != "epub" {
		t.Errorf("formats = %+v, want [epub]", resp.Data.Formats)
	}
}

func TestBookDetail_OmitsFormatsWhenNone(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Test"})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	// Assert "formats" key is absent from the serialized JSON so the
	// DTO's omitempty is exercised. A nil or empty slice would have the
	// key present with [], which the frontend treats as "loaded zero"
	// rather than "never had".
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	data, _ := raw["data"].(map[string]any)
	if _, present := data["formats"]; present {
		t.Errorf("formats key present in response, want absent; body=%s", rec.Body.String())
	}
}

func TestBookDownload_ServesFile(t *testing.T) {
	t.Parallel()

	e, libraryRoot, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Downloadable"})

	relPath := filepath.Join("Author", "DL (1)", "DL - Author.epub")
	abs := filepath.Join(libraryRoot, relPath)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	payload := []byte("fake-epub-payload")
	if err := os.WriteFile(abs, payload, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	seedBookFormats(t, database, id, []models.BookFormat{
		{BookID: id, Format: "epub", RelativePath: relPath, SizeBytes: int64(len(payload))},
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Equal(rec.Body.Bytes(), payload) {
		t.Errorf("body mismatch")
	}
	disp := rec.Header().Get("Content-Disposition")
	if disp == "" {
		t.Errorf("Content-Disposition missing")
	}
}

func TestBookDownload_404ForUnknownFormat(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "X"})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/mobi/download", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestBookDownload_RejectsTraversal(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "X"})
	seedBookFormats(t, database, id, []models.BookFormat{
		{BookID: id, Format: "epub", RelativePath: "../etc/passwd"},
	})

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("status = 200, must NOT serve traversal path")
	}
}

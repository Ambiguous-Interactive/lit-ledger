package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"path/filepath"

	"github.com/labstack/echo/v5"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func setupTestServer(t *testing.T) (*echo.Echo, *db.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	installDefaultAuthHeaderMiddlewareForTest(t, e)
	cfg := &config.Config{
		DBPath:  dbPath,
		DataDir: t.TempDir(),
	}
	svcs := api.RegisterRoutes(e, database, cfg, nil, nil, nil, nil)
	t.Cleanup(svcs.StopBackground)
	return e, database
}

func parseJSON(t *testing.T, body *bytes.Buffer, target any) {
	t.Helper()
	if err := json.NewDecoder(body).Decode(target); err != nil {
		t.Fatalf("failed to decode JSON response: %v\nBody: %s", err, body.String())
	}
}

var defaultAuthTokens sync.Map
var defaultAuthTokensMu sync.Mutex

func doRequest(t *testing.T, e *echo.Echo, method, path string, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doRequestRaw(t, e, method, path, body, "", nil)
}

func doRequestRaw(t *testing.T, e *echo.Echo, method, path, body, remoteAddr string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	if method == http.MethodPost || method == http.MethodPut {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func installDefaultAuthHeaderMiddlewareForTest(t *testing.T, e *echo.Echo) {
	t.Helper()
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if c.Request().Header.Get(echo.HeaderAuthorization) == "" &&
				testRequestUsesDefaultBearer(c.Request().Method, c.Request().URL.Path) {
				c.Request().Header.Set(echo.HeaderAuthorization, "Bearer "+defaultAuthTokenForTest(t, e))
			}
			return next(c)
		}
	})
}

func testRequestUsesDefaultBearer(method, path string) bool {
	if strings.EqualFold(method, http.MethodOptions) {
		return false
	}
	requestPath := path
	if before, _, ok := strings.Cut(requestPath, "?"); ok {
		requestPath = before
	}
	if !strings.HasPrefix(requestPath, "/api/") {
		return false
	}
	switch {
	case strings.HasPrefix(requestPath, "/api/auth/"):
		return false
	case requestPath == "/api/webhooks/ebook-ready":
		return false
	case requestPath == "/api/health":
		return false
	case requestPath == "/api/push/test":
		return false
	case requestPath == "/api/admin/reattribute-source":
		return false
	case requestPath == "/api/push/devices/test":
		return false
	default:
		return true
	}
}

func defaultAuthTokenForTest(t *testing.T, e *echo.Echo) string {
	t.Helper()
	if token, ok := defaultAuthTokens.Load(e); ok {
		return token.(string)
	}
	defaultAuthTokensMu.Lock()
	defer defaultAuthTokensMu.Unlock()
	if token, ok := defaultAuthTokens.Load(e); ok {
		return token.(string)
	}

	rec := doRequestRaw(t, e, http.MethodPost, "/api/auth/bootstrap",
		`{"displayName":"API Test Admin","email":"api-test-admin@example.test"}`,
		"", nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("default auth bootstrap status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			SessionToken string `json:"sessionToken"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.SessionToken == "" {
		t.Fatal("default auth bootstrap returned empty sessionToken")
	}
	actual, _ := defaultAuthTokens.LoadOrStore(e, resp.Data.SessionToken)
	return actual.(string)
}

// ---------------------------------------------------------------------------
// 1. Books CRUD
// ---------------------------------------------------------------------------

func TestBooksCRUD(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Create
	rec := doRequest(t, e, http.MethodPost, "/api/books", `{"title":"The Go Programming Language"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var createResp struct {
		Data struct {
			ID        int64  `json:"id"`
			Title     string `json:"title"`
			CreatedAt string `json:"createdAt"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &createResp)
	if createResp.Data.ID == 0 {
		t.Fatal("Create: expected non-zero id")
	}
	if createResp.Data.Title != "The Go Programming Language" {
		t.Fatalf("Create: expected title 'The Go Programming Language', got %q", createResp.Data.Title)
	}
	if createResp.Data.CreatedAt == "" {
		t.Fatal("Create: expected non-empty createdAt")
	}
	bookID := createResp.Data.ID

	// Get by ID
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", bookID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GetByID: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var getResp struct {
		Data struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &getResp)
	if getResp.Data.ID != bookID {
		t.Fatalf("GetByID: expected id %d, got %d", bookID, getResp.Data.ID)
	}
	if getResp.Data.Title != "The Go Programming Language" {
		t.Fatalf("GetByID: expected title 'The Go Programming Language', got %q", getResp.Data.Title)
	}

	// List
	rec = doRequest(t, e, http.MethodGet, "/api/books", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 1 {
		t.Fatalf("List: expected 1 book, got %d", len(listResp.Data))
	}
	if listResp.Meta.Total != 1 {
		t.Fatalf("List: expected total=1, got %d", listResp.Meta.Total)
	}
	if listResp.Data[0].ID != bookID {
		t.Fatalf("List: expected book id %d, got %d", bookID, listResp.Data[0].ID)
	}

	// Update
	rec = doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d", bookID), `{"title":"Updated Title"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updateResp struct {
		Data struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &updateResp)
	if updateResp.Data.Title != "Updated Title" {
		t.Fatalf("Update: expected title 'Updated Title', got %q", updateResp.Data.Title)
	}

	// Delete
	rec = doRequest(t, e, http.MethodDelete, fmt.Sprintf("/api/books/%d", bookID), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Delete: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Get deleted book -> 404
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", bookID), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Get deleted: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 2. Books Validation
// ---------------------------------------------------------------------------

func TestBooksValidation(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{
			name:       "Create with empty title",
			method:     http.MethodPost,
			path:       "/api/books",
			body:       `{"title":""}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "Create with invalid JSON",
			method:     http.MethodPost,
			path:       "/api/books",
			body:       `{invalid json`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "Get with non-numeric ID",
			method:     http.MethodGet,
			path:       "/api/books/abc",
			body:       "",
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "Get with non-existent ID",
			method:     http.MethodGet,
			path:       "/api/books/99999",
			body:       "",
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequest(t, e, tt.method, tt.path, tt.body)
			if rec.Code != tt.wantStatus {
				t.Errorf("expected status %d, got %d: %s", tt.wantStatus, rec.Code, rec.Body.String())
			}
			// Verify error response structure
			var errResp struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &errResp)
			if errResp.Error.Code != tt.wantStatus {
				t.Errorf("expected error code %d, got %d", tt.wantStatus, errResp.Error.Code)
			}
			if errResp.Error.Message == "" {
				t.Error("expected non-empty error message")
			}
		})
	}
}

// TestBookDetailIncludesEnrichmentFields covers the Wave-2 API contract:
// GET /api/books/{id} must surface the new summary / rating / coverImageUrl
// scalar fields and resolve publisher_id / series_id into nested objects.
// Payload is seeded via the repo (rather than the Create endpoint) because
// the Create DTO is intentionally unchanged in Wave 2 — the enrichment write
// path belongs to the Wave-3 importer.
func TestBookDetailIncludesEnrichmentFields(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)

	repo := db.NewBookRepository(database)
	ctx := context.Background()

	pubID, err := repo.UpsertPublisher(ctx, nil, "Bantam")
	if err != nil {
		t.Fatalf("UpsertPublisher: %v", err)
	}
	seriesID, err := repo.UpsertSeries(ctx, nil, "Foundation", "Foundation")
	if err != nil {
		t.Fatalf("UpsertSeries: %v", err)
	}

	// Use direct SQL for the book insert so we don't need to import the
	// models package here — the repo Create path already has dedicated
	// coverage in internal/db/books_test.go.
	pos := 3.0
	res, err := database.Writer().ExecContext(ctx, `INSERT INTO books
		(title, summary, rating, cover_image_url, publisher_id, series_id, series_position, source, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'manual', ?, ?)`,
		"Second Foundation", "Short blurb", 4.5, "https://example.test/cover.jpg",
		pubID, seriesID, pos, time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("inserting book: %v", err)
	}
	bookID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("last insert id: %v", err)
	}

	rec := doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", bookID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GetByID: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data struct {
			ID             int64    `json:"id"`
			Title          string   `json:"title"`
			Summary        string   `json:"summary"`
			Rating         *float64 `json:"rating"`
			CoverImageURL  string   `json:"coverImageUrl"`
			PublisherID    *int64   `json:"publisherId"`
			SeriesID       *int64   `json:"seriesId"`
			SeriesPosition *float64 `json:"seriesPosition"`
			Publisher      *struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"publisher"`
			Series *struct {
				ID       int64    `json:"id"`
				Name     string   `json:"name"`
				Position *float64 `json:"position"`
			} `json:"series"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)

	if resp.Data.ID != bookID {
		t.Fatalf("id = %d, want %d", resp.Data.ID, bookID)
	}
	if resp.Data.Summary != "Short blurb" {
		t.Errorf("summary = %q, want %q", resp.Data.Summary, "Short blurb")
	}
	if resp.Data.Rating == nil || *resp.Data.Rating != 4.5 {
		t.Errorf("rating = %v, want 4.5", resp.Data.Rating)
	}
	if resp.Data.CoverImageURL != "https://example.test/cover.jpg" {
		t.Errorf("coverImageUrl = %q", resp.Data.CoverImageURL)
	}
	if resp.Data.PublisherID == nil || *resp.Data.PublisherID != pubID {
		t.Errorf("publisherId = %v, want %d", resp.Data.PublisherID, pubID)
	}
	if resp.Data.SeriesID == nil || *resp.Data.SeriesID != seriesID {
		t.Errorf("seriesId = %v, want %d", resp.Data.SeriesID, seriesID)
	}
	if resp.Data.SeriesPosition == nil || *resp.Data.SeriesPosition != pos {
		t.Errorf("seriesPosition = %v, want %v", resp.Data.SeriesPosition, pos)
	}
	if resp.Data.Publisher == nil {
		t.Fatal("publisher = nil, want resolved object")
	}
	if resp.Data.Publisher.Name != "Bantam" {
		t.Errorf("publisher.name = %q, want %q", resp.Data.Publisher.Name, "Bantam")
	}
	if resp.Data.Series == nil {
		t.Fatal("series = nil, want resolved object")
	}
	if resp.Data.Series.Name != "Foundation" {
		t.Errorf("series.name = %q, want %q", resp.Data.Series.Name, "Foundation")
	}
	if resp.Data.Series.Position == nil || *resp.Data.Series.Position != pos {
		t.Errorf("series.position = %v, want %v", resp.Data.Series.Position, pos)
	}
}

// TestBookDetailOmitsMissingEnrichment asserts the DTO correctly omits the
// nested publisher / series objects (and the scalar omitempty fields) when
// the book has no enrichment metadata. This is the baseline that existing
// clients depend on — any zero-value leakage into the JSON would break the
// "optional field" contract in the TS type.
func TestBookDetailOmitsMissingEnrichment(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/books", `{"title":"Bare"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: expected 201, got %d", rec.Code)
	}
	var createResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &createResp)

	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", createResp.Data.ID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GetByID: expected 200, got %d", rec.Code)
	}

	// Parse into a raw map so we can assert absent keys rather than zero values.
	var raw map[string]any
	parseJSON(t, rec.Body, &raw)
	data, ok := raw["data"].(map[string]any)
	if !ok {
		t.Fatalf("data not a map: %T", raw["data"])
	}
	for _, key := range []string{
		// Nested resolved objects:
		"publisher", "series",
		// New enrichment scalars (migration 018):
		"summary", "rating", "coverImageUrl", "publisherId", "seriesId", "seriesPosition",
		// Pre-existing omitempty scalars — pin these too so a future
		// refactor that, say, flips CoverImagePath from `omitempty` to
		// always-present trips this test loudly instead of silently
		// changing the wire format.
		"subtitle", "description", "pageCount", "language", "publicationDate", "coverImagePath",
	} {
		if _, present := data[key]; present {
			t.Errorf("key %q should be omitted for bare book, got %v", key, data[key])
		}
	}
}

// TestBookListAndDetailIncludeHasCover asserts the derived `hasCover`
// boolean flows through both the list and detail responses. The flag is a
// pure in-memory derivation over CoverImagePath / CoverImageURL — the
// library-grid UI uses it to decide whether to request
// /api/books/{id}/cover or render the placeholder directly, so mis-deriving
// it causes either wasted 404 round-trips or missing covers.
func TestBookListAndDetailIncludeHasCover(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	ctx := context.Background()

	// Book A: only a remote cover URL.
	resA, err := database.Writer().ExecContext(ctx, `INSERT INTO books
		(title, cover_image_url, source, created_at, updated_at)
		VALUES (?, ?, 'manual', ?, ?)`,
		"With URL", "https://example.test/cover.jpg",
		time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("insert A: %v", err)
	}
	idA, _ := resA.LastInsertId()

	// Book B: only a local cover path.
	resB, err := database.Writer().ExecContext(ctx, `INSERT INTO books
		(title, cover_image_path, source, created_at, updated_at)
		VALUES (?, ?, 'manual', ?, ?)`,
		"With Path", "covers/b.jpg",
		time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("insert B: %v", err)
	}
	idB, _ := resB.LastInsertId()

	// Book C: no cover signals at all.
	resC, err := database.Writer().ExecContext(ctx, `INSERT INTO books
		(title, source, created_at, updated_at)
		VALUES (?, 'manual', ?, ?)`,
		"Bare", time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("insert C: %v", err)
	}
	idC, _ := resC.LastInsertId()

	// Book D (M18 regression): cover_image_path is whitespace-only — a
	// common result of naive `COALESCE(trim(path), '')` paths in source
	// connectors. `bookHasCover` must TRIM before considering a path
	// present so the UI does not request /api/books/:id/cover for a
	// book that will inevitably 404.
	resD, err := database.Writer().ExecContext(ctx, `INSERT INTO books
		(title, cover_image_path, source, created_at, updated_at)
		VALUES (?, ?, 'manual', ?, ?)`,
		"Whitespace Path", "   ",
		time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("insert D: %v", err)
	}
	idD, _ := resD.LastInsertId()

	// Book E has a credential-bearing URL left by an older writer. It is not a
	// usable remote cover and must not make the client issue a known-404 media
	// request or receive credentials in the list DTO.
	resE, err := database.Writer().ExecContext(ctx, `INSERT INTO books
		(title, cover_image_url, source, created_at, updated_at)
		VALUES (?, ?, 'manual', ?, ?)`,
		"Credential URL", "https://user:password@example.test/cover.jpg",
		time.Now().UnixMilli(), time.Now().UnixMilli())
	if err != nil {
		t.Fatalf("insert E: %v", err)
	}
	idE, _ := resE.LastInsertId()

	// List: expect hasCover present on every row with the correct value.
	rec := doRequest(t, e, http.MethodGet, "/api/books", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []struct {
			ID            int64  `json:"id"`
			HasCover      bool   `json:"hasCover"`
			CoverImageURL string `json:"coverImageUrl"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &listResp)
	got := make(map[int64]bool, len(listResp.Data))
	for _, row := range listResp.Data {
		got[row.ID] = row.HasCover
	}
	if v, ok := got[idA]; !ok || !v {
		t.Errorf("list hasCover for URL-only book = %v (present=%v), want true", v, ok)
	}
	if v, ok := got[idB]; !ok || !v {
		t.Errorf("list hasCover for path-only book = %v (present=%v), want true", v, ok)
	}
	if v, ok := got[idC]; !ok || v {
		t.Errorf("list hasCover for bare book = %v (present=%v), want false", v, ok)
	}
	if v, ok := got[idD]; !ok || v {
		t.Errorf("list hasCover for whitespace-only path = %v (present=%v), want false", v, ok)
	}
	if v, ok := got[idE]; !ok || v {
		t.Errorf("list hasCover for credential URL = %v (present=%v), want false", v, ok)
	}
	var remoteURL string
	for _, row := range listResp.Data {
		if row.ID == idA {
			remoteURL = row.CoverImageURL
			break
		}
	}
	if remoteURL != "https://example.test/cover.jpg" {
		t.Errorf("list coverImageUrl = %q, want validated remote URL", remoteURL)
	}
	for _, row := range listResp.Data {
		if row.ID == idE && row.CoverImageURL != "" {
			t.Errorf("credential URL leaked through list coverImageUrl: %q", row.CoverImageURL)
		}
	}

	// Detail: each book's /api/books/{id} response must also carry hasCover
	// as a top-level key (omitempty is NOT set — false must serialize).
	for _, tc := range []struct {
		id   int64
		want bool
	}{{idA, true}, {idB, true}, {idC, false}, {idD, false}} {
		rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", tc.id), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GetByID %d: expected 200, got %d", tc.id, rec.Code)
		}
		var raw map[string]any
		parseJSON(t, rec.Body, &raw)
		data, _ := raw["data"].(map[string]any)
		v, present := data["hasCover"]
		if !present {
			t.Errorf("detail for %d missing hasCover key", tc.id)
			continue
		}
		if b, _ := v.(bool); b != tc.want {
			t.Errorf("detail hasCover for %d = %v, want %v", tc.id, b, tc.want)
		}
	}
}

// TestUpdateBookPreservesEnrichmentFields pins the M1 contract of
// PUT /api/books/{id}: a PUT body that only sets `title` must leave every
// enrichment column (summary, rating, cover_image_url, publisher_id,
// series_id, series_position) untouched. Before the merge-based Update
// handler, the handler wrote every column from the request unconditionally,
// which silently NULLed out any enrichment field the client did not re-send.
func TestUpdateBookPreservesEnrichmentFields(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)

	repo := db.NewBookRepository(database)
	ctx := context.Background()

	pubID, err := repo.UpsertPublisher(ctx, nil, "Tor Books")
	if err != nil {
		t.Fatalf("UpsertPublisher: %v", err)
	}
	seriesID, err := repo.UpsertSeries(ctx, nil, "Wheel of Time", "Wheel of Time")
	if err != nil {
		t.Fatalf("UpsertSeries: %v", err)
	}

	position := 5.0
	rating := 4.9
	original := &models.Book{
		Title:          "The Fires of Heaven",
		Summary:        "Rand rides into the Waste",
		Rating:         &rating,
		CoverImageURL:  "https://example.test/covers/wot5.jpg",
		CoverImagePath: "/covers/wot5.jpg",
		PublisherID:    &pubID,
		SeriesID:       &seriesID,
		SeriesPosition: &position,
	}
	if _, err := repo.Create(ctx, original); err != nil {
		t.Fatalf("repo.Create: %v", err)
	}

	rec := doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d", original.ID), `{"title":"The Fires of Heaven (Revised)"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", original.ID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET after PUT: expected 200, got %d", rec.Code)
	}

	var resp struct {
		Data struct {
			Title          string   `json:"title"`
			Summary        string   `json:"summary"`
			Rating         *float64 `json:"rating"`
			CoverImageURL  string   `json:"coverImageUrl"`
			CoverImagePath string   `json:"coverImagePath"`
			PublisherID    *int64   `json:"publisherId"`
			SeriesID       *int64   `json:"seriesId"`
			SeriesPosition *float64 `json:"seriesPosition"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)

	if resp.Data.Title != "The Fires of Heaven (Revised)" {
		t.Errorf("title = %q, want revised title", resp.Data.Title)
	}
	if resp.Data.Summary != "Rand rides into the Waste" {
		t.Errorf("summary after PUT: got %q, want preserved value", resp.Data.Summary)
	}
	if resp.Data.Rating == nil || *resp.Data.Rating != 4.9 {
		t.Errorf("rating after PUT: got %v, want 4.9", resp.Data.Rating)
	}
	if resp.Data.CoverImageURL != "https://example.test/covers/wot5.jpg" {
		t.Errorf("coverImageUrl after PUT: got %q, want preserved value", resp.Data.CoverImageURL)
	}
	if resp.Data.CoverImagePath != "/covers/wot5.jpg" {
		t.Errorf("coverImagePath after PUT: got %q, want preserved value", resp.Data.CoverImagePath)
	}
	if resp.Data.PublisherID == nil || *resp.Data.PublisherID != pubID {
		t.Errorf("publisherId after PUT: got %v, want %d", resp.Data.PublisherID, pubID)
	}
	if resp.Data.SeriesID == nil || *resp.Data.SeriesID != seriesID {
		t.Errorf("seriesId after PUT: got %v, want %d", resp.Data.SeriesID, seriesID)
	}
	if resp.Data.SeriesPosition == nil || *resp.Data.SeriesPosition != position {
		t.Errorf("seriesPosition after PUT: got %v, want %v", resp.Data.SeriesPosition, position)
	}
}

// ---------------------------------------------------------------------------
// 3. Authors CRUD
// ---------------------------------------------------------------------------

func TestAuthorsCRUD(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Create
	rec := doRequest(t, e, http.MethodPost, "/api/authors", `{"name":"Brian Kernighan","sortName":"Kernighan, Brian"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Data struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			SortName string `json:"sortName"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &createResp)
	if createResp.Data.ID == 0 {
		t.Fatal("Create: expected non-zero id")
	}
	if createResp.Data.Name != "Brian Kernighan" {
		t.Fatalf("Create: expected name 'Brian Kernighan', got %q", createResp.Data.Name)
	}
	authorID := createResp.Data.ID

	// Get by ID
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/authors/%d", authorID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GetByID: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var getResp struct {
		Data struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &getResp)
	if getResp.Data.ID != authorID {
		t.Fatalf("GetByID: expected id %d, got %d", authorID, getResp.Data.ID)
	}

	// List
	rec = doRequest(t, e, http.MethodGet, "/api/authors", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []json.RawMessage `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 1 {
		t.Fatalf("List: expected 1 author, got %d", len(listResp.Data))
	}
	if listResp.Meta.Total != 1 {
		t.Fatalf("List: expected total=1, got %d", listResp.Meta.Total)
	}

	// Update
	rec = doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/authors/%d", authorID), `{"name":"B. W. Kernighan","sortName":"Kernighan, B. W."}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updateResp struct {
		Data struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &updateResp)
	if updateResp.Data.Name != "B. W. Kernighan" {
		t.Fatalf("Update: expected name 'B. W. Kernighan', got %q", updateResp.Data.Name)
	}

	// Delete
	rec = doRequest(t, e, http.MethodDelete, fmt.Sprintf("/api/authors/%d", authorID), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Delete: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Get deleted -> 404
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/authors/%d", authorID), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Get deleted: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 4. Contacts CRUD
// ---------------------------------------------------------------------------

func TestContactsCRUD(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Create
	rec := doRequest(t, e, http.MethodPost, "/api/contacts", `{"name":"Alice Smith","email":"alice@example.com"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Data struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &createResp)
	if createResp.Data.ID == 0 {
		t.Fatal("Create: expected non-zero id")
	}
	if createResp.Data.Name != "Alice Smith" {
		t.Fatalf("Create: expected name 'Alice Smith', got %q", createResp.Data.Name)
	}
	contactID := createResp.Data.ID

	// Get by ID
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/contacts/%d", contactID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GetByID: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var getResp struct {
		Data struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &getResp)
	if getResp.Data.ID != contactID {
		t.Fatalf("GetByID: expected id %d, got %d", contactID, getResp.Data.ID)
	}
	if getResp.Data.Email != "alice@example.com" {
		t.Fatalf("GetByID: expected email 'alice@example.com', got %q", getResp.Data.Email)
	}

	// List
	rec = doRequest(t, e, http.MethodGet, "/api/contacts", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []json.RawMessage `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 1 {
		t.Fatalf("List: expected 1 contact, got %d", len(listResp.Data))
	}
	if listResp.Meta.Total != 1 {
		t.Fatalf("List: expected total=1, got %d", listResp.Meta.Total)
	}

	// Update
	rec = doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/contacts/%d", contactID), `{"name":"Alice Johnson","email":"alice.j@example.com"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updateResp struct {
		Data struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &updateResp)
	if updateResp.Data.Name != "Alice Johnson" {
		t.Fatalf("Update: expected name 'Alice Johnson', got %q", updateResp.Data.Name)
	}

	// Delete
	rec = doRequest(t, e, http.MethodDelete, fmt.Sprintf("/api/contacts/%d", contactID), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Delete: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Get deleted -> 404
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/contacts/%d", contactID), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Get deleted: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 5. Tags CRUD
// ---------------------------------------------------------------------------

func TestTagsCRUD(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Create
	rec := doRequest(t, e, http.MethodPost, "/api/tags", `{"name":"fiction","color":"#FF0000"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Data struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Color string `json:"color"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &createResp)
	if createResp.Data.ID == 0 {
		t.Fatal("Create: expected non-zero id")
	}
	if createResp.Data.Name != "fiction" {
		t.Fatalf("Create: expected name 'fiction', got %q", createResp.Data.Name)
	}
	tagID := createResp.Data.ID

	// Get by ID
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/tags/%d", tagID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GetByID: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var getResp struct {
		Data struct {
			ID    int64  `json:"id"`
			Name  string `json:"name"`
			Color string `json:"color"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &getResp)
	if getResp.Data.ID != tagID {
		t.Fatalf("GetByID: expected id %d, got %d", tagID, getResp.Data.ID)
	}
	if getResp.Data.Color != "#FF0000" {
		t.Fatalf("GetByID: expected color '#FF0000', got %q", getResp.Data.Color)
	}

	// List
	rec = doRequest(t, e, http.MethodGet, "/api/tags", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []json.RawMessage `json:"data"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 1 {
		t.Fatalf("List: expected 1 tag, got %d", len(listResp.Data))
	}

	// Update
	rec = doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/tags/%d", tagID), `{"name":"non-fiction","color":"#00FF00"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updateResp struct {
		Data struct {
			Name  string `json:"name"`
			Color string `json:"color"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &updateResp)
	if updateResp.Data.Name != "non-fiction" {
		t.Fatalf("Update: expected name 'non-fiction', got %q", updateResp.Data.Name)
	}
	if updateResp.Data.Color != "#00FF00" {
		t.Fatalf("Update: expected color '#00FF00', got %q", updateResp.Data.Color)
	}

	// Delete
	rec = doRequest(t, e, http.MethodDelete, fmt.Sprintf("/api/tags/%d", tagID), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Delete: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Get deleted -> 404
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/tags/%d", tagID), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Get deleted: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 6. Categories CRUD
// ---------------------------------------------------------------------------

func TestCategoriesCRUD(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Create
	rec := doRequest(t, e, http.MethodPost, "/api/categories", `{"name":"Science Fiction","slug":"sci-fi"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Data struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &createResp)
	if createResp.Data.ID == 0 {
		t.Fatal("Create: expected non-zero id")
	}
	if createResp.Data.Name != "Science Fiction" {
		t.Fatalf("Create: expected name 'Science Fiction', got %q", createResp.Data.Name)
	}
	if createResp.Data.Slug != "sci-fi" {
		t.Fatalf("Create: expected slug 'sci-fi', got %q", createResp.Data.Slug)
	}
	catID := createResp.Data.ID

	// Get by ID
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/categories/%d", catID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GetByID: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var getResp struct {
		Data struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &getResp)
	if getResp.Data.ID != catID {
		t.Fatalf("GetByID: expected id %d, got %d", catID, getResp.Data.ID)
	}

	// List
	rec = doRequest(t, e, http.MethodGet, "/api/categories", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []json.RawMessage `json:"data"`
	}
	parseJSON(t, rec.Body, &listResp)
	// Note: seed migration may have added default categories; just check ours is present
	found := false
	for _, raw := range listResp.Data {
		var cat struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(raw, &cat); err == nil && cat.ID == catID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("List: created category id %d not found in list", catID)
	}

	// Delete
	rec = doRequest(t, e, http.MethodDelete, fmt.Sprintf("/api/categories/%d", catID), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Delete: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// Get deleted -> 404
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/categories/%d", catID), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Get deleted: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 7. Loans Lifecycle
// ---------------------------------------------------------------------------

func TestLoansLifecycle(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	ctx := context.Background()
	now := time.Now().UTC().UnixMilli()

	// Insert prerequisite data directly via SQL
	// 1. Insert a book
	_, err := database.Writer().ExecContext(ctx,
		"INSERT INTO books (title, created_at, updated_at) VALUES (?, ?, ?)",
		"Loan Test Book", now, now)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	// 2. Insert an edition
	_, err = database.Writer().ExecContext(ctx,
		"INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, ?)",
		1, "hardcover", 1)
	if err != nil {
		t.Fatalf("insert edition: %v", err)
	}
	// 3. Insert a book_instance
	_, err = database.Writer().ExecContext(ctx,
		"INSERT INTO book_instances (edition_id, is_active) VALUES (?, ?)",
		1, 1)
	if err != nil {
		t.Fatalf("insert book_instance: %v", err)
	}

	// 4. Create a contact via API
	rec := doRequest(t, e, http.MethodPost, "/api/contacts", `{"name":"Bob Borrower"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create contact: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var contactResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &contactResp)
	contactID := contactResp.Data.ID

	// Create a loan
	loanBody := fmt.Sprintf(`{"bookInstanceId":1,"contactId":%d,"type":"lend"}`, contactID)
	rec = doRequest(t, e, http.MethodPost, "/api/loans", loanBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create loan: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var loanResp struct {
		Data struct {
			ID             int64  `json:"id"`
			BookInstanceID int64  `json:"bookInstanceId"`
			ContactID      int64  `json:"contactId"`
			Type           string `json:"type"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &loanResp)
	loanID := loanResp.Data.ID
	if loanID == 0 {
		t.Fatal("Create loan: expected non-zero id")
	}
	if loanResp.Data.Type != "lend" {
		t.Fatalf("Create loan: expected type 'lend', got %q", loanResp.Data.Type)
	}

	// Get loan
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/loans/%d", loanID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Get loan: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// List active loans
	rec = doRequest(t, e, http.MethodGet, "/api/loans", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List active loans: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var activeResp struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &activeResp)
	if len(activeResp.Data) != 1 {
		t.Fatalf("List active: expected 1 loan, got %d", len(activeResp.Data))
	}
	if activeResp.Data[0].ID != loanID {
		t.Fatalf("List active: expected loan id %d, got %d", loanID, activeResp.Data[0].ID)
	}

	// Return loan
	rec = doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/loans/%d/return", loanID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Return loan: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// List active loans after return -> should be empty
	rec = doRequest(t, e, http.MethodGet, "/api/loans", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List active after return: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var activeAfterResp struct {
		Data []json.RawMessage `json:"data"`
	}
	parseJSON(t, rec.Body, &activeAfterResp)
	if len(activeAfterResp.Data) != 0 {
		t.Fatalf("List active after return: expected 0 loans, got %d", len(activeAfterResp.Data))
	}

	// List by contact -> should have the loan (returned or not)
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/contacts/%d/loans", contactID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List by contact: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var byContactResp struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &byContactResp)
	if len(byContactResp.Data) != 1 {
		t.Fatalf("List by contact: expected 1 loan, got %d", len(byContactResp.Data))
	}
	if byContactResp.Data[0].ID != loanID {
		t.Fatalf("List by contact: expected loan id %d, got %d", loanID, byContactResp.Data[0].ID)
	}
}

// ---------------------------------------------------------------------------
// 8. Search
// ---------------------------------------------------------------------------

func TestSearch(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Create a book with a known title
	rec := doRequest(t, e, http.MethodPost, "/api/books", `{"title":"Quantum Mechanics for Engineers"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create book: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Search for it
	rec = doRequest(t, e, http.MethodGet, "/api/search?q=Quantum", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Search: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var searchResp struct {
		Data []struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &searchResp)
	if len(searchResp.Data) == 0 {
		t.Fatal("Search: expected at least 1 result, got 0")
	}
	found := false
	for _, b := range searchResp.Data {
		if strings.Contains(b.Title, "Quantum") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("Search: expected to find book with 'Quantum' in title")
	}

	// Search with empty query -> 400
	rec = doRequest(t, e, http.MethodGet, "/api/search?q=", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Search empty: expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 9. Pagination
// ---------------------------------------------------------------------------

func TestPagination(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Create 3 books
	titles := []string{"Pagination Book A", "Pagination Book B", "Pagination Book C"}
	for _, title := range titles {
		body := fmt.Sprintf(`{"title":%q}`, title)
		rec := doRequest(t, e, http.MethodPost, "/api/books", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("Create %q: expected 201, got %d: %s", title, rec.Code, rec.Body.String())
		}
	}

	// Page 1: limit=2, offset=0
	rec := doRequest(t, e, http.MethodGet, "/api/books?limit=2&offset=0", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Page 1: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var page1 struct {
		Data []json.RawMessage `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &page1)
	if len(page1.Data) != 2 {
		t.Fatalf("Page 1: expected 2 items, got %d", len(page1.Data))
	}
	if page1.Meta.Total != 3 {
		t.Fatalf("Page 1: expected total=3, got %d", page1.Meta.Total)
	}
	if page1.Meta.Limit != 2 {
		t.Fatalf("Page 1: expected limit=2, got %d", page1.Meta.Limit)
	}
	if page1.Meta.Offset != 0 {
		t.Fatalf("Page 1: expected offset=0, got %d", page1.Meta.Offset)
	}

	// Page 2: limit=2, offset=2
	rec = doRequest(t, e, http.MethodGet, "/api/books?limit=2&offset=2", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Page 2: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var page2 struct {
		Data []json.RawMessage `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &page2)
	if len(page2.Data) != 1 {
		t.Fatalf("Page 2: expected 1 item, got %d", len(page2.Data))
	}
	if page2.Meta.Total != 3 {
		t.Fatalf("Page 2: expected total=3, got %d", page2.Meta.Total)
	}
	if page2.Meta.Offset != 2 {
		t.Fatalf("Page 2: expected offset=2, got %d", page2.Meta.Offset)
	}
}

// ---------------------------------------------------------------------------
// 10. Empty Lists return [] not null
// ---------------------------------------------------------------------------

func TestEmptyLists(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	endpoints := []string{
		"/api/books",
		"/api/authors",
		"/api/contacts",
		"/api/loans",
		"/api/tags",
		"/api/categories",
	}

	for _, ep := range endpoints {
		t.Run(ep, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodGet, ep, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
			// Parse raw JSON to verify data is [] not null
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatalf("failed to unmarshal: %v", err)
			}
			data, ok := raw["data"]
			if !ok {
				t.Fatal("response missing 'data' key")
			}
			trimmed := strings.TrimSpace(string(data))
			if trimmed == "null" {
				t.Fatalf("expected empty array [], got null")
			}
			if trimmed != "[]" {
				// It's an array but may have default seed data (e.g., categories).
				// Just verify it starts with '['.
				if !strings.HasPrefix(trimmed, "[") {
					t.Fatalf("expected array, got %s", trimmed)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 11. Loan Validation
// ---------------------------------------------------------------------------

func TestLoanValidation(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{
			name:       "bookInstanceId is zero",
			body:       `{"bookInstanceId":0,"contactId":1,"type":"lend"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "contactId is zero",
			body:       `{"bookInstanceId":1,"contactId":0,"type":"lend"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid type",
			body:       `{"bookInstanceId":1,"contactId":1,"type":"invalid"}`,
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodPost, "/api/loans", tt.body)
			if rec.Code != tt.wantStatus {
				t.Errorf("expected status %d, got %d: %s", tt.wantStatus, rec.Code, rec.Body.String())
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 12. Loan Double Return -> 409 Conflict
// ---------------------------------------------------------------------------

func TestLoanDoubleReturn(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	ctx := context.Background()
	now := time.Now().UTC().UnixMilli()

	// Insert prerequisite data directly via SQL
	_, err := database.Writer().ExecContext(ctx,
		"INSERT INTO books (title, created_at, updated_at) VALUES (?, ?, ?)",
		"Double Return Book", now, now)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	_, err = database.Writer().ExecContext(ctx,
		"INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, ?)",
		1, "hardcover", 1)
	if err != nil {
		t.Fatalf("insert edition: %v", err)
	}
	_, err = database.Writer().ExecContext(ctx,
		"INSERT INTO book_instances (edition_id, is_active) VALUES (?, ?)",
		1, 1)
	if err != nil {
		t.Fatalf("insert book_instance: %v", err)
	}

	// Create a contact via API
	rec := doRequest(t, e, http.MethodPost, "/api/contacts", `{"name":"Double Return Contact"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create contact: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var contactResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &contactResp)
	contactID := contactResp.Data.ID

	// Create a loan
	loanBody := fmt.Sprintf(`{"bookInstanceId":1,"contactId":%d,"type":"lend"}`, contactID)
	rec = doRequest(t, e, http.MethodPost, "/api/loans", loanBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create loan: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var loanResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &loanResp)
	loanID := loanResp.Data.ID

	// Return the loan the first time -> 200
	rec = doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/loans/%d/return", loanID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("First return: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Return the loan a second time -> 409
	rec = doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/loans/%d/return", loanID), "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("Second return: expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 13. Author Validation
// ---------------------------------------------------------------------------

func TestAuthorValidation(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/authors", `{"name":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Create author with empty name: expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 14. Contact Validation
// ---------------------------------------------------------------------------

func TestContactValidation(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/contacts", `{"name":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Create contact with empty name: expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 15. Category Validation
// ---------------------------------------------------------------------------

func TestCategoryValidation(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{
			name:       "empty name",
			body:       `{"name":"","slug":"valid-slug"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "empty slug",
			body:       `{"name":"Valid Name","slug":""}`,
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodPost, "/api/categories", tt.body)
			if rec.Code != tt.wantStatus {
				t.Errorf("expected status %d, got %d: %s", tt.wantStatus, rec.Code, rec.Body.String())
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 16. Tag Validation
// ---------------------------------------------------------------------------

func TestTagValidation(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/tags", `{"name":"","color":"#FF0000"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Create tag with empty name: expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestTagCreateAndUpdateRejectInvalidBody(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{
			name:       "create invalid json",
			method:     http.MethodPost,
			path:       "/api/tags",
			body:       "{",
			wantStatus: http.StatusBadRequest,
		},
	}

	// Create one valid tag for update-path validation cases.
	createRec := doRequest(t, e, http.MethodPost, "/api/tags", `{"name":"fiction","color":"#FF0000"}`)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("setup create: expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, createRec.Body, &createResp)

	tests = append(tests, struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		name:       "update invalid json",
		method:     http.MethodPut,
		path:       fmt.Sprintf("/api/tags/%d", createResp.Data.ID),
		body:       "{",
		wantStatus: http.StatusBadRequest,
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequest(t, e, tt.method, tt.path, tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tt.wantStatus, rec.Code, rec.Body.String())
			}

			var errResp struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &errResp)
			if errResp.Error.Code != http.StatusBadRequest {
				t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
			}
			if !strings.Contains(errResp.Error.Message, "body: invalid request body") {
				t.Fatalf("error.message = %q, want invalid request body validation", errResp.Error.Message)
			}
		})
	}
}

func TestTagHandlersRejectInvalidID(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	tests := []struct {
		name              string
		method            string
		path              string
		body              string
		wantMessageSubstr string
	}{
		{
			name:              "get non-integer id",
			method:            http.MethodGet,
			path:              "/api/tags/not-an-int",
			wantMessageSubstr: "id: must be a valid integer",
		},
		{
			name:              "update non-positive id",
			method:            http.MethodPut,
			path:              "/api/tags/0",
			body:              `{"name":"updated","color":"#00FF00"}`,
			wantMessageSubstr: "id: must be a positive integer",
		},
		{
			name:              "delete non-positive id",
			method:            http.MethodDelete,
			path:              "/api/tags/-1",
			wantMessageSubstr: "id: must be a positive integer",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doRequest(t, e, tt.method, tt.path, tt.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}

			var errResp struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &errResp)
			if errResp.Error.Code != http.StatusBadRequest {
				t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
			}
			if !strings.Contains(errResp.Error.Message, tt.wantMessageSubstr) {
				t.Fatalf("error.message = %q, want substring %q", errResp.Error.Message, tt.wantMessageSubstr)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 17. ListByContact Not Found
// ---------------------------------------------------------------------------

func TestListByContactNotFound(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/contacts/99999/loans", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("ListByContact non-existent contact: expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

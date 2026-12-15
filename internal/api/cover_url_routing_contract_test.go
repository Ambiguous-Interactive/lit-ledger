package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// Cover URL routing contract — Fix 3.
//
// The frontend `routeCoverValue` helper is the canonical splitter that
// routes a single user-picked cover value across `coverImageUrl` (URL-
// shaped) vs `coverImagePath` (everything else). The backend mirror,
// `routeCoverFieldsForUpdate`, is defense-in-depth: any caller that
// forgets the frontend helper (CLI, scripts, alternate UI) gets the same
// "URL goes to the URL column" guarantee. Without this, the cover handler
// silently 404s for the affected row because it tries to resolve the URL
// string against the Calibre library root.
//
// These tests pin the contract: PUT a URL into `coverImagePath` → the
// stored row carries `coverImageURL` (and `coverImagePath` is empty).

// putBookJSON PUTs a JSON body and decodes the response as a map for
// flexible field probing. The Update handler returns the full
// bookDetailDTO shape post-Fix-3, so probing as a map keeps the test
// resilient to additional fields the DTO grows over time.
func putBookJSON(t *testing.T, e *echo.Echo, id int64, body string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/books/%d", id), strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/books/%d = %d; body=%s", id, rec.Code, rec.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode PUT response: %v; body=%s", err, rec.Body.String())
	}
	data, ok := raw["data"].(map[string]any)
	if !ok {
		t.Fatalf("PUT response missing data object: %s", rec.Body.String())
	}
	return data
}

func TestCoverURLRouting_URLInPathReroutesToURLColumn(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Original Title"})

	// PUT a URL into coverImagePath — the legacy bug. The reroute helper
	// MUST move it to coverImageURL and clear coverImagePath.
	data := putBookJSON(t, e, id, `{"coverImagePath":"https://example.com/x.jpg"}`)

	if got, _ := data["coverImageUrl"].(string); got != "https://example.com/x.jpg" {
		t.Errorf("coverImageUrl = %q, want https://example.com/x.jpg", got)
	}
	if got, _ := data["coverImagePath"].(string); got != "" {
		t.Errorf("coverImagePath = %q, want empty", got)
	}

	// And re-fetching via GET confirms the same shape persists.
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d", id), nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/books/%d = %d", id, rec.Code)
	}
	var fetched struct {
		Data struct {
			CoverImagePath string `json:"coverImagePath"`
			CoverImageURL  string `json:"coverImageUrl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &fetched); err != nil {
		t.Fatalf("decode GET: %v", err)
	}
	if fetched.Data.CoverImageURL != "https://example.com/x.jpg" {
		t.Errorf("GET coverImageUrl = %q, want URL", fetched.Data.CoverImageURL)
	}
	if fetched.Data.CoverImagePath != "" {
		t.Errorf("GET coverImagePath = %q, want empty", fetched.Data.CoverImagePath)
	}
}

func TestCoverURLRouting_ExplicitURLWinsOverPathReroute(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Original Title"})

	// Caller sets BOTH fields. coverImageUrl="https://y" wins; the
	// reroute MUST NOT clobber the explicit URL setting with the
	// path-derived URL. AND — per the "URL-shaped never lives on the
	// path column" invariant — the helper MUST also scrub the path
	// column when the field-merge wrote a URL string into it. The
	// alternative (leaving a URL on the path column) lets the next
	// caller that clears coverImageUrl re-introduce the original
	// /api/books/:id/cover 404 bug Fix 3 exists to prevent.
	body := `{"coverImagePath":"https://x.example/x.jpg","coverImageUrl":"https://y.example/y.jpg"}`
	data := putBookJSON(t, e, id, body)

	if got, _ := data["coverImageUrl"].(string); got != "https://y.example/y.jpg" {
		t.Errorf("coverImageUrl = %q, want explicit URL https://y.example/y.jpg", got)
	}
	// The path column MUST be cleared — a URL-shaped string never
	// lives on the path column, even when the caller naively sent
	// both fields in the same request.
	if got, _ := data["coverImagePath"].(string); got != "" {
		t.Errorf("coverImagePath = %q, want empty (URL-shaped value scrubbed off path column)", got)
	}
}

func TestCoverURLRouting_ExplicitURLWithPlainPath(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Original Title"})

	// Caller sets URL explicitly AND a legitimate Calibre-style path.
	// The URL wins on its own column, and the path stays put — only
	// URL-shaped path values get scrubbed. (Whether the cover handler
	// prefers URL over path at read time is a separate concern.) The
	// path is also TRIMMED on this branch so whitespace asymmetry
	// can't sneak in via the explicit-URL path either.
	body := `{"coverImagePath":"  Smith/Book/cover.jpg  ","coverImageUrl":"https://y.example/y.jpg"}`
	data := putBookJSON(t, e, id, body)

	if got, _ := data["coverImageUrl"].(string); got != "https://y.example/y.jpg" {
		t.Errorf("coverImageUrl = %q, want https://y.example/y.jpg", got)
	}
	if got, _ := data["coverImagePath"].(string); got != "Smith/Book/cover.jpg" {
		t.Errorf("coverImagePath = %q, want trimmed Smith/Book/cover.jpg", got)
	}
}

func TestCoverURLRouting_EmptyURLClearTriggersPathReroute(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Original Title"})

	// Caller sends coverImageUrl:"" (a "clear URL" intent) AND a
	// URL-shaped path value. The empty-URL clear MUST NOT short-circuit
	// the reroute — otherwise the row ends up with an empty URL column
	// AND a URL string on the path column, exactly the configuration
	// Fix 3 exists to prevent. The reroute promotes the path-shaped-as-
	// URL value to the URL field so the invariant ("URL-shaped never
	// lives on the path column") holds even when the caller's intent
	// was to clear the URL.
	body := `{"coverImagePath":"https://x.example/x.jpg","coverImageUrl":""}`
	data := putBookJSON(t, e, id, body)

	if got, _ := data["coverImageUrl"].(string); got != "https://x.example/x.jpg" {
		t.Errorf("coverImageUrl = %q, want path-derived URL https://x.example/x.jpg", got)
	}
	if got, _ := data["coverImagePath"].(string); got != "" {
		t.Errorf("coverImagePath = %q, want empty", got)
	}
}

func TestCoverURLRouting_PathIsTrimmed(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Original Title"})

	// Leading / trailing whitespace MUST be stripped before the path
	// value is persisted — otherwise the cover handler resolves
	// `" Smith/Book/cover.jpg"` against the library root and 404s.
	// The frontend `routeCoverValue` returns `trimmed` on both
	// branches; the backend mirrors the same trim for defense-in-depth
	// on non-frontend callers.
	data := putBookJSON(t, e, id, `{"coverImagePath":"  Smith/Book/cover.jpg  "}`)

	if got, _ := data["coverImagePath"].(string); got != "Smith/Book/cover.jpg" {
		t.Errorf("coverImagePath = %q, want trimmed Smith/Book/cover.jpg", got)
	}
	if got, _ := data["coverImageUrl"].(string); got != "" {
		t.Errorf("coverImageUrl = %q, want empty", got)
	}
}

func TestCoverURLRouting_DataURIStaysOnPath(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Original Title"})

	// data: URLs are not http/https — the cover handler's URL gate
	// would 404 them as redirect targets, so they must NOT be promoted
	// to the URL column. The path column will likely also fail to
	// resolve them, but the routing decision MUST stay consistent
	// with what the cover endpoint will accept.
	dataURI := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkAAIAAAoAAv/lxKUAAAAASUVORK5CYII="
	body := fmt.Sprintf(`{"coverImagePath":%q}`, dataURI)
	data := putBookJSON(t, e, id, body)

	if got, _ := data["coverImageUrl"].(string); got != "" {
		t.Errorf("coverImageUrl = %q, want empty (data: URI must not be promoted)", got)
	}
	if got, _ := data["coverImagePath"].(string); got != dataURI {
		t.Errorf("coverImagePath = %q, want preserved data: URI", got)
	}
}

func TestCoverURLRouting_PathPreservedWhenNotURLShaped(t *testing.T) {
	t.Parallel()

	e, _, database := setupCoverTestServer(t)
	id := seedBookRow(t, database, &models.Book{Title: "Original Title"})

	// Legitimate Calibre-style relative path — must be preserved as-is,
	// NOT mistakenly routed to coverImageUrl.
	data := putBookJSON(t, e, id, `{"coverImagePath":"Smith/Book/cover.jpg"}`)

	if got, _ := data["coverImagePath"].(string); got != "Smith/Book/cover.jpg" {
		t.Errorf("coverImagePath = %q, want Smith/Book/cover.jpg", got)
	}
	if got, _ := data["coverImageUrl"].(string); got != "" {
		t.Errorf("coverImageUrl = %q, want empty", got)
	}
}

func TestCoverURLRouting_OpaqueAndSchemeRelativeStayOnPath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		path string
	}{
		// Opaque URL (`https:opaque`) has no host → must NOT be
		// rerouted (would 404 on the cover handler anyway).
		{"opaque", "https:opaque"},
		// Scheme-relative `//evil` doesn't have a usable scheme.
		{"scheme-relative", "//evil.example.com/x.jpg"},
		// `https://` alone is malformed.
		{"https-only", "https://"},
		// file:// is not http/https — stays on path (will fail to
		// resolve anyway, but the reroute MUST NOT silently promote it
		// to a redirect target).
		{"file-scheme", "file:///etc/passwd"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e, _, database := setupCoverTestServer(t)
			id := seedBookRow(t, database, &models.Book{Title: "Original Title"})

			body := fmt.Sprintf(`{"coverImagePath":%q}`, tc.path)
			data := putBookJSON(t, e, id, body)

			if got, _ := data["coverImageUrl"].(string); got != "" {
				t.Errorf("coverImageUrl = %q, want empty (input %q is not URL-shaped per cover-handler criteria)", got, tc.path)
			}
			if got, _ := data["coverImagePath"].(string); got != tc.path {
				t.Errorf("coverImagePath = %q, want %q", got, tc.path)
			}
		})
	}
}

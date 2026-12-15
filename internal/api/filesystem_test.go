package api_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
	"github.com/labstack/echo/v5"
)

// fsTestServer wires only the filesystem browser routes to an isolated Echo
// instance, mirroring the pattern used by the main api_test helpers but
// without the DB dependencies.
func fsTestServer(t *testing.T, root string) *echo.Echo {
	t.Helper()
	canon, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	svc := services.NewFilesystemServiceWithRoots([]string{canon}, nil)
	h := api.NewFilesystemHandler(svc)

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/fs/roots", h.ListRoots)
	e.GET("/api/fs/browse", h.Browse)
	e.GET("/api/fs/stat", h.Stat)
	e.POST("/api/fs/mkdir", h.Mkdir)
	return e
}

func canonTempDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	canon, err := filepath.EvalSymlinks(d)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	return canon
}

func disallowedPathForRoot(root string) string {
	vol := filepath.VolumeName(root)
	if vol != "" {
		return vol + string(filepath.Separator)
	}
	return string(filepath.Separator)
}

func fsRootsDebugString(t *testing.T, e *echo.Echo) string {
	t.Helper()
	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/roots", "")
	return rec.Body.String()
}

func doFSRequest(t *testing.T, e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	if method == http.MethodPost || method == http.MethodPut {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

// -----------------------------------------------------------------------
// Tier 1 — Positive
// -----------------------------------------------------------------------

func TestFSBrowseOK(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	e := fsTestServer(t, root)

	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/browse?path="+url.QueryEscape(root), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data services.BrowseResponse `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Data.Path != root {
		t.Fatalf("Path = %q, want %q", resp.Data.Path, root)
	}
	if len(resp.Data.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(resp.Data.Entries))
	}
}

func TestFSRootsOK(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	e := fsTestServer(t, root)
	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/roots", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []services.RootEntry `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data) == 0 {
		t.Fatalf("expected at least one root")
	}
}

func TestFSStatOK(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	f := filepath.Join(root, "x.txt")
	if err := os.WriteFile(f, []byte("abc"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	e := fsTestServer(t, root)
	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/stat?path="+url.QueryEscape(f), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFSMkdirOK(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	e := fsTestServer(t, root)
	body, _ := json.Marshal(map[string]string{"path": root, "name": "child"})
	rec := doFSRequest(t, e, http.MethodPost, "/api/fs/mkdir", string(body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	info, err := os.Stat(filepath.Join(root, "child"))
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if !info.IsDir() {
		t.Fatal("expected directory")
	}
}

// -----------------------------------------------------------------------
// Tier 2 — Negative / path traversal
// -----------------------------------------------------------------------

func TestFSBrowseRejectsMalicious(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	e := fsTestServer(t, root)

	cases := []struct {
		name string
		path string
	}{
		{"relative traversal", "../../etc/passwd"},
		{"outside allowlist", "/etc/passwd"},
		{"url encoded dotdot", "%2e%2e%2fetc%2fpasswd"},
		{"double encoded", "%252e%252e%252f"},
		{"windows style", `..\..\Windows\System32`},
		{"empty", ""},
		{"only whitespace", "   "},
		{"relative", "foo/bar"},
		{"overlong", "/" + strings.Repeat("a", 5000)},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := doFSRequest(t, e, http.MethodGet,
				"/api/fs/browse?path="+url.QueryEscape(tc.path), "")
			if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
				t.Fatalf("expected 400/403, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestFSBrowseNullByteRejected(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	e := fsTestServer(t, root)
	// We can't build a URL with a real null byte in a query; use raw %00.
	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/browse?path=%2Ftmp%2Ffoo%00bar", "")
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Fatalf("expected 400/403, got %d: %s", rec.Code, rec.Body.String())
	}
}

// -----------------------------------------------------------------------
// Tier 3 — Error paths
// -----------------------------------------------------------------------

func TestFSBrowseNonExistent(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	e := fsTestServer(t, root)
	rec := doFSRequest(t, e, http.MethodGet,
		"/api/fs/browse?path="+url.QueryEscape(filepath.Join(root, "missing")), "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestFSBrowseOnFileFails(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	f := filepath.Join(root, "file.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	e := fsTestServer(t, root)
	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/browse?path="+url.QueryEscape(f), "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestFSMkdirInvalidName(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	e := fsTestServer(t, root)

	cases := []map[string]string{
		{"path": root, "name": ""},
		{"path": root, "name": ".."},
		{"path": root, "name": "a/b"},
		{"path": root, "name": strings.Repeat("x", 256)},
	}
	for _, body := range cases {
		b, _ := json.Marshal(body)
		rec := doFSRequest(t, e, http.MethodPost, "/api/fs/mkdir", string(b))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("name=%q expected 400, got %d: %s", body["name"], rec.Code, rec.Body.String())
		}
	}
}

func TestFSMkdirRejectsInvalidJSON(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	e := fsTestServer(t, root)
	rec := doFSRequest(t, e, http.MethodPost, "/api/fs/mkdir", "not-json{")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// -----------------------------------------------------------------------
// Tier 4 — Edge cases
// -----------------------------------------------------------------------

func TestFSBrowseShowHidden(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	if err := os.WriteFile(filepath.Join(root, ".hidden"), nil, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	e := fsTestServer(t, root)

	rec := doFSRequest(t, e, http.MethodGet,
		"/api/fs/browse?path="+url.QueryEscape(root), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp struct {
		Data services.BrowseResponse `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data.Entries) != 0 {
		t.Fatalf("hidden file should be filtered by default")
	}

	rec = doFSRequest(t, e, http.MethodGet,
		"/api/fs/browse?showHidden=true&path="+url.QueryEscape(root), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	resp.Data = services.BrowseResponse{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data.Entries) != 1 {
		t.Fatalf("expected 1 hidden entry with showHidden=true, got %d", len(resp.Data.Entries))
	}
}

// -----------------------------------------------------------------------
// Tier 5 — Concurrency
// -----------------------------------------------------------------------

func TestFSConcurrentBrowse(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	for i := 0; i < 20; i++ {
		if err := os.WriteFile(filepath.Join(root, "f"+string(rune('a'+i))), nil, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	e := fsTestServer(t, root)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstBody []byte
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := doFSRequest(t, e, http.MethodGet,
				"/api/fs/browse?path="+url.QueryEscape(root), "")
			if rec.Code != http.StatusOK {
				t.Errorf("expected 200, got %d", rec.Code)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			body := rec.Body.Bytes()
			if firstBody == nil {
				firstBody = append([]byte(nil), body...)
				return
			}
			if !bytes.Equal(firstBody, body) {
				t.Errorf("inconsistent concurrent response bodies")
			}
		}()
	}
	wg.Wait()
}

// -----------------------------------------------------------------------
// Tier 6 — Fuzz
// -----------------------------------------------------------------------

func FuzzFSBrowseHandler(f *testing.F) {
	root, err := filepath.EvalSymlinks(f.TempDir())
	if err != nil {
		f.Fatalf("EvalSymlinks: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "seed"), nil, 0o644); err != nil {
		f.Fatalf("WriteFile: %v", err)
	}
	// Use an explicit single-root allowlist (no implicit $HOME) so the fuzz
	// harness is deterministic and never browses the CI runner's real home
	// directory; arbitrary path inputs are still exercised against the handler.
	svc := services.NewFilesystemServiceWithRoots([]string{root}, nil)
	h := api.NewFilesystemHandler(svc)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/fs/browse", h.Browse)

	seeds := []string{
		"",
		root,
		"/etc/passwd",
		"../../",
		"%2e%2e",
		"   ",
		strings.Repeat("a", 5000),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, path string) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic on path=%q: %v", path, r)
			}
		}()
		u := "/api/fs/browse?path=" + url.QueryEscape(path)
		req := httptest.NewRequest(http.MethodGet, u, strings.NewReader(""))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code >= 500 {
			t.Fatalf("5xx status for path=%q: %d", path, rec.Code)
		}
	})
}

// -----------------------------------------------------------------------
// Tier 7 — Property-based
// -----------------------------------------------------------------------

func TestFSPropertyReStatConsistency(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	for i := 0; i < 4; i++ {
		d := filepath.Join(root, "d"+string(rune('a'+i)))
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		for j := 0; j < 2; j++ {
			if err := os.WriteFile(filepath.Join(d, "f"+string(rune('0'+j))), []byte("xy"), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
		}
	}
	e := fsTestServer(t, root)

	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/browse?path="+url.QueryEscape(root), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp struct {
		Data services.BrowseResponse `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	for _, entry := range resp.Data.Entries {
		r1 := doFSRequest(t, e, http.MethodGet, "/api/fs/stat?path="+url.QueryEscape(entry.Path), "")
		r2 := doFSRequest(t, e, http.MethodGet, "/api/fs/stat?path="+url.QueryEscape(entry.Path), "")
		if r1.Code != http.StatusOK || r2.Code != http.StatusOK {
			t.Fatalf("stat %q returned %d/%d", entry.Path, r1.Code, r2.Code)
		}
		var a, b struct {
			Data services.FSEntry `json:"data"`
		}
		if err := json.Unmarshal(r1.Body.Bytes(), &a); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if err := json.Unmarshal(r2.Body.Bytes(), &b); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if a.Data.IsDir != b.Data.IsDir {
			t.Fatalf("inconsistent IsDir for %q", entry.Path)
		}
		if !a.Data.IsDir && a.Data.Size != b.Data.Size {
			t.Fatalf("inconsistent Size for %q", entry.Path)
		}
	}
}

// -----------------------------------------------------------------------
// Symlink-escape handler tier
// -----------------------------------------------------------------------

// TestFSRejectionIsLogged verifies the audit-logging contract: every
// rejected path goes through a Warn-level log entry so operators can detect
// probing.
func TestFSRejectionIsLogged(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	svc := services.NewFilesystemServiceWithRoots([]string{root}, nil)
	h := api.NewFilesystemHandler(svc)

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	var buf bytes.Buffer
	e.Logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.GET("/api/fs/browse", h.Browse)

	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/browse?path="+url.QueryEscape("/etc/passwd"), "")
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Fatalf("expected 400/403, got %d", rec.Code)
	}
	if !strings.Contains(buf.String(), "fs: rejected") {
		t.Fatalf("expected rejection audit log, got: %q", buf.String())
	}
	if !strings.Contains(strings.ToUpper(buf.String()), "WARN") {
		t.Fatalf("expected WARN-level audit log, got: %q", buf.String())
	}
}

// TestFSMkdirParentOutsideAllowlistHandler — handler-tier counterpart to the
// service-tier test of the same name.
func TestFSMkdirParentOutsideAllowlistHandler(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	outside := disallowedPathForRoot(root)
	e := fsTestServer(t, root)

	body, _ := json.Marshal(map[string]string{"path": outside, "name": "child"})
	rec := doFSRequest(t, e, http.MethodPost, "/api/fs/mkdir", string(body))
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Fatalf("expected 400/403, got %d: %s (root=%q outside=%q roots=%s)", rec.Code, rec.Body.String(), root, outside, fsRootsDebugString(t, e))
	}
}

// TestFSMkdirTargetExistsAsFileHandler — handler tier for the service-level
// "target is already a file" case. Must never surface as 500.
func TestFSMkdirTargetExistsAsFileHandler(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	if err := os.WriteFile(filepath.Join(root, "already"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	e := fsTestServer(t, root)

	body, _ := json.Marshal(map[string]string{"path": root, "name": "already"})
	rec := doFSRequest(t, e, http.MethodPost, "/api/fs/mkdir", string(body))
	if rec.Code >= 500 {
		t.Fatalf("expected structured 4xx, got %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Code == http.StatusCreated || rec.Code == http.StatusOK {
		t.Fatalf("mkdir over existing file must fail, got %d", rec.Code)
	}
}

func TestFSHandlerSymlinkEscapeRejected(t *testing.T) {
	t.Parallel()
	root := canonTempDir(t)
	outside := disallowedPathForRoot(root)
	link := filepath.Join(root, "esc")
	testutil.RequireSymlink(t, outside, link)
	e := fsTestServer(t, root)

	rec := doFSRequest(t, e, http.MethodGet, "/api/fs/browse?path="+url.QueryEscape(link), "")
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
		t.Fatalf("expected 400/403, got %d: %s (root=%q outside=%q roots=%s)", rec.Code, rec.Body.String(), root, outside, fsRootsDebugString(t, e))
	}

	// And the listing at the parent must mark the link as redacted so the
	// raw target does not leak into the response body.
	rec = doFSRequest(t, e, http.MethodGet, "/api/fs/browse?path="+url.QueryEscape(root), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("parent browse expected 200, got %d", rec.Code)
	}
	var resp struct {
		Data services.BrowseResponse `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var linkEntry *services.FSEntry
	for i := range resp.Data.Entries {
		if resp.Data.Entries[i].Name == "esc" {
			linkEntry = &resp.Data.Entries[i]
			break
		}
	}
	if linkEntry == nil {
		t.Fatal("escape symlink missing from listing")
	}
	if linkEntry != nil && linkEntry.SymlinkTarget != services.RedactedSymlinkTarget {
		t.Fatalf("escape symlink target must be redacted; got %q", linkEntry.SymlinkTarget)
	}
	if linkEntry != nil && linkEntry.Readable {
		t.Fatal("escape symlink must have Readable=false")
	}
	if strings.Contains(rec.Body.String(), outside) {
		t.Fatalf("response must not leak outside path %q: %s", outside, rec.Body.String())
	}
}

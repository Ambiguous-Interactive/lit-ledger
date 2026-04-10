package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

type countingFileSystem struct {
	base   http.FileSystem
	mu     sync.Mutex
	opened []string
}

func (c *countingFileSystem) Open(name string) (http.File, error) {
	c.mu.Lock()
	c.opened = append(c.opened, name)
	c.mu.Unlock()
	return c.base.Open(name)
}

func (c *countingFileSystem) Opened() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	opened := make([]string, len(c.opened))
	copy(opened, c.opened)
	return opened
}

type alwaysErrorFileSystem struct {
	err    error
	mu     sync.Mutex
	opened []string
}

func (a *alwaysErrorFileSystem) Open(name string) (http.File, error) {
	a.mu.Lock()
	a.opened = append(a.opened, name)
	a.mu.Unlock()
	return nil, a.err
}

func (a *alwaysErrorFileSystem) Opened() []string {
	a.mu.Lock()
	defer a.mu.Unlock()

	opened := make([]string, len(a.opened))
	copy(opened, a.opened)
	return opened
}

func normalizeOpenPath(path string) string {
	return strings.TrimPrefix(path, "/")
}

func TestNormalizeHTTPFSOpenName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "root", in: "/", want: "."},
		{name: "leading slash", in: "/assets/app.js", want: "assets/app.js"},
		{name: "relative", in: "assets/app.js", want: "assets/app.js"},
		{name: "empty", in: "", want: ""},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := normalizeHTTPFSOpenName(tc.in); got != tc.want {
				t.Fatalf("normalizeHTTPFSOpenName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSPAFallbackFileSystemServesExistingAssetWithoutFallback(t *testing.T) {
	t.Parallel()

	spyFS := &countingFileSystem{base: http.FS(fstest.MapFS{
		"index.html":    {Data: []byte("index")},
		"assets/app.js": {Data: []byte("console.log('ok');")},
	})}
	handler := http.FileServer(spaFallbackFileSystem{fs: spyFS, fallbackPath: "index.html"})

	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("ServeHTTP() status = %d, want %d", rec.Code, http.StatusOK)
	}
	if body := rec.Body.String(); body != "console.log('ok');" {
		t.Fatalf("ServeHTTP() body = %q, want %q", body, "console.log('ok');")
	}

	opened := spyFS.Opened()
	if len(opened) != 1 {
		t.Fatalf("Open() call count = %d, want 1", len(opened))
	}
	if got := normalizeOpenPath(opened[0]); got != "assets/app.js" {
		t.Fatalf("first Open() path = %q, want %q", got, "assets/app.js")
	}
}

func TestSPAFallbackFileSystemFallsBackToIndexOnNotFoundRoute(t *testing.T) {
	t.Parallel()

	spyFS := &countingFileSystem{base: http.FS(fstest.MapFS{
		"index.html": {Data: []byte("index")},
	})}
	handler := http.FileServer(spaFallbackFileSystem{fs: spyFS, fallbackPath: "index.html"})

	req := httptest.NewRequest(http.MethodGet, "/books/123", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("ServeHTTP() status = %d, want %d", rec.Code, http.StatusOK)
	}
	if body := rec.Body.String(); body != "index" {
		t.Fatalf("ServeHTTP() body = %q, want %q", body, "index")
	}

	opened := spyFS.Opened()
	if len(opened) != 2 {
		t.Fatalf("Open() call count = %d, want 2 (missing path then index fallback)", len(opened))
	}
	if got := normalizeOpenPath(opened[0]); got != "books/123" {
		t.Fatalf("first Open() path = %q, want %q", got, "books/123")
	}
	if got := normalizeOpenPath(opened[1]); got != "index.html" {
		t.Fatalf("second Open() path = %q, want %q", got, "index.html")
	}
}

func TestSPAFallbackFileSystemDoesNotFallbackForMissingAssetPath(t *testing.T) {
	t.Parallel()

	spyFS := &countingFileSystem{base: http.FS(fstest.MapFS{
		"index.html": {Data: []byte("index")},
	})}
	handler := http.FileServer(spaFallbackFileSystem{fs: spyFS, fallbackPath: "index.html"})

	req := httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("ServeHTTP() status = %d, want %d", rec.Code, http.StatusNotFound)
	}

	opened := spyFS.Opened()
	if len(opened) != 1 {
		t.Fatalf("Open() call count = %d, want 1 (missing asset path only)", len(opened))
	}
	if got := normalizeOpenPath(opened[0]); got != "assets/missing.js" {
		t.Fatalf("Open() path = %q, want %q", got, "assets/missing.js")
	}
}

func TestSPAFallbackFileSystemDoesNotFallbackForUnknownAPIPath(t *testing.T) {
	t.Parallel()

	spyFS := &countingFileSystem{base: http.FS(fstest.MapFS{
		"index.html": {Data: []byte("index")},
	})}
	handler := http.FileServer(spaFallbackFileSystem{fs: spyFS, fallbackPath: "index.html"})

	req := httptest.NewRequest(http.MethodGet, "/api/unknown", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("ServeHTTP() status = %d, want %d", rec.Code, http.StatusNotFound)
	}

	opened := spyFS.Opened()
	if len(opened) != 1 {
		t.Fatalf("Open() call count = %d, want 1 (unknown API path only)", len(opened))
	}
	if got := normalizeOpenPath(opened[0]); got != "api/unknown" {
		t.Fatalf("Open() path = %q, want %q", got, "api/unknown")
	}
}

func TestSPAFallbackFileSystemReturnsNotFoundWhenIndexMissing(t *testing.T) {
	t.Parallel()

	spyFS := &countingFileSystem{base: http.FS(fstest.MapFS{})}
	handler := http.FileServer(spaFallbackFileSystem{fs: spyFS, fallbackPath: "index.html"})

	req := httptest.NewRequest(http.MethodGet, "/books/123", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("ServeHTTP() status = %d, want %d", rec.Code, http.StatusNotFound)
	}

	opened := spyFS.Opened()
	if len(opened) != 2 {
		t.Fatalf("Open() call count = %d, want 2 (missing route and missing index)", len(opened))
	}
	if got := normalizeOpenPath(opened[0]); got != "books/123" {
		t.Fatalf("first Open() path = %q, want %q", got, "books/123")
	}
	if got := normalizeOpenPath(opened[1]); got != "index.html" {
		t.Fatalf("second Open() path = %q, want %q", got, "index.html")
	}
}

func TestIsSPARoutePath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		requestURI string
		want       bool
	}{
		{name: "route path", requestURI: "/books/123", want: true},
		{name: "route path without leading slash", requestURI: "books/123", want: true},
		{name: "asset path", requestURI: "/assets/app.js", want: false},
		{name: "api root", requestURI: "/api", want: false},
		{name: "api path", requestURI: "/api/books", want: false},
		{name: "root path", requestURI: "/", want: false},
		{name: "blank", requestURI: "", want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isSPARoutePath(tc.requestURI); got != tc.want {
				t.Fatalf("isSPARoutePath(%q) = %v, want %v", tc.requestURI, got, tc.want)
			}
		})
	}
}

func TestSPAFallbackFileSystemDoesNotFallbackOnNonNotExistError(t *testing.T) {
	t.Parallel()

	errFS := &alwaysErrorFileSystem{err: fs.ErrPermission}
	spaFS := spaFallbackFileSystem{fs: errFS, fallbackPath: "index.html"}

	_, err := spaFS.Open("/secret")
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("Open() error = %v, want wrapped %v", err, fs.ErrPermission)
	}

	opened := errFS.Opened()
	if len(opened) != 1 {
		t.Fatalf("Open() call count = %d, want 1", len(opened))
	}
	if got := normalizeOpenPath(opened[0]); got != "secret" {
		t.Fatalf("Open() path = %q, want %q", got, "secret")
	}
}

func TestIsAllowedLocalDevOrigin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		origin string
		want   bool
	}{
		{name: "http localhost", origin: "http://localhost", want: true},
		{name: "http localhost with port", origin: "http://localhost:5173", want: true},
		{name: "https localhost", origin: "https://localhost", want: true},
		{name: "https localhost with port", origin: "https://localhost:5173", want: true},
		{name: "http loopback", origin: "http://127.0.0.1", want: true},
		{name: "https loopback with port", origin: "https://127.0.0.1:8443", want: true},
		{name: "https ipv6 loopback with port", origin: "https://[::1]:8443", want: true},
		{name: "reject external domain", origin: "https://example.com", want: false},
		{name: "reject spoofed localhost domain", origin: "https://localhost.example.com", want: false},
		{name: "reject unsupported scheme", origin: "ftp://localhost:21", want: false},
		{name: "reject missing scheme", origin: "localhost:5173", want: false},
		{name: "reject non-loopback ip", origin: "http://127.0.0.2:8080", want: false},
		{name: "reject malformed url", origin: "%", want: false},
		{name: "reject empty", origin: "", want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isAllowedLocalDevOrigin(tc.origin); got != tc.want {
				t.Fatalf("isAllowedLocalDevOrigin(%q) = %v, want %v", tc.origin, got, tc.want)
			}
		})
	}
}

func TestCORSConfigAllowHeaders(t *testing.T) {
	t.Parallel()

	cfg := newCORSConfig()

	gotHeaders := map[string]bool{}
	for _, header := range cfg.AllowHeaders {
		gotHeaders[strings.ToLower(strings.TrimSpace(header))] = true
	}

	for _, expected := range []string{
		echo.HeaderContentType,
		echo.HeaderAccept,
		echo.HeaderAuthorization,
		"X-Requested-With",
		"X-Admin-Token",
		"X-Signature-256",
	} {
		if !gotHeaders[strings.ToLower(expected)] {
			t.Fatalf("newCORSConfig() missing AllowHeaders entry %q; got %v", expected, cfg.AllowHeaders)
		}
	}
}

func TestCORSPreflightAllowsConfiguredHeaders(t *testing.T) {
	t.Parallel()

	e := echo.New()
	e.Use(middleware.CORSWithConfig(newCORSConfig()))
	e.POST("/api/webhooks/ebook-ready", func(c echo.Context) error {
		return c.NoContent(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodOptions, "/api/webhooks/ebook-ready", nil)
	req.Header.Set(echo.HeaderOrigin, "http://localhost:5173")
	req.Header.Set(echo.HeaderAccessControlRequestMethod, http.MethodPost)
	req.Header.Set(echo.HeaderAccessControlRequestHeaders, "Authorization, X-Admin-Token, X-Signature-256")

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want %d", rec.Code, http.StatusNoContent)
	}

	allowed := map[string]bool{}
	for _, header := range strings.Split(rec.Header().Get(echo.HeaderAccessControlAllowHeaders), ",") {
		trimmed := strings.ToLower(strings.TrimSpace(header))
		if trimmed != "" {
			allowed[trimmed] = true
		}
	}

	for _, expected := range []string{"authorization", "x-admin-token", "x-signature-256"} {
		if !allowed[expected] {
			keys := make([]string, 0, len(allowed))
			for key := range allowed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			t.Fatalf("preflight response missing Access-Control-Allow-Headers %q; got %v", expected, keys)
		}
	}
}

func TestApplyBodyLimitMiddleware_AllowsLargeImportUploads(t *testing.T) {
	t.Parallel()

	e := echo.New()
	applyBodyLimitMiddleware(e)
	e.POST("/api/import/csv", func(c echo.Context) error {
		_, err := io.Copy(io.Discard, c.Request().Body)
		if err != nil {
			return err
		}
		return c.NoContent(http.StatusCreated)
	})

	payload := bytes.Repeat([]byte("a"), 2*1024*1024)
	req := httptest.NewRequest(http.MethodPost, "/api/import/csv", bytes.NewReader(payload))
	req.Header.Set(echo.HeaderContentType, "multipart/form-data; boundary=boundary")
	rec := httptest.NewRecorder()

	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
}

func TestApplyBodyLimitMiddleware_RejectsLargeNonImportBodies(t *testing.T) {
	t.Parallel()

	e := echo.New()
	applyBodyLimitMiddleware(e)
	e.POST("/api/books", func(c echo.Context) error {
		_, err := io.Copy(io.Discard, c.Request().Body)
		if err != nil {
			return err
		}
		return c.NoContent(http.StatusCreated)
	})

	payload := bytes.Repeat([]byte("a"), 2*1024*1024)
	req := httptest.NewRequest(http.MethodPost, "/api/books", bytes.NewReader(payload))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()

	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestIsImportUploadPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		path string
		want bool
	}{
		{path: "/api/import/csv", want: true},
		{path: "/api/import/librarything", want: true},
		{path: "/api/import/json", want: true},
		{path: "/api/import/csv/", want: false},
		{path: "/api/import/csv;param", want: false},
		{path: "/API/import/csv", want: false},
		{path: "/api/import/history", want: false},
		{path: "/api/books", want: false},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			if got := isImportUploadPath(tc.path); got != tc.want {
				t.Fatalf("isImportUploadPath(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

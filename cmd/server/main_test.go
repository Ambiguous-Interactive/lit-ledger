package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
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

func TestSPAStaticHandlerForwardsOIDCCallbackAlias(t *testing.T) {
	t.Parallel()
	frontend := fstest.MapFS{"index.html": {Data: []byte("library page")}}
	handler := newSPAStaticHandler(frontend, "https://library.example.test/sso/return?tenant=family")
	for _, tc := range []struct {
		path         string
		wantLocation string
	}{
		{"/sso/return?tenant=family&code=code%2Bvalue&state=state", "/auth/callback?tenant=family&code=code%2Bvalue&state=state"},
		{"/sso/return?error=access_denied&state=state", "/auth/callback?error=access_denied&state=state"},
		{"/sso/return?tenant=family", ""},
		{"/sso/other?code=code&state=state", ""},
		{"/auth/callback?code=code&state=state", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if tc.wantLocation == "" {
				if rec.Code != http.StatusOK || rec.Body.String() != "library page" {
					t.Fatalf("frontend response = %d %q", rec.Code, rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusFound || rec.Header().Get("Location") != tc.wantLocation ||
				rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatalf("callback alias response = %d, %v", rec.Code, rec.Header())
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
		"X-Recovery-Token",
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
	e.POST("/api/webhooks/ebook-ready", func(c *echo.Context) error {
		return c.NoContent(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodOptions, "/api/webhooks/ebook-ready", nil)
	req.Header.Set(echo.HeaderOrigin, "http://localhost:5173")
	req.Header.Set(echo.HeaderAccessControlRequestMethod, http.MethodPost)
	req.Header.Set(echo.HeaderAccessControlRequestHeaders, "Authorization, X-Admin-Token, X-Recovery-Token, X-Signature-256")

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

	for _, expected := range []string{"authorization", "x-admin-token", "x-recovery-token", "x-signature-256"} {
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

func TestCORSEPUBResumeHeaders(t *testing.T) {
	t.Parallel()

	e := echo.New()
	e.Use(middleware.CORSWithConfig(newCORSConfig()))
	const path = "/api/book-epub-asset-download"
	e.GET(path, func(c *echo.Context) error {
		c.Response().Header().Set("ETag", `"asset"`)
		c.Response().Header().Set("Content-Range", "bytes 3-10/100")
		c.Response().Header().Set("Accept-Ranges", "bytes")
		c.Response().Header().Set("Content-Disposition", "attachment")
		return c.String(http.StatusPartialContent, "EPUB")
	})

	for _, tc := range []struct {
		origin  string
		allowed bool
	}{
		{"http://localhost:5173", true},
		{"https://remote.example.test", false},
	} {
		t.Run(tc.origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, path, nil)
			req.Header.Set(echo.HeaderOrigin, tc.origin)
			req.Header.Set(echo.HeaderAccessControlRequestMethod, http.MethodGet)
			req.Header.Set(echo.HeaderAccessControlRequestHeaders, "Authorization, Range, If-Range, If-Match, If-None-Match")
			preflight := httptest.NewRecorder()
			e.ServeHTTP(preflight, req)

			req = httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set(echo.HeaderOrigin, tc.origin)
			response := httptest.NewRecorder()
			e.ServeHTTP(response, req)

			if !tc.allowed {
				if preflight.Header().Get(echo.HeaderAccessControlAllowOrigin) != "" ||
					response.Header().Get(echo.HeaderAccessControlAllowOrigin) != "" ||
					response.Header().Get(echo.HeaderAccessControlExposeHeaders) != "" {
					t.Fatalf("origin unexpectedly allowed: preflight %v, response %v", preflight.Header(), response.Header())
				}
				return
			}
			if preflight.Code != http.StatusNoContent || preflight.Header().Get(echo.HeaderAccessControlAllowOrigin) != tc.origin ||
				response.Code != http.StatusPartialContent || response.Header().Get(echo.HeaderAccessControlAllowOrigin) != tc.origin {
				t.Fatalf("preflight status %d and headers %v, GET status %d and headers %v",
					preflight.Code, preflight.Header(), response.Code, response.Header())
			}
			for _, check := range []struct {
				actual string
				want   []string
			}{
				{preflight.Header().Get(echo.HeaderAccessControlAllowHeaders), []string{"authorization", "range", "if-range", "if-match", "if-none-match"}},
				{response.Header().Get(echo.HeaderAccessControlExposeHeaders), []string{"etag", "content-range", "accept-ranges", "content-disposition"}},
			} {
				names := strings.Split(strings.ToLower(check.actual), ",")
				for i := range names {
					names[i] = strings.TrimSpace(names[i])
				}
				for _, header := range check.want {
					if !slices.Contains(names, header) {
						t.Errorf("CORS headers %q missing %q", check.actual, header)
					}
				}
			}
		})
	}
}

func TestApplyBodyLimitMiddleware_AllowsLargeImportUploads(t *testing.T) {
	t.Parallel()

	e := echo.New()
	applyBodyLimitMiddleware(e)
	e.POST("/api/import/csv", func(c *echo.Context) error {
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

func TestApplyBodyLimitMiddleware_AllowsLargeSourceConfigImportUploads(t *testing.T) {
	t.Parallel()

	// Regression for B1: the generic SourceConnector import endpoint
	// must share the same headroom as /api/import/*, otherwise real
	// LibraryThing TSV exports (>1 MiB) hit 413.
	e := echo.New()
	applyBodyLimitMiddleware(e)
	e.POST("/api/source-configs/:id/import", func(c *echo.Context) error {
		_, err := io.Copy(io.Discard, c.Request().Body)
		if err != nil {
			return err
		}
		return c.NoContent(http.StatusCreated)
	})

	payload := bytes.Repeat([]byte("a"), 2*1024*1024)
	req := httptest.NewRequest(http.MethodPost, "/api/source-configs/1/import", bytes.NewReader(payload))
	req.Header.Set(echo.HeaderContentType, "multipart/form-data; boundary=boundary")
	rec := httptest.NewRecorder()

	e.ServeHTTP(rec, req)

	if rec.Code == http.StatusRequestEntityTooLarge {
		t.Fatalf("source-configs import rejected with 413 for a 2 MiB payload; allowlist must cover /api/source-configs/<id>/import")
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
}

func TestApplyBodyLimitMiddleware_RejectsLargeNonImportBodies(t *testing.T) {
	t.Parallel()

	e := echo.New()
	applyBodyLimitMiddleware(e)
	e.POST("/api/books", func(c *echo.Context) error {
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

func TestApplyBodyLimitMiddleware_UsesDedicatedStagingLimit(t *testing.T) {
	t.Parallel()
	e := echo.New()
	applyBodyLimitMiddleware(e)
	const route = "/api/upload-session-content"
	readBody := func(c *echo.Context) error {
		if _, err := io.Copy(io.Discard, c.Request().Body); err != nil {
			return err
		}
		return c.NoContent(http.StatusOK)
	}
	e.PUT(route, readBody)
	e.POST(route, readBody)
	payload := bytes.Repeat([]byte("a"), 2*1024*1024)
	for _, tc := range []struct {
		name   string
		method string
		length int64
		want   int
	}{
		{"large staged PUT", http.MethodPut, int64(len(payload)), http.StatusOK},
		{"above staging limit", http.MethodPut, api.MaxStagedUploadBodyBytes + 1, http.StatusRequestEntityTooLarge},
		{"other method retains normal limit", http.MethodPost, int64(len(payload)), http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, route, bytes.NewReader(payload))
			req.ContentLength = tc.length
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

// seedOverride opens the database at dbPath, creates the app_config table via
// the standard migration path, inserts the override row, and closes. Used by
// the override-dance tests to pre-populate a realistic starting state.
func seedOverride(t *testing.T, dbPath, overrideValue string) {
	t.Helper()

	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("seedOverride NewDB(%q): %v", dbPath, err)
	}
	t.Cleanup(func() {
		_ = database.Close()
	})

	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("seedOverride RunMigrations: %v", err)
	}

	repo := db.NewConfigRepository(database)
	svc := services.NewConfigService(repo)
	if err := svc.Set(context.Background(), config.AppConfigKeyDataDirectoryOverride, overrideValue); err != nil {
		t.Fatalf("seedOverride Set: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("seedOverride Close: %v", err)
	}
}

func TestApplyPersistedDataDirOverrideNoRowIsNoOp(t *testing.T) {
	t.Parallel()

	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "lit-ledger.db")

	// Seed an empty app_config: run migrations but do not insert the override row.
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	cfg := &config.Config{DataDir: dataDir, DBPath: dbPath, DBReaders: 1}
	if err := applyPersistedDataDirOverride(context.Background(), cfg, nil); err != nil {
		t.Fatalf("applyPersistedDataDirOverride returned unexpected error: %v", err)
	}
	if cfg.DataDir != dataDir {
		t.Fatalf("DataDir changed unexpectedly: got %q, want %q", cfg.DataDir, dataDir)
	}
	if cfg.DBPath != dbPath {
		t.Fatalf("DBPath changed unexpectedly: got %q, want %q", cfg.DBPath, dbPath)
	}
}

func TestApplyPersistedDataDirOverrideAppliesValidOverride(t *testing.T) {
	t.Parallel()

	initialDataDir := t.TempDir()
	overrideDataDir := t.TempDir()
	dbPath := filepath.Join(initialDataDir, "lit-ledger.db")

	seedOverride(t, dbPath, overrideDataDir)

	cfg := &config.Config{DataDir: initialDataDir, DBPath: dbPath, DBReaders: 1}
	if err := applyPersistedDataDirOverride(context.Background(), cfg, nil); err != nil {
		t.Fatalf("applyPersistedDataDirOverride returned unexpected error: %v", err)
	}

	if cfg.DataDir != overrideDataDir {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, overrideDataDir)
	}
	wantDB := filepath.Join(overrideDataDir, filepath.Base(dbPath))
	if cfg.DBPath != wantDB {
		t.Fatalf("DBPath = %q, want %q", cfg.DBPath, wantDB)
	}
}

func TestApplyPersistedDataDirOverrideInvalidOverrideReturnsError(t *testing.T) {
	t.Parallel()

	initialDataDir := t.TempDir()
	dbPath := filepath.Join(initialDataDir, "lit-ledger.db")

	// Seed an override pointing at a non-existent path — applyPersistedDataDirOverride
	// must surface the error so main.go can log and continue with the original DataDir.
	seedOverride(t, dbPath, filepath.Join(initialDataDir, "does-not-exist"))

	cfg := &config.Config{DataDir: initialDataDir, DBPath: dbPath, DBReaders: 1}
	err := applyPersistedDataDirOverride(context.Background(), cfg, nil)
	if err == nil {
		t.Fatal("applyPersistedDataDirOverride expected error for non-existent override")
	}
	if cfg.DataDir != initialDataDir {
		t.Fatalf("DataDir mutated on error: got %q, want %q", cfg.DataDir, initialDataDir)
	}
	if cfg.DBPath != dbPath {
		t.Fatalf("DBPath mutated on error: got %q, want %q", cfg.DBPath, dbPath)
	}
}

func TestApplyPersistedDataDirOverrideEmptyValueIsNoOp(t *testing.T) {
	t.Parallel()

	initialDataDir := t.TempDir()
	dbPath := filepath.Join(initialDataDir, "lit-ledger.db")

	seedOverride(t, dbPath, "")

	cfg := &config.Config{DataDir: initialDataDir, DBPath: dbPath, DBReaders: 1}
	if err := applyPersistedDataDirOverride(context.Background(), cfg, nil); err != nil {
		t.Fatalf("applyPersistedDataDirOverride returned unexpected error: %v", err)
	}
	if cfg.DataDir != initialDataDir {
		t.Fatalf("DataDir changed: got %q, want %q", cfg.DataDir, initialDataDir)
	}
}

func TestApplyPersistedDataDirOverrideNoDBFileIsNoOp(t *testing.T) {
	t.Parallel()

	// The DB file does NOT exist yet. This is the first-run path and the
	// override peek must NOT create the file, must NOT error, and must leave
	// cfg unchanged.
	dataDir := t.TempDir()
	dbPath := filepath.Join(dataDir, "lit-ledger.db")

	cfg := &config.Config{DataDir: dataDir, DBPath: dbPath, DBReaders: 1}
	if err := applyPersistedDataDirOverride(context.Background(), cfg, nil); err != nil {
		t.Fatalf("applyPersistedDataDirOverride returned unexpected error: %v", err)
	}
	if cfg.DataDir != dataDir {
		t.Fatalf("DataDir changed unexpectedly: got %q, want %q", cfg.DataDir, dataDir)
	}
	if cfg.DBPath != dbPath {
		t.Fatalf("DBPath changed unexpectedly: got %q, want %q", cfg.DBPath, dbPath)
	}

	// Critical invariant: the read-only peek must not have created the DB
	// file. The first-run wizard owns DB creation.
	if _, err := os.Stat(dbPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("DB file was created by applyPersistedDataDirOverride (os.Stat err=%v) — the peek must not touch disk", err)
	}
}

func TestApplyPersistedDataDirOverrideChangesFinalDBPath(t *testing.T) {
	t.Parallel()

	// End-to-end: seed an override in a pre-existing DB, apply it, and then
	// open the authoritative DB at the NEW cfg.DBPath to prove startup would
	// actually succeed against the redirected path.
	initialDataDir := t.TempDir()
	overrideDataDir := t.TempDir()
	dbPath := filepath.Join(initialDataDir, "lit-ledger.db")

	seedOverride(t, dbPath, overrideDataDir)

	cfg := &config.Config{DataDir: initialDataDir, DBPath: dbPath, DBReaders: 1}
	if err := applyPersistedDataDirOverride(context.Background(), cfg, nil); err != nil {
		t.Fatalf("applyPersistedDataDirOverride returned unexpected error: %v", err)
	}

	wantDBPath := filepath.Join(overrideDataDir, filepath.Base(dbPath))
	if cfg.DataDir != overrideDataDir {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, overrideDataDir)
	}
	if cfg.DBPath != wantDBPath {
		t.Fatalf("DBPath = %q, want %q", cfg.DBPath, wantDBPath)
	}

	database, err := db.NewDB(cfg.DBPath, cfg.DBReaders)
	if err != nil {
		t.Fatalf("NewDB at redirected path %q: %v", cfg.DBPath, err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations at redirected path: %v", err)
	}
}

func TestApplyPersistedDataDirOverrideLogsOrphanWarning(t *testing.T) {
	t.Parallel()

	initialDataDir := t.TempDir()
	overrideDataDir := t.TempDir()
	oldDBPath := filepath.Join(initialDataDir, "lit-ledger.db")

	seedOverride(t, oldDBPath, overrideDataDir)

	cfg := &config.Config{DataDir: initialDataDir, DBPath: oldDBPath, DBReaders: 1}
	if err := applyPersistedDataDirOverride(context.Background(), cfg, nil); err != nil {
		t.Fatalf("applyPersistedDataDirOverride: %v", err)
	}
	if cfg.DBPath == oldDBPath {
		t.Fatalf("override did not move DB path; oldDBPath=%q still equals cfg.DBPath", oldDBPath)
	}

	// Exercise the REAL production helper with a captured slog.Logger. This
	// asserts the warning emission path that run() takes, instead of a
	// stand-in stdlib log.Printf that can pass while prod breaks.
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{}))
	logDataDirOverrideDBTransition(logger, oldDBPath, cfg.DBPath)
	output := buf.String()

	// Assert on phrases and directory markers, NOT full path strings, so the
	// test is robust across Windows 8.3-short paths and backslash separators.
	if !strings.Contains(output, "previous DB file left in place") {
		t.Fatalf("log output missing orphan-DB warning phrase; got: %s", output)
	}
	if !strings.Contains(output, "active_db_path") {
		t.Fatalf("log output missing active_db_path marker; got: %s", output)
	}
	if !strings.Contains(output, "previous_db_path") {
		t.Fatalf("log output missing previous_db_path marker; got: %s", output)
	}
	oldDirMarker := filepath.Base(filepath.Dir(oldDBPath))
	newDirMarker := filepath.Base(filepath.Dir(cfg.DBPath))
	if !strings.Contains(output, oldDirMarker) {
		t.Fatalf("log output missing old DB directory marker %q (oldDBPath=%q); got: %s", oldDirMarker, oldDBPath, output)
	}
	if !strings.Contains(output, newDirMarker) {
		t.Fatalf("log output missing new DB directory marker %q (cfg.DBPath=%q); got: %s", newDirMarker, cfg.DBPath, output)
	}
}

func TestApplyPersistedDataDirOverridePreservesExternalDBPath(t *testing.T) {
	t.Parallel()

	// Simulates DB_PATH being set to an absolute path outside DataDir. The
	// override must change DataDir but MUST NOT rewrite DBPath, because the
	// operator deliberately externalised it.
	base := t.TempDir()
	initialDataDir := filepath.Join(base, "data")
	externalDBDir := filepath.Join(base, "external-db")
	overrideDataDir := filepath.Join(base, "override-data")
	for _, dir := range []string{initialDataDir, externalDBDir, overrideDataDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("MkdirAll(%q): %v", dir, err)
		}
	}

	externalDBPath := filepath.Join(externalDBDir, "lit-ledger.db")
	seedOverride(t, externalDBPath, overrideDataDir)

	cfg := &config.Config{DataDir: initialDataDir, DBPath: externalDBPath, DBReaders: 1}
	if err := applyPersistedDataDirOverride(context.Background(), cfg, nil); err != nil {
		t.Fatalf("applyPersistedDataDirOverride: %v", err)
	}

	if cfg.DataDir != overrideDataDir {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, overrideDataDir)
	}
	if cfg.DBPath != externalDBPath {
		t.Fatalf("DBPath = %q, want preserved %q (external DB must not follow override)", cfg.DBPath, externalDBPath)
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
		// SourceConnector generic import endpoint: any numeric or simple
		// path-segment id is accepted so real LibraryThing TSV uploads
		// (>1 MiB) are not rejected with 413 by the body-limit middleware.
		{path: "/api/source-configs/1/import", want: true},
		{path: "/api/source-configs/42/import", want: true},
		{path: "/api/source-configs/abc/import", want: true},
		{path: "/api/source-configs//import", want: false},
		{path: "/api/source-configs/1/sync", want: false},
		{path: "/api/source-configs/1/import/more", want: false},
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

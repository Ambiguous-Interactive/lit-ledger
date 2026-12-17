package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/labstack/echo/v5"
)

// TestCalibreBackupAliasRoutes asserts the Stage 2 rename contract:
//
//  1. Every `/api/backup/calibre/*` route resolves to the same handler
//     chain as the original `/api/mega-backup/*` route.
//  2. Legacy responses advertise `Deprecation: true` and a `Link` header
//     pointing at the canonical successor prefix; canonical responses do
//     NOT carry those headers.
//
// Rather than spinning up a real DB (the handlers require repositories),
// we register stand-in handlers on a fresh Echo instance using the same
// method+path pairs that router.go wires, and verify Echo's routing
// dispatches identically. The goal is to defend the routing topology
// and deprecation middleware — a live mega-backup integration test
// already exercises the handler logic itself.
func TestCalibreBackupAliasRoutes(t *testing.T) {
	t.Parallel()

	e := echo.New()

	// Count invocations per logical route so we can assert both prefixes
	// land in the same handler after Echo's router matches. Subtests run
	// in parallel, so guard the tally map with a mutex.
	var invocationsMu sync.Mutex
	invocations := map[string]int{}
	makeHandler := func(key string) echo.HandlerFunc {
		return func(c *echo.Context) error {
			invocationsMu.Lock()
			invocations[key]++
			invocationsMu.Unlock()
			return c.NoContent(http.StatusNoContent)
		}
	}

	routes := []struct {
		method string
		path   string
		key    string
	}{
		{http.MethodPost, "/run", "run"},
		{http.MethodGet, "/status", "status"},
		{http.MethodGet, "/history", "history"},
		{http.MethodGet, "/history/:id", "history_item"},
		{http.MethodDelete, "/history/:id", "delete_history"},
		{http.MethodPost, "/verify/:id", "verify"},
		{http.MethodPost, "/restore", "restore"},
		{http.MethodGet, "/config", "get_config"},
		{http.MethodPut, "/config", "put_config"},
	}

	for _, r := range routes {
		e.Add(r.method, "/api/backup/calibre"+r.path, makeHandler(r.key))
	}
	deprecated := deprecatedPrefixHeader("/api/backup/calibre")
	for _, r := range routes {
		e.Add(r.method, "/api/mega-backup"+r.path, makeHandler(r.key), deprecated)
	}

	// Concrete request URLs (placeholder ids substituted with `1`).
	type probe struct {
		method       string
		canonicalURL string
		legacyURL    string
		key          string
	}
	probes := []probe{
		{http.MethodPost, "/api/backup/calibre/run", "/api/mega-backup/run", "run"},
		{http.MethodGet, "/api/backup/calibre/status", "/api/mega-backup/status", "status"},
		{http.MethodGet, "/api/backup/calibre/history", "/api/mega-backup/history", "history"},
		{http.MethodGet, "/api/backup/calibre/history/1", "/api/mega-backup/history/1", "history_item"},
		{http.MethodDelete, "/api/backup/calibre/history/1", "/api/mega-backup/history/1", "delete_history"},
		{http.MethodPost, "/api/backup/calibre/verify/1", "/api/mega-backup/verify/1", "verify"},
		{http.MethodPost, "/api/backup/calibre/restore", "/api/mega-backup/restore", "restore"},
		{http.MethodGet, "/api/backup/calibre/config", "/api/mega-backup/config", "get_config"},
		{http.MethodPut, "/api/backup/calibre/config", "/api/mega-backup/config", "put_config"},
	}

	serve := func(method, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(""))
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	for _, p := range probes {
		p := p
		t.Run(p.key, func(t *testing.T) {
			t.Parallel()

			recCanonical := serve(p.method, p.canonicalURL)
			if recCanonical.Code == http.StatusNotFound {
				t.Fatalf("canonical route %q %s returned 404", p.method, p.canonicalURL)
			}
			if got := recCanonical.Header().Get("Deprecation"); got != "" {
				t.Fatalf("canonical route %q unexpectedly advertises Deprecation=%q", p.canonicalURL, got)
			}
			if got := recCanonical.Header().Get("Link"); got != "" {
				t.Fatalf("canonical route %q unexpectedly sets Link=%q", p.canonicalURL, got)
			}

			recLegacy := serve(p.method, p.legacyURL)
			if recLegacy.Code == http.StatusNotFound {
				t.Fatalf("legacy route %q %s returned 404", p.method, p.legacyURL)
			}
			if got := recLegacy.Header().Get("Deprecation"); got != "true" {
				t.Fatalf("legacy route %q missing Deprecation: true header (got %q)", p.legacyURL, got)
			}
			linkHeader := recLegacy.Header().Get("Link")
			if !strings.Contains(linkHeader, "/api/backup/calibre") ||
				!strings.Contains(linkHeader, "successor-version") {
				t.Fatalf("legacy route %q Link header missing successor-version pointer: %q",
					p.legacyURL, linkHeader)
			}

			// Drain bodies so Go's test reporter doesn't warn about leaks.
			_, _ = io.ReadAll(recCanonical.Body)
			_, _ = io.ReadAll(recLegacy.Body)
		})
	}

	// Each logical route should have been hit exactly twice (once per
	// prefix) across the sub-tests above.
	// Subtests may run in any order; read the tallies after the parent
	// subtree completes via t.Cleanup.
	t.Cleanup(func() {
		invocationsMu.Lock()
		defer invocationsMu.Unlock()
		for _, p := range probes {
			if got := invocations[p.key]; got != 2 {
				t.Errorf("route %q invoked %d times, want 2 (canonical+legacy)", p.key, got)
			}
		}
	})
}

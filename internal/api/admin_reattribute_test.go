package api_test

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

// TestAdminReattributeSource_FlipsManualToLibraryThing exercises the
// POST /api/admin/reattribute-source endpoint end-to-end through the router:
// we seed a manual book inside the requested window, one outside, and a
// non-manual book inside, then confirm only the in-window manual row flips
// and the response body reports the correct update count.
func TestAdminReattributeSource_FlipsManualToLibraryThing(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, database := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	// Seed: three books with explicit created_at stamps.
	base := time.Date(2025, 1, 15, 12, 0, 0, 0, time.UTC)
	inWindow := base.UnixMilli()
	outOfWindow := base.Add(48 * time.Hour).UnixMilli()

	bookRepo := db.NewBookRepository(database)
	// In-window manual book — should flip.
	insertSeedBook(t, database, 1, "Manual In Window", "manual", inWindow)
	// Out-of-window manual book — should NOT flip.
	insertSeedBook(t, database, 2, "Manual Out Of Window", "manual", outOfWindow)
	// In-window calibre book — should NOT flip (non-manual rows are protected).
	insertSeedBook(t, database, 3, "Calibre In Window", "calibre", inWindow)

	// Request: window of 24h around `base`.
	from := base.Add(-1 * time.Hour).Format(time.RFC3339)
	to := base.Add(1 * time.Hour).Format(time.RFC3339)
	body := `{"source":"librarything","fromDate":"` + from + `","toDate":"` + to + `"}`

	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:7777", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Source   string `json:"source"`
		FromDate string `json:"fromDate"`
		ToDate   string `json:"toDate"`
		Updated  int64  `json:"updated"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	// Positive assertion: exactly one row updated.
	if resp.Updated != 1 {
		t.Errorf("response.updated = %d, want 1", resp.Updated)
	}
	if resp.Source != "librarything" {
		t.Errorf("response.source = %q, want %q", resp.Source, "librarything")
	}

	// Verify each book's post-update state.
	cases := []struct {
		id         int64
		wantSource string
	}{
		{1, "librarything"},
		{2, "manual"},
		{3, "calibre"},
	}
	for _, tc := range cases {
		got, err := bookRepo.GetByID(t.Context(), tc.id)
		if err != nil {
			t.Fatalf("GetByID(%d): %v", tc.id, err)
		}
		if got.Source != tc.wantSource {
			t.Errorf("book %d source = %q, want %q", tc.id, got.Source, tc.wantSource)
		}
	}
}

// TestAdminReattributeSource_RejectsInvalidSource asserts the handler returns
// 400 when the requested target source is not in the registry.
func TestAdminReattributeSource_RejectsInvalidSource(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	body := `{"source":"goodreads","fromDate":"2025-01-01","toDate":"2025-01-31"}`
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:7777", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestAdminReattributeSource_RejectsManualTarget asserts we do not let an
// operator flip rows TO 'manual' (that would be a pure no-op by the WHERE
// clause, but rejecting at the API catches caller bugs early).
func TestAdminReattributeSource_RejectsManualTarget(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	body := `{"source":"manual","fromDate":"2025-01-01","toDate":"2025-01-31"}`
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:7777", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestAdminReattributeSource_RequiresAdminGate confirms the endpoint is only
// reachable when UnsafeAdminEndpoints is enabled.
func TestAdminReattributeSource_RequiresAdminGate(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: false,
	})

	body := `{"source":"librarything","fromDate":"2025-01-01","toDate":"2025-01-31"}`
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:7777", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when admin endpoints disabled, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestAdminReattributeSource_RejectsEmptyFromDate asserts that an empty
// fromDate returns a 400 validation error instead of being silently coerced
// to the zero time.
func TestAdminReattributeSource_RejectsEmptyFromDate(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	body := `{"source":"librarything","fromDate":"","toDate":"2025-01-31"}`
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:7777", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty fromDate, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestAdminReattributeSource_RejectsMalformedFromDate asserts that a
// syntactically invalid fromDate is rejected with 400 rather than silently
// accepted as the zero time.
func TestAdminReattributeSource_RejectsMalformedFromDate(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	body := `{"source":"librarything","fromDate":"not a date","toDate":"2025-01-31"}`
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:7777", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed fromDate, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestAdminReattributeSource_RejectsInvertedRange asserts that fromDate > toDate
// is rejected with a 400 validation error at the handler layer (instead of
// being passed through to the repository which would treat it as an empty
// window and silently return 0 updates).
func TestAdminReattributeSource_RejectsInvertedRange(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	body := `{"source":"librarything","fromDate":"2025-02-01T00:00:00Z","toDate":"2025-01-01T00:00:00Z"}`
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:7777", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for inverted range, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestAdminReattributeSource_ToDateBareIsEndOfDay proves the bare-date
// end-of-day semantic: a book stamped at noon on 2026-01-01 must be flipped
// when toDate="2026-01-01" (which, interpreted naively as midnight UTC,
// would NOT include noon).
func TestAdminReattributeSource_ToDateBareIsEndOfDay(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, database := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	// Seed a book created at exactly 2026-01-01T12:00:00Z.
	createdAt := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC).UnixMilli()
	insertSeedBook(t, database, 1, "Noon Book", "manual", createdAt)

	body := `{"source":"librarything","fromDate":"2026-01-01","toDate":"2026-01-01"}`
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:7777", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	bookRepo := db.NewBookRepository(database)
	got, err := bookRepo.GetByID(t.Context(), 1)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	// End-of-day semantic: noon falls within [midnight, 23:59:59.999...] UTC.
	if got.Source != "librarything" {
		t.Errorf("book source = %q, want %q (toDate=YYYY-MM-DD should extend to end-of-day UTC)", got.Source, "librarything")
	}
}

// TestAdminReattributeSource_RequiresConfiguredAdminToken mirrors
// TestPushTestEndpointRequiresConfiguredAdminToken: when AdminToken is set,
// the endpoint must return 401 for missing/invalid tokens and succeed for a
// valid token even from a non-loopback remote.
func TestAdminReattributeSource_RequiresConfiguredAdminToken(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "admin.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
		AdminToken:           "expected-token",
	})

	body := `{"source":"librarything","fromDate":"2025-01-01","toDate":"2025-01-31"}`

	// Missing token → 401.
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:4567", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing admin token, got %d: %s", rec.Code, rec.Body.String())
	}

	// Wrong token → 401.
	rec = doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "127.0.0.1:4567",
		map[string]string{"X-Admin-Token": "wrong-token"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong admin token, got %d: %s", rec.Code, rec.Body.String())
	}

	// Valid token from non-loopback remote → should succeed. The loopback
	// restriction applies only in tokenless mode; once a token is configured
	// and matches, the caller's IP is not enforced.
	rec = doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/admin/reattribute-source", body, "198.51.100.8:4567",
		map[string]string{"X-Admin-Token": "expected-token"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid admin token from non-loopback, got %d: %s", rec.Code, rec.Body.String())
	}
}

// insertSeedBook inserts a book row with an explicit created_at stamp,
// bypassing the service layer so tests can control timestamps deterministically.
func insertSeedBook(t *testing.T, database *db.DB, id int64, title, source string, createdAtMs int64) {
	t.Helper()
	if _, err := database.Writer().ExecContext(t.Context(),
		`INSERT INTO books (id, title, source, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, title, source, createdAtMs, createdAtMs); err != nil {
		t.Fatalf("seed book %d: %v", id, err)
	}
}

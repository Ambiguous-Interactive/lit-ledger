package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
)

// TestFreshInstallDashboardListEndpoints pins the "empty database"
// behavior of every dashboard-feeding list endpoint: a brand new install
// (zero rows in every table) MUST return HTTP 200 with a JSON body
// shaped like {"data": [], "meta": {"total": 0, "limit": ..., "offset": 0}}.
//
// This is the contract Wave-1A's fresh-install dashboard skeletons rely
// on; if a list handler ever starts returning 4xx / 5xx on an empty DB
// (for example by treating "no rows" as ErrNotFound and bubbling up as
// 404), the dashboard's empty-state cards would silently disappear.
//
// The test deliberately covers two shapes:
//
//  1. Default call (no query params) — every endpoint here must succeed
//     and return an empty array, NOT null. Existing TestEmptyLists
//     guards this for a wider set; this test re-pins it for the
//     dashboard-feeding subset so the contract is local to the wave-1B
//     scope.
//
//  2. With ?limit=1 — every endpoint here paginates via `parsePagination`,
//     so ?limit=1 must be accepted with a 200 response. The loans
//     active-list endpoint moved into this set as of Wave-3 (the
//     dashboard's Active Loans + Recent Loans cards depend on its
//     `?limit=1` and `?limit=5` calls); the per-endpoint expected status
//     stays parameterised so a future regression that re-rejects the
//     param trips this test loudly.
func TestFreshInstallDashboardListEndpoints(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	endpoints := []struct {
		name              string
		path              string
		limitOneWantCode  int
		limitOneWantField string
	}{
		{
			name:             "books",
			path:             "/api/books",
			limitOneWantCode: http.StatusOK,
		},
		{
			name:             "contacts",
			path:             "/api/contacts",
			limitOneWantCode: http.StatusOK,
		},
		{
			name:             "authors",
			path:             "/api/authors",
			limitOneWantCode: http.StatusOK,
		},
		{
			name: "loans",
			path: "/api/loans",
			// Wave-3: /api/loans now accepts ?limit= and ?offset= via
			// parsePagination so the dashboard's Active Loans and Recent
			// Loans cards (which call getLoans({limit:1}) and
			// getLoans({limit:5}) respectively) succeed against an empty
			// install instead of returning 400 and surfacing
			// "Failed to load" in the UI.
			limitOneWantCode: http.StatusOK,
		},
	}

	for _, ep := range endpoints {
		ep := ep
		t.Run(ep.name, func(t *testing.T) {
			t.Parallel()

			t.Run("empty list returns 200 with []", func(t *testing.T) {
				t.Parallel()
				rec := doRequest(t, e, http.MethodGet, ep.path, "")
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
				}

				var raw map[string]json.RawMessage
				if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
					t.Fatalf("decode: %v body=%s", err, rec.Body.String())
				}

				data, ok := raw["data"]
				if !ok {
					t.Fatalf("response missing 'data' key. body=%s", rec.Body.String())
				}
				trimmed := strings.TrimSpace(string(data))
				if trimmed != "[]" {
					t.Fatalf("data = %s, want []. body=%s", trimmed, rec.Body.String())
				}

				meta, ok := raw["meta"]
				if !ok {
					t.Fatalf("response missing 'meta' key. body=%s", rec.Body.String())
				}
				var metaResp struct {
					Total  int `json:"total"`
					Limit  int `json:"limit"`
					Offset int `json:"offset"`
				}
				if err := json.Unmarshal(meta, &metaResp); err != nil {
					t.Fatalf("decode meta: %v meta=%s", err, string(meta))
				}
				if metaResp.Total != 0 {
					t.Fatalf("meta.total = %d, want 0", metaResp.Total)
				}
				if metaResp.Offset != 0 {
					t.Fatalf("meta.offset = %d, want 0", metaResp.Offset)
				}
			})

			t.Run("limit=1 honors current handler contract", func(t *testing.T) {
				t.Parallel()
				rec := doRequest(t, e, http.MethodGet, ep.path+"?limit=1", "")
				if rec.Code != ep.limitOneWantCode {
					t.Fatalf("status = %d, want %d. body=%s",
						rec.Code, ep.limitOneWantCode, rec.Body.String())
				}

				if ep.limitOneWantCode == http.StatusOK {
					var raw map[string]json.RawMessage
					if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
						t.Fatalf("decode: %v body=%s", err, rec.Body.String())
					}
					data, ok := raw["data"]
					if !ok {
						t.Fatalf("response missing 'data' key. body=%s", rec.Body.String())
					}
					if strings.TrimSpace(string(data)) != "[]" {
						t.Fatalf("limit=1 data = %s, want []. body=%s", string(data), rec.Body.String())
					}
					return
				}

				// Validation-failure shape: {"error":{"code":400,"message":"..."}}.
				var errResp struct {
					Error struct {
						Code    int    `json:"code"`
						Message string `json:"message"`
					} `json:"error"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
					t.Fatalf("decode error: %v body=%s", err, rec.Body.String())
				}
				if errResp.Error.Code != http.StatusBadRequest {
					t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
				}
				if ep.limitOneWantField != "" {
					if !strings.Contains(errResp.Error.Message, ep.limitOneWantField) {
						t.Fatalf("error.message = %q, want substring %q",
							errResp.Error.Message, ep.limitOneWantField)
					}
				}
			})
		})
	}
}

// TestFreshInstallSystemStatusEndpoint pins the per-subsystem-availability
// contract on a brand-new install: loans and contacts are always-available
// (their tables ship with migrations), while calibre and ebook-sync report
// `available=false` with the empty-rows reason text. The presence of this
// test inside fresh_install_handlers_test.go also implicitly guards that
// /api/system/status is wired through RegisterRoutes — if the route ever
// drifts back out of the router and into a side-door registration in
// cmd/server/main.go, setupTestServer would return a 404 here and trip
// the test loudly.
//
// Phase 6.5: with auto-host-by-default, fresh installs register the
// calibre and ollama dep managers in ModeAuto. With no supervisor sidecar
// running in the test harness, both deps surface as unhealthy and the
// roll-up Healthy flips to false. The test pins the structural shape
// (two deps in mode=auto, both unhealthy) without locking the exact
// Reason text, which is environment-dependent (varies by socket path
// resolver / OS error string).
func TestFreshInstallSystemStatusEndpoint(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/system/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data api.SystemStatusPayload `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}

	if resp.Data.Loans != (api.SubsystemStatus{Available: true}) {
		t.Errorf("Loans = %+v, want available=true", resp.Data.Loans)
	}
	if resp.Data.Contacts != (api.SubsystemStatus{Available: true}) {
		t.Errorf("Contacts = %+v, want available=true", resp.Data.Contacts)
	}
	if resp.Data.Calibre != (api.SubsystemStatus{Available: false, Reason: "no libraries configured"}) {
		t.Errorf("Calibre = %+v, want available=false reason=%q", resp.Data.Calibre, "no libraries configured")
	}
	if resp.Data.EbookSync != (api.SubsystemStatus{Available: false, Reason: "no sync configs configured"}) {
		t.Errorf("EbookSync = %+v, want available=false reason=%q", resp.Data.EbookSync, "no sync configs configured")
	}

	// Auto-host-by-default: calibre + ollama register in ModeAuto. With
	// no supervisor in the test harness, both report Healthy=false; the
	// roll-up Healthy must be false and Reasons must mention each.
	if resp.Data.Healthy {
		t.Errorf("Healthy = true, want false (no supervisor reachable in test harness)")
	}
	if len(resp.Data.Deps) != 2 {
		t.Fatalf("Deps len = %d, want 2 (calibre + ollama)", len(resp.Data.Deps))
	}
	depsByID := make(map[string]api.DepStatusSummary, len(resp.Data.Deps))
	for _, d := range resp.Data.Deps {
		depsByID[d.ID] = d
	}
	for _, id := range []string{"calibre", "ollama"} {
		d, ok := depsByID[id]
		if !ok {
			t.Errorf("Deps missing %q", id)
			continue
		}
		if d.Healthy {
			t.Errorf("dep %q Healthy = true, want false (no supervisor)", id)
		}
		if d.Mode != "auto" {
			t.Errorf("dep %q Mode = %q, want %q", id, d.Mode, "auto")
		}
		if d.Reason == "" {
			t.Errorf("dep %q Reason is empty, want a remediation hint", id)
		}
	}
}

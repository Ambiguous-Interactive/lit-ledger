package api_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

func TestSourcesList_ReturnsRegistry(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/sources", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/sources: %d %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []sources.Source `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &resp)

	registry := sources.All()
	if len(resp.Data) != len(registry) {
		t.Fatalf("len(data) = %d, want %d", len(resp.Data), len(registry))
	}
	if resp.Meta.Total != len(registry) {
		t.Errorf("meta.total = %d, want %d", resp.Meta.Total, len(registry))
	}
	for i, s := range resp.Data {
		if s.ID != registry[i].ID {
			t.Errorf("data[%d].id = %q, want %q", i, s.ID, registry[i].ID)
		}
		if s.DisplayName != registry[i].DisplayName {
			t.Errorf("data[%d].displayName = %q, want %q", i, s.DisplayName, registry[i].DisplayName)
		}
	}
}

func TestBookSourceCounts_IncludesZeroEntriesForEveryRegistryID(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	// Create two calibre-sourced books and one manual-sourced book so the
	// response differentiates non-zero counts from the zero-filled registry
	// entries for sources with no rows.
	for _, body := range []string{
		`{"title":"Cal 1","source":"calibre"}`,
		`{"title":"Cal 2","source":"calibre"}`,
		`{"title":"Manual 1","source":"manual"}`,
	} {
		rec := doRequest(t, e, http.MethodPost, "/api/books", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create book: %d %s", rec.Code, rec.Body.String())
		}
	}

	rec := doRequest(t, e, http.MethodGet, "/api/books/source-counts", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/books/source-counts: %d %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []struct {
			Source string `json:"source"`
			Count  int    `json:"count"`
		} `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
		Sum        int `json:"sum"`
		TotalBooks int `json:"totalBooks"`
	}
	parseJSON(t, rec.Body, &resp)

	// Build `want` by iterating the registry so future additions do not
	// require editing this test — drift falls out of the registry itself.
	want := make(map[string]int, len(sources.IDs()))
	for _, id := range sources.IDs() {
		want[id] = 0
	}
	want["calibre"] = 2
	want["manual"] = 1

	if len(resp.Data) != len(want) {
		t.Fatalf("len(data) = %d, want %d (data=%+v)", len(resp.Data), len(want), resp.Data)
	}
	got := make(map[string]int, len(resp.Data))
	for _, d := range resp.Data {
		got[d.Source] = d.Count
	}
	for id, wantCount := range want {
		if got[id] != wantCount {
			t.Errorf("source=%q count = %d, want %d", id, got[id], wantCount)
		}
	}

	if resp.Meta.Total != len(resp.Data) {
		t.Errorf("meta.total = %d, want %d (row count, not aggregate)", resp.Meta.Total, len(resp.Data))
	}
	if resp.Sum != 3 {
		t.Errorf("sum = %d, want 3", resp.Sum)
	}
	if resp.TotalBooks != 3 {
		t.Errorf("totalBooks = %d, want 3", resp.TotalBooks)
	}
}

func TestBookList_FiltersBySourceQueryParam(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	for _, body := range []string{
		`{"title":"Cal 1","source":"calibre"}`,
		`{"title":"Cal 2","source":"calibre"}`,
		`{"title":"LT 1","source":"librarything"}`,
		`{"title":"Manual 1","source":"manual"}`,
	} {
		rec := doRequest(t, e, http.MethodPost, "/api/books", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create book: %d %s", rec.Code, rec.Body.String())
		}
	}

	tests := []struct {
		name      string
		path      string
		wantTotal int
	}{
		{name: "single calibre", path: "/api/books?source=calibre", wantTotal: 2},
		{name: "single librarything", path: "/api/books?source=librarything", wantTotal: 1},
		{name: "multi calibre+manual", path: "/api/books?source=calibre&source=manual", wantTotal: 3},
		{name: "no filter", path: "/api/books", wantTotal: 4},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet, tc.path, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s: %d %s", tc.path, rec.Code, rec.Body.String())
			}
			var resp struct {
				Data []map[string]any `json:"data"`
				Meta struct {
					Total int `json:"total"`
				} `json:"meta"`
			}
			parseJSON(t, rec.Body, &resp)
			if resp.Meta.Total != tc.wantTotal {
				t.Errorf("meta.total = %d, want %d (data: %+v)", resp.Meta.Total, tc.wantTotal, resp.Data)
			}
		})
	}
}

func TestBookList_RejectsInvalidSource(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/books?source=unknown_source", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET with invalid source: %d %s, want 400", rec.Code, rec.Body.String())
	}
}

func TestBookCreate_InvalidSourceReturns400(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/books", `{"title":"Bad Source","source":"goodreads"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("create with invalid source: %d %s, want 400", rec.Code, rec.Body.String())
	}
}

// TestBookCreate_EmptySourceDefaultsToManual asserts that omitting or
// sending an empty source still falls back to the registry default; only
// *unknown* non-empty values are rejected.
func TestBookCreate_EmptySourceDefaultsToManual(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/books", `{"title":"No Source"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create without source: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			ID     int64  `json:"id"`
			Source string `json:"source"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.Source != "manual" {
		t.Errorf("source = %q, want %q", resp.Data.Source, "manual")
	}
}

// TestBookUpdate_InvalidSourceReturns400 mirrors the create-side assertion on
// the PUT verb.
func TestBookUpdate_InvalidSourceReturns400(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/books", `{"title":"X","source":"calibre"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &createResp)

	putBody := `{"title":"X","source":"goodreads"}`
	putRec := doRequest(t, e, http.MethodPut,
		"/api/books/"+strconv.FormatInt(createResp.Data.ID, 10), putBody)
	if putRec.Code != http.StatusBadRequest {
		t.Fatalf("update with invalid source: %d %s, want 400", putRec.Code, putRec.Body.String())
	}
}

// TestBookList_SourceFilterTrimsAndSupportsCommaSeparated asserts the source
// query parameter trims whitespace, rejects unknown values with 400, and
// accepts both repeated (?source=a&source=b) and comma-separated
// (?source=a,b) encodings interchangeably.
func TestBookList_SourceFilterTrimsAndSupportsCommaSeparated(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	for _, body := range []string{
		`{"title":"Cal","source":"calibre"}`,
		`{"title":"Man","source":"manual"}`,
		`{"title":"LT","source":"librarything"}`,
	} {
		rec := doRequest(t, e, http.MethodPost, "/api/books", body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
		}
	}

	tests := []struct {
		name      string
		path      string
		wantCode  int
		wantTotal int
	}{
		{name: "trim whitespace", path: "/api/books?source=%20calibre%20", wantCode: http.StatusOK, wantTotal: 1},
		{name: "comma separated", path: "/api/books?source=calibre,manual", wantCode: http.StatusOK, wantTotal: 2},
		{name: "mixed comma + repeat", path: "/api/books?source=calibre,manual&source=librarything", wantCode: http.StatusOK, wantTotal: 3},
		{name: "unknown rejected", path: "/api/books?source=goodreads", wantCode: http.StatusBadRequest},
		{name: "unknown after trim", path: "/api/books?source=%20goodreads%20", wantCode: http.StatusBadRequest},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := doRequest(t, e, http.MethodGet, tc.path, "")
			if rec.Code != tc.wantCode {
				t.Fatalf("%s: %d %s, want %d", tc.path, rec.Code, rec.Body.String(), tc.wantCode)
			}
			if tc.wantCode != http.StatusOK {
				return
			}
			var resp struct {
				Meta struct {
					Total int `json:"total"`
				} `json:"meta"`
			}
			parseJSON(t, rec.Body, &resp)
			if resp.Meta.Total != tc.wantTotal {
				t.Errorf("meta.total = %d, want %d", resp.Meta.Total, tc.wantTotal)
			}
		})
	}
}

// TestRouter_SourceCountsDoesNotMatchByID_Route is a routing contract guard:
// the /api/books/source-counts route must be registered BEFORE the generic
// /api/books/:id handler so a GET request for source-counts never resolves
// to BookHandler.GetByID (which would return a validation error about "id
// must be numeric" or similar).
func TestRouter_SourceCountsDoesNotMatchByID_Route(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodGet, "/api/books/source-counts", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/books/source-counts: %d %s", rec.Code, rec.Body.String())
	}

	// If this routed to GetByID, the body would carry an ErrorResponse with
	// a "must be a positive integer" message (or similar) instead of a
	// source-counts ListResponse. Assert the payload shape.
	var probe struct {
		Data []struct {
			Source string `json:"source"`
		} `json:"data"`
		TotalBooks *int `json:"totalBooks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &probe); err != nil {
		t.Fatalf("decode: %v (body=%s)", err, rec.Body.String())
	}
	if probe.TotalBooks == nil {
		t.Fatalf("response did not carry totalBooks field — route likely resolved to GetByID; body=%s", rec.Body.String())
	}
}

func TestBookCreate_ValidSourcePersisted(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/books", `{"title":"A Book","source":"json"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with json source: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Source string `json:"source"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.Source != "json" {
		t.Errorf("source = %q, want %q", resp.Data.Source, "json")
	}
}

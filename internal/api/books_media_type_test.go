package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// TestBooksMediaTypeList_IncludesFieldAndFilters exercises the media_type
// wire surface end-to-end:
//  1. List rows expose `mediaType` as a top-level key.
//  2. `?mediaType=<value>` narrows the list.
//  3. `?mediaType=<unknown>` is rejected with 400.
//  4. GET /api/books/media-type-counts returns zero-baselined counts for
//     every canonical value plus a totalBooks total.
func TestBooksMediaTypeList_IncludesFieldAndFilters(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	ctx := context.Background()

	now := time.Now().UnixMilli()
	insert := func(title, source, mediaType string) int64 {
		t.Helper()
		res, err := database.Writer().ExecContext(ctx,
			`INSERT INTO books (title, source, media_type, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?)`,
			title, source, mediaType, now, now,
		)
		if err != nil {
			t.Fatalf("insert %q: %v", title, err)
		}
		id, _ := res.LastInsertId()
		return id
	}

	idDigital := insert("Digital Book", "calibre", "digital")
	idPhysical := insert("Paperback", "librarything", "physical")
	idUnknown := insert("Bare Entry", "manual", "unknown")
	idBoth := insert("Mixed Work", "librarything", "both")

	// 1. List response includes mediaType on every row.
	rec := doRequest(t, e, http.MethodGet, "/api/books", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []struct {
			ID        int64  `json:"id"`
			MediaType string `json:"mediaType"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &listResp)
	got := make(map[int64]string, len(listResp.Data))
	for _, row := range listResp.Data {
		got[row.ID] = row.MediaType
	}
	for id, want := range map[int64]string{
		idDigital:  "digital",
		idPhysical: "physical",
		idUnknown:  "unknown",
		idBoth:     "both",
	} {
		if got[id] != want {
			t.Errorf("book %d: mediaType = %q, want %q", id, got[id], want)
		}
	}

	// 2. Filter narrows results: ?mediaType=digital,both returns 2 rows.
	rec = doRequest(t, e, http.MethodGet, "/api/books?mediaType=digital,both", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("filtered List: status=%d body=%s", rec.Code, rec.Body.String())
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 2 {
		t.Errorf("?mediaType=digital,both: got %d rows, want 2", len(listResp.Data))
	}
	seen := make(map[int64]bool, len(listResp.Data))
	for _, r := range listResp.Data {
		seen[r.ID] = true
	}
	if !seen[idDigital] || !seen[idBoth] {
		t.Errorf("filter returned unexpected rows: %v", seen)
	}

	// 3. Unknown value is rejected.
	rec = doRequest(t, e, http.MethodGet, "/api/books?mediaType=audio", "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("?mediaType=audio: status=%d, want 400; body=%s", rec.Code, rec.Body.String())
	}

	// 4. Counts endpoint: zero-baselined with every canonical key.
	rec = doRequest(t, e, http.MethodGet, "/api/books/media-type-counts", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("media-type-counts: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var counts map[string]int
	if err := json.NewDecoder(rec.Body).Decode(&counts); err != nil {
		t.Fatalf("decoding counts: %v", err)
	}
	wantCounts := map[string]int{
		"digital":    1,
		"physical":   1,
		"both":       1,
		"unknown":    1,
		"totalBooks": 4,
	}
	for k, v := range wantCounts {
		if counts[k] != v {
			t.Errorf("count[%q] = %d, want %d", k, counts[k], v)
		}
	}
}

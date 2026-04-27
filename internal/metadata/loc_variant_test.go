package metadata

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// newLOCTestServer wires a configurable handler to a fresh
// LOCProvider whose baseURL points at the test server. P0-6:
// previously loc.go had no httptest-driven test, so an LOC-specific
// regression in cascade ordering or first-hit-stop semantics could
// land without CI noticing.
func newLOCTestServer(t *testing.T, handler http.HandlerFunc) (*LOCProvider, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	// LOCProvider.searchOne formats the request URL as `%s?%s`,
	// where %s is base() and the trailing %s is the params. The
	// httptest URL is bare (no trailing slash or path), which is
	// exactly what we want — searchOne will append `?<params>` so
	// the request hits the handler with a valid query string.
	p := &LOCProvider{
		client:  &http.Client{Timeout: 5 * time.Second},
		baseURL: srv.URL,
	}
	return p, srv
}

func TestLOC_SearchByTitle_CleanTitleOneCall(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newLOCTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"results":[
            {"title":"Foundation","contributor":["Isaac Asimov"],"date":"1951"},
            {"title":"Foundation Empire","contributor":["Other"]}
        ]}`)
	})

	cands, _, err := p.SearchByTitle(context.Background(), "Foundation", "Isaac Asimov")
	if err != nil {
		t.Fatalf("SearchByTitle: %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("expected exactly 1 HTTP call for clean title, got %d", calls.Load())
	}
	if len(cands) < 2 {
		t.Fatalf("expected >=2 candidates, got %d", len(cands))
	}
	if cands[0].Metadata.Title != "Foundation" {
		t.Errorf("expected top-1 title \"Foundation\", got %q", cands[0].Metadata.Title)
	}
	if cands[0].Confidence < cands[1].Confidence {
		t.Errorf("candidates not sorted by confidence desc: %v", cands)
	}
}

func TestLOC_SearchByTitle_DecoratedNarniaCascades(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newLOCTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		q := r.URL.Query().Get("q")
		if n == 1 {
			if !strings.Contains(q, "Chronicles") {
				t.Errorf("expected first call to carry decoration, q=%q", q)
			}
			_, _ = fmt.Fprint(w, `{"results":[]}`)
			return
		}
		if strings.Contains(q, "Chronicles") {
			t.Errorf("expected second call to drop decoration, q=%q", q)
		}
		_, _ = fmt.Fprint(w, `{"results":[{"title":"The Horse and His Boy","contributor":["C. S. Lewis"]}]}`)
	})

	cands, _, err := p.SearchByTitle(context.Background(), "The Horse and His Boy (The Chronicles of Narnia, No. 5)", "C. S. Lewis")
	if err != nil {
		t.Fatalf("SearchByTitle: %v", err)
	}
	if calls.Load() < 2 {
		t.Errorf("expected >=2 HTTP calls (cascade), got %d", calls.Load())
	}
	if len(cands) == 0 {
		t.Fatal("expected at least one candidate")
	}
	if cands[0].Metadata.Title != "The Horse and His Boy" {
		t.Errorf("expected top candidate title \"The Horse and His Boy\", got %q", cands[0].Metadata.Title)
	}
	if cands[0].Reason != ReasonStrippedDecoration {
		t.Errorf("expected reason %q, got %q", ReasonStrippedDecoration, cands[0].Reason)
	}
}

func TestLOC_SearchByTitle_NoResultsListsAllVariants(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newLOCTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"results":[]}`)
	})

	_, _, err := p.SearchByTitle(context.Background(), "The Horse and His Boy (The Chronicles of Narnia, No. 5)", "C. S. Lewis")
	if err == nil {
		t.Fatal("expected error on full miss")
	}
	for _, label := range []string{ReasonOriginal, ReasonStrippedDecoration, ReasonNoAuthor} {
		if !strings.Contains(err.Error(), label) {
			t.Errorf("expected error to mention variant %q, got %q", label, err.Error())
		}
	}
	if calls.Load() < 3 {
		t.Errorf("expected at least 3 HTTP calls on full miss, got %d", calls.Load())
	}
}

// LOC's ISBN search routes through the same /books endpoint with the
// ISBN passed verbatim as the q value. Sanity that the ISBN path
// fires exactly once (no cascade) and returns the first result.
func TestLOC_SearchByISBN_RoutesThroughSearchOnce(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newLOCTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query().Get("q")
		if q != "9780000000001" {
			t.Errorf("expected q=9780000000001, got %q", q)
		}
		_, _ = fmt.Fprint(w, `{"results":[{"title":"By ISBN","number_lccn":["12345"]}]}`)
	})

	md, _, err := p.SearchByISBN(context.Background(), "9780000000001")
	if err != nil {
		t.Fatalf("SearchByISBN: %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("expected exactly 1 HTTP call for ISBN, got %d", calls.Load())
	}
	if md == nil || md.Title != "By ISBN" {
		t.Errorf("expected title \"By ISBN\", got %+v", md)
	}
}

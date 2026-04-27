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

// newOpenLibraryTestServer wires a configurable handler to a fresh
// OpenLibraryProvider whose baseURL points at the test server. The
// rate limiter is disabled (nil channel) so variant cascades don't
// burn 1s per attempt in CI.
func newOpenLibraryTestServer(t *testing.T, handler http.HandlerFunc) (*OpenLibraryProvider, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	p := &OpenLibraryProvider{
		client:  &http.Client{Timeout: 5 * time.Second},
		baseURL: srv.URL,
	}
	return p, srv
}

func TestOpenLibrary_SearchByTitle_CleanTitleOneCall(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newOpenLibraryTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"docs":[
            {"title":"Foundation","author_name":["Isaac Asimov"],"isbn":["9780553293357"]},
            {"title":"Foundation Empire","author_name":["Other"]}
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

func TestOpenLibrary_SearchByTitle_DecoratedNarniaCascades(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newOpenLibraryTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		q := r.URL.Query().Get("title")
		if n == 1 {
			if !strings.Contains(q, "Chronicles") {
				t.Errorf("expected first call to carry decoration, title=%q", q)
			}
			_, _ = fmt.Fprint(w, `{"docs":[]}`)
			return
		}
		if strings.Contains(q, "Chronicles") {
			t.Errorf("expected second call to drop decoration, title=%q", q)
		}
		_, _ = fmt.Fprint(w, `{"docs":[{"title":"The Horse and His Boy","author_name":["C. S. Lewis"]}]}`)
	})

	cands, _, err := p.SearchByTitle(context.Background(), "The Horse and His Boy (The Chronicles of Narnia, No. 5)", "C. S. Lewis")
	if err != nil {
		t.Fatalf("SearchByTitle: %v", err)
	}
	if calls.Load() < 2 {
		t.Errorf("expected >=2 HTTP calls (cascade), got %d", calls.Load())
	}
	if len(cands) == 0 {
		t.Fatalf("expected at least one candidate")
	}
	if cands[0].Metadata.Title != "The Horse and His Boy" {
		t.Errorf("expected top candidate title \"The Horse and His Boy\", got %q", cands[0].Metadata.Title)
	}
	if cands[0].Reason != ReasonStrippedDecoration {
		t.Errorf("expected reason %q, got %q", ReasonStrippedDecoration, cands[0].Reason)
	}
}

// P1-2: first-variant hit stops the cascade. Same shape as the
// googlebooks counterpart.
func TestOpenLibrary_SearchByTitle_FirstHitStopsCascade(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newOpenLibraryTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"docs":[{"title":"The Horse and His Boy","author_name":["C. S. Lewis"]}]}`)
	})

	cands, _, err := p.SearchByTitle(context.Background(), "The Horse and His Boy (The Chronicles of Narnia, No. 5)", "C. S. Lewis")
	if err != nil {
		t.Fatalf("SearchByTitle: %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("expected exactly 1 HTTP call when first variant hits, got %d", calls.Load())
	}
	if len(cands) == 0 {
		t.Fatal("expected at least one candidate")
	}
	if cands[0].Reason != ReasonOriginal {
		t.Errorf("expected reason %q (first variant), got %q", ReasonOriginal, cands[0].Reason)
	}
}

// P2-6: an author with a comma (the canonical "Doe, Jane" surname-first
// shape) must round-trip through the OpenLibrary search.json `author`
// query param. Regression fence against any caller that string-formats
// the author into the URL and forgets to re-encode the comma — Go's
// url.Values handles this correctly today, but the test pins it.
func TestOpenLibrary_SearchByTitle_AuthorWithCommaURLEncoded(t *testing.T) {
	t.Parallel()

	const authorIn = "Doe, Jane"
	var observed string
	p, _ := newOpenLibraryTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		observed = r.URL.Query().Get("author")
		_, _ = fmt.Fprint(w, `{"docs":[{"title":"Foundation","author_name":["Doe, Jane"]}]}`)
	})

	if _, _, err := p.SearchByTitle(context.Background(), "Foundation", authorIn); err != nil {
		t.Fatalf("SearchByTitle: %v", err)
	}
	if observed != authorIn {
		t.Errorf("author param round-trip mismatch: got %q, want %q", observed, authorIn)
	}
}

// P1-8: the rate limiter must actually serialise consecutive
// doRequest calls. We inject a deterministic ticker via WithLimiter;
// a fast 50ms ticker means two requests should land at least ~50ms
// apart. The threshold is intentionally loose (40ms) to absorb
// scheduler jitter on slow CI runners.
func TestOpenLibrary_RateLimiterEnforcedAtOneRPS(t *testing.T) {
	t.Parallel()

	const tick = 50 * time.Millisecond
	ticker := time.NewTicker(tick)
	t.Cleanup(ticker.Stop)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"docs":[]}`)
	}))
	t.Cleanup(srv.Close)

	p := &OpenLibraryProvider{
		client:  &http.Client{Timeout: 5 * time.Second},
		baseURL: srv.URL,
	}
	WithLimiter(ticker.C)(p)

	start := time.Now()
	if _, err := p.doRequest(context.Background(), srv.URL+"/search.json?title=a"); err != nil {
		t.Fatalf("doRequest #1: %v", err)
	}
	if _, err := p.doRequest(context.Background(), srv.URL+"/search.json?title=b"); err != nil {
		t.Fatalf("doRequest #2: %v", err)
	}
	elapsed := time.Since(start)
	// The first call consumes one tick (synchronously after first
	// fire); the second waits a full tick. We assert >= 40ms (one
	// tick minus jitter) so a CI runner under load doesn't flake.
	if elapsed < 40*time.Millisecond {
		t.Errorf("expected limiter to space requests by >= 40ms, got elapsed=%v", elapsed)
	}
}

func TestOpenLibrary_SearchByTitle_NoResultsListsAllVariants(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newOpenLibraryTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"docs":[]}`)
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

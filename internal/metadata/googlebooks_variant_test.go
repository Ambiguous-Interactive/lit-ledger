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

// newGoogleBooksTestServer wires a configurable handler to a fresh
// GoogleBooksProvider whose baseURL points at the test server.
func newGoogleBooksTestServer(t *testing.T, handler http.HandlerFunc) (*GoogleBooksProvider, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	p := &GoogleBooksProvider{
		client:  &http.Client{Timeout: 5 * time.Second},
		baseURL: srv.URL,
	}
	return p, srv
}

func TestGoogleBooks_SearchByTitle_CleanTitleOneCall(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newGoogleBooksTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		// Two volumes; ranking should put the more-confident match first.
		_, _ = fmt.Fprint(w, `{
            "totalItems":2,
            "items":[
                {"id":"a","volumeInfo":{"title":"Foundation","authors":["Isaac Asimov"],"imageLinks":{"thumbnail":"https://x"},"industryIdentifiers":[{"type":"ISBN_13","identifier":"9780553293357"}]}},
                {"id":"b","volumeInfo":{"title":"Foundation Empire","authors":["Other"]}}
            ]}`)
	})

	cands, raw, err := p.SearchByTitle(context.Background(), "Foundation", "Isaac Asimov")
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
	if cands[0].Reason != ReasonOriginal {
		t.Errorf("expected top candidate reason %q, got %q", ReasonOriginal, cands[0].Reason)
	}
	if raw == "" {
		t.Error("expected non-empty raw body")
	}
}

func TestGoogleBooks_SearchByTitle_DecoratedNarniaCascades(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newGoogleBooksTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		q := r.URL.Query().Get("q")
		// The first call uses the original (decorated) title; we
		// simulate Google returning nothing for that variant. The
		// second call is the stripped-decoration variant; we return
		// a single hit so the cascade stops.
		if n == 1 {
			if !strings.Contains(q, "Chronicles") {
				t.Errorf("expected first call to carry decoration, q=%q", q)
			}
			_, _ = fmt.Fprint(w, `{"totalItems":0}`)
			return
		}
		if strings.Contains(q, "Chronicles") {
			t.Errorf("expected second call to drop decoration, q=%q", q)
		}
		_, _ = fmt.Fprint(w, `{"totalItems":1,"items":[{"id":"narnia","volumeInfo":{"title":"The Horse and His Boy","authors":["C. S. Lewis"]}}]}`)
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

func TestGoogleBooks_SearchByTitle_NoResultsListsAllVariants(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newGoogleBooksTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = fmt.Fprint(w, `{"totalItems":0}`)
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

// P1-2: when the FIRST (verbatim/original) variant returns >=1 hit,
// the cascade MUST stop immediately and not issue any further HTTP
// calls. A regression that always issues all variants would dilute
// the candidate pool and burn quota.
func TestGoogleBooks_SearchByTitle_FirstHitStopsCascade(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	p, _ := newGoogleBooksTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		// Decorated input would normally cascade through stripping;
		// but here even the FIRST attempt returns a hit.
		_, _ = fmt.Fprint(w, `{"totalItems":1,"items":[{"id":"a","volumeInfo":{"title":"The Horse and His Boy","authors":["C. S. Lewis"]}}]}`)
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

func TestGoogleBooks_SearchByISBN(t *testing.T) {
	t.Parallel()

	p, _ := newGoogleBooksTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"totalItems":1,"items":[{"id":"abc","volumeInfo":{"title":"By ISBN","industryIdentifiers":[{"type":"ISBN_13","identifier":"9780000000001"}]}}]}`)
	})

	md, _, err := p.SearchByISBN(context.Background(), "9780000000001")
	if err != nil {
		t.Fatalf("SearchByISBN: %v", err)
	}
	if md == nil || md.Title != "By ISBN" {
		t.Errorf("expected title \"By ISBN\", got %+v", md)
	}
}

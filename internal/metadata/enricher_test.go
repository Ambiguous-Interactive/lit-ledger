package metadata

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeProvider struct {
	name    string
	byISBN  func(ctx context.Context, isbn string) (*BookMetadata, string, error)
	byTitle func(ctx context.Context, title, author string) ([]Candidate, string, error)
}

func (p fakeProvider) Name() string { return p.name }

func (p fakeProvider) SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error) {
	if p.byISBN == nil {
		return nil, "", nil
	}
	return p.byISBN(ctx, isbn)
}

func (p fakeProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
	if p.byTitle == nil {
		return nil, "", nil
	}
	return p.byTitle(ctx, title, author)
}

func TestEnrich_RecoversProviderPanic(t *testing.T) {
	t.Parallel()

	panicProvider := fakeProvider{
		name: "panic-provider",
		byISBN: func(ctx context.Context, isbn string) (*BookMetadata, string, error) {
			panic("provider boom")
		},
	}
	goodProvider := fakeProvider{
		name: "good-provider",
		byISBN: func(ctx context.Context, isbn string) (*BookMetadata, string, error) {
			return &BookMetadata{Title: "Recovered Title", ISBN13: isbn}, "{}", nil
		},
	}

	enricher := NewEnricher(panicProvider, goodProvider)

	type enrichResult struct {
		result *EnrichmentResult
		err    error
	}
	resultCh := make(chan enrichResult, 1)
	go func() {
		result, err := enricher.Enrich(context.Background(), "9780441172719", "", "")
		resultCh <- enrichResult{result: result, err: err}
	}()

	select {
	case got := <-resultCh:
		if got.err != nil {
			t.Fatalf("Enrich() returned unexpected error: %v", got.err)
		}
		if got.result == nil {
			t.Fatal("Enrich() returned nil result")
		}
		if got.result.Merged.Title != "Recovered Title" {
			t.Fatalf("Merged.Title = %q, want %q", got.result.Merged.Title, "Recovered Title")
		}

		var panicErr string
		for _, src := range got.result.Sources {
			if src.Source == "panic-provider" {
				panicErr = src.Error
			}
		}
		if panicErr == "" {
			t.Fatal("panic-provider source error missing from enrichment result")
		}
		if !strings.Contains(panicErr, "provider panic") {
			t.Fatalf("panic-provider error = %q, want to contain %q", panicErr, "provider panic")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Enrich() timed out; provider panic likely blocked completion")
	}
}

func TestEnrich_TitleSearchPopulatesCandidates(t *testing.T) {
	t.Parallel()

	provider := fakeProvider{
		name: "fake-source",
		byTitle: func(ctx context.Context, title, author string) ([]Candidate, string, error) {
			return []Candidate{
				{Metadata: BookMetadata{Title: "Top Match", ISBN13: "9780441172719"}, Confidence: 0.95, Reason: "original"},
				{Metadata: BookMetadata{Title: "Second"}, Confidence: 0.5, Reason: "stripped-decoration"},
			}, `{"raw":"json"}`, nil
		},
	}

	enricher := NewEnricher(provider)
	result, err := enricher.Enrich(context.Background(), "", "Top Match", "")
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if len(result.Sources) != 1 {
		t.Fatalf("got %d sources, want 1", len(result.Sources))
	}
	src := result.Sources[0]
	if len(src.Candidates) != 2 {
		t.Fatalf("got %d candidates, want 2", len(src.Candidates))
	}
	if src.Metadata == nil || src.Metadata.Title != "Top Match" {
		t.Fatalf("expected SourceResult.Metadata mirrored from candidates[0]; got %+v", src.Metadata)
	}
	if result.Merged.Title != "Top Match" {
		t.Fatalf("Merged.Title = %q, want %q", result.Merged.Title, "Top Match")
	}
	if result.Merged.ISBN13 != "9780441172719" {
		t.Fatalf("Merged.ISBN13 = %q, want %q", result.Merged.ISBN13, "9780441172719")
	}
}

func TestEnrich_TitleSearchEmptyCandidatesPropagatesError(t *testing.T) {
	t.Parallel()

	provider := fakeProvider{
		name: "fake",
		byTitle: func(ctx context.Context, title, author string) ([]Candidate, string, error) {
			return nil, "", &enricherTestError{msg: "no results for \"X\" (tried: original, stripped-decoration)"}
		},
	}

	enricher := NewEnricher(provider)
	result, err := enricher.Enrich(context.Background(), "", "X", "")
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if len(result.Sources) != 1 {
		t.Fatalf("got %d sources, want 1", len(result.Sources))
	}
	if result.Sources[0].Error == "" {
		t.Fatal("expected Source.Error populated for failed title search")
	}
	if !strings.Contains(result.Sources[0].Error, "tried:") {
		t.Errorf("expected error to mention attempted variants, got %q", result.Sources[0].Error)
	}
	if len(result.Sources[0].Candidates) != 0 {
		t.Errorf("expected Candidates empty on failure, got %d", len(result.Sources[0].Candidates))
	}
}

func TestEnrich_ISBNSearchSynthesizesUnitCandidate(t *testing.T) {
	t.Parallel()

	provider := fakeProvider{
		name: "fake-isbn",
		byISBN: func(ctx context.Context, isbn string) (*BookMetadata, string, error) {
			return &BookMetadata{Title: "Exact Match", ISBN13: isbn}, "{}", nil
		},
	}
	enricher := NewEnricher(provider)
	result, err := enricher.Enrich(context.Background(), "9780000000002", "", "")
	if err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	src := result.Sources[0]
	if len(src.Candidates) != 1 {
		t.Fatalf("expected ISBN to synthesize one candidate, got %d", len(src.Candidates))
	}
	if src.Candidates[0].Confidence != 1.0 {
		t.Errorf("expected ISBN candidate confidence 1.0, got %v", src.Candidates[0].Confidence)
	}
	if src.Candidates[0].Reason != "isbn" {
		t.Errorf("expected ISBN candidate reason \"isbn\", got %q", src.Candidates[0].Reason)
	}
	if src.Metadata == nil || src.Metadata.Title != "Exact Match" {
		t.Errorf("expected Source.Metadata mirrored from ISBN result, got %+v", src.Metadata)
	}
}

func TestEnrich_VerifiedISBNWinsOverKeywordHit(t *testing.T) {
	t.Parallel()
	const isbn = "9780441172719"
	loc, _ := newLOCTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != isbn {
			t.Errorf("LOC search query = %q, want %q", r.URL.Query().Get("q"), isbn)
		}
		_, _ = w.Write([]byte(`{"results":[{"title":"Unverified edition","number_lccn":["12345"]}]}`))
	})
	openlibrary, _ := newOpenLibraryTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/isbn/"+isbn+".json" {
			t.Errorf("Open Library path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"key":"/books/OL123M","title":"Verified edition","isbn_10":["059309932X","0441172717"],"number_of_pages":412}`))
	})
	result, err := NewEnricher(loc, openlibrary).Enrich(context.Background(), isbn, "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := BookMetadata{Title: "Verified edition", ISBN10: "0441172717", ISBN13: isbn, PageCount: 412}
	merged := result.Merged
	if merged.Title != want.Title || merged.ISBN10 != want.ISBN10 || merged.ISBN13 != want.ISBN13 || merged.PageCount != want.PageCount || merged.LCCN != "" {
		t.Errorf("merged %+v, expected verified edition %+v", merged, want)
	}
	locCandidate, openLibraryCandidate := result.Sources[0].Candidates[0], result.Sources[1].Candidates[0]
	if locCandidate.Reason != "" || openLibraryCandidate.Reason != ReasonISBN || result.TopConfidence != 1.0 {
		t.Errorf("keyword reason %q, exact reason %q, confidence %v", locCandidate.Reason, openLibraryCandidate.Reason, result.TopConfidence)
	}

	fallback, err := NewEnricher(loc).Enrich(context.Background(), isbn, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !fallback.NeedsISBNReview || fallback.Merged.Title != "" || fallback.TopConfidence != 0 {
		t.Errorf("expected the keyword-only hit to require review, got %+v", fallback)
	}
	if got := fallback.Sources[0].Candidates[0].Metadata.Title; got != "Unverified edition" {
		t.Errorf("manual candidate title = %q, want unverified provider hit", got)
	}
	noCandidates, err := NewEnricher().Enrich(context.Background(), isbn, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if noCandidates.NeedsISBNReview {
		t.Errorf("an empty result should preserve the standard no-result behavior")
	}
}

func TestEnrich_UnverifiedRunnerCannotFillRequestedEdition(t *testing.T) {
	t.Parallel()
	verified := fakeProvider{
		name: "verified",
		byISBN: func(context.Context, string) (*BookMetadata, string, error) {
			return &BookMetadata{Title: "Verified edition", ISBN10: "0441172717"}, "", nil
		},
	}
	unverified := fakeProvider{
		name: "unverified",
		byISBN: func(context.Context, string) (*BookMetadata, string, error) {
			return &BookMetadata{Title: "Unverified edition", ISBN13: "9780441172718", PageCount: 512}, "", nil
		},
	}
	result, err := NewEnricher(unverified, verified).Enrich(context.Background(), "9780441172719", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if merged := result.Merged; merged.Title != "Verified edition" || merged.ISBN10 != "0441172717" ||
		merged.ISBN13 != "" || merged.PageCount != 0 {
		t.Errorf("merged result contains unverified evidence: %+v", merged)
	}
}

type enricherTestError struct{ msg string }

func (e *enricherTestError) Error() string { return e.msg }

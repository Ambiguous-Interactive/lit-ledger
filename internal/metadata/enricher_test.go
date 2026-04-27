package metadata

import (
	"context"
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
			return &BookMetadata{Title: "Recovered Title"}, "{}", nil
		},
	}

	enricher := NewEnricher(panicProvider, goodProvider)

	type enrichResult struct {
		result *EnrichmentResult
		err    error
	}
	resultCh := make(chan enrichResult, 1)
	go func() {
		result, err := enricher.Enrich(context.Background(), "9780000000001", "", "")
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
				{Metadata: BookMetadata{Title: "Top Match", ISBN13: "9780000000001"}, Confidence: 0.95, Reason: "original"},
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
	if result.Merged.ISBN13 != "9780000000001" {
		t.Fatalf("Merged.ISBN13 = %q, want %q", result.Merged.ISBN13, "9780000000001")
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

type enricherTestError struct{ msg string }

func (e *enricherTestError) Error() string { return e.msg }

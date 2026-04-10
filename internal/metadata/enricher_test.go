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
	byTitle func(ctx context.Context, title, author string) (*BookMetadata, string, error)
}

func (p fakeProvider) Name() string { return p.name }

func (p fakeProvider) SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error) {
	if p.byISBN == nil {
		return nil, "", nil
	}
	return p.byISBN(ctx, isbn)
}

func (p fakeProvider) SearchByTitle(ctx context.Context, title, author string) (*BookMetadata, string, error) {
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

package recommendations

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/llm"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// TestLLMProviderMetadata exercises the pure-metadata surface of
// LLMProvider. The richer embedding / similarity logic is exercised by the
// TestLLMProvider_Suggest_HappyPath test; there is no need to duplicate
// that here.
func TestLLMProviderMetadata(t *testing.T) {
	t.Parallel()
	client := llm.NewClient("http://127.0.0.1:0", "gen-model", "embed-model")
	p := NewLLMProvider(nil, nil, nil, nil, client)

	if p.ID() != LLMProviderID {
		t.Fatalf("ID()=%q want %q", p.ID(), LLMProviderID)
	}
	if p.DisplayName() == "" {
		t.Fatalf("DisplayName() empty")
	}
	caps := p.Capabilities()
	if len(caps) == 0 {
		t.Fatalf("Capabilities() empty")
	}
	if !HasCapability(p, CapSimilarToBook) {
		t.Fatalf("LLMProvider must declare CapSimilarToBook")
	}
}

// TestLLMProviderSuggestUnsupported confirms Suggest rejects the
// similar-to-user style request (zero BookID) with ErrUnsupported instead
// of silently returning nil — matching the Provider contract.
func TestLLMProviderSuggestUnsupported(t *testing.T) {
	t.Parallel()
	client := llm.NewClient("http://127.0.0.1:0", "gen-model", "embed-model")
	p := NewLLMProvider(nil, nil, nil, nil, client)

	_, err := p.Suggest(context.Background(), SuggestRequest{BookID: 0, Limit: 5})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Suggest(BookID=0) err=%v, want ErrUnsupported", err)
	}
}

// TestLLMProviderAvailableUnreachable asserts Available returns false when
// the Ollama host is unreachable. We deliberately point the client at a
// closed loopback port to avoid any real network dependency.
func TestLLMProviderAvailableUnreachable(t *testing.T) {
	t.Parallel()
	client := llm.NewClient("http://127.0.0.1:1", "gen-model", "embed-model")
	p := NewLLMProvider(nil, nil, nil, nil, client)

	if p.Available(context.Background()) {
		t.Fatalf("Available returned true for unreachable client")
	}
}

// TestResultFromRecommendation confirms the conversion helper populates
// the Provider-level Result shape from a persisted Recommendation.
func TestResultFromRecommendation(t *testing.T) {
	t.Parallel()
	rec := models.Recommendation{
		BookID:     7,
		Title:      "Refactoring",
		Author:     "Martin Fowler",
		Reason:     "because it's a classic",
		Confidence: 0.85,
		Source:     "llm",
	}
	r := ResultFromRecommendation(rec)
	if r.BookID != rec.BookID {
		t.Fatalf("BookID=%d want %d", r.BookID, rec.BookID)
	}
	if r.Title != rec.Title {
		t.Fatalf("Title=%q want %q", r.Title, rec.Title)
	}
	if len(r.Authors) != 1 || r.Authors[0] != rec.Author {
		t.Fatalf("Authors=%v want [%q]", r.Authors, rec.Author)
	}
	if r.Score != rec.Confidence {
		t.Fatalf("Score=%v want %v", r.Score, rec.Confidence)
	}
	if r.Source != rec.Source {
		t.Fatalf("Source=%q want %q", r.Source, rec.Source)
	}
}

// TestProviderContract enforces a per-provider sanity check: non-empty ID +
// DisplayName, at least one capability, and ErrUnsupported returned when
// asked for a capability the provider did not declare.
func TestProviderContract(t *testing.T) {
	t.Parallel()

	providers := []Provider{
		&fakeProvider{
			id:        "fake-no-similar-book",
			display:   "Fake (no similar-to-book)",
			caps:      []Capability{CapSimilarToUser},
			available: true,
			err:       ErrUnsupported,
		},
		&fakeProvider{
			id:        "fake-with-similar",
			display:   "Fake (with similar-to-book)",
			caps:      []Capability{CapSimilarToBook},
			available: true,
		},
	}

	for _, p := range providers {
		p := p
		t.Run(p.ID(), func(t *testing.T) {
			t.Parallel()
			if p.ID() == "" {
				t.Fatalf("ID() returned empty string")
			}
			if p.DisplayName() == "" {
				t.Fatalf("DisplayName() returned empty string")
			}
			if len(p.Capabilities()) == 0 {
				t.Fatalf("Capabilities() returned empty slice")
			}
			if !HasCapability(p, CapSimilarToBook) {
				_, err := p.Suggest(context.Background(), SuggestRequest{BookID: 1, Limit: 5})
				if !errors.Is(err, ErrUnsupported) {
					t.Fatalf("provider %q without CapSimilarToBook: Suggest err=%v, want ErrUnsupported", p.ID(), err)
				}
			}
		})
	}
}

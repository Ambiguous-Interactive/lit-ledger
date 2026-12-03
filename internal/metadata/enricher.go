package metadata

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"sort"
	"sync"
)

// providerResult holds the outcome of a single provider query. ISBN
// lookups synthesize a one-element candidate slice. Title lookups
// carry the provider's ranked top-K.
type providerResult struct {
	source     string
	candidates []Candidate
	rawData    string
	err        error
}

// Enricher orchestrates metadata fetching from multiple providers in parallel.
type Enricher struct {
	providers []Provider
	logger    *slog.Logger
}

// EnricherOption configures optional Enricher behavior.
type EnricherOption func(*Enricher)

// WithLogger wires a [*slog.Logger] into the Enricher. Nil leaves the
// default no-op logger in place.
func WithLogger(logger *slog.Logger) EnricherOption {
	return func(e *Enricher) {
		if logger != nil {
			e.logger = logger
		}
	}
}

// NewEnricher returns an Enricher that queries the given providers in the order
// specified. It panics if duplicate provider names are detected.
func NewEnricher(providers ...Provider) *Enricher {
	seen := make(map[string]bool, len(providers))
	for _, p := range providers {
		if seen[p.Name()] {
			panic(fmt.Sprintf("metadata: duplicate provider name: %s", p.Name()))
		}
		seen[p.Name()] = true
	}
	return &Enricher{
		providers: providers,
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// SetLogger overrides the default no-op logger. Pass nil to leave the
// existing logger in place. Exported so callers that constructed an
// Enricher via the variadic [NewEnricher] can still install a
// structured logger after construction.
func (e *Enricher) SetLogger(logger *slog.Logger) {
	if logger != nil {
		e.logger = logger
	}
}

// Enrich queries all providers in parallel using isbn, title, and author.
// If isbn is non-empty, SearchByISBN is used; otherwise SearchByTitle is used.
// Results are merged by confidence, with verified ISBN evidence breaking ties.
func (e *Enricher) Enrich(ctx context.Context, isbn, title, author string) (*EnrichmentResult, error) {
	if isbn == "" && title == "" {
		return nil, fmt.Errorf("enricher: at least isbn or title must be provided")
	}

	results := make(chan providerResult, len(e.providers))
	var wg sync.WaitGroup

	for _, prov := range e.providers {
		wg.Add(1)
		go func(p Provider) {
			providerName := "unknown-provider"
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					stack := debug.Stack()
					e.logger.Error("metadata enricher: recovered panic from provider",
						slog.String("provider", providerName),
						slog.Any("panic", r),
						slog.String("stack", string(stack)),
					)
					results <- providerResult{
						source: providerName,
						err:    fmt.Errorf("provider panic: %v", r),
					}
				}
			}()

			providerName = p.Name()
			results <- runProvider(ctx, p, providerName, isbn, title, author)
		}(prov)
	}

	go func() {
		wg.Wait()
		close(results)
	}()

	var sourceResults []SourceResult
	var hasCandidates, hasVerifiedISBN bool
	for r := range results {
		sr := SourceResult{
			Source:  r.source,
			RawData: r.rawData,
		}
		if r.err != nil {
			sr.Error = r.err.Error()
		}
		if len(r.candidates) > 0 {
			sr.Candidates = r.candidates
			top := r.candidates[0].Metadata
			sr.Metadata = &top
			hasCandidates = true
			hasVerifiedISBN = hasVerifiedISBN || r.candidates[0].Reason == ReasonISBN
		}
		sourceResults = append(sourceResults, sr)
	}

	// Sort source results by provider registration order so the response
	// shape is stable across runs and tests can index into it
	// deterministically. The merge below is order-independent (it ranks
	// by Confidence), so this only affects the on-the-wire ordering.
	providerIndex := make(map[string]int, len(e.providers))
	for i, p := range e.providers {
		providerIndex[p.Name()] = i
	}
	sort.SliceStable(sourceResults, func(i, j int) bool {
		return providerIndex[sourceResults[i].Source] < providerIndex[sourceResults[j].Source]
	})

	if isbn != "" && hasCandidates && !hasVerifiedISBN {
		return &EnrichmentResult{Sources: sourceResults, NeedsISBNReview: true}, nil
	}

	merged, topConf, contribSources, contribByField, coverCandidate := mergeBestCandidate(sourceResults)

	return &EnrichmentResult{
		Merged:              merged,
		Sources:             sourceResults,
		TopConfidence:       topConf,
		ContributingSources: contribSources,
		ContributingByField: contribByField,
		coverCandidate:      coverCandidate,
	}, nil
}

// runProvider invokes the appropriate Provider method based on whether
// isbn is set and normalises both shapes onto a Candidate slice. ISBN
// lookups retain their score, with ReasonISBN reserved for hits that verify
// the requested edition. Keyword search providers can return unverified hits.
func runProvider(ctx context.Context, p Provider, name, isbn, title, author string) providerResult {
	if isbn != "" {
		md, raw, err := p.SearchByISBN(ctx, isbn)
		pr := providerResult{source: name, rawData: raw, err: err}
		if md != nil {
			candidate := Candidate{Metadata: *md, Confidence: 1.0}
			if verifiesRequestedISBN(*md, isbn) {
				candidate.Reason = ReasonISBN
			}
			pr.candidates = []Candidate{candidate}
		}
		return pr
	}
	if title == "" {
		return providerResult{source: name}
	}
	cands, raw, err := p.SearchByTitle(ctx, title, author)
	return providerResult{
		source:     name,
		candidates: cands,
		rawData:    raw,
		err:        err,
	}
}

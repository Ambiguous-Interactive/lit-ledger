package metadata

import (
	"context"
	"fmt"
	"log"
	"runtime/debug"
	"strconv"
	"sync"
)

// providerResult holds the outcome of a single provider query. ISBN
// lookups synthesize a one-element candidate slice with confidence 1.0
// (ISBN is exact); title lookups carry the provider's ranked top-K.
type providerResult struct {
	source     string
	candidates []Candidate
	rawData    string
	err        error
}

// Enricher orchestrates metadata fetching from multiple providers in parallel.
type Enricher struct {
	providers []Provider
}

// NewEnricher returns an Enricher that queries the given providers in the order
// specified (first provider has highest merge priority). It panics if duplicate
// provider names are detected.
func NewEnricher(providers ...Provider) *Enricher {
	seen := make(map[string]bool, len(providers))
	for _, p := range providers {
		if seen[p.Name()] {
			panic(fmt.Sprintf("metadata: duplicate provider name: %s", p.Name()))
		}
		seen[p.Name()] = true
	}
	return &Enricher{providers: providers}
}

// Enrich queries all providers in parallel using isbn, title, and author.
// If isbn is non-empty, SearchByISBN is used; otherwise SearchByTitle is used.
// Results are merged with earlier providers taking priority.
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
					log.Print("metadata enricher: recovered panic from provider ", strconv.Quote(providerName), ": ", r, "\n", string(stack))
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
	orderedMetadata := make([]*BookMetadata, len(e.providers))
	providerIndex := make(map[string]int, len(e.providers))
	for i, p := range e.providers {
		providerIndex[p.Name()] = i
	}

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
			if idx, ok := providerIndex[r.source]; ok {
				orderedMetadata[idx] = &top
			}
		}
		sourceResults = append(sourceResults, sr)
	}

	merged := merge(orderedMetadata)

	return &EnrichmentResult{
		Merged:  merged,
		Sources: sourceResults,
	}, nil
}

// runProvider invokes the appropriate Provider method based on whether
// isbn is set and normalises both shapes onto a Candidate slice. ISBN
// hits are confidence 1.0 by convention because the lookup is exact.
func runProvider(ctx context.Context, p Provider, name, isbn, title, author string) providerResult {
	if isbn != "" {
		md, raw, err := p.SearchByISBN(ctx, isbn)
		pr := providerResult{source: name, rawData: raw, err: err}
		if md != nil {
			pr.candidates = []Candidate{{Metadata: *md, Confidence: 1.0, Reason: ReasonISBN}}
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

// merge combines metadata from multiple providers. Earlier entries in the slice
// have higher priority. For scalar fields, the first non-empty value wins.
// For slice fields, the longest slice wins.
func merge(metadatas []*BookMetadata) BookMetadata {
	var result BookMetadata

	for _, md := range metadatas {
		if md == nil {
			continue
		}
		if result.Title == "" {
			result.Title = md.Title
		}
		if result.Subtitle == "" {
			result.Subtitle = md.Subtitle
		}
		if result.Description == "" {
			result.Description = md.Description
		}
		if result.PublicationDate == "" {
			result.PublicationDate = md.PublicationDate
		}
		if result.Language == "" {
			result.Language = md.Language
		}
		if result.PageCount == 0 {
			result.PageCount = md.PageCount
		}
		if result.CoverURL == "" {
			result.CoverURL = md.CoverURL
		}
		if result.ISBN10 == "" {
			result.ISBN10 = md.ISBN10
		}
		if result.ISBN13 == "" {
			result.ISBN13 = md.ISBN13
		}
		if result.LCCN == "" {
			result.LCCN = md.LCCN
		}
		if result.OCLC == "" {
			result.OCLC = md.OCLC
		}
		if result.OpenLibraryID == "" {
			result.OpenLibraryID = md.OpenLibraryID
		}
		if result.GoogleID == "" {
			result.GoogleID = md.GoogleID
		}
		if len(md.Authors) > len(result.Authors) {
			result.Authors = md.Authors
		}
		if len(md.Publishers) > len(result.Publishers) {
			result.Publishers = md.Publishers
		}
		if len(md.Categories) > len(result.Categories) {
			result.Categories = md.Categories
		}
	}

	return result
}

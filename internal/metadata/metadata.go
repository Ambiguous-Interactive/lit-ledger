// Package metadata provides types and interfaces for fetching book metadata
// from external sources such as OpenLibrary, Google Books, and the Library of Congress.
package metadata

import "context"

const maxResponseBytes = 10 << 20 // 10 MiB

// BookMetadata holds enriched metadata fetched from an external source.
type BookMetadata struct {
	Title           string   `json:"title,omitempty"`
	Subtitle        string   `json:"subtitle,omitempty"`
	Description     string   `json:"description,omitempty"`
	Authors         []string `json:"authors,omitempty"`
	Publishers      []string `json:"publishers,omitempty"`
	PublicationDate string   `json:"publicationDate,omitempty"`
	Language        string   `json:"language,omitempty"`
	PageCount       int      `json:"pageCount,omitempty"`
	Categories      []string `json:"categories,omitempty"`
	CoverURL        string   `json:"coverUrl,omitempty"`
	ISBN10          string   `json:"isbn10,omitempty"`
	ISBN13          string   `json:"isbn13,omitempty"`
	LCCN            string   `json:"lccn,omitempty"`
	OCLC            string   `json:"oclc,omitempty"`
	OpenLibraryID   string   `json:"openLibraryId,omitempty"`
	GoogleID        string   `json:"googleId,omitempty"`
}

// SourceResult pairs results from a single provider with its raw JSON.
// Candidates carries the ranked top-K from a title search (or a one-element
// list from an ISBN search). Metadata mirrors Candidates[0].Metadata for
// callers that only want the top-1 — keeping the field maintains
// back-compat with the merge layer and the existing per-field UI.
type SourceResult struct {
	Source     string        `json:"source"`
	Metadata   *BookMetadata `json:"metadata,omitempty"`
	Candidates []Candidate   `json:"candidates,omitempty"`
	RawData    string        `json:"rawData,omitempty"`
	Error      string        `json:"error,omitempty"`
}

// EnrichmentResult aggregates results from all queried providers.
//
// Merged starts with the highest-confidence candidate from all providers.
// [mergeBestCandidate] uses compatible results to fill blank fields and
// prefers more complete lists. TopConfidence is the winning candidate's
// confidence (0 when no candidate can be merged); ContributingSources
// is the unique-by-first-appearance ordered list of source names whose
// values are present in Merged. ContributingByField maps a [BookMetadata]
// field name (matching the JSON tag — e.g. "title", "isbn13", "coverUrl")
// to the confidence of the candidate whose value landed in Merged for
// that field; the bulk-apply path consults this map under
// `confident-overwrite` strategy to decide whether a high-confidence
// contributor may replace a curated value.
type EnrichmentResult struct {
	Merged              BookMetadata       `json:"merged"`
	Sources             []SourceResult     `json:"sources"`
	TopConfidence       float64            `json:"topConfidence,omitempty"`
	ContributingSources []string           `json:"contributingSources,omitempty"`
	ContributingByField map[string]float64 `json:"contributingByField,omitempty"`
	// NeedsISBNReview identifies an ISBN lookup with candidates that could
	// only be returned for manual review.
	NeedsISBNReview bool `json:"-"`
	coverCandidate  *Candidate
}

// Provider fetches book metadata from an external source.
type Provider interface {
	// Name returns the provider identifier (matches metadata_sources.source CHECK constraint).
	Name() string
	// SearchByISBN looks up a book by ISBN (10 or 13). ISBN is precise
	// enough that providers return one-result-or-nothing; the candidate
	// fan-out used by SearchByTitle is unnecessary here.
	SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error)
	// SearchByTitle looks up a book by title and optional author and
	// returns up to MaxCandidates ranked Candidates sorted by
	// Confidence descending. Implementations MUST run the
	// querynorm.Variants cascade and call ScoreCandidate to populate
	// each Candidate's Confidence; on a full miss the returned error
	// MUST list every variant attempted.
	SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error)
}

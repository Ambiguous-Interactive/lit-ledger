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

// SourceResult pairs metadata from a single provider with its raw JSON.
type SourceResult struct {
	Source   string        `json:"source"`
	Metadata *BookMetadata `json:"metadata,omitempty"`
	RawData  string        `json:"rawData,omitempty"`
	Error    string        `json:"error,omitempty"`
}

// EnrichmentResult aggregates results from all queried providers.
type EnrichmentResult struct {
	Merged  BookMetadata   `json:"merged"`
	Sources []SourceResult `json:"sources"`
}

// Provider fetches book metadata from an external source.
type Provider interface {
	// Name returns the provider identifier (matches metadata_sources.source CHECK constraint).
	Name() string
	// SearchByISBN looks up a book by ISBN (10 or 13).
	SearchByISBN(ctx context.Context, isbn string) (*BookMetadata, string, error)
	// SearchByTitle looks up a book by title and optional author.
	SearchByTitle(ctx context.Context, title, author string) (*BookMetadata, string, error)
}

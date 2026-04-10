package services

import (
	"context"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/metadata"
	"github.com/wallstop/lit-ledger/internal/models"
)

// EnrichmentService provides business logic for metadata enrichment operations.
type EnrichmentService struct {
	enricher     *metadata.Enricher
	metadataRepo *db.MetadataRepository
	bookRepo     *db.BookRepository
	authorRepo   *db.AuthorRepository
}

// NewEnrichmentService returns an EnrichmentService backed by the given dependencies.
func NewEnrichmentService(enricher *metadata.Enricher, metadataRepo *db.MetadataRepository, bookRepo *db.BookRepository, authorRepo *db.AuthorRepository) *EnrichmentService {
	return &EnrichmentService{
		enricher:     enricher,
		metadataRepo: metadataRepo,
		bookRepo:     bookRepo,
		authorRepo:   authorRepo,
	}
}

// EnrichBook fetches metadata from all configured providers for the given book,
// stores the results in the database, and returns the enrichment result.
func (s *EnrichmentService) EnrichBook(ctx context.Context, bookID int64) (*metadata.EnrichmentResult, error) {
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
	}

	// Look for an ISBN identifier
	identifiers, err := s.metadataRepo.GetIdentifiersByBookID(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("fetching identifiers for book %d: %w", bookID, err)
	}

	var isbn string
	for _, ident := range identifiers {
		if ident.Type == "isbn13" || ident.Type == "isbn10" {
			isbn = ident.Value
			break
		}
	}

	// Determine first author (from book authors if available)
	var firstAuthor string
	authors, err := s.bookRepo.GetBookAuthors(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("fetching book authors: %w", err)
	}
	if len(authors) > 0 {
		author, err := s.authorRepo.GetByID(ctx, authors[0].AuthorID)
		if err == nil {
			firstAuthor = author.Name
		}
	}

	if isbn == "" && book.Title == "" {
		return nil, &ValidationError{Field: "book", Message: "book has no ISBN or title to search by"}
	}

	result, err := s.enricher.Enrich(ctx, isbn, book.Title, firstAuthor)
	if err != nil {
		return nil, fmt.Errorf("enriching book %d: %w", bookID, err)
	}

	// Atomically replace metadata sources
	var sources []*models.MetadataSource
	for _, sr := range result.Sources {
		if sr.Error != "" {
			continue
		}
		var externalID string
		if sr.Metadata != nil {
			switch sr.Source {
			case "openlibrary":
				externalID = sr.Metadata.OpenLibraryID
			case "google":
				externalID = sr.Metadata.GoogleID
			case "loc":
				externalID = sr.Metadata.LCCN
			}
		}
		src := &models.MetadataSource{
			BookID:     bookID,
			Source:     sr.Source,
			ExternalID: externalID,
			FetchedAt:  models.Now(),
			RawData:    sr.RawData,
		}
		sources = append(sources, src)
	}
	if err := s.metadataRepo.ReplaceSourcesByBookID(ctx, bookID, sources); err != nil {
		return nil, fmt.Errorf("replacing metadata sources for book %d: %w", bookID, err)
	}

	return result, nil
}

// GetEnrichmentSources returns the stored metadata sources for a book.
func (s *EnrichmentService) GetEnrichmentSources(ctx context.Context, bookID int64) ([]models.MetadataSource, error) {
	// Verify book exists
	if _, err := s.bookRepo.GetByID(ctx, bookID); err != nil {
		return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
	}
	return s.metadataRepo.GetSourcesByBookID(ctx, bookID)
}

// SearchMetadata performs a metadata search without storing results. At least
// isbn or title must be provided.
func (s *EnrichmentService) SearchMetadata(ctx context.Context, isbn, title, author string) (*metadata.EnrichmentResult, error) {
	if isbn == "" && title == "" {
		return nil, &ValidationError{Field: "query", Message: "at least isbn or title must be provided"}
	}
	result, err := s.enricher.Enrich(ctx, isbn, title, author)
	if err != nil {
		return nil, fmt.Errorf("searching metadata: %w", err)
	}
	return result, nil
}

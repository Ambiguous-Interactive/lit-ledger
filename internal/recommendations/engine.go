package recommendations

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// Source identifies a recommendation provider.
type Source string

const (
	SourceTasteDive Source = "tastedive"
	SourceAwards    Source = "awards"
	SourceLLM       Source = "llm"
	SourceEmbedding Source = "embedding"
	SourceAll       Source = "all"
)

// EngineResult represents a scored recommendation from the engine.
type EngineResult struct {
	Title  string  `json:"title"`
	Author string  `json:"author,omitempty"`
	Source string  `json:"source"`
	Score  float64 `json:"score"`
	Reason string  `json:"reason,omitempty"`
}

// Engine orchestrates multiple recommendation sources and deduplicates results.
type Engine struct {
	tasteDive  *TasteDiveClient
	cacheRepo  *db.RecommendationCacheRepository
	bookRepo   *db.BookRepository
	authorRepo *db.AuthorRepository
}

// NewEngine creates a new recommendation engine.
func NewEngine(
	tasteDive *TasteDiveClient,
	cacheRepo *db.RecommendationCacheRepository,
	bookRepo *db.BookRepository,
	authorRepo *db.AuthorRepository,
) *Engine {
	return &Engine{
		tasteDive:  tasteDive,
		cacheRepo:  cacheRepo,
		bookRepo:   bookRepo,
		authorRepo: authorRepo,
	}
}

// Recommend generates recommendations for a book from the specified source.
// If source is SourceAll, it queries all available providers.
func (e *Engine) Recommend(ctx context.Context, bookID int64, source Source, limit int) ([]EngineResult, error) {
	if limit <= 0 {
		limit = 20
	}

	// Build owned-titles set for dedup
	ownedTitles, err := e.getOwnedTitles(ctx)
	if err != nil {
		return nil, fmt.Errorf("building owned titles set: %w", err)
	}

	var results []EngineResult

	switch source {
	case SourceTasteDive:
		book, err := e.bookRepo.GetByID(ctx, bookID)
		if err != nil {
			return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
		}
		recs, err := e.fromTasteDive(ctx, book)
		if err != nil {
			return nil, err
		}
		results = recs
	case SourceAwards:
		results = e.fromAwards(ownedTitles, limit)
	case SourceAll:
		book, err := e.bookRepo.GetByID(ctx, bookID)
		if err != nil {
			return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
		}
		// Query all sources, merge results.
		if recs, err := e.fromTasteDive(ctx, book); err == nil {
			results = append(results, recs...)
		} else {
			log.Printf("TasteDive recommendation error: %v", err)
		}
		results = append(results, e.fromAwards(ownedTitles, limit)...)
		// Also include cached results from other sources.
		if cached, _, err := e.fromCache(ctx, bookID, limit, 0); err == nil {
			results = append(results, cached...)
		}
	default:
		return nil, fmt.Errorf("unknown source: %s", string(source))
	}

	// Deduplicate by normalized title
	results = dedup(results, ownedTitles)

	// Sort by score descending
	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	if len(results) > limit {
		results = results[:limit]
	}

	// Cache results
	for _, r := range results {
		entry := &models.RecommendationCacheEntry{
			BookID:            bookID,
			RecommendedTitle:  r.Title,
			RecommendedAuthor: r.Author,
			Source:            r.Source,
			Score:             r.Score,
			Reason:            r.Reason,
			FetchedAt:         models.Now(),
		}
		if err := e.cacheRepo.Upsert(ctx, entry); err != nil {
			log.Printf("caching recommendation: %v", err)
		}
	}

	return results, nil
}

// GetCachedRecommendations returns previously cached recommendations for a book.
func (e *Engine) GetCachedRecommendations(ctx context.Context, bookID int64, limit, offset int) ([]EngineResult, int, error) {
	return e.fromCache(ctx, bookID, limit, offset)
}

// DiscoverFromAwards returns award-winning books not already in the library.
func (e *Engine) DiscoverFromAwards(ctx context.Context, limit int) ([]EngineResult, error) {
	ownedTitles, err := e.getOwnedTitles(ctx)
	if err != nil {
		return nil, err
	}
	return e.fromAwards(ownedTitles, limit), nil
}

func (e *Engine) fromTasteDive(ctx context.Context, book *models.Book) ([]EngineResult, error) {
	if e.tasteDive == nil {
		return nil, nil
	}

	tdResults, err := e.tasteDive.SimilarBooks(ctx, book.Title, 20)
	if err != nil {
		return nil, fmt.Errorf("TasteDive query: %w", err)
	}

	results := make([]EngineResult, 0, len(tdResults))
	for _, r := range tdResults {
		results = append(results, EngineResult{
			Title:  r.Name,
			Source: string(SourceTasteDive),
			Score:  0.7, // TasteDive doesn't provide scores; use a reasonable default
			Reason: fmt.Sprintf("Similar to \"%s\" (via TasteDive)", book.Title),
		})
	}
	return results, nil
}

func (e *Engine) fromAwards(ownedTitles map[string]bool, limit int) []EngineResult {
	matches := AwardRecommendations(ownedTitles, limit)
	results := make([]EngineResult, 0, len(matches))
	for _, m := range matches {
		results = append(results, EngineResult{
			Title:  m.Book.Title,
			Author: m.Book.Author,
			Source: string(SourceAwards),
			Score:  0.6,
			Reason: fmt.Sprintf("%s winner (%d)", m.AwardName, m.Book.Year),
		})
	}
	return results
}

func (e *Engine) fromCache(ctx context.Context, bookID int64, limit, offset int) ([]EngineResult, int, error) {
	entries, total, err := e.cacheRepo.ListByBookID(ctx, bookID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	results := make([]EngineResult, 0, len(entries))
	for _, entry := range entries {
		results = append(results, EngineResult{
			Title:  entry.RecommendedTitle,
			Author: entry.RecommendedAuthor,
			Source: entry.Source,
			Score:  entry.Score,
			Reason: entry.Reason,
		})
	}
	return results, total, nil
}

func (e *Engine) getOwnedTitles(ctx context.Context) (map[string]bool, error) {
	const pageSize = 1000
	titles := make(map[string]bool)
	for offset := 0; ; offset += pageSize {
		books, _, err := e.bookRepo.List(ctx, pageSize, offset, db.BookFilter{})
		if err != nil {
			return nil, err
		}
		for _, b := range books {
			titles[strings.ToLower(b.Title)] = true
		}
		if len(books) < pageSize {
			break
		}
	}
	return titles, nil
}

// dedup removes duplicate recommendations by title, keeping the entry with
// the highest score, and excludes already-owned books.
func dedup(results []EngineResult, ownedTitles map[string]bool) []EngineResult {
	best := make(map[string]int) // key -> index in unique
	unique := make([]EngineResult, 0, len(results))
	for _, r := range results {
		key := strings.ToLower(r.Title)
		if ownedTitles[key] {
			continue
		}
		if idx, exists := best[key]; exists {
			if r.Score > unique[idx].Score {
				unique[idx] = r
			}
			continue
		}
		best[key] = len(unique)
		unique = append(unique, r)
	}
	return unique
}

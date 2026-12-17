package recommendations

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/llm"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// LLMProviderID is the stable registry key for the built-in LLM provider.
const LLMProviderID = "llm"

// LLMProvider implements Provider on top of the existing Ollama/embedding
// pipeline. The logic here was lifted verbatim from the original
// recommendation service; refactoring it into a Provider lets us register
// other engines (TasteDive, Goodreads, OpenLibrary) alongside it without
// forking the service.
type LLMProvider struct {
	embRepo    *db.EmbeddingRepository
	bookRepo   *db.BookRepository
	authorRepo *db.AuthorRepository
	tagRepo    *db.TagRepository
	llmClient  *llm.Client
}

// NewLLMProvider constructs the LLM provider. Every dependency is the same
// one RecommendationService already threads in; we simply pull them into a
// dedicated struct so the Provider method set has somewhere to hang.
func NewLLMProvider(
	embRepo *db.EmbeddingRepository,
	bookRepo *db.BookRepository,
	authorRepo *db.AuthorRepository,
	tagRepo *db.TagRepository,
	llmClient *llm.Client,
) *LLMProvider {
	return &LLMProvider{
		embRepo:    embRepo,
		bookRepo:   bookRepo,
		authorRepo: authorRepo,
		tagRepo:    tagRepo,
		llmClient:  llmClient,
	}
}

// BookRepo returns the book repository held by the provider. Exposed so
// RecommendationService can reuse the same repository for cross-cutting
// operations (EmbedAllBooks, Enhance, Generate) without maintaining a
// duplicate pointer.
func (p *LLMProvider) BookRepo() *db.BookRepository { return p.bookRepo }

// EmbRepo returns the embedding repository held by the provider.
func (p *LLMProvider) EmbRepo() *db.EmbeddingRepository { return p.embRepo }

// Client returns the underlying LLM client. Exposed so
// RecommendationService can drive Generate / Enhance prompts without
// re-implementing the request plumbing.
func (p *LLMProvider) Client() *llm.Client { return p.llmClient }

// ID returns the stable provider identifier.
func (p *LLMProvider) ID() string { return LLMProviderID }

// DisplayName returns the user-facing label shown in the engine switcher.
func (p *LLMProvider) DisplayName() string { return "AI (LLM)" }

// Capabilities enumerates what this provider implements. It currently only
// advertises similar-to-book; similar-to-user would require a different
// aggregation path and is left to a follow-up.
func (p *LLMProvider) Capabilities() []Capability {
	return []Capability{CapSimilarToBook}
}

// Available performs a lightweight ListModels call to confirm the Ollama
// host is reachable. The Engine wraps every registered Provider in an
// availabilityCache with a 30-second TTL, so repeated Providers() calls
// from /api/recommendations/providers do not fan out to a health check
// per request — the cache absorbs the hot path.
func (p *LLMProvider) Available(ctx context.Context) bool {
	if p == nil || p.llmClient == nil {
		return false
	}
	if _, err := p.llmClient.ListModels(ctx); err != nil {
		return false
	}
	return true
}

// Suggest returns the top-K cosine-similarity matches for the book in req.
// This is the same logic the legacy RecommendationService.FindSimilarBooks
// method used — preserved byte-for-byte so the existing tests and API
// responses keep working.
func (p *LLMProvider) Suggest(ctx context.Context, req SuggestRequest) ([]Result, error) {
	if !HasCapability(p, CapSimilarToBook) {
		return nil, ErrUnsupported
	}
	if req.BookID == 0 {
		return nil, ErrUnsupported
	}
	recs, err := p.FindSimilarBooks(ctx, req.BookID, req.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(recs))
	for _, rec := range recs {
		out = append(out, ResultFromRecommendation(rec))
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Legacy helpers: these are the exact functions that used to live on
// RecommendationService before the Provider refactor. RecommendationService
// now delegates to them so callers see no behavioural change.
// ---------------------------------------------------------------------------

// similarBook is the internal scoring struct used while ranking embeddings.
type similarBook struct {
	BookID     int64
	Similarity float64
}

// ResolveAuthorNames returns the display names for the authors of a book.
// Exported so RecommendationService can keep delegating.
func (p *LLMProvider) ResolveAuthorNames(ctx context.Context, bookID int64) ([]string, error) {
	bookAuthors, err := p.bookRepo.GetBookAuthors(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("getting book authors for book %d: %w", bookID, err)
	}
	names := make([]string, 0, len(bookAuthors))
	for _, ba := range bookAuthors {
		author, err := p.authorRepo.GetByID(ctx, ba.AuthorID)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				continue
			}
			return nil, fmt.Errorf("getting author %d: %w", ba.AuthorID, err)
		}
		names = append(names, author.Name)
	}
	return names, nil
}

// ResolveTagNames returns the display names for the tags of a book.
func (p *LLMProvider) ResolveTagNames(ctx context.Context, bookID int64) ([]string, error) {
	tagIDs, err := p.bookRepo.GetBookTags(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("getting book tags for book %d: %w", bookID, err)
	}
	names := make([]string, 0, len(tagIDs))
	for _, tagID := range tagIDs {
		tag, err := p.tagRepo.GetByID(ctx, tagID)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				continue
			}
			return nil, fmt.Errorf("getting tag %d: %w", tagID, err)
		}
		names = append(names, tag.Name)
	}
	return names, nil
}

// EmbedBook computes and stores the embedding for a single book.
func (p *LLMProvider) EmbedBook(ctx context.Context, bookID int64) error {
	book, err := p.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return fmt.Errorf("getting book %d: %w", bookID, err)
	}
	authorNames, err := p.ResolveAuthorNames(ctx, bookID)
	if err != nil {
		return fmt.Errorf("resolving authors for book %d: %w", bookID, err)
	}
	tagNames, err := p.ResolveTagNames(ctx, bookID)
	if err != nil {
		return fmt.Errorf("resolving tags for book %d: %w", bookID, err)
	}
	text := llm.BuildBookText(*book, authorNames, tagNames)
	vector, err := p.llmClient.Embed(ctx, text)
	if err != nil {
		return fmt.Errorf("embedding book %d: %w", bookID, err)
	}
	encoded, err := llm.EncodeEmbedding(vector)
	if err != nil {
		return fmt.Errorf("encoding embedding for book %d: %w", bookID, err)
	}
	now := models.Now()
	emb := &models.BookEmbedding{
		BookID:    bookID,
		Model:     p.llmClient.EmbedModel(),
		Embedding: encoded,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := p.embRepo.Upsert(ctx, emb); err != nil {
		return fmt.Errorf("storing embedding for book %d: %w", bookID, err)
	}
	return nil
}

// EmbedModelName returns the configured embedding model name.
func (p *LLMProvider) EmbedModelName() string {
	return p.llmClient.EmbedModel()
}

// EmbeddingStats returns the number of books that have an embedding stored
// for the currently configured model.
func (p *LLMProvider) EmbeddingStats(ctx context.Context) (int, error) {
	return p.embRepo.CountByModel(ctx, p.llmClient.EmbedModel())
}

// FindSimilarBooks returns books most similar to the given book based on
// embeddings. Returned as models.Recommendation (not Result) so the legacy
// RecommendationService method can delegate directly without re-wrapping.
func (p *LLMProvider) FindSimilarBooks(ctx context.Context, bookID int64, limit int) ([]models.Recommendation, error) {
	if limit <= 0 {
		limit = 5
	}
	model := p.llmClient.EmbedModel()

	targetEmb, err := p.embRepo.GetByBookID(ctx, bookID, model)
	if err != nil {
		return nil, fmt.Errorf("getting embedding for book %d: %w", bookID, err)
	}
	targetVector, err := llm.DecodeEmbedding(targetEmb.Embedding)
	if err != nil {
		return nil, fmt.Errorf("decoding embedding for book %d: %w", bookID, err)
	}

	allEmbs, err := p.embRepo.ListAll(ctx, model)
	if err != nil {
		return nil, fmt.Errorf("listing all embeddings: %w", err)
	}

	var similarities []similarBook
	for _, emb := range allEmbs {
		if emb.BookID == bookID {
			continue
		}
		vector, err := llm.DecodeEmbedding(emb.Embedding)
		if err != nil {
			continue
		}
		sim := llm.CosineSimilarity(targetVector, vector)
		similarities = append(similarities, similarBook{BookID: emb.BookID, Similarity: sim})
	}

	sort.Slice(similarities, func(i, j int) bool {
		return similarities[i].Similarity > similarities[j].Similarity
	})
	if len(similarities) > limit {
		similarities = similarities[:limit]
	}

	now := models.Now()
	var recs []models.Recommendation
	for _, sim := range similarities {
		book, err := p.bookRepo.GetByID(ctx, sim.BookID)
		if err != nil {
			continue
		}
		authorNames, _ := p.ResolveAuthorNames(ctx, sim.BookID)
		recs = append(recs, models.Recommendation{
			BookID:      bookID,
			Title:       book.Title,
			Author:      strings.Join(authorNames, ", "),
			Reason:      fmt.Sprintf("Similar to books in your library (%.0f%% match)", sim.Similarity*100),
			Confidence:  sim.Similarity,
			Source:      "embedding",
			GeneratedAt: now,
		})
	}
	return recs, nil
}

// Status returns the LLM connection status.
func (p *LLMProvider) Status(ctx context.Context) models.LLMStatus {
	status := models.LLMStatus{
		URL:         p.llmClient.BaseURLWithContext(ctx),
		ActiveModel: p.llmClient.Model(),
		EmbedModel:  p.llmClient.EmbedModel(),
	}
	modelList, err := p.llmClient.ListModels(ctx)
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Available = true
	status.Models = modelList
	return status
}

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/llm"
	"github.com/wallstop/lit-ledger/internal/models"
)

// ErrEmbeddingInProgress indicates an embed-all operation is already running.
var ErrEmbeddingInProgress = fmt.Errorf("embedding operation already in progress")

// RecommendationService provides book recommendations using LLM and embeddings.
type RecommendationService struct {
	recRepo    *db.RecommendationRepository
	embRepo    *db.EmbeddingRepository
	bookRepo   *db.BookRepository
	authorRepo *db.AuthorRepository
	tagRepo    *db.TagRepository
	llmClient  *llm.Client
	embedMu    sync.Mutex
	embedding  bool
}

// NewRecommendationService creates a new RecommendationService.
func NewRecommendationService(
	recRepo *db.RecommendationRepository,
	embRepo *db.EmbeddingRepository,
	bookRepo *db.BookRepository,
	authorRepo *db.AuthorRepository,
	tagRepo *db.TagRepository,
	llmClient *llm.Client,
) *RecommendationService {
	return &RecommendationService{
		recRepo:    recRepo,
		embRepo:    embRepo,
		bookRepo:   bookRepo,
		authorRepo: authorRepo,
		tagRepo:    tagRepo,
		llmClient:  llmClient,
	}
}

// similarBook holds a book ID and its similarity score during ranking.
type similarBook struct {
	BookID     int64
	Similarity float64
}

// Status returns the current LLM connection status.
func (s *RecommendationService) Status(ctx context.Context) models.LLMStatus {
	status := models.LLMStatus{
		URL:         s.llmClient.BaseURL(),
		ActiveModel: s.llmClient.Model(),
		EmbedModel:  s.llmClient.EmbedModel(),
	}

	modelList, err := s.llmClient.ListModels(ctx)
	if err != nil {
		status.Error = err.Error()
		return status
	}
	status.Available = true
	status.Models = modelList
	return status
}

// resolveAuthorNames returns the display names for the authors of a book.
func (s *RecommendationService) resolveAuthorNames(ctx context.Context, bookID int64) ([]string, error) {
	bookAuthors, err := s.bookRepo.GetBookAuthors(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("getting book authors for book %d: %w", bookID, err)
	}

	names := make([]string, 0, len(bookAuthors))
	for _, ba := range bookAuthors {
		author, err := s.authorRepo.GetByID(ctx, ba.AuthorID)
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

// resolveTagNames returns the display names for the tags of a book.
func (s *RecommendationService) resolveTagNames(ctx context.Context, bookID int64) ([]string, error) {
	tagIDs, err := s.bookRepo.GetBookTags(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("getting book tags for book %d: %w", bookID, err)
	}

	names := make([]string, 0, len(tagIDs))
	for _, tagID := range tagIDs {
		tag, err := s.tagRepo.GetByID(ctx, tagID)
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
func (s *RecommendationService) EmbedBook(ctx context.Context, bookID int64) error {
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return fmt.Errorf("getting book %d: %w", bookID, err)
	}

	authorNames, err := s.resolveAuthorNames(ctx, bookID)
	if err != nil {
		return fmt.Errorf("resolving authors for book %d: %w", bookID, err)
	}

	tagNames, err := s.resolveTagNames(ctx, bookID)
	if err != nil {
		return fmt.Errorf("resolving tags for book %d: %w", bookID, err)
	}

	text := llm.BuildBookText(*book, authorNames, tagNames)

	vector, err := s.llmClient.Embed(ctx, text)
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
		Model:     s.llmClient.EmbedModel(),
		Embedding: encoded,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if _, err := s.embRepo.Upsert(ctx, emb); err != nil {
		return fmt.Errorf("storing embedding for book %d: %w", bookID, err)
	}

	return nil
}

// EmbedAllBooks computes embeddings for all books that don't have one yet.
// Returns the number of books newly embedded.
func (s *RecommendationService) EmbedAllBooks(ctx context.Context) (int, error) {
	s.embedMu.Lock()
	if s.embedding {
		s.embedMu.Unlock()
		return 0, ErrEmbeddingInProgress
	}
	s.embedding = true
	s.embedMu.Unlock()
	defer func() {
		s.embedMu.Lock()
		s.embedding = false
		s.embedMu.Unlock()
	}()

	model := s.llmClient.EmbedModel()
	embedded := 0
	const pageSize = 100
	offset := 0

	for {
		if err := ctx.Err(); err != nil {
			return embedded, err
		}

		books, total, err := s.bookRepo.List(ctx, pageSize, offset, db.BookFilter{})
		if err != nil {
			return embedded, fmt.Errorf("listing books at offset %d: %w", offset, err)
		}

		for _, book := range books {
			if err := ctx.Err(); err != nil {
				return embedded, err
			}
			if _, err := s.embRepo.GetByBookID(ctx, book.ID, model); err == nil {
				continue
			}
			if err := s.EmbedBook(ctx, book.ID); err != nil {
				log.Printf("warning: failed to embed book %d: %v", book.ID, err)
				continue
			}
			embedded++
		}

		offset += pageSize
		if offset >= total || len(books) == 0 {
			break
		}
	}

	return embedded, nil
}

// EmbedModelName returns the configured embedding model name.
func (s *RecommendationService) EmbedModelName() string {
	return s.llmClient.EmbedModel()
}

// FindSimilarBooks returns books most similar to the given book based on embeddings.
func (s *RecommendationService) FindSimilarBooks(ctx context.Context, bookID int64, limit int) ([]models.Recommendation, error) {
	if limit <= 0 {
		limit = 5
	}

	model := s.llmClient.EmbedModel()

	// Get the target book's embedding
	targetEmb, err := s.embRepo.GetByBookID(ctx, bookID, model)
	if err != nil {
		return nil, fmt.Errorf("getting embedding for book %d: %w", bookID, err)
	}

	targetVector, err := llm.DecodeEmbedding(targetEmb.Embedding)
	if err != nil {
		return nil, fmt.Errorf("decoding embedding for book %d: %w", bookID, err)
	}

	// Get all embeddings and compute similarities
	allEmbs, err := s.embRepo.ListAll(ctx, model)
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
		similarities = append(similarities, similarBook{
			BookID:     emb.BookID,
			Similarity: sim,
		})
	}

	// Sort by similarity descending
	sort.Slice(similarities, func(i, j int) bool {
		return similarities[i].Similarity > similarities[j].Similarity
	})

	// Take top N
	if len(similarities) > limit {
		similarities = similarities[:limit]
	}

	// Convert to recommendations
	now := models.Now()
	var recs []models.Recommendation
	for _, sim := range similarities {
		book, err := s.bookRepo.GetByID(ctx, sim.BookID)
		if err != nil {
			continue
		}

		authorNames, _ := s.resolveAuthorNames(ctx, sim.BookID)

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

// GenerateRecommendations uses the LLM to generate book recommendations based on a book.
func (s *RecommendationService) GenerateRecommendations(ctx context.Context, bookID int64) ([]models.Recommendation, error) {
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("getting book %d: %w", bookID, err)
	}

	authorNames, _ := s.resolveAuthorNames(ctx, bookID)
	tagNames, _ := s.resolveTagNames(ctx, bookID)

	prompt := buildRecommendationPrompt(book.Title, strings.Join(authorNames, ", "), book.Description, tagNames)

	response, err := s.llmClient.Generate(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("generating recommendations for book %d: %w", bookID, err)
	}

	recs := parseRecommendationResponse(response, bookID)
	return recs, nil
}

// GenerateAndStoreRecommendations generates recommendations and persists them.
func (s *RecommendationService) GenerateAndStoreRecommendations(ctx context.Context, bookID int64) ([]models.Recommendation, error) {
	recs, err := s.GenerateRecommendations(ctx, bookID)
	if err != nil {
		return nil, err
	}

	// Clear previous LLM recommendations for this book
	if err := s.recRepo.DeleteByBookIDAndSource(ctx, bookID, "llm"); err != nil {
		return nil, fmt.Errorf("clearing old recommendations: %w", err)
	}

	for i := range recs {
		if _, err := s.recRepo.Create(ctx, &recs[i]); err != nil {
			return nil, fmt.Errorf("storing recommendation: %w", err)
		}
	}

	return recs, nil
}

// ListRecommendations returns stored recommendations for a book.
func (s *RecommendationService) ListRecommendations(ctx context.Context, bookID int64, includeDismissed bool) ([]models.Recommendation, error) {
	return s.recRepo.ListByBookID(ctx, bookID, includeDismissed)
}

// ListRecentRecommendations returns recent recommendations across all books.
func (s *RecommendationService) ListRecentRecommendations(ctx context.Context, limit, offset int) ([]models.Recommendation, int, error) {
	return s.recRepo.ListRecent(ctx, limit, offset)
}

// DismissRecommendation marks a recommendation as dismissed.
func (s *RecommendationService) DismissRecommendation(ctx context.Context, id int64) error {
	return s.recRepo.Dismiss(ctx, id)
}

// GetEmbeddingStats returns statistics about stored embeddings.
func (s *RecommendationService) GetEmbeddingStats(ctx context.Context) (int, error) {
	return s.embRepo.CountByModel(ctx, s.llmClient.EmbedModel())
}

// EnhanceBook uses the LLM to suggest metadata for a book.
func (s *RecommendationService) EnhanceBook(ctx context.Context, bookID int64) (*models.EnhancementResult, error) {
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("getting book %d: %w", bookID, err)
	}

	authorNames, _ := s.resolveAuthorNames(ctx, bookID)

	prompt := buildEnhancementPrompt(book.Title, strings.Join(authorNames, ", "), book.Description)

	response, err := s.llmClient.Generate(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("enhancing book %d: %w", bookID, err)
	}

	result := parseEnhancementResponse(response)
	return result, nil
}

func buildRecommendationPrompt(title, author, description string, tags []string) string {
	var sb strings.Builder
	sb.WriteString("Based on the following book, recommend 5 similar books that a reader might enjoy. ")
	sb.WriteString("Respond ONLY with a JSON array of objects, each with 'title', 'author', and 'reason' fields.\n\n")
	sb.WriteString(fmt.Sprintf("Book: %s", title))
	if author != "" {
		sb.WriteString(fmt.Sprintf(" by %s", author))
	}
	sb.WriteString("\n")
	if description != "" {
		sb.WriteString(fmt.Sprintf("Description: %s\n", description))
	}
	if len(tags) > 0 {
		sb.WriteString(fmt.Sprintf("Tags: %s\n", strings.Join(tags, ", ")))
	}
	sb.WriteString("\nRespond with ONLY valid JSON, no other text. Example format:\n")
	sb.WriteString(`[{"title": "Book Title", "author": "Author Name", "reason": "Why this book is similar"}]`)
	return sb.String()
}

func buildEnhancementPrompt(title, author, description string) string {
	var sb strings.Builder
	sb.WriteString("Analyze the following book and suggest metadata. ")
	sb.WriteString("Respond ONLY with a JSON object with optional fields: 'description', 'tags' (array of strings), 'categories' (array of strings), 'summary'.\n\n")
	sb.WriteString(fmt.Sprintf("Book: %s", title))
	if author != "" {
		sb.WriteString(fmt.Sprintf(" by %s", author))
	}
	sb.WriteString("\n")
	if description != "" {
		sb.WriteString(fmt.Sprintf("Current description: %s\n", description))
	}
	sb.WriteString("\nRespond with ONLY valid JSON, no other text.")
	return sb.String()
}

// llmRecommendation is used for JSON parsing of LLM responses.
type llmRecommendation struct {
	Title  string `json:"title"`
	Author string `json:"author"`
	Reason string `json:"reason"`
}

func parseRecommendationResponse(response string, bookID int64) []models.Recommendation {
	// Try to extract JSON from the response
	response = extractJSON(response)

	var parsed []llmRecommendation
	if err := json.Unmarshal([]byte(response), &parsed); err != nil {
		return nil
	}

	now := models.Now()
	recs := make([]models.Recommendation, 0, len(parsed))
	for i, p := range parsed {
		if p.Title == "" {
			continue
		}
		conf := 1.0 - float64(i)*0.1
		if conf < 0.1 {
			conf = 0.1
		}
		title := p.Title
		if len(title) > 500 {
			title = title[:500]
		}
		reason := p.Reason
		if len(reason) > 1000 {
			reason = reason[:1000]
		}
		author := p.Author
		if len(author) > 500 {
			author = author[:500]
		}
		recs = append(recs, models.Recommendation{
			BookID:      bookID,
			Title:       title,
			Author:      author,
			Reason:      reason,
			Confidence:  conf,
			Source:      "llm",
			GeneratedAt: now,
		})
	}
	return recs
}

func parseEnhancementResponse(response string) *models.EnhancementResult {
	response = extractJSON(response)

	var result models.EnhancementResult
	if err := json.Unmarshal([]byte(response), &result); err != nil {
		return &models.EnhancementResult{}
	}
	return &result
}

// extractJSON attempts to find and extract JSON content from a potentially
// decorated LLM response (which may include markdown code fences or prose).
func extractJSON(s string) string {
	s = strings.TrimSpace(s)

	// Strip markdown code fences
	if idx := strings.Index(s, "```json"); idx >= 0 {
		s = s[idx+7:]
		if end := strings.Index(s, "```"); end >= 0 {
			s = s[:end]
		}
	} else if idx := strings.Index(s, "```"); idx >= 0 {
		s = s[idx+3:]
		if end := strings.Index(s, "```"); end >= 0 {
			s = s[:end]
		}
	}

	s = strings.TrimSpace(s)

	// Try to find array or object start
	if arrStart := strings.Index(s, "["); arrStart >= 0 {
		if arrEnd := strings.LastIndex(s, "]"); arrEnd > arrStart {
			candidate := s[arrStart : arrEnd+1]
			if json.Valid([]byte(candidate)) {
				return candidate
			}
		}
	}
	if objStart := strings.Index(s, "{"); objStart >= 0 {
		if objEnd := strings.LastIndex(s, "}"); objEnd > objStart {
			candidate := s[objStart : objEnd+1]
			if json.Valid([]byte(candidate)) {
				return candidate
			}
		}
	}

	return s
}

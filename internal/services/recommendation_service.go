package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/llm"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/recommendations"
)

// ErrEmbeddingInProgress indicates an embed-all operation is already running.
var ErrEmbeddingInProgress = fmt.Errorf("embedding operation already in progress")

// RecommendationService orchestrates book recommendations across a set of
// registered providers. The built-in LLMProvider is registered eagerly into
// the shared recommendations.Engine; future providers (TasteDive,
// Goodreads, OpenLibrary) can call RegisterProvider to plug in.
//
// All of the legacy public methods (ListRecommendations, Status, EmbedBook,
// …) are preserved as pass-throughs so existing callers and tests keep
// working.
//
// Critically, the Engine is owned externally (constructed once in the
// router) and SHARED with the legacy /api/books/:id/discover handler.
// Registering a provider here makes it visible to that handler too, which
// is the whole point of the unification.
type RecommendationService struct {
	recRepo   *db.RecommendationRepository
	engine    *recommendations.Engine
	llm       *recommendations.LLMProvider
	embedMu   sync.Mutex
	embedding bool
	logger    *slog.Logger
}

// setLogger implements loggerSetter so [WithLogger] can wire a logger.
func (s *RecommendationService) setLogger(logger *slog.Logger) { s.logger = logger }

// NewRecommendationService constructs the service. The engine argument is
// the shared *recommendations.Engine owned by the router; the built-in
// LLMProvider is registered into that engine eagerly so every consumer
// (both the /api/recommendations/* and /api/books/:id/discover endpoints)
// sees the same provider set.
//
// If the engine already has an LLM provider registered the call is a
// no-op — this makes the constructor safe to invoke twice in tests.
func NewRecommendationService(
	engine *recommendations.Engine,
	recRepo *db.RecommendationRepository,
	embRepo *db.EmbeddingRepository,
	bookRepo *db.BookRepository,
	authorRepo *db.AuthorRepository,
	tagRepo *db.TagRepository,
	llmClient *llm.Client,
	opts ...Option,
) *RecommendationService {
	llmProvider := recommendations.NewLLMProvider(embRepo, bookRepo, authorRepo, tagRepo, llmClient)
	if _, already := engine.GetProvider(recommendations.LLMProviderID); !already {
		// Registration only fails on duplicate IDs / nil providers; we
		// guarded duplicates above, so an error here is a programming
		// bug — fail loudly.
		if err := engine.RegisterProvider(llmProvider); err != nil {
			panic(fmt.Errorf("registering builtin llm provider: %w", err))
		}
	}
	svc := &RecommendationService{
		recRepo: recRepo,
		engine:  engine,
		llm:     llmProvider,
		logger:  discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// RegisterProvider adds a custom provider to the shared engine. Mostly
// useful in tests (to inject a fake) and for future wiring that plugs in
// TasteDive / Goodreads / OpenLibrary.
func (s *RecommendationService) RegisterProvider(p recommendations.Provider) error {
	return s.engine.RegisterProvider(p)
}

// Providers returns the metadata for every registered provider, sorted by
// ID. Availability is probed via the engine's TTL-cached wrapper so the UI
// can grey out engines that are not ready without firing a health check on
// every request.
func (s *RecommendationService) Providers(ctx context.Context) []recommendations.ProviderInfo {
	return s.engine.Providers(ctx)
}

// Suggest dispatches req to the named provider via the shared engine.
func (s *RecommendationService) Suggest(ctx context.Context, engineID string, req recommendations.SuggestRequest) ([]recommendations.Result, error) {
	if req.BookID > 0 {
		if _, err := s.llmBookRepo().GetByID(ctx, req.BookID); err != nil {
			return nil, fmt.Errorf("fetching book %d: %w", req.BookID, err)
		}
	}
	return s.engine.Suggest(ctx, engineID, req)
}

// ---------------------------------------------------------------------------
// Legacy pass-through methods. These preserve the service's pre-refactor
// surface so every existing caller (HTTP handlers, tests, schedulers) keeps
// working. Each one now delegates to the built-in LLMProvider.
// ---------------------------------------------------------------------------

// Status returns the current LLM connection status.
func (s *RecommendationService) Status(ctx context.Context) models.LLMStatus {
	return s.llm.Status(ctx)
}

// EmbedBook computes and stores the embedding for a single book.
func (s *RecommendationService) EmbedBook(ctx context.Context, bookID int64) error {
	return s.llm.EmbedBook(ctx, bookID)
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

	model := s.llm.EmbedModelName()
	embedded := 0
	const pageSize = 100
	offset := 0
	bookRepo := s.llmBookRepo()
	embRepo := s.llmEmbRepo()

	for {
		if err := ctx.Err(); err != nil {
			return embedded, err
		}

		books, total, err := bookRepo.List(ctx, pageSize, offset, db.BookFilter{})
		if err != nil {
			return embedded, fmt.Errorf("listing books at offset %d: %w", offset, err)
		}

		for _, book := range books {
			if err := ctx.Err(); err != nil {
				return embedded, err
			}
			if _, err := embRepo.GetByBookID(ctx, book.ID, model); err == nil {
				continue
			}
			if err := s.llm.EmbedBook(ctx, book.ID); err != nil {
				s.logger.Warn("recommendation: failed to embed book",
					slog.Int64("book_id", book.ID),
					slog.Any("err", err),
				)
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

// llmBookRepo exposes the underlying book repository via the LLM provider.
// We keep this indirection because the LLM provider owns the dependency now;
// the accessor prevents a second field on the service.
func (s *RecommendationService) llmBookRepo() *db.BookRepository {
	return s.llm.BookRepo()
}

// llmEmbRepo exposes the underlying embedding repository via the LLM provider.
func (s *RecommendationService) llmEmbRepo() *db.EmbeddingRepository {
	return s.llm.EmbRepo()
}

// EmbedModelName returns the configured embedding model name.
func (s *RecommendationService) EmbedModelName() string {
	return s.llm.EmbedModelName()
}

// FindSimilarBooks returns books most similar to the given book based on
// embeddings. Preserved as the legacy entrypoint; the Provider-aware path
// is Suggest(ctx, "llm", …).
func (s *RecommendationService) FindSimilarBooks(ctx context.Context, bookID int64, limit int) ([]models.Recommendation, error) {
	if _, err := s.llmBookRepo().GetByID(ctx, bookID); err != nil {
		return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
	}
	return s.llm.FindSimilarBooks(ctx, bookID, limit)
}

// GenerateRecommendations uses the LLM to generate book recommendations
// based on a book.
func (s *RecommendationService) GenerateRecommendations(ctx context.Context, bookID int64) ([]models.Recommendation, error) {
	book, err := s.llmBookRepo().GetByID(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("getting book %d: %w", bookID, err)
	}

	authorNames, _ := s.llm.ResolveAuthorNames(ctx, bookID)
	tagNames, _ := s.llm.ResolveTagNames(ctx, bookID)

	prompt := buildRecommendationPrompt(book.Title, strings.Join(authorNames, ", "), book.Description, tagNames)

	response, err := s.llm.Client().Generate(ctx, prompt)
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

// ListRecommendations returns stored recommendations for a book, with the
// dismissed flag computed for the given user. When includeDismissed is false,
// rows dismissed by that user are excluded. Returns ErrNotFound when the
// parent book does not exist so the parent-scoped route returns 404.
func (s *RecommendationService) ListRecommendations(ctx context.Context, userID, bookID int64, includeDismissed bool) ([]models.Recommendation, error) {
	if _, err := s.llmBookRepo().GetByID(ctx, bookID); err != nil {
		return nil, fmt.Errorf("fetching book %d: %w", bookID, err)
	}
	return s.recRepo.ListByBookID(ctx, userID, bookID, includeDismissed)
}

// ListRecentRecommendations returns recent recommendations across all
// books that the given user has not dismissed. engine filters the result to
// rows persisted by that provider id; the sentinel values "" or AllProvidersID
// ("all") return every engine's contributions.
func (s *RecommendationService) ListRecentRecommendations(ctx context.Context, userID int64, limit, offset int, engine string) ([]models.Recommendation, int, error) {
	filter := strings.TrimSpace(engine)
	if filter == recommendations.AllProvidersID {
		filter = ""
	}
	return s.recRepo.ListRecent(ctx, userID, limit, offset, filter)
}

// ListRecentRecommendationsForPrincipal returns recent recommendations scoped
// to the principal's visible libraries unless the caller is an instance admin.
func (s *RecommendationService) ListRecentRecommendationsForPrincipal(ctx context.Context, principal *AuthPrincipal, limit, offset int, engine string) ([]models.Recommendation, int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	filter := strings.TrimSpace(engine)
	if filter == recommendations.AllProvidersID {
		filter = ""
	}
	if unrestricted {
		return s.recRepo.ListRecent(ctx, userID, limit, offset, filter)
	}
	return s.recRepo.ListRecentVisibleToUser(ctx, userID, limit, offset, filter)
}

// DismissRecommendation marks a recommendation as dismissed for the given user.
func (s *RecommendationService) DismissRecommendation(ctx context.Context, userID, id int64) error {
	return s.recRepo.Dismiss(ctx, userID, id)
}

// DismissRecommendationForPrincipal marks a recommendation as dismissed only
// when its source book is visible to the principal.
func (s *RecommendationService) DismissRecommendationForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) error {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if unrestricted {
		return s.recRepo.Dismiss(ctx, userID, id)
	}
	if _, err := s.recRepo.GetByIDVisibleToUser(ctx, userID, id); err != nil {
		return err
	}
	return s.recRepo.Dismiss(ctx, userID, id)
}

// GetEmbeddingStats returns statistics about stored embeddings.
func (s *RecommendationService) GetEmbeddingStats(ctx context.Context) (int, error) {
	return s.llm.EmbeddingStats(ctx)
}

// EnhanceBook uses the LLM to suggest metadata for a book.
func (s *RecommendationService) EnhanceBook(ctx context.Context, bookID int64) (*models.EnhancementResult, error) {
	book, err := s.llmBookRepo().GetByID(ctx, bookID)
	if err != nil {
		return nil, fmt.Errorf("getting book %d: %w", bookID, err)
	}

	authorNames, _ := s.llm.ResolveAuthorNames(ctx, bookID)

	prompt := buildEnhancementPrompt(book.Title, strings.Join(authorNames, ", "), book.Description)

	response, err := s.llm.Client().Generate(ctx, prompt)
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

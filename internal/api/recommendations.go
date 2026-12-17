package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/recommendations"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// RecommendationHandler handles LLM recommendation endpoints.
type RecommendationHandler struct {
	svc     *services.RecommendationService
	bookSvc *services.BookService
}

// NewRecommendationHandler creates a new RecommendationHandler.
func NewRecommendationHandler(svc *services.RecommendationService) *RecommendationHandler {
	requireNonNilDependency("NewRecommendationHandler", "RecommendationService", svc)
	return &RecommendationHandler{svc: svc}
}

// WithBookService wires library membership checks for book-scoped
// recommendation routes.
func (h *RecommendationHandler) WithBookService(bookSvc *services.BookService) *RecommendationHandler {
	h.bookSvc = bookSvc
	return h
}

// Status returns the LLM connection status.
func (h *RecommendationHandler) Status(c *echo.Context) error {
	status := h.svc.Status(c.Request().Context())
	return c.JSON(http.StatusOK, ItemResponse[models.LLMStatus]{Data: status})
}

// ListProviders returns metadata for every registered recommendation
// provider. Used by the frontend to render the engine switcher (tabs)
// above the Recommendations list.
func (h *RecommendationHandler) ListProviders(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	providers := h.svc.Providers(c.Request().Context())
	return c.JSON(http.StatusOK, ListResponse[recommendations.ProviderInfo]{
		Data: providers,
		Meta: unpagedListMetadata(len(providers)),
	})
}

// GetRecommendations returns stored recommendations for a book. When the
// request carries an ?engine=<id> query parameter the handler routes
// through the Provider registry instead, dispatching live to the named
// engine (or fanning out to every provider when engine=all). Without the
// parameter the legacy stored-recommendations path is preserved
// byte-for-byte.
func (h *RecommendationHandler) GetRecommendations(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.requireVisibleBook(c, principal, id); err != nil {
		return handleError(c, err)
	}

	// Engine dispatch fans out to live provider calls (LLM / external HTTP),
	// so validate `limit` strictly — silent-default on bad input would
	// amplify client mistakes into expensive provider traffic. This is
	// deliberately stricter than parsePagination's lenient semantics.
	if engine := c.QueryParam("engine"); engine != "" {
		if err := rejectOffsetParam(c); err != nil {
			return handleError(c, err)
		}
		limit := DefaultLimit
		if raw := c.QueryParam("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed <= 0 {
				return handleError(c, &services.ValidationError{
					Field: "limit",
					// `raw` is caller-supplied input; echoing it back to
					// name the rejected value is safe.
					Message: clientSafeMessage(fmt.Sprintf("must be a positive integer, got %q", raw)),
				})
			}
			limit = parsed
		}
		if limit > MaxLimit {
			limit = MaxLimit
		}
		results, err := h.svc.Suggest(c.Request().Context(), engine, recommendations.SuggestRequest{BookID: id, Limit: limit})
		if err != nil {
			return handleError(c, err)
		}
		if len(results) > limit {
			c.Logger().WarnContext(c.Request().Context(), fmt.Sprintf(
				"recommendation provider over-returned results: engine=%q limit=%d returned=%d (clamping at API boundary)",
				engine,
				limit,
				len(results),
			))
		}
		// Defence-in-depth: the engine already clamps to req.Limit, but the
		// handler re-enforces the bound via clampSlice so a future code
		// path that bypasses the engine (or a regression removing the
		// engine-level clamp) cannot silently violate the meta.limit
		// contract. clampSlice is unit-tested in isolation so this layer's
		// correctness does not depend on the engine doing its job.
		// Meta.Total tracks the slice the client actually received — there
		// is no "overall total" for live suggestions.
		results = clampSlice(results, limit)
		if results == nil {
			results = []recommendations.Result{}
		}
		return c.JSON(http.StatusOK, ListResponse[recommendations.Result]{
			Data: results,
			Meta: ListMetadata{Total: len(results), Limit: limit, Offset: 0},
		})
	}

	includeDismissed := c.QueryParam("include_dismissed") == "true"
	recs, err := h.svc.ListRecommendations(c.Request().Context(), principal.User.ID, id, includeDismissed)
	if err != nil {
		return handleError(c, err)
	}
	if recs == nil {
		recs = []models.Recommendation{}
	}

	return c.JSON(http.StatusOK, ItemResponse[[]models.Recommendation]{Data: recs})
}

// GenerateRecommendations triggers LLM recommendation generation for a book.
func (h *RecommendationHandler) GenerateRecommendations(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.requireEditableBook(c, principal, id); err != nil {
		return handleError(c, err)
	}

	recs, err := h.svc.GenerateAndStoreRecommendations(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	if recs == nil {
		recs = []models.Recommendation{}
	}

	return c.JSON(http.StatusCreated, ItemResponse[[]models.Recommendation]{Data: recs})
}

// FindSimilar returns similar books based on embeddings.
func (h *RecommendationHandler) FindSimilar(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.requireVisibleBook(c, principal, id); err != nil {
		return handleError(c, err)
	}

	recs, err := h.svc.FindSimilarBooks(c.Request().Context(), id, 5)
	if err != nil {
		return handleError(c, err)
	}
	if recs == nil {
		recs = []models.Recommendation{}
	}

	return c.JSON(http.StatusOK, ItemResponse[[]models.Recommendation]{Data: recs})
}

type embedResult struct {
	Status string `json:"status"`
}

// EmbedBook triggers embedding computation for a single book.
func (h *RecommendationHandler) EmbedBook(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.requireEditableBook(c, principal, id); err != nil {
		return handleError(c, err)
	}

	if err := h.svc.EmbedBook(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[embedResult]{Data: embedResult{Status: "embedded"}})
}

type embedAllResult struct {
	Status   string `json:"status"`
	Embedded int    `json:"embedded"`
}

// EmbedAllBooks triggers embedding computation for all books.
func (h *RecommendationHandler) EmbedAllBooks(c *echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), 10*time.Minute)
	defer cancel()
	count, err := h.svc.EmbedAllBooks(ctx)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[embedAllResult]{Data: embedAllResult{Status: "complete", Embedded: count}})
}

// DismissRecommendation marks a recommendation as dismissed.
func (h *RecommendationHandler) DismissRecommendation(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DismissRecommendationForPrincipal(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// ListRecent returns recent persisted recommendations, filtered by
// engine when the ?engine=<id> query parameter is supplied. Passing
// "all" or omitting the parameter returns cross-engine results. Engine
// ids match the `source` column stamped at persistence time (e.g.
// "llm", "tastedive", "awards").
func (h *RecommendationHandler) ListRecent(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	limit, offset := parsePagination(c)
	engine := c.QueryParam("engine")

	recs, total, err := h.svc.ListRecentRecommendationsForPrincipal(c.Request().Context(), principal, limit, offset, engine)
	if err != nil {
		return handleError(c, err)
	}
	if recs == nil {
		recs = []models.Recommendation{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.Recommendation]{
		Data: recs,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// EnhanceBook uses LLM to suggest metadata for a book.
func (h *RecommendationHandler) EnhanceBook(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if err := h.requireEditableBook(c, principal, id); err != nil {
		return handleError(c, err)
	}

	result, err := h.svc.EnhanceBook(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.EnhancementResult]{Data: *result})
}

func (h *RecommendationHandler) requireVisibleBook(c *echo.Context, principal *services.AuthPrincipal, bookID int64) error {
	if h.bookSvc == nil {
		return services.ErrForbidden
	}
	_, err := h.bookSvc.GetByIDForPrincipal(c.Request().Context(), principal, bookID)
	return err
}

func (h *RecommendationHandler) requireEditableBook(c *echo.Context, principal *services.AuthPrincipal, bookID int64) error {
	if h.bookSvc == nil {
		return services.ErrForbidden
	}
	_, err := h.bookSvc.RequireBookEditForPrincipal(c.Request().Context(), principal, bookID)
	return err
}

type embeddingStats struct {
	EmbeddedBooks int    `json:"embeddedBooks"`
	Model         string `json:"model"`
}

// EmbeddingStats returns statistics about stored embeddings.
func (h *RecommendationHandler) EmbeddingStats(c *echo.Context) error {
	count, err := h.svc.GetEmbeddingStats(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[embeddingStats]{Data: embeddingStats{
		EmbeddedBooks: count,
		Model:         h.svc.EmbedModelName(),
	}})
}

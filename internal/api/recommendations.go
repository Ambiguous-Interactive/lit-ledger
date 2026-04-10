package api

import (
	"context"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// RecommendationHandler handles LLM recommendation endpoints.
type RecommendationHandler struct {
	svc *services.RecommendationService
}

// NewRecommendationHandler creates a new RecommendationHandler.
func NewRecommendationHandler(svc *services.RecommendationService) *RecommendationHandler {
	requireNonNilDependency("NewRecommendationHandler", "RecommendationService", svc)
	return &RecommendationHandler{svc: svc}
}

// Status returns the LLM connection status.
func (h *RecommendationHandler) Status(c echo.Context) error {
	status := h.svc.Status(c.Request().Context())
	return c.JSON(http.StatusOK, ItemResponse[models.LLMStatus]{Data: status})
}

// GetRecommendations returns stored recommendations for a book.
func (h *RecommendationHandler) GetRecommendations(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	includeDismissed := c.QueryParam("include_dismissed") == "true"
	recs, err := h.svc.ListRecommendations(c.Request().Context(), id, includeDismissed)
	if err != nil {
		return handleError(c, err)
	}
	if recs == nil {
		recs = []models.Recommendation{}
	}

	return c.JSON(http.StatusOK, ItemResponse[[]models.Recommendation]{Data: recs})
}

// GenerateRecommendations triggers LLM recommendation generation for a book.
func (h *RecommendationHandler) GenerateRecommendations(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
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
func (h *RecommendationHandler) FindSimilar(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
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
func (h *RecommendationHandler) EmbedBook(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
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
func (h *RecommendationHandler) EmbedAllBooks(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), 10*time.Minute)
	defer cancel()
	count, err := h.svc.EmbedAllBooks(ctx)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[embedAllResult]{Data: embedAllResult{Status: "complete", Embedded: count}})
}

// DismissRecommendation marks a recommendation as dismissed.
func (h *RecommendationHandler) DismissRecommendation(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.DismissRecommendation(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// ListRecent returns recent recommendations across all books.
func (h *RecommendationHandler) ListRecent(c echo.Context) error {
	limit, offset := parsePagination(c)

	recs, total, err := h.svc.ListRecentRecommendations(c.Request().Context(), limit, offset)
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
func (h *RecommendationHandler) EnhanceBook(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	result, err := h.svc.EnhanceBook(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.EnhancementResult]{Data: *result})
}

type embeddingStats struct {
	EmbeddedBooks int    `json:"embeddedBooks"`
	Model         string `json:"model"`
}

// EmbeddingStats returns statistics about stored embeddings.
func (h *RecommendationHandler) EmbeddingStats(c echo.Context) error {
	count, err := h.svc.GetEmbeddingStats(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[embeddingStats]{Data: embeddingStats{
		EmbeddedBooks: count,
		Model:         h.svc.EmbedModelName(),
	}})
}

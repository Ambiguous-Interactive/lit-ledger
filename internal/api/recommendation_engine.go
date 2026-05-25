package api

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/recommendations"
)

// RecommendationEngineHandler handles HTTP requests for the multi-source recommendation engine.
type RecommendationEngineHandler struct {
	engine *recommendations.Engine
	books  *db.BookRepository
}

// NewRecommendationEngineHandler creates a new handler for engine-powered recommendations.
func NewRecommendationEngineHandler(engine *recommendations.Engine, books *db.BookRepository) *RecommendationEngineHandler {
	requireNonNilDependency("NewRecommendationEngineHandler", "Engine", engine)
	requireNonNilDependency("NewRecommendationEngineHandler", "BookRepository", books)
	return &RecommendationEngineHandler{engine: engine, books: books}
}

// Recommend returns recommendations for a book from the specified source(s).
func (h *RecommendationEngineHandler) Recommend(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	sourceStr := c.QueryParam("source")
	if sourceStr == "" {
		sourceStr = "all"
	}
	source := recommendations.Source(strings.ToLower(sourceStr))

	limit, offset, fetchLimit, err := parseWindowedPagination(c, MaxLimit, "recommendation_engine.recommend")
	if err != nil {
		return handleError(c, err)
	}
	if _, err := h.books.GetByID(c.Request().Context(), bookID); err != nil {
		return handleError(c, err)
	}

	results, err := h.engine.Recommend(c.Request().Context(), bookID, source, fetchLimit)
	if err != nil {
		return handleError(c, err)
	}
	if results == nil {
		results = []recommendations.EngineResult{}
	}
	pagedResults, meta := paginateSlice(results, limit, offset)

	return c.JSON(http.StatusOK, ListResponse[recommendations.EngineResult]{
		Data: pagedResults,
		Meta: meta,
	})
}

// DiscoverAwards returns award-winning books not in the library.
func (h *RecommendationEngineHandler) DiscoverAwards(c echo.Context) error {
	limit, offset, fetchLimit, err := parseWindowedPagination(c, MaxLimit, "recommendation_engine.discover_awards")
	if err != nil {
		return handleError(c, err)
	}

	results, err := h.engine.DiscoverFromAwards(c.Request().Context(), fetchLimit)
	if err != nil {
		return handleError(c, err)
	}
	if results == nil {
		results = []recommendations.EngineResult{}
	}
	pagedResults, meta := paginateSlice(results, limit, offset)

	return c.JSON(http.StatusOK, ListResponse[recommendations.EngineResult]{
		Data: pagedResults,
		Meta: meta,
	})
}

// GetCachedRecommendations returns cached recommendations for a book.
func (h *RecommendationEngineHandler) GetCachedRecommendations(c echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	if _, err := h.books.GetByID(c.Request().Context(), bookID); err != nil {
		return handleError(c, err)
	}
	limit, offset := parsePagination(c)

	results, total, err := h.engine.GetCachedRecommendations(c.Request().Context(), bookID, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if results == nil {
		results = []recommendations.EngineResult{}
	}

	c.Logger().Debugf(
		"cached recommendations page served: book_id=%d total=%d limit=%d offset=%d returned=%d",
		bookID,
		total,
		limit,
		offset,
		len(results),
	)

	return c.JSON(http.StatusOK, ListResponse[recommendations.EngineResult]{
		Data: results,
		Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

// ListAwards returns all available award lists.
func (h *RecommendationEngineHandler) ListAwards(c echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	lists := recommendations.AllAwardLists()

	type awardSummary struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		BookCount   int    `json:"bookCount"`
	}
	summaries := make([]awardSummary, 0, len(lists))
	for _, list := range lists {
		summaries = append(summaries, awardSummary{
			Name:        list.Name,
			Description: list.Description,
			BookCount:   len(list.Books),
		})
	}

	return c.JSON(http.StatusOK, ListResponse[awardSummary]{
		Data: summaries,
		Meta: unpagedListMetadata(len(summaries)),
	})
}

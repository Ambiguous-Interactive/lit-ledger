package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/recommendations"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// RecommendationEngineHandler handles HTTP requests for the multi-source recommendation engine.
type RecommendationEngineHandler struct {
	engine  *recommendations.Engine
	bookSvc *services.BookService
}

// NewRecommendationEngineHandler creates a new handler for engine-powered recommendations.
func NewRecommendationEngineHandler(engine *recommendations.Engine) *RecommendationEngineHandler {
	requireNonNilDependency("NewRecommendationEngineHandler", "Engine", engine)
	return &RecommendationEngineHandler{engine: engine}
}

// WithBookService wires library membership checks for book-scoped discovery.
func (h *RecommendationEngineHandler) WithBookService(bookSvc *services.BookService) *RecommendationEngineHandler {
	h.bookSvc = bookSvc
	return h
}

// Recommend returns recommendations for a book from the specified source(s).
func (h *RecommendationEngineHandler) Recommend(c *echo.Context) error {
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
	if err := h.requireVisibleBook(c, bookID); err != nil {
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
func (h *RecommendationEngineHandler) DiscoverAwards(c *echo.Context) error {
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
func (h *RecommendationEngineHandler) GetCachedRecommendations(c *echo.Context) error {
	bookID, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	if err := h.requireVisibleBook(c, bookID); err != nil {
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

	c.Logger().DebugContext(c.Request().Context(), fmt.Sprintf(
		"cached recommendations page served: book_id=%d total=%d limit=%d offset=%d returned=%d",
		bookID,
		total,
		limit,
		offset,
		len(results),
	))

	return c.JSON(http.StatusOK, ListResponse[recommendations.EngineResult]{
		Data: results,
		Meta: ListMetadata{Total: total, Limit: limit, Offset: offset},
	})
}

func (h *RecommendationEngineHandler) requireVisibleBook(c *echo.Context, bookID int64) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return err
	}
	if h.bookSvc == nil {
		return services.ErrForbidden
	}
	_, err = h.bookSvc.GetByIDForPrincipal(c.Request().Context(), principal, bookID)
	return err
}

// ListAwards returns all available award lists.
func (h *RecommendationEngineHandler) ListAwards(c *echo.Context) error {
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

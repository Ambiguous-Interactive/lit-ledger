package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// MetadataHandler handles HTTP requests for metadata enrichment.
type MetadataHandler struct {
	svc     *services.EnrichmentService
	bookSvc *services.BookService
}

// NewMetadataHandler returns a MetadataHandler backed by the given service.
func NewMetadataHandler(svc *services.EnrichmentService) *MetadataHandler {
	requireNonNilDependency("NewMetadataHandler", "EnrichmentService", svc)
	return &MetadataHandler{svc: svc}
}

// WithBookService wires library membership checks for book-scoped metadata
// endpoints.
func (h *MetadataHandler) WithBookService(bookSvc *services.BookService) *MetadataHandler {
	h.bookSvc = bookSvc
	return h
}

// EnrichBook triggers metadata enrichment for a book and returns the results.
func (h *MetadataHandler) EnrichBook(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if h.bookSvc == nil {
		return handleError(c, services.ErrForbidden)
	}
	if _, err := h.bookSvc.RequireBookEditForPrincipal(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}

	result, err := h.svc.EnrichBook(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[metadata.EnrichmentResult]{Data: *result})
}

// GetSources returns stored metadata sources for a book.
func (h *MetadataHandler) GetSources(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
	if h.bookSvc == nil {
		return handleError(c, services.ErrForbidden)
	}
	if _, err := h.bookSvc.GetByIDForPrincipal(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}

	sources, err := h.svc.GetEnrichmentSources(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	if sources == nil {
		sources = []models.MetadataSource{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.MetadataSource]{
		Data: sources,
		Meta: unpagedListMetadata(len(sources)),
	})
}

// SearchMetadata searches external providers for metadata without storing results.
func (h *MetadataHandler) SearchMetadata(c *echo.Context) error {
	isbn := c.QueryParam("isbn")
	title := c.QueryParam("title")
	author := c.QueryParam("author")

	result, err := h.svc.SearchMetadata(c.Request().Context(), isbn, title, author)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[metadata.EnrichmentResult]{Data: *result})
}

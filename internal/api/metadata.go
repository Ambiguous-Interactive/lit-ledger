package api

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/metadata"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// MetadataHandler handles HTTP requests for metadata enrichment.
type MetadataHandler struct {
	svc *services.EnrichmentService
}

// NewMetadataHandler returns a MetadataHandler backed by the given service.
func NewMetadataHandler(svc *services.EnrichmentService) *MetadataHandler {
	requireNonNilDependency("NewMetadataHandler", "EnrichmentService", svc)
	return &MetadataHandler{svc: svc}
}

// EnrichBook triggers metadata enrichment for a book and returns the results.
func (h *MetadataHandler) EnrichBook(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	result, err := h.svc.EnrichBook(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[metadata.EnrichmentResult]{Data: *result})
}

// GetSources returns stored metadata sources for a book.
func (h *MetadataHandler) GetSources(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	if err := rejectPaginationParams(c); err != nil {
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
func (h *MetadataHandler) SearchMetadata(c echo.Context) error {
	isbn := c.QueryParam("isbn")
	title := c.QueryParam("title")
	author := c.QueryParam("author")

	result, err := h.svc.SearchMetadata(c.Request().Context(), isbn, title, author)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[metadata.EnrichmentResult]{Data: *result})
}

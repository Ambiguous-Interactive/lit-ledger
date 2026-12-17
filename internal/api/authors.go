package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type createAuthorRequest struct {
	Name        string `json:"name"`
	SortName    string `json:"sortName"`
	Bio         string `json:"bio"`
	ExternalIDs string `json:"externalIds"`
}

type updateAuthorRequest = createAuthorRequest

// AuthorHandler handles HTTP requests for author resources.
type AuthorHandler struct {
	svc *services.AuthorService
}

// NewAuthorHandler returns an AuthorHandler backed by the given service.
func NewAuthorHandler(svc *services.AuthorService) *AuthorHandler {
	requireNonNilDependency("NewAuthorHandler", "AuthorService", svc)
	return &AuthorHandler{svc: svc}
}

// List returns a paginated list of authors.
func (h *AuthorHandler) List(c *echo.Context) error {
	limit, offset := parsePagination(c)
	authors, total, err := h.svc.List(c.Request().Context(), limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if authors == nil {
		authors = []models.Author{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Author]{
		Data: authors,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// Create inserts a new author and returns it.
func (h *AuthorHandler) Create(c *echo.Context) error {
	var req createAuthorRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	author := &models.Author{
		Name:        req.Name,
		SortName:    req.SortName,
		Bio:         req.Bio,
		ExternalIDs: req.ExternalIDs,
	}

	id, err := h.svc.Create(c.Request().Context(), author)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.Author]{Data: *created})
}

// GetByID returns a single author by ID.
func (h *AuthorHandler) GetByID(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	author, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Author]{Data: *author})
}

// Update modifies an existing author and returns the updated version.
func (h *AuthorHandler) Update(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	var req updateAuthorRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	author := &models.Author{
		ID:          id,
		Name:        req.Name,
		SortName:    req.SortName,
		Bio:         req.Bio,
		ExternalIDs: req.ExternalIDs,
	}

	if err := h.svc.Update(c.Request().Context(), author); err != nil {
		return handleError(c, err)
	}

	updated, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Author]{Data: *updated})
}

// Delete removes an author by ID.
func (h *AuthorHandler) Delete(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

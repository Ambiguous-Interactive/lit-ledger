package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type createTagRequest struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type updateTagRequest = createTagRequest

// TagHandler handles HTTP requests for tag resources.
type TagHandler struct {
	svc *services.TagService
}

// NewTagHandler returns a TagHandler backed by the given service.
func NewTagHandler(svc *services.TagService) *TagHandler {
	requireNonNilDependency("NewTagHandler", "TagService", svc)
	return &TagHandler{svc: svc}
}

// List returns all tags.
func (h *TagHandler) List(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	tags, err := h.svc.List(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if tags == nil {
		tags = []models.Tag{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Tag]{
		Data: tags,
		Meta: unpagedListMetadata(len(tags)),
	})
}

// Create inserts a new tag and returns it.
func (h *TagHandler) Create(c *echo.Context) error {
	var req createTagRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	tag := &models.Tag{
		Name:  req.Name,
		Color: req.Color,
	}

	id, err := h.svc.Create(c.Request().Context(), tag)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.Tag]{Data: *created})
}

// GetByID returns a single tag by ID.
func (h *TagHandler) GetByID(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	tag, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Tag]{Data: *tag})
}

// Update modifies an existing tag and returns the updated version.
func (h *TagHandler) Update(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	var req updateTagRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	tag := &models.Tag{
		ID:    id,
		Name:  req.Name,
		Color: req.Color,
	}

	if err := h.svc.Update(c.Request().Context(), tag); err != nil {
		return handleError(c, err)
	}

	updated, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Tag]{Data: *updated})
}

// Delete removes a tag by ID.
func (h *TagHandler) Delete(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

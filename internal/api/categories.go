package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type createCategoryRequest struct {
	Name     string `json:"name"`
	ParentID *int64 `json:"parentId"`
	Slug     string `json:"slug"`
}

// CategoryHandler handles HTTP requests for category resources.
type CategoryHandler struct {
	svc *services.CategoryService
}

// NewCategoryHandler returns a CategoryHandler backed by the given service.
func NewCategoryHandler(svc *services.CategoryService) *CategoryHandler {
	requireNonNilDependency("NewCategoryHandler", "CategoryService", svc)
	return &CategoryHandler{svc: svc}
}

// List returns all categories.
func (h *CategoryHandler) List(c *echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	categories, err := h.svc.List(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if categories == nil {
		categories = []models.Category{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Category]{
		Data: categories,
		Meta: unpagedListMetadata(len(categories)),
	})
}

// Create inserts a new category and returns it.
func (h *CategoryHandler) Create(c *echo.Context) error {
	var req createCategoryRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	category := &models.Category{
		Name:     req.Name,
		ParentID: req.ParentID,
		Slug:     req.Slug,
	}

	id, err := h.svc.Create(c.Request().Context(), category)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.Category]{Data: *created})
}

// GetByID returns a single category by ID.
func (h *CategoryHandler) GetByID(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	category, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Category]{Data: *category})
}

// Delete removes a category by ID.
func (h *CategoryHandler) Delete(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

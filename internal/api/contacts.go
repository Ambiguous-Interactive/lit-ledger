package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

type createContactRequest struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
	Address string `json:"address"`
	Notes   string `json:"notes"`
}

type updateContactRequest = createContactRequest

// ContactHandler handles HTTP requests for contact resources.
type ContactHandler struct {
	svc *services.ContactService
}

// NewContactHandler returns a ContactHandler backed by the given service.
func NewContactHandler(svc *services.ContactService) *ContactHandler {
	requireNonNilDependency("NewContactHandler", "ContactService", svc)
	return &ContactHandler{svc: svc}
}

// List returns a paginated list of contacts.
func (h *ContactHandler) List(c *echo.Context) error {
	limit, offset := parsePagination(c)
	contacts, total, err := h.svc.List(c.Request().Context(), limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if contacts == nil {
		contacts = []models.Contact{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Contact]{
		Data: contacts,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// Create inserts a new contact and returns it.
func (h *ContactHandler) Create(c *echo.Context) error {
	var req createContactRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	contact := &models.Contact{
		Name:    req.Name,
		Email:   req.Email,
		Phone:   req.Phone,
		Address: req.Address,
		Notes:   req.Notes,
	}

	id, err := h.svc.Create(c.Request().Context(), contact)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.Contact]{Data: *created})
}

// GetByID returns a single contact by ID.
func (h *ContactHandler) GetByID(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	contact, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Contact]{Data: *contact})
}

// Update modifies an existing contact and returns the updated version.
func (h *ContactHandler) Update(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	var req updateContactRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	contact := &models.Contact{
		ID:      id,
		Name:    req.Name,
		Email:   req.Email,
		Phone:   req.Phone,
		Address: req.Address,
		Notes:   req.Notes,
	}

	if err := h.svc.Update(c.Request().Context(), contact); err != nil {
		return handleError(c, err)
	}

	updated, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Contact]{Data: *updated})
}

// Delete removes a contact by ID.
func (h *ContactHandler) Delete(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.Delete(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

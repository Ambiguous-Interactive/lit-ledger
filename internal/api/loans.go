package api

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

type createLoanRequest struct {
	BookInstanceID     int64            `json:"bookInstanceId"`
	ContactID          int64            `json:"contactId"`
	Type               string           `json:"type"`
	ExpectedReturnDate *models.UnixTime `json:"expectedReturnDate"`
	Notes              string           `json:"notes"`
}

// LoanHandler handles HTTP requests for loan resources.
type LoanHandler struct {
	svc *services.LoanService
}

// NewLoanHandler returns a LoanHandler backed by the given service.
func NewLoanHandler(svc *services.LoanService) *LoanHandler {
	requireNonNilDependency("NewLoanHandler", "LoanService", svc)
	return &LoanHandler{svc: svc}
}

// ListActive returns all loans that have not been returned.
func (h *LoanHandler) ListActive(c echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	loans, err := h.svc.ListActive(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if loans == nil {
		loans = []models.Loan{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Loan]{
		Data: loans,
		Meta: unpagedListMetadata(len(loans)),
	})
}

// Create inserts a new loan and returns it.
func (h *LoanHandler) Create(c echo.Context) error {
	var req createLoanRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	loan := &models.Loan{
		BookInstanceID:     req.BookInstanceID,
		ContactID:          req.ContactID,
		Type:               req.Type,
		ExpectedReturnDate: req.ExpectedReturnDate,
		Notes:              req.Notes,
	}

	id, err := h.svc.Create(c.Request().Context(), loan)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.Loan]{Data: *created})
}

// GetByID returns a single loan by ID.
func (h *LoanHandler) GetByID(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	loan, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Loan]{Data: *loan})
}

// Return marks a loan as returned.
func (h *LoanHandler) Return(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.Return(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	loan, err := h.svc.GetByID(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Loan]{Data: *loan})
}

// ListByContact returns all loans for a given contact.
func (h *LoanHandler) ListByContact(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}

	loans, err := h.svc.ListByContact(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}
	if loans == nil {
		loans = []models.Loan{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.Loan]{
		Data: loans,
		Meta: unpagedListMetadata(len(loans)),
	})
}

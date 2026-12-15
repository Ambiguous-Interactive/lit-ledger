package api

import (
	"net/http"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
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

// WithBookService wires library membership checks for book-scoped loan routes.
func (h *LoanHandler) WithBookService(bookSvc *services.BookService) *LoanHandler {
	h.svc.WithBookService(bookSvc)
	return h
}

// ListActive returns a paginated page of loans that have not been returned.
//
// Accepts the standard `?limit=` and `?offset=` query params (parsed via
// parsePagination, which clamps to [1, MaxLimit] and [0, ∞)). The dashboard
// "Active Loans" count card calls this endpoint with `?limit=1` purely to
// read meta.total without paying for a full payload, and the "Recent Loans"
// strip uses `?limit=5` to render the most recent active loans — both rely
// on the SQL-level pagination delivered by the repository.
func (h *LoanHandler) ListActive(c *echo.Context) error {
	limit, offset := parsePagination(c)
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	loans, total, err := h.svc.ListActiveForPrincipal(c.Request().Context(), principal, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if loans == nil {
		loans = []models.Loan{}
	}
	return c.JSON(http.StatusOK, ListResponse[models.Loan]{
		Data: loans,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// Create inserts a new loan and returns it.
func (h *LoanHandler) Create(c *echo.Context) error {
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}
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

	id, err := h.svc.CreateForPrincipal(c.Request().Context(), principal, loan)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.svc.GetByIDForPrincipal(c.Request().Context(), principal, id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusCreated, ItemResponse[models.Loan]{Data: *created})
}

// GetByID returns a single loan by ID.
func (h *LoanHandler) GetByID(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	loan, err := h.svc.GetByIDForPrincipal(c.Request().Context(), principal, id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Loan]{Data: *loan})
}

// Return marks a loan as returned.
func (h *LoanHandler) Return(c *echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}
	principal, err := requireAuthenticatedPrincipal(c)
	if err != nil {
		return handleError(c, err)
	}

	if err := h.svc.ReturnForPrincipal(c.Request().Context(), principal, id); err != nil {
		return handleError(c, err)
	}

	loan, err := h.svc.GetByIDForPrincipal(c.Request().Context(), principal, id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.Loan]{Data: *loan})
}

// ListByContact returns all loans for a given contact.
func (h *LoanHandler) ListByContact(c *echo.Context) error {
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

	loans, err := h.svc.ListByContactForPrincipal(c.Request().Context(), principal, id)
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

// ListByBook returns all loans for instances of a given book.
func (h *LoanHandler) ListByBook(c *echo.Context) error {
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

	loans, err := h.svc.ListByBookForPrincipal(c.Request().Context(), principal, id)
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

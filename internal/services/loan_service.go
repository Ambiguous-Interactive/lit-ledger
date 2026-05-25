package services

import (
	"context"
	"strconv"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// LoanService provides business logic for loan operations.
type LoanService struct {
	repo     *db.LoanRepository
	books    *db.BookRepository
	contacts *db.ContactRepository
	// bus is optional; when non-nil, mutating methods publish a generic
	// event on [eventbus.TopicLoans].
	bus *eventbus.Bus
}

// NewLoanService returns a LoanService backed by the given repositories.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so create/update/return emit realtime events.
func NewLoanService(repo *db.LoanRepository, books *db.BookRepository, contacts *db.ContactRepository, opts ...Option) *LoanService {
	svc := &LoanService{repo: repo, books: books, contacts: contacts}
	applyOptions(svc, opts)
	return svc
}

// setBus implements busSetter so [WithBus] can attach an event bus.
func (s *LoanService) setBus(bus *eventbus.Bus) { s.bus = bus }

// Create validates the loan and inserts it, returning the new ID.
func (s *LoanService) Create(ctx context.Context, loan *models.Loan) (int64, error) {
	if loan.BookInstanceID <= 0 {
		return 0, &ValidationError{Field: "bookInstanceId", Message: "must be greater than zero"}
	}
	if loan.ContactID <= 0 {
		return 0, &ValidationError{Field: "contactId", Message: "must be greater than zero"}
	}
	if loan.Type != "lend" && loan.Type != "give" && loan.Type != "borrow" {
		return 0, &ValidationError{Field: "type", Message: "must be one of: lend, give, borrow"}
	}
	id, err := s.repo.Create(ctx, loan)
	if err != nil {
		return 0, err
	}
	s.publishLoanEvent(ctx, eventbus.ActionCreated, id)
	return id, nil
}

// GetByID retrieves a single loan by ID.
func (s *LoanService) GetByID(ctx context.Context, id int64) (*models.Loan, error) {
	return s.repo.GetByID(ctx, id)
}

// ListByContact retrieves all loans for a given contact.
func (s *LoanService) ListByContact(ctx context.Context, contactID int64) ([]models.Loan, error) {
	// Verify contact exists
	if _, err := s.contacts.GetByID(ctx, contactID); err != nil {
		return nil, err
	}
	return s.repo.ListByContact(ctx, contactID)
}

// ListByBook retrieves all loans attached to instances of a book.
func (s *LoanService) ListByBook(ctx context.Context, bookID int64) ([]models.Loan, error) {
	// Verify book exists so callers can distinguish a missing book from
	// an existing book with no loan history.
	if _, err := s.books.GetByID(ctx, bookID); err != nil {
		return nil, err
	}
	return s.repo.ListByBook(ctx, bookID)
}

// ListActive retrieves a page of active loans (those without an
// actual_return_date) along with the total active-loan count. limit / offset
// are forwarded to the repository, which clamps them to safe bounds.
func (s *LoanService) ListActive(ctx context.Context, limit, offset int) ([]models.Loan, int, error) {
	return s.repo.ListActive(ctx, limit, offset)
}

// Return marks a loan as returned using the current time.
func (s *LoanService) Return(ctx context.Context, id int64) error {
	if err := s.repo.Return(ctx, id, models.Now()); err != nil {
		return err
	}
	// A successful Return is a state transition, not a new resource;
	// surface it as ActionUpdated so consumers re-fetch the row and see
	// the populated actual_return_date. Loans that close via Return
	// continue to live in the database (history), so deletion semantics
	// would be misleading.
	s.publishLoanEvent(ctx, eventbus.ActionUpdated, id)
	return nil
}

// publishLoanEvent emits a per-resource loan event with both list and
// detail TanStack Query cache keys for invalidation.
func (s *LoanService) publishLoanEvent(ctx context.Context, action string, id int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicLoans,
		action,
		eventbus.WithResource("loan", idStr),
		eventbus.WithInvalidate(
			[]string{"loans"},
			[]string{"loans", idStr},
		),
	)
	s.bus.Publish(ctx, evt)
}

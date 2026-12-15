package services

import (
	"context"
	"strconv"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// LoanService provides business logic for loan operations.
type LoanService struct {
	repo     *db.LoanRepository
	books    *db.BookRepository
	bookSvc  *BookService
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

// WithBookService wires principal-aware book visibility and edit checks.
func (s *LoanService) WithBookService(bookSvc *BookService) *LoanService {
	s.bookSvc = bookSvc
	return s
}

// Create validates the loan and inserts it, returning the new ID.
func (s *LoanService) Create(ctx context.Context, loan *models.Loan) (int64, error) {
	if err := validateLoan(loan); err != nil {
		return 0, err
	}
	return s.createValidated(ctx, loan)
}

// CreateForPrincipal validates and creates a loan only when the principal can
// edit the library that owns the loaned book instance.
func (s *LoanService) CreateForPrincipal(ctx context.Context, principal *AuthPrincipal, loan *models.Loan) (int64, error) {
	if err := validateLoan(loan); err != nil {
		return 0, err
	}
	if err := s.requireBookInstanceEditForPrincipal(ctx, principal, loan.BookInstanceID); err != nil {
		return 0, err
	}
	return s.createValidated(ctx, loan)
}

func (s *LoanService) createValidated(ctx context.Context, loan *models.Loan) (int64, error) {
	id, err := s.repo.Create(ctx, loan)
	if err != nil {
		return 0, err
	}
	s.publishLoanEvent(ctx, eventbus.ActionCreated, id)
	return id, nil
}

func validateLoan(loan *models.Loan) error {
	if loan == nil {
		return &ValidationError{Field: "body", Message: "loan is required"}
	}
	if loan.BookInstanceID <= 0 {
		return &ValidationError{Field: "bookInstanceId", Message: "must be greater than zero"}
	}
	if loan.ContactID <= 0 {
		return &ValidationError{Field: "contactId", Message: "must be greater than zero"}
	}
	if loan.Type != "lend" && loan.Type != "give" && loan.Type != "borrow" {
		return &ValidationError{Field: "type", Message: "must be one of: lend, give, borrow"}
	}
	return nil
}

// GetByID retrieves a single loan by ID.
func (s *LoanService) GetByID(ctx context.Context, id int64) (*models.Loan, error) {
	return s.repo.GetByID(ctx, id)
}

// GetByIDForPrincipal retrieves a loan only when the principal can view its
// parent book.
func (s *LoanService) GetByIDForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) (*models.Loan, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if unrestricted {
		return s.repo.GetByID(ctx, id)
	}
	return s.repo.GetByIDVisibleToUser(ctx, id, userID)
}

// ListByContact retrieves all loans for a given contact.
func (s *LoanService) ListByContact(ctx context.Context, contactID int64) ([]models.Loan, error) {
	// Verify contact exists
	if _, err := s.contacts.GetByID(ctx, contactID); err != nil {
		return nil, err
	}
	return s.repo.ListByContact(ctx, contactID)
}

// ListByContactForPrincipal retrieves loans for a contact, scoped to books the
// principal can view.
func (s *LoanService) ListByContactForPrincipal(ctx context.Context, principal *AuthPrincipal, contactID int64) ([]models.Loan, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if _, err := s.contacts.GetByID(ctx, contactID); err != nil {
		return nil, err
	}
	if unrestricted {
		return s.repo.ListByContact(ctx, contactID)
	}
	return s.repo.ListByContactVisibleToUser(ctx, contactID, userID)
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

// ListByBookForPrincipal retrieves all loans attached to a book the principal
// can view.
func (s *LoanService) ListByBookForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) ([]models.Loan, error) {
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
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

// ListActiveForPrincipal retrieves active loans scoped to books the principal
// can view.
func (s *LoanService) ListActiveForPrincipal(ctx context.Context, principal *AuthPrincipal, limit, offset int) ([]models.Loan, int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	if unrestricted {
		return s.repo.ListActive(ctx, limit, offset)
	}
	return s.repo.ListActiveVisibleToUser(ctx, userID, limit, offset)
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

// ReturnForPrincipal marks a loan as returned only when the principal can edit
// the loan's parent book.
func (s *LoanService) ReturnForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) error {
	_, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if unrestricted {
		return s.Return(ctx, id)
	}
	if err := s.requireLoanEditForPrincipal(ctx, principal, id); err != nil {
		return err
	}
	return s.Return(ctx, id)
}

func (s *LoanService) requireBookVisibleForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) error {
	bookSvc, err := s.principalBookService()
	if err != nil {
		return err
	}
	_, err = bookSvc.GetByIDForPrincipal(ctx, principal, bookID)
	return err
}

func (s *LoanService) requireBookEditForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) error {
	bookSvc, err := s.principalBookEditService(principal)
	if err != nil {
		return err
	}
	_, err = bookSvc.RequireBookEditForPrincipal(ctx, principal, bookID)
	return err
}

func (s *LoanService) requireBookInstanceEditForPrincipal(ctx context.Context, principal *AuthPrincipal, bookInstanceID int64) error {
	bookSvc, err := s.principalBookEditService(principal)
	if err != nil {
		return err
	}
	bookID, err := s.repo.GetBookIDByBookInstanceID(ctx, bookInstanceID)
	if err != nil {
		return err
	}
	_, err = bookSvc.RequireBookEditForPrincipal(ctx, principal, bookID)
	return err
}

func (s *LoanService) requireLoanEditForPrincipal(ctx context.Context, principal *AuthPrincipal, loanID int64) error {
	bookSvc, err := s.principalBookEditService(principal)
	if err != nil {
		return err
	}
	bookID, err := s.repo.GetBookIDByLoanID(ctx, loanID)
	if err != nil {
		return err
	}
	_, err = bookSvc.RequireBookEditForPrincipal(ctx, principal, bookID)
	return err
}

func (s *LoanService) principalBookService() (*BookService, error) {
	if s.bookSvc == nil {
		return nil, ErrForbidden
	}
	return s.bookSvc, nil
}

func (s *LoanService) principalBookEditService(principal *AuthPrincipal) (*BookService, error) {
	bookSvc, err := s.principalBookService()
	if err != nil {
		return nil, err
	}
	_, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if !unrestricted && bookSvc.membershipRepo == nil {
		return nil, ErrForbidden
	}
	return bookSvc, nil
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

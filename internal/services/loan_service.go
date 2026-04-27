package services

import (
	"context"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// LoanService provides business logic for loan operations.
type LoanService struct {
	repo     *db.LoanRepository
	contacts *db.ContactRepository
}

// NewLoanService returns a LoanService backed by the given repositories.
func NewLoanService(repo *db.LoanRepository, contacts *db.ContactRepository) *LoanService {
	return &LoanService{repo: repo, contacts: contacts}
}

// Create validates the loan and inserts it, returning the new ID.
func (s *LoanService) Create(ctx context.Context, loan *models.Loan) (int64, error) {
	if loan.BookInstanceID <= 0 {
		return 0, &ValidationError{Field: "BookInstanceID", Message: "must be greater than zero"}
	}
	if loan.ContactID <= 0 {
		return 0, &ValidationError{Field: "ContactID", Message: "must be greater than zero"}
	}
	if loan.Type != "lend" && loan.Type != "give" && loan.Type != "borrow" {
		return 0, &ValidationError{Field: "Type", Message: "must be one of: lend, give, borrow"}
	}
	return s.repo.Create(ctx, loan)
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

// ListActive retrieves a page of active loans (those without an
// actual_return_date) along with the total active-loan count. limit / offset
// are forwarded to the repository, which clamps them to safe bounds.
func (s *LoanService) ListActive(ctx context.Context, limit, offset int) ([]models.Loan, int, error) {
	return s.repo.ListActive(ctx, limit, offset)
}

// Return marks a loan as returned using the current time.
func (s *LoanService) Return(ctx context.Context, id int64) error {
	return s.repo.Return(ctx, id, models.Now())
}

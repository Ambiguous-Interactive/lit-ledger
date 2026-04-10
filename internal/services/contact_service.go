package services

import (
	"context"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// ContactService provides business logic for contact operations.
type ContactService struct {
	repo *db.ContactRepository
}

// NewContactService returns a ContactService backed by the given repository.
func NewContactService(repo *db.ContactRepository) *ContactService {
	return &ContactService{repo: repo}
}

// Create validates the contact and inserts it, returning the new ID.
func (s *ContactService) Create(ctx context.Context, contact *models.Contact) (int64, error) {
	if strings.TrimSpace(contact.Name) == "" {
		return 0, &ValidationError{Field: "Name", Message: "must not be empty"}
	}
	return s.repo.Create(ctx, contact)
}

// GetByID retrieves a single contact by ID.
func (s *ContactService) GetByID(ctx context.Context, id int64) (*models.Contact, error) {
	return s.repo.GetByID(ctx, id)
}

// List retrieves contacts with pagination. Returns the contacts and total count.
func (s *ContactService) List(ctx context.Context, limit, offset int) ([]models.Contact, int, error) {
	return s.repo.List(ctx, limit, offset)
}

// Update validates the contact and applies the changes.
func (s *ContactService) Update(ctx context.Context, contact *models.Contact) error {
	if strings.TrimSpace(contact.Name) == "" {
		return &ValidationError{Field: "Name", Message: "must not be empty"}
	}
	return s.repo.Update(ctx, contact)
}

// Delete removes a contact by ID.
func (s *ContactService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

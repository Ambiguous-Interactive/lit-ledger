package services

import (
	"context"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// AuthorService provides business logic for author operations.
type AuthorService struct {
	repo *db.AuthorRepository
}

// NewAuthorService returns an AuthorService backed by the given repository.
func NewAuthorService(repo *db.AuthorRepository) *AuthorService {
	return &AuthorService{repo: repo}
}

// Create validates the author and inserts it, returning the new ID.
func (s *AuthorService) Create(ctx context.Context, author *models.Author) (int64, error) {
	if strings.TrimSpace(author.Name) == "" {
		return 0, &ValidationError{Field: "Name", Message: "must not be empty"}
	}
	return s.repo.Create(ctx, author)
}

// GetByID retrieves a single author by ID.
func (s *AuthorService) GetByID(ctx context.Context, id int64) (*models.Author, error) {
	return s.repo.GetByID(ctx, id)
}

// List retrieves authors with pagination. Returns the authors and total count.
func (s *AuthorService) List(ctx context.Context, limit, offset int) ([]models.Author, int, error) {
	return s.repo.List(ctx, limit, offset)
}

// Update validates the author and applies the changes.
func (s *AuthorService) Update(ctx context.Context, author *models.Author) error {
	if strings.TrimSpace(author.Name) == "" {
		return &ValidationError{Field: "Name", Message: "must not be empty"}
	}
	return s.repo.Update(ctx, author)
}

// Delete removes an author by ID.
func (s *AuthorService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

package services

import (
	"context"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// CategoryService provides business logic for category operations.
type CategoryService struct {
	repo *db.CategoryRepository
}

// NewCategoryService returns a CategoryService backed by the given repository.
func NewCategoryService(repo *db.CategoryRepository) *CategoryService {
	return &CategoryService{repo: repo}
}

// Create validates the category and inserts it, returning the new ID.
func (s *CategoryService) Create(ctx context.Context, category *models.Category) (int64, error) {
	if strings.TrimSpace(category.Name) == "" {
		return 0, &ValidationError{Field: "Name", Message: "must not be empty"}
	}
	if strings.TrimSpace(category.Slug) == "" {
		return 0, &ValidationError{Field: "Slug", Message: "must not be empty"}
	}
	return s.repo.Create(ctx, category)
}

// GetByID retrieves a single category by ID.
func (s *CategoryService) GetByID(ctx context.Context, id int64) (*models.Category, error) {
	return s.repo.GetByID(ctx, id)
}

// List retrieves all categories.
func (s *CategoryService) List(ctx context.Context) ([]models.Category, error) {
	return s.repo.List(ctx)
}

// GetBySlug retrieves a single category by its URL slug.
func (s *CategoryService) GetBySlug(ctx context.Context, slug string) (*models.Category, error) {
	return s.repo.GetBySlug(ctx, slug)
}

// Delete removes a category by ID.
func (s *CategoryService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

package services

import (
	"context"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// TagService provides business logic for tag operations.
type TagService struct {
	repo *db.TagRepository
}

// NewTagService returns a TagService backed by the given repository.
func NewTagService(repo *db.TagRepository) *TagService {
	return &TagService{repo: repo}
}

// Create validates the tag and inserts it, returning the new ID.
func (s *TagService) Create(ctx context.Context, tag *models.Tag) (int64, error) {
	if strings.TrimSpace(tag.Name) == "" {
		return 0, &ValidationError{Field: "Name", Message: "must not be empty"}
	}
	return s.repo.Create(ctx, tag)
}

// GetByID retrieves a single tag by ID.
func (s *TagService) GetByID(ctx context.Context, id int64) (*models.Tag, error) {
	return s.repo.GetByID(ctx, id)
}

// List retrieves all tags.
func (s *TagService) List(ctx context.Context) ([]models.Tag, error) {
	return s.repo.List(ctx)
}

// Update validates the tag and applies the changes.
func (s *TagService) Update(ctx context.Context, tag *models.Tag) error {
	if strings.TrimSpace(tag.Name) == "" {
		return &ValidationError{Field: "Name", Message: "must not be empty"}
	}
	return s.repo.Update(ctx, tag)
}

// Delete removes a tag by ID.
func (s *TagService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

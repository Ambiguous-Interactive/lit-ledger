package services

import (
	"context"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// CategoryService provides business logic for category operations.
type CategoryService struct {
	repo *db.CategoryRepository
	// bus is optional; when non-nil, mutating methods publish a generic
	// event on [eventbus.TopicBooks]. Categories are subordinate to
	// books — every book detail/list view that consumes categories
	// already invalidates on the books topic, so categories ride that
	// channel rather than minting a dedicated topic the realtime hook
	// would have to subscribe to separately.
	bus *eventbus.Bus
}

// NewCategoryService returns a CategoryService backed by the given repository.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so create/delete emit realtime events on the books topic.
func NewCategoryService(repo *db.CategoryRepository, opts ...Option) *CategoryService {
	svc := &CategoryService{repo: repo}
	applyOptions(svc, opts)
	return svc
}

// setBus implements busSetter so [WithBus] can attach an event bus.
func (s *CategoryService) setBus(bus *eventbus.Bus) { s.bus = bus }

// Create validates the category and inserts it, returning the new ID.
func (s *CategoryService) Create(ctx context.Context, category *models.Category) (int64, error) {
	if strings.TrimSpace(category.Name) == "" {
		return 0, &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if strings.TrimSpace(category.Slug) == "" {
		return 0, &ValidationError{Field: "slug", Message: "must not be empty"}
	}
	id, err := s.repo.Create(ctx, category)
	if err != nil {
		return 0, err
	}
	s.publishCategoryEvent(ctx, eventbus.ActionCreated, id)
	return id, nil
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
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.publishCategoryEvent(ctx, eventbus.ActionDeleted, id)
	return nil
}

// publishCategoryEvent emits a books-topic event so the UI invalidates
// the same query caches it already invalidates on book mutations. The
// resource type is "category" so consumers that DO want to distinguish
// the change kind (e.g. an admin dashboard) can read it from the event
// envelope.
func (s *CategoryService) publishCategoryEvent(ctx context.Context, action string, id int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicBooks,
		action,
		eventbus.WithResource("category", idStr),
		eventbus.WithInvalidate(
			[]string{"books"},
			[]string{"categories"},
		),
	)
	s.bus.Publish(ctx, evt)
}

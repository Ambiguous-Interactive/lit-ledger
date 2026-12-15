package services

import (
	"context"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// TagService provides business logic for tag operations.
type TagService struct {
	repo *db.TagRepository
	// bus is optional; when non-nil, mutating methods publish a generic
	// event on [eventbus.TopicBooks]. Tags are subordinate to books —
	// every book detail/list view that consumes tags already
	// invalidates on the books topic, so tags ride that channel rather
	// than minting a dedicated topic the realtime hook would have to
	// subscribe to separately.
	bus *eventbus.Bus
}

// NewTagService returns a TagService backed by the given repository.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so create/update/delete emit realtime events on the books
// topic.
func NewTagService(repo *db.TagRepository, opts ...Option) *TagService {
	svc := &TagService{repo: repo}
	applyOptions(svc, opts)
	return svc
}

// setBus implements busSetter so [WithBus] can attach an event bus.
func (s *TagService) setBus(bus *eventbus.Bus) { s.bus = bus }

// Create validates the tag and inserts it, returning the new ID.
func (s *TagService) Create(ctx context.Context, tag *models.Tag) (int64, error) {
	if strings.TrimSpace(tag.Name) == "" {
		return 0, &ValidationError{Field: "name", Message: "must not be empty"}
	}
	id, err := s.repo.Create(ctx, tag)
	if err != nil {
		return 0, err
	}
	s.publishTagEvent(ctx, eventbus.ActionCreated, id)
	return id, nil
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
		return &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if err := s.repo.Update(ctx, tag); err != nil {
		return err
	}
	s.publishTagEvent(ctx, eventbus.ActionUpdated, tag.ID)
	return nil
}

// Delete removes a tag by ID.
func (s *TagService) Delete(ctx context.Context, id int64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.publishTagEvent(ctx, eventbus.ActionDeleted, id)
	return nil
}

// publishTagEvent emits a books-topic event so the UI invalidates the
// same query caches it already invalidates on book mutations. The
// resource type is "tag" so consumers that DO want to distinguish the
// change kind can read it from the event envelope.
func (s *TagService) publishTagEvent(ctx context.Context, action string, id int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicBooks,
		action,
		eventbus.WithResource("tag", idStr),
		eventbus.WithInvalidate(
			[]string{"books"},
			[]string{"tags"},
		),
	)
	s.bus.Publish(ctx, evt)
}

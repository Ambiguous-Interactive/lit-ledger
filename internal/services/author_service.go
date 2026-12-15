package services

import (
	"context"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// AuthorService provides business logic for author operations.
type AuthorService struct {
	repo *db.AuthorRepository
	// bus is optional; when non-nil, mutating methods publish a generic
	// event on [eventbus.TopicBooks]. Authors are subordinate to books
	// — every book detail/list view that consumes authors already
	// invalidates on the books topic, so authors ride that channel
	// rather than minting a dedicated topic the realtime hook would
	// have to subscribe to separately.
	bus *eventbus.Bus
}

// NewAuthorService returns an AuthorService backed by the given repository.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so create/update/delete emit realtime events on the books
// topic.
func NewAuthorService(repo *db.AuthorRepository, opts ...Option) *AuthorService {
	svc := &AuthorService{repo: repo}
	applyOptions(svc, opts)
	return svc
}

// setBus implements busSetter so [WithBus] can attach an event bus.
func (s *AuthorService) setBus(bus *eventbus.Bus) { s.bus = bus }

// Create validates the author and inserts it, returning the new ID.
func (s *AuthorService) Create(ctx context.Context, author *models.Author) (int64, error) {
	if strings.TrimSpace(author.Name) == "" {
		return 0, &ValidationError{Field: "name", Message: "must not be empty"}
	}
	id, err := s.repo.Create(ctx, author)
	if err != nil {
		return 0, err
	}
	s.publishAuthorEvent(ctx, eventbus.ActionCreated, id)
	return id, nil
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
		return &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if err := s.repo.Update(ctx, author); err != nil {
		return err
	}
	s.publishAuthorEvent(ctx, eventbus.ActionUpdated, author.ID)
	return nil
}

// Delete removes an author by ID.
func (s *AuthorService) Delete(ctx context.Context, id int64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.publishAuthorEvent(ctx, eventbus.ActionDeleted, id)
	return nil
}

// publishAuthorEvent emits a books-topic event so the UI invalidates
// the same query caches it already invalidates on book mutations. The
// resource type is "author" so consumers that DO want to distinguish
// the change kind can read it from the event envelope.
func (s *AuthorService) publishAuthorEvent(ctx context.Context, action string, id int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicBooks,
		action,
		eventbus.WithResource("author", idStr),
		eventbus.WithInvalidate(
			[]string{"books"},
			[]string{"authors"},
		),
	)
	s.bus.Publish(ctx, evt)
}

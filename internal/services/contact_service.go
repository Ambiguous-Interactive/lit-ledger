package services

import (
	"context"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// ContactService provides business logic for contact operations.
type ContactService struct {
	repo *db.ContactRepository
	// bus is optional; when non-nil, mutating methods publish a generic
	// event on [eventbus.TopicContacts].
	bus *eventbus.Bus
}

// NewContactService returns a ContactService backed by the given repository.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so create/update/delete emit realtime events.
func NewContactService(repo *db.ContactRepository, opts ...Option) *ContactService {
	svc := &ContactService{repo: repo}
	applyOptions(svc, opts)
	return svc
}

// setBus implements busSetter so [WithBus] can attach an event bus.
func (s *ContactService) setBus(bus *eventbus.Bus) { s.bus = bus }

// Create validates the contact and inserts it, returning the new ID.
func (s *ContactService) Create(ctx context.Context, contact *models.Contact) (int64, error) {
	if strings.TrimSpace(contact.Name) == "" {
		return 0, &ValidationError{Field: "name", Message: "must not be empty"}
	}
	id, err := s.repo.Create(ctx, contact)
	if err != nil {
		return 0, err
	}
	s.publishContactEvent(ctx, eventbus.ActionCreated, id)
	return id, nil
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
		return &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if err := s.repo.Update(ctx, contact); err != nil {
		return err
	}
	s.publishContactEvent(ctx, eventbus.ActionUpdated, contact.ID)
	return nil
}

// Delete removes a contact by ID.
func (s *ContactService) Delete(ctx context.Context, id int64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.publishContactEvent(ctx, eventbus.ActionDeleted, id)
	return nil
}

// publishContactEvent emits a per-resource contact event with both list
// and detail TanStack Query cache keys for invalidation.
func (s *ContactService) publishContactEvent(ctx context.Context, action string, id int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicContacts,
		action,
		eventbus.WithResource("contact", idStr),
		eventbus.WithInvalidate(
			[]string{"contacts"},
			[]string{"contacts", idStr},
		),
	)
	s.bus.Publish(ctx, evt)
}

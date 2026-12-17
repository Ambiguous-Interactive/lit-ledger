package services

import (
	"context"
	"sort"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// ConfigService provides business logic for application configuration.
type ConfigService struct {
	repo *db.ConfigRepository
	// bus is optional; when non-nil, mutating methods publish a generic
	// event on [eventbus.TopicConfig] so the universal /api/events SSE
	// endpoint and the realtime invalidation hooks pick the change up.
	bus *eventbus.Bus
}

// NewConfigService returns a ConfigService backed by the given repository.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so set/update/delete emit realtime events.
func NewConfigService(repo *db.ConfigRepository, opts ...Option) *ConfigService {
	svc := &ConfigService{repo: repo}
	applyOptions(svc, opts)
	return svc
}

// setBus implements busSetter so [WithBus] can attach an event bus.
func (s *ConfigService) setBus(bus *eventbus.Bus) { s.bus = bus }

// Get retrieves a single config entry by key.
func (s *ConfigService) Get(ctx context.Context, key string) (*models.AppConfig, error) {
	if key == "" {
		return nil, &ValidationError{Field: "key", Message: "must not be empty"}
	}
	return s.repo.Get(ctx, key)
}

// Set upserts a config entry.
func (s *ConfigService) Set(ctx context.Context, key, value string) error {
	if key == "" {
		return &ValidationError{Field: "key", Message: "must not be empty"}
	}
	if err := s.repo.Set(ctx, key, value); err != nil {
		return err
	}
	// Treat every Set as ActionUpdated regardless of whether the row
	// existed; the realtime layer doesn't distinguish create vs update
	// for settings keys (the UI invalidates the same query keys either
	// way) and we'd need a pre-read to disambiguate.
	s.publishConfigEvent(ctx, eventbus.ActionUpdated, []string{key})
	return nil
}

// SetMany atomically upserts multiple config entries.
func (s *ConfigService) SetMany(ctx context.Context, entries map[string]string) error {
	for key := range entries {
		if key == "" {
			return &ValidationError{Field: "key", Message: "must not be empty"}
		}
	}

	if err := s.repo.SetMany(ctx, entries); err != nil {
		return err
	}
	if len(entries) > 0 {
		keys := make([]string, 0, len(entries))
		for key := range entries {
			keys = append(keys, key)
		}
		sort.Strings(keys) // deterministic for tests + logs
		s.publishConfigEvent(ctx, eventbus.ActionUpdated, keys)
	}
	return nil
}

// List retrieves all config entries.
func (s *ConfigService) List(ctx context.Context) ([]models.AppConfig, error) {
	return s.repo.List(ctx)
}

// Delete removes a config entry by key.
func (s *ConfigService) Delete(ctx context.Context, key string) error {
	if key == "" {
		return &ValidationError{Field: "key", Message: "must not be empty"}
	}
	if err := s.repo.Delete(ctx, key); err != nil {
		return err
	}
	s.publishConfigEvent(ctx, eventbus.ActionDeleted, []string{key})
	return nil
}

// publishConfigEvent emits a config-topic event listing the changed
// settings keys. The payload INTENTIONALLY excludes values: some keys
// (API tokens, push credentials, AWS/SNS secrets) are sensitive, and
// the project-wide rule 15 forbids leaking secrets through SSE/log
// surfaces. Consumers refetch the affected keys via the standard
// /api/config endpoints, which apply their own redaction.
func (s *ConfigService) publishConfigEvent(ctx context.Context, action string, keys []string) {
	if s.bus == nil || len(keys) == 0 {
		return
	}
	payload := struct {
		Keys []string `json:"keys"`
	}{Keys: keys}
	evt, err := eventbus.NewEvent(
		eventbus.TopicConfig,
		action,
		eventbus.WithInvalidate([]string{"config"}),
		eventbus.WithPayload(payload),
	)
	if err != nil {
		// A static []string payload cannot fail to marshal; defensive
		// path keeps the helper signature symmetric across services.
		return
	}
	s.bus.Publish(ctx, evt)
}

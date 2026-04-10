package services

import (
	"context"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// ConfigService provides business logic for application configuration.
type ConfigService struct {
	repo *db.ConfigRepository
}

// NewConfigService returns a ConfigService backed by the given repository.
func NewConfigService(repo *db.ConfigRepository) *ConfigService {
	return &ConfigService{repo: repo}
}

// Get retrieves a single config entry by key.
func (s *ConfigService) Get(ctx context.Context, key string) (*models.AppConfig, error) {
	if key == "" {
		return nil, &ValidationError{Field: "Key", Message: "must not be empty"}
	}
	return s.repo.Get(ctx, key)
}

// Set upserts a config entry.
func (s *ConfigService) Set(ctx context.Context, key, value string) error {
	if key == "" {
		return &ValidationError{Field: "Key", Message: "must not be empty"}
	}
	return s.repo.Set(ctx, key, value)
}

// SetMany atomically upserts multiple config entries.
func (s *ConfigService) SetMany(ctx context.Context, entries map[string]string) error {
	for key := range entries {
		if key == "" {
			return &ValidationError{Field: "Key", Message: "must not be empty"}
		}
	}

	return s.repo.SetMany(ctx, entries)
}

// List retrieves all config entries.
func (s *ConfigService) List(ctx context.Context) ([]models.AppConfig, error) {
	return s.repo.List(ctx)
}

// Delete removes a config entry by key.
func (s *ConfigService) Delete(ctx context.Context, key string) error {
	if key == "" {
		return &ValidationError{Field: "Key", Message: "must not be empty"}
	}
	return s.repo.Delete(ctx, key)
}

package services

import (
	"context"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// SyncService provides business logic for ebook sync configuration and event operations.
type SyncService struct {
	repo *db.SyncRepository
}

// NewSyncService returns a SyncService backed by the given repository.
func NewSyncService(syncRepo *db.SyncRepository) *SyncService {
	return &SyncService{repo: syncRepo}
}

// CreateConfig validates and inserts a new sync configuration, returning the new ID.
func (s *SyncService) CreateConfig(ctx context.Context, cfg *models.EbookSyncConfig) (int64, error) {
	if err := s.validateConfig(cfg); err != nil {
		return 0, err
	}
	return s.repo.CreateConfig(ctx, cfg)
}

// GetConfig retrieves a single sync configuration by ID.
func (s *SyncService) GetConfig(ctx context.Context, id int64) (*models.EbookSyncConfig, error) {
	return s.repo.GetConfig(ctx, id)
}

// ListConfigs retrieves all sync configurations.
func (s *SyncService) ListConfigs(ctx context.Context) ([]models.EbookSyncConfig, error) {
	return s.repo.ListConfigs(ctx)
}

// UpdateConfig validates and modifies an existing sync configuration.
func (s *SyncService) UpdateConfig(ctx context.Context, cfg *models.EbookSyncConfig) error {
	if err := s.validateConfig(cfg); err != nil {
		return err
	}
	return s.repo.UpdateConfig(ctx, cfg)
}

// DeleteConfig removes a sync configuration by ID.
func (s *SyncService) DeleteConfig(ctx context.Context, id int64) error {
	return s.repo.DeleteConfig(ctx, id)
}

// CreateEvent inserts a new sync event and returns its ID.
func (s *SyncService) CreateEvent(ctx context.Context, evt *models.EbookSyncEvent) (int64, error) {
	return s.repo.CreateEvent(ctx, evt)
}

// GetEvent retrieves a single sync event by ID.
func (s *SyncService) GetEvent(ctx context.Context, id int64) (*models.EbookSyncEvent, error) {
	return s.repo.GetEvent(ctx, id)
}

// ListEvents retrieves sync events with optional config_id filter and pagination.
func (s *SyncService) ListEvents(ctx context.Context, configID int64, limit, offset int) ([]models.EbookSyncEvent, int, error) {
	return s.repo.ListEvents(ctx, configID, limit, offset)
}

// UpdateEvent modifies an existing sync event.
func (s *SyncService) UpdateEvent(ctx context.Context, evt *models.EbookSyncEvent) error {
	return s.repo.UpdateEvent(ctx, evt)
}

// validateConfig checks that required fields are set and the method is valid.
func (s *SyncService) validateConfig(cfg *models.EbookSyncConfig) error {
	if cfg.Name == "" {
		return &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if cfg.Method != "folder_watch" && cfg.Method != "webhook" {
		return &ValidationError{Field: "method", Message: "must be 'folder_watch' or 'webhook'"}
	}
	return nil
}

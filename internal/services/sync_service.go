package services

import (
	"context"
	"strconv"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// SyncService provides business logic for ebook sync configuration and event operations.
type SyncService struct {
	repo *db.SyncRepository
	// bus is optional; when non-nil, mutating methods publish on
	// [eventbus.TopicEbookSync] so the universal /api/events stream and
	// the realtime invalidation hooks observe sync config / event
	// transitions. Every publish is `s.bus != nil` guarded.
	bus *eventbus.Bus
}

// setBus implements busSetter so [WithBus] can wire an [eventbus.Bus].
func (s *SyncService) setBus(bus *eventbus.Bus) { s.bus = bus }

// NewSyncService returns a SyncService backed by the given repository.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so config / event CRUD emit realtime events.
func NewSyncService(syncRepo *db.SyncRepository, opts ...Option) *SyncService {
	svc := &SyncService{repo: syncRepo}
	applyOptions(svc, opts)
	return svc
}

// publishConfig emits a [eventbus.TopicEbookSync] event for a config
// resource transition. action is one of [eventbus.ActionCreated],
// [eventbus.ActionUpdated], [eventbus.ActionDeleted].
func (s *SyncService) publishConfig(ctx context.Context, action string, id int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicEbookSync,
		action,
		eventbus.WithResource("sync_config", idStr),
		eventbus.WithInvalidate(
			[]string{"ebook_sync", "configs"},
			[]string{"ebook_sync", "configs", idStr},
		),
	)
	s.bus.Publish(ctx, evt)
}

// publishEvent emits a [eventbus.TopicEbookSync] event for a sync_event
// resource transition.
func (s *SyncService) publishEvent(ctx context.Context, action string, id int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicEbookSync,
		action,
		eventbus.WithResource("sync_event", idStr),
		eventbus.WithInvalidate(
			[]string{"ebook_sync", "events"},
			[]string{"ebook_sync", "events", idStr},
		),
	)
	s.bus.Publish(ctx, evt)
}

// CreateConfig validates and inserts a new sync configuration, returning the new ID.
func (s *SyncService) CreateConfig(ctx context.Context, cfg *models.EbookSyncConfig) (int64, error) {
	if err := s.validateConfig(cfg); err != nil {
		return 0, err
	}
	id, err := s.repo.CreateConfig(ctx, cfg)
	if err != nil {
		return 0, err
	}
	s.publishConfig(ctx, eventbus.ActionCreated, id)
	return id, nil
}

// GetConfig retrieves a single sync configuration by ID.
func (s *SyncService) GetConfig(ctx context.Context, id int64) (*models.EbookSyncConfig, error) {
	return s.repo.GetConfig(ctx, id)
}

// ListConfigs retrieves all sync configurations.
func (s *SyncService) ListConfigs(ctx context.Context) ([]models.EbookSyncConfig, error) {
	return s.repo.ListConfigs(ctx)
}

// ListConfigsByLibraryIDs retrieves the sync configurations owned by the
// supplied libraries, filtered at the SQL layer. It backs the membership-scoped
// list path used by a non-instance-admin library_admin.
func (s *SyncService) ListConfigsByLibraryIDs(ctx context.Context, libraryIDs []int64) ([]models.EbookSyncConfig, error) {
	return s.repo.ListConfigsByLibraryIDs(ctx, libraryIDs)
}

// UpdateConfig validates and modifies an existing sync configuration.
func (s *SyncService) UpdateConfig(ctx context.Context, cfg *models.EbookSyncConfig) error {
	if err := s.validateConfig(cfg); err != nil {
		return err
	}
	if err := s.repo.UpdateConfig(ctx, cfg); err != nil {
		return err
	}
	s.publishConfig(ctx, eventbus.ActionUpdated, cfg.ID)
	return nil
}

// DeleteConfig removes a sync configuration by ID.
func (s *SyncService) DeleteConfig(ctx context.Context, id int64) error {
	if err := s.repo.DeleteConfig(ctx, id); err != nil {
		return err
	}
	s.publishConfig(ctx, eventbus.ActionDeleted, id)
	return nil
}

// CreateEvent inserts a new sync event and returns its ID.
func (s *SyncService) CreateEvent(ctx context.Context, evt *models.EbookSyncEvent) (int64, error) {
	id, err := s.repo.CreateEvent(ctx, evt)
	if err != nil {
		return 0, err
	}
	s.publishEvent(ctx, eventbus.ActionCreated, id)
	return id, nil
}

// GetEvent retrieves a single sync event by ID.
func (s *SyncService) GetEvent(ctx context.Context, id int64) (*models.EbookSyncEvent, error) {
	return s.repo.GetEvent(ctx, id)
}

// ListEvents retrieves sync events with optional config_id filter and pagination.
func (s *SyncService) ListEvents(ctx context.Context, configID int64, limit, offset int) ([]models.EbookSyncEvent, int, error) {
	return s.repo.ListEvents(ctx, configID, limit, offset)
}

// ListEventsByLibraryIDs retrieves sync events owned by the supplied libraries,
// with the same optional config_id filter and pagination as ListEvents. It
// backs the membership-scoped event list used by a non-instance-admin
// library_admin.
func (s *SyncService) ListEventsByLibraryIDs(ctx context.Context, configID int64, libraryIDs []int64, limit, offset int) ([]models.EbookSyncEvent, int, error) {
	return s.repo.ListEventsByLibraryIDs(ctx, configID, libraryIDs, limit, offset)
}

// UpdateEvent modifies an existing sync event.
func (s *SyncService) UpdateEvent(ctx context.Context, evt *models.EbookSyncEvent) error {
	if err := s.repo.UpdateEvent(ctx, evt); err != nil {
		return err
	}
	s.publishEvent(ctx, eventbus.ActionUpdated, evt.ID)
	return nil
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

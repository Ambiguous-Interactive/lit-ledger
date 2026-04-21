package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	gosync "sync"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
	ebooksync "github.com/wallstop/lit-ledger/internal/sync"
)

type createSyncConfigRequest struct {
	Name          string `json:"name"`
	Method        string `json:"method"`
	FolderPath    string `json:"folderPath"`
	FilePatterns  string `json:"filePatterns"`
	WebhookSecret string `json:"webhookSecret"`
}

type updateSyncConfigRequest struct {
	Name          string  `json:"name"`
	Method        string  `json:"method"`
	FolderPath    string  `json:"folderPath"`
	FilePatterns  string  `json:"filePatterns"`
	WebhookSecret *string `json:"webhookSecret,omitempty"`
	IsActive      *bool   `json:"isActive,omitempty"`
}

// syncConfigResponse wraps a sync config with runtime watcher state.
type syncConfigResponse struct {
	ID                      int64           `json:"id"`
	Name                    string          `json:"name"`
	Method                  string          `json:"method"`
	FolderPath              string          `json:"folderPath,omitempty"`
	FilePatterns            string          `json:"filePatterns"`
	IsActive                bool            `json:"isActive"`
	CreatedAt               models.UnixTime `json:"createdAt"`
	UpdatedAt               models.UnixTime `json:"updatedAt"`
	WebhookSecretConfigured bool            `json:"webhookSecretConfigured"`
	IsRunning               bool            `json:"isRunning"`
}

func toSyncConfigResponse(cfg models.EbookSyncConfig, isRunning bool) syncConfigResponse {
	return syncConfigResponse{
		ID:                      cfg.ID,
		Name:                    cfg.Name,
		Method:                  cfg.Method,
		FolderPath:              cfg.FolderPath,
		FilePatterns:            cfg.FilePatterns,
		IsActive:                cfg.IsActive,
		CreatedAt:               cfg.CreatedAt,
		UpdatedAt:               cfg.UpdatedAt,
		WebhookSecretConfigured: strings.TrimSpace(cfg.WebhookSecret) != "",
		IsRunning:               isRunning,
	}
}

// SyncHandler handles ebook sync configuration and event API endpoints.
type SyncHandler struct {
	ingestSvc *services.IngestService
	syncSvc   *services.SyncService
	logger    echo.Logger
	watchers  map[int64]*ebooksync.FolderWatcher
	mu        gosync.Mutex
}

// NewSyncHandler returns a SyncHandler backed by the given service and repository.
func NewSyncHandler(ingestSvc *services.IngestService, syncSvc *services.SyncService, logger echo.Logger) *SyncHandler {
	requireNonNilDependency("NewSyncHandler", "IngestService", ingestSvc)
	requireNonNilDependency("NewSyncHandler", "SyncService", syncSvc)
	// Logger is optional; fall back to a default Echo logger for compatibility.
	if logger == nil {
		logger = echo.New().Logger
	}

	return &SyncHandler{
		ingestSvc: ingestSvc,
		syncSvc:   syncSvc,
		logger:    logger,
		watchers:  make(map[int64]*ebooksync.FolderWatcher),
	}
}

// AutoStartWatchers iterates active folder_watch configs and starts watchers.
func (h *SyncHandler) AutoStartWatchers() {
	configs, err := h.syncSvc.ListConfigs(context.Background())
	if err != nil {
		h.logger.Errorf("auto-start watchers: failed to list configs: %v", err)
		return
	}

	for _, cfg := range configs {
		if !cfg.IsActive || cfg.Method != "folder_watch" {
			continue
		}

		watcherCfg := ebooksync.FolderWatcherConfig{
			FolderPath:   cfg.FolderPath,
			FilePatterns: cfg.FilePatterns,
		}

		ingestSvc := h.ingestSvc
		configID := cfg.ID
		watcher, err := ebooksync.NewFolderWatcher(watcherCfg, func(filePath string) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_, ingestErr := ingestSvc.IngestFile(
				ctx,
				filePath,
				nil,
				configID,
				"folder_watch",
			)
			if ingestErr != nil {
				h.logger.Errorf("folder watcher ingest error for %q: %v", filePath, ingestErr)
			}
		})
		if err != nil {
			h.logger.Errorf("auto-start watchers: failed to create watcher for config %d (%q): %v", cfg.ID, cfg.Name, err)
			continue
		}

		if err := watcher.Start(); err != nil {
			h.logger.Errorf("auto-start watchers: failed to start watcher for config %d (%q): %v", cfg.ID, cfg.Name, err)
			continue
		}

		h.mu.Lock()
		h.watchers[cfg.ID] = watcher
		h.mu.Unlock()

		h.logger.Infof("auto-start watchers: started watcher for config %d (%q)", cfg.ID, cfg.Name)
	}
}

// ListConfigs returns all sync configurations.
func (h *SyncHandler) ListConfigs(c echo.Context) error {
	if err := rejectPaginationParams(c); err != nil {
		return handleError(c, err)
	}
	configs, err := h.syncSvc.ListConfigs(c.Request().Context())
	if err != nil {
		return handleError(c, err)
	}
	if configs == nil {
		configs = []models.EbookSyncConfig{}
	}

	h.mu.Lock()
	responses := make([]syncConfigResponse, len(configs))
	for i, cfg := range configs {
		_, running := h.watchers[cfg.ID]
		responses[i] = toSyncConfigResponse(cfg, running)
	}
	h.mu.Unlock()

	return c.JSON(http.StatusOK, ListResponse[syncConfigResponse]{
		Data: responses,
		Meta: unpagedListMetadata(len(responses)),
	})
}

// CreateConfig creates a new sync configuration.
func (h *SyncHandler) CreateConfig(c echo.Context) error {
	var req createSyncConfigRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	filePatterns := req.FilePatterns
	if filePatterns == "" {
		filePatterns = "*.epub,*.pdf,*.mobi,*.cbz,*.azw3,*.fb2,*.djvu"
	}

	cfg := &models.EbookSyncConfig{
		Name:          req.Name,
		Method:        req.Method,
		FolderPath:    req.FolderPath,
		FilePatterns:  filePatterns,
		WebhookSecret: req.WebhookSecret,
		IsActive:      true,
	}

	id, err := h.syncSvc.CreateConfig(c.Request().Context(), cfg)
	if err != nil {
		return handleError(c, err)
	}

	created, err := h.syncSvc.GetConfig(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	h.mu.Lock()
	_, running := h.watchers[created.ID]
	h.mu.Unlock()

	return c.JSON(http.StatusCreated, ItemResponse[syncConfigResponse]{Data: toSyncConfigResponse(*created, running)})
}

// GetConfig returns a single sync configuration by ID.
func (h *SyncHandler) GetConfig(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	cfg, err := h.syncSvc.GetConfig(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	h.mu.Lock()
	_, running := h.watchers[id]
	h.mu.Unlock()

	return c.JSON(http.StatusOK, ItemResponse[syncConfigResponse]{Data: toSyncConfigResponse(*cfg, running)})
}

// UpdateConfig modifies an existing sync configuration.
func (h *SyncHandler) UpdateConfig(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	var req updateSyncConfigRequest
	if err := c.Bind(&req); err != nil {
		return handleError(c, &services.ValidationError{Field: "body", Message: "invalid request body"})
	}

	cfg, err := h.syncSvc.GetConfig(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	cfg.Name = req.Name
	cfg.Method = req.Method
	cfg.FolderPath = req.FolderPath
	cfg.FilePatterns = req.FilePatterns
	if req.WebhookSecret != nil {
		cfg.WebhookSecret = *req.WebhookSecret
	}
	if req.IsActive != nil {
		cfg.IsActive = *req.IsActive
	}

	if err := h.syncSvc.UpdateConfig(c.Request().Context(), cfg); err != nil {
		return handleError(c, err)
	}

	updated, err := h.syncSvc.GetConfig(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	h.mu.Lock()
	_, running := h.watchers[id]
	h.mu.Unlock()

	return c.JSON(http.StatusOK, ItemResponse[syncConfigResponse]{Data: toSyncConfigResponse(*updated, running)})
}

// DeleteConfig removes a sync configuration by ID.
func (h *SyncHandler) DeleteConfig(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	// Stop watcher if running
	h.mu.Lock()
	defer h.mu.Unlock()

	if w, exists := h.watchers[id]; exists {
		if stopErr := w.Stop(); stopErr != nil {
			return handleError(c, stopErr)
		}
		delete(h.watchers, id)
	}

	if err := h.syncSvc.DeleteConfig(c.Request().Context(), id); err != nil {
		return handleError(c, err)
	}

	return c.NoContent(http.StatusNoContent)
}

// StartWatcher starts a folder watcher for the given config.
func (h *SyncHandler) StartWatcher(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	cfg, err := h.syncSvc.GetConfig(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	if cfg.Method != "folder_watch" {
		return handleError(c, &services.ValidationError{Field: "method", Message: "config is not a folder_watch type"})
	}

	if !cfg.IsActive {
		return handleError(c, &services.ValidationError{Field: "isActive", Message: "config is not active"})
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if _, exists := h.watchers[id]; exists {
		return handleError(c, &services.ValidationError{Field: "id", Message: "watcher is already running"})
	}

	watcherCfg := ebooksync.FolderWatcherConfig{
		FolderPath:   cfg.FolderPath,
		FilePatterns: cfg.FilePatterns,
	}

	ingestSvc := h.ingestSvc
	configID := cfg.ID
	watcher, err := ebooksync.NewFolderWatcher(watcherCfg, func(filePath string) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, ingestErr := ingestSvc.IngestFile(
			ctx,
			filePath,
			nil,
			configID,
			"folder_watch",
		)
		if ingestErr != nil {
			h.logger.Errorf("folder watcher ingest error for %q: %v", filePath, ingestErr)
		}
	})
	if err != nil {
		return handleError(c, err)
	}

	if err := watcher.Start(); err != nil {
		return handleError(c, err)
	}

	h.watchers[id] = watcher

	return c.JSON(http.StatusOK, ItemResponse[syncConfigResponse]{Data: toSyncConfigResponse(*cfg, true)})
}

// StopWatcher stops a running folder watcher for the given config.
func (h *SyncHandler) StopWatcher(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	watcher, exists := h.watchers[id]
	if !exists {
		return handleError(c, &services.ValidationError{Field: "id", Message: "no watcher is running for this config"})
	}

	if err := watcher.Stop(); err != nil {
		return handleError(c, err)
	}
	delete(h.watchers, id)

	cfg, err := h.syncSvc.GetConfig(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[syncConfigResponse]{Data: toSyncConfigResponse(*cfg, false)})
}

// ListEvents returns sync events with optional config_id filter.
func (h *SyncHandler) ListEvents(c echo.Context) error {
	limit, offset := parsePagination(c)

	var configID int64
	if v := c.QueryParam("config_id"); v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil || parsed <= 0 {
			return handleError(c, &services.ValidationError{Field: "config_id", Message: "must be a positive integer"})
		}
		configID = parsed
	}

	events, total, err := h.syncSvc.ListEvents(c.Request().Context(), configID, limit, offset)
	if err != nil {
		return handleError(c, err)
	}
	if events == nil {
		events = []models.EbookSyncEvent{}
	}

	return c.JSON(http.StatusOK, ListResponse[models.EbookSyncEvent]{
		Data: events,
		Meta: ListMetadata{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
}

// GetEvent returns a single sync event by ID.
func (h *SyncHandler) GetEvent(c echo.Context) error {
	id, err := parseID(c, "id")
	if err != nil {
		return handleError(c, err)
	}

	evt, err := h.syncSvc.GetEvent(c.Request().Context(), id)
	if err != nil {
		return handleError(c, err)
	}

	return c.JSON(http.StatusOK, ItemResponse[models.EbookSyncEvent]{Data: *evt})
}

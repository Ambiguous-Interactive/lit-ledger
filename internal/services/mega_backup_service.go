package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wallstop/lit-ledger/internal/backup"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// megaBackupConfigKey is the app_config key used to store mega backup settings.
const megaBackupConfigKey = "mega_library_backup"
const ownerOnlyDirPerm = 0o700

// MegaBackupService orchestrates mega library backup, verification, and restore operations.
type MegaBackupService struct {
	repo       *db.MegaBackupRepository
	engine     *backup.MegaLibraryEngine
	configRepo *db.ConfigRepository
	logger     *slog.Logger

	// bus is optional; when non-nil, RunBackup / StartBackup emit
	// TopicJobs frames (created on enqueue, status on completion). Every
	// publish is `s.bus != nil` guarded so a nil-bus test does not panic.
	bus *eventbus.Bus
}

// setLogger implements loggerSetter so [WithLogger] can wire a logger.
func (s *MegaBackupService) setLogger(logger *slog.Logger) { s.logger = logger }

// setBus implements busSetter so [WithBus] can wire an [eventbus.Bus].
func (s *MegaBackupService) setBus(bus *eventbus.Bus) { s.bus = bus }

// megaBackupSubResource is the [eventbus.Resource.Type] value used so the
// activity aggregator can disambiguate backup progress from other jobs.
const megaBackupSubResource = "mega_backup"

// megaBackupInvalidate names the canonical TanStack Query keys consumers
// should re-fetch when a mega backup transitions state.
func megaBackupInvalidate(backupID int64) [][]string {
	idStr := strconv.FormatInt(backupID, 10)
	return [][]string{
		{"jobs", "active"},
		{"backups", "calibre", "history"},
		{"backups", "calibre", "history", idStr},
		{"backups", "calibre", "status"},
	}
}

// publishBackupEvent emits a TopicJobs frame with the mega_backup
// sub-resource type.
func (s *MegaBackupService) publishBackupEvent(ctx context.Context, action string, record *models.MegaBackupRecord) {
	if s == nil || s.bus == nil || record == nil {
		return
	}
	payload, err := json.Marshal(struct {
		BackupID    int64  `json:"backupId"`
		Status      string `json:"status"`
		BackupType  string `json:"backupType"`
		FilesCopied int64  `json:"filesCopied"`
		BytesCopied int64  `json:"bytesCopied"`
		Error       string `json:"error,omitempty"`
	}{
		BackupID: record.ID, Status: record.Status, BackupType: record.BackupType,
		FilesCopied: record.FilesCopied, BytesCopied: record.BytesCopied,
		Error: record.ErrorMessage,
	})
	if err != nil {
		s.logger.Warn("mega backup: marshal bus payload",
			"backupID", record.ID, "error", err)
		return
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicJobs,
		action,
		eventbus.WithResource(megaBackupSubResource, strconv.FormatInt(record.ID, 10)),
		eventbus.WithInvalidate(megaBackupInvalidate(record.ID)...),
		eventbus.WithPayload(json.RawMessage(payload)),
	)
	s.bus.Publish(ctx, evt)
}

// NewMegaBackupService returns a MegaBackupService backed by the given dependencies.
func NewMegaBackupService(repo *db.MegaBackupRepository, engine *backup.MegaLibraryEngine, configRepo *db.ConfigRepository, opts ...Option) *MegaBackupService {
	svc := &MegaBackupService{
		repo:       repo,
		engine:     engine,
		configRepo: configRepo,
		logger:     discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// validatePath checks that a path is absolute and clean (no traversal components).
func validatePath(field, p string) error {
	if p == "" {
		return &ValidationError{Field: clientValidationField(field), Message: "is required"}
	}
	cleaned := filepath.Clean(p)
	if !filepath.IsAbs(cleaned) {
		return &ValidationError{Field: clientValidationField(field), Message: "must be an absolute path"}
	}
	if strings.Contains(p, "..") {
		return &ValidationError{Field: clientValidationField(field), Message: "must not contain path traversal components"}
	}
	return nil
}

// RunBackup orchestrates a full mega library backup: loads config, creates a
// history record, performs the backup, saves the manifest, optionally verifies,
// and applies retention policy.
func (s *MegaBackupService) RunBackup(ctx context.Context, backupType string) (*models.MegaBackupRecord, error) {
	if backupType == "" {
		backupType = "manual"
	}
	if backupType != "manual" && backupType != "scheduled" {
		return nil, &ValidationError{Field: "backupType", Message: "must be 'manual' or 'scheduled'"}
	}

	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading mega backup config: %w", err)
	}

	if err := validatePath("sourcePath", cfg.SourcePath); err != nil {
		return nil, err
	}
	if err := validatePath("destinationPath", cfg.DestinationPath); err != nil {
		return nil, err
	}

	// Validate source exists.
	if _, err := os.Stat(cfg.SourcePath); err != nil {
		return nil, &ValidationError{
			Field:   "sourcePath",
			Message: "source path does not exist or is not accessible",
			Detail:  fmt.Sprintf("stat failed for configured sourcePath: %s: %v", cfg.SourcePath, err),
		}
	}

	// Create history record with "running" status.
	now := models.Now()
	record := &models.MegaBackupRecord{
		SourcePath:      cfg.SourcePath,
		DestinationPath: "", // set after ID is known
		BackupType:      backupType,
		Status:          "running",
		StartedAt:       now,
	}

	id, err := s.repo.CreateHistory(ctx, record)
	if err != nil {
		return nil, fmt.Errorf("creating backup history record: %w", err)
	}
	record.ID = id
	// Tag ctx with the activity correlation key so engine.RunBackup +
	// downstream log/span emissions land on the Activity drill-down
	// (`/activity/mega_backup/<recordID>`).
	ctx = WithActivity(ctx, megaBackupSubResource, strconv.FormatInt(record.ID, 10))
	s.publishBackupEvent(ctx, eventbus.ActionCreated, record)

	// Create timestamped snapshot directory using record ID for uniqueness.
	snapshotDir := filepath.Join(cfg.DestinationPath, fmt.Sprintf("%s-%d", time.Now().UTC().Format("2006-01-02T15-04-05"), id))
	if err := os.MkdirAll(snapshotDir, ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating snapshot directory: %w", err)
	}
	record.DestinationPath = snapshotDir
	if err := s.repo.UpdateHistory(ctx, record); err != nil {
		return nil, fmt.Errorf("updating backup record with snapshot path: %w", err)
	}

	// Get previous manifest for incremental comparison.
	previousManifest, err := s.repo.GetLatestManifest(ctx)
	if err != nil {
		return nil, fmt.Errorf("getting latest manifest: %w", err)
	}

	// Run the backup.
	startTime := time.Now()
	backupResult, backupErr := s.engine.RunBackup(ctx, cfg.SourcePath, snapshotDir, previousManifest)
	durationMs := time.Since(startTime).Milliseconds()

	if backupErr != nil {
		completedAt := models.Now()
		record.Status = "failed"
		record.ErrorMessage = backupErr.Error()
		record.CompletedAt = &completedAt
		record.DurationMs = durationMs
		if updateErr := s.repo.UpdateHistory(ctx, record); updateErr != nil {
			return nil, fmt.Errorf("updating failed backup record: %w (backup error: %v)", updateErr, backupErr)
		}
		s.publishBackupEvent(ctx, eventbus.ActionStatus, record)
		return record, nil
	}

	// Update record with results.
	completedAt := models.Now()
	record.Status = "completed"
	record.TotalFiles = backupResult.TotalFiles
	record.TotalSize = backupResult.TotalSize
	record.FilesCopied = backupResult.FilesCopied
	record.BytesCopied = backupResult.BytesCopied
	record.FilesSkipped = backupResult.FilesSkipped
	record.MetadataDBBackedUp = backupResult.MetadataDBBackedUp
	record.CompletedAt = &completedAt
	record.DurationMs = durationMs

	// Save manifest entries.
	if len(backupResult.ManifestEntries) > 0 {
		for i := range backupResult.ManifestEntries {
			backupResult.ManifestEntries[i].BackupID = id
		}
		if err := s.repo.CreateManifestEntries(ctx, id, backupResult.ManifestEntries); err != nil {
			return nil, fmt.Errorf("saving manifest entries: %w", err)
		}
	}

	// Run verification if configured.
	if cfg.VerifyAfterBackup {
		hashPct := 0
		if cfg.VerifyFileHashes {
			hashPct = cfg.HashSamplePercentage
			if hashPct <= 0 {
				hashPct = 10
			}
		}
		manifest, manifestErr := s.repo.GetManifestEntries(ctx, id)
		if manifestErr != nil {
			record.VerificationStatus = "error"
			record.VerificationDetails = fmt.Sprintf("failed to load manifest: %v", manifestErr)
		} else {
			verifyResult, verifyErr := s.engine.Verify(ctx, snapshotDir, manifest, hashPct)
			if verifyErr != nil {
				record.VerificationStatus = "error"
				record.VerificationDetails = verifyErr.Error()
			} else {
				record.VerificationStatus = verifyResult.Status
				record.VerificationDetails = verifyResult.Details
			}
		}
	}

	if err := s.repo.UpdateHistory(ctx, record); err != nil {
		return nil, fmt.Errorf("updating completed backup record: %w", err)
	}

	// Apply retention policy.
	if cfg.RetentionCount > 0 {
		if err := s.applyRetention(ctx, cfg.RetentionCount); err != nil {
			// Log but don't fail the backup for retention errors.
			record.VerificationDetails += fmt.Sprintf("; retention cleanup error: %v", err)
		}
	}

	s.publishBackupEvent(ctx, eventbus.ActionStatus, record)
	return record, nil
}

// StartBackup creates a backup record and launches the backup in a background goroutine.
func (s *MegaBackupService) StartBackup(ctx context.Context, backupType string) (*models.MegaBackupRecord, error) {
	if backupType == "" {
		backupType = "manual"
	}
	if backupType != "manual" && backupType != "scheduled" {
		return nil, &ValidationError{Field: "backupType", Message: "must be 'manual' or 'scheduled'"}
	}

	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading mega backup config: %w", err)
	}

	if err := validatePath("sourcePath", cfg.SourcePath); err != nil {
		return nil, err
	}
	if err := validatePath("destinationPath", cfg.DestinationPath); err != nil {
		return nil, err
	}

	// Validate source exists.
	if _, err := os.Stat(cfg.SourcePath); err != nil {
		return nil, &ValidationError{
			Field:   "sourcePath",
			Message: "source path does not exist or is not accessible",
			Detail:  fmt.Sprintf("stat failed for configured sourcePath: %s: %v", cfg.SourcePath, err),
		}
	}

	now := models.Now()
	record := &models.MegaBackupRecord{
		SourcePath:      cfg.SourcePath,
		DestinationPath: "", // set after ID is known
		BackupType:      backupType,
		Status:          "running",
		StartedAt:       now,
	}

	id, err := s.repo.CreateHistory(ctx, record)
	if err != nil {
		return nil, fmt.Errorf("creating backup history record: %w", err)
	}
	record.ID = id
	s.publishBackupEvent(ctx, eventbus.ActionCreated, record)

	// Create timestamped snapshot directory using record ID for uniqueness.
	snapshotDir := filepath.Join(cfg.DestinationPath, fmt.Sprintf("%s-%d", time.Now().UTC().Format("2006-01-02T15-04-05"), id))
	if err := os.MkdirAll(snapshotDir, ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating snapshot directory: %w", err)
	}
	record.DestinationPath = snapshotDir
	if err := s.repo.UpdateHistory(ctx, record); err != nil {
		return nil, fmt.Errorf("updating backup record with snapshot path: %w", err)
	}

	// Launch backup in background goroutine. The runBackupAsync entrypoint
	// builds its own ctx via WithActivity(context.Background(), ...) — using
	// the request ctx here would cancel the long-running backup the moment
	// the HTTP handler returns 202.
	//#nosec G118 -- fire-and-forget; runBackupAsync owns its activity-tagged context built via WithActivity(context.Background(), ...)
	go s.runBackupAsync(id, cfg, snapshotDir)

	return record, nil
}

// runBackupAsync performs the backup, verification, and retention in the background.
func (s *MegaBackupService) runBackupAsync(id int64, cfg *models.MegaBackupConfig, snapshotDir string) {
	defer func() {
		if r := recover(); r != nil {
			ctx := context.Background()
			record, err := s.repo.GetHistory(ctx, id)
			if err == nil {
				completedAt := models.Now()
				record.Status = "failed"
				record.ErrorMessage = fmt.Sprintf("panic: %v", r)
				record.CompletedAt = &completedAt
				if updateErr := s.repo.UpdateHistory(ctx, record); updateErr != nil {
					s.logger.Error("mega backup: persisting panic status to history",
						slog.Int64("backupID", id),
						slog.Any("err", updateErr),
					)
				}
			}
		}
	}()

	// Tag ctx with the activity correlation key so engine.RunBackup +
	// downstream log/span emissions land on the Activity drill-down
	// (`/activity/mega_backup/<recordID>`).
	ctx := WithActivity(context.Background(), megaBackupSubResource, strconv.FormatInt(id, 10))

	record, err := s.repo.GetHistory(ctx, id)
	if err != nil {
		return
	}

	// Get previous manifest for incremental comparison. If this fails, the
	// backup proceeds as a full (non-incremental) backup.
	previousManifest, manifestErr := s.repo.GetLatestManifest(ctx)
	if manifestErr != nil {
		s.logger.Warn("mega backup: could not load previous manifest, performing full backup",
			slog.Any("err", manifestErr),
		)
		previousManifest = nil
	}

	startTime := time.Now()
	backupResult, backupErr := s.engine.RunBackup(ctx, cfg.SourcePath, snapshotDir, previousManifest)
	durationMs := time.Since(startTime).Milliseconds()

	if backupErr != nil {
		completedAt := models.Now()
		record.Status = "failed"
		record.ErrorMessage = backupErr.Error()
		record.CompletedAt = &completedAt
		record.DurationMs = durationMs
		if updateErr := s.repo.UpdateHistory(ctx, record); updateErr != nil {
			s.logger.Error("mega backup: persisting backup failure to history",
				slog.Int64("backupID", id),
				slog.Any("err", updateErr),
			)
		}
		s.publishBackupEvent(ctx, eventbus.ActionStatus, record)
		return
	}

	completedAt := models.Now()
	record.Status = "completed"
	record.TotalFiles = backupResult.TotalFiles
	record.TotalSize = backupResult.TotalSize
	record.FilesCopied = backupResult.FilesCopied
	record.BytesCopied = backupResult.BytesCopied
	record.FilesSkipped = backupResult.FilesSkipped
	record.MetadataDBBackedUp = backupResult.MetadataDBBackedUp
	record.CompletedAt = &completedAt
	record.DurationMs = durationMs

	if len(backupResult.ManifestEntries) > 0 {
		for i := range backupResult.ManifestEntries {
			backupResult.ManifestEntries[i].BackupID = id
		}
		if mErr := s.repo.CreateManifestEntries(ctx, id, backupResult.ManifestEntries); mErr != nil {
			// Manifest persistence failure is non-fatal: the backup
			// itself succeeded and is on disk. Log so operators can
			// reconstruct the manifest from the snapshot if needed.
			s.logger.Error("mega backup: persisting manifest entries",
				slog.Int64("backupID", id),
				slog.Int("entries", len(backupResult.ManifestEntries)),
				slog.Any("err", mErr),
			)
		}
	}

	if cfg.VerifyAfterBackup {
		hashPct := 0
		if cfg.VerifyFileHashes {
			hashPct = cfg.HashSamplePercentage
			if hashPct <= 0 {
				hashPct = 10
			}
		}
		manifest, manifestErr := s.repo.GetManifestEntries(ctx, id)
		if manifestErr != nil {
			record.VerificationStatus = "error"
			record.VerificationDetails = fmt.Sprintf("failed to load manifest: %v", manifestErr)
		} else {
			verifyResult, verifyErr := s.engine.Verify(ctx, snapshotDir, manifest, hashPct)
			if verifyErr != nil {
				record.VerificationStatus = "error"
				record.VerificationDetails = verifyErr.Error()
			} else {
				record.VerificationStatus = verifyResult.Status
				record.VerificationDetails = verifyResult.Details
			}
		}
	}

	if updateErr := s.repo.UpdateHistory(ctx, record); updateErr != nil {
		s.logger.Error("mega backup: persisting completion to history",
			slog.Int64("backupID", id),
			slog.Any("err", updateErr),
		)
	}
	s.publishBackupEvent(ctx, eventbus.ActionStatus, record)

	if cfg.RetentionCount > 0 {
		if rErr := s.applyRetention(ctx, cfg.RetentionCount); rErr != nil {
			// Retention failure is non-fatal: the backup itself
			// succeeded. Older backups stay on disk until the next
			// retention pass cleans them up.
			s.logger.Warn("mega backup: applying retention",
				slog.Int64("backupID", id),
				slog.Int("retainCount", cfg.RetentionCount),
				slog.Any("err", rErr),
			)
		}
	}
}

// GetConfig loads the mega backup configuration from the app_config table.
func (s *MegaBackupService) GetConfig(ctx context.Context) (*models.MegaBackupConfig, error) {
	appCfg, err := s.configRepo.Get(ctx, megaBackupConfigKey)
	if err != nil {
		// Return default config if not found.
		return &models.MegaBackupConfig{
			Frequency:            "daily",
			Time:                 "02:00",
			VerifyAfterBackup:    true,
			VerifyFileHashes:     true,
			HashSamplePercentage: 10,
			RetentionCount:       5,
			RetentionDays:        30,
			NotifyOnFailure:      true,
		}, nil
	}

	var cfg models.MegaBackupConfig
	if err := json.Unmarshal([]byte(appCfg.Value), &cfg); err != nil {
		return nil, fmt.Errorf("parsing mega backup config: %w", err)
	}
	return &cfg, nil
}

// SaveConfig stores the mega backup configuration as JSON in the app_config table.
func (s *MegaBackupService) SaveConfig(ctx context.Context, cfg *models.MegaBackupConfig) error {
	if err := validatePath("sourcePath", cfg.SourcePath); err != nil {
		return err
	}
	if err := validatePath("destinationPath", cfg.DestinationPath); err != nil {
		return err
	}
	if cfg.HashSamplePercentage < 0 || cfg.HashSamplePercentage > 100 {
		return &ValidationError{Field: "hashSamplePercentage", Message: "must be between 0 and 100"}
	}
	if cfg.RetentionCount < 0 {
		return &ValidationError{Field: "retentionCount", Message: "must be non-negative"}
	}

	data, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshaling mega backup config: %w", err)
	}

	if err := s.configRepo.Set(ctx, megaBackupConfigKey, string(data)); err != nil {
		return fmt.Errorf("saving mega backup config: %w", err)
	}
	s.publishConfigSaved(ctx)
	return nil
}

// publishConfigSaved emits a [eventbus.TopicConfig] update event after
// a successful SaveConfig so the Settings page's mega backup card
// invalidates without polling.
func (s *MegaBackupService) publishConfigSaved(ctx context.Context) {
	if s == nil || s.bus == nil {
		return
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicConfig,
		eventbus.ActionUpdated,
		eventbus.WithResource("mega_backup_config", megaBackupConfigKey),
		eventbus.WithInvalidate(
			[]string{"backups", "calibre", "config"},
			[]string{"backups", "calibre", "status"},
			[]string{"config", megaBackupConfigKey},
		),
	)
	s.bus.Publish(ctx, evt)
}

// ListHistory returns mega backup history records with pagination.
func (s *MegaBackupService) ListHistory(ctx context.Context, limit, offset int) ([]models.MegaBackupRecord, int, error) {
	return s.repo.ListHistory(ctx, limit, offset)
}

// GetHistory returns a single mega backup history record by ID.
func (s *MegaBackupService) GetHistory(ctx context.Context, id int64) (*models.MegaBackupRecord, error) {
	return s.repo.GetHistory(ctx, id)
}

// DeleteHistory removes a mega backup history record by ID.
func (s *MegaBackupService) DeleteHistory(ctx context.Context, id int64) error {
	if err := s.repo.DeleteHistory(ctx, id); err != nil {
		return err
	}
	s.publishHistoryDeleted(ctx, id)
	return nil
}

// publishHistoryDeleted emits a [eventbus.TopicJobs] delete event for a
// removed mega-backup history record so the Settings history list
// invalidates promptly.
func (s *MegaBackupService) publishHistoryDeleted(ctx context.Context, id int64) {
	if s == nil || s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionDeleted,
		eventbus.WithResource("mega_backup_history", idStr),
		eventbus.WithInvalidate(
			[]string{"backups", "calibre", "history"},
			[]string{"backups", "calibre", "history", idStr},
		),
	)
	s.bus.Publish(ctx, evt)
}

// Verify runs verification on a specific backup by ID.
func (s *MegaBackupService) Verify(ctx context.Context, id int64) (*models.MegaBackupVerifyResult, error) {
	record, err := s.repo.GetHistory(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("getting backup record: %w", err)
	}

	if record.Status != "completed" {
		return nil, &ValidationError{Field: "status", Message: "can only verify completed backups"}
	}

	manifest, err := s.repo.GetManifestEntries(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("getting manifest entries: %w", err)
	}

	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}

	hashPct := 0
	if cfg.VerifyFileHashes {
		hashPct = cfg.HashSamplePercentage
		if hashPct <= 0 {
			hashPct = 10
		}
	}

	result, err := s.engine.Verify(ctx, record.DestinationPath, manifest, hashPct)
	if err != nil {
		return nil, fmt.Errorf("verifying backup: %w", err)
	}

	// Update the record with verification results.
	record.VerificationStatus = result.Status
	record.VerificationDetails = result.Details
	if err := s.repo.UpdateHistory(ctx, record); err != nil {
		return nil, fmt.Errorf("updating verification results: %w", err)
	}
	s.publishBackupEvent(ctx, eventbus.ActionStatus, record)

	return result, nil
}

// Restore performs a restore operation from a backup.
func (s *MegaBackupService) Restore(ctx context.Context, req *models.MegaBackupRestoreRequest) (*models.MegaBackupRestoreResult, error) {
	if req.BackupID <= 0 {
		return nil, &ValidationError{Field: "backupId", Message: "is required"}
	}
	if err := validatePath("targetPath", req.TargetPath); err != nil {
		return nil, err
	}

	record, err := s.repo.GetHistory(ctx, req.BackupID)
	if err != nil {
		return nil, fmt.Errorf("getting backup record: %w", err)
	}

	if record.Status != "completed" {
		return nil, &ValidationError{Field: "status", Message: "can only restore from completed backups"}
	}

	manifest, err := s.repo.GetManifestEntries(ctx, req.BackupID)
	if err != nil {
		return nil, fmt.Errorf("getting manifest entries: %w", err)
	}

	result, err := s.engine.Restore(ctx, record.DestinationPath, req.TargetPath, req.PathPattern, req.RestoreDB, manifest, req.DryRun)
	if err != nil {
		return nil, fmt.Errorf("restoring backup: %w", err)
	}

	return result, nil
}

// applyRetention deletes the oldest completed backups if the count exceeds maxCount.
func (s *MegaBackupService) applyRetention(ctx context.Context, maxCount int) error {
	records, total, err := s.repo.ListHistory(ctx, 1000, 0)
	if err != nil {
		return fmt.Errorf("listing backup history for retention: %w", err)
	}

	if total <= maxCount {
		return nil
	}

	// Records are sorted newest first. Keep the first maxCount completed records.
	completedCount := 0
	for _, rec := range records {
		if rec.Status != "completed" {
			continue
		}
		completedCount++
		if completedCount > maxCount {
			// Remove backup files from disk.
			if rec.DestinationPath != "" {
				os.RemoveAll(rec.DestinationPath)
			}
			if err := s.repo.DeleteHistory(ctx, rec.ID); err != nil {
				return fmt.Errorf("deleting old backup %d: %w", rec.ID, err)
			}
		}
	}

	return nil
}

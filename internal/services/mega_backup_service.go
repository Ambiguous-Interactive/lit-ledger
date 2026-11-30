package services

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/wallstop/lit-ledger/internal/storage"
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
	return s.runBackup(ctx, backupType, nil)
}

func (s *MegaBackupService) runBackup(ctx context.Context, backupType string, admit scheduleAdmission) (*models.MegaBackupRecord, error) {
	if backupType == "" {
		backupType = "manual"
	}
	if backupType != "manual" && backupType != "scheduled" {
		return nil, &ValidationError{Field: "backupType", Message: "must be 'manual' or 'scheduled'"}
	}

	cfg, configErr := s.loadBackupConfig(ctx)
	var record *models.MegaBackupRecord
	start := func() error {
		if configErr != nil {
			return configErr
		}
		record = &models.MegaBackupRecord{
			SourcePath: cfg.SourcePath,
			BackupType: backupType,
			Status:     "running",
			StartedAt:  models.Now(),
		}
		id, err := s.repo.CreateHistory(ctx, record)
		if err != nil {
			return fmt.Errorf("creating backup history record: %w", err)
		}
		record.ID = id
		ctx = WithActivity(ctx, megaBackupSubResource, strconv.FormatInt(id, 10))
		s.publishBackupEvent(ctx, eventbus.ActionCreated, record)
		return nil
	}
	var err error
	if admit == nil {
		err = start()
	} else {
		err = admit(start)
	}
	if err != nil {
		return nil, err
	}

	if err := s.prepareSnapshot(ctx, record, cfg); err != nil {
		return s.finishBackup(ctx, record, err)
	}
	return s.runPreparedSnapshot(ctx, record, cfg)
}

func (s *MegaBackupService) prepareSnapshot(ctx context.Context, record *models.MegaBackupRecord, cfg *models.MegaBackupConfig) error {
	snapshotDir := filepath.Join(cfg.DestinationPath, fmt.Sprintf("%s-%d", time.Now().UTC().Format("2006-01-02T15-04-05"), record.ID))
	if err := os.MkdirAll(snapshotDir, ownerOnlyDirPerm); err != nil {
		return fmt.Errorf("creating snapshot directory: %w", err)
	}
	record.DestinationPath = snapshotDir
	if err := s.repo.UpdateHistory(ctx, record); err != nil {
		return fmt.Errorf("updating backup record with snapshot path: %w", err)
	}
	return nil
}

func (s *MegaBackupService) runPreparedSnapshot(ctx context.Context, record *models.MegaBackupRecord, cfg *models.MegaBackupConfig) (*models.MegaBackupRecord, error) {
	previousManifest, err := s.repo.GetLatestManifest(ctx)
	if err != nil {
		return s.finishBackup(ctx, record, fmt.Errorf("getting latest manifest: %w", err))
	}
	return s.runSnapshot(ctx, record, cfg, previousManifest)
}

func (s *MegaBackupService) runSnapshot(ctx context.Context, record *models.MegaBackupRecord, cfg *models.MegaBackupConfig, previousManifest []models.MegaBackupManifestEntry) (*models.MegaBackupRecord, error) {
	startedAt := time.Now()
	result, err := s.engine.RunBackup(ctx, cfg.SourcePath, record.DestinationPath, previousManifest)
	record.DurationMs = time.Since(startedAt).Milliseconds()
	if err != nil {
		return s.finishBackup(ctx, record, err)
	}
	record.TotalFiles = result.TotalFiles
	record.TotalSize = result.TotalSize
	record.FilesCopied = result.FilesCopied
	record.BytesCopied = result.BytesCopied
	record.FilesSkipped = result.FilesSkipped
	record.MetadataDBBackedUp = result.MetadataDBBackedUp
	if record.TotalFiles == 0 && !record.MetadataDBBackedUp {
		return s.finishBackup(ctx, record, errors.New("backup contains neither metadata.db nor library files"))
	}
	if err := s.repo.CreateManifestEntries(ctx, record.ID, result.ManifestEntries); err != nil {
		return s.finishBackup(ctx, record, fmt.Errorf("saving backup manifest: %w. Snapshot files were kept for offline recovery", err))
	}
	if cfg.VerifyAfterBackup {
		verification, err := s.verifySnapshot(ctx, record, cfg)
		if err != nil {
			record.VerificationStatus = "error"
			record.VerificationDetails = err.Error()
		} else {
			record.VerificationStatus = verification.Status
			record.VerificationDetails = verification.Details
		}
	}
	record, err = s.finishBackup(ctx, record, nil)
	if err != nil {
		return record, err
	}

	if ctx.Err() == nil && record.VerificationStatus != "failed" && record.VerificationStatus != "error" && cfg.RetentionCount > 0 {
		if err := s.applyRetention(ctx, cfg.RetentionCount); err != nil {
			s.logger.Warn("mega backup: applying retention",
				slog.Int64("backupID", record.ID),
				slog.Int("retainCount", cfg.RetentionCount),
				slog.Any("err", err),
			)
		}
	}
	return record, ctx.Err()
}

// finishBackup persists and publishes the terminal record even if the backup
// context was cancelled.
func (s *MegaBackupService) finishBackup(ctx context.Context, record *models.MegaBackupRecord, backupErr error) (*models.MegaBackupRecord, error) {
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(backupErr, ctxErr) {
		backupErr = errors.Join(backupErr, ctxErr)
	}
	completedAt := models.Now()
	record.CompletedAt = &completedAt
	record.Status = "completed"
	if backupErr != nil {
		record.Status = "failed"
		record.ErrorMessage = backupErr.Error()
	}

	finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.repo.UpdateHistory(finalCtx, record); err != nil {
		return nil, fmt.Errorf("updating backup outcome: %w", errors.Join(err, backupErr))
	}
	s.publishBackupEvent(finalCtx, eventbus.ActionStatus, record)
	return record, backupErr
}

func (s *MegaBackupService) loadBackupConfig(ctx context.Context) (*models.MegaBackupConfig, error) {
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
	return cfg, nil
}

// StartBackup creates a backup record and launches the backup in a background goroutine.
func (s *MegaBackupService) StartBackup(ctx context.Context, backupType string) (*models.MegaBackupRecord, error) {
	if backupType == "" {
		backupType = "manual"
	}
	if backupType != "manual" && backupType != "scheduled" {
		return nil, &ValidationError{Field: "backupType", Message: "must be 'manual' or 'scheduled'"}
	}

	cfg, err := s.loadBackupConfig(ctx)
	if err != nil {
		return nil, err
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
	ctx = WithActivity(ctx, megaBackupSubResource, strconv.FormatInt(id, 10))
	s.publishBackupEvent(ctx, eventbus.ActionCreated, record)
	if err := s.prepareSnapshot(ctx, record, cfg); err != nil {
		_, finishErr := s.finishBackup(ctx, record, err)
		return nil, finishErr
	}

	// Pass a value copy so the background worker can update its record after
	// the HTTP handler accepts the backup.
	//#nosec G118 -- the background copy must outlive the initiating HTTP request
	go s.runBackupAsync(context.WithoutCancel(ctx), *record, cfg)
	return record, nil
}

// runBackupAsync performs the backup, verification, and retention in the background.
func (s *MegaBackupService) runBackupAsync(ctx context.Context, record models.MegaBackupRecord, cfg *models.MegaBackupConfig) {
	defer func() {
		if r := recover(); r != nil {
			_, err := s.finishBackup(ctx, &record, fmt.Errorf("backup panic: %v", r))
			s.logger.ErrorContext(ctx, "mega backup: finishing backup", slog.Int64("backupID", record.ID), slog.Any("err", err))
		}
	}()

	if _, err := s.runPreparedSnapshot(ctx, &record, cfg); err != nil {
		s.logger.ErrorContext(ctx, "mega backup: finishing backup", slog.Int64("backupID", record.ID), slog.Any("err", err))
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

	cfg, err := s.GetConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	result, err := s.verifySnapshot(ctx, record, cfg)
	if err != nil {
		return nil, err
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

func (s *MegaBackupService) verifySnapshot(ctx context.Context, record *models.MegaBackupRecord, cfg *models.MegaBackupConfig) (*models.MegaBackupVerifyResult, error) {
	manifest, err := s.repo.GetManifestEntries(ctx, record.ID)
	if err != nil {
		return nil, fmt.Errorf("getting manifest entries: %w", err)
	}
	if problem := backupManifestProblem(record, manifest); problem != "" {
		return &models.MegaBackupVerifyResult{Status: "failed", Details: problem + ". Snapshot file checks were skipped."}, nil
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
	if record.MetadataDBBackedUp && !result.MetadataDBOK {
		result.Status = "failed"
	}
	return result, nil
}

func backupManifestProblem(record *models.MegaBackupRecord, manifest []models.MegaBackupManifestEntry) string {
	if record.TotalFiles == 0 && !record.MetadataDBBackedUp {
		return "backup contains neither metadata.db nor library files"
	}
	if int64(len(manifest)) != record.TotalFiles {
		return fmt.Sprintf("backup manifest has %d files, expected %d", len(manifest), record.TotalFiles)
	}
	// The manifest is loaded in relative path order. Each path represents
	// one file, including when earlier records had no uniqueness check.
	for i := 1; i < len(manifest); i++ {
		if manifest[i].RelativePath == manifest[i-1].RelativePath {
			return fmt.Sprintf("backup manifest contains duplicate path %q", manifest[i].RelativePath)
		}
	}
	return ""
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

	if problem := backupManifestProblem(record, manifest); problem != "" {
		return nil, &ValidationError{
			Field: "backupId", Message: "backup manifest is incomplete. Recover available files from the snapshot directory.",
			Detail: problem,
		}
	}

	result, err := s.engine.Restore(ctx, record.DestinationPath, req.TargetPath, req.PathPattern, req.RestoreDB, manifest, req.DryRun)
	if err != nil {
		return nil, fmt.Errorf("restoring backup: %w", err)
	}

	return result, nil
}

// applyRetention keeps separate quotas for available catalog-bearing and
// files-only snapshots. It preserves unavailable snapshots for offline recovery.
func (s *MegaBackupService) applyRetention(ctx context.Context, maxCount int) error {
	snapshots, err := s.repo.ListRetentionCandidates(ctx)
	if err != nil {
		return fmt.Errorf("listing backups for retention: %w", err)
	}
	kept := make(map[bool]int, 2)
	var failures []error
	for _, snapshot := range snapshots {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		if err := checkRetentionSnapshot(snapshot); err != nil {
			failures = append(failures, fmt.Errorf("checking old backup %d: %w", snapshot.ID, err))
			continue
		}
		if kept[snapshot.MetadataDBBackedUp] < maxCount {
			kept[snapshot.MetadataDBBackedUp]++
			continue
		}
		if err := os.RemoveAll(snapshot.DestinationPath); err != nil {
			failures = append(failures, fmt.Errorf("removing old backup %d: %w", snapshot.ID, err))
			continue
		}
		if err := s.repo.DeleteHistory(ctx, snapshot.ID); err != nil && !errors.Is(err, db.ErrNotFound) {
			failures = append(failures, fmt.Errorf("deleting old backup %d: %w", snapshot.ID, err))
		}
	}
	return errors.Join(failures...)
}

func checkRetentionSnapshot(snapshot db.MegaBackupSnapshot) error {
	info, err := os.Lstat(snapshot.DestinationPath)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("snapshot path is not a directory")
	}
	root, err := os.OpenRoot(snapshot.DestinationPath)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	var expected []string
	if snapshot.MetadataDBBackedUp {
		expected = append(expected, "metadata.db")
	}
	if snapshot.TotalFiles > 0 {
		sample := filepath.FromSlash(snapshot.FirstRelativePath)
		if !filepath.IsLocal(sample) {
			return fmt.Errorf("snapshot manifest sample %q is not local", snapshot.FirstRelativePath)
		}
		expected = append(expected, sample)
	}
	for _, name := range expected {
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("snapshot file %q is not a regular file", name)
		}
		file, err := storage.OpenRootFileReadOnly(root, name)
		if err != nil {
			return fmt.Errorf("opening snapshot file %q: %w", name, err)
		}
		opened, statErr := file.Stat()
		if err := errors.Join(statErr, file.Close()); err != nil {
			return fmt.Errorf("checking opened snapshot file %q: %w", name, err)
		}
		if !opened.Mode().IsRegular() {
			return fmt.Errorf("opened snapshot file %q is not a regular file", name)
		}
	}
	return nil
}

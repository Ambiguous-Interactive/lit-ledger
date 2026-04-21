package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wallstop/lit-ledger/internal/backup"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// megaBackupConfigKey is the app_config key used to store mega backup settings.
const megaBackupConfigKey = "mega_library_backup"
const ownerOnlyDirPerm = 0o700

// MegaBackupService orchestrates mega library backup, verification, and restore operations.
type MegaBackupService struct {
	repo       *db.MegaBackupRepository
	engine     *backup.MegaLibraryEngine
	configRepo *db.ConfigRepository
}

// NewMegaBackupService returns a MegaBackupService backed by the given dependencies.
func NewMegaBackupService(repo *db.MegaBackupRepository, engine *backup.MegaLibraryEngine, configRepo *db.ConfigRepository) *MegaBackupService {
	return &MegaBackupService{
		repo:       repo,
		engine:     engine,
		configRepo: configRepo,
	}
}

// validatePath checks that a path is absolute and clean (no traversal components).
func validatePath(field, p string) error {
	if p == "" {
		return &ValidationError{Field: field, Message: "is required"}
	}
	cleaned := filepath.Clean(p)
	if !filepath.IsAbs(cleaned) {
		return &ValidationError{Field: field, Message: "must be an absolute path"}
	}
	if strings.Contains(p, "..") {
		return &ValidationError{Field: field, Message: "must not contain path traversal components"}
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

	// Create timestamped snapshot directory using record ID for uniqueness.
	snapshotDir := filepath.Join(cfg.DestinationPath, fmt.Sprintf("%s-%d", time.Now().UTC().Format("2006-01-02T15-04-05"), id))
	if err := os.MkdirAll(snapshotDir, ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating snapshot directory: %w", err)
	}
	record.DestinationPath = snapshotDir
	if err := s.repo.UpdateHistory(ctx, record); err != nil {
		return nil, fmt.Errorf("updating backup record with snapshot path: %w", err)
	}

	// Launch backup in background goroutine.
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
				s.repo.UpdateHistory(ctx, record)
			}
		}
	}()

	ctx := context.Background()

	record, err := s.repo.GetHistory(ctx, id)
	if err != nil {
		return
	}

	// Get previous manifest for incremental comparison. If this fails, the
	// backup proceeds as a full (non-incremental) backup.
	previousManifest, manifestErr := s.repo.GetLatestManifest(ctx)
	if manifestErr != nil {
		log.Printf("warning: could not load previous manifest, performing full backup: %v", manifestErr)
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
		s.repo.UpdateHistory(ctx, record)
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
		s.repo.CreateManifestEntries(ctx, id, backupResult.ManifestEntries)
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

	s.repo.UpdateHistory(ctx, record)

	if cfg.RetentionCount > 0 {
		s.applyRetention(ctx, cfg.RetentionCount)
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
	return nil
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
	return s.repo.DeleteHistory(ctx, id)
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

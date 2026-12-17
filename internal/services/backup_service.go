package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/pathutil"
)

// ErrDatabaseBackupUnsupported reports that the built-in database backup is
// unavailable because it copies a SQLite file. Postgres deployments rely on
// their database provider's backups instead.
var ErrDatabaseBackupUnsupported = errors.New("database backups are unavailable on Postgres; use the database provider's backups")

// BackupService orchestrates backup and restore operations.
type BackupService struct {
	repo   *db.BackupRepository
	engine *backup.Engine
	dbConn *db.DB
	logger *slog.Logger
}

// setLogger implements loggerSetter so [WithLogger] can wire a logger.
func (s *BackupService) setLogger(logger *slog.Logger) { s.logger = logger }

// NewBackupService returns a BackupService backed by the given repository,
// backup engine, and database connection.
func NewBackupService(repo *db.BackupRepository, engine *backup.Engine, dbConn *db.DB, opts ...Option) *BackupService {
	svc := &BackupService{
		repo:   repo,
		engine: engine,
		dbConn: dbConn,
		logger: discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// CreateBackup triggers a new backup and records it in history.
func (s *BackupService) CreateBackup(ctx context.Context, backupType string) (*models.BackupRecord, error) {
	if backupType == "" {
		backupType = "manual"
	}
	if backupType != "manual" && backupType != "scheduled" {
		return nil, &ValidationError{Field: "type", Message: "must be 'manual' or 'scheduled'"}
	}
	if s.dbConn.Dialect().Name() != dialect.NameSQLite {
		return nil, ErrDatabaseBackupUnsupported
	}

	now := models.Now()
	record := &models.BackupRecord{
		Filename:  "pending",
		Type:      backupType,
		Status:    models.BackupStatusRunning,
		StartedAt: now,
	}

	id, err := s.repo.Create(ctx, record)
	if err != nil {
		return nil, fmt.Errorf("creating backup record: %w", err)
	}
	record.ID = id

	filename, sizeBytes, backupErr := s.engine.CreateBackup(ctx, s.dbConn.Writer())
	if backupErr != nil {
		// Update the record to reflect failure.
		completedAt := models.Now()
		record.Status = models.BackupStatusFailed
		record.ErrorMessage = backupErr.Error()
		record.CompletedAt = &completedAt
		if updateErr := s.repo.Update(ctx, record); updateErr != nil {
			return nil, fmt.Errorf("updating failed backup record: %w (backup error: %v)", updateErr, backupErr)
		}
		return record, nil
	}

	completedAt := models.Now()
	record.Filename = filename
	record.SizeBytes = sizeBytes
	record.Status = models.BackupStatusCompleted
	record.CompletedAt = &completedAt

	if err := s.repo.Update(ctx, record); err != nil {
		return nil, fmt.Errorf("updating completed backup record: %w", err)
	}

	return record, nil
}

// ListBackups returns backup history records with pagination.
func (s *BackupService) ListBackups(ctx context.Context, limit, offset int) ([]models.BackupRecord, int, error) {
	return s.repo.List(ctx, limit, offset)
}

// GetBackup returns a single backup record by ID.
func (s *BackupService) GetBackup(ctx context.Context, id int64) (*models.BackupRecord, error) {
	return s.repo.GetByID(ctx, id)
}

// DeleteBackup removes a backup file and its history record.
func (s *BackupService) DeleteBackup(ctx context.Context, id int64) error {
	record, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("getting backup record: %w", err)
	}

	// Attempt to delete the file from disk. Ignore file-not-found errors
	// since the file may have already been removed.
	if record.Filename != "" && record.Filename != "pending" {
		if delErr := s.engine.DeleteBackup(record.Filename); delErr != nil {
			// Log but don't fail — the record should still be cleaned up.
			// If the file doesn't match the pattern or doesn't exist, continue.
			s.logger.Warn("backup service: unable to delete backup file",
				slog.String("filename", record.Filename),
				slog.Int64("record_id", record.ID),
				slog.Any("err", delErr),
			)
		}
	}

	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("deleting backup record: %w", err)
	}

	return nil
}

// VerifyBackup checks the integrity of a backup file.
func (s *BackupService) VerifyBackup(ctx context.Context, id int64) error {
	record, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("getting backup record: %w", err)
	}

	if record.Status != models.BackupStatusCompleted {
		return &ValidationError{Field: "status", Message: "can only verify completed backups"}
	}

	if err := s.engine.VerifyBackup(ctx, record.Filename); err != nil {
		return fmt.Errorf("verifying backup: %w", err)
	}

	return nil
}

// GetBackupFilePath returns a validated full file path for a backup record's
// archive. It enforces that the resolved path remains inside the backup
// directory.
func (s *BackupService) GetBackupFilePath(record *models.BackupRecord) (string, error) {
	if record == nil {
		return "", fmt.Errorf("backup record is nil")
	}
	if record.Filename == "" {
		return "", fmt.Errorf("backup %d has empty filename", record.ID)
	}

	backupDir := filepath.Clean(s.engine.BackupDir())
	resolved := filepath.Clean(filepath.Join(backupDir, record.Filename))
	if !pathutil.HasPathPrefix(resolved, backupDir) {
		return "", fmt.Errorf("backup %d filename %q resolves outside backup directory", record.ID, record.Filename)
	}

	info, err := os.Lstat(resolved)
	if err != nil {
		return "", fmt.Errorf("stat backup %d file path: %w", record.ID, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("backup %d filename %q resolves to symlink, refusing to serve", record.ID, record.Filename)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("backup %d filename %q is not a regular file", record.ID, record.Filename)
	}

	return resolved, nil
}

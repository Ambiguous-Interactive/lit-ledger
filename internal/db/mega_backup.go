package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// MegaBackupRepository provides database operations for mega library backup tracking.
type MegaBackupRepository struct {
	db *DB
}

// NewMegaBackupRepository returns a MegaBackupRepository backed by the given DB.
func NewMegaBackupRepository(db *DB) *MegaBackupRepository {
	return &MegaBackupRepository{db: db}
}

// CreateHistory inserts a new mega backup history record and returns its ID.
func (r *MegaBackupRepository) CreateHistory(ctx context.Context, record *models.MegaBackupRecord) (int64, error) {
	metadataDB := int64(0)
	if record.MetadataDBBackedUp {
		metadataDB = 1
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO mega_backup_history
		(source_path, destination_path, backup_type, status, total_files, total_size,
		 files_copied, bytes_copied, files_skipped, metadata_db_backed_up,
		 verification_status, verification_details, error_message, started_at, completed_at, duration_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		record.SourcePath,
		record.DestinationPath,
		record.BackupType,
		record.Status,
		record.TotalFiles,
		record.TotalSize,
		record.FilesCopied,
		record.BytesCopied,
		record.FilesSkipped,
		metadataDB,
		record.VerificationStatus,
		record.VerificationDetails,
		record.ErrorMessage,
		record.StartedAt,
		nullUnixTimePtr(record.CompletedAt),
		record.DurationMs,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting mega backup history: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	record.ID = id
	return id, nil
}

// UpdateHistory updates an existing mega backup history record.
func (r *MegaBackupRepository) UpdateHistory(ctx context.Context, record *models.MegaBackupRecord) error {
	metadataDB := int64(0)
	if record.MetadataDBBackedUp {
		metadataDB = 1
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE mega_backup_history SET
		 source_path = ?, destination_path = ?, backup_type = ?, status = ?,
		 total_files = ?, total_size = ?, files_copied = ?, bytes_copied = ?,
		 files_skipped = ?, metadata_db_backed_up = ?,
		 verification_status = ?, verification_details = ?, error_message = ?,
		 started_at = ?, completed_at = ?, duration_ms = ?
		WHERE id = ?`,
		record.SourcePath,
		record.DestinationPath,
		record.BackupType,
		record.Status,
		record.TotalFiles,
		record.TotalSize,
		record.FilesCopied,
		record.BytesCopied,
		record.FilesSkipped,
		metadataDB,
		record.VerificationStatus,
		record.VerificationDetails,
		record.ErrorMessage,
		record.StartedAt,
		nullUnixTimePtr(record.CompletedAt),
		record.DurationMs,
		record.ID,
	)
	if err != nil {
		return fmt.Errorf("updating mega backup history: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("mega backup record %d: %w", record.ID, ErrNotFound)
	}
	return nil
}

// GetHistory retrieves a mega backup history record by ID.
func (r *MegaBackupRepository) GetHistory(ctx context.Context, id int64) (*models.MegaBackupRecord, error) {
	var rec models.MegaBackupRecord
	var completedAt sql.NullInt64
	var metadataDB int64

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, source_path, destination_path, backup_type, status,
		 total_files, total_size, files_copied, bytes_copied, files_skipped,
		 metadata_db_backed_up, verification_status, verification_details,
		 error_message, started_at, completed_at, duration_ms
		FROM mega_backup_history WHERE id = ?`, id).Scan(
		&rec.ID, &rec.SourcePath, &rec.DestinationPath, &rec.BackupType, &rec.Status,
		&rec.TotalFiles, &rec.TotalSize, &rec.FilesCopied, &rec.BytesCopied, &rec.FilesSkipped,
		&metadataDB, &rec.VerificationStatus, &rec.VerificationDetails,
		&rec.ErrorMessage, &rec.StartedAt, &completedAt, &rec.DurationMs,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning mega backup history: %w", err)
	}

	rec.MetadataDBBackedUp = metadataDB != 0
	if completedAt.Valid {
		t := models.UnixTime{}
		if scanErr := t.Scan(completedAt.Int64); scanErr == nil {
			rec.CompletedAt = &t
		}
	}

	return &rec, nil
}

// ListHistory retrieves mega backup history records with pagination, newest first.
func (r *MegaBackupRepository) ListHistory(ctx context.Context, limit, offset int) ([]models.MegaBackupRecord, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	var total int
	if err := r.db.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM mega_backup_history`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting mega backup history for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, source_path, destination_path, backup_type, status,
		 total_files, total_size, files_copied, bytes_copied, files_skipped,
		 metadata_db_backed_up, verification_status, verification_details,
		 error_message, started_at, completed_at, duration_ms
		FROM mega_backup_history
		ORDER BY started_at DESC
		LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing mega backup history (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var records []models.MegaBackupRecord
	for rows.Next() {
		var rec models.MegaBackupRecord
		var completedAt sql.NullInt64
		var metadataDB int64

		if err := rows.Scan(
			&rec.ID, &rec.SourcePath, &rec.DestinationPath, &rec.BackupType, &rec.Status,
			&rec.TotalFiles, &rec.TotalSize, &rec.FilesCopied, &rec.BytesCopied, &rec.FilesSkipped,
			&metadataDB, &rec.VerificationStatus, &rec.VerificationDetails,
			&rec.ErrorMessage, &rec.StartedAt, &completedAt, &rec.DurationMs,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning mega backup history row: %w", err)
		}

		rec.MetadataDBBackedUp = metadataDB != 0
		if completedAt.Valid {
			t := models.UnixTime{}
			if scanErr := t.Scan(completedAt.Int64); scanErr == nil {
				rec.CompletedAt = &t
			}
		}

		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating mega backup history rows: %w", err)
	}
	return records, total, nil
}

// DeleteHistory removes a mega backup history record by ID. Associated manifest entries
// are deleted by ON DELETE CASCADE.
func (r *MegaBackupRepository) DeleteHistory(ctx context.Context, id int64) error {
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM mega_backup_history WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("deleting mega backup history: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("mega backup record %d: %w", id, ErrNotFound)
	}
	return nil
}

// CreateManifestEntry inserts a single manifest entry and returns its ID.
func (r *MegaBackupRepository) CreateManifestEntry(ctx context.Context, entry *models.MegaBackupManifestEntry) (int64, error) {
	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO mega_backup_manifest
		(backup_id, file_path, relative_path, file_size, mod_time, sha256_hash)
		VALUES (?, ?, ?, ?, ?, ?)`,
		entry.BackupID,
		entry.FilePath,
		entry.RelativePath,
		entry.FileSize,
		entry.ModTime,
		entry.SHA256Hash,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting mega backup manifest entry: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	entry.ID = id
	return id, nil
}

// CreateManifestEntries batch-inserts manifest entries for a backup.
func (r *MegaBackupRepository) CreateManifestEntries(ctx context.Context, backupID int64, entries []models.MegaBackupManifestEntry) error {
	if len(entries) == 0 {
		return nil
	}

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO mega_backup_manifest
		(backup_id, file_path, relative_path, file_size, mod_time, sha256_hash)
		VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("preparing manifest insert: %w", err)
	}
	defer stmt.Close()

	for i := range entries {
		_, err := stmt.ExecContext(ctx,
			backupID,
			entries[i].FilePath,
			entries[i].RelativePath,
			entries[i].FileSize,
			entries[i].ModTime,
			entries[i].SHA256Hash,
		)
		if err != nil {
			return fmt.Errorf("inserting manifest entry %d: %w", i, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing manifest entries: %w", err)
	}
	return nil
}

// GetManifestEntries retrieves all manifest entries for a given backup.
func (r *MegaBackupRepository) GetManifestEntries(ctx context.Context, backupID int64) ([]models.MegaBackupManifestEntry, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, backup_id, file_path, relative_path, file_size, mod_time, sha256_hash, created_at
		FROM mega_backup_manifest
		WHERE backup_id = ?
		ORDER BY relative_path`, backupID)
	if err != nil {
		return nil, fmt.Errorf("querying manifest entries: %w", err)
	}
	defer rows.Close()

	var entries []models.MegaBackupManifestEntry
	for rows.Next() {
		var e models.MegaBackupManifestEntry
		if err := rows.Scan(
			&e.ID, &e.BackupID, &e.FilePath, &e.RelativePath,
			&e.FileSize, &e.ModTime, &e.SHA256Hash, &e.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning manifest entry: %w", err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating manifest entries: %w", err)
	}
	return entries, nil
}

// GetLatestManifest retrieves manifest entries from the most recent completed backup.
func (r *MegaBackupRepository) GetLatestManifest(ctx context.Context) ([]models.MegaBackupManifestEntry, error) {
	// Find the latest completed backup ID.
	var latestID int64
	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id FROM mega_backup_history
		WHERE status = 'completed'
		ORDER BY started_at DESC
		LIMIT 1`).Scan(&latestID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("finding latest completed backup: %w", err)
	}

	return r.GetManifestEntries(ctx, latestID)
}

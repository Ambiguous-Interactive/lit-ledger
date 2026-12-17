package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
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

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO mega_backup_history
		(source_path, destination_path, backup_type, status, total_files, total_size,
		 files_copied, bytes_copied, files_skipped, metadata_db_backed_up,
		 verification_status, verification_details, error_message, started_at, completed_at, duration_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; record fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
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
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting mega backup history: %w", err)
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

	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE mega_backup_history SET
		 source_path = ?, destination_path = ?, backup_type = ?, status = ?,
		 total_files = ?, total_size = ?, files_copied = ?, bytes_copied = ?,
		 files_skipped = ?, metadata_db_backed_up = ?,
		 verification_status = ?, verification_details = ?, error_message = ?,
		 started_at = ?, completed_at = ?, duration_ms = ?
		WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; record fields and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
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

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, source_path, destination_path, backup_type, status,
		 total_files, total_size, files_copied, bytes_copied, files_skipped,
		 metadata_db_backed_up, verification_status, verification_details,
		 error_message, started_at, completed_at, duration_ms
		FROM mega_backup_history WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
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
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM mega_backup_history")
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := r.db.Reader().QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting mega backup history for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, source_path, destination_path, backup_type, status,
		 total_files, total_size, files_copied, bytes_copied, files_skipped,
		 metadata_db_backed_up, verification_status, verification_details,
		 error_message, started_at, completed_at, duration_ms
		FROM mega_backup_history
		ORDER BY started_at DESC, id DESC
		LIMIT ? OFFSET ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, limit, offset)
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

// MegaBackupSnapshot describes the files expected on disk for a retention candidate.
type MegaBackupSnapshot struct {
	ID                 int64
	DestinationPath    string
	MetadataDBBackedUp bool
	TotalFiles         int64
	FirstRelativePath  string
}

// ListRetentionCandidates materializes eligible history rows newest first. The
// caller checks their on-disk contents before counting them toward retention.
func (r *MegaBackupRepository) ListRetentionCandidates(ctx context.Context) ([]MegaBackupSnapshot, error) {
	query := `
		WITH manifests AS (
			SELECT backup_id, COUNT(id) AS file_count, COUNT(DISTINCT relative_path) AS path_count,
				MIN(relative_path) AS first_relative_path
			FROM mega_backup_manifest
			GROUP BY backup_id
		)
		SELECT h.id, h.destination_path, h.metadata_db_backed_up <> 0, h.total_files,
			COALESCE(m.first_relative_path, '')
		FROM mega_backup_history h
		LEFT JOIN manifests m ON m.backup_id = h.id
		WHERE h.status = 'completed' AND h.verification_status NOT IN ('failed', 'error')
		  AND (h.metadata_db_backed_up <> 0 OR h.total_files > 0)
		  AND COALESCE(m.file_count, 0) = h.total_files
		  AND COALESCE(m.path_count, 0) = h.total_files
		ORDER BY h.started_at DESC, h.id DESC`

	rows, err := r.db.Reader().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing mega backup retention candidates: %w", err)
	}
	defer rows.Close()

	var snapshots []MegaBackupSnapshot
	for rows.Next() {
		var snapshot MegaBackupSnapshot
		if err := rows.Scan(&snapshot.ID, &snapshot.DestinationPath, &snapshot.MetadataDBBackedUp,
			&snapshot.TotalFiles, &snapshot.FirstRelativePath); err != nil {
			return nil, fmt.Errorf("scanning mega backup retention candidate: %w", err)
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots, rows.Err()
}

// DeleteHistory removes a mega backup history record by ID. Associated manifest entries
// are deleted by ON DELETE CASCADE.
func (r *MegaBackupRepository) DeleteHistory(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM mega_backup_history WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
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
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO mega_backup_manifest
		(backup_id, file_path, relative_path, file_size, mod_time, sha256_hash)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; entry fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		entry.BackupID,
		entry.FilePath,
		entry.RelativePath,
		entry.FileSize,
		entry.ModTime,
		entry.SHA256Hash,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting mega backup manifest entry: %w", err)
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

	insertQuery := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO mega_backup_manifest
		(backup_id, file_path, relative_path, file_size, mod_time, sha256_hash)
		VALUES (?, ?, ?, ?, ?, ?)`)

	//#nosec G701 -- insertQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; entry fields are still bound as parameters
	stmt, err := tx.PrepareContext(ctx, insertQuery)
	if err != nil {
		return fmt.Errorf("preparing manifest insert: %w", err)
	}
	defer stmt.Close()

	for i := range entries {
		result, err := stmt.ExecContext(ctx,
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
		written, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("checking inserted manifest entry %d: %w", i, err)
		}
		if written != 1 {
			return fmt.Errorf("inserting manifest entry %d: expected one inserted row, got %d", i, written)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing manifest entries: %w", err)
	}
	return nil
}

// GetManifestEntries retrieves all manifest entries for a given backup.
func (r *MegaBackupRepository) GetManifestEntries(ctx context.Context, backupID int64) ([]models.MegaBackupManifestEntry, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, backup_id, file_path, relative_path, file_size, mod_time, sha256_hash, created_at
		FROM mega_backup_manifest
		WHERE backup_id = ?
		ORDER BY relative_path`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; backup id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, backupID)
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
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id FROM mega_backup_history
		WHERE status = 'completed'
		ORDER BY started_at DESC, id DESC
		LIMIT 1`)

	var latestID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	err := r.db.Reader().QueryRowContext(ctx, query).Scan(&latestID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("finding latest completed backup: %w", err)
	}

	return r.GetManifestEntries(ctx, latestID)
}

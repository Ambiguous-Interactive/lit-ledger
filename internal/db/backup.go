package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// BackupRepository provides database operations for backup history tracking.
type BackupRepository struct {
	db *DB
}

// NewBackupRepository returns a BackupRepository backed by the given DB.
func NewBackupRepository(db *DB) *BackupRepository {
	return &BackupRepository{db: db}
}

// Create inserts a new backup record in running state and returns its ID.
func (r *BackupRepository) Create(ctx context.Context, record *models.BackupRecord) (int64, error) {
	if record == nil {
		return 0, fmt.Errorf("backup record is nil")
	}

	switch record.Status {
	case "", models.BackupStatusRunning:
		record.Status = models.BackupStatusRunning
	default:
		return 0, fmt.Errorf("new backup record must have status %q, got %q", models.BackupStatusRunning, record.Status)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO backup_history (filename, size_bytes, type, status, started_at, completed_at, error_message, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; record fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		record.Filename,
		record.SizeBytes,
		record.Type,
		record.Status,
		record.StartedAt,
		nullUnixTimePtr(record.CompletedAt),
		nullString(record.ErrorMessage),
		nullString(record.Notes),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting backup record: %w", err)
	}

	record.ID = id
	return id, nil
}

// Update updates a backup record (typically to set status, size, completed_at).
func (r *BackupRepository) Update(ctx context.Context, record *models.BackupRecord) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE backup_history SET filename = ?, size_bytes = ?, type = ?, status = ?, started_at = ?, completed_at = ?, error_message = ?, notes = ?
		WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; record fields and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		record.Filename,
		record.SizeBytes,
		record.Type,
		record.Status,
		record.StartedAt,
		nullUnixTimePtr(record.CompletedAt),
		nullString(record.ErrorMessage),
		nullString(record.Notes),
		record.ID,
	)
	if err != nil {
		return fmt.Errorf("updating backup record: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("backup record %d: %w", record.ID, ErrNotFound)
	}
	return nil
}

// GetByID retrieves a backup record by ID.
func (r *BackupRepository) GetByID(ctx context.Context, id int64) (*models.BackupRecord, error) {
	var rec models.BackupRecord
	var completedAt sql.NullInt64
	var errorMessage, notes sql.NullString

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, filename, size_bytes, type, status, started_at, completed_at, error_message, notes
		FROM backup_history WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
		&rec.ID, &rec.Filename, &rec.SizeBytes, &rec.Type, &rec.Status,
		&rec.StartedAt, &completedAt, &errorMessage, &notes,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning backup record: %w", err)
	}

	if completedAt.Valid {
		t := models.UnixTime{}
		if err := t.Scan(completedAt.Int64); err != nil {
			return nil, fmt.Errorf("scanning completed_at for backup %d: %w", rec.ID, err)
		}
		rec.CompletedAt = &t
	}
	rec.ErrorMessage = errorMessage.String
	rec.Notes = notes.String

	return &rec, nil
}

// List retrieves backup records with pagination, newest first.
func (r *BackupRepository) List(ctx context.Context, limit, offset int) ([]models.BackupRecord, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	tx, err := r.db.Reader().BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, 0, fmt.Errorf("starting backup list read transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM backup_history")
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := tx.QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting backup records: %w", err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, filename, size_bytes, type, status, started_at, completed_at, error_message, notes
		FROM backup_history
		ORDER BY started_at DESC
		LIMIT ? OFFSET ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := tx.QueryContext(ctx, query, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing backup records: %w", err)
	}
	defer rows.Close()

	var records []models.BackupRecord
	for rows.Next() {
		var rec models.BackupRecord
		var completedAt sql.NullInt64
		var errorMessage, notes sql.NullString

		if err := rows.Scan(
			&rec.ID, &rec.Filename, &rec.SizeBytes, &rec.Type, &rec.Status,
			&rec.StartedAt, &completedAt, &errorMessage, &notes,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning backup record row: %w", err)
		}

		if completedAt.Valid {
			t := models.UnixTime{}
			if err := t.Scan(completedAt.Int64); err != nil {
				return nil, 0, fmt.Errorf("scanning completed_at for backup %d: %w", rec.ID, err)
			}
			rec.CompletedAt = &t
		}
		rec.ErrorMessage = errorMessage.String
		rec.Notes = notes.String

		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating backup record rows: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("committing backup list read transaction: %w", err)
	}
	return records, total, nil
}

// Delete removes a backup record by ID.
func (r *BackupRepository) Delete(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM backup_history WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting backup record: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("backup record %d: %w", id, ErrNotFound)
	}
	return nil
}

// nullUnixTimePtr converts a *UnixTime to a driver-compatible value.
func nullUnixTimePtr(t *models.UnixTime) any {
	if t == nil || t.Time.IsZero() {
		return nil
	}
	return t.Time.UnixMilli()
}

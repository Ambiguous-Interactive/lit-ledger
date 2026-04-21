package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// ImportHistoryRepository provides database operations for import history tracking.
type ImportHistoryRepository struct {
	db *DB
}

// NewImportHistoryRepository returns an ImportHistoryRepository backed by the given DB.
func NewImportHistoryRepository(db *DB) *ImportHistoryRepository {
	return &ImportHistoryRepository{db: db}
}

// Create inserts a new import history record and returns its ID.
func (r *ImportHistoryRepository) Create(ctx context.Context, record *models.ImportHistory) (int64, error) {
	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO import_history (source, filename, record_count, imported_at, status, errors)
		VALUES (?, ?, ?, ?, ?, ?)`,
		record.Source,
		nullString(record.Filename),
		nullIntPreserveZero(record.RecordCount),
		record.ImportedAt,
		record.Status,
		nullString(record.Errors),
	)
	if err != nil {
		return 0, fmt.Errorf("inserting import history record: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	record.ID = id
	return id, nil
}

// Update updates an import history record by ID.
func (r *ImportHistoryRepository) Update(ctx context.Context, record *models.ImportHistory) error {
	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE import_history SET source = ?, filename = ?, record_count = ?, imported_at = ?, status = ?, errors = ?
		WHERE id = ?`,
		record.Source,
		nullString(record.Filename),
		nullIntPreserveZero(record.RecordCount),
		record.ImportedAt,
		record.Status,
		nullString(record.Errors),
		record.ID,
	)
	if err != nil {
		return fmt.Errorf("updating import history record: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("import history record %d: %w", record.ID, ErrNotFound)
	}
	return nil
}

// GetByID retrieves an import history record by ID.
func (r *ImportHistoryRepository) GetByID(ctx context.Context, id int64) (*models.ImportHistory, error) {
	var rec models.ImportHistory
	var filename, errors sql.NullString
	var recordCount sql.NullInt64

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, source, filename, record_count, imported_at, status, errors
		FROM import_history WHERE id = ?`, id).Scan(
		&rec.ID, &rec.Source, &filename, &recordCount, &rec.ImportedAt, &rec.Status, &errors,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning import history record: %w", err)
	}

	rec.Filename = filename.String
	rec.RecordCount = 0
	if recordCount.Valid {
		rec.RecordCount = int(recordCount.Int64)
	}
	rec.Errors = errors.String

	return &rec, nil
}

// List retrieves import history records with pagination, newest first.
func (r *ImportHistoryRepository) List(ctx context.Context, limit, offset int) ([]models.ImportHistory, int, error) {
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
	if err := r.db.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM import_history`).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting import history records for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, source, filename, record_count, imported_at, status, errors
		FROM import_history
		ORDER BY imported_at DESC
		LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing import history records (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var records []models.ImportHistory
	for rows.Next() {
		var rec models.ImportHistory
		var filename, errors sql.NullString
		var recordCount sql.NullInt64

		if err := rows.Scan(
			&rec.ID, &rec.Source, &filename, &recordCount, &rec.ImportedAt, &rec.Status, &errors,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning import history record row: %w", err)
		}

		rec.Filename = filename.String
		rec.RecordCount = 0
		if recordCount.Valid {
			rec.RecordCount = int(recordCount.Int64)
		}
		rec.Errors = errors.String

		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating import history record rows: %w", err)
	}
	return records, total, nil
}

// Delete removes an import history record by ID.
func (r *ImportHistoryRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM import_history WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("deleting import history record: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("import history record %d: %w", id, ErrNotFound)
	}
	return nil
}

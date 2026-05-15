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
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO import_history (source, filename, record_count, imported_at, status, errors)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; record fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		record.Source,
		nullString(record.Filename),
		nullIntPreserveZero(record.RecordCount),
		record.ImportedAt,
		record.Status,
		nullString(record.Errors),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting import history record: %w", err)
	}

	record.ID = id
	return id, nil
}

// Update updates an import history record by ID.
func (r *ImportHistoryRepository) Update(ctx context.Context, record *models.ImportHistory) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE import_history SET source = ?, filename = ?, record_count = ?, imported_at = ?, status = ?, errors = ?
		WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; record fields and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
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

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, source, filename, record_count, imported_at, status, errors
		FROM import_history WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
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

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM import_history")
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := r.db.Reader().QueryRowContext(ctx, countQuery).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting import history records for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, source, filename, record_count, imported_at, status, errors
		FROM import_history
		ORDER BY imported_at DESC
		LIMIT ? OFFSET ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, limit, offset)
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
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM import_history WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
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

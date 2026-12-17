package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ImportHistoryRepository provides database operations for import history tracking.
type ImportHistoryRepository struct {
	db *DB
}

const importHistorySelectColumns = `id, library_id, source, filename, record_count, imported_at, status, errors`

var importHistorySelectColumnsAliased = deriveAliasedColumns(importHistorySelectColumns, "ih")

// NewImportHistoryRepository returns an ImportHistoryRepository backed by the given DB.
func NewImportHistoryRepository(db *DB) *ImportHistoryRepository {
	return &ImportHistoryRepository{db: db}
}

// Create inserts a new import history record and returns its ID.
func (r *ImportHistoryRepository) Create(ctx context.Context, record *models.ImportHistory) (int64, error) {
	libraryID, err := defaultLibraryIDWhenUnset("import history repository", record.LibraryID)
	if err != nil {
		return 0, err
	}
	record.LibraryID = libraryID

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO import_history (library_id, source, filename, record_count, imported_at, status, errors)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; record fields are still bound as parameters
	err = r.db.Writer().QueryRowContext(ctx,
		query,
		record.LibraryID,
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
	source, updateSource := importHistorySourceUpdate(record.Source)
	libraryID, updateLibraryID, err := libraryIDUpdate("import history repository", record.LibraryID)
	if err != nil {
		return err
	}

	query := `
		UPDATE import_history SET`
	args := []any{}
	if updateLibraryID {
		query += ` library_id = ?,`
		args = append(args, libraryID)
		record.LibraryID = libraryID
	}
	if updateSource {
		query += ` source = ?,`
		args = append(args, source)
		record.Source = source
	}
	query += ` filename = ?, record_count = ?, imported_at = ?, status = ?, errors = ?
		WHERE id = ?`
	args = append(args,
		nullString(record.Filename),
		nullIntPreserveZero(record.RecordCount),
		record.ImportedAt,
		record.Status,
		nullString(record.Errors),
		record.ID,
	)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; record fields and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, r.db.Dialect().RewritePlaceholders(query), args...)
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
	if !updateLibraryID || !updateSource {
		libraryID, source, err := r.currentImportHistoryPreservedFields(ctx, record.ID)
		if err != nil {
			return err
		}
		if !updateLibraryID {
			record.LibraryID = libraryID
		}
		if !updateSource {
			record.Source = source
		}
	}
	return nil
}

func importHistorySourceUpdate(source string) (string, bool) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return "", false
	}
	return trimmed, true
}

func (r *ImportHistoryRepository) currentImportHistoryPreservedFields(ctx context.Context, recordID int64) (int64, string, error) {
	query := r.db.Dialect().RewritePlaceholders(`SELECT library_id, source FROM import_history WHERE id = ?`)
	var libraryID int64
	var source string
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; recordID is still bound as a parameter
	if err := r.db.Writer().QueryRowContext(ctx, query, recordID).Scan(&libraryID, &source); err != nil {
		return 0, "", fmt.Errorf("reading import history record %d preserved fields after update: %w", recordID, err)
	}
	return models.NormalizeLibraryIDForRead(libraryID), source, nil
}

// GetByID retrieves an import history record by ID.
func (r *ImportHistoryRepository) GetByID(ctx context.Context, id int64) (*models.ImportHistory, error) {
	query := r.db.Dialect().RewritePlaceholders(
		"SELECT " + importHistorySelectColumns + " FROM import_history WHERE id = ?",
	)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	return scanImportHistoryRecord(r.db.Reader().QueryRowContext(ctx, query, id))
}

// GetByIDAdminVisibleToUser retrieves an import history record only when
// userID has an active library_admin membership in the record's library.
func (r *ImportHistoryRepository) GetByIDAdminVisibleToUser(ctx context.Context, id, userID int64) (*models.ImportHistory, error) {
	if err := requirePositiveUserID("import history repository admin visibility", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(
		"SELECT " + importHistorySelectColumnsAliased +
			" FROM import_history ih WHERE ih.id = ? AND " + libraryAdminVisibleToUserCondition("ih.library_id"),
	)
	args := appendLibraryAdminVisibleToUserArgs([]any{id}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids/roles are still bound as parameters
	return scanImportHistoryRecord(r.db.Reader().QueryRowContext(ctx, query, args...))
}

// List retrieves import history records with pagination, newest first.
func (r *ImportHistoryRepository) List(ctx context.Context, limit, offset int) ([]models.ImportHistory, int, error) {
	return r.list(ctx, limit, offset, 0)
}

// ListAdminVisibleToUser retrieves import history records for libraries where
// userID has an active library_admin membership.
func (r *ImportHistoryRepository) ListAdminVisibleToUser(ctx context.Context, userID int64, limit, offset int) ([]models.ImportHistory, int, error) {
	if err := requirePositiveUserID("import history repository admin visibility list", userID); err != nil {
		return nil, 0, err
	}
	return r.list(ctx, limit, offset, userID)
}

func (r *ImportHistoryRepository) list(ctx context.Context, limit, offset int, visibilityScope int64) ([]models.ImportHistory, int, error) {
	limit, offset = normalizePagination(limit, offset)

	fromClause := "FROM import_history ih"
	whereClause := ""
	var args []any
	if visibilityScope > 0 {
		whereClause = " WHERE " + libraryAdminVisibleToUserCondition("ih.library_id")
		args = appendLibraryAdminVisibleToUserArgs(args, visibilityScope)
	}

	countQuery := r.db.Dialect().RewritePlaceholders("SELECT COUNT(*) " + fromClause + whereClause)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting import history records for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	query := r.db.Dialect().RewritePlaceholders(
		"SELECT " + importHistorySelectColumnsAliased + " " + fromClause + whereClause +
			" ORDER BY imported_at DESC, id DESC LIMIT ? OFFSET ?",
	)
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, limit, offset)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing import history records (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var records []models.ImportHistory
	for rows.Next() {
		rec, err := scanImportHistoryRecord(rows)
		if err != nil {
			return nil, 0, err
		}
		records = append(records, *rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating import history record rows: %w", err)
	}
	return records, total, nil
}

// DeleteAdminVisibleToUser removes an import history record only when userID
// has an active library_admin membership in the record's library.
func (r *ImportHistoryRepository) DeleteAdminVisibleToUser(ctx context.Context, id, userID int64) error {
	if err := requirePositiveUserID("import history repository admin visibility delete", userID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders(
		"DELETE FROM import_history WHERE id = ? AND " + libraryAdminVisibleToUserCondition("import_history.library_id"),
	)
	args := appendLibraryAdminVisibleToUserArgs([]any{id}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids/roles are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("deleting admin-visible import history record: %w", err)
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

type importHistoryScanner interface {
	Scan(dest ...any) error
}

func scanImportHistoryRecord(scanner importHistoryScanner) (*models.ImportHistory, error) {
	var rec models.ImportHistory
	var filename, errors sql.NullString
	var recordCount sql.NullInt64

	err := scanner.Scan(
		&rec.ID,
		&rec.LibraryID,
		&rec.Source,
		&filename,
		&recordCount,
		&rec.ImportedAt,
		&rec.Status,
		&errors,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning import history record: %w", err)
	}

	rec.LibraryID = models.NormalizeLibraryIDForRead(rec.LibraryID)
	rec.Filename = filename.String
	rec.RecordCount = 0
	if recordCount.Valid {
		rec.RecordCount = int(recordCount.Int64)
	}
	rec.Errors = errors.String
	return &rec, nil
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

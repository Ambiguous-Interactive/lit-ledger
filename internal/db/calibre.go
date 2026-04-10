package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// CalibreRepository provides database operations for Calibre integration tables.
type CalibreRepository struct {
	db *DB
}

// NewCalibreRepository returns a CalibreRepository backed by the given DB.
func NewCalibreRepository(db *DB) *CalibreRepository {
	return &CalibreRepository{db: db}
}

// CreateLibrary inserts a new Calibre library and returns its ID.
func (r *CalibreRepository) CreateLibrary(ctx context.Context, lib *models.CalibreLibrary) (int64, error) {
	if lib.CreatedAt.Time.IsZero() {
		lib.CreatedAt = models.Now()
	}
	if lib.UpdatedAt.Time.IsZero() {
		lib.UpdatedAt = models.Now()
	}

	isActive := int64(0)
	if lib.IsActive {
		isActive = 1
	}

	var lastSyncAt sql.NullInt64
	if lib.LastSyncAt != nil && !lib.LastSyncAt.Time.IsZero() {
		lastSyncAt = sql.NullInt64{Int64: lib.LastSyncAt.Time.UnixMilli(), Valid: true}
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO calibre_libraries (name, library_path, is_active, last_sync_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		lib.Name,
		lib.LibraryPath,
		isActive,
		lastSyncAt,
		lib.CreatedAt,
		lib.UpdatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting calibre library: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	lib.ID = id
	return id, nil
}

// GetLibrary retrieves a Calibre library by ID.
func (r *CalibreRepository) GetLibrary(ctx context.Context, id int64) (*models.CalibreLibrary, error) {
	row := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, name, library_path, is_active, last_sync_at, created_at, updated_at
		FROM calibre_libraries WHERE id = ?`, id)

	lib, err := scanCalibreLibrary(row)
	if err != nil {
		return nil, err
	}
	return lib, nil
}

// GetLibraryByPath retrieves a Calibre library by its library path.
func (r *CalibreRepository) GetLibraryByPath(ctx context.Context, path string) (*models.CalibreLibrary, error) {
	row := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, name, library_path, is_active, last_sync_at, created_at, updated_at
		FROM calibre_libraries WHERE library_path = ?`, path)

	lib, err := scanCalibreLibrary(row)
	if err != nil {
		return nil, err
	}
	return lib, nil
}

// ListLibraries returns all Calibre libraries.
func (r *CalibreRepository) ListLibraries(ctx context.Context) ([]models.CalibreLibrary, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, name, library_path, is_active, last_sync_at, created_at, updated_at
		FROM calibre_libraries ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("listing calibre libraries: %w", err)
	}
	defer rows.Close()

	var libs []models.CalibreLibrary
	for rows.Next() {
		var lib models.CalibreLibrary
		var isActive sql.NullInt64
		var lastSyncAt sql.NullInt64

		if err := rows.Scan(&lib.ID, &lib.Name, &lib.LibraryPath, &isActive, &lastSyncAt, &lib.CreatedAt, &lib.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning calibre library row: %w", err)
		}

		lib.IsActive = isActive.Int64 == 1
		if lastSyncAt.Valid {
			ut := models.UnixTime{}
			if err := ut.Scan(lastSyncAt.Int64); err != nil {
				return nil, fmt.Errorf("scanning last_sync_at: %w", err)
			}
			lib.LastSyncAt = &ut
		}

		libs = append(libs, lib)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre library rows: %w", err)
	}
	return libs, nil
}

// UpdateLibrary modifies an existing Calibre library.
func (r *CalibreRepository) UpdateLibrary(ctx context.Context, lib *models.CalibreLibrary) error {
	lib.UpdatedAt = models.Now()

	isActive := int64(0)
	if lib.IsActive {
		isActive = 1
	}

	var lastSyncAt sql.NullInt64
	if lib.LastSyncAt != nil && !lib.LastSyncAt.Time.IsZero() {
		lastSyncAt = sql.NullInt64{Int64: lib.LastSyncAt.Time.UnixMilli(), Valid: true}
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE calibre_libraries SET name = ?, library_path = ?, is_active = ?, last_sync_at = ?, updated_at = ?
		WHERE id = ?`,
		lib.Name,
		lib.LibraryPath,
		isActive,
		lastSyncAt,
		lib.UpdatedAt,
		lib.ID,
	)
	if err != nil {
		return fmt.Errorf("updating calibre library: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre library %d: %w", lib.ID, ErrNotFound)
	}
	return nil
}

// DeleteLibrary removes a Calibre library by ID.
func (r *CalibreRepository) DeleteLibrary(ctx context.Context, id int64) error {
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM calibre_libraries WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("deleting calibre library: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre library %d: %w", id, ErrNotFound)
	}
	return nil
}

// UpdateLastSyncAt updates the last_sync_at timestamp for a Calibre library.
func (r *CalibreRepository) UpdateLastSyncAt(ctx context.Context, libraryID int64, syncAt models.UnixTime) error {
	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE calibre_libraries SET last_sync_at = ?, updated_at = ? WHERE id = ?`,
		syncAt, models.Now(), libraryID,
	)
	if err != nil {
		return fmt.Errorf("updating calibre library last_sync_at: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre library %d: %w", libraryID, ErrNotFound)
	}
	return nil
}

// CreateSyncLog inserts a new sync log entry and returns its ID.
func (r *CalibreRepository) CreateSyncLog(ctx context.Context, log *models.CalibreSyncLog) (int64, error) {
	if log.StartedAt.Time.IsZero() {
		log.StartedAt = models.Now()
	}
	if log.Status == "" {
		log.Status = "running"
	}

	var completedAt sql.NullInt64
	if log.CompletedAt != nil && !log.CompletedAt.Time.IsZero() {
		completedAt = sql.NullInt64{Int64: log.CompletedAt.Time.UnixMilli(), Valid: true}
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO calibre_sync_log (library_id, status, books_added, books_updated, books_skipped, error_message, started_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		log.LibraryID,
		log.Status,
		log.BooksAdded,
		log.BooksUpdated,
		log.BooksSkipped,
		nullString(log.ErrorMessage),
		log.StartedAt,
		completedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting calibre sync log: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	log.ID = id
	return id, nil
}

// UpdateSyncLog updates an existing sync log entry with results.
func (r *CalibreRepository) UpdateSyncLog(ctx context.Context, log *models.CalibreSyncLog) error {
	var completedAt sql.NullInt64
	if log.CompletedAt != nil && !log.CompletedAt.Time.IsZero() {
		completedAt = sql.NullInt64{Int64: log.CompletedAt.Time.UnixMilli(), Valid: true}
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE calibre_sync_log SET status = ?, books_added = ?, books_updated = ?, books_skipped = ?, error_message = ?, completed_at = ?
		WHERE id = ?`,
		log.Status,
		log.BooksAdded,
		log.BooksUpdated,
		log.BooksSkipped,
		nullString(log.ErrorMessage),
		completedAt,
		log.ID,
	)
	if err != nil {
		return fmt.Errorf("updating calibre sync log: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre sync log %d: %w", log.ID, ErrNotFound)
	}
	return nil
}

// ListSyncLogs returns paginated sync logs for a library with total count.
func (r *CalibreRepository) ListSyncLogs(ctx context.Context, libraryID int64, limit, offset int) ([]models.CalibreSyncLog, int, error) {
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
	if err := r.db.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM calibre_sync_log WHERE library_id = ?`,
		libraryID,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting calibre sync logs: %w", err)
	}

	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, library_id, status, books_added, books_updated, books_skipped, error_message, started_at, completed_at
		FROM calibre_sync_log WHERE library_id = ?
		ORDER BY started_at DESC
		LIMIT ? OFFSET ?`,
		libraryID, limit, offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("listing calibre sync logs: %w", err)
	}
	defer rows.Close()

	var logs []models.CalibreSyncLog
	for rows.Next() {
		var log models.CalibreSyncLog
		var errorMessage sql.NullString
		var completedAt sql.NullInt64

		if err := rows.Scan(
			&log.ID, &log.LibraryID, &log.Status,
			&log.BooksAdded, &log.BooksUpdated, &log.BooksSkipped,
			&errorMessage, &log.StartedAt, &completedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning calibre sync log row: %w", err)
		}

		log.ErrorMessage = errorMessage.String
		if completedAt.Valid {
			ut := models.UnixTime{}
			if err := ut.Scan(completedAt.Int64); err != nil {
				return nil, 0, fmt.Errorf("scanning completed_at: %w", err)
			}
			log.CompletedAt = &ut
		}

		logs = append(logs, log)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating calibre sync log rows: %w", err)
	}
	return logs, total, nil
}

// CreateBookMapping inserts a new Calibre book mapping and returns its ID.
func (r *CalibreRepository) CreateBookMapping(ctx context.Context, mapping *models.CalibreBookMapping) (int64, error) {
	if mapping.LastSyncAt.Time.IsZero() {
		mapping.LastSyncAt = models.Now()
	}

	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO calibre_book_mappings (library_id, calibre_book_id, book_id, last_sync_at)
		VALUES (?, ?, ?, ?)`,
		mapping.LibraryID,
		mapping.CalibreBookID,
		mapping.BookID,
		mapping.LastSyncAt,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting calibre book mapping: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	mapping.ID = id
	return id, nil
}

// GetBookMappingByCalibreID retrieves a book mapping by library ID and Calibre book ID.
func (r *CalibreRepository) GetBookMappingByCalibreID(ctx context.Context, libraryID, calibreBookID int64) (*models.CalibreBookMapping, error) {
	row := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, library_id, calibre_book_id, book_id, last_sync_at
		FROM calibre_book_mappings WHERE library_id = ? AND calibre_book_id = ?`,
		libraryID, calibreBookID,
	)

	var m models.CalibreBookMapping
	err := row.Scan(&m.ID, &m.LibraryID, &m.CalibreBookID, &m.BookID, &m.LastSyncAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning calibre book mapping: %w", err)
	}
	return &m, nil
}

// GetBookMappingByBookID retrieves a book mapping by book ID.
func (r *CalibreRepository) GetBookMappingByBookID(ctx context.Context, bookID int64) (*models.CalibreBookMapping, error) {
	row := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, library_id, calibre_book_id, book_id, last_sync_at
		FROM calibre_book_mappings WHERE book_id = ?`, bookID,
	)

	var m models.CalibreBookMapping
	err := row.Scan(&m.ID, &m.LibraryID, &m.CalibreBookID, &m.BookID, &m.LastSyncAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning calibre book mapping: %w", err)
	}
	return &m, nil
}

// UpdateBookMappingLastSync updates the last_sync_at timestamp for a book mapping.
func (r *CalibreRepository) UpdateBookMappingLastSync(ctx context.Context, id int64, syncAt models.UnixTime) error {
	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE calibre_book_mappings SET last_sync_at = ? WHERE id = ?`,
		syncAt, id,
	)
	if err != nil {
		return fmt.Errorf("updating calibre book mapping last_sync_at: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre book mapping %d: %w", id, ErrNotFound)
	}
	return nil
}

// ListBookMappings returns all book mappings for a library.
func (r *CalibreRepository) ListBookMappings(ctx context.Context, libraryID int64) ([]models.CalibreBookMapping, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, library_id, calibre_book_id, book_id, last_sync_at
		FROM calibre_book_mappings WHERE library_id = ?
		ORDER BY id`, libraryID,
	)
	if err != nil {
		return nil, fmt.Errorf("listing calibre book mappings: %w", err)
	}
	defer rows.Close()

	var mappings []models.CalibreBookMapping
	for rows.Next() {
		var m models.CalibreBookMapping
		if err := rows.Scan(&m.ID, &m.LibraryID, &m.CalibreBookID, &m.BookID, &m.LastSyncAt); err != nil {
			return nil, fmt.Errorf("scanning calibre book mapping row: %w", err)
		}
		mappings = append(mappings, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre book mapping rows: %w", err)
	}
	return mappings, nil
}

// DeleteBookMapping removes a book mapping by ID.
func (r *CalibreRepository) DeleteBookMapping(ctx context.Context, id int64) error {
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM calibre_book_mappings WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("deleting calibre book mapping: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre book mapping %d: %w", id, ErrNotFound)
	}
	return nil
}

// scanCalibreLibrary scans a single Calibre library from a *sql.Row.
func scanCalibreLibrary(row *sql.Row) (*models.CalibreLibrary, error) {
	var lib models.CalibreLibrary
	var isActive sql.NullInt64
	var lastSyncAt sql.NullInt64

	err := row.Scan(&lib.ID, &lib.Name, &lib.LibraryPath, &isActive, &lastSyncAt, &lib.CreatedAt, &lib.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning calibre library: %w", err)
	}

	lib.IsActive = isActive.Int64 == 1
	if lastSyncAt.Valid {
		ut := models.UnixTime{}
		if err := ut.Scan(lastSyncAt.Int64); err != nil {
			return nil, fmt.Errorf("scanning last_sync_at: %w", err)
		}
		lib.LastSyncAt = &ut
	}

	return &lib, nil
}

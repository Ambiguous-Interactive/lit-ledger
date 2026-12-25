package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// sha256HexPattern matches a canonical lowercase-hex SHA-256 digest: exactly
// 64 characters drawn from [0-9a-f]. The pattern is intentionally a strict
// mirror of migration 013's BEFORE-INSERT trigger; repository methods that
// write file_hash validate against it before issuing SQL so a bad value
// surfaces as a repo-level error rather than a driver-level constraint error.
var sha256HexPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

const emptyCalibreFileHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// IsCanonicalSHA256Hex reports whether s is a 64-character lowercase-hex
// SHA-256 digest as accepted by the file_hash triggers. It is exported for
// use by services that want to fail fast without dispatching an insert.
func IsCanonicalSHA256Hex(s string) bool {
	return sha256HexPattern.MatchString(s)
}

// CalibreRepository provides database operations for Calibre integration tables.
type CalibreRepository struct {
	db *DB
}

// NewCalibreRepository returns a CalibreRepository backed by the given DB.
func NewCalibreRepository(db *DB) *CalibreRepository {
	return &CalibreRepository{db: db}
}

func (r *CalibreRepository) rewrite(query string) string {
	return r.db.Dialect().RewritePlaceholders(query)
}

func (r *CalibreRepository) greatestInt64Expr(left, right string) string {
	if r.db.Dialect().Name() == dialect.NamePostgres {
		return "GREATEST(" + left + ", " + right + ")"
	}
	return "MAX(" + left + ", " + right + ")"
}

func (r *CalibreRepository) libraryIDsAggregateExpr() string {
	if r.db.Dialect().Name() == dialect.NamePostgres {
		return "json_agg(DISTINCT library_id ORDER BY library_id)::TEXT"
	}
	return "json_group_array(DISTINCT library_id)"
}

const insertCalibreBookPresenceSQL = `INSERT INTO calibre_book_presence
	    (sync_log_id, library_id, calibre_book_id, book_id, file_hash, observed_at)
	 VALUES (?, ?, ?, ?, ?, ?)
	 RETURNING id`

// InsertDigitalFileForEdition inserts a digital_files row for a newly-imported
// Calibre book format against an edition that the caller has already created
// (typically via EditionsRepository.UpsertByBookSourceFormat). Returns the
// digital_file id so callers can refer to it later for
// UpdateDigitalFileHash calls on subsequent syncs.
//
// As of the migration-021 dedup fix, edition rows are NO LONGER created here.
// The legacy InsertDigitalFileForCalibreFormat wrote a fresh
// `(book_id, NULL, format)` editions row on every call, which — combined
// with the UpsertByBookSourceFormat-based dual-write in the sync service —
// produced the duplicate rows that made migration 021 trip
// editions_unique_bst. Callers now upsert the edition FIRST, then pass the
// resulting id here so digital_files.edition_id resolves to a single
// canonical edition per (book, source, format).
//
// editionID MUST reference an existing editions.id. A zero or orphan id is
// rejected by the FK (if foreign_keys=ON) or by the subsequent join from
// the book detail page.
//
// fileHash may be empty (sql.NullString NULL) if the format could not be
// hashed; otherwise it must be a canonical lowercase-hex SHA-256 digest
// (validated client-side by the same rule as UpdateDigitalFileHash).
func (r *CalibreRepository) InsertDigitalFileForEdition(
	ctx context.Context,
	editionID int64,
	filePath string,
	fileHash string,
	calibreBookID int64,
) (int64, error) {
	if editionID <= 0 {
		return 0, fmt.Errorf("calibre repo: insert digital file: editionID must be > 0")
	}
	var hashVal sql.NullString
	if fileHash != "" {
		if !IsCanonicalSHA256Hex(fileHash) {
			return 0, fmt.Errorf("calibre repo: insert digital file: hash must be 64 lowercase hex characters")
		}
		hashVal = sql.NullString{String: fileHash, Valid: true}
	}

	query := r.rewrite(
		`INSERT INTO digital_files (edition_id, file_path, file_hash, calibre_id)
		 VALUES (?, ?, ?, ?)
		 RETURNING id`)
	var dfID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; digital file fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		editionID, filePath, hashVal, calibreBookID,
	).Scan(&dfID)
	if err != nil {
		return 0, fmt.Errorf("inserting digital_file: %w", err)
	}
	return dfID, nil
}

// CreateLibrary inserts a new Calibre library and returns its ID.
func (r *CalibreRepository) CreateLibrary(ctx context.Context, lib *models.CalibreLibrary) (int64, error) {
	ownerLibraryID, err := defaultLibraryIDWhenUnset("calibre repository", lib.OwnerLibraryID)
	if err != nil {
		return 0, err
	}
	lib.OwnerLibraryID = ownerLibraryID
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

	query := r.rewrite(
		`INSERT INTO calibre_libraries (owner_library_id, name, library_path, is_active, last_sync_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library fields are still bound as parameters
	err = r.db.Writer().QueryRowContext(ctx,
		query,
		lib.OwnerLibraryID,
		lib.Name,
		lib.LibraryPath,
		isActive,
		lastSyncAt,
		lib.CreatedAt,
		lib.UpdatedAt,
	).Scan(&lib.ID)
	if err != nil {
		return 0, fmt.Errorf("inserting calibre library: %w", err)
	}

	return lib.ID, nil
}

// GetLibrary retrieves a Calibre library by ID.
func (r *CalibreRepository) GetLibrary(ctx context.Context, id int64) (*models.CalibreLibrary, error) {
	query := r.rewrite(
		`SELECT id, owner_library_id, name, library_path, is_active, last_sync_at, created_at, updated_at
		FROM calibre_libraries WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, id)

	lib, err := scanCalibreLibrary(row)
	if err != nil {
		return nil, err
	}
	return lib, nil
}

// GetLibraryByPath retrieves a Calibre library by its library path.
func (r *CalibreRepository) GetLibraryByPath(ctx context.Context, path string) (*models.CalibreLibrary, error) {
	query := r.rewrite(
		`SELECT id, owner_library_id, name, library_path, is_active, last_sync_at, created_at, updated_at
		FROM calibre_libraries WHERE library_path = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; path is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, path)

	lib, err := scanCalibreLibrary(row)
	if err != nil {
		return nil, err
	}
	return lib, nil
}

// ListLibraries returns all Calibre libraries.
func (r *CalibreRepository) ListLibraries(ctx context.Context) ([]models.CalibreLibrary, error) {
	query := r.rewrite(`SELECT id, owner_library_id, name, library_path, is_active, last_sync_at, created_at, updated_at
		FROM calibre_libraries ORDER BY id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing calibre libraries: %w", err)
	}
	defer rows.Close()

	var libs []models.CalibreLibrary
	for rows.Next() {
		var lib models.CalibreLibrary
		var isActive sql.NullInt64
		var lastSyncAt sql.NullInt64

		if err := rows.Scan(&lib.ID, &lib.OwnerLibraryID, &lib.Name, &lib.LibraryPath, &isActive, &lastSyncAt, &lib.CreatedAt, &lib.UpdatedAt); err != nil {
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
	ownerLibraryID, updateOwnerLibraryID, err := libraryIDUpdate("calibre repository", lib.OwnerLibraryID)
	if err != nil {
		return err
	}
	lib.UpdatedAt = models.Now()

	isActive := int64(0)
	if lib.IsActive {
		isActive = 1
	}

	var lastSyncAt sql.NullInt64
	if lib.LastSyncAt != nil && !lib.LastSyncAt.Time.IsZero() {
		lastSyncAt = sql.NullInt64{Int64: lib.LastSyncAt.Time.UnixMilli(), Valid: true}
	}

	query := `UPDATE calibre_libraries SET`
	args := []any{}
	if updateOwnerLibraryID {
		query += ` owner_library_id = ?,`
		args = append(args, ownerLibraryID)
		lib.OwnerLibraryID = ownerLibraryID
	}
	query += ` name = ?, library_path = ?, is_active = ?, last_sync_at = ?, updated_at = ?
		WHERE id = ?`
	args = append(args, lib.Name, lib.LibraryPath, isActive, lastSyncAt, lib.UpdatedAt, lib.ID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library fields are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, r.rewrite(query), args...)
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
	if !updateOwnerLibraryID {
		ownerLibraryID, err := r.currentCalibreOwnerLibraryID(ctx, lib.ID)
		if err != nil {
			return err
		}
		lib.OwnerLibraryID = ownerLibraryID
	}
	return nil
}

func (r *CalibreRepository) currentCalibreOwnerLibraryID(ctx context.Context, libraryID int64) (int64, error) {
	query := r.rewrite(`SELECT owner_library_id FROM calibre_libraries WHERE id = ?`)
	var ownerLibraryID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; libraryID is still bound as a parameter
	if err := r.db.Writer().QueryRowContext(ctx, query, libraryID).Scan(&ownerLibraryID); err != nil {
		return 0, fmt.Errorf("reading calibre library %d owner_library_id after update: %w", libraryID, err)
	}
	return ownerLibraryID, nil
}

// DeleteLibrary removes a Calibre registration while retaining verified source
// identities so a later registration can reconnect to the catalog books.
func (r *CalibreRepository) DeleteLibrary(ctx context.Context, id int64) error {
	_, err := withSerializableTx(ctx, r.db.Writer(), "delete Calibre library", func(tx *sql.Tx) (struct{}, error) {
		if err := r.archiveVerifiedSourceKeys(ctx, tx, id); err != nil {
			return struct{}{}, err
		}
		query := r.rewrite("DELETE FROM calibre_libraries WHERE id = ?")
		//#nosec G701 -- id is still bound as a parameter
		result, err := tx.ExecContext(ctx, query, id)
		if err != nil {
			return struct{}{}, fmt.Errorf("deleting calibre library: %w", err)
		}

		affected, err := result.RowsAffected()
		if err != nil {
			return struct{}{}, fmt.Errorf("getting rows affected: %w", err)
		}
		if affected == 0 {
			return struct{}{}, fmt.Errorf("calibre library %d: %w", id, ErrNotFound)
		}
		return struct{}{}, nil
	})
	return err
}

// UpdateLastSyncAt updates the last_sync_at timestamp for a Calibre library.
func (r *CalibreRepository) UpdateLastSyncAt(ctx context.Context, libraryID int64, syncAt models.UnixTime) error {
	query := r.rewrite(`UPDATE calibre_libraries SET last_sync_at = ?, updated_at = ? WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; timestamps and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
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

	conflicts, err := json.Marshal(log.TitleConflicts)
	if err != nil {
		return 0, fmt.Errorf("encoding Calibre title conflicts: %w", err)
	}
	fieldConflicts, err := json.Marshal(log.FieldConflicts)
	if err != nil {
		return 0, fmt.Errorf("encoding Calibre field conflicts: %w", err)
	}
	query := r.rewrite(
		`INSERT INTO calibre_sync_log (library_id, status, books_added, books_updated, books_skipped, error_message, started_at, completed_at, title_conflicts, field_conflicts)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; sync log fields are still bound as parameters
	err = r.db.Writer().QueryRowContext(ctx,
		query,
		log.LibraryID,
		log.Status,
		log.BooksAdded,
		log.BooksUpdated,
		log.BooksSkipped,
		nullString(log.ErrorMessage),
		log.StartedAt,
		completedAt,
		string(conflicts),
		string(fieldConflicts),
	).Scan(&log.ID)
	if err != nil {
		return 0, fmt.Errorf("inserting calibre sync log: %w", err)
	}

	return log.ID, nil
}

// UpdateSyncLog updates an existing sync log entry with results.
func (r *CalibreRepository) UpdateSyncLog(ctx context.Context, log *models.CalibreSyncLog) error {
	update := func(writer execer) error {
		updated, err := r.updateSyncLog(ctx, writer, log, false)
		if err == nil && !updated {
			return fmt.Errorf("calibre sync log %d: %w", log.ID, ErrNotFound)
		}
		return err
	}
	if log.Status != "completed" {
		return update(r.db.Writer())
	}
	_, err := withSerializableTx(ctx, r.db.Writer(), "Calibre sync completion", func(tx *sql.Tx) (struct{}, error) {
		if err := update(tx); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, r.completeCalibreFileKeys(ctx, tx, log.ID)
	})
	return err
}

// FailRunningSyncLog records a failed completion only if the sync is still
// running. The completion transaction may have committed before returning an error.
func (r *CalibreRepository) FailRunningSyncLog(ctx context.Context, log *models.CalibreSyncLog) (bool, error) {
	failed := *log
	failed.Status = "failed"
	return r.updateSyncLog(ctx, r.db.Writer(), &failed, true)
}

func (r *CalibreRepository) updateSyncLog(ctx context.Context, writer execer, log *models.CalibreSyncLog, onlyRunning bool) (bool, error) {
	var completedAt sql.NullInt64
	if log.CompletedAt != nil && !log.CompletedAt.Time.IsZero() {
		completedAt = sql.NullInt64{Int64: log.CompletedAt.Time.UnixMilli(), Valid: true}
	}

	conflicts, err := json.Marshal(log.TitleConflicts)
	if err != nil {
		return false, fmt.Errorf("encoding Calibre title conflicts: %w", err)
	}
	fieldConflicts, err := json.Marshal(log.FieldConflicts)
	if err != nil {
		return false, fmt.Errorf("encoding Calibre field conflicts: %w", err)
	}
	query := r.rewrite(
		`UPDATE calibre_sync_log SET status = ?, books_added = ?, books_updated = ?, books_skipped = ?, error_message = ?, completed_at = ?, title_conflicts = ?, field_conflicts = ?
		WHERE id = ? AND (NOT ? OR status = 'running')`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; sync log fields are still bound as parameters
	result, err := writer.ExecContext(ctx, query,
		log.Status,
		log.BooksAdded,
		log.BooksUpdated,
		log.BooksSkipped,
		nullString(log.ErrorMessage),
		completedAt,
		string(conflicts),
		string(fieldConflicts),
		log.ID,
		onlyRunning,
	)
	if err != nil {
		return false, fmt.Errorf("updating calibre sync log: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("getting rows affected: %w", err)
	}
	return affected > 0, nil
}

// Verify reserved keys alongside the completed status. The verified key can
// survive removal of the registration and its presence records.
func (r *CalibreRepository) completeCalibreFileKeys(ctx context.Context, tx *sql.Tx, syncLogID int64) error {
	query := r.rewrite(`WITH reservations AS (
		SELECT MIN(b.id) AS book_id, b.library_id, ? || p.file_hash AS verified_key
		FROM calibre_book_presence p
		JOIN calibre_book_presence_formats f ON f.presence_id = p.id AND f.file_hash = p.file_hash
		JOIN calibre_sync_log s ON s.id = p.sync_log_id AND s.library_id = p.library_id
		JOIN calibre_libraries l ON l.id = p.library_id
		JOIN books b ON b.id = p.book_id AND b.library_id = l.owner_library_id
		JOIN calibre_source_keys k ON k.book_id = b.id AND k.library_id = b.library_id
		WHERE p.sync_log_id = ? AND b.work_key = ? || k.source_key || ':' || p.file_hash
		GROUP BY b.library_id, p.file_hash
		HAVING MIN(b.id) = MAX(b.id)
	)
	UPDATE books AS candidate SET work_key = reservations.verified_key
	FROM reservations WHERE candidate.id = reservations.book_id
		AND NOT EXISTS (SELECT 1 FROM books b
			WHERE b.library_id = reservations.library_id AND b.work_key = reservations.verified_key)`)
	//#nosec G701 -- file-key prefixes and sync log ID are bound parameters
	if _, err := tx.ExecContext(ctx, query, calibreFileKeyPrefix, syncLogID, pendingCalibreFileKeyPrefix); err != nil {
		return fmt.Errorf("completing Calibre file reservations: %w", err)
	}
	return nil
}

// ListSyncLogs returns paginated sync logs for a library with total count.
func (r *CalibreRepository) ListSyncLogs(ctx context.Context, libraryID int64, limit, offset int) ([]models.CalibreSyncLog, int, error) {
	limit, offset = normalizePagination(limit, offset)

	var total int
	countQuery := r.rewrite(`SELECT COUNT(*) FROM calibre_sync_log WHERE library_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx,
		countQuery,
		libraryID,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting calibre sync logs: %w", err)
	}

	listQuery := r.rewrite(
		`SELECT id, library_id, status, books_added, books_updated, books_skipped, error_message, started_at, completed_at, title_conflicts, field_conflicts
		FROM calibre_sync_log WHERE library_id = ?
		ORDER BY started_at DESC, id DESC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery,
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
		var conflicts, fieldConflicts string

		if err := rows.Scan(
			&log.ID, &log.LibraryID, &log.Status,
			&log.BooksAdded, &log.BooksUpdated, &log.BooksSkipped,
			&errorMessage, &log.StartedAt, &completedAt, &conflicts, &fieldConflicts,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning calibre sync log row: %w", err)
		}
		if err := json.Unmarshal([]byte(conflicts), &log.TitleConflicts); err != nil {
			return nil, 0, fmt.Errorf("decoding Calibre title conflicts for sync %d: %w", log.ID, err)
		}
		if err := json.Unmarshal([]byte(fieldConflicts), &log.FieldConflicts); err != nil {
			return nil, 0, fmt.Errorf("decoding Calibre field conflicts for sync %d: %w", log.ID, err)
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

// CurrentTitleConflicts returns the title observations from the latest completed scan.
// CurrentTitleConflicts reads the newest completed sync's title conflicts.
func (r *CalibreRepository) CurrentTitleConflicts(ctx context.Context, libraryID int64) ([]models.CalibreTitleConflict, error) {
	query := r.rewrite(`
		SELECT title_conflicts FROM calibre_sync_log
		WHERE library_id = ? AND status = 'completed'
		ORDER BY id DESC
		LIMIT 1`)
	var encoded string
	//#nosec G701 -- library ID is a bound parameter
	err := r.db.Reader().QueryRowContext(ctx, query, libraryID).Scan(&encoded)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading Calibre title conflicts: %w", err)
	}
	var conflicts []models.CalibreTitleConflict
	if err := json.Unmarshal([]byte(encoded), &conflicts); err != nil {
		return nil, fmt.Errorf("decoding Calibre title conflicts: %w", err)
	}
	return conflicts, nil
}

// CurrentFieldConflicts reads the newest completed sync's metadata-field
// conflicts, the library-settings counterpart of the title conflicts.
func (r *CalibreRepository) CurrentFieldConflicts(ctx context.Context, libraryID int64) ([]models.CalibreFieldConflict, error) {
	query := r.rewrite(`
		SELECT field_conflicts FROM calibre_sync_log
		WHERE library_id = ? AND status = 'completed'
		ORDER BY id DESC
		LIMIT 1`)
	var encoded string
	//#nosec G701 -- library ID is a bound parameter
	err := r.db.Reader().QueryRowContext(ctx, query, libraryID).Scan(&encoded)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading Calibre field conflicts: %w", err)
	}
	var conflicts []models.CalibreFieldConflict
	if err := json.Unmarshal([]byte(encoded), &conflicts); err != nil {
		return nil, fmt.Errorf("decoding Calibre field conflicts: %w", err)
	}
	return conflicts, nil
}

// CreateBookMapping inserts a new Calibre book mapping and returns its ID.
func (r *CalibreRepository) CreateBookMapping(ctx context.Context, mapping *models.CalibreBookMapping) (int64, error) {
	if mapping.LastSyncAt.Time.IsZero() {
		mapping.LastSyncAt = models.Now()
	}
	id, err := r.insertBookMapping(ctx, r.db.Writer(), mapping)
	if err != nil {
		return 0, err
	}
	mapping.ID = id
	return id, nil
}

type calibreMappingWriter interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (r *CalibreRepository) insertBookMapping(ctx context.Context, writer calibreMappingWriter, mapping *models.CalibreBookMapping) (int64, error) {
	query := r.rewrite(
		`INSERT INTO calibre_book_mappings (library_id, calibre_book_id, book_id, last_sync_at, source_title_baseline, source_fields_baseline, source_book_uuid)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; mapping fields are still bound as parameters
	err := writer.QueryRowContext(ctx,
		query,
		mapping.LibraryID,
		mapping.CalibreBookID,
		mapping.BookID,
		mapping.LastSyncAt,
		mapping.SourceTitleBaseline,
		mapping.SourceFieldsBaseline,
		mapping.SourceBookUUID,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting calibre book mapping: %w", err)
	}
	return id, nil
}

// GetBookMappingByCalibreID retrieves a book mapping by library ID and Calibre book ID.
func (r *CalibreRepository) GetBookMappingByCalibreID(ctx context.Context, libraryID, calibreBookID int64) (*models.CalibreBookMapping, error) {
	query := r.rewrite(
		`SELECT id, library_id, calibre_book_id, book_id, last_sync_at, source_title_baseline, source_book_uuid
		FROM calibre_book_mappings WHERE library_id = ? AND calibre_book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; mapping ids are still bound as parameters
	row := r.db.Reader().QueryRowContext(ctx, query,
		libraryID, calibreBookID,
	)

	var m models.CalibreBookMapping
	err := row.Scan(&m.ID, &m.LibraryID, &m.CalibreBookID, &m.BookID, &m.LastSyncAt, &m.SourceTitleBaseline, &m.SourceBookUUID)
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
	query := r.rewrite(
		`SELECT id, library_id, calibre_book_id, book_id, last_sync_at, source_title_baseline, source_book_uuid
		FROM calibre_book_mappings WHERE book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, bookID)

	var m models.CalibreBookMapping
	err := row.Scan(&m.ID, &m.LibraryID, &m.CalibreBookID, &m.BookID, &m.LastSyncAt, &m.SourceTitleBaseline, &m.SourceBookUUID)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning calibre book mapping: %w", err)
	}
	return &m, nil
}

// BookLibraryRoots is the Calibre-library view of a single book: which active
// library roots may hold its files, and whether it is Calibre-mapped at all.
//
// The two are reported together because "no active roots" and "not a Calibre
// book" require opposite handling, and an empty slice alone cannot tell them
// apart.
type BookLibraryRoots struct {
	// ActiveRoots are the on-disk roots of the ACTIVE libraries the book is
	// mapped to, deduplicated and ordered by library id.
	ActiveRoots []string
	// Mapped reports whether any calibre_book_mappings row exists for the
	// book, including rows whose library is deactivated.
	Mapped bool
}

// ListLibraryRootsForBook returns the on-disk roots of the active Calibre
// libraries a book is mapped to, ordered by library id so resolution is
// deterministic.
//
// book_formats.relative_path is relative to the library the book was synced
// from and the row does not record which one, so callers that resolve a book's
// files MUST scope the root to the book rather than picking a library
// instance-wide: with two active libraries, the wrong root fails containment
// and the file appears missing. A book present in several libraries (the
// overlap case) yields several roots; callers try them in order.
//
// Only ACTIVE libraries appear in ActiveRoots, matching the pre-multi-library
// resolver: deactivating a library stops it backing downloads. Mapped reports
// whether the book has any mapping at all, active or not — callers MUST NOT
// treat an empty ActiveRoots as "this book was never synced from Calibre",
// because a book whose libraries have all been deactivated would then fall
// back to an unrelated library and serve its file at the same relative path.
func (r *CalibreRepository) ListLibraryRootsForBook(ctx context.Context, bookID int64) (BookLibraryRoots, error) {
	query := r.rewrite(
		`SELECT cl.library_path, cl.is_active, cbm.asset_root, b.library_id = cl.owner_library_id
		FROM calibre_book_mappings cbm
		JOIN calibre_libraries cl ON cl.id = cbm.library_id
		JOIN books b ON b.id = cbm.book_id
		WHERE cbm.book_id = ?
		ORDER BY cl.id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return BookLibraryRoots{}, fmt.Errorf("listing calibre library roots for book: %w", err)
	}
	defer rows.Close()

	var result BookLibraryRoots
	seen := make(map[string]struct{})
	for rows.Next() {
		var root string
		var isActive sql.NullInt64
		var assetRoot sql.NullString
		var sameOwner bool
		if err := rows.Scan(&root, &isActive, &assetRoot, &sameOwner); err != nil {
			return BookLibraryRoots{}, fmt.Errorf("scanning calibre library root row: %w", err)
		}
		// Any row at all means the book is Calibre-mapped, even when its
		// library is deactivated or its path has been blanked.
		result.Mapped = true
		if isActive.Int64 != 1 || !sameOwner || (assetRoot.Valid && assetRoot.String != root) {
			continue
		}
		// A book can map into the same library twice (two calibre_book_ids),
		// which would otherwise make the caller probe the same root twice.
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		if _, dup := seen[root]; dup {
			continue
		}
		seen[root] = struct{}{}
		result.ActiveRoots = append(result.ActiveRoots, root)
	}
	if err := rows.Err(); err != nil {
		return BookLibraryRoots{}, fmt.Errorf("iterating calibre library root rows: %w", err)
	}
	return result, nil
}

// UpdateBookMappingLastSync updates the last_sync_at timestamp for a book mapping.
func (r *CalibreRepository) UpdateBookMappingLastSync(ctx context.Context, id int64, syncAt models.UnixTime) error {
	query := r.rewrite(`UPDATE calibre_book_mappings SET last_sync_at = ? WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; timestamp and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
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
	query := r.rewrite(
		`SELECT id, library_id, calibre_book_id, book_id, last_sync_at, source_title_baseline, source_book_uuid
		FROM calibre_book_mappings WHERE library_id = ?
		ORDER BY id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, libraryID)
	if err != nil {
		return nil, fmt.Errorf("listing calibre book mappings: %w", err)
	}
	defer rows.Close()

	var mappings []models.CalibreBookMapping
	for rows.Next() {
		var m models.CalibreBookMapping
		if err := rows.Scan(&m.ID, &m.LibraryID, &m.CalibreBookID, &m.BookID, &m.LastSyncAt, &m.SourceTitleBaseline, &m.SourceBookUUID); err != nil {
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
	query := r.rewrite("DELETE FROM calibre_book_mappings WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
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

// CreateBookPresence inserts a single presence row. The caller is responsible
// for setting presence.ObservedAt; if zero we stamp it with Now so the
// trigger's observed_at > 0 CHECK cannot spuriously fail. The UNIQUE index on
// (sync_log_id, library_id, calibre_book_id) will reject duplicates with a
// wrapped constraint error rather than silently replacing.
func (r *CalibreRepository) CreateBookPresence(ctx context.Context, presence *models.CalibreBookPresence) error {
	return r.BulkCreateBookPresence(ctx, []*models.CalibreBookPresence{presence})
}

// BulkCreateBookPresence inserts many presence rows inside a single write
// transaction. Any failure rolls back the whole batch so the caller never
// sees a partially-applied snapshot. Passing an empty slice is a no-op.
func (r *CalibreRepository) BulkCreateBookPresence(ctx context.Context, presences []*models.CalibreBookPresence) error {
	if len(presences) == 0 {
		return nil
	}
	for i, p := range presences {
		if p == nil {
			return fmt.Errorf("calibre repo: bulk create presence: nil entry at index %d", i)
		}
		if p.FileHash != nil && !IsCanonicalSHA256Hex(*p.FileHash) {
			return fmt.Errorf("calibre repo: bulk create presence: entry %d file_hash must be 64 lowercase hex characters", i)
		}
		if len(p.MatchingFileHashes) > 0 && (p.BookID == nil || p.FileHash == nil) {
			return fmt.Errorf("calibre repo: bulk create presence: entry %d matching hashes require a book and representative hash", i)
		}
	}

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin bulk presence tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	insertPresenceQuery := r.rewrite(insertCalibreBookPresenceSQL)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; prepared presence fields are still bound as parameters
	stmt, err := tx.PrepareContext(ctx, insertPresenceQuery)
	if err != nil {
		return fmt.Errorf("prepare bulk presence insert: %w", err)
	}
	defer stmt.Close()
	insertFormat := r.rewrite(`INSERT INTO calibre_book_presence_formats (presence_id, file_hash) VALUES (?, ?)`)

	for i, p := range presences {
		if p.ObservedAt.Time.IsZero() {
			p.ObservedAt = models.Now()
		}
		var bookID sql.NullInt64
		if p.BookID != nil {
			bookID = sql.NullInt64{Int64: *p.BookID, Valid: true}
		}
		var fileHash sql.NullString
		if p.FileHash != nil {
			fileHash = sql.NullString{String: *p.FileHash, Valid: true}
		}

		err := stmt.QueryRowContext(ctx,
			p.SyncLogID, p.LibraryID, p.CalibreBookID, bookID, fileHash, p.ObservedAt,
		).Scan(&p.ID)
		if err != nil {
			return fmt.Errorf("bulk presence insert entry %d: %w", i, err)
		}
		for _, hash := range p.MatchingFileHashes {
			//#nosec G701 -- presence ID and hash are bound parameters
			if _, err := tx.ExecContext(ctx, insertFormat, p.ID, hash); err != nil {
				return fmt.Errorf("recording format hash for presence entry %d: %w", i, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit bulk presence tx: %w", err)
	}
	return nil
}

// ListPresenceForLastCompletedSync returns every presence row belonging to the
// most recent sync_log for this library whose status = 'completed'. It
// deliberately ignores running/failed logs so a crashed sync cannot masquerade
// as "latest observed reality" for diff purposes. Returns an empty slice (not
// an error) when the library has no completed sync yet.
func (r *CalibreRepository) ListPresenceForLastCompletedSync(ctx context.Context, libraryID int64) ([]models.CalibreBookPresence, error) {
	var lastSyncLogID sql.NullInt64
	lastSyncQuery := r.rewrite(`SELECT MAX(id) FROM calibre_sync_log
	  WHERE library_id = ? AND status = 'completed'`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx,
		lastSyncQuery,
		libraryID,
	).Scan(&lastSyncLogID); err != nil {
		return nil, fmt.Errorf("locating last completed sync for library %d: %w", libraryID, err)
	}
	if !lastSyncLogID.Valid {
		return []models.CalibreBookPresence{}, nil
	}

	listQuery := r.rewrite(
		`SELECT id, sync_log_id, library_id, calibre_book_id, book_id, file_hash, observed_at
		 FROM calibre_book_presence
		 WHERE library_id = ? AND sync_log_id = ?
		 ORDER BY id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library and sync ids are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery,
		libraryID, lastSyncLogID.Int64,
	)
	if err != nil {
		return nil, fmt.Errorf("listing presence for last completed sync: %w", err)
	}
	defer rows.Close()

	var out []models.CalibreBookPresence
	for rows.Next() {
		var p models.CalibreBookPresence
		var bookID sql.NullInt64
		var fileHash sql.NullString
		if err := rows.Scan(
			&p.ID, &p.SyncLogID, &p.LibraryID, &p.CalibreBookID,
			&bookID, &fileHash, &p.ObservedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning calibre book presence row: %w", err)
		}
		if bookID.Valid {
			id := bookID.Int64
			p.BookID = &id
		}
		if fileHash.Valid {
			h := fileHash.String
			p.FileHash = &h
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre book presence rows: %w", err)
	}
	if out == nil {
		return []models.CalibreBookPresence{}, nil
	}
	return out, nil
}

// GetFirstSeenForCalibreBook returns the earliest observed_at across all
// presence rows for (library_id, calibre_book_id). Used by the sync diff to
// pin first_seen_at on a newly-emitted tombstone to the oldest evidence of
// the book's existence rather than to the most-recent sync's observation.
// Returns ErrNotFound when there is no presence history at all.
func (r *CalibreRepository) GetFirstSeenForCalibreBook(
	ctx context.Context,
	libraryID, calibreBookID int64,
) (models.UnixTime, error) {
	var minObserved sql.NullInt64
	query := r.rewrite(`SELECT MIN(observed_at) FROM calibre_book_presence
	 WHERE library_id = ? AND calibre_book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library and Calibre book ids are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx,
		query,
		libraryID, calibreBookID,
	).Scan(&minObserved); err != nil {
		return models.UnixTime{}, fmt.Errorf("computing MIN(observed_at) for calibre_book_id %d: %w", calibreBookID, err)
	}
	if !minObserved.Valid {
		return models.UnixTime{}, ErrNotFound
	}
	ut := models.UnixTime{}
	if err := ut.Scan(minObserved.Int64); err != nil {
		return models.UnixTime{}, fmt.Errorf("scanning min observed_at: %w", err)
	}
	return ut, nil
}

// ListActiveTombstones returns every tombstone row for the library whose
// removed_at IS NOT NULL. Callers use this to bulk-check re-appearance
// candidates without issuing O(N) GetTombstone queries per-book during sync.
func (r *CalibreRepository) ListActiveTombstones(
	ctx context.Context,
	libraryID int64,
) ([]models.CalibreBookTombstone, error) {
	query := r.rewrite(
		`SELECT id, library_id, calibre_book_id, book_id, last_hash,
		        first_seen_at, last_seen_at, removed_at
	 FROM calibre_book_tombstones
	 WHERE library_id = ? AND removed_at IS NOT NULL
	 ORDER BY id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, libraryID)
	if err != nil {
		return nil, fmt.Errorf("listing active tombstones: %w", err)
	}
	defer rows.Close()

	var out []models.CalibreBookTombstone
	for rows.Next() {
		var t models.CalibreBookTombstone
		var bookID sql.NullInt64
		var lastHash sql.NullString
		var removedAt sql.NullInt64
		if err := rows.Scan(
			&t.ID, &t.LibraryID, &t.CalibreBookID,
			&bookID, &lastHash, &t.FirstSeenAt, &t.LastSeenAt, &removedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning active tombstone row: %w", err)
		}
		if bookID.Valid {
			id := bookID.Int64
			t.BookID = &id
		}
		if lastHash.Valid {
			h := lastHash.String
			t.LastHash = &h
		}
		if removedAt.Valid {
			ut := models.UnixTime{}
			if err := ut.Scan(removedAt.Int64); err != nil {
				return nil, fmt.Errorf("scanning active tombstone removed_at: %w", err)
			}
			t.RemovedAt = &ut
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating active tombstone rows: %w", err)
	}
	if out == nil {
		return []models.CalibreBookTombstone{}, nil
	}
	return out, nil
}

// UpsertTombstone inserts or updates a tombstone for (library_id,
// calibre_book_id). On conflict the row's last_seen_at is advanced to the
// later of the two values, last_hash is replaced when the incoming value is
// non-NULL (and preserved otherwise), and removed_at is set from the
// incoming value. first_seen_at is preserved by the monotonic trigger and by
// this query: the excluded row's first_seen_at is never written into the
// existing row on conflict.
func (r *CalibreRepository) UpsertTombstone(ctx context.Context, t *models.CalibreBookTombstone) error {
	if t == nil {
		return fmt.Errorf("calibre repo: upsert tombstone: nil tombstone")
	}
	if t.LastHash != nil && !IsCanonicalSHA256Hex(*t.LastHash) {
		return fmt.Errorf("calibre repo: upsert tombstone: last_hash must be 64 lowercase hex characters")
	}

	var bookID sql.NullInt64
	if t.BookID != nil {
		bookID = sql.NullInt64{Int64: *t.BookID, Valid: true}
	}
	var lastHash sql.NullString
	if t.LastHash != nil {
		lastHash = sql.NullString{String: *t.LastHash, Valid: true}
	}
	var removedAt sql.NullInt64
	if t.RemovedAt != nil && !t.RemovedAt.Time.IsZero() {
		removedAt = sql.NullInt64{Int64: t.RemovedAt.Time.UnixMilli(), Valid: true}
	}

	lastSeenExpr := r.greatestInt64Expr("excluded.last_seen_at", "calibre_book_tombstones.last_seen_at")
	updateClause := fmt.Sprintf(`
		     book_id      = COALESCE(excluded.book_id,   calibre_book_tombstones.book_id),
		     last_hash    = COALESCE(excluded.last_hash, calibre_book_tombstones.last_hash),
		     -- The dialect-specific greatest expression relies on last_seen_at being NOT NULL on both sides; the
		     -- schema enforces NOT NULL on the column and the struct scan
		     -- fills excluded.last_seen_at from a non-nil UnixTime.
			     last_seen_at = %s,
			     removed_at   = excluded.removed_at`, lastSeenExpr)
	query := r.rewrite(
		`INSERT INTO calibre_book_tombstones
		    (library_id, calibre_book_id, book_id, last_hash, first_seen_at, last_seen_at, removed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ` + r.db.Dialect().OnConflictDoUpdate(" (library_id, calibre_book_id)", updateClause))
	//#nosec G701 -- query is repository-owned SQL with a dialect-owned greatest expression; tombstone fields are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx,
		query,
		t.LibraryID, t.CalibreBookID, bookID, lastHash,
		t.FirstSeenAt, t.LastSeenAt, removedAt,
	)
	if err != nil {
		return fmt.Errorf("upserting calibre book tombstone: %w", err)
	}
	return nil
}

// ClearTombstone marks a previously-tombstoned book as re-appearing by
// clearing removed_at and advancing last_seen_at to newLastSeenAt. If the
// tombstone row does not exist this is a no-op (no ErrNotFound); callers that
// need the existence signal should probe first. first_seen_at is preserved.
func (r *CalibreRepository) ClearTombstone(ctx context.Context, libraryID, calibreBookID int64, newLastSeenAt models.UnixTime) error {
	lastSeenExpr := r.greatestInt64Expr("?", "last_seen_at")
	query := r.rewrite(
		`UPDATE calibre_book_tombstones
		    SET removed_at   = NULL,
		        last_seen_at = ` + lastSeenExpr + `
		  WHERE library_id = ? AND calibre_book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL with a dialect-owned greatest expression; timestamp and ids are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx,
		query,
		newLastSeenAt, libraryID, calibreBookID,
	)
	if err != nil {
		return fmt.Errorf("clearing calibre book tombstone: %w", err)
	}
	return nil
}

// GetTombstone returns the tombstone for (library_id, calibre_book_id), or
// ErrNotFound when none exists. Used by the sync diff to decide whether a
// re-appearance needs a ClearTombstone call.
func (r *CalibreRepository) GetTombstone(ctx context.Context, libraryID, calibreBookID int64) (*models.CalibreBookTombstone, error) {
	query := r.rewrite(
		`SELECT id, library_id, calibre_book_id, book_id, last_hash,
		        first_seen_at, last_seen_at, removed_at
	 FROM calibre_book_tombstones
	 WHERE library_id = ? AND calibre_book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	row := r.db.Reader().QueryRowContext(ctx, query,
		libraryID, calibreBookID,
	)

	var t models.CalibreBookTombstone
	var bookID sql.NullInt64
	var lastHash sql.NullString
	var removedAt sql.NullInt64
	err := row.Scan(
		&t.ID, &t.LibraryID, &t.CalibreBookID,
		&bookID, &lastHash, &t.FirstSeenAt, &t.LastSeenAt, &removedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning calibre book tombstone: %w", err)
	}
	if bookID.Valid {
		id := bookID.Int64
		t.BookID = &id
	}
	if lastHash.Valid {
		h := lastHash.String
		t.LastHash = &h
	}
	if removedAt.Valid {
		ut := models.UnixTime{}
		if err := ut.Scan(removedAt.Int64); err != nil {
			return nil, fmt.Errorf("scanning removed_at: %w", err)
		}
		t.RemovedAt = &ut
	}
	return &t, nil
}

// ListOverlap returns every row from the calibre_book_overlap VIEW. The view
// groups presence rows from each library's most recent *completed* sync and
// emits one entry per book_id observed in at least two libraries. library_ids
// comes back as a JSON array (see view definition) which we unmarshal via
// models.UnmarshalLibraryIDs so the repo is the single parsing site. Returns
// an empty slice (never nil) when no overlap exists.
func (r *CalibreRepository) ListOverlap(ctx context.Context) ([]models.CalibreOverlapRow, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT book_id, library_ids, library_count
		 FROM calibre_book_overlap
		 ORDER BY book_id`,
	)
	if err != nil {
		return nil, fmt.Errorf("listing calibre book overlap: %w", err)
	}
	defer rows.Close()

	out := []models.CalibreOverlapRow{}
	for rows.Next() {
		var row models.CalibreOverlapRow
		var libraryIDsJSON string
		if err := rows.Scan(&row.BookID, &libraryIDsJSON, &row.LibraryCount); err != nil {
			return nil, fmt.Errorf("scanning calibre book overlap row: %w", err)
		}
		ids, err := models.UnmarshalLibraryIDs(libraryIDsJSON)
		if err != nil {
			return nil, fmt.Errorf("parsing overlap library_ids for book %d: %w", row.BookID, err)
		}
		// The view emits DISTINCT library_ids but does not guarantee any
		// particular order -- sort so callers and tests see a deterministic
		// slice without re-sorting at every call site.
		sortInt64s(ids)
		row.LibraryIDs = ids
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre book overlap rows: %w", err)
	}
	return out, nil
}

// ListPresenceForBook returns every presence row observed for the given
// book_id across every library and every sync run, ordered by observed_at
// ascending. Used by the per-book history timeline so the UI can render a
// chronological view without client-side sorting.
//
// Rows whose book_id has been cleared by ON DELETE SET NULL cascade are not
// returned; query by (library_id, calibre_book_id) for raw forensic access.
func (r *CalibreRepository) ListPresenceForBook(ctx context.Context, bookID int64) ([]models.CalibreBookPresence, error) {
	query := r.rewrite(
		`SELECT id, sync_log_id, library_id, calibre_book_id, book_id, file_hash, observed_at
	 FROM calibre_book_presence
	 WHERE book_id = ?
	 ORDER BY observed_at ASC, id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query,
		bookID,
	)
	if err != nil {
		return nil, fmt.Errorf("listing presence for book %d: %w", bookID, err)
	}
	defer rows.Close()

	out := []models.CalibreBookPresence{}
	for rows.Next() {
		var p models.CalibreBookPresence
		var bID sql.NullInt64
		var fileHash sql.NullString
		if err := rows.Scan(
			&p.ID, &p.SyncLogID, &p.LibraryID, &p.CalibreBookID,
			&bID, &fileHash, &p.ObservedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning presence row for book %d: %w", bookID, err)
		}
		if bID.Valid {
			id := bID.Int64
			p.BookID = &id
		}
		if fileHash.Valid {
			h := fileHash.String
			p.FileHash = &h
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating presence rows for book %d: %w", bookID, err)
	}
	return out, nil
}

// ListTombstonesForBook returns every tombstone whose book_id matches, ordered
// by last_seen_at ascending. Tombstones survive book deletion via
// ON DELETE SET NULL, but this query intentionally filters on the non-null
// book_id so the result aligns with "history of a known logical book".
//
// Rows whose book_id has been cleared by ON DELETE SET NULL cascade are not
// returned; query by (library_id, calibre_book_id) for raw forensic access.
func (r *CalibreRepository) ListTombstonesForBook(ctx context.Context, bookID int64) ([]models.CalibreBookTombstone, error) {
	query := r.rewrite(
		`SELECT id, library_id, calibre_book_id, book_id, last_hash,
		        first_seen_at, last_seen_at, removed_at
	 FROM calibre_book_tombstones
	 WHERE book_id = ?
	 ORDER BY last_seen_at ASC, id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query,
		bookID,
	)
	if err != nil {
		return nil, fmt.Errorf("listing tombstones for book %d: %w", bookID, err)
	}
	defer rows.Close()

	out := []models.CalibreBookTombstone{}
	for rows.Next() {
		var t models.CalibreBookTombstone
		var bID sql.NullInt64
		var lastHash sql.NullString
		var removedAt sql.NullInt64
		if err := rows.Scan(
			&t.ID, &t.LibraryID, &t.CalibreBookID,
			&bID, &lastHash, &t.FirstSeenAt, &t.LastSeenAt, &removedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning tombstone row for book %d: %w", bookID, err)
		}
		if bID.Valid {
			id := bID.Int64
			t.BookID = &id
		}
		if lastHash.Valid {
			h := lastHash.String
			t.LastHash = &h
		}
		if removedAt.Valid {
			ut := models.UnixTime{}
			if err := ut.Scan(removedAt.Int64); err != nil {
				return nil, fmt.Errorf("scanning tombstone removed_at for book %d: %w", bookID, err)
			}
			t.RemovedAt = &ut
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating tombstone rows for book %d: %w", bookID, err)
	}
	return out, nil
}

// FindCalibreFileMatch returns the single catalog book identified by the exact
// files in this owner library. Completed observations contribute verified
// format hashes or representative hashes corroborated by a source file.
// A verified representative key survives registration removal.
// A miss returns a zero ID. Evidence pointing to different books is ambiguous.
func (r *CalibreRepository) FindCalibreFileMatch(ctx context.Context, ownerLibraryID int64, representative string, additional []string) (int64, bool, error) {
	if err := requirePositiveLibraryID("Calibre file hash lookup", ownerLibraryID); err != nil {
		return 0, false, err
	}
	if representative == "" || representative == emptyCalibreFileHash {
		return 0, false, nil
	}
	hashes := append([]string{representative}, additional...)
	hashes = slices.DeleteFunc(hashes, func(hash string) bool { return hash == emptyCalibreFileHash })
	hashMatch := `IN (SELECT value FROM json_each(?))`
	var hashArgument any
	if r.db.Dialect().Name() == dialect.NamePostgres {
		hashMatch = `= ANY(CAST(? AS TEXT[]))`
		hashArgument = hashes
	} else {
		encoded, err := json.Marshal(hashes)
		if err != nil {
			return 0, false, fmt.Errorf("encoding Calibre file hashes: %w", err)
		}
		hashArgument = string(encoded)
	}
	query := r.rewrite(`WITH observations AS (
		SELECT p.id FROM calibre_book_presence p
		JOIN calibre_libraries l ON l.id = p.library_id
		WHERE p.file_hash ` + hashMatch + ` AND ` + corroboratedCalibrePresenceHashSQL + `
		UNION ALL
		SELECT presence_id FROM calibre_book_presence_formats WHERE file_hash ` + hashMatch + `
	)
	SELECT MIN(book_id), MAX(book_id) FROM (
		SELECT b.id AS book_id
		FROM observations o JOIN calibre_book_presence p ON p.id = o.id
		JOIN calibre_sync_log s ON s.id = p.sync_log_id AND s.library_id = p.library_id
		JOIN calibre_libraries l ON l.id = p.library_id
		LEFT JOIN calibre_copy_split_presence repair ON repair.presence_id = p.id
		JOIN books b ON b.id = ` + effectiveCalibrePresenceBookSQL + `
			AND b.library_id = l.owner_library_id
		WHERE b.library_id = ? AND s.status = 'completed'
		UNION ALL
		SELECT id FROM books WHERE work_key = ? AND library_id = ?
	) AS candidates`)
	var first, last sql.NullInt64
	//#nosec G701 -- only fixed dialect SQL is concatenated; file hashes, work key and owner library are bound parameters
	if err := r.db.Reader().QueryRowContext(ctx, query, hashArgument, hashArgument, ownerLibraryID,
		CalibreFileWorkKey(representative), ownerLibraryID).Scan(&first, &last); err != nil {
		return 0, false, fmt.Errorf("finding Calibre book for file hashes: %w", err)
	}
	if first != last {
		return 0, true, nil
	}
	return first.Int64, false, nil
}

// ListVersionsForBook returns one models.BookVersion per distinct non-null
// file_hash observed for the given book_id, ordered by earliest observation.
// Rows whose file_hash is NULL are excluded -- a "version" is an identity of
// bytes, and an unhashed format cannot participate in that identity.
// LibraryIDs within a version are sorted ascending so the caller sees a
// deterministic slice.
func (r *CalibreRepository) ListVersionsForBook(ctx context.Context, bookID int64) ([]models.BookVersion, error) {
	aggregateExpr := r.libraryIDsAggregateExpr()
	query := r.rewrite(
		`SELECT file_hash,
		        MIN(observed_at) AS first_seen_at,
		        MAX(observed_at) AS last_seen_at,
		        ` + aggregateExpr + ` AS library_ids
		 FROM   calibre_book_presence
		 WHERE  book_id = ? AND file_hash IS NOT NULL
	 GROUP  BY file_hash
	 ORDER  BY first_seen_at ASC, file_hash ASC`)
	//#nosec G701 -- query is repository-owned SQL with a dialect-owned aggregate expression; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx,
		query,
		bookID,
	)
	if err != nil {
		return nil, fmt.Errorf("listing versions for book %d: %w", bookID, err)
	}
	defer rows.Close()

	out := []models.BookVersion{}
	for rows.Next() {
		var v models.BookVersion
		var libraryIDsJSON string
		if err := rows.Scan(&v.Hash, &v.FirstSeenAt, &v.LastSeenAt, &libraryIDsJSON); err != nil {
			return nil, fmt.Errorf("scanning version row for book %d: %w", bookID, err)
		}
		ids, err := models.UnmarshalLibraryIDs(libraryIDsJSON)
		if err != nil {
			return nil, fmt.Errorf("parsing version library_ids for book %d: %w", bookID, err)
		}
		sortInt64s(ids)
		v.LibraryIDs = ids
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating version rows for book %d: %w", bookID, err)
	}
	return out, nil
}

// sortInt64s sorts an []int64 in ascending order. Exists as a tiny helper so
// every overlap/versions query site emits deterministic library ID lists
// without needing to import "sort" in the models layer (which would create
// a cycle with the presence helpers). Nil-safe: len(nil) == 0.
func sortInt64s(xs []int64) {
	if len(xs) < 2 {
		return
	}
	// Insertion sort -- library sets are bounded in practice by the number of
	// configured Calibre libraries (typically < 20) so the O(n^2) worst case
	// is dominated by the fixed per-call overhead of any stdlib sort.
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j-1] > xs[j]; j-- {
			xs[j-1], xs[j] = xs[j], xs[j-1]
		}
	}
}

// UpdateDigitalFileHash writes the given hash onto digital_files.file_hash
// for the specified row. The hash must be canonical lowercase-hex SHA-256;
// callers get a repo-level validation error (not a driver constraint error)
// on malformed input. Returns ErrNotFound if no digital_file with that id
// exists.
func (r *CalibreRepository) UpdateDigitalFileHash(ctx context.Context, digitalFileID int64, hash string) error {
	if !IsCanonicalSHA256Hex(hash) {
		return fmt.Errorf("calibre repo: update digital file hash: hash must be 64 lowercase hex characters")
	}

	query := r.rewrite(`UPDATE digital_files SET file_hash = ? WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; hash and id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		hash, digitalFileID,
	)
	if err != nil {
		return fmt.Errorf("updating digital_files.file_hash: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("digital_file %d: %w", digitalFileID, ErrNotFound)
	}
	return nil
}

// scanCalibreLibrary scans a single Calibre library from a *sql.Row.
func scanCalibreLibrary(row *sql.Row) (*models.CalibreLibrary, error) {
	var lib models.CalibreLibrary
	var isActive sql.NullInt64
	var lastSyncAt sql.NullInt64

	err := row.Scan(&lib.ID, &lib.OwnerLibraryID, &lib.Name, &lib.LibraryPath, &isActive, &lastSyncAt, &lib.CreatedAt, &lib.UpdatedAt)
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

// scanCalibreSchedule scans one row of calibre_schedules from a *sql.Rows or
// *sql.Row (via a narrow interface) into the models.CalibreSchedule shape.
// Scan order must match: id, library_id, kind, cron, interval_seconds,
// enabled, next_run_at, last_run_at, last_status, last_error, created_at,
// updated_at, generation.
func scanCalibreSchedule(scanner interface {
	Scan(dest ...any) error
}) (*models.CalibreSchedule, error) {
	var s models.CalibreSchedule
	var kind string
	var cron sql.NullString
	var intervalSeconds sql.NullInt64
	var enabled int64
	var nextRunAt sql.NullInt64
	var lastRunAt sql.NullInt64
	var lastStatus sql.NullString
	var lastError sql.NullString

	if err := scanner.Scan(
		&s.ID, &s.LibraryID, &kind, &cron, &intervalSeconds, &enabled,
		&nextRunAt, &lastRunAt, &lastStatus, &lastError,
		&s.CreatedAt, &s.UpdatedAt, &s.Generation,
	); err != nil {
		return nil, err
	}

	s.Kind = models.ScheduleKind(kind)
	s.Enabled = enabled == 1
	if cron.Valid {
		v := cron.String
		s.Cron = &v
	}
	if intervalSeconds.Valid {
		v := intervalSeconds.Int64
		s.IntervalSeconds = &v
	}
	if nextRunAt.Valid {
		ut := models.UnixTime{}
		if err := ut.Scan(nextRunAt.Int64); err != nil {
			return nil, fmt.Errorf("scanning next_run_at: %w", err)
		}
		s.NextRunAt = &ut
	}
	if lastRunAt.Valid {
		ut := models.UnixTime{}
		if err := ut.Scan(lastRunAt.Int64); err != nil {
			return nil, fmt.Errorf("scanning last_run_at: %w", err)
		}
		s.LastRunAt = &ut
	}
	if lastStatus.Valid {
		v := models.ScheduleStatus(lastStatus.String)
		s.LastStatus = &v
	}
	if lastError.Valid {
		v := lastError.String
		s.LastError = &v
	}
	return &s, nil
}

const calibreScheduleColumns = `id, library_id, kind, cron, interval_seconds, enabled,
	next_run_at, last_run_at, last_status, last_error, created_at, updated_at, generation`

// ListSchedules returns every calibre_schedules row ordered by id ascending.
// Empty result is an empty slice (not nil) so callers can range without a
// nil-check.
func (r *CalibreRepository) ListSchedules(ctx context.Context) ([]models.CalibreSchedule, error) {
	query := r.rewrite(`SELECT ` + calibreScheduleColumns + ` FROM calibre_schedules ORDER BY id`)
	//#nosec G701 -- query is repository-owned SQL using fixed schedule columns and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx,
		query,
	)
	if err != nil {
		return nil, fmt.Errorf("listing calibre schedules: %w", err)
	}
	defer rows.Close()

	out := []models.CalibreSchedule{}
	for rows.Next() {
		s, err := scanCalibreSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning calibre schedule row: %w", err)
		}
		out = append(out, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre schedule rows: %w", err)
	}
	return out, nil
}

// ListEnabledSchedules returns every calibre_schedules row whose enabled=1.
// Used by the scheduler service at startup to build its in-memory job table.
func (r *CalibreRepository) ListEnabledSchedules(ctx context.Context) ([]models.CalibreSchedule, error) {
	query := r.rewrite(`SELECT ` + calibreScheduleColumns + ` FROM calibre_schedules WHERE enabled = 1 ORDER BY id`)
	//#nosec G701 -- query is repository-owned SQL using fixed schedule columns and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx,
		query,
	)
	if err != nil {
		return nil, fmt.Errorf("listing enabled calibre schedules: %w", err)
	}
	defer rows.Close()

	out := []models.CalibreSchedule{}
	for rows.Next() {
		s, err := scanCalibreSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning enabled calibre schedule row: %w", err)
		}
		out = append(out, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating enabled calibre schedule rows: %w", err)
	}
	return out, nil
}

// ListSchedulesForLibrary returns every calibre_schedules row for a single
// library ordered by kind ascending. The (library_id, kind) UNIQUE index means
// at most two rows will come back.
func (r *CalibreRepository) ListSchedulesForLibrary(ctx context.Context, libraryID int64) ([]models.CalibreSchedule, error) {
	query := r.rewrite(
		`SELECT ` + calibreScheduleColumns + `
		 FROM calibre_schedules WHERE library_id = ? ORDER BY kind`)
	//#nosec G701 -- query is repository-owned SQL using fixed schedule columns; library id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query,
		libraryID,
	)
	if err != nil {
		return nil, fmt.Errorf("listing calibre schedules for library %d: %w", libraryID, err)
	}
	defer rows.Close()

	out := []models.CalibreSchedule{}
	for rows.Next() {
		s, err := scanCalibreSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning calibre schedule row for library %d: %w", libraryID, err)
		}
		out = append(out, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating calibre schedule rows for library %d: %w", libraryID, err)
	}
	return out, nil
}

// GetSchedule returns a single calibre_schedules row by id, or ErrNotFound.
func (r *CalibreRepository) GetSchedule(ctx context.Context, id int64) (*models.CalibreSchedule, error) {
	query := r.rewrite(`SELECT ` + calibreScheduleColumns + ` FROM calibre_schedules WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL using fixed schedule columns; id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx,
		query, id,
	)
	s, err := scanCalibreSchedule(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning calibre schedule %d: %w", id, err)
	}
	return s, nil
}

// GetScheduleByLibraryAndKind returns the calibre_schedules row uniquely
// identified by the (library_id, kind) pair, or ErrNotFound.
func (r *CalibreRepository) GetScheduleByLibraryAndKind(
	ctx context.Context, libraryID int64, kind models.ScheduleKind,
) (*models.CalibreSchedule, error) {
	query := r.rewrite(
		`SELECT ` + calibreScheduleColumns + `
		 FROM calibre_schedules WHERE library_id = ? AND kind = ?`)
	//#nosec G701 -- query is repository-owned SQL using fixed schedule columns; library id and kind are still bound as parameters
	row := r.db.Reader().QueryRowContext(ctx, query,
		libraryID, string(kind),
	)
	s, err := scanCalibreSchedule(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning calibre schedule (library=%d, kind=%s): %w", libraryID, kind, err)
	}
	return s, nil
}

// CreateSchedule inserts a new (library_id, kind) calibre_schedules row and
// returns ErrDuplicate when the UNIQUE (library_id, kind) index rejects the
// insert.
func (r *CalibreRepository) CreateSchedule(ctx context.Context, s *models.CalibreSchedule) error {
	if s == nil {
		return fmt.Errorf("calibre repo: create schedule: nil schedule")
	}
	if err := s.Validate(); err != nil {
		return fmt.Errorf("calibre repo: create schedule: %w", err)
	}
	now := models.Now()
	if s.CreatedAt.Time.IsZero() {
		s.CreatedAt = now
	}
	s.UpdatedAt = now

	var cron sql.NullString
	if s.Cron != nil {
		cron = sql.NullString{String: *s.Cron, Valid: true}
	}
	var intervalSeconds sql.NullInt64
	if s.IntervalSeconds != nil {
		intervalSeconds = sql.NullInt64{Int64: *s.IntervalSeconds, Valid: true}
	}
	enabled := int64(0)
	if s.Enabled {
		enabled = 1
	}

	query := r.rewrite(
		`INSERT INTO calibre_schedules
		    (library_id, kind, cron, interval_seconds, enabled, created_at, updated_at, generation)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 RETURNING id, generation`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; schedule fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		s.LibraryID, string(s.Kind), cron, intervalSeconds, enabled,
		s.CreatedAt, s.UpdatedAt, uuid.NewString(),
	).Scan(&s.ID, &s.Generation)
	if err != nil {
		if IsUniqueConstraintErr(err) {
			return ErrDuplicate
		}
		return fmt.Errorf("creating calibre schedule: %w", err)
	}
	return nil
}

// UpdateSchedule replaces the cadence and enabled flag for the observed
// schedule generation. A deleted or replaced generation returns ErrNotFound.
// On success s holds the persisted row, including its existing run history.
func (r *CalibreRepository) UpdateSchedule(ctx context.Context, s *models.CalibreSchedule) error {
	if s == nil {
		return fmt.Errorf("calibre repo: update schedule: nil schedule")
	}
	if err := s.Validate(); err != nil {
		return fmt.Errorf("calibre repo: update schedule: %w", err)
	}
	enabled := int64(0)
	if s.Enabled {
		enabled = 1
	}

	query := r.rewrite(
		`UPDATE calibre_schedules
		    SET cron = ?, interval_seconds = ?, enabled = ?, updated_at = ?
		  WHERE library_id = ? AND kind = ? AND generation = ?
		 RETURNING ` + calibreScheduleColumns)
	//#nosec G701 -- query uses fixed schedule columns and binds all fields as parameters.
	row := r.db.Writer().QueryRowContext(ctx, query, s.Cron, s.IntervalSeconds, enabled, models.Now(),
		s.LibraryID, string(s.Kind), s.Generation)
	updated, err := scanCalibreSchedule(row)
	if err == sql.ErrNoRows {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("updating calibre schedule: %w", err)
	}
	*s = *updated
	return nil
}

// UpdateScheduleTick records a result only for the schedule generation that
// started the run. A cascade can release a numeric ID for reuse in SQLite.
// Clamp future observations to now and pre-creation observations to created_at.
func (r *CalibreRepository) UpdateScheduleTick(
	ctx context.Context,
	id int64,
	generation string,
	lastRunAt models.UnixTime,
	nextRunAt *models.UnixTime,
	status string,
	lastError *string,
) error {
	// D14: clamp future timestamps to "now". A caller cannot have observed
	// a tick happening after the wall clock at the moment of the write, so
	// treating anything ahead of now as a clock-skew artifact is safe.
	if !lastRunAt.Time.IsZero() {
		now := models.Now()
		if lastRunAt.Time.After(now.Time) {
			lastRunAt = now
		}
	}

	var nextRunVal sql.NullInt64
	if nextRunAt != nil && !nextRunAt.Time.IsZero() {
		nextRunVal = sql.NullInt64{Int64: nextRunAt.Time.UnixMilli(), Valid: true}
	}
	var lastErrVal sql.NullString
	if lastError != nil {
		lastErrVal = sql.NullString{String: *lastError, Valid: true}
	}

	updateQuery := r.rewrite(
		`UPDATE calibre_schedules
		    SET last_run_at = CASE WHEN ? < created_at THEN created_at ELSE ? END,
		        next_run_at = ?,
		        last_status = ?,
		        last_error  = ?,
		        updated_at  = ?
		  WHERE id = ? AND generation = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; tick fields are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, updateQuery,
		lastRunAt, lastRunAt, nextRunVal, status, lastErrVal, models.Now(), id, generation,
	)
	if err != nil {
		return fmt.Errorf("updating calibre schedule tick: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected for schedule tick: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre schedule %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteSchedule removes a calibre_schedules row by id.
func (r *CalibreRepository) DeleteSchedule(ctx context.Context, id int64) error {
	query := r.rewrite(`DELETE FROM calibre_schedules WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx,
		query, id,
	)
	if err != nil {
		return fmt.Errorf("deleting calibre schedule: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected for schedule delete: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre schedule %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteScheduleForLibrary removes a calibre_schedules row whose id matches
// AND whose library_id matches the supplied owner. Used by the handler layer
// so a DELETE issued against /libraries/{A}/schedules/{id} cannot delete a
// schedule that belongs to library B when ids happen to collide in a
// caller's URL builder. Returns ErrNotFound if no row matches the pair.
func (r *CalibreRepository) DeleteScheduleForLibrary(ctx context.Context, libraryID, id int64) error {
	query := r.rewrite(`DELETE FROM calibre_schedules WHERE id = ? AND library_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; ids are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query, id, libraryID,
	)
	if err != nil {
		return fmt.Errorf("deleting calibre schedule %d for library %d: %w", id, libraryID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected for schedule delete: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("calibre schedule %d for library %d: %w", id, libraryID, ErrNotFound)
	}
	return nil
}

package db

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// syncEventSelectColumns is the single source of truth for the ebook_sync_events
// column projection. ListEvents and ListEventsByLibraryIDs build their queries
// by sandwiching a per-call WHERE clause between this prefix and
// syncEventListOrderTail; hoisting the verbatim SELECT list keeps the two read
// paths from drifting apart.
const syncEventSelectColumns = `SELECT id, library_id, config_id, source, file_path, file_name, format, status, book_id, error_message, created_at, completed_at
	FROM ebook_sync_events`

// syncEventListOrderTail is the shared ordering + pagination suffix appended to
// the event list queries after their per-call WHERE clause.
const syncEventListOrderTail = ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`

// SyncRepository provides database operations for ebook sync configs and events.
type SyncRepository struct {
	db *DB
}

// NewSyncRepository returns a SyncRepository backed by the given DB.
func NewSyncRepository(db *DB) *SyncRepository {
	return &SyncRepository{db: db}
}

// CreateConfig inserts a new sync config and returns its ID.
func (r *SyncRepository) CreateConfig(ctx context.Context, cfg *models.EbookSyncConfig) (int64, error) {
	if cfg.CreatedAt.Time.IsZero() {
		cfg.CreatedAt = models.Now()
	}
	if cfg.UpdatedAt.Time.IsZero() {
		cfg.UpdatedAt = models.Now()
	}
	if cfg.LibraryID <= 0 {
		cfg.LibraryID = models.DefaultLibraryID
	}

	isActive := int64(0)
	if cfg.IsActive {
		isActive = 1
	}

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO ebook_sync_configs (library_id, name, method, folder_path, file_patterns, webhook_secret, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; config fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		cfg.LibraryID,
		cfg.Name,
		cfg.Method,
		nullString(cfg.FolderPath),
		cfg.FilePatterns,
		nullString(cfg.WebhookSecret),
		isActive,
		cfg.CreatedAt,
		cfg.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting sync config: %w", err)
	}
	cfg.ID = id
	return id, nil
}

// GetConfig retrieves a single sync config by ID.
func (r *SyncRepository) GetConfig(ctx context.Context, id int64) (*models.EbookSyncConfig, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, library_id, name, method, folder_path, file_patterns, webhook_secret, is_active, created_at, updated_at
		FROM ebook_sync_configs WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, id)

	cfg, err := scanSyncConfig(row)
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

// ListConfigs retrieves all sync configs.
func (r *SyncRepository) ListConfigs(ctx context.Context) ([]models.EbookSyncConfig, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, library_id, name, method, folder_path, file_patterns, webhook_secret, is_active, created_at, updated_at
		FROM ebook_sync_configs ORDER BY id`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing sync configs: %w", err)
	}
	defer rows.Close()

	var configs []models.EbookSyncConfig
	for rows.Next() {
		var cfg models.EbookSyncConfig
		var folderPath, webhookSecret sql.NullString
		var isActive int64

		err := rows.Scan(
			&cfg.ID, &cfg.LibraryID, &cfg.Name, &cfg.Method, &folderPath, &cfg.FilePatterns,
			&webhookSecret, &isActive, &cfg.CreatedAt, &cfg.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning sync config row: %w", err)
		}

		cfg.LibraryID = models.NormalizeLibraryIDForRead(cfg.LibraryID)
		cfg.FolderPath = folderPath.String
		cfg.WebhookSecret = webhookSecret.String
		cfg.IsActive = isActive != 0
		configs = append(configs, cfg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating sync config rows: %w", err)
	}
	return configs, nil
}

// ListConfigsByLibraryIDs returns every sync config whose library_id is in the
// supplied set, ordered identically to ListConfigs (ORDER BY id). It is the
// membership-scoped read used when a non-instance-admin library_admin lists
// sync configs: passing only the library ids they administer keeps the filter
// at the SQL layer rather than fetching every row and discarding the
// unauthorized ones in memory. An empty/nil id set returns an empty slice
// without touching the database (a library_admin of zero libraries can see
// nothing). Mirrors SourceConfigRepository.ListByLibraryIDs.
func (r *SyncRepository) ListConfigsByLibraryIDs(ctx context.Context, libraryIDs []int64) ([]models.EbookSyncConfig, error) {
	libraryIDs = libraryIDsIncludingLegacyDefault(libraryIDs)
	if len(libraryIDs) == 0 {
		return []models.EbookSyncConfig{}, nil
	}

	out := []models.EbookSyncConfig{}
	if err := forEachInt64Batch(libraryIDs, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.db.Dialect().RewritePlaceholders(`
			SELECT id, library_id, name, method, folder_path, file_patterns, webhook_secret, is_active, created_at, updated_at
			FROM ebook_sync_configs
			WHERE library_id IN (` + placeholders + `)
			ORDER BY id`)
		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every library id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing sync configs by libraries: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var cfg models.EbookSyncConfig
			var folderPath, webhookSecret sql.NullString
			var isActive int64

			err := rows.Scan(
				&cfg.ID, &cfg.LibraryID, &cfg.Name, &cfg.Method, &folderPath, &cfg.FilePatterns,
				&webhookSecret, &isActive, &cfg.CreatedAt, &cfg.UpdatedAt,
			)
			if err != nil {
				return fmt.Errorf("scanning sync config row: %w", err)
			}

			cfg.LibraryID = models.NormalizeLibraryIDForRead(cfg.LibraryID)
			cfg.FolderPath = folderPath.String
			cfg.WebhookSecret = webhookSecret.String
			cfg.IsActive = isActive != 0
			out = append(out, cfg)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating sync config rows: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// UpdateConfig modifies an existing sync config.
func (r *SyncRepository) UpdateConfig(ctx context.Context, cfg *models.EbookSyncConfig) error {
	cfg.UpdatedAt = models.Now()

	isActive := int64(0)
	if cfg.IsActive {
		isActive = 1
	}

	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE ebook_sync_configs SET name = ?, method = ?, folder_path = ?, file_patterns = ?, webhook_secret = ?, is_active = ?, updated_at = ?
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; config fields and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		cfg.Name,
		cfg.Method,
		nullString(cfg.FolderPath),
		cfg.FilePatterns,
		nullString(cfg.WebhookSecret),
		isActive,
		cfg.UpdatedAt,
		cfg.ID,
	)
	if err != nil {
		return fmt.Errorf("updating sync config: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("sync config %d: %w", cfg.ID, ErrNotFound)
	}
	return nil
}

// DeleteConfig removes a sync config by ID.
func (r *SyncRepository) DeleteConfig(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM ebook_sync_configs WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting sync config: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("sync config %d: %w", id, ErrNotFound)
	}
	return nil
}

// CreateEvent inserts a new sync event and returns its ID.
func (r *SyncRepository) CreateEvent(ctx context.Context, evt *models.EbookSyncEvent) (int64, error) {
	if evt.CreatedAt.Time.IsZero() {
		evt.CreatedAt = models.Now()
	}
	libraryID, err := r.libraryIDForEvent(ctx, evt)
	if err != nil {
		return 0, err
	}
	evt.LibraryID = libraryID
	if err := r.requireEventBookLibrary(ctx, evt.LibraryID, evt.BookID); err != nil {
		return 0, err
	}

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO ebook_sync_events (library_id, config_id, source, file_path, file_name, format, status, book_id, error_message, created_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; event fields are still bound as parameters
	err = r.db.Writer().QueryRowContext(ctx,
		query,
		evt.LibraryID,
		nullInt64Ptr(evt.ConfigID),
		evt.Source,
		nullString(evt.FilePath),
		evt.FileName,
		evt.Format,
		evt.Status,
		nullInt64Ptr(evt.BookID),
		nullString(evt.ErrorMessage),
		evt.CreatedAt,
		nullUnixTimePtr(evt.CompletedAt),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting sync event: %w", err)
	}
	evt.ID = id
	return id, nil
}

func (r *SyncRepository) libraryIDForEvent(ctx context.Context, evt *models.EbookSyncEvent) (int64, error) {
	if evt.ConfigID == nil {
		return defaultLibraryIDWhenUnset("sync event repository", evt.LibraryID)
	}
	configLibraryID, err := r.configLibraryID(ctx, *evt.ConfigID)
	if err != nil {
		return 0, fmt.Errorf("resolving sync event config library: %w", err)
	}
	if evt.LibraryID == 0 {
		return configLibraryID, nil
	}
	if evt.LibraryID != configLibraryID {
		return 0, fmt.Errorf("sync event library %d does not match config %d library %d", evt.LibraryID, *evt.ConfigID, configLibraryID)
	}
	return configLibraryID, nil
}

func (r *SyncRepository) configLibraryID(ctx context.Context, configID int64) (int64, error) {
	if configID <= 0 {
		return 0, fmt.Errorf("sync event repository: configID must be positive, got %d", configID)
	}
	query := r.db.Dialect().RewritePlaceholders("SELECT library_id FROM ebook_sync_configs WHERE id = ?")
	var libraryID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; configID is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, query, configID).Scan(&libraryID); err != nil {
		if err == sql.ErrNoRows {
			return 0, fmt.Errorf("sync config %d: %w", configID, ErrNotFound)
		}
		return 0, fmt.Errorf("reading sync config %d library: %w", configID, err)
	}
	libraryID = models.NormalizeLibraryIDForRead(libraryID)
	if err := requirePositiveLibraryID("sync event repository config", libraryID); err != nil {
		return 0, err
	}
	return libraryID, nil
}

func (r *SyncRepository) requireEventBookLibrary(ctx context.Context, eventLibraryID int64, bookID *int64) error {
	if bookID == nil {
		return nil
	}
	if *bookID <= 0 {
		return fmt.Errorf("sync event repository: bookID must be positive, got %d", *bookID)
	}
	query := r.db.Dialect().RewritePlaceholders("SELECT library_id FROM books WHERE id = ?")
	var bookLibraryID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; bookID is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, query, *bookID).Scan(&bookLibraryID); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("book %d: %w", *bookID, ErrNotFound)
		}
		return fmt.Errorf("reading book %d library for sync event: %w", *bookID, err)
	}
	bookLibraryID = models.NormalizeLibraryIDForRead(bookLibraryID)
	if bookLibraryID != eventLibraryID {
		return fmt.Errorf("sync event library %d does not match book %d library %d", eventLibraryID, *bookID, bookLibraryID)
	}
	return nil
}

func (r *SyncRepository) eventLibraryID(ctx context.Context, eventID int64) (int64, error) {
	if eventID <= 0 {
		return 0, fmt.Errorf("sync event repository: eventID must be positive, got %d", eventID)
	}
	query := r.db.Dialect().RewritePlaceholders("SELECT library_id FROM ebook_sync_events WHERE id = ?")
	var libraryID int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; eventID is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, query, eventID).Scan(&libraryID); err != nil {
		if err == sql.ErrNoRows {
			return 0, fmt.Errorf("sync event %d: %w", eventID, ErrNotFound)
		}
		return 0, fmt.Errorf("reading sync event %d library: %w", eventID, err)
	}
	libraryID = models.NormalizeLibraryIDForRead(libraryID)
	if err := requirePositiveLibraryID("sync event repository", libraryID); err != nil {
		return 0, err
	}
	return libraryID, nil
}

// UpdateEvent modifies an existing sync event.
func (r *SyncRepository) UpdateEvent(ctx context.Context, evt *models.EbookSyncEvent) error {
	if evt.BookID != nil {
		eventLibraryID, err := r.eventLibraryID(ctx, evt.ID)
		if err != nil {
			return err
		}
		if err := r.requireEventBookLibrary(ctx, eventLibraryID, evt.BookID); err != nil {
			return err
		}
	}

	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE ebook_sync_events SET status = ?, book_id = ?, error_message = ?, completed_at = ?
		WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; event fields and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		evt.Status,
		nullInt64Ptr(evt.BookID),
		nullString(evt.ErrorMessage),
		nullUnixTimePtr(evt.CompletedAt),
		evt.ID,
	)
	if err != nil {
		return fmt.Errorf("updating sync event: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("sync event %d: %w", evt.ID, ErrNotFound)
	}
	return nil
}

// CompleteBookIngestInTx links a new book to a processing event inside the book's transaction.
func (r *SyncRepository) CompleteBookIngestInTx(ctx context.Context, tx *sql.Tx, eventID, bookID int64, completedAt models.UnixTime) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE ebook_sync_events
		SET status = 'completed', book_id = ?, completed_at = ?, error_message = NULL
		WHERE id = ? AND status = 'processing' AND book_id IS NULL
			AND EXISTS (SELECT 1 FROM books WHERE id = ? AND library_id = ebook_sync_events.library_id)`)
	//#nosec G701 -- query is repository-owned and all values are bound as parameters
	result, err := tx.ExecContext(ctx, query, bookID, completedAt, eventID, bookID)
	if err != nil {
		return fmt.Errorf("completing ebook sync event: %w", err)
	}
	return requireRowsAffected(result, "processing ebook sync event", eventID)
}

// FailBookIngest records a failed attempt without overwriting a completed import.
func (r *SyncRepository) FailBookIngest(ctx context.Context, eventID int64, message string, completedAt models.UnixTime) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE ebook_sync_events
		SET status = 'failed', error_message = ?, completed_at = ?
		WHERE id = ? AND status = 'processing' AND book_id IS NULL`)
	//#nosec G701 -- query is repository-owned and all values are bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, message, completedAt, eventID)
	if err != nil {
		return fmt.Errorf("recording ebook sync failure: %w", err)
	}
	return requireRowsAffected(result, "processing ebook sync event", eventID)
}

// GetEvent retrieves a single sync event by ID.
func (r *SyncRepository) GetEvent(ctx context.Context, id int64) (*models.EbookSyncEvent, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, library_id, config_id, source, file_path, file_name, format, status, book_id, error_message, created_at, completed_at
		FROM ebook_sync_events WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, id)

	evt, err := scanSyncEvent(row)
	if err != nil {
		return nil, err
	}
	return evt, nil
}

// ListEvents retrieves sync events with optional config_id filter and pagination.
func (r *SyncRepository) ListEvents(ctx context.Context, configID int64, limit, offset int) ([]models.EbookSyncEvent, int, error) {
	limit, offset = normalizePagination(limit, offset)

	whereClause := ""
	countArgs := []any{}
	queryArgs := []any{}
	if configID > 0 {
		whereClause = " WHERE config_id = ?"
		countArgs = append(countArgs, configID)
		queryArgs = append(queryArgs, configID)
	}

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM ebook_sync_events` + whereClause)
	query := r.db.Dialect().RewritePlaceholders(syncEventSelectColumns + whereClause + syncEventListOrderTail)
	queryArgs = append(queryArgs, limit, offset)

	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; configID is still bound as a parameter when the WHERE clause is present
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting sync events for list (configID=%d limit=%d offset=%d): %w", configID, limit, offset, err)
	}

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; configID/limit/offset are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing sync events (configID=%d limit=%d offset=%d): %w", configID, limit, offset, err)
	}
	defer rows.Close()

	var events []models.EbookSyncEvent
	for rows.Next() {
		var evt models.EbookSyncEvent
		var configIDNull, bookIDNull sql.NullInt64
		var filePath, errorMessage sql.NullString
		var completedAt sql.NullInt64

		err := rows.Scan(
			&evt.ID, &evt.LibraryID, &configIDNull, &evt.Source, &filePath, &evt.FileName, &evt.Format,
			&evt.Status, &bookIDNull, &errorMessage, &evt.CreatedAt, &completedAt,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("scanning sync event row: %w", err)
		}

		evt.LibraryID = models.NormalizeLibraryIDForRead(evt.LibraryID)
		evt.ConfigID = toInt64Ptr(configIDNull)
		evt.BookID = toInt64Ptr(bookIDNull)
		evt.FilePath = filePath.String
		evt.ErrorMessage = errorMessage.String
		if completedAt.Valid {
			t := models.FromUnixMilli(completedAt.Int64)
			evt.CompletedAt = &t
		}
		events = append(events, evt)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating sync event rows: %w", err)
	}
	return events, total, nil
}

// ListEventsByLibraryIDs returns sync events whose library_id is in the
// supplied set, with the same optional config_id filter and pagination as
// ListEvents. It is the membership-scoped read used when a non-instance-admin
// library_admin lists events: the library filter lives at the SQL layer so a
// library_admin requesting a config in another library simply gets no rows
// (correct existence-hiding). An empty/nil library set returns (empty slice, 0,
// nil) WITHOUT touching the database. A library admin administers a small number
// of libraries, so a single IN clause is sufficient — there is no cross-batch
// pagination here.
func (r *SyncRepository) ListEventsByLibraryIDs(ctx context.Context, configID int64, libraryIDs []int64, limit, offset int) ([]models.EbookSyncEvent, int, error) {
	libraryIDs = libraryIDsIncludingLegacyDefault(libraryIDs)
	if len(libraryIDs) == 0 {
		return []models.EbookSyncEvent{}, 0, nil
	}
	limit, offset = normalizePagination(limit, offset)

	placeholders, libArgs := int64InClauseArgs(libraryIDs)
	whereClause := " WHERE library_id IN (" + placeholders + ")"
	countArgs := append([]any{}, libArgs...)
	queryArgs := append([]any{}, libArgs...)
	if configID > 0 {
		whereClause += " AND config_id = ?"
		countArgs = append(countArgs, configID)
		queryArgs = append(queryArgs, configID)
	}

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM ebook_sync_events` + whereClause)
	query := r.db.Dialect().RewritePlaceholders(syncEventSelectColumns + whereClause + syncEventListOrderTail)
	queryArgs = append(queryArgs, limit, offset)

	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; library ids and configID are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting sync events by libraries for list (configID=%d limit=%d offset=%d): %w", configID, limit, offset, err)
	}

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; library ids/configID/limit/offset are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing sync events by libraries (configID=%d limit=%d offset=%d): %w", configID, limit, offset, err)
	}
	defer rows.Close()

	var events []models.EbookSyncEvent
	for rows.Next() {
		var evt models.EbookSyncEvent
		var configIDNull, bookIDNull sql.NullInt64
		var filePath, errorMessage sql.NullString
		var completedAt sql.NullInt64

		err := rows.Scan(
			&evt.ID, &evt.LibraryID, &configIDNull, &evt.Source, &filePath, &evt.FileName, &evt.Format,
			&evt.Status, &bookIDNull, &errorMessage, &evt.CreatedAt, &completedAt,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("scanning sync event row: %w", err)
		}

		evt.LibraryID = models.NormalizeLibraryIDForRead(evt.LibraryID)
		evt.ConfigID = toInt64Ptr(configIDNull)
		evt.BookID = toInt64Ptr(bookIDNull)
		evt.FilePath = filePath.String
		evt.ErrorMessage = errorMessage.String
		if completedAt.Valid {
			t := models.FromUnixMilli(completedAt.Int64)
			evt.CompletedAt = &t
		}
		events = append(events, evt)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating sync event rows: %w", err)
	}
	return events, total, nil
}

// scanSyncConfig scans a single sync config from a *sql.Row.
func scanSyncConfig(row *sql.Row) (*models.EbookSyncConfig, error) {
	var cfg models.EbookSyncConfig
	var folderPath, webhookSecret sql.NullString
	var isActive int64

	err := row.Scan(
		&cfg.ID, &cfg.LibraryID, &cfg.Name, &cfg.Method, &folderPath, &cfg.FilePatterns,
		&webhookSecret, &isActive, &cfg.CreatedAt, &cfg.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning sync config: %w", err)
	}

	cfg.LibraryID = models.NormalizeLibraryIDForRead(cfg.LibraryID)
	cfg.FolderPath = folderPath.String
	cfg.WebhookSecret = webhookSecret.String
	cfg.IsActive = isActive != 0
	return &cfg, nil
}

// scanSyncEvent scans a single sync event from a *sql.Row.
func scanSyncEvent(row *sql.Row) (*models.EbookSyncEvent, error) {
	var evt models.EbookSyncEvent
	var configIDNull, bookIDNull sql.NullInt64
	var filePath, errorMessage sql.NullString
	var completedAt sql.NullInt64

	err := row.Scan(
		&evt.ID, &evt.LibraryID, &configIDNull, &evt.Source, &filePath, &evt.FileName, &evt.Format,
		&evt.Status, &bookIDNull, &errorMessage, &evt.CreatedAt, &completedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning sync event: %w", err)
	}

	evt.LibraryID = models.NormalizeLibraryIDForRead(evt.LibraryID)
	evt.ConfigID = toInt64Ptr(configIDNull)
	evt.BookID = toInt64Ptr(bookIDNull)
	evt.FilePath = filePath.String
	evt.ErrorMessage = errorMessage.String
	if completedAt.Valid {
		t := models.FromUnixMilli(completedAt.Int64)
		evt.CompletedAt = &t
	}
	return &evt, nil
}

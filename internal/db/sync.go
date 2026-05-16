package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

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

	isActive := int64(0)
	if cfg.IsActive {
		isActive = 1
	}

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO ebook_sync_configs (name, method, folder_path, file_patterns, webhook_secret, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; config fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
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
		SELECT id, name, method, folder_path, file_patterns, webhook_secret, is_active, created_at, updated_at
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
		SELECT id, name, method, folder_path, file_patterns, webhook_secret, is_active, created_at, updated_at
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
			&cfg.ID, &cfg.Name, &cfg.Method, &folderPath, &cfg.FilePatterns,
			&webhookSecret, &isActive, &cfg.CreatedAt, &cfg.UpdatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning sync config row: %w", err)
		}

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

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO ebook_sync_events (config_id, source, file_path, file_name, format, status, book_id, error_message, created_at, completed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; event fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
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

// UpdateEvent modifies an existing sync event.
func (r *SyncRepository) UpdateEvent(ctx context.Context, evt *models.EbookSyncEvent) error {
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

// GetEvent retrieves a single sync event by ID.
func (r *SyncRepository) GetEvent(ctx context.Context, id int64) (*models.EbookSyncEvent, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, config_id, source, file_path, file_name, format, status, book_id, error_message, created_at, completed_at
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
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	whereClause := ""
	countArgs := []any{}
	queryArgs := []any{}
	if configID > 0 {
		whereClause = " WHERE config_id = ?"
		countArgs = append(countArgs, configID)
		queryArgs = append(queryArgs, configID)
	}

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM ebook_sync_events` + whereClause)
	query := r.db.Dialect().RewritePlaceholders(`SELECT id, config_id, source, file_path, file_name, format, status, book_id, error_message, created_at, completed_at
		FROM ebook_sync_events` + whereClause + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`)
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
			&evt.ID, &configIDNull, &evt.Source, &filePath, &evt.FileName, &evt.Format,
			&evt.Status, &bookIDNull, &errorMessage, &evt.CreatedAt, &completedAt,
		)
		if err != nil {
			return nil, 0, fmt.Errorf("scanning sync event row: %w", err)
		}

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
		&cfg.ID, &cfg.Name, &cfg.Method, &folderPath, &cfg.FilePatterns,
		&webhookSecret, &isActive, &cfg.CreatedAt, &cfg.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning sync config: %w", err)
	}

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
		&evt.ID, &configIDNull, &evt.Source, &filePath, &evt.FileName, &evt.Format,
		&evt.Status, &bookIDNull, &errorMessage, &evt.CreatedAt, &completedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning sync event: %w", err)
	}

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

package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

// SourceConfigRepository provides CRUD access to the source_configs and
// source_config_schedules tables introduced in migration 017.
//
// The repository is deliberately small: creation / lookup / list /
// update / delete for configs, and a schedule pair alongside. Every
// connector except Calibre stores its instances here; Calibre adapts the
// calibre_libraries table and is unaffected by anything in this file.
type SourceConfigRepository struct {
	db *DB
}

// NewSourceConfigRepository returns a repository backed by the given DB.
func NewSourceConfigRepository(db *DB) *SourceConfigRepository {
	return &SourceConfigRepository{db: db}
}

// sqliteDatetimeLayouts enumerates the formats SQLite's CURRENT_TIMESTAMP
// and user-supplied DATETIME literals may use. The driver returns a plain
// string; scanning it into time.Time through sql.NullString and parsing
// gives us defense-in-depth against driver-version drift.
var sqliteDatetimeLayouts = []string{
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	time.RFC3339Nano,
	time.RFC3339,
}

func parseSQLiteTime(s string) (time.Time, error) {
	var lastErr error
	for _, layout := range sqliteDatetimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		} else {
			lastErr = err
		}
	}
	return time.Time{}, fmt.Errorf("parsing datetime %q: %w", s, lastErr)
}

func scanSourceConfig(scanner interface {
	Scan(dest ...any) error
}) (*models.SourceConfig, error) {
	var (
		cfg       models.SourceConfig
		settings  string
		enabled   int64
		createdAt string
		updatedAt string
	)
	if err := scanner.Scan(
		&cfg.ID,
		&cfg.SourceID,
		&cfg.Label,
		&settings,
		&enabled,
		&createdAt,
		&updatedAt,
	); err != nil {
		return nil, err
	}
	cfg.Settings = json.RawMessage(settings)
	cfg.Enabled = enabled != 0
	if t, err := parseSQLiteTime(createdAt); err == nil {
		cfg.CreatedAt = t
	}
	if t, err := parseSQLiteTime(updatedAt); err == nil {
		cfg.UpdatedAt = t
	}
	return &cfg, nil
}

// Create inserts a new source config row. Settings may be nil; in that
// case the column's default ('{}') applies. Returns the populated model
// including the auto-assigned ID and timestamp columns.
func (r *SourceConfigRepository) Create(ctx context.Context, cfg *models.SourceConfig) error {
	if cfg == nil {
		return errors.New("source config: Create: cfg must not be nil")
	}
	if cfg.SourceID == "" {
		return errors.New("source config: Create: SourceID must not be empty")
	}
	if cfg.Label == "" {
		return errors.New("source config: Create: Label must not be empty")
	}
	settings := string(cfg.Settings)
	if settings == "" {
		settings = "{}"
	}
	enabled := 0
	if cfg.Enabled {
		enabled = 1
	}
	res, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO source_configs (source_id, label, settings, enabled)
		 VALUES (?, ?, ?, ?)`,
		cfg.SourceID, cfg.Label, settings, enabled,
	)
	if err != nil {
		return fmt.Errorf("inserting source config: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("source config LastInsertId: %w", err)
	}
	fresh, err := r.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("reloading source config: %w", err)
	}
	*cfg = *fresh
	return nil
}

// Get fetches a single source config by ID.
func (r *SourceConfigRepository) Get(ctx context.Context, id int64) (*models.SourceConfig, error) {
	row := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, source_id, label, settings, enabled, created_at, updated_at
		   FROM source_configs WHERE id = ?`, id)
	cfg, err := scanSourceConfig(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scanning source config: %w", err)
	}
	return cfg, nil
}

// List returns every source config row ordered by (source_id, label).
func (r *SourceConfigRepository) List(ctx context.Context) ([]models.SourceConfig, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, source_id, label, settings, enabled, created_at, updated_at
		   FROM source_configs ORDER BY source_id, label`)
	if err != nil {
		return nil, fmt.Errorf("listing source configs: %w", err)
	}
	defer rows.Close()

	var out []models.SourceConfig
	for rows.Next() {
		cfg, err := scanSourceConfig(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning source config row: %w", err)
		}
		out = append(out, *cfg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating source configs: %w", err)
	}
	return out, nil
}

// ListBySource returns every source config row for a specific source ID.
func (r *SourceConfigRepository) ListBySource(ctx context.Context, sourceID string) ([]models.SourceConfig, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, source_id, label, settings, enabled, created_at, updated_at
		   FROM source_configs WHERE source_id = ? ORDER BY label`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("listing source configs by source: %w", err)
	}
	defer rows.Close()

	var out []models.SourceConfig
	for rows.Next() {
		cfg, err := scanSourceConfig(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning source config row: %w", err)
		}
		out = append(out, *cfg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating source configs: %w", err)
	}
	return out, nil
}

// Update modifies label, settings, and enabled on an existing row. The
// source_id column is immutable by design: a connector re-assigning its
// source id would orphan downstream references.
func (r *SourceConfigRepository) Update(ctx context.Context, cfg *models.SourceConfig) error {
	if cfg == nil {
		return errors.New("source config: Update: cfg must not be nil")
	}
	if cfg.ID == 0 {
		return errors.New("source config: Update: ID must be set")
	}
	settings := string(cfg.Settings)
	if settings == "" {
		settings = "{}"
	}
	enabled := 0
	if cfg.Enabled {
		enabled = 1
	}
	res, err := r.db.Writer().ExecContext(ctx,
		`UPDATE source_configs
		    SET label      = ?,
		        settings   = ?,
		        enabled    = ?,
		        updated_at = CURRENT_TIMESTAMP
		  WHERE id = ?`,
		cfg.Label, settings, enabled, cfg.ID,
	)
	if err != nil {
		return fmt.Errorf("updating source config: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("source config RowsAffected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	fresh, err := r.Get(ctx, cfg.ID)
	if err != nil {
		return fmt.Errorf("reloading source config: %w", err)
	}
	*cfg = *fresh
	return nil
}

// Delete removes a row by ID. Cascades to source_config_schedules via the
// FK in migration 017.
func (r *SourceConfigRepository) Delete(ctx context.Context, id int64) error {
	res, err := r.db.Writer().ExecContext(ctx, `DELETE FROM source_configs WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("deleting source config: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("source config RowsAffected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetSchedule returns the schedule row for a config, or ErrNotFound.
func (r *SourceConfigRepository) GetSchedule(ctx context.Context, configID int64) (*models.SourceConfigSchedule, error) {
	row := r.db.Reader().QueryRowContext(ctx,
		`SELECT config_id, cron, last_run, next_run
		   FROM source_config_schedules WHERE config_id = ?`, configID)
	var (
		sched   models.SourceConfigSchedule
		lastRun sql.NullString
		nextRun sql.NullString
	)
	if err := row.Scan(&sched.ConfigID, &sched.Cron, &lastRun, &nextRun); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scanning source config schedule: %w", err)
	}
	if lastRun.Valid {
		if t, err := parseSQLiteTime(lastRun.String); err == nil {
			sched.LastRun = &t
		}
	}
	if nextRun.Valid {
		if t, err := parseSQLiteTime(nextRun.String); err == nil {
			sched.NextRun = &t
		}
	}
	return &sched, nil
}

// SetSchedule inserts or replaces the schedule row for a config. Returns
// ErrNotFound if the referenced config does not exist (FK enforcement).
func (r *SourceConfigRepository) SetSchedule(ctx context.Context, configID int64, cron string) error {
	if cron == "" {
		return errors.New("source config schedule: cron must not be empty")
	}
	// Use INSERT ... ON CONFLICT so we preserve the last_run column on
	// updates (re-inserting would clobber it to NULL and make operators
	// lose the recorded tick state).
	_, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO source_config_schedules (config_id, cron)
		 VALUES (?, ?)
		 ON CONFLICT(config_id) DO UPDATE SET cron = excluded.cron`,
		configID, cron,
	)
	if err != nil {
		return fmt.Errorf("upserting source config schedule: %w", err)
	}
	return nil
}

// ClearSchedule removes the schedule row for a config. Returns
// ErrNotFound if no row exists.
func (r *SourceConfigRepository) ClearSchedule(ctx context.Context, configID int64) error {
	res, err := r.db.Writer().ExecContext(ctx,
		`DELETE FROM source_config_schedules WHERE config_id = ?`, configID)
	if err != nil {
		return fmt.Errorf("deleting source config schedule: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("source config schedule RowsAffected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateScheduleRun records the last and next run timestamps for a
// schedule after the scheduler fires a tick.
//
// Clock-skew clamp: last_run is written via
//
//	MAX(COALESCE(last_run, ''), ?)
//
// so a tick that arrives with a lastRun timestamp earlier than the row's
// current last_run (because the process wall clock went backwards, or a
// test runner injected a stale clock) cannot rewind the recorded value.
// next_run is left unclamped because it is an authoritative forward
// projection computed from the cron expression after the tick. This
// mirrors the Calibre scheduler's UpdateScheduleTick; see
// calibre_schedule_repo.go for the sibling implementation.
func (r *SourceConfigRepository) UpdateScheduleRun(ctx context.Context, configID int64, lastRun time.Time, nextRun *time.Time) error {
	var nextRunVal any
	if nextRun != nil {
		nextRunVal = nextRun.UTC().Format("2006-01-02 15:04:05.999999999")
	}
	_, err := r.db.Writer().ExecContext(ctx,
		`UPDATE source_config_schedules
		    SET last_run = MAX(COALESCE(last_run, ''), ?),
		        next_run = ?
		  WHERE config_id = ?`,
		lastRun.UTC().Format("2006-01-02 15:04:05.999999999"),
		nextRunVal,
		configID,
	)
	if err != nil {
		return fmt.Errorf("updating source config schedule run: %w", err)
	}
	return nil
}

// ConfigWithSchedule pairs a config with its optional schedule row.
type ConfigWithSchedule struct {
	Config   models.SourceConfig
	Schedule *models.SourceConfigSchedule
}

// ListWithSchedules returns every config plus its schedule row (if any).
// Used by the scheduler to load work at startup.
func (r *SourceConfigRepository) ListWithSchedules(ctx context.Context) ([]ConfigWithSchedule, error) {
	configs, err := r.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ConfigWithSchedule, 0, len(configs))
	for _, cfg := range configs {
		cfg := cfg
		entry := ConfigWithSchedule{Config: cfg}
		sched, err := r.GetSchedule(ctx, cfg.ID)
		if err == nil {
			entry.Schedule = sched
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, nil
}

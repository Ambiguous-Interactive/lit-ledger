package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// SourceConfigRepository provides CRUD access to the source_configs and
// source_config_schedules tables introduced in migration 017.
//
// The repository is deliberately small: creation / lookup / list /
// update / delete for configs, and a schedule pair alongside. Every
// connector except Calibre stores its instances here; Calibre adapts the
// calibre_libraries table and is unaffected by anything in this file.
//
// Dialect portability. Every statement is rewritten through
// r.db.Dialect().RewritePlaceholders so the same SQL runs under both
// SQLite (?-style) and Postgres ($N-style). Timestamps for the
// created_at / updated_at TEXT columns are Go-formatted as
// "YYYY-MM-DD HH:MM:SS" UTC and bound as parameters; that format matches
// the Postgres baseline default (see migrations/postgres/027 lines
// 569-570) and is one of the layouts parseSQLiteTime accepts, so a value
// written through the Go path round-trips identically against the
// schema-default values produced by ad-hoc INSERTs without explicit
// timestamps.
type SourceConfigRepository struct {
	db *DB
}

// NewSourceConfigRepository returns a repository backed by the given DB.
func NewSourceConfigRepository(db *DB) *SourceConfigRepository {
	return &SourceConfigRepository{db: db}
}

// sourceConfigTimestampFormat is the Go layout the repository uses when
// writing created_at / updated_at / last_run / next_run to the
// source_configs and source_config_schedules TEXT columns. It matches
// the Postgres baseline default (`to_char(... 'YYYY-MM-DD HH24:MI:SS')`)
// so values written from Go are byte-identical to values produced by
// the column DEFAULT, and is one of the layouts parseSQLiteTime accepts
// on the read path.
const sourceConfigTimestampFormat = "2006-01-02 15:04:05"

// sourceConfigTextOrderExpr pins text ordering to bytewise collation so
// ListByLibraryIDs can merge batch results with Go's string comparator and
// still match List's SQL ORDER BY across SQLite and Postgres locales.
func sourceConfigTextOrderExpr(column string, d dialect.Dialect) string {
	if d != nil && d.Name() == dialect.NamePostgres {
		return column + ` COLLATE "C"`
	}
	return column + ` COLLATE BINARY`
}

func sourceConfigListOrderBy(d dialect.Dialect) string {
	return sourceConfigTextOrderExpr("source_id", d) + ", " + sourceConfigTextOrderExpr("label", d) + ", library_id, id"
}

func sourceConfigBySourceOrderBy(d dialect.Dialect) string {
	return sourceConfigTextOrderExpr("label", d) + ", library_id, id"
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
		&cfg.LibraryID,
		&cfg.SourceID,
		&cfg.Label,
		&settings,
		&enabled,
		&createdAt,
		&updatedAt,
	); err != nil {
		return nil, err
	}
	cfg.LibraryID = models.NormalizeLibraryIDForRead(cfg.LibraryID)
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
// case the canonical empty JSON object ("{}") is stored. Returns the
// populated model including the auto-assigned ID and timestamp columns.
//
// The repository binds created_at and updated_at as Go-formatted UTC
// strings (sourceConfigTimestampFormat) rather than leaning on the
// column DEFAULT so the Postgres path — which would otherwise rely on
// its `to_char(... 'YYYY-MM-DD HH24:MI:SS')` baseline default — and the
// SQLite path produce byte-identical TEXT, and so the auto-assigned id
// is returned via `INSERT ... RETURNING id` (lib/pq / pgx do not
// implement LastInsertId).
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
	libraryID, err := defaultLibraryIDWhenUnset("source config repository", cfg.LibraryID)
	if err != nil {
		return err
	}
	cfg.LibraryID = libraryID
	settings := string(cfg.Settings)
	if settings == "" {
		settings = "{}"
	}
	enabled := int64(0)
	if cfg.Enabled {
		enabled = 1
	}
	now := models.Now().Time.UTC().Format(sourceConfigTimestampFormat)

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO source_configs (library_id, source_id, label, settings, enabled, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; source config fields are still bound as parameters
	err = r.db.Writer().QueryRowContext(ctx,
		query,
		cfg.LibraryID, cfg.SourceID, cfg.Label, settings, enabled, now, now,
	).Scan(&id)
	if err != nil {
		return fmt.Errorf("inserting source config: %w", err)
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
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, library_id, source_id, label, settings, enabled, created_at, updated_at
		   FROM source_configs WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, id)
	cfg, err := scanSourceConfig(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scanning source config: %w", err)
	}
	return cfg, nil
}

// List returns every source config row ordered by (source_id, label, library_id, id).
func (r *SourceConfigRepository) List(ctx context.Context) ([]models.SourceConfig, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, library_id, source_id, label, settings, enabled, created_at, updated_at
		   FROM source_configs ORDER BY ` + sourceConfigListOrderBy(r.db.Dialect()))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx, query)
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

// ListByLibraryIDs returns every source config row whose library_id is in the
// supplied set, ordered identically to List. It is the membership-scoped read
// used when a non-instance-admin library_admin lists source configs: passing
// only the library ids they administer keeps the filter at the SQL layer
// rather than fetching every row and discarding the unauthorized ones in
// memory. An empty/nil id set returns an empty slice without touching the
// database (a library_admin of zero libraries can see nothing).
func (r *SourceConfigRepository) ListByLibraryIDs(ctx context.Context, libraryIDs []int64) ([]models.SourceConfig, error) {
	libraryIDs = libraryIDsIncludingLegacyDefault(libraryIDs)
	if len(libraryIDs) == 0 {
		return []models.SourceConfig{}, nil
	}

	out := []models.SourceConfig{}
	if err := forEachInt64Batch(libraryIDs, func(batch []int64) error {
		placeholders, args := int64InClauseArgs(batch)
		query := r.db.Dialect().RewritePlaceholders(
			`SELECT id, library_id, source_id, label, settings, enabled, created_at, updated_at
			   FROM source_configs
			  WHERE library_id IN (` + placeholders + `)
			  ORDER BY ` + sourceConfigListOrderBy(r.db.Dialect()))
		//#nosec G701 -- placeholders are a fixed count of "?" tokens built from len(batch); every library id is bound as a parameter, never interpolated
		rows, err := r.db.Reader().QueryContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("listing source configs by libraries: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			cfg, err := scanSourceConfig(rows)
			if err != nil {
				return fmt.Errorf("scanning source config row: %w", err)
			}
			out = append(out, *cfg)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterating source configs: %w", err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SourceID != out[j].SourceID {
			return out[i].SourceID < out[j].SourceID
		}
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		if out[i].LibraryID != out[j].LibraryID {
			return out[i].LibraryID < out[j].LibraryID
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// ListBySource returns every source config row for a specific source ID.
func (r *SourceConfigRepository) ListBySource(ctx context.Context, sourceID string) ([]models.SourceConfig, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, library_id, source_id, label, settings, enabled, created_at, updated_at
		   FROM source_configs WHERE source_id = ? ORDER BY ` + sourceConfigBySourceOrderBy(r.db.Dialect()))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; source id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, sourceID)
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
//
// updated_at is written as a Go-formatted UTC string
// (sourceConfigTimestampFormat) rather than CURRENT_TIMESTAMP so the
// stored value is byte-identical across dialects — Postgres
// CURRENT_TIMESTAMP cast to TEXT produces a timezone-suffixed format
// that parseSQLiteTime would have to learn, whereas the Go-bound value
// is the same `YYYY-MM-DD HH:MM:SS` the column DEFAULT emits.
func (r *SourceConfigRepository) Update(ctx context.Context, cfg *models.SourceConfig) error {
	if cfg == nil {
		return errors.New("source config: Update: cfg must not be nil")
	}
	if cfg.ID == 0 {
		return errors.New("source config: Update: ID must be set")
	}
	libraryID, updateLibraryID, err := libraryIDUpdate("source config repository", cfg.LibraryID)
	if err != nil {
		return err
	}
	settings := string(cfg.Settings)
	if settings == "" {
		settings = "{}"
	}
	enabled := int64(0)
	if cfg.Enabled {
		enabled = 1
	}
	now := models.Now().Time.UTC().Format(sourceConfigTimestampFormat)

	query := `UPDATE source_configs
		    SET label      = ?,
		        settings   = ?,
		        enabled    = ?,`
	args := []any{cfg.Label, settings, enabled}
	if updateLibraryID {
		query += `
		        library_id = ?,`
		args = append(args, libraryID)
		cfg.LibraryID = libraryID
	}
	query += `
		        updated_at = ?
		  WHERE id = ?`
	args = append(args, now, cfg.ID)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; source config fields and id are still bound as parameters
	res, err := r.db.Writer().ExecContext(ctx, r.db.Dialect().RewritePlaceholders(query), args...)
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
	query := r.db.Dialect().RewritePlaceholders(`DELETE FROM source_configs WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	res, err := r.db.Writer().ExecContext(ctx, query, id)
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
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT config_id, cron, last_run, next_run
		   FROM source_config_schedules WHERE config_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; config id is still bound as a parameter
	row := r.db.Reader().QueryRowContext(ctx, query, configID)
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
// the underlying FK error if the referenced config does not exist.
//
// Uses the portable `INSERT ... ON CONFLICT(config_id) DO UPDATE SET
// cron = excluded.cron` form so an existing last_run / next_run pair is
// preserved across cron changes — re-inserting would clobber those
// columns to NULL and lose recorded tick state.
func (r *SourceConfigRepository) SetSchedule(ctx context.Context, configID int64, cron string) error {
	if cron == "" {
		return errors.New("source config schedule: cron must not be empty")
	}
	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO source_config_schedules (config_id, cron)
		 VALUES (?, ?)
		 ` + r.db.Dialect().OnConflictDoUpdate(" (config_id)", "cron = excluded.cron"))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; config id and cron are still bound as parameters
	if _, err := r.db.Writer().ExecContext(ctx, query, configID, cron); err != nil {
		return fmt.Errorf("upserting source config schedule: %w", err)
	}
	return nil
}

// ClearSchedule removes the schedule row for a config. Returns
// ErrNotFound if no row exists.
func (r *SourceConfigRepository) ClearSchedule(ctx context.Context, configID int64) error {
	query := r.db.Dialect().RewritePlaceholders(
		`DELETE FROM source_config_schedules WHERE config_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; config id is still bound as a parameter
	res, err := r.db.Writer().ExecContext(ctx, query, configID)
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
// UpdateScheduleRun assumes a schedule row already exists; callers MUST
// call SetSchedule before the first tick. If no row exists for
// configID, the UPDATE silently affects zero rows.
//
// Clock-skew clamp. last_run is updated only if the incoming value is
// strictly greater than the stored one. The clamp is expressed as a
// portable `CASE WHEN` over a self-referencing subquery so the same SQL
// runs under both SQLite (no scalar GREATEST) and Postgres (no scalar
// MAX-as-GREATEST). A tick that arrives with a lastRun timestamp
// earlier than the row's current last_run (because the process wall
// clock went backwards, or a test runner injected a stale clock) cannot
// rewind the recorded value. next_run is left unclamped because it is
// an authoritative forward projection computed from the cron
// expression after the tick. Both this clamp and the Calibre
// scheduler's UpdateScheduleTick implement the same
// clock-skew-protection intent, but via different strategies: Calibre
// clamps in Go (read-then-write), while this repository clamps in SQL
// (one atomic CASE WHEN UPDATE). See calibre_schedule_repo.go for the
// Go-side strategy.
//
// Timestamps are bound as `YYYY-MM-DD HH:MM:SS` UTC strings so the TEXT
// comparison `existing.last_run < ?` is a lexicographic comparison
// equivalent to a chronological one — the fixed-width format means
// dictionary order matches temporal order. next_run is bound as NULL
// when the caller passes nil.
func (r *SourceConfigRepository) UpdateScheduleRun(ctx context.Context, configID int64, lastRun time.Time, nextRun *time.Time) error {
	var nextRunVal any
	if nextRun != nil {
		nextRunVal = nextRun.UTC().Format(sourceConfigTimestampFormat)
	}
	lastRunVal := lastRun.UTC().Format(sourceConfigTimestampFormat)

	query := r.db.Dialect().RewritePlaceholders(
		`UPDATE source_config_schedules
		    SET last_run = (
		            SELECT CASE
		                       WHEN existing.last_run IS NULL OR existing.last_run < ?
		                       THEN ?
		                       ELSE existing.last_run
		                   END
		              FROM source_config_schedules AS existing
		             WHERE existing.config_id = ?
		        ),
		        next_run = ?
		  WHERE config_id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; schedule fields and config id are still bound as parameters
	if _, err := r.db.Writer().ExecContext(ctx,
		query,
		lastRunVal, lastRunVal, configID, nextRunVal, configID,
	); err != nil {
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

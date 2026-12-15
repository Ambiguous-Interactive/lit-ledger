package db

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ConfigRepository provides database operations for application configuration.
type ConfigRepository struct {
	db *DB
}

// NewConfigRepository returns a ConfigRepository backed by the given DB.
func NewConfigRepository(db *DB) *ConfigRepository {
	return &ConfigRepository{db: db}
}

func (r *ConfigRepository) upsertQuery() string {
	return r.db.Dialect().RewritePlaceholders(`
		INSERT INTO app_config (key, value)
		VALUES (?, ?)
		` + r.db.Dialect().OnConflictDoUpdate(" (key)", "value = excluded.value"))
}

// Get retrieves a single config entry by key.
func (r *ConfigRepository) Get(ctx context.Context, key string) (*models.AppConfig, error) {
	var c models.AppConfig

	query := r.db.Dialect().RewritePlaceholders(`SELECT key, value FROM app_config WHERE key = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; key is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, key).Scan(
		&c.Key, &c.Value,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning config: %w", err)
	}

	return &c, nil
}

// Set upserts a config entry.
func (r *ConfigRepository) Set(ctx context.Context, key, value string) error {
	query := r.upsertQuery()
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; key and value are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx, query, key, value)
	if err != nil {
		return fmt.Errorf("upserting config: %w", err)
	}
	return nil
}

// SetMany atomically upserts multiple config entries in a single transaction.
func (r *ConfigRepository) SetMany(ctx context.Context, entries map[string]string) error {
	if len(entries) == 0 {
		return nil
	}

	keys := make([]string, 0, len(entries))
	for key := range entries {
		if key == "" {
			return fmt.Errorf("upserting config entries: key must not be empty")
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)

	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning config transaction: %w", err)
	}
	defer tx.Rollback()

	query := r.upsertQuery()
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; entry keys and values are still bound as parameters
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return fmt.Errorf("preparing app_config upsert: %w", err)
	}
	defer stmt.Close()

	for _, key := range keys {
		if _, err := stmt.ExecContext(ctx, key, entries[key]); err != nil {
			return fmt.Errorf("upserting config key %q: %w", key, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing config transaction: %w", err)
	}

	return nil
}

// List retrieves all config entries.
func (r *ConfigRepository) List(ctx context.Context) ([]models.AppConfig, error) {
	query := r.db.Dialect().RewritePlaceholders(`SELECT key, value FROM app_config ORDER BY key`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing config: %w", err)
	}
	defer rows.Close()

	var configs []models.AppConfig
	for rows.Next() {
		var c models.AppConfig
		if err := rows.Scan(&c.Key, &c.Value); err != nil {
			return nil, fmt.Errorf("scanning config row: %w", err)
		}
		configs = append(configs, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating config rows: %w", err)
	}
	return configs, nil
}

// Delete removes a config entry by key.
func (r *ConfigRepository) Delete(ctx context.Context, key string) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM app_config WHERE key = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; key is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, key)
	if err != nil {
		return fmt.Errorf("deleting config: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("config %q: %w", key, ErrNotFound)
	}
	return nil
}

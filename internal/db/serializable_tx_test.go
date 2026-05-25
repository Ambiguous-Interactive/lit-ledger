package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// serializationFailure fabricates a Postgres SQLSTATE 40001 error so the
// SQLite-backed unit tests can exercise the retry path without a live
// Postgres server (SQLite never reports 40001).
func serializationFailure() error {
	return &pgconn.PgError{Code: postgresSerializationFailureSQLState}
}

func TestWithSerializableTx(t *testing.T) {
	t.Parallel()

	t.Run("commits and returns the value on success", func(t *testing.T) {
		t.Parallel()
		database := newTestDBWithMigrations(t)
		ctx := context.Background()

		const key = "serializable.tx.success"
		calls := 0
		got, err := withSerializableTx(ctx, database.Writer(), "test success", func(tx *sql.Tx) (int, error) {
			calls++
			query := database.Dialect().RewritePlaceholders(
				"INSERT INTO app_config (key, value) VALUES (?, ?)")
			if _, execErr := tx.ExecContext(ctx, query, key, "1"); execErr != nil {
				return 0, execErr
			}
			return 42, nil
		})
		if err != nil {
			t.Fatalf("withSerializableTx returned error: %v", err)
		}
		if got != 42 {
			t.Fatalf("result = %d, want 42", got)
		}
		if calls != 1 {
			t.Fatalf("fn invoked %d times, want 1", calls)
		}

		// The committed effect must be visible after success.
		selectQuery := database.Dialect().RewritePlaceholders(
			"SELECT COUNT(*) FROM app_config WHERE key = ?")
		var count int
		if scanErr := database.Reader().QueryRowContext(ctx, selectQuery, key).Scan(&count); scanErr != nil {
			t.Fatalf("counting committed rows: %v", scanErr)
		}
		if count != 1 {
			t.Fatalf("committed row count = %d, want 1", count)
		}
	})

	t.Run("retries a transient serialization failure then succeeds", func(t *testing.T) {
		t.Parallel()
		database := newTestDBWithMigrations(t)
		ctx := context.Background()

		calls := 0
		got, err := withSerializableTx(ctx, database.Writer(), "test retry", func(tx *sql.Tx) (string, error) {
			calls++
			if calls <= 2 {
				return "", serializationFailure()
			}
			return "ok", nil
		})
		if err != nil {
			t.Fatalf("withSerializableTx returned error: %v", err)
		}
		if got != "ok" {
			t.Fatalf("result = %q, want %q", got, "ok")
		}
		if calls != 3 {
			t.Fatalf("fn invoked %d times, want 3 (retry on 40001)", calls)
		}
	})

	t.Run("exhausts retries on a persistent serialization failure", func(t *testing.T) {
		t.Parallel()
		database := newTestDBWithMigrations(t)
		ctx := context.Background()

		calls := 0
		_, err := withSerializableTx(ctx, database.Writer(), "test exhaust", func(tx *sql.Tx) (int, error) {
			calls++
			return 0, serializationFailure()
		})
		if !isSerializationFailureErr(err) {
			t.Fatalf("returned error = %v, want a serialization failure (40001)", err)
		}
		if calls != maxSerializableAttempts {
			t.Fatalf("fn invoked %d times, want maxSerializableAttempts (%d)", calls, maxSerializableAttempts)
		}
	})

	t.Run("does not retry a non-serialization error", func(t *testing.T) {
		t.Parallel()
		database := newTestDBWithMigrations(t)
		ctx := context.Background()

		sentinel := errors.New("boom")
		calls := 0
		_, err := withSerializableTx(ctx, database.Writer(), "test no retry", func(tx *sql.Tx) (int, error) {
			calls++
			return 0, sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("returned error = %v, want sentinel", err)
		}
		if calls != 1 {
			t.Fatalf("fn invoked %d times, want 1 (no retry on non-40001)", calls)
		}
	})

	t.Run("a wrapped commit-time 40001 is still classified retryable", func(t *testing.T) {
		t.Parallel()
		// SERIALIZABLE serialization failures usually surface at COMMIT, which
		// runSerializableTxAttempt wraps as "commit <label> transaction: %w".
		// The retry decision depends on errors.As seeing through that wrapping.
		wrapped := fmt.Errorf("commit account deactivation transaction: %w", serializationFailure())
		if !isSerializationFailureErr(wrapped) {
			t.Fatalf("isSerializationFailureErr(%v) = false, want true (wrapped commit-time 40001 must remain retryable)", wrapped)
		}
	})
}

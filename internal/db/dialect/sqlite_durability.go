package dialect

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"
)

// WithSQLiteFullSynchronous runs fn with at least FULL durability on its pinned
// connection and restores the previous setting before the caller releases it.
func WithSQLiteFullSynchronous[T any](ctx context.Context, conn *sql.Conn, fn func() (T, error)) (result T, err error) {
	var previous int
	if err := conn.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&previous); err != nil {
		return result, fmt.Errorf("reading SQLite writer sync setting: %w", err)
	}
	if previous >= 2 {
		return fn()
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA synchronous = FULL"); err != nil {
		return result, fmt.Errorf("setting durable SQLite commit: %w", err)
	}
	defer func() {
		restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		restore := "PRAGMA synchronous = NORMAL"
		if previous == 0 {
			restore = "PRAGMA synchronous = OFF"
		}
		if _, resetErr := conn.ExecContext(restoreCtx, restore); resetErr != nil {
			// Discard a connection whose settings could not be restored.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			err = errors.Join(err, fmt.Errorf("restoring SQLite writer sync setting: %w", resetErr))
		}
	}()
	return fn()
}

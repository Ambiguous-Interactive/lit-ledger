package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// withDurablePublicationTx flushes the asset ledger before the next filesystem
// step can run. It leaves the writer's usual durability settings in place for
// unrelated transactions.
func withDurablePublicationTx[T any](ctx context.Context, db *DB, label string, fn func(*sql.Tx) (T, error)) (T, error) {
	var zero T
	if db.Dialect().Name() == dialect.NamePostgres {
		return withSerializableTx(ctx, db.Writer(), label, func(tx *sql.Tx) (T, error) {
			if _, err := tx.ExecContext(ctx, "SET LOCAL synchronous_commit = 'on'"); err != nil {
				return zero, fmt.Errorf("setting durable PostgreSQL publication commit: %w", err)
			}
			return fn(tx)
		})
	}

	conn, err := db.Writer().Conn(ctx)
	if err != nil {
		return zero, fmt.Errorf("pinning SQLite publication writer: %w", err)
	}
	defer func() { _ = conn.Close() }()
	return dialect.WithSQLiteFullSynchronous(ctx, conn, func() (T, error) {
		return withSerializableTx(ctx, conn, label, fn)
	})
}

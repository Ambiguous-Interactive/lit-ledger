package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// A PostgreSQL rate-count predicate spans all of a reader's assets. Acquire
// a per-reader session lock before taking the serializable snapshot so a
// burst from the stock offline queue can finish without cascading SSI retries.
// SQLite already has a single writer.
func (r *OPDSRepository) lockKOReaderWriter(ctx context.Context, userID int64) (serializableTxBeginner, func(), error) {
	if err := requirePositiveUserID("lock KOReader writer", userID); err != nil {
		return nil, nil, err
	}
	if r.db.Dialect().Name() != dialect.NamePostgres {
		return r.db.Writer(), func() {}, nil
	}
	scope := sha256.Sum256(fmt.Appendf(nil, "lit-ledger/koreader-progress/%d", userID))
	key := int64(binary.BigEndian.Uint64(scope[:8]) >> 1)
	wait := time.NewTicker(10 * time.Millisecond)
	defer wait.Stop()
	for {
		conn, err := r.tryKOReaderWriter(ctx, key)
		if err != nil {
			return nil, nil, err
		}
		if conn != nil {
			return conn, func() { r.releaseKOReaderWriter(ctx, conn, key) }, nil
		}
		// A waiter returns its connection to the pool before trying again.
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-wait.C:
		}
	}
}

func (r *OPDSRepository) tryKOReaderWriter(ctx context.Context, key int64) (*sql.Conn, error) {
	conn, err := r.db.Writer().Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("pinning the KOReader progress writer: %w", err)
	}
	query := r.db.Dialect().RewritePlaceholders(`SELECT pg_try_advisory_lock(?)`)
	var locked bool
	//#nosec G701 -- fixed dialect SQL with a bound per-reader advisory key
	if err := conn.QueryRowContext(ctx, query, key).Scan(&locked); err != nil {
		// An interrupted response can hide a successfully acquired lock.
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		_ = conn.Close()
		return nil, fmt.Errorf("locking the KOReader progress writer: %w", err)
	}
	if !locked {
		_ = conn.Close()
		return nil, nil
	}
	return conn, nil
}

func (r *OPDSRepository) releaseKOReaderWriter(ctx context.Context, conn *sql.Conn, key int64) {
	defer func() { _ = conn.Close() }()
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	query := r.db.Dialect().RewritePlaceholders(`SELECT pg_advisory_unlock(?)`)
	var unlocked bool
	//#nosec G701 -- fixed dialect SQL with a bound per-reader advisory key
	if err := conn.QueryRowContext(releaseCtx, query, key).Scan(&unlocked); err != nil || !unlocked {
		// Dropping the backend session releases any remaining advisory lock.
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	}
}

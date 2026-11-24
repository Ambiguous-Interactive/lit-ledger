package db

import (
	"context"
	"database/sql"
	"fmt"
)

// maxSerializableAttempts bounds how many times withSerializableTx retries a
// Postgres serialization failure (SQLSTATE 40001) before surfacing the last
// error. Three attempts covers the overwhelming majority of transient
// write-skew conflicts without risking an unbounded retry storm.
const maxSerializableAttempts = 3

// withSerializableTx runs fn inside a SERIALIZABLE transaction, committing when
// fn returns nil and rolling back otherwise. Postgres serialization failures
// (SQLSTATE 40001 — usually raised at COMMIT, not mid-transaction) are retried
// with a fresh transaction up to maxSerializableAttempts times. label is woven
// into each attempt's begin/commit error messages — produced by
// runSerializableTxAttempt — for diagnostics ("begin <label> transaction").
//
// fn MUST be safe to run more than once: each attempt is a fresh transaction
// whose effects are discarded before the next, so any caller-visible state fn
// mutates must be re-derivable on a retry. SQLite never reports 40001 (its
// single-writer model serializes writes), so fn runs exactly once there.
func withSerializableTx[T any](ctx context.Context, db serializableTxBeginner, label string, fn func(*sql.Tx) (T, error)) (T, error) {
	var lastErr error
	for attempt := 0; attempt < maxSerializableAttempts; attempt++ {
		result, err := runSerializableTxAttempt(ctx, db, label, fn)
		if err == nil || !isSerializationFailureErr(err) {
			return result, err
		}
		lastErr = err
	}
	var zero T
	return zero, lastErr
}

type serializableTxBeginner interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

// runSerializableTxAttempt runs fn once inside a fresh SERIALIZABLE
// transaction, committing on success and rolling back otherwise. It is the
// single source of truth for opening a SERIALIZABLE transaction in
// non-test code (enforced by serializable_tx_contract_test.go); all retry
// orchestration lives in withSerializableTx.
func runSerializableTxAttempt[T any](ctx context.Context, db serializableTxBeginner, label string, fn func(*sql.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return zero, fmt.Errorf("begin %s transaction: %w", label, err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := fn(tx)
	if err != nil {
		return zero, err
	}
	if err := tx.Commit(); err != nil {
		return zero, fmt.Errorf("commit %s transaction: %w", label, err)
	}
	return result, nil
}

package db

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// ErrNotFound is returned when a requested entity does not exist.
var ErrNotFound = errors.New("not found")

// ErrAlreadyReturned is returned when attempting to return a loan that has already been returned.
var ErrAlreadyReturned = errors.New("already returned")

// ErrInvalidSource is returned by BookRepository.Create/Update when the book
// carries a non-empty `source` that does not match a registered source ID.
// The service layer translates this to ValidationError{Field:"source"} before
// it reaches the API; callers inside the db package get the sentinel so they
// can wrap it with their own context.
var ErrInvalidSource = errors.New("invalid source")

// ErrDuplicate is returned when a unique-constraint violation prevents a create.
// Handlers map this to HTTP 409 Conflict via handleError.
var ErrDuplicate = errors.New("duplicate")

// postgresUniqueViolationSQLState is the Postgres SQLSTATE for a UNIQUE
// constraint violation (class 23 — integrity_constraint_violation, code
// 23505 — unique_violation). See
// https://www.postgresql.org/docs/current/errcodes-appendix.html. We pin
// the narrow code rather than the class-wide `23xxx` prefix for the same
// reason we pin SQLITE_CONSTRAINT_UNIQUE rather than SQLITE_CONSTRAINT:
// the class covers FK / CHECK / NOT NULL violations too, and matching
// those as ErrDuplicate would misclassify them.
const postgresUniqueViolationSQLState = "23505"
const postgresSerializationFailureSQLState = "40001"

// IsUniqueConstraintErr reports whether err surfaced from a UNIQUE
// constraint violation under either of the supported drivers (SQLite via
// modernc.org/sqlite, Postgres via pgx). The check runs in two passes
// per dialect: first a typed path via errors.As on the driver's typed
// error (matching only the narrow UNIQUE result code — SQLite extended
// SQLITE_CONSTRAINT_UNIQUE = 2067, Postgres SQLSTATE 23505), then a
// substring fallback against each driver's English message so a future
// driver that does not expose the typed error (or a test fake that
// returns a plain errors.New) still classifies correctly. The typed
// pass is preferred because it is stable across driver message
// rewording.
//
// We deliberately do NOT match the broader constraint class codes:
//   - SQLITE_CONSTRAINT (19) covers FOREIGN KEY / CHECK / NOT NULL /
//     UNIQUE / etc.
//   - Postgres class 23 (integrity_constraint_violation) covers
//     foreign_key_violation (23503), check_violation (23514),
//     not_null_violation (23502), and unique_violation (23505).
//
// Accepting the wider codes here would misclassify FK/CHECK violations
// as ErrDuplicate. modernc.org/sqlite always reports the extended form
// on violations (2067 for UNIQUE, 787 for FK, etc.), and pgconn.PgError
// always carries the 5-character SQLSTATE, which makes the narrow typed
// checks both correct and sufficient; the substring fallbacks remain as
// belt-and-suspenders for a future driver that might drop typed codes.
//
// The substring fallback is GATED on the absence of a typed error from
// either driver — if a typed *pgconn.PgError or *sqlite.Error is in the
// wrap chain, the typed result is authoritative and the message-shape
// substring check is skipped. Otherwise a non-23505 Postgres error
// whose Message happened to embed the UNIQUE phrase (constructible in
// fakes; not produced by real Postgres) would slip past the narrow
// typed pin and be misclassified.
func IsUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	if code, ok := sqliteErrorCode(err); ok {
		return code == sqliteConstraintUniqueCode
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == postgresUniqueViolationSQLState
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed: UNIQUE") ||
		strings.Contains(msg, "duplicate key value violates unique constraint")
}

func isSerializationFailureErr(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == postgresSerializationFailureSQLState
}

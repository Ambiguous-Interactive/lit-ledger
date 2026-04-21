package db

import (
	"errors"
	"strings"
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

// IsUniqueConstraintErr reports whether err surfaced from a SQLite UNIQUE
// constraint violation. The check runs in two passes: first a typed path via
// errors.As on *modernc.org/sqlite.Error, matching only the extended
// SQLITE_CONSTRAINT_UNIQUE (2067) result code; then a substring fallback
// against the driver's English message so a future driver that does not
// expose the typed error (or a test fake that returns a plain errors.New)
// still classifies correctly. The typed pass is preferred because it is
// stable across driver message rewording.
//
// We deliberately do NOT match the primary SQLITE_CONSTRAINT (19) code:
// that code covers ALL constraint kinds (FOREIGN KEY, CHECK, NOT NULL,
// UNIQUE, …), so accepting it here would misclassify FK/CHECK violations
// as ErrDuplicate. modernc.org/sqlite's current version always reports
// the extended form (2067 for UNIQUE, 787 for FK, etc.) on violations,
// which makes the narrower typed check both correct and sufficient; the
// substring fallback remains as belt-and-suspenders for a future driver
// that might drop extended codes.
func IsUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	if code, ok := sqliteErrorCode(err); ok {
		if code == sqliteConstraintUniqueCode {
			return true
		}
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "constraint failed: UNIQUE")
}

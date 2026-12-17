package db

import (
	"bytes"
	"database/sql"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// openSQLiteHandlesForDialectTest opens a real on-disk SQLite writer +
// reader pair using the unexported buildDSN/driverName so the resulting
// *sql.DB values behave exactly like an `openSQLite` result (Ping
// succeeds, Exec works). Callers slot these handles into a directly-
// constructed *DB with a chosen dialect to exercise dialect-gated
// shutdown behavior without standing up a real Postgres.
func openSQLiteHandlesForDialectTest(t *testing.T) (writer, reader *sql.DB) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "close-dialect.db")
	w, err := sql.Open(driverName, buildDSN(dbPath, false))
	if err != nil {
		t.Fatalf("sql.Open writer: %v", err)
	}
	w.SetMaxOpenConns(1)
	w.SetMaxIdleConns(1)
	if err := w.Ping(); err != nil {
		_ = w.Close()
		t.Fatalf("ping writer: %v", err)
	}
	r, err := sql.Open(driverName, buildDSN(dbPath, true))
	if err != nil {
		_ = w.Close()
		t.Fatalf("sql.Open reader: %v", err)
	}
	r.SetMaxOpenConns(2)
	r.SetMaxIdleConns(2)
	if err := r.Ping(); err != nil {
		_ = w.Close()
		_ = r.Close()
		t.Fatalf("ping reader: %v", err)
	}
	return w, r
}

// TestDBClose_PostgresDialectSkipsPragmaOptimize is a STRUCTURAL test of
// the dialect gate in (*DB).Close(): it constructs a *DB whose dialect is
// Postgres but whose underlying sql.DB handles are real SQLite (so Exec
// and Close do not blow up). Close must NOT issue `PRAGMA optimize` — on
// a real Postgres the pragma would fail and emit a spurious shutdown
// warning. We assert by capturing the logger's output and checking the
// warning is absent. This is not a real Postgres round-trip; it pins the
// in-process gate so a future regression that drops the gate is caught
// without needing a live Postgres in CI.
func TestDBClose_PostgresDialectSkipsPragmaOptimize(t *testing.T) {
	t.Parallel()

	writer, reader := openSQLiteHandlesForDialectTest(t)

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	db := &DB{
		writer:  writer,
		reader:  reader,
		logger:  logger,
		dialect: dialect.NewPostgres(),
	}

	if err := db.Close(); err != nil {
		t.Fatalf("Close returned unexpected error: %v", err)
	}
	got := buf.String()
	if strings.Contains(got, "PRAGMA optimize failed") {
		t.Fatalf("Close emitted PRAGMA optimize failure under Postgres dialect: %s", got)
	}
	// Strong assertion: the SQLite-branch debug line must NOT appear.
	// Without this check a future regression that flips the gate direction
	// (or removes the gate entirely) would not be caught by the warning-
	// absence check alone, because PRAGMA optimize against the test's
	// SQLite handle would succeed and log nothing.
	if strings.Contains(got, "db: running PRAGMA optimize on shutdown") {
		t.Fatalf("Close took the SQLite branch under Postgres dialect: %s", got)
	}
}

// TestDBClose_NilDialectSkipsPragmaOptimize covers the defensive guard:
// a zero-value *DB (direct struct construction without setting dialect)
// must take the same not-SQLite branch and skip the pragma rather than
// nil-derefing on db.dialect.Name().
func TestDBClose_NilDialectSkipsPragmaOptimize(t *testing.T) {
	t.Parallel()

	writer, reader := openSQLiteHandlesForDialectTest(t)

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	db := &DB{
		writer: writer,
		reader: reader,
		logger: logger,
		// dialect intentionally left nil.
	}

	if err := db.Close(); err != nil {
		t.Fatalf("Close returned unexpected error: %v", err)
	}
	got := buf.String()
	if strings.Contains(got, "PRAGMA optimize failed") {
		t.Fatalf("Close emitted PRAGMA optimize failure with nil dialect: %s", got)
	}
	// Strong assertion: the SQLite-branch debug line must NOT appear.
	if strings.Contains(got, "db: running PRAGMA optimize on shutdown") {
		t.Fatalf("Close took the SQLite branch with nil dialect: %s", got)
	}
}

// TestDBClose_SQLiteDialectRunsPragmaOptimize is the positive companion:
// with the SQLite dialect, Close runs `PRAGMA optimize` against the
// writer. We pin the gate's positive branch by capturing the logger at
// DEBUG and asserting the dedicated "db: running PRAGMA optimize on
// shutdown" line is emitted before Exec. Without that pin a regression
// that flips the gate (skip pragma on SQLite, run on Postgres) would
// pass against a real SQLite handle — PRAGMA optimize succeeds silently
// either way, so an emptiness check is a tautology. Close still must
// return nil; the pragma may also gracefully warn if a future
// modernc.org/sqlite build rejects it without affecting Close's return.
func TestDBClose_SQLiteDialectRunsPragmaOptimize(t *testing.T) {
	t.Parallel()

	writer, reader := openSQLiteHandlesForDialectTest(t)

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	db := &DB{
		writer:  writer,
		reader:  reader,
		logger:  logger,
		dialect: dialect.NewSQLite(),
	}

	if err := db.Close(); err != nil {
		t.Fatalf("Close returned unexpected error: %v", err)
	}
	got := buf.String()
	if !strings.Contains(got, "db: running PRAGMA optimize on shutdown") {
		t.Fatalf("Close did not take the SQLite branch (debug line missing): %s", got)
	}
}

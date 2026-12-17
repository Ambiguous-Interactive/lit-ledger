package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// migrationFS embeds the migration streams; migrationMu serializes
// migration runs within one process.
var (
	//go:embed all:migrations
	migrationFS embed.FS

	migrationMu sync.Mutex
)

// postgresMigrationLockKey is the session-scoped advisory lock that
// serializes concurrent migration processes on Postgres (pg_locks objid in
// the advisory class). It is the FNV-1a 64 digest of
// "lit-ledger/schema-migrations" reinterpreted as a signed 64-bit value (the
// same bits; Postgres advisory keys are bigint), so any deployment of this
// application computes the same key and an unrelated workload is never
// blocked by it.
const postgresMigrationLockKey int64 = -1899013518320404028

// lockPostgresMigrations acquires the migration advisory lock on conn and
// returns its release closure. Concurrent deploys run `migrate` in the old
// and the new container at the same time; the per-process migrationMu cannot
// serialize them, so the second process blocks here until the first has
// committed, then reads the completed schema_migrations and applies nothing.
// The lock dies with the session, so a crashed holder cannot block a deploy
// for longer than its connections stay open.
func lockPostgresMigrations(ctx context.Context, conn *sql.Conn) (func(), error) {
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", postgresMigrationLockKey); err != nil {
		return nil, fmt.Errorf("acquiring the Postgres migration advisory lock: %w", err)
	}
	// The lock connection idles while the migrations run on the pool's other
	// connections, and a server-, role-, database-, or DSN-level
	// idle_session_timeout would end this session mid-apply and silently
	// release the advisory lock to the next migrator. Exempt the session:
	// the parameter exists since Postgres 14, and older servers have no such
	// timeout at all, so the discarded error is exactly the fallback.
	// The lock connection idles while the migrations run on the pool's other
	// connections, and a server-, role-, database-, or DSN-level
	// idle_session_timeout would end this session mid-apply and silently
	// release the advisory lock to the next migrator. Exempt the session:
	// the parameter exists since Postgres 14, and older servers have no such
	// timeout at all, so the discarded error is exactly the fallback.
	_, _ = conn.ExecContext(ctx, "SET idle_session_timeout = 0")
	return func() {
		// Best effort and bounded: the unlock only speeds up the next
		// waiter, and the session teardown releases the lock even if this
		// call fails, so a hung Postgres must not block the deploy on the
		// way out. A timed-out unlock discards the pooled connection, and
		// the dropped session takes the lock with it.
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", postgresMigrationLockKey)
	}, nil
}

type migrationTransactionMode string

// migrationExecutor is the query surface the migration stream needs. *sql.DB
// and *sql.Conn both satisfy it, which lets the Postgres path run every
// statement through its pinned lock connection.
type migrationExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

const (
	migrationTransactionDefault migrationTransactionMode = ""
	migrationTransactionNone    migrationTransactionMode = "none"
)

// RunMigrations applies all unapplied SQL migration files to the database in order.
// Each migration runs inside a transaction and is recorded in the schema_migrations table.
// The provided context controls cancellation and timeouts for all database operations.
func RunMigrations(ctx context.Context, db *sql.DB) error {
	return RunMigrationsWithDialect(ctx, db, dialect.NewSQLite())
}

// RunMigrationsWithDialect applies all unapplied SQL migration files for d to
// the database in order. The existing SQLite stream lives in
// internal/db/migrations; Postgres migrations live in
// internal/db/migrations/postgres so they cannot accidentally reuse the
// SQLite-only stream.
func RunMigrationsWithDialect(ctx context.Context, db *sql.DB, d dialect.Dialect) error {
	_, err := ApplyMigrationsWithDialect(ctx, db, d)
	return err
}

// ApplyMigrationsWithDialect is RunMigrationsWithDialect that also returns
// the names of the migrations this call applied, in order. An up-to-date
// database yields an empty slice.
func ApplyMigrationsWithDialect(ctx context.Context, db *sql.DB, d dialect.Dialect) ([]string, error) {
	if d == nil {
		return nil, errors.New("ApplyMigrationsWithDialect: dialect is nil")
	}

	migrationMu.Lock()
	defer migrationMu.Unlock()

	// Postgres serializes concurrent migration processes on one advisory
	// lock before any schema statement runs, so the second `migrate` of a
	// deploy waits here and then observes the first one's completed work.
	// Every statement then runs on the pinned connection: routing them back
	// through the pool would deadlock a one-connection writer, because the
	// only pool connection would be the one this lock holds.
	var exec migrationExecutor = db
	if d.Name() == dialect.NamePostgres {
		conn, err := db.Conn(ctx)
		if err != nil {
			return nil, fmt.Errorf("reserving the Postgres migration connection: %w", err)
		}
		defer func() { _ = conn.Close() }()
		unlock, err := lockPostgresMigrations(ctx, conn)
		if err != nil {
			return nil, err
		}
		defer unlock()
		exec = conn
	}

	dir, err := migrationDirForDialect(d)
	if err != nil {
		return nil, err
	}

	names, err := migrationNames(migrationFS, dir)
	if err != nil {
		return nil, err
	}
	if err := validateMigrationStream(d, dir, names); err != nil {
		return nil, err
	}

	if err := createMigrationsTableWithDialect(ctx, exec, d); err != nil {
		return nil, err
	}

	applied, err := appliedMigrations(ctx, exec)
	if err != nil {
		return nil, err
	}

	newlyApplied := []string{}
	for _, name := range names {
		if applied[name] {
			continue
		}
		if err := runMigrationWithDialect(ctx, exec, d, dir, name); err != nil {
			return newlyApplied, fmt.Errorf("migration %q: %w", name, err)
		}
		newlyApplied = append(newlyApplied, name)
	}

	return newlyApplied, nil
}

func migrationDirForDialect(d dialect.Dialect) (string, error) {
	switch d.Name() {
	case dialect.NameSQLite:
		return "migrations", nil
	case dialect.NamePostgres:
		return "migrations/postgres", nil
	default:
		return "", fmt.Errorf("unsupported migration dialect %q", d.Name())
	}
}

func migrationNames(fsys fs.FS, dir string) ([]string, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("reading migration directory %q: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

func validateMigrationStream(d dialect.Dialect, dir string, names []string) error {
	if d.Name() == dialect.NamePostgres && len(names) == 0 {
		return fmt.Errorf("migration directory %q has no SQL migrations for dialect %q", dir, d.Name())
	}
	return nil
}

func createMigrationsTable(ctx context.Context, db migrationExecutor) error {
	return createMigrationsTableWithDialect(ctx, db, dialect.NewSQLite())
}

func createMigrationsTableWithDialect(ctx context.Context, db migrationExecutor, d dialect.Dialect) error {
	query := migrationsTableSQL(d)
	if _, err := db.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("creating schema_migrations table: %w", err)
	}
	return nil
}

func migrationsTableSQL(d dialect.Dialect) string {
	strictSuffix := ""
	if d.SupportsSTRICT() {
		strictSuffix = " STRICT"
	}

	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
		name TEXT PRIMARY KEY,
		applied_at %s NOT NULL DEFAULT (%s)
	)%s`,
		d.QuoteIdentifier("schema_migrations"),
		migrationAppliedAtType(d),
		d.NowExpr(),
		strictSuffix,
	)
}

func migrationAppliedAtType(d dialect.Dialect) string {
	if d.Name() == dialect.NamePostgres {
		return "BIGINT"
	}
	return "INTEGER"
}

func appliedMigrations(ctx context.Context, db migrationExecutor) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, "SELECT name FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("querying applied migrations: %w", err)
	}
	defer rows.Close()

	applied := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scanning migration name: %w", err)
		}
		applied[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating migration rows: %w", err)
	}
	return applied, nil
}

func runMigration(ctx context.Context, db *sql.DB, name string) error {
	return runMigrationWithDialect(ctx, db, dialect.NewSQLite(), "migrations", name)
}

func runMigrationWithDialect(ctx context.Context, db migrationExecutor, d dialect.Dialect, dir, name string) error {
	return runMigrationFromFSWithDialect(ctx, db, migrationFS, d, dir, name)
}

func runMigrationFromFSWithDialect(
	ctx context.Context,
	db migrationExecutor,
	fsys fs.FS,
	d dialect.Dialect,
	dir string,
	name string,
) error {
	content, err := fs.ReadFile(fsys, dir+"/"+name)
	if err != nil {
		return fmt.Errorf("reading migration file: %w", err)
	}

	txMode, err := migrationTransactionModeFor(content)
	if err != nil {
		return err
	}
	if err := validateMigrationTransactionMode(d, txMode); err != nil {
		return err
	}
	if txMode == migrationTransactionNone {
		return runMigrationWithoutTransaction(ctx, db, d, content, name)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, string(content)); err != nil {
		return fmt.Errorf("executing SQL: %w", err)
	}

	if _, err := tx.ExecContext(ctx, migrationRecordSQL(d), name); err != nil {
		return fmt.Errorf("recording migration: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}

	return nil
}

func migrationRecordSQL(d dialect.Dialect) string {
	return d.RewritePlaceholders("INSERT INTO schema_migrations (name) VALUES (?)")
}

func runMigrationWithoutTransaction(
	ctx context.Context,
	db migrationExecutor,
	d dialect.Dialect,
	content []byte,
	name string,
) error {
	if _, err := db.ExecContext(ctx, string(content)); err != nil {
		return fmt.Errorf("executing SQL: %w", err)
	}
	if _, err := db.ExecContext(ctx, migrationRecordSQL(d), name); err != nil {
		return fmt.Errorf("recording migration: %w", err)
	}
	return nil
}

func validateMigrationTransactionMode(d dialect.Dialect, mode migrationTransactionMode) error {
	if mode == migrationTransactionNone && d.Name() != dialect.NamePostgres {
		return fmt.Errorf("migration transaction mode %q is only supported for dialect %q", mode, dialect.NamePostgres)
	}
	return nil
}

func migrationTransactionModeFor(content []byte) (migrationTransactionMode, error) {
	var mode migrationTransactionMode
	seenDirective := false
	sawSQL := false
	for _, line := range strings.Split(string(content), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "lit-ledger:migration-transaction") {
			if seenDirective {
				return migrationTransactionDefault, errors.New("multiple migration transaction mode directives")
			}
			seenDirective = true
			if sawSQL {
				return migrationTransactionDefault, errors.New("migration transaction mode directive must appear before SQL")
			}
			const directive = "-- lit-ledger:migration-transaction none"
			if trimmed != directive {
				return migrationTransactionDefault, fmt.Errorf("unrecognized migration transaction mode directive %q", trimmed)
			}
			mode = migrationTransactionNone
			continue
		}
		if strings.HasPrefix(trimmed, "--") {
			continue
		}
		sawSQL = true
	}
	return mode, nil
}

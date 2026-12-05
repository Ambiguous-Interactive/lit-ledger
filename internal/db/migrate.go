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

	"github.com/wallstop/lit-ledger/internal/db/dialect"
)

//go:embed all:migrations
var migrationFS embed.FS

var migrationMu sync.Mutex

type migrationTransactionMode string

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

	if err := createMigrationsTableWithDialect(ctx, db, d); err != nil {
		return nil, err
	}

	applied, err := appliedMigrations(ctx, db)
	if err != nil {
		return nil, err
	}

	newlyApplied := []string{}
	for _, name := range names {
		if applied[name] {
			continue
		}
		if err := runMigrationWithDialect(ctx, db, d, dir, name); err != nil {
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

func createMigrationsTable(ctx context.Context, db *sql.DB) error {
	return createMigrationsTableWithDialect(ctx, db, dialect.NewSQLite())
}

func createMigrationsTableWithDialect(ctx context.Context, db *sql.DB, d dialect.Dialect) error {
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

func appliedMigrations(ctx context.Context, db *sql.DB) (map[string]bool, error) {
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

func runMigrationWithDialect(ctx context.Context, db *sql.DB, d dialect.Dialect, dir, name string) error {
	return runMigrationFromFSWithDialect(ctx, db, migrationFS, d, dir, name)
}

func runMigrationFromFSWithDialect(
	ctx context.Context,
	db *sql.DB,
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
	db *sql.DB,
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

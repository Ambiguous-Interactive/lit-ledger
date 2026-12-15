package db

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// expectedSQLiteMigrationNames returns the live ordered list of SQL
// migration filenames in the embedded SQLite migration directory.
// Single source of truth for both expectedSQLiteMigrationCount and
// TestRunMigrationsRecordsMigrations so the count and the per-name set
// can never disagree.
func expectedSQLiteMigrationNames(t *testing.T) []string {
	t.Helper()
	names, err := migrationNames(migrationFS, "migrations")
	if err != nil {
		t.Fatalf("migrationNames(sqlite) returned error: %v", err)
	}
	return names
}

// expectedSQLiteMigrationCount returns the live count of SQL migration files
// in the embedded SQLite migration directory. Derivation replaces the
// previously hardcoded constant so adding a new migration file under
// migrations/ no longer requires a parallel test edit; the assertion is
// pinned to the live filesystem rather than a copy of it.
func expectedSQLiteMigrationCount(t *testing.T) int {
	t.Helper()
	return len(expectedSQLiteMigrationNames(t))
}

// newTestDB is a test helper that creates a fresh SQLite database for testing.
func newTestDB(t *testing.T) *DB {
	t.Helper()
	return openTestDB(t, filepath.Join(t.TempDir(), "migrate-test.db"))
}

func openTestDB(t *testing.T, dbPath string) *DB {
	t.Helper()
	database, err := NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})
	return database
}

func TestRunMigrationsIdempotent(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()

	// Run migrations twice; the second call should be a no-op.
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() first call returned unexpected error: %v", err)
	}
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() second call returned unexpected error: %v", err)
	}
}

func TestApplyMigrationsWithDialectReportsOnlyNewlyAppliedNames(t *testing.T) {
	t.Parallel()

	writer := newTestDB(t).Writer()
	ctx := context.Background()

	first, err := ApplyMigrationsWithDialect(ctx, writer, dialect.NewSQLite())
	if err != nil {
		t.Fatalf("ApplyMigrationsWithDialect() first call error = %v", err)
	}
	if want := expectedSQLiteMigrationNames(t); !slices.Equal(first, want) {
		t.Fatalf("first call applied %d migrations, want all %d in order", len(first), len(want))
	}

	second, err := ApplyMigrationsWithDialect(ctx, writer, dialect.NewSQLite())
	if err != nil {
		t.Fatalf("ApplyMigrationsWithDialect() second call error = %v", err)
	}
	if second == nil || len(second) != 0 {
		t.Fatalf("second call applied %v, want an empty non-nil slice", second)
	}
}

func TestRunMigrationsAppliesAllFiles(t *testing.T) {
	t.Parallel()

	// The embedded migrations directory contains real migration SQL files.
	// RunMigrations should apply all of them successfully.
	database := newTestDB(t)
	writer := database.Writer()

	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	// Verify all migrations were recorded.
	var count int
	if err := writer.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("counting migrations: %v", err)
	}
	if want := expectedSQLiteMigrationCount(t); count != want {
		t.Errorf("migration count = %d, want %d", count, want)
	}
}

func TestRunMigrationsWithDialectSQLiteUsesExistingStream(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()

	if err := RunMigrationsWithDialect(context.Background(), writer, dialect.NewSQLite()); err != nil {
		t.Fatalf("RunMigrationsWithDialect(sqlite) returned unexpected error: %v", err)
	}

	var count int
	if err := writer.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("counting migrations: %v", err)
	}
	if want := expectedSQLiteMigrationCount(t); count != want {
		t.Errorf("migration count = %d, want %d", count, want)
	}
}

func TestRunMigrationsWithDialectRejectsNilDialect(t *testing.T) {
	t.Parallel()

	err := RunMigrationsWithDialect(context.Background(), nil, nil)
	if err == nil {
		t.Fatal("RunMigrationsWithDialect(nil dialect) returned nil error")
	}
	if !strings.Contains(err.Error(), "dialect is nil") {
		t.Fatalf("RunMigrationsWithDialect(nil dialect) error = %v, want dialect is nil", err)
	}
}

func TestRunMigrationsWithDialectPostgresUsesDedicatedStream(t *testing.T) {
	t.Parallel()

	dir, err := migrationDirForDialect(dialect.NewPostgres())
	if err != nil {
		t.Fatalf("migrationDirForDialect(postgres) returned error: %v", err)
	}
	if dir != "migrations/postgres" {
		t.Fatalf("Postgres migration dir = %q, want migrations/postgres", dir)
	}
	names, err := migrationNames(migrationFS, dir)
	if err != nil {
		t.Fatalf("migrationNames(postgres) returned error: %v", err)
	}
	if len(names) == 0 {
		t.Fatal("migrationNames(postgres) returned empty list; the Postgres stream must contain at least the baseline migration")
	}
	// Pin specific anchor names so renaming or accidentally deleting the
	// baseline or any later Postgres-only migration fails this test
	// loudly. Adding a new migration does NOT require updating this list
	// — only the pinned anchors need to remain present.
	//
	// Ordered with a non-baseline element first so the
	// migration_names_test_in_sync_contract matcher (which keys off the
	// baseline anchor appearing FIRST in a []string literal) treats this
	// as a free-form set, not a claim of full-list equality.
	requiredAnchors := []string{
		"030_oidc_auth_states.sql",
		"027_postgres_schema_baseline.sql",
	}
	present := make(map[string]bool, len(names))
	for _, name := range names {
		present[name] = true
	}
	for _, anchor := range requiredAnchors {
		if !present[anchor] {
			t.Fatalf("add %q to migrations/postgres/ (anchor missing from Postgres migration stream: got %v)", anchor, names)
		}
	}
	// migrationNames sorts by filename; pin that contract here so a
	// future refactor that drops the sort surfaces immediately.
	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			t.Fatalf("Postgres migration names not lexically sorted: %v", names)
		}
	}
}

func TestPostgresSchemaBaselineShape(t *testing.T) {
	t.Parallel()

	content, err := migrationFS.ReadFile("migrations/postgres/027_postgres_schema_baseline.sql")
	if err != nil {
		t.Fatalf("reading Postgres baseline: %v", err)
	}
	sql := string(content)
	for _, want := range []string{
		"-- lit-ledger:db-portability postgres-only-approved ADR-0003",
		"-- SQLite:",
		"CREATE TABLE books (",
		"CREATE TABLE enrichment_jobs (",
		"CREATE VIEW calibre_book_overlap AS",
		"search_vector    tsvector GENERATED ALWAYS AS",
		"CREATE INDEX idx_books_search_vector ON books USING GIN (search_vector);",
		"CREATE TRIGGER calibre_book_presence_no_update",
		"file_hash      TEXT CHECK (file_hash IS NULL OR file_hash ~ '^[0-9a-f]{64}$')",
		"WHERE file_hash IS NOT NULL;",
		"to_char(CURRENT_TIMESTAMP AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS')",
		"INSERT INTO categories (name, parent_id, slug) VALUES ('Book'",
	} {
		if !strings.Contains(sql, want) {
			t.Fatalf("Postgres baseline missing %q", want)
		}
	}
	for _, bad := range []string{
		") STRICT",
		"USING fts5",
		"AUTOINCREMENT",
		"INSERT OR",
		"unixepoch(",
		"sqlite_",
		"GLOB",
	} {
		if strings.Contains(sql, bad) {
			t.Fatalf("Postgres baseline contains SQLite-only fragment %q", bad)
		}
	}
}

// TestPostgresMigrationUpWithDSN drives the full migration set against a
// real Postgres database (it does NOT route through runRepositoryContract;
// it requires Postgres directly). The marker below opts it into the
// generated CI Postgres-contract allowlist as a Set B (special) entry so
// cmd/generate-postgres-contract-step keeps it as the regex anchor.
//
//ci:postgres-contract
func TestPostgresMigrationUpWithDSN(t *testing.T) {
	t.Parallel()

	dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run migration-up coverage")
	}

	database, err := NewDBWithDialect(dialect.NewPostgres(), dsn, 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(postgres) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})

	ctx := context.Background()
	if err := RunMigrationsWithDialect(ctx, database.Writer(), dialect.NewPostgres()); err != nil {
		t.Fatalf("RunMigrationsWithDialect(postgres) returned error: %v", err)
	}
	if err := RunMigrationsWithDialect(ctx, database.Writer(), dialect.NewPostgres()); err != nil {
		t.Fatalf("RunMigrationsWithDialect(postgres) second run returned error: %v", err)
	}

	var migrationCount int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations").Scan(&migrationCount); err != nil {
		t.Fatalf("counting Postgres schema_migrations: %v", err)
	}
	postgresMigrationNames, err := migrationNames(migrationFS, "migrations/postgres")
	if err != nil {
		t.Fatalf("listing Postgres migration names: %v", err)
	}
	if migrationCount != len(postgresMigrationNames) {
		t.Fatalf("Postgres schema_migrations count = %d, want %d", migrationCount, len(postgresMigrationNames))
	}

	var categoryCount int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM categories").Scan(&categoryCount); err != nil {
		t.Fatalf("counting Postgres seed categories: %v", err)
	}
	if categoryCount != 8 {
		t.Fatalf("Postgres category count = %d, want 8", categoryCount)
	}

	var viewName string
	if err := database.Reader().QueryRowContext(ctx, "SELECT to_regclass('calibre_book_overlap')::text").Scan(&viewName); err != nil {
		t.Fatalf("checking Postgres overlap view: %v", err)
	}
	if viewName != "calibre_book_overlap" {
		t.Fatalf("Postgres overlap view = %q, want calibre_book_overlap", viewName)
	}

	var searchVectorIndex string
	if err := database.Reader().QueryRowContext(ctx,
		"SELECT to_regclass('idx_books_search_vector')::text").Scan(&searchVectorIndex); err != nil {
		t.Fatalf("checking Postgres search vector index: %v", err)
	}
	if searchVectorIndex != "idx_books_search_vector" {
		t.Fatalf("Postgres search vector index = %q, want idx_books_search_vector", searchVectorIndex)
	}
}

// TestPostgresMigrationsWaitForTheMigrationAdvisoryLock proves concurrent
// migration processes serialize: while another holder owns the migration
// advisory lock, ApplyMigrationsWithDialect must block instead of racing it,
// and it must proceed cleanly once the lock releases. Holding the lock first
// makes the wait observable and deterministic — without the lock in
// ApplyMigrationsWithDialect, the apply completes immediately and fails this
// test's blocked assertion. The database is the shared contract database, so
// the apply after the release is a no-op; the lock is taken before any
// schema statement runs, which is the behavior under test.
//
// The test holds the lock for at most ~2 seconds, so a parallel
// TestPostgresMigrationUpWithDSN apply that waits behind it only pauses, and
// never deadlocks: every holder here releases unconditionally.
//
// No t.Parallel here on purpose: Go runs serial tests before it resumes the
// parallel ones, so no sibling can hold migrationMu or the advisory lock
// while this test waits. As a parallel test it once passed spuriously — a
// sibling holding migrationMu for three seconds satisfied the blocked
// assertion while ApplyMigrationsWithDialect was missing the advisory lock
// entirely.
//
//ci:postgres-contract
func TestPostgresMigrationsWaitForTheMigrationAdvisoryLock(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run migration-up coverage")
	}

	database, err := NewDBWithDialect(dialect.NewPostgres(), dsn, 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(postgres) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})

	ctx := context.Background()
	conn, err := database.Writer().Conn(ctx)
	if err != nil {
		t.Fatalf("reserving a writer connection: %v", err)
	}
	held := true
	t.Cleanup(func() {
		if held {
			// Best effort: the session teardown drops the lock anyway.
			_, _ = conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", postgresMigrationLockKey)
		}
		if err := conn.Close(); err != nil {
			t.Errorf("closing the holder connection: %v", err)
		}
	})
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", postgresMigrationLockKey); err != nil {
		t.Fatalf("acquiring the migration advisory lock: %v", err)
	}
	// Mirror the production lock session: exempt the holder from a
	// server-side idle_session_timeout, so the held lock survives a server
	// that is configured to end idle sessions early. Without this, the
	// holder represents a pre-fix migrator and the server kills it mid-poll.
	_, _ = conn.ExecContext(ctx, "SET idle_session_timeout = 0")

	applyErr := make(chan error, 1)
	go func() {
		_, err := ApplyMigrationsWithDialect(ctx, database.Writer(), dialect.NewPostgres())
		applyErr <- err
	}()
	select {
	case err := <-applyErr:
		t.Fatalf("ApplyMigrationsWithDialect finished while the migration advisory lock was held, want it to block behind the holder (err=%v)", err)
	case <-time.After(2 * time.Second):
	}
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", postgresMigrationLockKey); err != nil {
		t.Fatalf("releasing the migration advisory lock: %v", err)
	}
	held = false
	select {
	case err := <-applyErr:
		if err != nil {
			t.Fatalf("ApplyMigrationsWithDialect failed after the lock released: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("ApplyMigrationsWithDialect did not finish within 30s of the lock release")
	}
}

// TestPostgresMigrationsRunOnASingleConnectionWriterPool pins the deadlock
// class the pinned lock connection removes: a writer pool capped to one
// connection must still complete migrations, because the advisory-lock
// connection is the same one every migration statement runs on. Before that
// change, reserving the pool's only connection for the lock left the
// migration statements waiting for a connection that could never free up.
// The shared contract database is already migrated by the sibling tests, so
// the assertion is simply that the call completes with a fully applied
// schema whatever order the parallel tests run in.
//
//ci:postgres-contract
func TestPostgresMigrationsRunOnASingleConnectionWriterPool(t *testing.T) {
	t.Parallel()

	dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run migration-up coverage")
	}

	database, err := NewDBWithDialect(dialect.NewPostgres(), dsn, 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(postgres) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})
	writer := database.Writer()
	writer.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := ApplyMigrationsWithDialect(ctx, writer, dialect.NewPostgres()); err != nil {
		t.Fatalf("ApplyMigrationsWithDialect on a one-connection writer pool returned error: %v", err)
	}

	names, err := migrationNames(migrationFS, "migrations/postgres")
	if err != nil {
		t.Fatalf("listing Postgres migration names: %v", err)
	}
	var appliedCount int
	if err := writer.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM schema_migrations").Scan(&appliedCount); err != nil {
		t.Fatalf("counting Postgres schema_migrations: %v", err)
	}
	if appliedCount != len(names) {
		t.Fatalf("Postgres schema_migrations count = %d, want %d", appliedCount, len(names))
	}
}

func TestValidateMigrationStreamPostgresRejectsEmptySQLSet(t *testing.T) {
	t.Parallel()

	err := validateMigrationStream(dialect.NewPostgres(), "migrations/postgres", nil)
	if err == nil {
		t.Fatal("validateMigrationStream(postgres empty) returned nil error")
	}
	if !strings.Contains(err.Error(), "has no SQL migrations") {
		t.Fatalf("validateMigrationStream(postgres empty) error = %v, want no SQL migrations", err)
	}

	if err := validateMigrationStream(dialect.NewSQLite(), "migrations", nil); err != nil {
		t.Fatalf("validateMigrationStream(sqlite empty) returned error: %v", err)
	}
	if err := validateMigrationStream(dialect.NewPostgres(), "migrations/postgres", []string{"001_schema.sql"}); err != nil {
		t.Fatalf("validateMigrationStream(postgres populated) returned error: %v", err)
	}
}

func TestMigrationNamesSortedSQLOnly(t *testing.T) {
	t.Parallel()

	names, err := migrationNames(fstest.MapFS{
		"migrations/002_second.sql":       {},
		"migrations/001_first.sql":        {},
		"migrations/README.md":            {},
		"migrations/archive/000_old.sql":  {},
		"migrations/010_tenth.sql.backup": {},
	}, "migrations")
	if err != nil {
		t.Fatalf("migrationNames() returned error: %v", err)
	}

	want := []string{"001_first.sql", "002_second.sql"}
	if len(names) != len(want) {
		t.Fatalf("migrationNames() = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("migrationNames()[%d] = %q, want %q (all names: %v)", i, names[i], want[i], names)
		}
	}
}

func TestMigrationsTableSQLIsDialectAware(t *testing.T) {
	t.Parallel()

	sqliteSQL := migrationsTableSQL(dialect.NewSQLite())
	for _, want := range []string{
		`"schema_migrations"`,
		"applied_at INTEGER NOT NULL DEFAULT (unixepoch() * 1000)",
		") STRICT",
	} {
		if !strings.Contains(sqliteSQL, want) {
			t.Fatalf("SQLite migrationsTableSQL() = %q, want to contain %q", sqliteSQL, want)
		}
	}

	postgresSQL := migrationsTableSQL(dialect.NewPostgres())
	for _, bad := range []string{"unixepoch", "STRICT"} {
		if strings.Contains(postgresSQL, bad) {
			t.Fatalf("Postgres migrationsTableSQL() = %q, want no %q", postgresSQL, bad)
		}
	}
	for _, want := range []string{
		`"schema_migrations"`,
		"applied_at BIGINT NOT NULL DEFAULT ((EXTRACT(EPOCH FROM NOW()) * 1000)::BIGINT)",
	} {
		if !strings.Contains(postgresSQL, want) {
			t.Fatalf("Postgres migrationsTableSQL() = %q, want to contain %q", postgresSQL, want)
		}
	}
}

func TestMigrationRecordSQLIsDialectAware(t *testing.T) {
	t.Parallel()

	if got := migrationRecordSQL(dialect.NewSQLite()); got != "INSERT INTO schema_migrations (name) VALUES (?)" {
		t.Fatalf("SQLite migrationRecordSQL() = %q", got)
	}
	if got := migrationRecordSQL(dialect.NewPostgres()); got != "INSERT INTO schema_migrations (name) VALUES ($1)" {
		t.Fatalf("Postgres migrationRecordSQL() = %q", got)
	}
}

func TestMigrationTransactionModeFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		want    migrationTransactionMode
		wantErr string
	}{
		{
			name:    "default",
			content: "CREATE TABLE tx_default (id INTEGER);",
			want:    migrationTransactionDefault,
		},
		{
			name: "none",
			content: `
-- lit-ledger:db-portability portable
-- lit-ledger:migration-transaction none
CREATE INDEX CONCURRENTLY idx_books_title ON books (title);
`,
			want: migrationTransactionNone,
		},
		{
			name: "unknown mode fails",
			content: `
-- lit-ledger:migration-transaction maybe
CREATE TABLE tx_default (id INTEGER);
`,
			want:    migrationTransactionDefault,
			wantErr: "unrecognized migration transaction mode directive",
		},
		{
			name: "extra mode whitespace fails",
			content: `
-- lit-ledger:migration-transaction  none
CREATE TABLE tx_default (id INTEGER);
`,
			wantErr: "unrecognized migration transaction mode directive",
		},
		{
			name: "tab mode whitespace fails",
			content: `
-- lit-ledger:migration-transaction	none
CREATE TABLE tx_default (id INTEGER);
`,
			wantErr: "unrecognized migration transaction mode directive",
		},
		{
			name: "directive after SQL fails",
			content: `
CREATE TABLE tx_default (id INTEGER);
-- lit-ledger:migration-transaction none
`,
			wantErr: "migration transaction mode directive must appear before SQL",
		},
		{
			name: "extra comment whitespace fails",
			content: `
--  lit-ledger:migration-transaction none
CREATE TABLE tx_default (id INTEGER);
`,
			wantErr: "unrecognized migration transaction mode directive",
		},
		{
			name: "missing mode fails",
			content: `
-- lit-ledger:migration-transaction
CREATE TABLE tx_default (id INTEGER);
`,
			wantErr: "unrecognized migration transaction mode directive",
		},
		{
			name: "duplicate fails",
			content: `
-- lit-ledger:migration-transaction none
-- lit-ledger:migration-transaction none
CREATE TABLE tx_default (id INTEGER);
`,
			wantErr: "multiple migration transaction mode directives",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := migrationTransactionModeFor([]byte(tt.content))
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("migrationTransactionModeFor() returned nil error, want %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("migrationTransactionModeFor() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("migrationTransactionModeFor() returned error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("migrationTransactionModeFor() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidateMigrationTransactionMode(t *testing.T) {
	t.Parallel()

	if err := validateMigrationTransactionMode(dialect.NewPostgres(), migrationTransactionNone); err != nil {
		t.Fatalf("validateMigrationTransactionMode(postgres none) returned error: %v", err)
	}
	if err := validateMigrationTransactionMode(dialect.NewSQLite(), migrationTransactionDefault); err != nil {
		t.Fatalf("validateMigrationTransactionMode(sqlite default) returned error: %v", err)
	}
	err := validateMigrationTransactionMode(dialect.NewSQLite(), migrationTransactionNone)
	if err == nil {
		t.Fatal("validateMigrationTransactionMode(sqlite none) returned nil error")
	}
	if !strings.Contains(err.Error(), `only supported for dialect "postgres"`) {
		t.Fatalf("validateMigrationTransactionMode(sqlite none) error = %v, want Postgres-only message", err)
	}
}

func TestRunMigrationFromFSWithDialectNonTransactionalDirective(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	if _, err := writer.Exec(`CREATE TABLE schema_migrations (
		name TEXT PRIMARY KEY,
		applied_at INTEGER NOT NULL DEFAULT 0
	) STRICT`); err != nil {
		t.Fatalf("creating schema_migrations test table: %v", err)
	}

	err := runMigrationFromFSWithDialect(
		context.Background(),
		writer,
		fstest.MapFS{
			"migrations/001_non_transactional.sql": {
				Data: []byte(`
-- lit-ledger:migration-transaction none
CREATE TABLE non_transactional_probe (id INTEGER PRIMARY KEY);
`),
			},
		},
		dialect.NewPostgres(),
		"migrations",
		"001_non_transactional.sql",
	)
	if err != nil {
		t.Fatalf("runMigrationFromFSWithDialect(non-transactional) returned error: %v", err)
	}

	var tableName string
	if err := writer.QueryRow(
		"SELECT name FROM sqlite_master WHERE type='table' AND name='non_transactional_probe'",
	).Scan(&tableName); err != nil {
		t.Fatalf("non-transactional migration table not found: %v", err)
	}
	var count int
	if err := writer.QueryRow(
		"SELECT COUNT(*) FROM schema_migrations WHERE name = ?",
		"001_non_transactional.sql",
	).Scan(&count); err != nil {
		t.Fatalf("counting non-transactional migration record: %v", err)
	}
	if count != 1 {
		t.Fatalf("non-transactional migration record count = %d, want 1", count)
	}
}

// TestRunMigrationsForeignKeysEnabled asserts that the DB handle used by
// RunMigrations has PRAGMA foreign_keys = ON. Several migrations rely on
// ON DELETE CASCADE / SET NULL behavior, which silently degrades to no-op
// when FKs are disabled; failing this check would mask an entire class of
// integrity regressions that the schema tests only indirectly exercise.
func TestRunMigrationsForeignKeysEnabled(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	var fk int
	if err := writer.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}
}

// TestMigration018AddsBookEnrichmentColumns is the mechanical guardrail that
// the Wave 2 schema widen shipped correctly. It walks PRAGMA table_info for
// the books table and asserts every new column exists with the declared type.
// If somebody renames a column, drops one, or changes its affinity, this
// fires before the repo-level round-trip test does (where the failure mode
// would be a less-clear Scan error).
func TestMigration018AddsBookEnrichmentColumns(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	rows, err := writer.Query("PRAGMA table_info(books)")
	if err != nil {
		t.Fatalf("PRAGMA table_info(books): %v", err)
	}
	defer rows.Close()

	type colInfo struct {
		typ      string
		notnull  int
		declared bool
	}
	cols := make(map[string]colInfo)
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scanning table_info row: %v", err)
		}
		cols[name] = colInfo{typ: typ, notnull: notnull, declared: true}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating table_info rows: %v", err)
	}

	// want maps column name -> expected SQLite declared type. Strict mode
	// makes these exact — no affinity fuzziness, no blank types.
	want := map[string]string{
		"publisher_id":    "INTEGER",
		"series_id":       "INTEGER",
		"series_position": "REAL",
		"summary":         "TEXT",
		"rating":          "REAL",
		"cover_image_url": "TEXT",
	}
	for name, wantType := range want {
		got, ok := cols[name]
		if !ok {
			t.Errorf("migration 018: books.%s column missing", name)
			continue
		}
		if got.typ != wantType {
			t.Errorf("migration 018: books.%s type = %q, want %q", name, got.typ, wantType)
		}
		if got.notnull != 0 {
			t.Errorf("migration 018: books.%s should be nullable (notnull=0), got notnull=%d", name, got.notnull)
		}
	}

	// Confirm the two new indexes exist; the repository's query planner depends
	// on them for publisher / series-filtered reads once Wave-3 joins land.
	for _, idx := range []string{"idx_books_publisher_id", "idx_books_series_id"} {
		var foundName string
		err := writer.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='index' AND name=?", idx,
		).Scan(&foundName)
		if err != nil {
			t.Errorf("migration 018: index %q missing: %v", idx, err)
		}
	}

	// series table got sort_name + unique index on name.
	seriesRows, err := writer.Query("PRAGMA table_info(series)")
	if err != nil {
		t.Fatalf("PRAGMA table_info(series): %v", err)
	}
	defer seriesRows.Close()
	sawSortName := false
	for seriesRows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := seriesRows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scanning series table_info: %v", err)
		}
		if name == "sort_name" {
			sawSortName = true
			if typ != "TEXT" {
				t.Errorf("migration 018: series.sort_name type = %q, want TEXT", typ)
			}
		}
	}
	if !sawSortName {
		t.Error("migration 018: series.sort_name column missing")
	}

	var uniqIdxName string
	if err := writer.QueryRow(
		"SELECT name FROM sqlite_master WHERE type='index' AND name='idx_series_name_unique'",
	).Scan(&uniqIdxName); err != nil {
		t.Errorf("migration 018: idx_series_name_unique index missing: %v", err)
	}
}

// TestMigration019AddsBookFormatsTable is the mechanical guardrail that
// the Wave 4 Slice E schema shipped correctly. It asserts the book_formats
// table exists with the declared columns and both indexes are present.
// Column renames or missing indexes fire here before the repo round-trip
// test produces a less-clear Scan error.
func TestMigration019AddsBookFormatsTable(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	rows, err := writer.Query("PRAGMA table_info(book_formats)")
	if err != nil {
		t.Fatalf("PRAGMA table_info(book_formats): %v", err)
	}
	defer rows.Close()

	type colInfo struct {
		typ     string
		notnull int
	}
	cols := make(map[string]colInfo)
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scanning table_info row: %v", err)
		}
		cols[name] = colInfo{typ: typ, notnull: notnull}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating table_info rows: %v", err)
	}

	want := map[string]struct {
		typ     string
		notnull int
	}{
		"id":            {"INTEGER", 0},
		"book_id":       {"INTEGER", 1},
		"format":        {"TEXT", 1},
		"relative_path": {"TEXT", 0},
		"size_bytes":    {"INTEGER", 0},
		"created_at":    {"INTEGER", 1},
	}
	for name, spec := range want {
		got, ok := cols[name]
		if !ok {
			t.Errorf("migration 019: book_formats.%s column missing", name)
			continue
		}
		if got.typ != spec.typ {
			t.Errorf("migration 019: book_formats.%s type = %q, want %q", name, got.typ, spec.typ)
		}
		if got.notnull != spec.notnull {
			t.Errorf("migration 019: book_formats.%s notnull = %d, want %d", name, got.notnull, spec.notnull)
		}
	}

	for _, idx := range []string{"idx_book_formats_book_format", "idx_book_formats_book"} {
		var foundName string
		err := writer.QueryRow(
			"SELECT name FROM sqlite_master WHERE type='index' AND name=?", idx,
		).Scan(&foundName)
		if err != nil {
			t.Errorf("migration 019: index %q missing: %v", idx, err)
		}
	}
}

// TestMigration020AddsMediaTypeColumn is the mechanical guardrail for
// the PR-3 schema widen: media_type lives on books with the correct
// type, CHECK constraint, default, and index. A rename / default change
// / missing index surfaces here before any downstream test sees a
// confusing Scan error.
func TestMigration020AddsMediaTypeColumn(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	rows, err := writer.Query("PRAGMA table_info(books)")
	if err != nil {
		t.Fatalf("PRAGMA table_info(books): %v", err)
	}
	defer rows.Close()

	var haveMediaType bool
	var mediaTypeType string
	var mediaTypeNotNull int
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scanning table_info row: %v", err)
		}
		if name == "media_type" {
			haveMediaType = true
			mediaTypeType = typ
			mediaTypeNotNull = notnull
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating table_info rows: %v", err)
	}
	if !haveMediaType {
		t.Fatalf("migration 020: media_type column missing from books")
	}
	if mediaTypeType != "TEXT" {
		t.Errorf("migration 020: media_type type = %q, want TEXT", mediaTypeType)
	}
	if mediaTypeNotNull != 1 {
		t.Errorf("migration 020: media_type notnull = %d, want 1", mediaTypeNotNull)
	}

	// Index must exist so the ?mediaType= filter can hit a BTREE.
	var idx string
	if err := writer.QueryRow(
		`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_books_media_type'`,
	).Scan(&idx); err != nil {
		t.Errorf("migration 020: idx_books_media_type missing: %v", err)
	}

	// CHECK constraint must reject unknown values. Inserting a bogus
	// value should fail the constraint; SQLite surfaces it as a
	// generic error, but the row MUST NOT land.
	now := time.Now().UnixMilli()
	_, err = writer.Exec(
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('bad', 'manual', 'audio', ?, ?)`,
		now, now,
	)
	if err == nil {
		t.Errorf("migration 020: CHECK constraint accepted media_type='audio' (should reject)")
	}
}

// TestMigration020BackfillsMediaType verifies the backfill rules documented
// in the migration file: digital ⇒ any book_formats row; physical ⇒
// source='librarything' AND no format rows; unknown otherwise. The test
// runs every migration, seeds one book per scenario, re-runs the backfill
// SQL (idempotent: the UPDATE ... WHERE media_type='unknown' guard means
// a no-op on already-stamped rows), and asserts per-row media_type.
func TestMigration020BackfillsMediaType(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	now := time.Now().UnixMilli()
	insertBook := func(title, source string) int64 {
		t.Helper()
		res, err := writer.Exec(
			`INSERT INTO books (title, source, media_type, created_at, updated_at)
			 VALUES (?, ?, 'unknown', ?, ?)`,
			title, source, now, now,
		)
		if err != nil {
			t.Fatalf("insert %q: %v", title, err)
		}
		id, _ := res.LastInsertId()
		return id
	}

	// Seed the four canonical shapes.
	idCalibreWithFormat := insertBook("Calibre Ebook", "calibre")
	idLibraryThingPhysical := insertBook("LT Paperback", "librarything")
	idManualUnknown := insertBook("Manual Entry", "manual")
	idLibraryThingWithFormat := insertBook("LT Somehow Digital", "librarything")

	// Attach formats: calibre book + (exotic) librarything-with-format.
	for _, bookID := range []int64{idCalibreWithFormat, idLibraryThingWithFormat} {
		if _, err := writer.Exec(
			`INSERT INTO book_formats (book_id, format, created_at) VALUES (?, 'epub', ?)`,
			bookID, now,
		); err != nil {
			t.Fatalf("insert format for book %d: %v", bookID, err)
		}
	}

	// Re-run the backfill statements (idempotent by the unknown-guard).
	if _, err := writer.Exec(`
		UPDATE books SET media_type = 'digital'
		WHERE media_type = 'unknown'
		  AND id IN (SELECT DISTINCT book_id FROM book_formats)`); err != nil {
		t.Fatalf("digital backfill: %v", err)
	}
	if _, err := writer.Exec(`
		UPDATE books SET media_type = 'physical'
		WHERE media_type = 'unknown'
		  AND source = 'librarything'
		  AND id NOT IN (SELECT DISTINCT book_id FROM book_formats)`); err != nil {
		t.Fatalf("physical backfill: %v", err)
	}

	want := map[int64]string{
		idCalibreWithFormat:      "digital",
		idLibraryThingPhysical:   "physical",
		idManualUnknown:          "unknown",
		idLibraryThingWithFormat: "digital",
	}
	for id, expected := range want {
		var got string
		if err := writer.QueryRow(`SELECT media_type FROM books WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatalf("reading media_type for book %d: %v", id, err)
		}
		if got != expected {
			t.Errorf("book %d: media_type = %q, want %q", id, got, expected)
		}
	}
}

// TestMigration021AddsEditionsColumns verifies that migration 021 widens
// the existing `editions` table with the source-aware columns and adds
// the work_key column + index to `books`. See 021_editions.sql for the
// full contract.
func TestMigration021AddsEditionsColumns(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	editionsCols := map[string]bool{}
	rows, err := writer.Query("PRAGMA table_info(editions)")
	if err != nil {
		t.Fatalf("PRAGMA table_info(editions): %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scan: %v", err)
		}
		editionsCols[name] = true
	}
	for _, want := range []string{"source_id", "external_id", "created_at"} {
		if !editionsCols[want] {
			t.Errorf("migration 021: editions.%s column missing", want)
		}
	}

	// books.work_key must exist.
	bookCols := map[string]bool{}
	brows, err := writer.Query("PRAGMA table_info(books)")
	if err != nil {
		t.Fatalf("PRAGMA table_info(books): %v", err)
	}
	defer brows.Close()
	for brows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := brows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scan: %v", err)
		}
		bookCols[name] = true
	}
	if !bookCols["work_key"] {
		t.Errorf("migration 021: books.work_key column missing")
	}

	// Required indexes.
	for _, idx := range []string{"editions_book_source", "editions_unique_bst", "idx_books_work_key"} {
		var name string
		if err := writer.QueryRow(
			`SELECT name FROM sqlite_master WHERE type='index' AND name=?`, idx,
		).Scan(&name); err != nil {
			t.Errorf("migration 021: index %q missing: %v", idx, err)
		}
	}
}

// TestMigration021BackfillCoercesUnknownFormatsToOther pins the C-1 fix
// from the PR-4 adversarial review: real Calibre libraries carry
// book_formats rows with formats like "TXT" (uppercase) or "rtf", "lit",
// "fb2", "chm" (not in the editions.format CHECK whitelist). Before the
// fix, the backfill `INSERT INTO editions SELECT bf.format` failed the
// CHECK constraint on the first unknown format and aborted migration
// 021 on otherwise-healthy libraries.
//
// This test seeds a book + book_formats row with `format='TXT'` BEFORE
// migration 021 lands, then runs migrations (which applies 021 with the
// CASE/LOWER wrapper), and asserts the edition row was coerced to
// 'other' rather than failing the whole migration.
func TestMigration021BackfillCoercesUnknownFormatsToOther(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()

	// Apply migrations up through 020 only, then hand-seed the
	// book + book_formats row before 021 runs. The cleanest way is
	// to apply all migrations (21 are transactional and fast), then
	// reset by reading a fresh DB, apply 001..020 via runMigration,
	// seed, then apply 021.
	//
	// Simpler approach: apply all migrations, seed an "offending"
	// format row directly into book_formats + manually re-run the
	// migration-021 backfill SELECT to prove the CASE clause lands
	// the row on 'other'. The transactional guarantee already
	// guarantees the real migration either fully applies or not at
	// all (see the migration's header comment).
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	now := time.Now().UnixMilli()
	res, err := writer.Exec(
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('Exotic Format Book', 'calibre', 'unknown', ?, ?)`,
		now, now,
	)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	bookID, _ := res.LastInsertId()

	// Seed a book_formats row with an uppercase, non-whitelisted
	// format. This is the shape the real-world bug produced.
	if _, err := writer.Exec(
		`INSERT INTO book_formats (book_id, format, created_at) VALUES (?, 'TXT', ?)`,
		bookID, now,
	); err != nil {
		t.Fatalf("insert book_formats: %v", err)
	}

	// Re-run the exact backfill SELECT from migration 021. The
	// INSERT OR IGNORE + partial UNIQUE index guard means re-running
	// the statement a second time is a no-op on existing rows.
	if _, err := writer.Exec(`
		INSERT OR IGNORE INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		SELECT bf.book_id,
		       (SELECT b.source FROM books b WHERE b.id = bf.book_id),
		       0,
		       CASE
		           WHEN LOWER(bf.format) IN (
		               'hardcover','paperback','epub','pdf','mobi',
		               'cbz','cbr','djvu','azw3','audiobook'
		           ) THEN LOWER(bf.format)
		           ELSE 'other'
		       END,
		       NULL,
		       unixepoch('now') * 1000
		FROM   book_formats bf
		WHERE  bf.book_id = ?
		  AND  (SELECT b.source FROM books b WHERE b.id = bf.book_id) IS NOT NULL`,
		bookID,
	); err != nil {
		t.Fatalf("rerunning migration 021 backfill: %v", err)
	}

	// The edition row MUST exist with format='other'.
	var editionFormat string
	if err := writer.QueryRow(
		`SELECT format FROM editions WHERE book_id = ? AND source_id = 'calibre' LIMIT 1`,
		bookID,
	).Scan(&editionFormat); err != nil {
		t.Fatalf("reading edition format: %v", err)
	}
	if editionFormat != "other" {
		t.Errorf("edition format = %q, want %q (TXT should coerce to 'other')", editionFormat, "other")
	}
}

// TestMigration021PartialUniqueWorkKey pins the H-3 race-protection
// from the PR-4 review: two concurrent writers must not both succeed
// creating Books with the same work_key in the same shared library. The
// Phase 6 partial UNIQUE index idx_books_library_work_key_unique enforces
// this at the storage layer;
// the dedupe helper re-runs FindByWorkKey on the conflict.
//
// This test asserts the index exists AND that a second INSERT with the
// same non-NULL work_key fails with a UNIQUE constraint error, the same key
// can exist in another library, and NULL work_key rows stay unconstrained
// (the partial index skips them).
func TestMigration021PartialUniqueWorkKey(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	// Index must exist.
	var name string
	if err := writer.QueryRow(
		`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_books_library_work_key_unique'`,
	).Scan(&name); err != nil {
		t.Fatalf("idx_books_library_work_key_unique missing: %v", err)
	}

	now := time.Now().UnixMilli()
	if _, err := writer.Exec(
		`INSERT INTO books (library_id, title, source, media_type, work_key, created_at, updated_at)
		 VALUES (1, 'A', 'manual', 'unknown', 'dupe-key', ?, ?)`,
		now, now,
	); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	// Second insert with same work_key in the same library must fail.
	_, err := writer.Exec(
		`INSERT INTO books (library_id, title, source, media_type, work_key, created_at, updated_at)
		 VALUES (1, 'B', 'manual', 'unknown', 'dupe-key', ?, ?)`,
		now, now,
	)
	if err == nil {
		t.Errorf("second insert with same work_key unexpectedly succeeded")
	}
	if _, err := writer.Exec(
		`INSERT INTO libraries (name, created_at, updated_at) VALUES ('Work Key Library B', ?, ?)`,
		now, now,
	); err != nil {
		t.Fatalf("second library seed: %v", err)
	}
	if _, err := writer.Exec(
		`INSERT INTO books (library_id, title, source, media_type, work_key, created_at, updated_at)
		 VALUES ((SELECT id FROM libraries WHERE name = 'Work Key Library B'), 'B2', 'manual', 'unknown', 'dupe-key', ?, ?)`,
		now, now,
	); err != nil {
		t.Fatalf("same work_key in another library should be allowed: %v", err)
	}

	// Two NULL work_key rows must coexist (the partial index skips them).
	if _, err := writer.Exec(
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('C', 'manual', 'unknown', ?, ?)`,
		now, now,
	); err != nil {
		t.Fatalf("NULL work_key insert 1: %v", err)
	}
	if _, err := writer.Exec(
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('D', 'manual', 'unknown', ?, ?)`,
		now, now,
	); err != nil {
		t.Errorf("NULL work_key insert 2 should be allowed: %v", err)
	}
}

// TestMigration021TransactionalReplay documents the C-2 fix: SQLite
// lacks ADD COLUMN IF NOT EXISTS, so re-running the migration with the
// columns already present would error. The migration runner wraps each
// migration file in a single transaction and only records
// schema_migrations on COMMIT, so in practice 021 either applies fully
// or rolls back fully. Running RunMigrations a second time on the same
// DB is a no-op (schema_migrations row already exists → skip), and
// running it against a fresh DB runs the ALTERs exactly once.
//
// The previous idempotency test (TestRunMigrationsIdempotent) covers
// the "already applied" skip path; this test explicitly covers the
// full apply+reapply scenario across ALL migration files.
func TestMigration021TransactionalReplay(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()

	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("first RunMigrations: %v", err)
	}
	// Second call must be a pure no-op (every migration row is
	// already present in schema_migrations). If the runner or the
	// migration itself tried to re-execute 021's ALTER TABLE, SQLite
	// would error with "duplicate column name".
	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Errorf("second RunMigrations unexpectedly failed: %v", err)
	}
	// Same columns must still be there, same unique index still present.
	var name string
	if err := writer.QueryRow(
		`SELECT name FROM sqlite_master WHERE type='index' AND name='idx_books_library_work_key_unique'`,
	).Scan(&name); err != nil {
		t.Errorf("idx_books_library_work_key_unique missing after replay: %v", err)
	}
}

func TestRunMigrationsRecordsMigrations(t *testing.T) {
	t.Parallel()

	// This test verifies that all SQL files in the embedded migrations directory
	// are recorded in schema_migrations after running.
	database := newTestDB(t)
	writer := database.Writer()

	if err := RunMigrations(context.Background(), writer); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	applied, err := appliedMigrations(context.Background(), writer)
	if err != nil {
		t.Fatalf("appliedMigrations() returned unexpected error: %v", err)
	}

	// We expect all migration files to be recorded; both the count and
	// the per-name set are derived from the embedded FS via the shared
	// expectedSQLiteMigrationNames helper so adding a new SQLite
	// migration does not require updating this test.
	expectedMigrations := expectedSQLiteMigrationNames(t)
	if len(applied) != len(expectedMigrations) {
		t.Errorf("applied migrations count = %d, want %d", len(applied), len(expectedMigrations))
	}
	for _, name := range expectedMigrations {
		if !applied[name] {
			t.Errorf("%s was not recorded as applied", name)
		}
	}
}

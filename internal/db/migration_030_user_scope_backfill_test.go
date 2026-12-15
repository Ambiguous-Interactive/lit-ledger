package db

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// migration030Name is the SQLite per-user-scope migration whose migration-time
// backfill this test pins. Migrations strictly before it are replayed to build
// the pre-030 schema; this one is run alone afterward.
const migration030Name = "030_user_content_user_scope.sql"

// TestMigration030BackfillsAlreadyBootstrappedInstance pins the
// "already bootstrapped, THEN migrate" upgrade ordering for the SQLite
// per-user-scope migration (030).
//
// This is the most common upgrade path and the one BootstrapFirstAdmin cannot
// cover: an instance that already completed first-admin bootstrap has a row in
// identity_bootstrap (id = 1) and will never run BootstrapFirstAdmin again. If
// migration 030 copied pre-existing rating/review/reading-status rows with
// user_id = NULL, those rows would be orphaned forever and invisible to every
// per-user query. Migration 030 must instead stamp them from the completed
// bootstrap row via `(SELECT completed_by_user_id FROM identity_bootstrap
// WHERE id = 1)`.
//
// Faithful replay: a fresh raw SQLite DB has every migration BEFORE 030 applied
// in order via the package-private migration helpers, a completed bootstrap and
// one legacy (no-user_id) row per content table are seeded against that real
// pre-030 schema, then migration 030 is run alone. Afterward every content
// row's user_id must equal the bootstrap admin's id.
//
// Non-vacuity: the seeded rows are asserted to genuinely lack a user_id column
// before 030 runs (so the post-030 check measures the migration, not the seed).
// The assertion was additionally confirmed to fail if migration 030's backfill
// subquery is replaced with a hardcoded NULL.
func TestMigration030BackfillsAlreadyBootstrappedInstance(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	adminUserID := migrateUpToAndSeedBootstrappedInstance(t, ctx, writer)

	// Sanity: before 030 the content tables have NO user_id column at all, so
	// the seed cannot have pre-stamped an owner. This makes the post-030
	// assertion non-vacuous.
	for _, table := range []string{"user_ratings", "user_reviews", "reading_status"} {
		if columnExists(t, ctx, writer, table, "user_id") {
			t.Fatalf("pre-030 %s already has a user_id column; replay did not stop before 030", table)
		}
	}

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration030Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration030Name, err)
	}

	for _, table := range []string{"user_ratings", "user_reviews", "reading_status"} {
		got := singleRowUserID(t, ctx, writer, table)
		if !got.Valid {
			t.Fatalf("%s row still has NULL user_id after migration 030; migration-time backfill did not run for an already-bootstrapped instance", table)
		}
		if got.Int64 != adminUserID {
			t.Fatalf("%s row user_id = %d after migration 030, want bootstrap admin id %d", table, got.Int64, adminUserID)
		}
	}
}

// TestMigration030DefersNotYetBootstrappedInstance pins the complementary
// "migrate, THEN bootstrap" ordering at the migration boundary: when
// identity_bootstrap is empty, migration 030's backfill subquery yields NULL,
// so the copied rows are correctly left orphaned for BootstrapFirstAdmin to
// stamp later. This guarantees the migration never invents an owner and never
// errors when no bootstrap exists.
func TestMigration030DefersNotYetBootstrappedInstance(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	bookID := migrateUpTo030(t, ctx, writer)
	// No identity_bootstrap row: this is a fresh install that has not bootstrapped.
	seedLegacyContentRows(t, ctx, writer, bookID)

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration030Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration030Name, err)
	}

	for _, table := range []string{"user_ratings", "user_reviews", "reading_status"} {
		got := singleRowUserID(t, ctx, writer, table)
		if got.Valid {
			t.Fatalf("%s row user_id = %d after migration 030 with no bootstrap; migration must defer to BootstrapFirstAdmin (leave NULL)", table, got.Int64)
		}
	}
}

// migrateUpTo030 applies every SQLite migration strictly before 030 to the
// given raw writer, seeds one book, and returns the book's id. The book is
// created via migration 001's schema so the legacy content rows have a valid FK.
func migrateUpTo030(t *testing.T, ctx context.Context, writer *sql.DB) int64 {
	t.Helper()

	// runMigrationWithDialect records each applied migration into
	// schema_migrations, which RunMigrationsWithDialect normally creates first;
	// create it here so the per-file replay can record its rows.
	if err := createMigrationsTableWithDialect(ctx, writer, dialect.NewSQLite()); err != nil {
		t.Fatalf("createMigrationsTableWithDialect returned error: %v", err)
	}

	names, err := migrationNames(migrationFS, "migrations")
	if err != nil {
		t.Fatalf("migrationNames(sqlite) returned error: %v", err)
	}
	ran := false
	for _, name := range names {
		if name >= migration030Name {
			break
		}
		ran = true
		if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", name); err != nil {
			t.Fatalf("running migration %q returned error: %v", name, err)
		}
	}
	if !ran {
		t.Fatalf("no migrations ran before %q; replay range is empty", migration030Name)
	}

	var bookID int64
	if err := writer.QueryRowContext(ctx,
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?) RETURNING id`,
		"Migration 030 Backfill Book", "manual", "unknown",
		userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&bookID); err != nil {
		t.Fatalf("seeding book on pre-030 schema: %v", err)
	}
	return bookID
}

// migrateUpToAndSeedBootstrappedInstance applies migrations up to (not
// including) 030, then seeds a completed bootstrap (a users row + an
// identity_bootstrap row id=1 pointing at it) and one legacy content row per
// reading-data table. It returns the bootstrap admin's user id.
func migrateUpToAndSeedBootstrappedInstance(t *testing.T, ctx context.Context, writer *sql.DB) int64 {
	t.Helper()

	bookID := migrateUpTo030(t, ctx, writer)

	var adminUserID int64
	if err := writer.QueryRowContext(ctx,
		`INSERT INTO users (display_name, email, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?) RETURNING id`,
		"Migration 030 Bootstrap Admin", "migration030.admin@example.test", "active",
		userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&adminUserID); err != nil {
		t.Fatalf("seeding bootstrap admin user on pre-030 schema: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO identity_bootstrap (id, completed_by_user_id, completed_at) VALUES (?, ?, ?)`,
		1, adminUserID, userContentContractBookTimestampMillis,
	); err != nil {
		t.Fatalf("seeding completed identity_bootstrap on pre-030 schema: %v", err)
	}

	seedLegacyContentRows(t, ctx, writer, bookID)
	return adminUserID
}

// seedLegacyContentRows inserts one row into each pre-030 content table using
// the legacy (no user_id) schema, modelling pre-existing single-user content.
func seedLegacyContentRows(t *testing.T, ctx context.Context, writer *sql.DB, bookID int64) {
	t.Helper()

	stmts := []struct {
		query string
		args  []any
	}{
		{
			query: `INSERT INTO user_ratings (book_id, rating, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			args:  []any{bookID, 5, userContentContractBookTimestampMillis, userContentContractBookTimestampMillis},
		},
		{
			query: `INSERT INTO user_reviews (book_id, review_text, contains_spoilers, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			args:  []any{bookID, "legacy review awaiting backfill", 0, userContentContractBookTimestampMillis, userContentContractBookTimestampMillis},
		},
		{
			query: `INSERT INTO reading_status (book_id, status, started_at, finished_at, updated_at) VALUES (?, ?, NULL, NULL, ?)`,
			args:  []any{bookID, "reading", userContentContractBookTimestampMillis},
		},
	}
	for _, s := range stmts {
		if _, err := writer.ExecContext(ctx, s.query, s.args...); err != nil {
			t.Fatalf("seeding legacy content row with %q: %v", s.query, err)
		}
	}
}

// singleRowUserID reads the nullable user_id of the single row in the given
// content table. The table name is a fixed test-local constant, never input.
func singleRowUserID(t *testing.T, ctx context.Context, writer *sql.DB, table string) sql.NullInt64 {
	t.Helper()

	var userID sql.NullInt64
	//#nosec G701 -- table name is a fixed test-local constant from a closed allow-list; no caller input
	if err := writer.QueryRowContext(ctx, "SELECT user_id FROM "+table).Scan(&userID); err != nil {
		t.Fatalf("reading %s.user_id: %v", table, err)
	}
	return userID
}

// columnExists reports whether the given SQLite table has a column of the given
// name, via PRAGMA table_info. Used to assert the pre-030 schema has no user_id
// column so the post-030 backfill assertion is non-vacuous.
func columnExists(t *testing.T, ctx context.Context, writer *sql.DB, table, column string) bool {
	t.Helper()

	//#nosec G701 -- table name is a fixed test-local constant interpolated into a PRAGMA; PRAGMA does not accept bound parameters for the table name
	rows, err := writer.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		t.Fatalf("PRAGMA table_info(%s): %v", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			t.Fatalf("scanning PRAGMA table_info(%s) row: %v", table, err)
		}
		if name == column {
			return true
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating PRAGMA table_info(%s): %v", table, err)
	}
	return false
}

package db

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// migration036Name is the SQLite per-user-scope migration whose migration-time
// backfill this test pins. Migrations strictly before it are replayed to build
// the pre-036 schema; this one is run alone afterward.
const migration036Name = "036_personal_recommendation_user_scope.sql"

// TestMigration036BackfillsAlreadyBootstrappedInstance pins the
// "already bootstrapped, THEN migrate" upgrade ordering for the SQLite
// personal_recommendations per-user-scope migration (036).
//
// This is the most common upgrade path and the one BootstrapFirstAdmin cannot
// cover: an instance that already completed first-admin bootstrap has a row in
// identity_bootstrap (id = 1) and will never run BootstrapFirstAdmin again. If
// migration 036 copied pre-existing personal_recommendations rows with
// user_id = NULL, those rows would be orphaned forever and invisible to every
// per-user query. Migration 036 must instead stamp them from the completed
// bootstrap row via `(SELECT completed_by_user_id FROM identity_bootstrap
// WHERE id = 1)`.
//
// Faithful replay: a fresh raw SQLite DB has every migration BEFORE 036 applied
// in order via the package-private migration helpers, a completed bootstrap and
// one legacy (no-user_id) personal_recommendations row are seeded against that
// real pre-036 schema, then migration 036 is run alone. Afterward the row's
// user_id must equal the bootstrap admin's id.
//
// Non-vacuity: the seeded row is asserted to genuinely lack a user_id column
// before 036 runs (so the post-036 check measures the migration, not the seed).
func TestMigration036BackfillsAlreadyBootstrappedInstance(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	adminUserID := migrateUpToAndSeedBootstrappedPersonalRec(t, ctx, writer)

	// Sanity: before 036 the personal_recommendations table has NO user_id
	// column at all, so the seed cannot have pre-stamped an owner. This makes
	// the post-036 assertion non-vacuous.
	if columnExists(t, ctx, writer, "personal_recommendations", "user_id") {
		t.Fatalf("pre-036 personal_recommendations already has a user_id column; replay did not stop before 036")
	}

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration036Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration036Name, err)
	}

	got := singleRowUserID(t, ctx, writer, "personal_recommendations")
	if !got.Valid {
		t.Fatalf("personal_recommendations row still has NULL user_id after migration 036; migration-time backfill did not run for an already-bootstrapped instance")
	}
	if got.Int64 != adminUserID {
		t.Fatalf("personal_recommendations row user_id = %d after migration 036, want bootstrap admin id %d", got.Int64, adminUserID)
	}
}

// TestMigration036DefersNotYetBootstrappedInstance pins the complementary
// "migrate, THEN bootstrap" ordering at the migration boundary: when
// identity_bootstrap is empty, migration 036's backfill subquery yields NULL,
// so the copied row is correctly left orphaned for BootstrapFirstAdmin to
// stamp later. This guarantees the migration never invents an owner and never
// errors when no bootstrap exists.
func TestMigration036DefersNotYetBootstrappedInstance(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	bookID, contactID := migrateUpTo036(t, ctx, writer)
	// No identity_bootstrap row: this is a fresh install that has not bootstrapped.
	seedLegacyPersonalRecRow(t, ctx, writer, bookID, contactID)

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration036Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration036Name, err)
	}

	got := singleRowUserID(t, ctx, writer, "personal_recommendations")
	if got.Valid {
		t.Fatalf("personal_recommendations row user_id = %d after migration 036 with no bootstrap; migration must defer to BootstrapFirstAdmin (leave NULL)", got.Int64)
	}
}

// migrateUpTo036 applies every SQLite migration strictly before 036 to the
// given raw writer, seeds one book and one contact, and returns their ids. The
// book + contact are created via the pre-036 schema so the legacy
// personal_recommendations row has valid FKs.
func migrateUpTo036(t *testing.T, ctx context.Context, writer *sql.DB) (int64, int64) {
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
		if name >= migration036Name {
			break
		}
		ran = true
		if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", name); err != nil {
			t.Fatalf("running migration %q returned error: %v", name, err)
		}
	}
	if !ran {
		t.Fatalf("no migrations ran before %q; replay range is empty", migration036Name)
	}

	var bookID int64
	if err := writer.QueryRowContext(ctx,
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?) RETURNING id`,
		"Migration 036 Backfill Book", "manual", "unknown",
		userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&bookID); err != nil {
		t.Fatalf("seeding book on pre-036 schema: %v", err)
	}

	var contactID int64
	if err := writer.QueryRowContext(ctx,
		`INSERT INTO contacts (name, created_at)
		 VALUES (?, ?) RETURNING id`,
		"Migration 036 Backfill Contact", userContentContractBookTimestampMillis,
	).Scan(&contactID); err != nil {
		t.Fatalf("seeding contact on pre-036 schema: %v", err)
	}
	return bookID, contactID
}

// migrateUpToAndSeedBootstrappedPersonalRec applies migrations up to (not
// including) 036, then seeds a completed bootstrap (a users row + an
// identity_bootstrap row id=1 pointing at it) and one legacy
// personal_recommendations row. It returns the bootstrap admin's user id.
func migrateUpToAndSeedBootstrappedPersonalRec(t *testing.T, ctx context.Context, writer *sql.DB) int64 {
	t.Helper()

	bookID, contactID := migrateUpTo036(t, ctx, writer)

	var adminUserID int64
	if err := writer.QueryRowContext(ctx,
		`INSERT INTO users (display_name, email, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?) RETURNING id`,
		"Migration 036 Bootstrap Admin", "migration036.admin@example.test", "active",
		userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&adminUserID); err != nil {
		t.Fatalf("seeding bootstrap admin user on pre-036 schema: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO identity_bootstrap (id, completed_by_user_id, completed_at) VALUES (?, ?, ?)`,
		1, adminUserID, userContentContractBookTimestampMillis,
	); err != nil {
		t.Fatalf("seeding completed identity_bootstrap on pre-036 schema: %v", err)
	}

	seedLegacyPersonalRecRow(t, ctx, writer, bookID, contactID)
	return adminUserID
}

// seedLegacyPersonalRecRow inserts one row into the pre-036
// personal_recommendations table using the legacy (no user_id) schema,
// modelling pre-existing single-user content.
func seedLegacyPersonalRecRow(t *testing.T, ctx context.Context, writer *sql.DB, bookID, contactID int64) {
	t.Helper()

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO personal_recommendations (book_id, contact_id, note, created_at) VALUES (?, ?, ?, ?)`,
		bookID, contactID, "legacy recommendation awaiting backfill", userContentContractBookTimestampMillis,
	); err != nil {
		t.Fatalf("seeding legacy personal_recommendations row: %v", err)
	}
}

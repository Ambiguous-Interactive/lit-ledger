package db

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// migration031Name is the SQLite push/device per-user-scope migration whose
// migration-time backfill this test pins. Migrations strictly before it are
// replayed to build the pre-031 schema; this one is run alone afterward.
const migration031Name = "031_user_content_push_user_scope.sql"

// migration032Name is the SQLite follow-up that claims late old-binary
// push/device rows inserted after migration 031's one-time backfill.
const migration032Name = "032_push_device_legacy_owner_claim.sql"

// migration033PostgresName is the Postgres push/device per-user-scope migration
// corresponding to SQLite 031.
const migration033PostgresName = "033_user_content_push_user_scope.sql"

// migration034PostgresName is the Postgres follow-up corresponding to SQLite 032.
const migration034PostgresName = "034_push_device_legacy_owner_claim.sql"

// pushDeviceBackfillTables are the two tables migration 031 makes user-owned.
var pushDeviceBackfillTables = []string{"push_subscriptions", "device_registrations"}

// TestMigration031BackfillsAlreadyBootstrappedInstance pins the
// "already bootstrapped, THEN migrate" upgrade ordering for the SQLite
// push/device per-user-scope migration (031).
//
// This is the most common upgrade path and the one BootstrapFirstAdmin cannot
// cover: an instance that already completed first-admin bootstrap has a row in
// identity_bootstrap (id = 1) and will never run BootstrapFirstAdmin again. If
// migration 031 left pre-existing push/device rows with user_id = NULL, those
// rows would be orphaned forever and invisible to every per-user query.
// Migration 031 must instead stamp them from the completed bootstrap row via
// `(SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)`.
//
// Faithful replay: a fresh raw SQLite DB has every migration BEFORE 031 applied
// in order via the package-private migration helpers, a completed bootstrap and
// one legacy (no-user_id) row per push/device table are seeded against that real
// pre-031 schema, then migration 031 is run alone. Afterward every push/device
// row's user_id must equal the bootstrap admin's id.
//
// Non-vacuity: the seeded rows are asserted to genuinely lack a user_id column
// before 031 runs (so the post-031 check measures the migration, not the seed).
func TestMigration031BackfillsAlreadyBootstrappedInstance(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	adminUserID := migrateUpToAndSeedBootstrappedPushDeviceInstance(t, ctx, writer)

	// Sanity: before 031 the push/device tables have NO user_id column at all,
	// so the seed cannot have pre-stamped an owner. This makes the post-031
	// assertion non-vacuous.
	for _, table := range pushDeviceBackfillTables {
		if columnExists(t, ctx, writer, table, "user_id") {
			t.Fatalf("pre-031 %s already has a user_id column; replay did not stop before 031", table)
		}
	}

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration031Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration031Name, err)
	}

	for _, table := range pushDeviceBackfillTables {
		got := singleRowUserID(t, ctx, writer, table)
		if !got.Valid {
			t.Fatalf("%s row still has NULL user_id after migration 031; migration-time backfill did not run for an already-bootstrapped instance", table)
		}
		if got.Int64 != adminUserID {
			t.Fatalf("%s row user_id = %d after migration 031, want bootstrap admin id %d", table, got.Int64, adminUserID)
		}
	}
}

// TestMigration031DefersNotYetBootstrappedInstance pins the complementary
// "migrate, THEN bootstrap" ordering at the migration boundary: when
// identity_bootstrap is empty, migration 031's backfill guard prevents the
// UPDATE from touching pre-existing rows, so they are correctly left orphaned
// for BootstrapFirstAdmin to stamp later. This guarantees the migration never
// invents an owner and never churns rows when no bootstrap exists.
func TestMigration031DefersNotYetBootstrappedInstance(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	migrateUpTo031(t, ctx, writer)
	// No identity_bootstrap row: this is a fresh install that has not bootstrapped.
	seedLegacyPushDeviceRows(t, ctx, writer)

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration031Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration031Name, err)
	}

	for _, table := range pushDeviceBackfillTables {
		got := singleRowUserID(t, ctx, writer, table)
		if got.Valid {
			t.Fatalf("%s row user_id = %d after migration 031 with no bootstrap; migration must defer to BootstrapFirstAdmin (leave NULL)", table, got.Int64)
		}
	}
}

// TestMigration032ClaimsLateLegacyRowsAfterBootstrap pins the one-time repair
// branch in the SQLite follow-up migration: if an old binary inserts push/device
// rows after migration 031 has run and after bootstrap has completed, migration
// 032 must claim those NULL-user rows even before any runtime repository repair
// path is invoked.
func TestMigration032ClaimsLateLegacyRowsAfterBootstrap(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()

	runMigrationsThroughWithDialect(t, ctx, writer, dialect.NewSQLite(), "migrations", migration031Name)
	adminUserID := seedRollingDeployCompletedBootstrap(t, database, userContentContractBookTimestampMillis)
	pushID := insertRollingDeployLegacyPushSubscription(t, database, "https://migration032.example/late-legacy", userContentContractBookTimestampMillis+1)
	deviceID := insertRollingDeployLegacyDeviceRegistration(t, database, "migration032-late-legacy-token", userContentContractBookTimestampMillis+1)

	assertPushDeviceRowsUserIDNull(t, database, pushID, deviceID)

	if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", migration032Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration032Name, err)
	}

	assertPushDeviceRowsClaimedByUser(t, database, pushID, deviceID, adminUserID)
}

// TestMigration034ClaimsLateLegacyRowsAfterBootstrap is the same replay for the
// Postgres stream. It runs only when the disposable Postgres test DSN is
// configured, matching the repository contract test convention.
func TestMigration034ClaimsLateLegacyRowsAfterBootstrap(t *testing.T) {
	t.Parallel()

	dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run Postgres migration replay coverage")
	}

	d := dialect.NewPostgres()
	schemaName := newRepositoryContractPostgresSchema(t, d, "migration_034_claim", dsn)
	schemaDSN := repositoryContractPostgresDSNWithSearchPath(t, dsn, schemaName)
	database, err := NewDBWithDialect(d, schemaDSN, 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(postgres) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close(postgres) returned error during cleanup: %v", err)
		}
	})

	ctx := context.Background()
	writer := database.Writer()
	runMigrationsThroughWithDialect(t, ctx, writer, d, "migrations/postgres", migration033PostgresName)
	adminUserID := seedRollingDeployCompletedBootstrap(t, database, userContentContractBookTimestampMillis)
	pushID := insertRollingDeployLegacyPushSubscription(t, database, "https://migration034.example/late-legacy", userContentContractBookTimestampMillis+1)
	deviceID := insertRollingDeployLegacyDeviceRegistration(t, database, "migration034-late-legacy-token", userContentContractBookTimestampMillis+1)

	assertPushDeviceRowsUserIDNull(t, database, pushID, deviceID)

	if err := runMigrationWithDialect(ctx, writer, d, "migrations/postgres", migration034PostgresName); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration034PostgresName, err)
	}

	assertPushDeviceRowsClaimedByUser(t, database, pushID, deviceID, adminUserID)
}

// migrateUpTo031 applies every SQLite migration strictly before 031 to the
// given raw writer. The push/device tables exist by migrations 010/011, well
// before 031.
func migrateUpTo031(t *testing.T, ctx context.Context, writer *sql.DB) {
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
		if name >= migration031Name {
			break
		}
		ran = true
		if err := runMigrationWithDialect(ctx, writer, dialect.NewSQLite(), "migrations", name); err != nil {
			t.Fatalf("running migration %q returned error: %v", name, err)
		}
	}
	if !ran {
		t.Fatalf("no migrations ran before %q; replay range is empty", migration031Name)
	}
}

func runMigrationsThroughWithDialect(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect, dir, stopAt string) {
	t.Helper()

	if err := createMigrationsTableWithDialect(ctx, writer, d); err != nil {
		t.Fatalf("createMigrationsTableWithDialect(%s) returned error: %v", d.Name(), err)
	}
	names, err := migrationNames(migrationFS, dir)
	if err != nil {
		t.Fatalf("migrationNames(%s) returned error: %v", dir, err)
	}
	ranStop := false
	for _, name := range names {
		if err := runMigrationWithDialect(ctx, writer, d, dir, name); err != nil {
			t.Fatalf("running migration %q returned error: %v", name, err)
		}
		if name == stopAt {
			ranStop = true
			break
		}
	}
	if !ranStop {
		t.Fatalf("migration %q not found in %s stream", stopAt, dir)
	}
}

// migrateUpToAndSeedBootstrappedPushDeviceInstance applies migrations up to (not
// including) 031, then seeds a completed bootstrap (a users row + an
// identity_bootstrap row id=1 pointing at it) and one legacy push/device row per
// table. It returns the bootstrap admin's user id.
func migrateUpToAndSeedBootstrappedPushDeviceInstance(t *testing.T, ctx context.Context, writer *sql.DB) int64 {
	t.Helper()

	migrateUpTo031(t, ctx, writer)

	var adminUserID int64
	if err := writer.QueryRowContext(ctx,
		`INSERT INTO users (display_name, email, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?) RETURNING id`,
		"Migration 031 Bootstrap Admin", "migration031.admin@example.test", "active",
		userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&adminUserID); err != nil {
		t.Fatalf("seeding bootstrap admin user on pre-031 schema: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO identity_bootstrap (id, completed_by_user_id, completed_at) VALUES (?, ?, ?)`,
		1, adminUserID, userContentContractBookTimestampMillis,
	); err != nil {
		t.Fatalf("seeding completed identity_bootstrap on pre-031 schema: %v", err)
	}

	seedLegacyPushDeviceRows(t, ctx, writer)
	return adminUserID
}

// seedLegacyPushDeviceRows inserts one row into each pre-031 push/device table
// using the legacy (no user_id) schema, modelling pre-existing single-user
// device data.
func seedLegacyPushDeviceRows(t *testing.T, ctx context.Context, writer *sql.DB) {
	t.Helper()

	stmts := []struct {
		query string
		args  []any
	}{
		{
			query: `INSERT INTO push_subscriptions (endpoint, key_p256dh, key_auth, user_agent, created_at) VALUES (?, ?, ?, ?, ?)`,
			args:  []any{"https://migration031.example/legacy", "legacy-p256dh", "legacy-auth", "Legacy/1.0", userContentContractBookTimestampMillis},
		},
		{
			query: `INSERT INTO device_registrations (device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			args:  []any{"migration031-legacy-token", "android", "Legacy Phone", "arn:aws:sns:us-east-1:000000000000:endpoint/GCM/legacy", userContentContractBookTimestampMillis, userContentContractBookTimestampMillis},
		},
	}
	for _, s := range stmts {
		if _, err := writer.ExecContext(ctx, s.query, s.args...); err != nil {
			t.Fatalf("seeding legacy push/device row with %q: %v", s.query, err)
		}
	}
}

func assertPushDeviceRowsUserIDNull(t *testing.T, database *DB, pushID, deviceID int64) {
	t.Helper()

	if got := rollingDeployRowUserID(t, database, "push_subscriptions", pushID); got.Valid {
		t.Fatalf("late legacy push subscription user_id = %d before repair, want NULL", got.Int64)
	}
	if got := rollingDeployRowUserID(t, database, "device_registrations", deviceID); got.Valid {
		t.Fatalf("late legacy device registration user_id = %d before repair, want NULL", got.Int64)
	}
}

func assertPushDeviceRowsClaimedByUser(t *testing.T, database *DB, pushID, deviceID, userID int64) {
	t.Helper()

	if got := rollingDeployRowUserID(t, database, "push_subscriptions", pushID); !got.Valid || got.Int64 != userID {
		t.Fatalf("late legacy push subscription user_id = %+v after repair, want %d", got, userID)
	}
	if got := rollingDeployRowUserID(t, database, "device_registrations", deviceID); !got.Valid || got.Int64 != userID {
		t.Fatalf("late legacy device registration user_id = %+v after repair, want %d", got, userID)
	}
}

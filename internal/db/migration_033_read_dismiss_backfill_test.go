package db

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
)

// migration033Name is the SQLite read/dismiss-state per-user-scope migration
// whose migration-time backfill this test pins. Migrations strictly before it
// are replayed to build the pre-033 schema; this one is run alone afterward.
const migration033Name = "033_user_content_read_dismiss_user_scope.sql"

// migration035PostgresName is the Postgres read/dismiss-state per-user-scope
// migration corresponding to SQLite 033.
const migration035PostgresName = "035_user_content_read_dismiss_user_scope.sql"

// TestMigration033BackfillsAlreadyBootstrappedInstance pins the
// "already bootstrapped, THEN migrate" upgrade ordering for the SQLite
// read/dismiss-state per-user-scope migration (033).
//
// An instance that already completed first-admin bootstrap has a row in
// identity_bootstrap (id = 1) and will never run BootstrapFirstAdmin again. If
// migration 033 created no join rows for the pre-existing is_read=1 /
// dismissed=1 flags, that read/dismiss state would be invisible to every
// per-user query forever. Migration 033 must instead INSERT a join row for the
// completed bootstrap admin for each globally-flagged parent row, stamping
// read_at / dismissed_at from the parent timestamp.
//
// Non-vacuity: the join tables genuinely do not exist before 033 runs, and one
// of each parent row is left UNFLAGGED so the post-033 assertion proves the
// migration only stamps flagged rows (not all rows).
func TestMigration033BackfillsAlreadyBootstrappedInstance(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()
	d := dialect.NewSQLite()

	adminUserID := migrateUpTo033(t, ctx, writer, d)

	// Seed parent rows on the pre-033 schema: one flagged + one unflagged each.
	readNotifID := seedNotification(t, ctx, writer, d, "read notification", 1, 1_700_000_000_111)
	unreadNotifID := seedNotification(t, ctx, writer, d, "unread notification", 0, 1_700_000_000_222)
	bookID := seedBookForMigration033(t, ctx, writer, d)
	dismissedRecID := seedRecommendation(t, ctx, writer, d, bookID, "dismissed rec", 1, 1_700_000_000_333)
	activeRecID := seedRecommendation(t, ctx, writer, d, bookID, "active rec", 0, 1_700_000_000_444)

	// Sanity: the join tables do not exist before 033, so the seed cannot have
	// pre-stamped any per-user state. This makes the post-033 assertion
	// non-vacuous.
	for _, table := range []string{"notification_read_state", "recommendation_dismissals"} {
		if tableExists(t, ctx, writer, table) {
			t.Fatalf("pre-033 schema already has %s table; replay did not stop before 033", table)
		}
	}

	if err := runMigrationWithDialect(ctx, writer, d, "migrations", migration033Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration033Name, err)
	}

	// The flagged rows get a join row for the admin, stamped from the parent
	// timestamp; the unflagged rows get none.
	assertReadStateRow(t, ctx, writer, d, readNotifID, adminUserID, 1_700_000_000_111)
	assertNoReadStateRow(t, ctx, writer, d, unreadNotifID)
	assertDismissalRow(t, ctx, writer, d, dismissedRecID, adminUserID, 1_700_000_000_333)
	assertNoDismissalRow(t, ctx, writer, d, activeRecID)
}

// TestMigration033DefersNotYetBootstrappedInstance pins the complementary
// "migrate, THEN bootstrap" ordering: when identity_bootstrap is empty,
// migration 033's INSERT...SELECT guard prevents creating any join rows, so the
// flags stay carried only by the global columns until BootstrapFirstAdmin runs.
func TestMigration033DefersNotYetBootstrappedInstance(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	writer := database.Writer()
	d := dialect.NewSQLite()

	migrateUpTo033NoBootstrap(t, ctx, writer, d)

	readNotifID := seedNotification(t, ctx, writer, d, "read notification", 1, 1_700_000_000_111)
	bookID := seedBookForMigration033(t, ctx, writer, d)
	dismissedRecID := seedRecommendation(t, ctx, writer, d, bookID, "dismissed rec", 1, 1_700_000_000_333)

	if err := runMigrationWithDialect(ctx, writer, d, "migrations", migration033Name); err != nil {
		t.Fatalf("running migration %q returned error: %v", migration033Name, err)
	}

	// No bootstrap row means no join rows: the migration must defer to
	// BootstrapFirstAdmin.
	assertNoReadStateRow(t, ctx, writer, d, readNotifID)
	assertNoDismissalRow(t, ctx, writer, d, dismissedRecID)
}

// TestMigration035BackfillsAlreadyBootstrappedInstance is the same replay for
// the Postgres stream. It runs only when the disposable Postgres test DSN is
// configured, matching the repository contract test convention.
func TestMigration035BackfillsAlreadyBootstrappedInstance(t *testing.T) {
	t.Parallel()

	dsn := strings.TrimSpace(os.Getenv("LIT_LEDGER_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("set LIT_LEDGER_TEST_POSTGRES_DSN to a disposable Postgres database to run Postgres migration replay coverage")
	}

	d := dialect.NewPostgres()
	schemaName := newRepositoryContractPostgresSchema(t, d, "migration_035_backfill", dsn)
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

	// Replay every Postgres migration strictly before 035.
	if err := createMigrationsTableWithDialect(ctx, writer, d); err != nil {
		t.Fatalf("createMigrationsTableWithDialect(postgres) returned error: %v", err)
	}
	names, err := migrationNames(migrationFS, "migrations/postgres")
	if err != nil {
		t.Fatalf("migrationNames(postgres) returned error: %v", err)
	}
	for _, name := range names {
		if name >= migration035PostgresName {
			break
		}
		if err := runMigrationWithDialect(ctx, writer, d, "migrations/postgres", name); err != nil {
			t.Fatalf("running Postgres migration %q returned error: %v", name, err)
		}
	}

	adminUserID := seedRollingDeployCompletedBootstrap(t, database, userContentContractBookTimestampMillis)
	readNotifID := seedNotification(t, ctx, writer, d, "read notification", 1, 1_700_000_000_111)
	unreadNotifID := seedNotification(t, ctx, writer, d, "unread notification", 0, 1_700_000_000_222)
	bookID := seedBookForMigration033(t, ctx, writer, d)
	dismissedRecID := seedRecommendation(t, ctx, writer, d, bookID, "dismissed rec", 1, 1_700_000_000_333)
	activeRecID := seedRecommendation(t, ctx, writer, d, bookID, "active rec", 0, 1_700_000_000_444)

	if err := runMigrationWithDialect(ctx, writer, d, "migrations/postgres", migration035PostgresName); err != nil {
		t.Fatalf("running Postgres migration %q returned error: %v", migration035PostgresName, err)
	}

	assertReadStateRow(t, ctx, writer, d, readNotifID, adminUserID, 1_700_000_000_111)
	assertNoReadStateRow(t, ctx, writer, d, unreadNotifID)
	assertDismissalRow(t, ctx, writer, d, dismissedRecID, adminUserID, 1_700_000_000_333)
	assertNoDismissalRow(t, ctx, writer, d, activeRecID)
}

// migrateUpTo033 applies every SQLite migration strictly before 033 and seeds a
// completed bootstrap (a users row + an identity_bootstrap row id=1). It returns
// the bootstrap admin's user id.
func migrateUpTo033(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect) int64 {
	t.Helper()

	migrateUpTo033NoBootstrap(t, ctx, writer, d)

	var adminUserID int64
	query := d.RewritePlaceholders(`
		INSERT INTO users (display_name, email, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?) RETURNING id`)
	if err := writer.QueryRowContext(ctx,
		query,
		"Migration 033 Bootstrap Admin", "migration033.admin@example.test", "active",
		userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&adminUserID); err != nil {
		t.Fatalf("seeding bootstrap admin user on pre-033 schema: %v", err)
	}
	query = d.RewritePlaceholders(`INSERT INTO identity_bootstrap (id, completed_by_user_id, completed_at) VALUES (?, ?, ?)`)
	if _, err := writer.ExecContext(ctx, query,
		1, adminUserID, userContentContractBookTimestampMillis,
	); err != nil {
		t.Fatalf("seeding completed identity_bootstrap on pre-033 schema: %v", err)
	}
	return adminUserID
}

// migrateUpTo033NoBootstrap applies every SQLite migration strictly before 033
// without seeding a bootstrap row.
func migrateUpTo033NoBootstrap(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect) {
	t.Helper()
	if d.Name() != dialect.NameSQLite {
		t.Fatalf("migrateUpTo033NoBootstrap replays the SQLite migration stream; got dialect %q", d.Name())
	}

	if err := createMigrationsTableWithDialect(ctx, writer, d); err != nil {
		t.Fatalf("createMigrationsTableWithDialect returned error: %v", err)
	}
	names, err := migrationNames(migrationFS, "migrations")
	if err != nil {
		t.Fatalf("migrationNames(sqlite) returned error: %v", err)
	}
	ran := false
	for _, name := range names {
		if name >= migration033Name {
			break
		}
		ran = true
		if err := runMigrationWithDialect(ctx, writer, d, "migrations", name); err != nil {
			t.Fatalf("running migration %q returned error: %v", name, err)
		}
	}
	if !ran {
		t.Fatalf("no migrations ran before %q; replay range is empty", migration033Name)
	}
}

func seedNotification(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect, title string, isRead, createdAt int64) int64 {
	t.Helper()
	var id int64
	query := d.RewritePlaceholders(`
		INSERT INTO notifications (type, title, category, is_read, created_at)
		 VALUES (?, ?, ?, ?, ?) RETURNING id`)
	if err := writer.QueryRowContext(ctx,
		query,
		"info", title, "book_saved", isRead, createdAt,
	).Scan(&id); err != nil {
		t.Fatalf("seeding notification %q: %v", title, err)
	}
	return id
}

func seedBookForMigration033(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect) int64 {
	t.Helper()
	var id int64
	query := d.RewritePlaceholders(
		`INSERT INTO books (title, created_at, updated_at) VALUES (?, ?, ?) RETURNING id`)
	if err := writer.QueryRowContext(ctx,
		query,
		"Migration 033 Book", userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&id); err != nil {
		t.Fatalf("seeding book for migration 033: %v", err)
	}
	return id
}

func seedRecommendation(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect, bookID int64, title string, dismissed, generatedAt int64) int64 {
	t.Helper()
	var id int64
	query := d.RewritePlaceholders(`
		INSERT INTO recommendations (book_id, title, confidence, source, generated_at, dismissed)
		 VALUES (?, ?, ?, ?, ?, ?) RETURNING id`)
	if err := writer.QueryRowContext(ctx,
		query,
		bookID, title, 0.5, "llm", generatedAt, dismissed,
	).Scan(&id); err != nil {
		t.Fatalf("seeding recommendation %q: %v", title, err)
	}
	return id
}

func assertReadStateRow(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect, notificationID, wantUserID, wantReadAt int64) {
	t.Helper()
	var userID, readAt int64
	query := d.RewritePlaceholders("SELECT user_id, read_at FROM notification_read_state WHERE notification_id = ?")
	err := writer.QueryRowContext(ctx,
		query,
		notificationID).Scan(&userID, &readAt)
	if err != nil {
		t.Fatalf("reading notification_read_state for notification %d: %v", notificationID, err)
	}
	if userID != wantUserID {
		t.Fatalf("notification_read_state.user_id = %d, want %d", userID, wantUserID)
	}
	if readAt != wantReadAt {
		t.Fatalf("notification_read_state.read_at = %d, want %d (backfill must use parent created_at)", readAt, wantReadAt)
	}
}

func assertNoReadStateRow(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect, notificationID int64) {
	t.Helper()
	var count int
	query := d.RewritePlaceholders("SELECT COUNT(*) FROM notification_read_state WHERE notification_id = ?")
	if err := writer.QueryRowContext(ctx,
		query,
		notificationID).Scan(&count); err != nil {
		t.Fatalf("counting notification_read_state for notification %d: %v", notificationID, err)
	}
	if count != 0 {
		t.Fatalf("notification_read_state has %d rows for notification %d, want 0 (unflagged/deferred row must not be backfilled)", count, notificationID)
	}
}

func assertDismissalRow(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect, recommendationID, wantUserID, wantDismissedAt int64) {
	t.Helper()
	var userID, dismissedAt int64
	query := d.RewritePlaceholders("SELECT user_id, dismissed_at FROM recommendation_dismissals WHERE recommendation_id = ?")
	err := writer.QueryRowContext(ctx,
		query,
		recommendationID).Scan(&userID, &dismissedAt)
	if err != nil {
		t.Fatalf("reading recommendation_dismissals for recommendation %d: %v", recommendationID, err)
	}
	if userID != wantUserID {
		t.Fatalf("recommendation_dismissals.user_id = %d, want %d", userID, wantUserID)
	}
	if dismissedAt != wantDismissedAt {
		t.Fatalf("recommendation_dismissals.dismissed_at = %d, want %d (backfill must use parent generated_at)", dismissedAt, wantDismissedAt)
	}
}

func assertNoDismissalRow(t *testing.T, ctx context.Context, writer *sql.DB, d dialect.Dialect, recommendationID int64) {
	t.Helper()
	var count int
	query := d.RewritePlaceholders("SELECT COUNT(*) FROM recommendation_dismissals WHERE recommendation_id = ?")
	if err := writer.QueryRowContext(ctx,
		query,
		recommendationID).Scan(&count); err != nil {
		t.Fatalf("counting recommendation_dismissals for recommendation %d: %v", recommendationID, err)
	}
	if count != 0 {
		t.Fatalf("recommendation_dismissals has %d rows for recommendation %d, want 0 (unflagged/deferred row must not be backfilled)", count, recommendationID)
	}
}

// tableExists reports whether the SQLite database has a table of the given name.
func tableExists(t *testing.T, ctx context.Context, writer *sql.DB, table string) bool {
	t.Helper()
	var count int
	if err := writer.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?",
		table).Scan(&count); err != nil {
		t.Fatalf("checking table %q exists: %v", table, err)
	}
	return count > 0
}

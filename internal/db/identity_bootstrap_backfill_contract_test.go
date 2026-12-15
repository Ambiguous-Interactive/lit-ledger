package db

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	identityBootstrapBackfillContractSlug                = "identity_bootstrap_backfill"
	identityBootstrapBackfillContractBookTitle           = "Contract Bootstrap Backfill Book"
	identityBootstrapBackfillContractContactName         = "Contract Bootstrap Backfill Contact"
	identityBootstrapBackfillContractEmail               = "contract.bootstrap.backfill@example.test"
	identityBootstrapBackfillContractReviewText          = "orphan review awaiting backfill"
	identityBootstrapBackfillContractEndpoint            = "https://contract.bootstrap.backfill/push-endpoint"
	identityBootstrapBackfillContractDeviceToken         = "contract.bootstrap.backfill.device-token"
	identityBootstrapBackfillContractNotificationTitle   = "Contract Bootstrap Backfill Read Notification"
	identityBootstrapBackfillContractNotificationCreated = int64(1_700_000_000_777)
	identityBootstrapBackfillContractRecGeneratedAt      = int64(1_700_000_000_888)
)

// identityBootstrapBackfillContractDeviceTables are the push/device tables
// migrations 031/033 make user-owned and BootstrapFirstAdmin backfills (keyed
// off the contract endpoint / token rather than book_id).
type identityBootstrapBackfillKeyedTable struct {
	table  string
	column string
	value  string
}

var identityBootstrapBackfillKeyedTables = []identityBootstrapBackfillKeyedTable{
	{table: "push_subscriptions", column: "endpoint", value: identityBootstrapBackfillContractEndpoint},
	{table: "device_registrations", column: "device_token", value: identityBootstrapBackfillContractDeviceToken},
}

// TestIdentityBootstrapBackfillContract pins the Phase 5 backfill that
// BootstrapFirstAdmin runs: on a fresh DB, the three reading-data tables can
// hold orphan (user_id NULL) rows copied forward by migrations 030 (SQLite) /
// 032 (Postgres). When the first admin is created, every orphan row must be
// stamped with that admin's user id inside the same transaction.
//
// The contract runs on both SQLite (locally) and the CI-provisioned Postgres
// service via the shared repository contract harness, each on an isolated
// fresh database so BootstrapFirstAdmin (which writes the identity_bootstrap
// singleton) can run exactly once.
func TestIdentityBootstrapBackfillContract(t *testing.T) {
	runRepositoryContract(t, identityBootstrapBackfillContractSlug, func(t *testing.T, database *DB) {
		cleanIdentityBootstrapBackfillContractTables(t, database)
		t.Cleanup(func() {
			cleanIdentityBootstrapBackfillContractTables(t, database)
		})
		runIdentityBootstrapBackfillContract(t, database)
	})
}

// cleanIdentityBootstrapBackfillContractTables wipes the rows this contract
// seeds, in FK order: the orphan-then-backfilled content rows, then the book,
// then the bootstrap identity rows (singleton → session → instance admin →
// user). Mirrors the cleanup convention used by the other user_content slices.
func cleanIdentityBootstrapBackfillContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, identityBootstrapBackfillContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: "DELETE FROM user_ratings WHERE book_id IN (SELECT id FROM books WHERE title = ?)",
			args:  []any{identityBootstrapBackfillContractBookTitle},
		},
		{
			query: "DELETE FROM user_reviews WHERE book_id IN (SELECT id FROM books WHERE title = ?)",
			args:  []any{identityBootstrapBackfillContractBookTitle},
		},
		{
			query: "DELETE FROM reading_status WHERE book_id IN (SELECT id FROM books WHERE title = ?)",
			args:  []any{identityBootstrapBackfillContractBookTitle},
		},
		{
			query: "DELETE FROM personal_recommendations WHERE book_id IN (SELECT id FROM books WHERE title = ?)",
			args:  []any{identityBootstrapBackfillContractBookTitle},
		},
		{
			query: "DELETE FROM notification_read_state WHERE notification_id IN (SELECT id FROM notifications WHERE title = ?)",
			args:  []any{identityBootstrapBackfillContractNotificationTitle},
		},
		{
			query: "DELETE FROM notifications WHERE title = ?",
			args:  []any{identityBootstrapBackfillContractNotificationTitle},
		},
		{
			query: "DELETE FROM recommendation_dismissals WHERE recommendation_id IN (SELECT id FROM recommendations WHERE book_id IN (SELECT id FROM books WHERE title = ?))",
			args:  []any{identityBootstrapBackfillContractBookTitle},
		},
		{
			query: "DELETE FROM recommendations WHERE book_id IN (SELECT id FROM books WHERE title = ?)",
			args:  []any{identityBootstrapBackfillContractBookTitle},
		},
		{
			query: "DELETE FROM books WHERE title = ?",
			args:  []any{identityBootstrapBackfillContractBookTitle},
		},
		{
			query: "DELETE FROM contacts WHERE name = ?",
			args:  []any{identityBootstrapBackfillContractContactName},
		},
		{
			query: "DELETE FROM push_subscriptions WHERE endpoint = ?",
			args:  []any{identityBootstrapBackfillContractEndpoint},
		},
		{
			query: "DELETE FROM device_registrations WHERE device_token = ?",
			args:  []any{identityBootstrapBackfillContractDeviceToken},
		},
		{
			query: "DELETE FROM identity_bootstrap WHERE completed_by_user_id IN (SELECT id FROM users WHERE email = ?)",
			args:  []any{identityBootstrapBackfillContractEmail},
		},
		{
			query: "DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE email = ?)",
			args:  []any{identityBootstrapBackfillContractEmail},
		},
		{
			query: "DELETE FROM instance_admins WHERE user_id IN (SELECT id FROM users WHERE email = ?)",
			args:  []any{identityBootstrapBackfillContractEmail},
		},
		{
			query: "DELETE FROM users WHERE email = ?",
			args:  []any{identityBootstrapBackfillContractEmail},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning identity bootstrap backfill contract tables with %q: %v", query, err)
		}
	}
}

func runIdentityBootstrapBackfillContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	bootstrapRepo := NewIdentityBootstrapRepository(database)

	// --- Seed a book + one orphan (user_id NULL) row in each reading-data
	// table, exactly as migrations 030/032 leave pre-existing single-user
	// content before any account exists. ---
	bookID := createUserContentContractBook(t, database, identityBootstrapBackfillContractBookTitle)

	insertOrphan(t, database,
		"INSERT INTO user_ratings (book_id, user_id, rating, created_at, updated_at) VALUES (?, NULL, ?, ?, ?)",
		bookID, 4, userContentContractBookTimestampMillis, userContentContractBookTimestampMillis)
	insertOrphan(t, database,
		"INSERT INTO user_reviews (book_id, user_id, review_text, contains_spoilers, created_at, updated_at) VALUES (?, NULL, ?, ?, ?, ?)",
		bookID, identityBootstrapBackfillContractReviewText, 0, userContentContractBookTimestampMillis, userContentContractBookTimestampMillis)
	insertOrphan(t, database,
		"INSERT INTO reading_status (book_id, user_id, status, started_at, finished_at, updated_at) VALUES (?, NULL, ?, NULL, NULL, ?)",
		bookID, "want_to_read", userContentContractBookTimestampMillis)

	// Phase 5 (migration 036): seed a contact + one orphan (user_id NULL)
	// personal_recommendations row, exactly as migration 036 leaves
	// pre-existing single-user content before any account exists.
	contactID := insertBootstrapBackfillContact(t, database)
	insertOrphan(t, database,
		"INSERT INTO personal_recommendations (book_id, contact_id, user_id, note, created_at) VALUES (?, ?, NULL, ?, ?)",
		bookID, contactID, "orphan recommendation awaiting backfill", userContentContractBookTimestampMillis)

	// Phase 5 (migrations 031/033): also seed orphan push/device rows, exactly as
	// those additive migrations leave pre-existing single-user device data before
	// any account exists.
	insertOrphan(t, database,
		"INSERT INTO push_subscriptions (endpoint, key_p256dh, key_auth, user_agent, user_id, created_at) VALUES (?, ?, ?, ?, NULL, ?)",
		identityBootstrapBackfillContractEndpoint, "orphan-p256dh", "orphan-auth", "Orphan/1.0", userContentContractBookTimestampMillis)
	insertOrphan(t, database,
		"INSERT INTO device_registrations (device_token, platform, device_name, sns_endpoint_arn, user_id, created_at, updated_at) VALUES (?, ?, ?, ?, NULL, ?, ?)",
		identityBootstrapBackfillContractDeviceToken, "android", "Orphan Phone", "arn:aws:sns:us-east-1:000000000000:endpoint/GCM/orphan", userContentContractBookTimestampMillis, userContentContractBookTimestampMillis)

	// Phase 5 (migrations 033/035): seed a globally-flagged notification
	// (is_read=1) and recommendation (dismissed=1). Their per-user read/dismiss
	// state lives in join tables; before bootstrap there is no admin to own it,
	// so the join tables stay empty and the flags are carried only by the global
	// columns. BootstrapFirstAdmin must materialize the join rows for the new
	// admin.
	notificationID := insertReadNotificationOrphan(t, database)
	recommendationID := insertDismissedRecommendationOrphan(t, database, bookID)

	// Sanity: no join rows exist before bootstrap (non-vacuous post-check).
	if got := readStateCount(t, database, notificationID); got != 0 {
		t.Fatalf("notification_read_state has %d rows for notification %d before bootstrap, want 0", got, notificationID)
	}
	if got := dismissalCount(t, database, recommendationID); got != 0 {
		t.Fatalf("recommendation_dismissals has %d rows for recommendation %d before bootstrap, want 0", got, recommendationID)
	}

	// Sanity: each row is genuinely orphaned (user_id IS NULL) before bootstrap
	// so the post-bootstrap assertion is non-vacuous.
	for _, table := range []string{"user_ratings", "user_reviews", "reading_status", "personal_recommendations"} {
		if got := orphanRowUserID(t, database, table, bookID); got.Valid {
			t.Fatalf("%s row for book %d has user_id=%d before bootstrap, want NULL", table, bookID, got.Int64)
		}
	}
	for _, keyed := range identityBootstrapBackfillKeyedTables {
		if got := keyedRowUserID(t, database, keyed); got.Valid {
			t.Fatalf("%s row keyed by %s=%q has user_id=%d before bootstrap, want NULL", keyed.table, keyed.column, keyed.value, got.Int64)
		}
	}

	// --- Run BootstrapFirstAdmin and capture the new admin's user id. ---
	tokenHash, err := models.HashSessionToken("contract-bootstrap-backfill-session-token")
	if err != nil {
		t.Fatalf("HashSessionToken returned error: %v", err)
	}
	bootstrapUser := &models.User{
		DisplayName: "Contract Bootstrap Backfill Admin",
		Email:       identityBootstrapBackfillContractEmail,
	}
	bootstrapSession := &models.Session{
		TokenHash: tokenHash,
		ExpiresAt: models.FromUnixMilli(1_800_000_400_000),
		UserAgent: "identity-bootstrap-backfill-contract",
		IPAddress: "127.0.0.1",
	}
	admin, err := bootstrapRepo.BootstrapFirstAdmin(ctx, bootstrapUser, bootstrapSession)
	if err != nil {
		t.Fatalf("BootstrapFirstAdmin returned error: %v", err)
	}
	if bootstrapUser.ID <= 0 {
		t.Fatalf("BootstrapFirstAdmin did not populate bootstrap user id: %+v", bootstrapUser)
	}
	if admin.UserID != bootstrapUser.ID {
		t.Fatalf("bootstrap admin user id = %d, want %d", admin.UserID, bootstrapUser.ID)
	}

	// --- Every previously-orphan row must now be owned by the admin. ---
	for _, table := range []string{"user_ratings", "user_reviews", "reading_status", "personal_recommendations"} {
		got := orphanRowUserID(t, database, table, bookID)
		if !got.Valid {
			t.Fatalf("%s row for book %d still has NULL user_id after bootstrap; backfill did not run", table, bookID)
		}
		if got.Int64 != bootstrapUser.ID {
			t.Fatalf("%s row for book %d user_id = %d after bootstrap, want admin user id %d", table, bookID, got.Int64, bootstrapUser.ID)
		}
	}
	for _, keyed := range identityBootstrapBackfillKeyedTables {
		got := keyedRowUserID(t, database, keyed)
		if !got.Valid {
			t.Fatalf("%s row keyed by %s=%q still has NULL user_id after bootstrap; backfill did not run", keyed.table, keyed.column, keyed.value)
		}
		if got.Int64 != bootstrapUser.ID {
			t.Fatalf("%s row keyed by %s=%q user_id = %d after bootstrap, want admin user id %d", keyed.table, keyed.column, keyed.value, got.Int64, bootstrapUser.ID)
		}
	}

	// --- The per-user read/dismiss join rows must now exist for the admin,
	// stamped from the parent timestamps. ---
	gotRSUser, gotRSReadAt := readStateRow(t, database, notificationID)
	if gotRSUser != bootstrapUser.ID {
		t.Fatalf("notification_read_state.user_id = %d after bootstrap, want admin user id %d", gotRSUser, bootstrapUser.ID)
	}
	if gotRSReadAt != identityBootstrapBackfillContractNotificationCreated {
		t.Fatalf("notification_read_state.read_at = %d after bootstrap, want parent created_at %d", gotRSReadAt, identityBootstrapBackfillContractNotificationCreated)
	}
	gotDUser, gotDDismissedAt := dismissalRow(t, database, recommendationID)
	if gotDUser != bootstrapUser.ID {
		t.Fatalf("recommendation_dismissals.user_id = %d after bootstrap, want admin user id %d", gotDUser, bootstrapUser.ID)
	}
	if gotDDismissedAt != identityBootstrapBackfillContractRecGeneratedAt {
		t.Fatalf("recommendation_dismissals.dismissed_at = %d after bootstrap, want parent generated_at %d", gotDDismissedAt, identityBootstrapBackfillContractRecGeneratedAt)
	}
}

// insertReadNotificationOrphan seeds a global is_read=1 notification (with no
// per-user read-state row) modelling pre-bootstrap single-user read state.
func insertReadNotificationOrphan(t *testing.T, database *DB) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO notifications (type, title, category, is_read, created_at)
		VALUES (?, ?, ?, ?, ?) RETURNING id`)
	var id int64
	//#nosec G701 -- test-owned SQL through the dialect placeholder rewriter; fields bound as parameters
	if err := database.Writer().QueryRowContext(context.Background(), query,
		"info", identityBootstrapBackfillContractNotificationTitle, "book_saved", 1,
		identityBootstrapBackfillContractNotificationCreated,
	).Scan(&id); err != nil {
		t.Fatalf("seeding read notification orphan: %v", err)
	}
	return id
}

// insertDismissedRecommendationOrphan seeds a global dismissed=1 recommendation
// (with no per-user dismissal row) modelling pre-bootstrap single-user dismiss
// state.
func insertDismissedRecommendationOrphan(t *testing.T, database *DB, bookID int64) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO recommendations (book_id, title, confidence, source, generated_at, dismissed)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING id`)
	var id int64
	//#nosec G701 -- test-owned SQL through the dialect placeholder rewriter; fields bound as parameters
	if err := database.Writer().QueryRowContext(context.Background(), query,
		bookID, "Contract Bootstrap Backfill Dismissed Rec", 0.5, "llm",
		identityBootstrapBackfillContractRecGeneratedAt, 1,
	).Scan(&id); err != nil {
		t.Fatalf("seeding dismissed recommendation orphan: %v", err)
	}
	return id
}

func readStateCount(t *testing.T, database *DB, notificationID int64) int {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT COUNT(*) FROM notification_read_state WHERE notification_id = ?")
	var count int
	//#nosec G701 -- test-owned SQL through the dialect placeholder rewriter; id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, notificationID).Scan(&count); err != nil {
		t.Fatalf("counting notification_read_state for notification %d: %v", notificationID, err)
	}
	return count
}

func dismissalCount(t *testing.T, database *DB, recommendationID int64) int {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT COUNT(*) FROM recommendation_dismissals WHERE recommendation_id = ?")
	var count int
	//#nosec G701 -- test-owned SQL through the dialect placeholder rewriter; id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, recommendationID).Scan(&count); err != nil {
		t.Fatalf("counting recommendation_dismissals for recommendation %d: %v", recommendationID, err)
	}
	return count
}

func readStateRow(t *testing.T, database *DB, notificationID int64) (int64, int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT user_id, read_at FROM notification_read_state WHERE notification_id = ?")
	var userID, readAt int64
	//#nosec G701 -- test-owned SQL through the dialect placeholder rewriter; id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, notificationID).Scan(&userID, &readAt); err != nil {
		t.Fatalf("reading notification_read_state for notification %d: %v", notificationID, err)
	}
	return userID, readAt
}

func dismissalRow(t *testing.T, database *DB, recommendationID int64) (int64, int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT user_id, dismissed_at FROM recommendation_dismissals WHERE recommendation_id = ?")
	var userID, dismissedAt int64
	//#nosec G701 -- test-owned SQL through the dialect placeholder rewriter; id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, recommendationID).Scan(&userID, &dismissedAt); err != nil {
		t.Fatalf("reading recommendation_dismissals for recommendation %d: %v", recommendationID, err)
	}
	return userID, dismissedAt
}

// keyedRowUserID reads back the (nullable) user_id for the given push/device
// table's row keyed on an identifying column (endpoint / device_token) via a raw
// probe so the test can distinguish a genuine SQL NULL (pre-backfill) from a
// stamped owner id (post-backfill). The table and column names come from a fixed
// test-local allow-list, never caller input.
func keyedRowUserID(t *testing.T, database *DB, keyed identityBootstrapBackfillKeyedTable) sql.NullInt64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT user_id FROM " + keyed.table + " WHERE " + keyed.column + " = ?")
	var userID sql.NullInt64
	//#nosec G701 -- table and column names are fixed test-local constants from a closed allow-list; the identifying value is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, keyed.value).Scan(&userID); err != nil {
		t.Fatalf("reading %s.user_id keyed by %s=%q: %v", keyed.table, keyed.column, keyed.value, err)
	}
	return userID
}

// insertBootstrapBackfillContact seeds the contact that the orphan
// personal_recommendations row references, and returns its id. Contacts are
// global (not user-scoped), so this is a plain insert.
func insertBootstrapBackfillContact(t *testing.T, database *DB) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		`INSERT INTO contacts (name, created_at) VALUES (?, ?) RETURNING id`)
	var id int64
	//#nosec G701 -- test-owned SQL through the dialect placeholder rewriter; fields bound as parameters
	if err := database.Writer().QueryRowContext(context.Background(), query,
		identityBootstrapBackfillContractContactName, userContentContractBookTimestampMillis,
	).Scan(&id); err != nil {
		t.Fatalf("seeding bootstrap backfill contact: %v", err)
	}
	return id
}

// insertOrphan runs a test-owned INSERT (routed through the dialect placeholder
// rewriter) that seeds a single user_id-NULL row, modelling the orphan content
// migrations 030/032 leave behind before any account exists.
func insertOrphan(t *testing.T, database *DB, query string, args ...any) {
	t.Helper()

	rewritten := database.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; row fields are still bound as parameters
	if _, err := database.Writer().ExecContext(context.Background(), rewritten, args...); err != nil {
		t.Fatalf("seeding orphan row with %q: %v", rewritten, err)
	}
}

// orphanRowUserID reads back the (nullable) user_id for the given table's row
// keyed on book_id via a raw probe so the test can distinguish a genuine SQL
// NULL (pre-backfill) from a stamped owner id (post-backfill). The table name
// comes from a fixed test-local allow-list, never caller input.
func orphanRowUserID(t *testing.T, database *DB, table string, bookID int64) sql.NullInt64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT user_id FROM " + table + " WHERE book_id = ?")
	var userID sql.NullInt64
	//#nosec G701 -- table name is a fixed test-local constant from a closed allow-list; book id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, bookID).Scan(&userID); err != nil {
		t.Fatalf("reading %s.user_id for book %d: %v", table, bookID, err)
	}
	return userID
}

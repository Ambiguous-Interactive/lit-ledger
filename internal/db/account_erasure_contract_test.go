package db

import (
	"context"
	"database/sql"
	"strconv"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/google/uuid"
)

const (
	accountErasureContractSlug        = "account_erasure"
	accountErasureContractEmailPrefix = "contract.account-erasure."
)

// erasureContractTables is the per-user child-table erase surface the contract
// asserts on. It MUST stay in lockstep with the production
// purgeAccountChildTables list — the test cross-checks the two sets so a table
// added to one but not the other fails fast (a missed table is a PII leak).
var erasureContractTables = []string{
	"user_ratings",
	"user_reviews",
	"reading_status",
	"reading_progress",
	"push_subscriptions",
	"device_registrations",
	"opds_credentials",
	"koreader_positions",
	"koreader_receipts",
	"notification_read_state",
	"recommendation_dismissals",
	"user_preferences",
	"notification_hidden_state",
	"personal_recommendations",
	"library_memberships",
	"external_identities",
	"sessions",
	"instance_admins",
}

// TestPurgeAndTombstoneAccountContract exercises the GDPR right-to-erasure
// hard-delete (anonymize-tombstone) repository method against both SQLite
// (locally) and the CI-provisioned Postgres service via the shared repository
// contract harness. It proves: full per-user content erasure with cross-user
// safety, the tombstone shape, the last-active-admin guard with atomic
// rollback, the disabled-user-not-blocked carve-out, idempotency, and the
// positive-user-id guard.
func TestPurgeAndTombstoneAccountContract(t *testing.T) {
	runRepositoryContract(t, accountErasureContractSlug, func(t *testing.T, database *DB) {
		runErasureChildTableSetMatchesProduction(t)
		runPurgeErasesAllContentWithCrossUserSafety(t, database)
		runPurgeLastActiveAdminGuard(t, database)
		runPurgeDisabledUserNotBlocked(t, database)
		runPurgeIdempotent(t, database)
		runPurgeUserIDGuard(t, database)
	})
}

// runErasureChildTableSetMatchesProduction fails if the production erase list
// and the test's expected list ever diverge: the contract's completeness
// guarantee is only meaningful if the two sets are identical.
func runErasureChildTableSetMatchesProduction(t *testing.T) {
	t.Helper()

	prod := map[string]struct{}{}
	for _, table := range purgeAccountChildTables {
		prod[table] = struct{}{}
	}
	expected := map[string]struct{}{}
	for _, table := range erasureContractTables {
		expected[table] = struct{}{}
	}
	if len(prod) != len(purgeAccountChildTables) {
		t.Fatalf("purgeAccountChildTables contains duplicates: %v", purgeAccountChildTables)
	}
	for table := range prod {
		if _, ok := expected[table]; !ok {
			t.Fatalf("production purgeAccountChildTables includes %q with no matching contract assertion; add it to erasureContractTables and seed it", table)
		}
	}
	for table := range expected {
		if _, ok := prod[table]; !ok {
			t.Fatalf("contract expects %q to be erased but it is missing from production purgeAccountChildTables", table)
		}
	}
}

func runPurgeErasesAllContentWithCrossUserSafety(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)

	// Two users, each seeded with a row in EVERY erase-list table.
	victim := createErasureContractUser(t, database, "victim", models.UserStatusActive)
	bystander := createErasureContractUser(t, database, "bystander", models.UserStatusActive)
	// A second active admin so the victim (also an admin below) is never the
	// sole active admin and is allowed to be erased.
	keepAdmin := createErasureContractUser(t, database, "keep-admin", models.UserStatusActive)
	seedErasureContractAdmin(t, database, keepAdmin)

	seedAllErasureContractTables(t, database, victim)
	seedAllErasureContractTables(t, database, bystander)

	// Seed an invitation created by AND redeemed by the victim — these
	// ON DELETE SET NULL references must survive untouched (they now point at
	// the PII-free tombstone).
	invitationID := seedErasureContractInvitation(t, database, victim)

	// Residual-PII coverage for invitations.target_email:
	//   - A REDEEMED targeted invitation whose target_email IS the victim's own
	//     email (the victim accepted a targeted invite). This is the redeemer's
	//     own PII and MUST be nulled by erasure.
	//   - A REDEEMED targeted invitation belonging to the BYSTANDER. It must
	//     survive untouched (cross-user isolation).
	//   - A PENDING (un-redeemed) targeted invitation the VICTIM CREATED for
	//     SOMEONE ELSE. Its target_email is a third party's PII the victim
	//     merely addressed; it must NOT be over-erased (nulling it would also
	//     widen a targeted invite into an open one — a security regression).
	victimRedeemedInviteID := seedErasureContractRedeemedTargetedInvitation(
		t, database, "victim-redeemed", erasureContractEmail("victim"), victim)
	bystanderRedeemedInviteID := seedErasureContractRedeemedTargetedInvitation(
		t, database, "bystander-redeemed", erasureContractEmail("bystander"), bystander)
	const victimCreatedPendingTarget = "contract.account-erasure.invitee@example.test"
	victimCreatedPendingInviteID := seedErasureContractPendingTargetedInvitation(
		t, database, "victim-created-pending", victimCreatedPendingTarget, victim)
	// CHECK-violation coverage: a REDEEMED targeted invitation whose target_email
	// IS the victim's own email but whose label IS NULL. The invitations
	// CHECK(target_email IS NOT NULL OR label IS NOT NULL) means a plain
	// "SET target_email = NULL" would violate the CHECK, error the UPDATE, and
	// roll back the whole erasure. The COALESCE-label fix must instead null
	// target_email AND inject the neutral placeholder label so erasure succeeds.
	// A regression to the non-COALESCE UPDATE would fail this user's erasure.
	victimRedeemedNoLabelInviteID := seedErasureContractRedeemedTargetedInvitationNoLabel(
		t, database, "victim-redeemed-no-label", erasureContractEmail("victim"), victim)

	// Sanity: every table has rows for both users before erasure.
	for _, table := range erasureContractTables {
		if got := countErasureRows(t, database, table, victim); got == 0 {
			t.Fatalf("precondition: victim has no %s rows to erase", table)
		}
		if got := countErasureRows(t, database, table, bystander); got == 0 {
			t.Fatalf("precondition: bystander has no %s rows", table)
		}
	}

	result, err := userRepo.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, victim, models.FromUnixMilli(1_800_000_000_000))
	if err != nil {
		t.Fatalf("PurgeAndTombstoneAccountGuardingLastActiveAdmin(victim) returned error: %v", err)
	}
	if !result.Erased || result.AlreadyDeleted || result.LastActiveAdminBlocked {
		t.Fatalf("victim result = %+v, want {Erased:true}", result)
	}

	// The users row SURVIVES as a tombstone with the expected shape.
	assertErasureTombstone(t, database, victim)

	// Every erase-list table has ZERO rows for the victim, and the bystander's
	// rows in every table SURVIVE (cross-user isolation).
	for _, table := range erasureContractTables {
		if got := countErasureRows(t, database, table, victim); got != 0 {
			t.Fatalf("after erasure, %s still has %d rows for victim, want 0 (PII leak)", table, got)
		}
		if got := countErasureRows(t, database, table, bystander); got == 0 {
			t.Fatalf("after erasure, bystander's %s rows were destroyed (cross-user leak)", table)
		}
	}

	// The invitation's created_by/redeemed_by references are untouched: the row
	// still exists and still points at the (now tombstoned) victim id.
	assertErasureInvitationUntouched(t, database, invitationID, victim)

	// Residual-PII assertions for invitations.target_email:
	//   - The victim's REDEEMED invitation had its target_email (the victim's
	//     own email) nulled.
	assertInvitationTargetEmailNull(t, database, victimRedeemedInviteID)
	//   - The bystander's REDEEMED invitation target_email is UNCHANGED.
	assertInvitationTargetEmail(t, database, bystanderRedeemedInviteID, erasureContractEmail("bystander"))
	//   - The victim-CREATED PENDING invitation (targeting a third party) keeps
	//     its target_email: we never over-erase created-for-others PII, and we
	//     never widen a pending targeted invite into an open one.
	assertInvitationTargetEmail(t, database, victimCreatedPendingInviteID, victimCreatedPendingTarget)
	//   - The victim's REDEEMED, label-NULL invitation: erasure SUCCEEDED (the
	//     CHECK-violation path), its target_email is now NULL, and its previously
	//     NULL label is the neutral placeholder injected to satisfy the
	//     invitations CHECK. A plain "SET target_email = NULL" would have errored
	//     and rolled the whole erasure back.
	assertInvitationTargetEmailNull(t, database, victimRedeemedNoLabelInviteID)
	assertInvitationLabel(t, database, victimRedeemedNoLabelInviteID, erasedRecipientInvitationLabel)
}

func runPurgeLastActiveAdminGuard(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)

	soleAdmin := createErasureContractUser(t, database, "sole-admin", models.UserStatusActive)
	seedErasureContractAdmin(t, database, soleAdmin)
	disableOtherErasureContractAdmins(t, database, soleAdmin)
	// Seed a rating so we can prove the whole transaction rolled back (nothing
	// erased) when the guard blocks.
	seedErasureContractRating(t, database, soleAdmin)

	result, err := userRepo.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, soleAdmin, models.FromUnixMilli(1_800_000_000_000))
	if err != nil {
		t.Fatalf("PurgeAndTombstoneAccountGuardingLastActiveAdmin(sole admin) returned error: %v", err)
	}
	if !result.LastActiveAdminBlocked || result.Erased || result.AlreadyDeleted {
		t.Fatalf("sole admin result = %+v, want {LastActiveAdminBlocked:true}", result)
	}
	// Atomic rollback: status still active, admin grant intact, rating intact.
	assertErasureUserStatus(t, database, soleAdmin, models.UserStatusActive)
	if got := countErasureRows(t, database, "instance_admins", soleAdmin); got != 1 {
		t.Fatalf("blocked sole admin instance_admins rows = %d, want 1 (no partial erasure)", got)
	}
	if got := countErasureRows(t, database, "user_ratings", soleAdmin); got != 1 {
		t.Fatalf("blocked sole admin user_ratings rows = %d, want 1 (transaction must roll back)", got)
	}

	// With a SECOND active admin present, the (now non-sole) admin can be erased.
	secondAdmin := createErasureContractUser(t, database, "second-admin", models.UserStatusActive)
	seedErasureContractAdmin(t, database, secondAdmin)
	result, err = userRepo.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, soleAdmin, models.FromUnixMilli(1_800_000_000_000))
	if err != nil {
		t.Fatalf("PurgeAndTombstoneAccountGuardingLastActiveAdmin(non-sole admin) returned error: %v", err)
	}
	if !result.Erased {
		t.Fatalf("non-sole admin result = %+v, want {Erased:true}", result)
	}
	assertErasureTombstone(t, database, soleAdmin)
	if got := countErasureRows(t, database, "user_ratings", soleAdmin); got != 0 {
		t.Fatalf("non-sole admin user_ratings rows = %d after erasure, want 0", got)
	}
}

func runPurgeDisabledUserNotBlocked(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)

	// A DISABLED user that holds an admin grant is NOT an active admin, so even
	// when it is the only admin-row holder its erasure must NOT be blocked.
	disabledAdmin := createErasureContractUser(t, database, "disabled-admin", models.UserStatusDisabled)
	seedErasureContractAdmin(t, database, disabledAdmin)
	disableOtherErasureContractAdmins(t, database, disabledAdmin)
	seedErasureContractRating(t, database, disabledAdmin)

	result, err := userRepo.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, disabledAdmin, models.FromUnixMilli(1_800_000_000_000))
	if err != nil {
		t.Fatalf("PurgeAndTombstoneAccountGuardingLastActiveAdmin(disabled admin) returned error: %v", err)
	}
	if !result.Erased {
		t.Fatalf("disabled admin result = %+v, want {Erased:true} (a disabled user is not an active admin)", result)
	}
	assertErasureTombstone(t, database, disabledAdmin)
	if got := countErasureRows(t, database, "instance_admins", disabledAdmin); got != 0 {
		t.Fatalf("disabled admin instance_admins rows = %d after erasure, want 0", got)
	}
	if got := countErasureRows(t, database, "user_ratings", disabledAdmin); got != 0 {
		t.Fatalf("disabled admin user_ratings rows = %d after erasure, want 0", got)
	}
}

func runPurgeIdempotent(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)

	user := createErasureContractUser(t, database, "idempotent", models.UserStatusActive)
	seedErasureContractRating(t, database, user)

	first, err := userRepo.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, user, models.FromUnixMilli(1_800_000_000_000))
	if err != nil {
		t.Fatalf("first erasure returned error: %v", err)
	}
	if !first.Erased {
		t.Fatalf("first erasure result = %+v, want {Erased:true}", first)
	}
	assertErasureTombstone(t, database, user)

	second, err := userRepo.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, user, models.FromUnixMilli(1_900_000_000_000))
	if err != nil {
		t.Fatalf("second erasure returned error: %v (must be idempotent)", err)
	}
	if !second.AlreadyDeleted || second.Erased || second.LastActiveAdminBlocked {
		t.Fatalf("second erasure result = %+v, want {AlreadyDeleted:true}", second)
	}
	// The tombstone is unchanged by the no-op second call.
	assertErasureTombstone(t, database, user)
}

func runPurgeUserIDGuard(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)
	for _, bad := range []int64{0, -1} {
		if _, err := userRepo.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, bad, models.Now()); err == nil {
			t.Fatalf("PurgeAndTombstoneAccountGuardingLastActiveAdmin(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}
}

// --- assertions --------------------------------------------------------------

func assertErasureTombstone(t *testing.T, database *DB, userID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT status, display_name, email, avatar_url, avatar_asset_ref FROM users WHERE id = ?")
	var (
		status         string
		displayName    string
		email          sql.NullString
		avatarURL      sql.NullString
		avatarAssetRef sql.NullString
	)
	//#nosec G701 -- test-owned SQL through the fixed dialect rewriter; user id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, userID).
		Scan(&status, &displayName, &email, &avatarURL, &avatarAssetRef); err != nil {
		t.Fatalf("reading tombstone for user %d: %v (the users row must SURVIVE)", userID, err)
	}
	if status != models.UserStatusDeleted {
		t.Fatalf("tombstone status = %q, want %q", status, models.UserStatusDeleted)
	}
	if displayName != deletedUserDisplayName {
		t.Fatalf("tombstone display_name = %q, want %q", displayName, deletedUserDisplayName)
	}
	if email.Valid {
		t.Fatalf("tombstone email = %q, want NULL", email.String)
	}
	if avatarURL.Valid {
		t.Fatalf("tombstone avatar_url = %q, want NULL", avatarURL.String)
	}
	if avatarAssetRef.Valid {
		t.Fatalf("tombstone avatar_asset_ref = %q, want NULL", avatarAssetRef.String)
	}
}

func assertErasureUserStatus(t *testing.T, database *DB, userID int64, want string) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT status FROM users WHERE id = ?")
	var status string
	//#nosec G701 -- test-owned SQL through the fixed dialect rewriter; user id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, userID).Scan(&status); err != nil {
		t.Fatalf("reading status for user %d: %v", userID, err)
	}
	if status != want {
		t.Fatalf("user %d status = %q, want %q", userID, status, want)
	}
}

func assertErasureInvitationUntouched(t *testing.T, database *DB, invitationID, userID int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT created_by_user_id, redeemed_by_user_id FROM invitations WHERE id = ?")
	var createdBy, redeemedBy sql.NullInt64
	//#nosec G701 -- test-owned SQL through the fixed dialect rewriter; invitation id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, invitationID).
		Scan(&createdBy, &redeemedBy); err != nil {
		t.Fatalf("reading invitation %d: %v (the invitation row must survive)", invitationID, err)
	}
	if !createdBy.Valid || createdBy.Int64 != userID {
		t.Fatalf("invitation created_by_user_id = %+v, want %d (must NOT be nulled — it points at the PII-free tombstone)", createdBy, userID)
	}
	if !redeemedBy.Valid || redeemedBy.Int64 != userID {
		t.Fatalf("invitation redeemed_by_user_id = %+v, want %d (must NOT be nulled)", redeemedBy, userID)
	}
}

func readInvitationTargetEmail(t *testing.T, database *DB, invitationID int64) sql.NullString {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT target_email FROM invitations WHERE id = ?")
	var targetEmail sql.NullString
	//#nosec G701 -- test-owned SQL through the fixed dialect rewriter; invitation id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, invitationID).
		Scan(&targetEmail); err != nil {
		t.Fatalf("reading target_email for invitation %d: %v (the invitation row must survive)", invitationID, err)
	}
	return targetEmail
}

// assertInvitationTargetEmailNull proves the redeemer's own email was erased
// from a REDEEMED invitation.
func assertInvitationTargetEmailNull(t *testing.T, database *DB, invitationID int64) {
	t.Helper()
	if got := readInvitationTargetEmail(t, database, invitationID); got.Valid {
		t.Fatalf("invitation %d target_email = %q, want NULL (redeemer's own email is residual PII and must be erased)", invitationID, got.String)
	}
}

// assertInvitationTargetEmail proves an invitation's target_email survived
// erasure unchanged (cross-user isolation / no over-erasure).
func assertInvitationTargetEmail(t *testing.T, database *DB, invitationID int64, want string) {
	t.Helper()
	got := readInvitationTargetEmail(t, database, invitationID)
	if !got.Valid {
		t.Fatalf("invitation %d target_email = NULL, want %q (must NOT be erased)", invitationID, want)
	}
	if got.String != want {
		t.Fatalf("invitation %d target_email = %q, want %q (must NOT be modified)", invitationID, got.String, want)
	}
}

// assertInvitationLabel proves an invitation's label equals want (non-NULL).
// Used to verify the COALESCE-injected placeholder that keeps the invitations
// CHECK satisfied after target_email is nulled on a previously label-NULL row.
func assertInvitationLabel(t *testing.T, database *DB, invitationID int64, want string) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT label FROM invitations WHERE id = ?")
	var label sql.NullString
	//#nosec G701 -- test-owned SQL through the fixed dialect rewriter; invitation id bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, invitationID).
		Scan(&label); err != nil {
		t.Fatalf("reading label for invitation %d: %v (the invitation row must survive)", invitationID, err)
	}
	if !label.Valid {
		t.Fatalf("invitation %d label = NULL, want %q (COALESCE must inject a placeholder so the CHECK holds)", invitationID, want)
	}
	if label.String != want {
		t.Fatalf("invitation %d label = %q, want %q", invitationID, label.String, want)
	}
}

func countErasureRows(t *testing.T, database *DB, table string, userID int64) int {
	t.Helper()
	//#nosec G201,G701 -- table is a hardcoded contract constant (never input); user id bound as a parameter
	query := database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM " + table + " WHERE user_id = ?")
	var count int
	//#nosec G201,G701 -- see above
	if err := database.Reader().QueryRowContext(context.Background(), query, userID).Scan(&count); err != nil {
		t.Fatalf("counting %s rows for user %d: %v", table, userID, err)
	}
	return count
}

// --- seeding -----------------------------------------------------------------

// erasureContractEmail is the canonical email this contract assigns to a
// labeled user (and the value seeded into a redeemed invitation's target_email
// for that user). Centralizing it keeps the seeded user email and the seeded
// invitation target_email in lockstep so the residual-PII assertions are exact.
func erasureContractEmail(label string) string {
	return accountErasureContractEmailPrefix + label + "@example.test"
}

func createErasureContractUser(t *testing.T, database *DB, label, status string) int64 {
	t.Helper()
	id, err := NewUserRepository(database).Create(context.Background(), &models.User{
		DisplayName:    "Erasure Contract " + label,
		Email:          erasureContractEmail(label),
		AvatarURL:      "https://example.test/avatar/" + label + ".png",
		AvatarAssetRef: "asset-ref-" + label,
		Status:         status,
	})
	if err != nil {
		t.Fatalf("creating erasure contract user %q: %v", label, err)
	}
	return id
}

// seedAllErasureContractTables inserts at least one row owned by userID into
// every erase-list table, creating the necessary FK parents (book, contact,
// notification, recommendation) per call so two users never collide on a unique
// constraint.
func seedAllErasureContractTables(t *testing.T, database *DB, userID int64) {
	t.Helper()

	bookID := seedErasureContractBook(t, database, userID)
	contactID := seedErasureContractContact(t, database, userID)
	notificationID := seedErasureContractNotification(t, database, userID)
	recommendationID := seedErasureContractRecommendation(t, database, bookID, userID)
	libraryID := seedErasureContractLibrary(t, database, userID)
	assetID := uuid.NewString()

	now := models.Now()
	credentialHash, err := models.HashOPDSCredential("fixture-credential-" + intToStr(userID))
	if err != nil {
		t.Fatal(err)
	}
	for _, ins := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO user_ratings (book_id, user_id, rating, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{bookID, userID, 4, now, now}},
		{`INSERT INTO user_reviews (book_id, user_id, review_text, contains_spoilers, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			[]any{bookID, userID, "review text", 0, now, now}},
		{`INSERT INTO reading_status (book_id, user_id, status, updated_at) VALUES (?, ?, ?, ?)`,
			[]any{bookID, userID, "reading", now}},
		{`INSERT INTO reading_progress (book_id, user_id, percentage, device, device_id, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			[]any{bookID, userID, 0.5, "Fixture device", "fixture-device", now}},
		{`INSERT INTO push_subscriptions (endpoint, key_p256dh, key_auth, user_id, created_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{"https://push.example.test/" + accountErasureContractEmailPrefix + intToStr(userID), "p256dh", "auth", userID, now}},
		{`INSERT INTO device_registrations (device_token, platform, user_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{"device-token-" + intToStr(userID), "ios", userID, now, now}},
		{`INSERT INTO opds_credentials (id, user_id, library_id, token_hash, label, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			[]any{uuid.NewString(), userID, libraryID, credentialHash, "Fixture reader", now}},
		{`INSERT INTO koreader_documents (library_id, document, asset_id) VALUES (?, ?, ?)`,
			[]any{libraryID, "0123456789abcdef0123456789abcdef", assetID}},
		{`INSERT INTO koreader_positions (user_id, asset_id, locator, percentage, device, device_id, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			[]any{userID, assetID, "/body/p[2].1", 0.25, "Fixture device", "fixture-device", now}},
		{`INSERT INTO koreader_receipts (user_id, asset_id, update_key, payload_hash, updated_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{userID, assetID, "fixture-update", "fixture-hash", now}},
		{`INSERT INTO notification_read_state (notification_id, user_id, read_at) VALUES (?, ?, ?)`,
			[]any{notificationID, userID, now}},
		{`INSERT INTO recommendation_dismissals (recommendation_id, user_id, dismissed_at) VALUES (?, ?, ?)`,
			[]any{recommendationID, userID, now}},
		{`INSERT INTO user_preferences (user_id, notification_preferences, reading_preferences, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{userID, "{}", "{}", now, now}},
		{`INSERT INTO notification_hidden_state (notification_id, user_id, hidden_at) VALUES (?, ?, ?)`,
			[]any{notificationID, userID, now}},
		{`INSERT INTO personal_recommendations (book_id, contact_id, user_id, note, created_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{bookID, contactID, userID, "note", now}},
		{`INSERT INTO library_memberships (library_id, user_id, role, granted_by_user_id, created_at, updated_at) VALUES (?, ?, ?, NULL, ?, ?)`,
			[]any{libraryID, userID, models.InvitationRoleReader, now, now}},
		{`INSERT INTO external_identities (user_id, provider, issuer, subject, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			[]any{userID, "oidc", "https://issuer.example.test", "subject-" + intToStr(userID), now, now}},
	} {
		execErasureContract(t, database, ins.query, ins.args...)
	}

	// A session for the user (deleted via the user_id column like the rest).
	seedErasureContractSession(t, database, userID)
	// An instance-admin grant for the user (erasing the user removes its grant;
	// a co-existing keep-admin ensures the user is never the sole active admin).
	seedErasureContractAdmin(t, database, userID)
}

func seedErasureContractLibrary(t *testing.T, database *DB, salt int64) int64 {
	t.Helper()
	now := models.Now()
	return insertReturningID(t, database,
		`INSERT INTO libraries (name, created_by_user_id, created_at, updated_at) VALUES (?, ?, ?, ?) RETURNING id`,
		"Erasure Library "+intToStr(salt), salt, now, now)
}

func seedErasureContractBook(t *testing.T, database *DB, salt int64) int64 {
	t.Helper()
	now := models.Now()
	return insertReturningID(t, database,
		`INSERT INTO books (title, created_at, updated_at) VALUES (?, ?, ?) RETURNING id`,
		"Erasure Book "+intToStr(salt), now, now)
}

func seedErasureContractContact(t *testing.T, database *DB, salt int64) int64 {
	t.Helper()
	return insertReturningID(t, database,
		`INSERT INTO contacts (name, created_at) VALUES (?, ?) RETURNING id`,
		"Erasure Contact "+intToStr(salt), models.Now())
}

func seedErasureContractNotification(t *testing.T, database *DB, salt int64) int64 {
	t.Helper()
	return insertReturningID(t, database,
		`INSERT INTO notifications (type, title, category, created_at) VALUES (?, ?, ?, ?)
		 RETURNING id`,
		"info", "Erasure Notification "+intToStr(salt), "general", models.Now())
}

func seedErasureContractRecommendation(t *testing.T, database *DB, bookID, salt int64) int64 {
	t.Helper()
	return insertReturningID(t, database,
		`INSERT INTO recommendations (book_id, title, generated_at) VALUES (?, ?, ?) RETURNING id`,
		bookID, "Erasure Recommendation "+intToStr(salt), models.Now())
}

func seedErasureContractSession(t *testing.T, database *DB, userID int64) {
	t.Helper()
	tokenHash, err := models.HashSessionToken(accountErasureContractEmailPrefix + "session-" + intToStr(userID))
	if err != nil {
		t.Fatalf("HashSessionToken for user %d: %v", userID, err)
	}
	if _, err := NewSessionRepository(database).Create(context.Background(), &models.Session{
		TokenHash: tokenHash,
		UserID:    userID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating session for user %d: %v", userID, err)
	}
}

func seedErasureContractRating(t *testing.T, database *DB, userID int64) {
	t.Helper()
	bookID := seedErasureContractBook(t, database, userID)
	now := models.Now()
	execErasureContract(t, database,
		`INSERT INTO user_ratings (book_id, user_id, rating, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		bookID, userID, 5, now, now)
}

func seedErasureContractAdmin(t *testing.T, database *DB, userID int64) {
	t.Helper()
	execErasureContract(t, database,
		`INSERT INTO instance_admins (user_id, granted_by_user_id, bootstrap, granted_at) VALUES (?, NULL, 0, ?)`,
		userID, models.Now())
}

func seedErasureContractInvitation(t *testing.T, database *DB, userID int64) int64 {
	t.Helper()
	tokenHash, err := models.HashInvitationToken(accountErasureContractEmailPrefix + "invitation-" + intToStr(userID))
	if err != nil {
		t.Fatalf("HashInvitationToken for user %d: %v", userID, err)
	}
	now := models.Now()
	expires := models.FromUnixMilli(4_102_444_800_000)
	return insertReturningID(t, database,
		`INSERT INTO invitations (token_hash, role, label, created_by_user_id, redeemed_by_user_id, redeemed_at, expires_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 RETURNING id`,
		tokenHash, "reader", "erasure-invitation", userID, userID, now, expires, now, now)
}

// seedErasureContractRedeemedTargetedInvitation seeds a REDEEMED targeted
// invitation: target_email holds redeemerID's own email and redeemed_by =
// redeemerID. A label is also set so the invitations CHECK
// (target_email IS NOT NULL OR label IS NOT NULL) still holds after erasure
// nulls target_email. created_by is left NULL (an admin-issued invite); the
// erasure must key off redeemed_by, not created_by.
func seedErasureContractRedeemedTargetedInvitation(t *testing.T, database *DB, label, targetEmail string, redeemerID int64) int64 {
	t.Helper()
	tokenHash, err := models.HashInvitationToken(accountErasureContractEmailPrefix + label)
	if err != nil {
		t.Fatalf("HashInvitationToken for %q: %v", label, err)
	}
	now := models.Now()
	expires := models.FromUnixMilli(4_102_444_800_000)
	return insertReturningID(t, database,
		`INSERT INTO invitations (target_email, token_hash, role, label, created_by_user_id, redeemed_by_user_id, redeemed_at, expires_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, NULL, ?, ?, ?, ?, ?)
		 RETURNING id`,
		targetEmail, tokenHash, "reader", label, redeemerID, now, expires, now, now)
}

// seedErasureContractRedeemedTargetedInvitationNoLabel seeds a REDEEMED
// targeted invitation with target_email set to redeemerID's own email, label
// LEFT NULL, and redeemed_by = redeemerID. This is the exact CHECK-violation
// shape: the invitations CHECK(target_email IS NOT NULL OR label IS NOT NULL)
// holds at insert time only because target_email is non-NULL, so a plain
// "SET target_email = NULL" during erasure would violate the CHECK and roll the
// whole transaction back. The COALESCE-label fix must inject a placeholder label
// here so erasure succeeds. created_by is left NULL (an admin-issued invite).
func seedErasureContractRedeemedTargetedInvitationNoLabel(t *testing.T, database *DB, tokenLabel, targetEmail string, redeemerID int64) int64 {
	t.Helper()
	tokenHash, err := models.HashInvitationToken(accountErasureContractEmailPrefix + tokenLabel)
	if err != nil {
		t.Fatalf("HashInvitationToken for %q: %v", tokenLabel, err)
	}
	now := models.Now()
	expires := models.FromUnixMilli(4_102_444_800_000)
	return insertReturningID(t, database,
		`INSERT INTO invitations (target_email, token_hash, role, label, created_by_user_id, redeemed_by_user_id, redeemed_at, expires_at, created_at, updated_at)
		 VALUES (?, ?, ?, NULL, NULL, ?, ?, ?, ?, ?)
		 RETURNING id`,
		targetEmail, tokenHash, "reader", redeemerID, now, expires, now, now)
}

// seedErasureContractPendingTargetedInvitation seeds a PENDING (un-redeemed)
// targeted invitation that creatorID issued for SOMEONE ELSE (targetEmail is a
// third party's address; redeemed_by/redeemed_at are NULL). Erasure of the
// creator must NOT touch its target_email.
func seedErasureContractPendingTargetedInvitation(t *testing.T, database *DB, label, targetEmail string, creatorID int64) int64 {
	t.Helper()
	tokenHash, err := models.HashInvitationToken(accountErasureContractEmailPrefix + label)
	if err != nil {
		t.Fatalf("HashInvitationToken for %q: %v", label, err)
	}
	now := models.Now()
	expires := models.FromUnixMilli(4_102_444_800_000)
	return insertReturningID(t, database,
		`INSERT INTO invitations (target_email, token_hash, role, label, created_by_user_id, redeemed_by_user_id, redeemed_at, expires_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, NULL, NULL, ?, ?, ?)
		 RETURNING id`,
		targetEmail, tokenHash, "reader", label, creatorID, expires, now, now)
}

// disableOtherErasureContractAdmins flips every OTHER admin-row holder among
// the contract users to disabled so keepUserID is the sole ACTIVE admin.
func disableOtherErasureContractAdmins(t *testing.T, database *DB, keepUserID int64) {
	t.Helper()
	execErasureContract(t, database,
		`UPDATE users SET status = ?, updated_at = ?
		 WHERE id IN (SELECT user_id FROM instance_admins) AND id <> ?`,
		models.UserStatusDisabled, models.Now(), keepUserID)
}

// --- low-level exec helpers --------------------------------------------------

func execErasureContract(t *testing.T, database *DB, query string, args ...any) {
	t.Helper()
	rewritten := database.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- test-owned SQL through the fixed dialect rewriter; all values bound as parameters
	if _, err := database.Writer().ExecContext(context.Background(), rewritten, args...); err != nil {
		t.Fatalf("executing %q: %v", query, err)
	}
}

func insertReturningID(t *testing.T, database *DB, query string, args ...any) int64 {
	t.Helper()
	rewritten := database.Dialect().RewritePlaceholders(query)
	var id int64
	//#nosec G701 -- test-owned SQL through the fixed dialect rewriter; all values bound as parameters
	if err := database.Writer().QueryRowContext(context.Background(), rewritten, args...).Scan(&id); err != nil {
		t.Fatalf("executing %q: %v", query, err)
	}
	return id
}

func intToStr(v int64) string {
	return strconv.FormatInt(v, 10)
}

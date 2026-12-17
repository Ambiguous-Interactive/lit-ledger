package db

import (
	"context"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	adminSessionContractSlug         = "instance_admin_session"
	adminSessionContractEmailPrefix  = "contract.admin-session."
	adminSessionContractEmailPattern = adminSessionContractEmailPrefix + "%"
)

// TestDeactivateGuardAndSessionRevokeAllContract exercises the two Phase 5
// additions to identity.go — UserRepository.DeactivateGuardingLastActiveAdmin
// and SessionRepository.RevokeAllByUserID — against both SQLite (locally) and
// the CI-provisioned Postgres service via the shared repository contract
// harness.
func TestDeactivateGuardAndSessionRevokeAllContract(t *testing.T) {
	runRepositoryContract(t, adminSessionContractSlug, func(t *testing.T, database *DB) {
		cleanAdminSessionContractTables(t, database)
		t.Cleanup(func() {
			cleanAdminSessionContractTables(t, database)
		})
		runDeactivateGuardContract(t, database)
		runSessionRevokeAllContract(t, database)
		runDeactivateAndRevokeSessionsContract(t, database)
	})
}

// cleanAdminSessionContractTables wipes admin/session rows for the contract
// users, then the users — in FK order (children first).
func cleanAdminSessionContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, adminSessionContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM instance_admins
				WHERE user_id IN (SELECT id FROM users WHERE email LIKE ?)`,
			args: []any{adminSessionContractEmailPattern},
		},
		{
			query: `DELETE FROM sessions
				WHERE user_id IN (SELECT id FROM users WHERE email LIKE ?)`,
			args: []any{adminSessionContractEmailPattern},
		},
		{
			query: "DELETE FROM users WHERE email LIKE ?",
			args:  []any{adminSessionContractEmailPattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning admin/session contract table with %q: %v", query, err)
		}
	}
}

func runDeactivateGuardContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)
	now := models.Now()

	// --- userID guard: a non-positive principal must fail fast before the DB. ---
	for _, bad := range []int64{0, -1} {
		if _, err := userRepo.DeactivateGuardingLastActiveAdmin(ctx, bad, now); err == nil {
			t.Fatalf("DeactivateGuardingLastActiveAdmin(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}

	// --- Active non-admin → 1 row affected + status disabled. ---
	nonAdmin := &models.User{
		DisplayName: "Contract Deactivate NonAdmin",
		Email:       adminSessionContractEmailPrefix + "nonadmin@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, nonAdmin); err != nil {
		t.Fatalf("Create(nonAdmin) returned error: %v", err)
	}
	affected, err := userRepo.DeactivateGuardingLastActiveAdmin(ctx, nonAdmin.ID, now)
	if err != nil {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(nonAdmin) returned error: %v", err)
	}
	if affected != 1 {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(nonAdmin) affected = %d, want 1", affected)
	}
	assertContractUserStatus(t, userRepo, nonAdmin.ID, models.UserStatusDisabled)

	// --- Already-disabled user → 0 rows (status precondition fails). ---
	affected, err = userRepo.DeactivateGuardingLastActiveAdmin(ctx, nonAdmin.ID, now)
	if err != nil {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(already-disabled) returned error: %v", err)
	}
	if affected != 0 {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(already-disabled) affected = %d, want 0", affected)
	}

	// --- Active SOLE admin → 0 rows + status still active. ---
	soleAdmin := &models.User{
		DisplayName: "Contract Deactivate SoleAdmin",
		Email:       adminSessionContractEmailPrefix + "sole-admin@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, soleAdmin); err != nil {
		t.Fatalf("Create(soleAdmin) returned error: %v", err)
	}
	seedAdminSessionContractAdmin(t, database, soleAdmin.ID)
	affected, err = userRepo.DeactivateGuardingLastActiveAdmin(ctx, soleAdmin.ID, now)
	if err != nil {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(sole admin) returned error: %v", err)
	}
	if affected != 0 {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(sole admin) affected = %d, want 0 (last active admin must be refused)", affected)
	}
	assertContractUserStatus(t, userRepo, soleAdmin.ID, models.UserStatusActive)

	// --- Active admin WITH a second active admin → 1 row + status disabled. ---
	secondAdmin := &models.User{
		DisplayName: "Contract Deactivate SecondAdmin",
		Email:       adminSessionContractEmailPrefix + "second-admin@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, secondAdmin); err != nil {
		t.Fatalf("Create(secondAdmin) returned error: %v", err)
	}
	seedAdminSessionContractAdmin(t, database, secondAdmin.ID)
	// soleAdmin is now one of two active admins, so it may deactivate.
	affected, err = userRepo.DeactivateGuardingLastActiveAdmin(ctx, soleAdmin.ID, now)
	if err != nil {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(admin with a second active admin) returned error: %v", err)
	}
	if affected != 1 {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(admin with a second active admin) affected = %d, want 1", affected)
	}
	assertContractUserStatus(t, userRepo, soleAdmin.ID, models.UserStatusDisabled)
	// secondAdmin remains the last active admin and is now refused.
	assertContractUserStatus(t, userRepo, secondAdmin.ID, models.UserStatusActive)
	affected, err = userRepo.DeactivateGuardingLastActiveAdmin(ctx, secondAdmin.ID, now)
	if err != nil {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(now-sole second admin) returned error: %v", err)
	}
	if affected != 0 {
		t.Fatalf("DeactivateGuardingLastActiveAdmin(now-sole second admin) affected = %d, want 0", affected)
	}
	assertContractUserStatus(t, userRepo, secondAdmin.ID, models.UserStatusActive)
}

// assertContractUserStatus reads a user's persisted status and fails when it
// differs from want.
func assertContractUserStatus(t *testing.T, userRepo *UserRepository, userID int64, want string) {
	t.Helper()
	got, err := userRepo.GetByID(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetByID(user %d) returned error: %v", userID, err)
	}
	if got.Status != want {
		t.Fatalf("user %d status = %q, want %q", userID, got.Status, want)
	}
}

func runSessionRevokeAllContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)
	sessionRepo := NewSessionRepository(database)

	// userID guard: a non-positive principal must fail fast before the DB.
	for _, bad := range []int64{0, -1} {
		if _, err := sessionRepo.RevokeAllByUserID(ctx, bad, models.Now()); err == nil {
			t.Fatalf("RevokeAllByUserID(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}

	userA := &models.User{
		DisplayName: "Contract Session Owner A",
		Email:       adminSessionContractEmailPrefix + "session-a@example.test",
		Status:      models.UserStatusActive,
	}
	userB := &models.User{
		DisplayName: "Contract Session Owner B",
		Email:       adminSessionContractEmailPrefix + "session-b@example.test",
		Status:      models.UserStatusActive,
	}
	for _, u := range []*models.User{userA, userB} {
		if _, err := userRepo.Create(ctx, u); err != nil {
			t.Fatalf("Create(user %q) returned error: %v", u.Email, err)
		}
	}

	// userA: two active sessions + one already-revoked session. userB: one
	// active session that must stay intact.
	expiresAt := models.FromUnixMilli(1_900_000_000_000)
	revokedAt := models.FromUnixMilli(1_700_000_000_000)
	sessionA1 := seedAdminSessionContractSession(t, sessionRepo, userA.ID, "session-a-1", expiresAt, nil)
	sessionA2 := seedAdminSessionContractSession(t, sessionRepo, userA.ID, "session-a-2", expiresAt, nil)
	_ = seedAdminSessionContractSession(t, sessionRepo, userA.ID, "session-a-revoked", expiresAt, &revokedAt)
	sessionB := seedAdminSessionContractSession(t, sessionRepo, userB.ID, "session-b-1", expiresAt, nil)

	// RevokeAllByUserID revokes only userA's two non-revoked sessions.
	now := models.FromUnixMilli(1_800_000_000_000)
	count, err := sessionRepo.RevokeAllByUserID(ctx, userA.ID, now)
	if err != nil {
		t.Fatalf("RevokeAllByUserID(userA) returned error: %v", err)
	}
	if count != 2 {
		t.Fatalf("RevokeAllByUserID(userA) count = %d, want 2 (two active sessions; the already-revoked one is excluded)", count)
	}

	// Both userA active sessions are now revoked.
	for _, id := range []int64{sessionA1, sessionA2} {
		got, err := sessionRepo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID(userA session %d) returned error: %v", id, err)
		}
		if got.RevokedAt == nil {
			t.Fatalf("RevokeAllByUserID left userA session %d non-revoked", id)
		}
		if got.RevokedAt.Time.UnixMilli() != now.Time.UnixMilli() {
			t.Fatalf("userA session %d revoked_at = %d, want %d", id, got.RevokedAt.Time.UnixMilli(), now.Time.UnixMilli())
		}
	}

	// userB's session is untouched.
	gotB, err := sessionRepo.GetByID(ctx, sessionB)
	if err != nil {
		t.Fatalf("GetByID(userB session) returned error: %v", err)
	}
	if gotB.RevokedAt != nil {
		t.Fatalf("RevokeAllByUserID(userA) leaked into userB session %d: revoked_at = %+v", sessionB, gotB.RevokedAt)
	}

	// Idempotent: a second call revokes zero rows.
	count, err = sessionRepo.RevokeAllByUserID(ctx, userA.ID, now)
	if err != nil {
		t.Fatalf("RevokeAllByUserID(userA second call) returned error: %v", err)
	}
	if count != 0 {
		t.Fatalf("RevokeAllByUserID(userA second call) count = %d, want 0 (idempotent)", count)
	}

	disabledUser := &models.User{
		DisplayName: "Contract Session Disabled User",
		Email:       adminSessionContractEmailPrefix + "session-disabled@example.test",
		Status:      models.UserStatusDisabled,
	}
	if _, err := userRepo.Create(ctx, disabledUser); err != nil {
		t.Fatalf("Create(disabledUser) returned error: %v", err)
	}
	disabledSession := &models.Session{
		TokenHash: mustAdminSessionContractSessionHash(t, "session-disabled-active-guard"),
		UserID:    disabledUser.ID,
		ExpiresAt: expiresAt,
	}
	if _, err := sessionRepo.CreateForActiveUser(ctx, disabledSession); err == nil {
		t.Fatalf("CreateForActiveUser(disabledUser) returned nil error, want inactive-user refusal")
	}
	if disabledSession.ID != 0 {
		t.Fatalf("CreateForActiveUser(disabledUser) set ID = %d, want 0", disabledSession.ID)
	}

	disabledCurrent := &models.Session{
		TokenHash:         mustAdminSessionContractSessionHash(t, "session-disabled-rotate-current"),
		UserID:            disabledUser.ID,
		ExpiresAt:         expiresAt,
		AbsoluteExpiresAt: &expiresAt,
	}
	if _, err := sessionRepo.Create(ctx, disabledCurrent); err != nil {
		t.Fatalf("Create(disabled current session) returned error: %v", err)
	}
	lineageRoot := disabledCurrent.ID
	disabledSuccessor := &models.Session{
		TokenHash:         mustAdminSessionContractSessionHash(t, "session-disabled-rotate-successor"),
		UserID:            disabledUser.ID,
		ExpiresAt:         expiresAt,
		LineageID:         &lineageRoot,
		AbsoluteExpiresAt: &expiresAt,
	}
	if _, err := sessionRepo.Rotate(ctx, disabledCurrent.ID, disabledSuccessor, models.Now()); err == nil {
		t.Fatalf("Rotate(disabledUser) returned nil error, want inactive-user refusal")
	}
	disabledCurrentAfter, err := sessionRepo.GetByID(ctx, disabledCurrent.ID)
	if err != nil {
		t.Fatalf("GetByID(disabled current session) returned error: %v", err)
	}
	if disabledCurrentAfter.RevokedAt != nil {
		t.Fatalf("Rotate(disabledUser) revoked current session before refusing successor insert: %+v", disabledCurrentAfter.RevokedAt)
	}
	if disabledSuccessor.ID != 0 {
		t.Fatalf("Rotate(disabledUser) set successor ID = %d, want 0", disabledSuccessor.ID)
	}
}

func runDeactivateAndRevokeSessionsContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)
	sessionRepo := NewSessionRepository(database)

	for _, bad := range []int64{0, -1} {
		if _, err := userRepo.DeactivateAndRevokeSessionsGuardingLastActiveAdmin(ctx, bad, models.Now()); err == nil {
			t.Fatalf("DeactivateAndRevokeSessionsGuardingLastActiveAdmin(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}

	inactive := &models.User{
		DisplayName: "Contract Atomic Deactivate Inactive",
		Email:       adminSessionContractEmailPrefix + "atomic-inactive@example.test",
		Status:      models.UserStatusDisabled,
	}
	if _, err := userRepo.Create(ctx, inactive); err != nil {
		t.Fatalf("Create(inactive) returned error: %v", err)
	}
	inactiveSession := seedAdminSessionContractSession(t, sessionRepo, inactive.ID, "atomic-inactive", models.FromUnixMilli(1_900_000_000_000), nil)
	result, err := userRepo.DeactivateAndRevokeSessionsGuardingLastActiveAdmin(ctx, inactive.ID, models.FromUnixMilli(1_800_000_000_000))
	if err != nil {
		t.Fatalf("DeactivateAndRevokeSessionsGuardingLastActiveAdmin(inactive) returned error: %v", err)
	}
	if result.Deactivated {
		t.Fatalf("inactive result.Deactivated = true, want false")
	}
	if result.SessionsRevoked != 1 {
		t.Fatalf("inactive result.SessionsRevoked = %d, want 1", result.SessionsRevoked)
	}
	inactiveSessionAfter, err := sessionRepo.GetByID(ctx, inactiveSession)
	if err != nil {
		t.Fatalf("GetByID(inactive session) returned error: %v", err)
	}
	if inactiveSessionAfter.RevokedAt == nil {
		t.Fatalf("inactive user's stranded session was not revoked")
	}
	assertContractUserStatus(t, userRepo, inactive.ID, models.UserStatusDisabled)

	soleAdmin := &models.User{
		DisplayName: "Contract Atomic Deactivate Sole Admin",
		Email:       adminSessionContractEmailPrefix + "atomic-sole-admin@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, soleAdmin); err != nil {
		t.Fatalf("Create(atomic soleAdmin) returned error: %v", err)
	}
	seedAdminSessionContractAdmin(t, database, soleAdmin.ID)
	disableOtherAdminSessionContractUsers(t, database, soleAdmin.ID)
	soleAdminSession := seedAdminSessionContractSession(t, sessionRepo, soleAdmin.ID, "atomic-sole-admin", models.FromUnixMilli(1_900_000_000_000), nil)
	result, err = userRepo.DeactivateAndRevokeSessionsGuardingLastActiveAdmin(ctx, soleAdmin.ID, models.FromUnixMilli(1_800_000_000_000))
	if err != nil {
		t.Fatalf("DeactivateAndRevokeSessionsGuardingLastActiveAdmin(sole admin) returned error: %v", err)
	}
	if !result.LastActiveAdminBlocked {
		t.Fatalf("LastActiveAdminBlocked = false, want true")
	}
	assertContractUserStatus(t, userRepo, soleAdmin.ID, models.UserStatusActive)
	soleAdminSessionAfter, err := sessionRepo.GetByID(ctx, soleAdminSession)
	if err != nil {
		t.Fatalf("GetByID(sole admin session) returned error: %v", err)
	}
	if soleAdminSessionAfter.RevokedAt != nil {
		t.Fatalf("sole admin session was revoked even though last-admin guard blocked deactivation")
	}

	rollbackUser := &models.User{
		DisplayName: "Contract Atomic Deactivate Rollback",
		Email:       adminSessionContractEmailPrefix + "atomic-rollback@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, rollbackUser); err != nil {
		t.Fatalf("Create(rollbackUser) returned error: %v", err)
	}
	rollbackSession := seedAdminSessionContractSession(t, sessionRepo, rollbackUser.ID, "atomic-rollback", models.FromUnixMilli(1_900_000_000_000), nil)
	installSessionRevokeFailureTrigger(t, database)
	if _, err := userRepo.DeactivateAndRevokeSessionsGuardingLastActiveAdmin(ctx, rollbackUser.ID, models.FromUnixMilli(1_800_000_000_000)); err == nil {
		t.Fatalf("DeactivateAndRevokeSessionsGuardingLastActiveAdmin(rollbackUser) returned nil error, want forced revoke failure")
	}
	assertContractUserStatus(t, userRepo, rollbackUser.ID, models.UserStatusActive)
	rollbackSessionAfter, err := sessionRepo.GetByID(ctx, rollbackSession)
	if err != nil {
		t.Fatalf("GetByID(rollback session) returned error: %v", err)
	}
	if rollbackSessionAfter.RevokedAt != nil {
		t.Fatalf("rollback session revoked_at = %+v, want nil after transaction rollback", rollbackSessionAfter.RevokedAt)
	}
}

func disableOtherAdminSessionContractUsers(t *testing.T, database *DB, keepUserID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		UPDATE users
		SET status = ?, updated_at = ?
		WHERE email LIKE ? AND id <> ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; status, pattern, and user id are still bound as parameters
	if _, err := database.Writer().ExecContext(
		context.Background(),
		query,
		models.UserStatusDisabled,
		models.Now(),
		adminSessionContractEmailPattern,
		keepUserID,
	); err != nil {
		t.Fatalf("disabling other admin-session contract users: %v", err)
	}
}

func installSessionRevokeFailureTrigger(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	switch database.Dialect().Name() {
	case "postgres":
		stmts := []string{
			`CREATE OR REPLACE FUNCTION fail_session_revoke_contract()
			 RETURNS trigger
			 LANGUAGE plpgsql
			 AS $$
			 BEGIN
			   RAISE EXCEPTION 'forced session revoke failure';
			 END;
			 $$`,
			`CREATE TRIGGER fail_session_revoke_contract
			 BEFORE UPDATE OF revoked_at ON sessions
			 FOR EACH ROW
			 WHEN (NEW.revoked_at IS NOT NULL AND OLD.revoked_at IS NULL)
			 EXECUTE FUNCTION fail_session_revoke_contract()`,
		}
		for _, stmt := range stmts {
			if _, err := database.Writer().ExecContext(ctx, stmt); err != nil {
				t.Fatalf("installing Postgres session revoke failure trigger: %v", err)
			}
		}
		t.Cleanup(func() {
			_, _ = database.Writer().ExecContext(context.Background(), `DROP TRIGGER IF EXISTS fail_session_revoke_contract ON sessions`)
			_, _ = database.Writer().ExecContext(context.Background(), `DROP FUNCTION IF EXISTS fail_session_revoke_contract()`)
		})
	default:
		stmt := `CREATE TRIGGER fail_session_revoke_contract
			BEFORE UPDATE OF revoked_at ON sessions
			FOR EACH ROW
			WHEN NEW.revoked_at IS NOT NULL AND OLD.revoked_at IS NULL
			BEGIN
				SELECT RAISE(ABORT, 'forced session revoke failure');
			END`
		if _, err := database.Writer().ExecContext(ctx, stmt); err != nil {
			t.Fatalf("installing SQLite session revoke failure trigger: %v", err)
		}
		t.Cleanup(func() {
			_, _ = database.Writer().ExecContext(context.Background(), `DROP TRIGGER IF EXISTS fail_session_revoke_contract`)
		})
	}
}

// seedAdminSessionContractAdmin inserts an instance_admins row for userID via
// raw SQL routed through the dialect placeholder rewriter.
func seedAdminSessionContractAdmin(t *testing.T, database *DB, userID int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO instance_admins (user_id, granted_by_user_id, bootstrap, granted_at)
		VALUES (?, NULL, 0, ?)`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; admin fields are still bound as parameters
	if _, err := database.Writer().ExecContext(context.Background(), query, userID, models.Now()); err != nil {
		t.Fatalf("seeding instance admin for user %d: %v", userID, err)
	}
}

// seedAdminSessionContractSession creates a session for userID via the
// repository and returns its id. When revokedAt is non-nil the session is
// created already-revoked (so the revoke-all contract can prove the
// `revoked_at IS NULL` guard excludes it).
func seedAdminSessionContractSession(t *testing.T, sessionRepo *SessionRepository, userID int64, label string, expiresAt models.UnixTime, revokedAt *models.UnixTime) int64 {
	t.Helper()

	session := &models.Session{
		TokenHash: mustAdminSessionContractSessionHash(t, label),
		UserID:    userID,
		ExpiresAt: expiresAt,
		RevokedAt: revokedAt,
	}
	if _, err := sessionRepo.Create(context.Background(), session); err != nil {
		t.Fatalf("Create(session %q) returned error: %v", label, err)
	}
	return session.ID
}

func mustAdminSessionContractSessionHash(t *testing.T, label string) string {
	t.Helper()
	tokenHash, err := models.HashSessionToken(adminSessionContractEmailPrefix + label)
	if err != nil {
		t.Fatalf("HashSessionToken(%q) returned error: %v", label, err)
	}
	return tokenHash
}

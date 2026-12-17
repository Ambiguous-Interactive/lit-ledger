package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	identityContractSlug         = "identity"
	identityContractPrefix       = "contract.identity."
	identityContractEmailPattern = identityContractPrefix + "%"
)

func TestIdentityRepositoryContract(t *testing.T) {
	runRepositoryContract(t, identityContractSlug, func(t *testing.T, database *DB) {
		cleanIdentityContractTables(t, database)
		t.Cleanup(func() {
			cleanIdentityContractTables(t, database)
		})
		runIdentityRepositoryContract(t, database)
	})
}

func TestIdentityTokenHashConstraintsMatchModelConstants(t *testing.T) {
	t.Parallel()

	repoRoot := identityRepositoryRoot(t)
	sqliteIdentityMigration := readIdentityContractFile(t, filepath.Join(repoRoot, "internal", "db", "migrations", "027_identity.sql"))
	postgresIdentityMigration := readIdentityContractFile(t, filepath.Join(repoRoot, "internal", "db", "migrations", "postgres", "029_identity.sql"))

	for _, tc := range []struct {
		name        string
		source      string
		column      string
		prefix      string
		hashLength  int
		sqliteStyle bool
	}{
		{
			name:        "sqlite session",
			source:      sqliteIdentityMigration,
			column:      "session_token_hash",
			prefix:      models.SessionTokenHashPrefix,
			hashLength:  models.SessionTokenHashLength,
			sqliteStyle: true,
		},
		{
			name:        "sqlite invitation",
			source:      sqliteIdentityMigration,
			column:      "token_hash",
			prefix:      models.InvitationTokenHashPrefix,
			hashLength:  models.InvitationTokenHashLength,
			sqliteStyle: true,
		},
		{
			name:       "postgres session",
			source:     postgresIdentityMigration,
			column:     "session_token_hash",
			prefix:     models.SessionTokenHashPrefix,
			hashLength: models.SessionTokenHashLength,
		},
		{
			name:       "postgres invitation",
			source:     postgresIdentityMigration,
			column:     "token_hash",
			prefix:     models.InvitationTokenHashPrefix,
			hashLength: models.InvitationTokenHashLength,
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if tc.sqliteStyle {
				assertIdentitySQLiteTokenConstraint(t, tc.source, tc.column, tc.prefix, tc.hashLength)
				return
			}
			assertIdentityPostgresTokenConstraint(t, tc.source, tc.column, tc.prefix, tc.hashLength)
		})
	}
}

func cleanIdentityContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, identityContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []string
	}{
		{
			query: `DELETE FROM identity_bootstrap
				WHERE completed_by_user_id IN (SELECT id FROM users WHERE email LIKE ?)`,
			args: []string{identityContractEmailPattern},
		},
		{
			query: `DELETE FROM instance_admins
				WHERE user_id IN (SELECT id FROM users WHERE email LIKE ?)`,
			args: []string{identityContractEmailPattern},
		},
		{
			query: `DELETE FROM invitations
				WHERE target_email LIKE ?
				   OR label LIKE ?
				   OR created_by_user_id IN (SELECT id FROM users WHERE email LIKE ?)`,
			args: []string{identityContractEmailPattern, identityContractEmailPattern, identityContractEmailPattern},
		},
		{
			query: `DELETE FROM sessions
				WHERE user_id IN (SELECT id FROM users WHERE email LIKE ?)`,
			args: []string{identityContractEmailPattern},
		},
		{query: "DELETE FROM oidc_auth_states WHERE user_agent LIKE ?", args: []string{identityContractEmailPattern}},
		{query: "DELETE FROM external_identities WHERE subject LIKE ?", args: []string{identityContractEmailPattern}},
		{query: "DELETE FROM users WHERE email LIKE ?", args: []string{identityContractEmailPattern}},
	} {
		rewritten := database.Dialect().RewritePlaceholders(cleanup.query)
		args := make([]any, 0, len(cleanup.args))
		for _, arg := range cleanup.args {
			args = append(args, arg)
		}
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, rewritten, args...); err != nil {
			t.Fatalf("cleaning identity contract tables with %q: %v", rewritten, err)
		}
	}
}

func runIdentityRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)
	bootstrapRepo := NewIdentityBootstrapRepository(database)
	adminRepo := NewInstanceAdminRepository(database)
	identityRepo := NewExternalIdentityRepository(database)
	sessionRepo := NewSessionRepository(database)
	oidcStateRepo := NewOIDCAuthStateRepository(database)
	trustedRedemptionNow := models.FromUnixMilli(1_700_000_600_001)
	invitationRepo := NewInvitationRepositoryWithClock(database, func() models.UnixTime {
		return trustedRedemptionNow
	})

	assertUserNotFound(t, userRepo, -1)
	assertExternalIdentityNotFound(t, identityRepo, "oidc", "https://issuer.example.test", identityContractPrefix+"missing")
	assertSessionNotFound(t, sessionRepo, mustIdentityContractSessionHash(t, "missing-session-token-hash"))
	assertInvitationNotFound(t, invitationRepo, mustIdentityContractInvitationHash(t, "missing-invite-token-hash"))
	assertOIDCStateNotFound(t, oidcStateRepo, mustIdentityContractOIDCStateHash(t, "missing-oidc-state"))

	if _, err := adminRepo.GetByUserID(ctx, 0); err == nil {
		t.Fatal("GetByUserID(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := identityRepo.Create(ctx, &models.ExternalIdentity{UserID: 0, Provider: "oidc", Issuer: "https://issuer.example.test", Subject: "zero-user"}); err == nil {
		t.Fatal("Create(external identity userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := identityRepo.ListByUserID(ctx, 0); err == nil {
		t.Fatal("ListByUserID(external identities userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := sessionRepo.Create(ctx, &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "zero-user-session-token-hash"),
		UserID:    0,
		ExpiresAt: models.FromUnixMilli(1_800_000_000_000),
	}); err == nil {
		t.Fatal("Create(session userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := sessionRepo.ListByUserID(ctx, 0, false); err == nil {
		t.Fatal("ListByUserID(sessions userID=0) returned nil error, want positive-userID guard failure")
	}
	if err := invitationRepo.MarkRedeemed(ctx, mustIdentityContractInvitationHash(t, "zero-user-invite-token-hash"), 0); err == nil {
		t.Fatal("MarkRedeemed(redeemedByUserID=0) returned nil error, want positive-userID guard failure")
	}

	admin := &models.User{
		DisplayName:    "Contract Identity Admin",
		Email:          identityContractPrefix + "admin@example.test",
		AvatarURL:      "https://assets.example.test/admin.png",
		AvatarAssetRef: "avatar/admin",
	}
	member := &models.User{
		DisplayName: "Contract Identity Member",
		Email:       identityContractPrefix + "member@example.test",
		Status:      models.UserStatusDisabled,
	}
	for _, user := range []*models.User{admin, member} {
		id, err := userRepo.Create(ctx, user)
		if err != nil {
			t.Fatalf("Create(user %q) returned error: %v", user.Email, err)
		}
		if id <= 0 {
			t.Fatalf("Create(user %q) id = %d, want > 0", user.Email, id)
		}
		if user.ID != id {
			t.Fatalf("Create(user %q) user.ID = %d, want %d", user.Email, user.ID, id)
		}
		if user.CreatedAt.Time.IsZero() || user.UpdatedAt.Time.IsZero() {
			t.Fatalf("Create(user %q) did not stamp timestamps: %+v", user.Email, user)
		}
	}
	if admin.Status != models.UserStatusActive {
		t.Fatalf("Create(admin).Status = %q, want default %q", admin.Status, models.UserStatusActive)
	}

	gotAdmin, err := userRepo.GetByID(ctx, admin.ID)
	if err != nil {
		t.Fatalf("GetByID(admin) returned error: %v", err)
	}
	assertUserFields(t, gotAdmin, admin)

	admin.DisplayName = "Contract Identity Admin Updated"
	admin.Email = identityContractPrefix + "admin.updated@example.test"
	admin.AvatarURL = ""
	admin.AvatarAssetRef = "avatar/admin-updated"
	admin.Status = models.UserStatusDisabled
	if err := userRepo.Update(ctx, admin); err != nil {
		t.Fatalf("Update(admin) returned error: %v", err)
	}
	gotAdmin, err = userRepo.GetByID(ctx, admin.ID)
	if err != nil {
		t.Fatalf("GetByID(updated admin) returned error: %v", err)
	}
	assertUserFields(t, gotAdmin, admin)
	if gotAdmin.UpdatedAt.Time.Before(gotAdmin.CreatedAt.Time) {
		t.Fatalf("updated admin UpdatedAt %v before CreatedAt %v", gotAdmin.UpdatedAt.Time, gotAdmin.CreatedAt.Time)
	}

	decoy := &models.User{
		DisplayName: "Seed Decoy Identity",
		Email:       "seed.decoy.identity@example.test",
	}
	if _, err := userRepo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy user) returned error: %v", err)
	}
	users, total, err := userRepo.List(ctx, 100, 0)
	if err != nil {
		t.Fatalf("List(users) returned error: %v", err)
	}
	if total < 3 {
		t.Fatalf("List(users) total = %d, want at least 3", total)
	}
	contractUsers := filterIdentityContractUsers(users)
	if len(contractUsers) != 2 {
		t.Fatalf("List(users) contract len = %d, want 2 in rows %+v", len(contractUsers), users)
	}

	adminLogin := models.FromUnixMilli(1_700_000_400_001)
	adminIdentity := &models.ExternalIdentity{
		UserID:        admin.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       identityContractPrefix + "admin-subject",
		EmailSnapshot: admin.Email,
	}
	memberIdentity := &models.ExternalIdentity{
		UserID:        member.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       identityContractPrefix + "member-subject",
		EmailSnapshot: member.Email,
		LastLoginAt:   &adminLogin,
	}
	if _, err := identityRepo.Create(ctx, adminIdentity); err != nil {
		t.Fatalf("Create(admin identity) returned error: %v", err)
	}
	if _, err := identityRepo.Create(ctx, memberIdentity); err != nil {
		t.Fatalf("Create(member identity) returned error: %v", err)
	}
	assertIdentityColumnNullState(t, database, "external_identities", "last_login_at", adminIdentity.ID, true)
	assertIdentityColumnNullState(t, database, "external_identities", "last_login_at", memberIdentity.ID, false)

	gotAdminIdentity, err := identityRepo.GetByProviderIssuerSubject(ctx, adminIdentity.Provider, adminIdentity.Issuer, adminIdentity.Subject)
	if err != nil {
		t.Fatalf("GetByProviderIssuerSubject(admin) returned error: %v", err)
	}
	assertExternalIdentityFields(t, gotAdminIdentity, adminIdentity)

	duplicateIdentity := *adminIdentity
	duplicateIdentity.ID = 0
	duplicateIdentity.UserID = member.ID
	if _, err := identityRepo.Create(ctx, &duplicateIdentity); err == nil {
		t.Fatal("Create(duplicate identity) returned nil error, want unique violation")
	}
	if duplicateIdentity.ID != 0 {
		t.Fatalf("Create(duplicate identity) ID = %d, want 0", duplicateIdentity.ID)
	}

	updatedLogin := models.FromUnixMilli(1_700_000_400_500)
	if err := identityRepo.UpdateLastLogin(ctx, adminIdentity.ID, identityContractPrefix+"admin-login@example.test", updatedLogin); err != nil {
		t.Fatalf("UpdateLastLogin(admin) returned error: %v", err)
	}
	adminIdentity.EmailSnapshot = identityContractPrefix + "admin-login@example.test"
	adminIdentity.LastLoginAt = &updatedLogin
	gotAdminIdentity, err = identityRepo.GetByID(ctx, adminIdentity.ID)
	if err != nil {
		t.Fatalf("GetByID(admin identity after login) returned error: %v", err)
	}
	assertExternalIdentityFields(t, gotAdminIdentity, adminIdentity)

	oidcState := &models.OIDCAuthState{
		StateHash:           mustIdentityContractOIDCStateHash(t, "oidc-state"),
		NonceHash:           mustIdentityContractOIDCStateHash(t, "oidc-nonce"),
		CodeVerifier:        identityContractPrefix + "oidc-verifier",
		RedirectURI:         "https://app.example.test/auth/callback",
		InvitationTokenHash: mustIdentityContractInvitationHash(t, "oidc-invitation-state-binding"),
		ExpiresAt:           models.FromUnixMilli(4_102_444_800_000),
		UserAgent:           identityContractPrefix + "oidc-user-agent",
		IPAddress:           "203.0.113.20",
	}
	if _, err := oidcStateRepo.Create(ctx, oidcState); err != nil {
		t.Fatalf("Create(oidc state) returned error: %v", err)
	}
	consumedState, err := oidcStateRepo.Consume(ctx, oidcState.StateHash)
	if err != nil {
		t.Fatalf("Consume(oidc state) returned error: %v", err)
	}
	// Consume deletes the row on consume, so it returns the verifier/nonce
	// material without keeping any consumed marker or verifier-bearing row.
	if consumedState.CodeVerifier != oidcState.CodeVerifier || consumedState.NonceHash != oidcState.NonceHash ||
		consumedState.InvitationTokenHash != oidcState.InvitationTokenHash {
		t.Fatal("consumed OIDC state lost verifier, nonce or invitation binding")
	}
	// The row must be gone after consume: a replay returns ErrNotFound and a
	// direct count confirms zero rows for that state hash.
	assertOIDCStateNotFound(t, oidcStateRepo, oidcState.StateHash)
	var consumedRowCount int
	//#nosec G701 -- constant SQL; state_hash is bound as a parameter
	if err := database.Reader().QueryRowContext(ctx,
		database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM oidc_auth_states WHERE state_hash = ?"),
		oidcState.StateHash).Scan(&consumedRowCount); err != nil {
		t.Fatalf("counting oidc_auth_states after Consume returned error: %v", err)
	}
	if consumedRowCount != 0 {
		t.Fatalf("oidc_auth_states rows for consumed state = %d, want 0 (deleted on consume)", consumedRowCount)
	}

	adminIdentities, err := identityRepo.ListByUserID(ctx, admin.ID)
	if err != nil {
		t.Fatalf("ListByUserID(admin identities) returned error: %v", err)
	}
	if len(adminIdentities) != 1 || adminIdentities[0].ID != adminIdentity.ID {
		t.Fatalf("ListByUserID(admin identities) = %+v, want only identity %d", adminIdentities, adminIdentity.ID)
	}

	rawIssuedSessionToken := identityContractPrefix + "raw-issued-session-token"
	rawTokenSession := &models.Session{
		TokenHash: rawIssuedSessionToken,
		UserID:    admin.ID,
		ExpiresAt: models.FromUnixMilli(1_800_000_000_000),
	}
	if _, err := sessionRepo.Create(ctx, rawTokenSession); err == nil {
		t.Fatal("Create(session with raw TokenHash) returned nil error, want canonical hash validation error")
	}
	if rawTokenSession.ID != 0 {
		t.Fatalf("Create(session with raw TokenHash) ID = %d, want 0", rawTokenSession.ID)
	}
	assertSessionTokenHashDBBoundary(t, database, sessionRepo, admin.ID)

	activeSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "session-active-token-hash"),
		UserID:    admin.ID,
		ExpiresAt: models.FromUnixMilli(1_800_000_000_000),
		UserAgent: "identity-contract-agent",
		IPAddress: "127.0.0.1",
	}
	revokedAt := models.FromUnixMilli(1_700_000_500_001)
	revokedSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "session-revoked-token-hash"),
		UserID:    admin.ID,
		ExpiresAt: models.FromUnixMilli(1_800_000_000_000),
		RevokedAt: &revokedAt,
	}
	for _, session := range []*models.Session{activeSession, revokedSession} {
		if _, err := sessionRepo.Create(ctx, session); err != nil {
			t.Fatalf("Create(session %q) returned error: %v", session.TokenHash, err)
		}
	}
	assertIdentityColumnNullState(t, database, "sessions", "revoked_at", activeSession.ID, true)
	assertIdentityColumnNullState(t, database, "sessions", "revoked_at", revokedSession.ID, false)

	gotActiveSession, err := sessionRepo.GetByTokenHash(ctx, activeSession.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(active) returned error: %v", err)
	}
	assertSessionFields(t, gotActiveSession, activeSession)
	assertRawSessionTokenNotPersistedOrReturned(t, database, gotActiveSession, rawIssuedSessionToken)

	duplicateSession := *activeSession
	duplicateSession.ID = 0
	if _, err := sessionRepo.Create(ctx, &duplicateSession); err == nil {
		t.Fatal("Create(duplicate session) returned nil error, want unique violation")
	}
	if duplicateSession.ID != 0 {
		t.Fatalf("Create(duplicate session) ID = %d, want 0", duplicateSession.ID)
	}

	activeSessions, err := sessionRepo.ListByUserID(ctx, admin.ID, false)
	if err != nil {
		t.Fatalf("ListByUserID(active sessions) returned error: %v", err)
	}
	if len(activeSessions) != 1 || activeSessions[0].TokenHash != activeSession.TokenHash {
		t.Fatalf("ListByUserID(active sessions) = %+v, want only active session", activeSessions)
	}

	revokeTime := models.FromUnixMilli(1_700_000_500_500)
	if err := sessionRepo.Revoke(ctx, activeSession.TokenHash, revokeTime); err != nil {
		t.Fatalf("Revoke(active session) returned error: %v", err)
	}
	activeSession.RevokedAt = &revokeTime
	gotActiveSession, err = sessionRepo.GetByTokenHash(ctx, activeSession.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(revoked active) returned error: %v", err)
	}
	assertSessionFields(t, gotActiveSession, activeSession)
	activeSessions, err = sessionRepo.ListByUserID(ctx, admin.ID, false)
	if err != nil {
		t.Fatalf("ListByUserID(active sessions after revoke) returned error: %v", err)
	}
	if len(activeSessions) != 0 {
		t.Fatalf("ListByUserID(active sessions after revoke) = %+v, want empty", activeSessions)
	}
	if err := sessionRepo.Revoke(ctx, mustIdentityContractSessionHash(t, "missing-session-token-hash"), revokeTime); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Revoke(missing session) error = %v, want ErrNotFound", err)
	}

	revokeByIDSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "session-revoke-by-id-token-hash"),
		UserID:    admin.ID,
		ExpiresAt: models.FromUnixMilli(1_800_000_000_000),
	}
	if _, err := sessionRepo.Create(ctx, revokeByIDSession); err != nil {
		t.Fatalf("Create(revoke-by-id session) returned error: %v", err)
	}
	revokeByIDTime := models.FromUnixMilli(1_700_000_500_700)
	if err := sessionRepo.RevokeByID(ctx, revokeByIDSession.ID, revokeByIDTime); err != nil {
		t.Fatalf("RevokeByID(active session) returned error: %v", err)
	}
	revokeByIDSession.RevokedAt = &revokeByIDTime
	gotRevokeByIDSession, err := sessionRepo.GetByTokenHash(ctx, revokeByIDSession.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(revoke-by-id session) returned error: %v", err)
	}
	assertSessionFields(t, gotRevokeByIDSession, revokeByIDSession)
	if err := sessionRepo.RevokeByID(ctx, revokeByIDSession.ID, revokeByIDTime); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RevokeByID(already revoked session) error = %v, want ErrNotFound", err)
	}
	if err := sessionRepo.RevokeByID(ctx, -1, revokeByIDTime); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RevokeByID(missing session) error = %v, want ErrNotFound", err)
	}

	rawInviteTokenHash := identityContractPrefix + "raw-invite-token"
	rawInvite := &models.Invitation{
		Label:     identityContractPrefix + "Raw Invite",
		Role:      models.InvitationRoleReader,
		TokenHash: rawInviteTokenHash,
		ExpiresAt: models.FromUnixMilli(1_800_000_100_000),
	}
	if _, err := invitationRepo.Create(ctx, rawInvite); err == nil {
		t.Fatal("Create(invitation with raw TokenHash) returned nil error, want canonical hash validation error")
	}
	if rawInvite.ID != 0 {
		t.Fatalf("Create(invitation with raw TokenHash) ID = %d, want 0", rawInvite.ID)
	}
	assertRawInvitationTokenHashRejected(t, invitationRepo, rawInviteTokenHash, member.ID)

	invite := &models.Invitation{
		TargetEmail:     identityContractPrefix + "invitee@example.test",
		LibraryScope:    "library:contract",
		Role:            models.InvitationRoleReader,
		TokenHash:       mustIdentityContractInvitationHash(t, "invite-token-hash"),
		ExpiresAt:       models.FromUnixMilli(1_800_000_100_000),
		CreatedByUserID: &admin.ID,
	}
	openInvite := &models.Invitation{
		Label:     identityContractPrefix + "Open Invite",
		Role:      models.InvitationRoleContributor,
		TokenHash: mustIdentityContractInvitationHash(t, "open-invite-token-hash"),
		ExpiresAt: models.FromUnixMilli(1_800_000_200_000),
	}
	expiredInvite := &models.Invitation{
		Label:     identityContractPrefix + "Expired Invite",
		Role:      models.InvitationRoleReader,
		TokenHash: mustIdentityContractInvitationHash(t, "expired-invite-token-hash"),
		ExpiresAt: models.FromUnixMilli(1_700_000_599_999),
	}
	for _, inv := range []*models.Invitation{invite, openInvite, expiredInvite} {
		if _, err := invitationRepo.Create(ctx, inv); err != nil {
			t.Fatalf("Create(invitation %q) returned error: %v", inv.TokenHash, err)
		}
	}
	assertIdentityColumnNullState(t, database, "invitations", "created_by_user_id", openInvite.ID, true)
	assertIdentityColumnNullState(t, database, "invitations", "created_by_user_id", invite.ID, false)

	gotInvite, err := invitationRepo.GetByTokenHash(ctx, invite.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(invite) returned error: %v", err)
	}
	assertInvitationFields(t, gotInvite, invite)
	assertInvitationTokenHashStorageOnly(t, database, gotInvite, rawInviteTokenHash, invite.TokenHash)

	duplicateInvite := *invite
	duplicateInvite.ID = 0
	if _, err := invitationRepo.Create(ctx, &duplicateInvite); err == nil {
		t.Fatal("Create(duplicate invitation) returned nil error, want unique violation")
	}
	if duplicateInvite.ID != 0 {
		t.Fatalf("Create(duplicate invitation) ID = %d, want 0", duplicateInvite.ID)
	}

	invalidInvite := &models.Invitation{
		Role:      models.InvitationRoleReader,
		TokenHash: mustIdentityContractInvitationHash(t, "invalid-invite-token-hash"),
		ExpiresAt: models.FromUnixMilli(1_800_000_300_000),
	}
	if _, err := invitationRepo.Create(ctx, invalidInvite); err == nil {
		t.Fatal("Create(invalid invitation without target email or label) returned nil error")
	}
	invalidRoleInvite := &models.Invitation{
		Label:     "Contract Invalid Role Invite",
		Role:      "not_a_role",
		TokenHash: mustIdentityContractInvitationHash(t, "invalid-role-invite-token-hash"),
		ExpiresAt: models.FromUnixMilli(1_800_000_300_000),
	}
	if _, err := invitationRepo.Create(ctx, invalidRoleInvite); err == nil {
		t.Fatal("Create(invalid invitation role) returned nil error")
	}

	if err := invitationRepo.MarkRedeemed(ctx, expiredInvite.TokenHash, member.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkRedeemed(expired invite) error = %v, want ErrNotFound", err)
	}
	gotExpiredInvite, err := invitationRepo.GetByTokenHash(ctx, expiredInvite.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(expired invite) returned error: %v", err)
	}
	assertInvitationFields(t, gotExpiredInvite, expiredInvite)
	if gotExpiredInvite.RedeemedAt != nil || gotExpiredInvite.RedeemedByUserID != nil {
		t.Fatalf("expired invitation was redeemed: %+v", gotExpiredInvite)
	}
	expiredInviteRevokedAt := models.FromUnixMilli(1_700_000_600_250)
	if err := invitationRepo.RevokeByID(ctx, expiredInvite.ID, expiredInviteRevokedAt); err != nil {
		t.Fatalf("RevokeByID(expired invite) returned error: %v", err)
	}
	expiredInvite.RevokedAt = &expiredInviteRevokedAt
	gotExpiredInvite, err = invitationRepo.GetByTokenHash(ctx, expiredInvite.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(expired invite after RevokeByID) returned error: %v", err)
	}
	assertInvitationFields(t, gotExpiredInvite, expiredInvite)
	if err := invitationRepo.RevokeByID(ctx, expiredInvite.ID, expiredInviteRevokedAt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RevokeByID(expired invite twice) error = %v, want ErrNotFound", err)
	}
	if err := invitationRepo.RevokeByID(ctx, 0, expiredInviteRevokedAt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RevokeByID(0) error = %v, want ErrNotFound", err)
	}

	if err := invitationRepo.MarkRedeemed(ctx, invite.TokenHash, member.ID); err != nil {
		t.Fatalf("MarkRedeemed(invite) returned error: %v", err)
	}
	invite.RedeemedAt = &trustedRedemptionNow
	invite.RedeemedByUserID = &member.ID
	gotInvite, err = invitationRepo.GetByTokenHash(ctx, invite.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(redeemed invite) returned error: %v", err)
	}
	assertInvitationFields(t, gotInvite, invite)
	assertUnixTimeEqual(t, "redeemed invitation UpdatedAt", gotInvite.UpdatedAt, trustedRedemptionNow)
	if err := invitationRepo.MarkRedeemed(ctx, invite.TokenHash, member.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkRedeemed(invite twice) error = %v, want ErrNotFound", err)
	}
	if err := invitationRepo.Revoke(ctx, invite.TokenHash, trustedRedemptionNow); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Revoke(redeemed invite) error = %v, want ErrNotFound", err)
	}

	revokedInviteAt := models.FromUnixMilli(1_700_000_600_500)
	if err := invitationRepo.Revoke(ctx, openInvite.TokenHash, revokedInviteAt); err != nil {
		t.Fatalf("Revoke(open invite) returned error: %v", err)
	}
	openInvite.RevokedAt = &revokedInviteAt
	gotOpenInvite, err := invitationRepo.GetByTokenHash(ctx, openInvite.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(open invite) returned error: %v", err)
	}
	assertInvitationFields(t, gotOpenInvite, openInvite)
	if err := invitationRepo.MarkRedeemed(ctx, openInvite.TokenHash, member.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkRedeemed(revoked invite) error = %v, want ErrNotFound", err)
	}
	if err := invitationRepo.Revoke(ctx, openInvite.TokenHash, revokedInviteAt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Revoke(open invite twice) error = %v, want ErrNotFound", err)
	}

	invitations, totalInvitations, err := invitationRepo.List(ctx, 100, 0)
	if err != nil {
		t.Fatalf("List(invitations) returned error: %v", err)
	}
	if totalInvitations < 3 {
		t.Fatalf("List(invitations) total = %d, want at least 3", totalInvitations)
	}
	contractInvitations := filterIdentityContractInvitations(invitations)
	if len(contractInvitations) != 3 {
		t.Fatalf("List(invitations) contract len = %d, want 3 in rows %+v", len(contractInvitations), invitations)
	}
	assertInvitationTokenHashDBBoundary(t, database, invitationRepo, admin.ID)

	completed, err := bootstrapRepo.Status(ctx)
	if err != nil {
		t.Fatalf("Bootstrap Status before completion returned error: %v", err)
	}
	if completed {
		t.Fatal("Bootstrap Status before completion = true, want false")
	}
	bootstrapUser := &models.User{
		DisplayName: "Contract Bootstrap Admin",
		Email:       identityContractPrefix + "bootstrap@example.test",
	}
	bootstrapSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "bootstrap-session-token-hash"),
		ExpiresAt: models.FromUnixMilli(1_800_000_400_000),
		UserAgent: "identity-contract-bootstrap",
		IPAddress: "127.0.0.1",
	}
	instanceAdmin, err := bootstrapRepo.BootstrapFirstAdmin(ctx, bootstrapUser, bootstrapSession)
	if err != nil {
		t.Fatalf("BootstrapFirstAdmin returned error: %v", err)
	}
	if bootstrapUser.ID <= 0 || bootstrapSession.ID <= 0 || bootstrapSession.UserID != bootstrapUser.ID {
		t.Fatalf("bootstrap user/session IDs not populated: user=%+v session=%+v", bootstrapUser, bootstrapSession)
	}
	if instanceAdmin.UserID != bootstrapUser.ID || !instanceAdmin.Bootstrap || instanceAdmin.GrantedByUserID != nil {
		t.Fatalf("bootstrap instance admin = %+v, want user=%d bootstrap grant without grantor", instanceAdmin, bootstrapUser.ID)
	}
	gotInstanceAdmin, err := adminRepo.GetByUserID(ctx, bootstrapUser.ID)
	if err != nil {
		t.Fatalf("GetByUserID(bootstrap admin) returned error: %v", err)
	}
	if gotInstanceAdmin.UserID != bootstrapUser.ID || !gotInstanceAdmin.Bootstrap {
		t.Fatalf("GetByUserID(bootstrap admin) = %+v, want bootstrap user %d", gotInstanceAdmin, bootstrapUser.ID)
	}
	completed, err = bootstrapRepo.Status(ctx)
	if err != nil {
		t.Fatalf("Bootstrap Status after completion returned error: %v", err)
	}
	if !completed {
		t.Fatal("Bootstrap Status after completion = false, want true")
	}
	secondBootstrapUser := &models.User{
		DisplayName: "Contract Second Bootstrap Admin",
		Email:       identityContractPrefix + "bootstrap-second@example.test",
	}
	secondBootstrapSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "bootstrap-second-session-token-hash"),
		ExpiresAt: models.FromUnixMilli(1_800_000_500_000),
	}
	if _, err := bootstrapRepo.BootstrapFirstAdmin(ctx, secondBootstrapUser, secondBootstrapSession); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("BootstrapFirstAdmin(second) error = %v, want ErrDuplicate", err)
	}
	if secondBootstrapUser.ID != 0 || secondBootstrapSession.ID != 0 {
		t.Fatalf("failed second bootstrap leaked IDs: user=%+v session=%+v", secondBootstrapUser, secondBootstrapSession)
	}
	if _, err := userRepo.GetByID(ctx, secondBootstrapUser.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(second bootstrap user id=%d) error = %v, want ErrNotFound", secondBootstrapUser.ID, err)
	}

	runIdentityRedemptionSubCases(t, database, bootstrapRepo, invitationRepo, userRepo, adminRepo, admin.ID)
	runOIDCInvitationRedemptionContract(t, database, admin.ID)
}

func runOIDCInvitationRedemptionContract(t *testing.T, database *DB, inviterID int64) {
	t.Helper()
	ctx := context.Background()
	library := &models.Library{Name: "Contract OIDC invitation library", CreatedByUserID: &inviterID}
	if _, err := NewLibraryRepository(database).Create(ctx, library); err != nil {
		t.Fatal(err)
	}
	invitations := NewInvitationRepository(database)
	bootstrap := NewIdentityBootstrapRepository(database)
	identities := NewExternalIdentityRepository(database)
	const email = identityContractPrefix + "oidc-invite@example.test"
	identity := models.ExternalIdentity{
		Provider: "oidc", Issuer: "https://issuer.example.test",
		Subject: identityContractPrefix + "oidc-invite", EmailSnapshot: email,
	}
	createInvitation := func(t *testing.T, role string) *models.Invitation {
		t.Helper()
		invitation := &models.Invitation{
			TargetEmail: email, LibraryScope: canonicalLibraryScope(library.ID), Role: role, RequireOIDC: true,
			TokenHash: mustIdentityContractInvitationHash(t, "oidc-invitation-"+role),
			ExpiresAt: models.FromUnixMilli(4_102_444_800_000), CreatedByUserID: &inviterID,
		}
		if _, err := invitations.Create(ctx, invitation); err != nil {
			t.Fatal(err)
		}
		return invitation
	}
	first := createInvitation(t, models.InvitationRoleContributor)
	unlinked := &models.User{DisplayName: "Older deployment reader", Email: email}
	if _, err := NewUserRepository(database).Create(ctx, unlinked); err != nil {
		t.Fatal(err)
	}
	now := models.Now()
	legacyRedeem := database.Dialect().RewritePlaceholders(markInvitationRedeemedSQL)
	//#nosec G701 -- legacy SQL is fixed and values are bound as parameters.
	if _, err := database.Writer().ExecContext(ctx, legacyRedeem, now, unlinked.ID, now, first.TokenHash, now); err == nil {
		t.Fatal("database allowed older token-only redemption on a single sign-on invitation")
	}

	user := &models.User{DisplayName: "OIDC contract reader", Email: email}
	newSession := func(label string) *models.Session {
		return &models.Session{
			TokenHash: mustIdentityContractSessionHash(t, label), ExpiresAt: first.ExpiresAt,
		}
	}
	if _, err := bootstrap.RedeemInvitation(ctx, first.TokenHash, user, newSession("legacy-oidc-invite"), false, &inviterID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("token-only redemption of OIDC invitation: %v", err)
	}
	if _, err := bootstrap.RedeemOIDCInvitation(ctx, first.TokenHash, user, newSession("first-oidc-invite"), &inviterID, identity); err != nil {
		t.Fatal(err)
	}
	bound, err := identities.GetByProviderIssuerSubject(ctx, identity.Provider, identity.Issuer, identity.Subject)
	if err != nil || bound.UserID != user.ID {
		t.Fatalf("invitation identity: %+v, %v", bound, err)
	}

	second := createInvitation(t, models.InvitationRoleReader)
	duplicate := &models.User{DisplayName: "Concurrent account attempt", Email: email}
	failedSession := newSession("duplicate-oidc-invite")
	if _, err := bootstrap.RedeemOIDCInvitation(ctx, second.TokenHash, duplicate, failedSession, &inviterID, identity); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("linking previously bound subject: %v", err)
	}
	pending, err := invitations.GetByID(ctx, second.ID)
	if err != nil || pending.RedeemedAt != nil || duplicate.ID != 0 {
		t.Fatalf("duplicate identity changed pending invitation or account: %v, %v", pending, err)
	}
	assertSessionNotFound(t, NewSessionRepository(database), failedSession.TokenHash)

	identity.ID = bound.ID
	linkedSession := newSession("linked-oidc-invite")
	grant, err := bootstrap.RedeemOIDCInvitation(ctx, second.TokenHash, user, linkedSession, &inviterID, identity)
	if err != nil {
		t.Fatal(err)
	}
	if linkedSession.UserID != user.ID || grant.LibraryMembership.Role != models.InvitationRoleContributor {
		t.Fatal("linked redemption replaced an existing higher role or account")
	}
}

// runIdentityRedemptionSubCases extends the identity repository contract
// with `RedeemInvitation` coverage: happy library role, happy
// instance-admin role grants admin row, expired rejected, revoked
// rejected, already-redeemed rejected, and missing-token rejected.
func runIdentityRedemptionSubCases(
	t *testing.T,
	database *DB,
	bootstrapRepo *IdentityBootstrapRepository,
	invitationRepo *InvitationRepository,
	userRepo *UserRepository,
	adminRepo *InstanceAdminRepository,
	inviterUserID int64,
) {
	t.Helper()

	ctx := context.Background()
	libraryRepo := NewLibraryRepository(database)
	membershipRepo := NewLibraryMembershipRepository(database)

	// Pick expiry well in the future relative to models.Now() (the clock
	// the RedeemInvitation method observes). 4_102_444_800_000 = 2100-01-01.
	farFuture := models.FromUnixMilli(4_102_444_800_000)
	farPast := models.FromUnixMilli(1)
	library := &models.Library{
		Name:            "Contract Redeem Library",
		CreatedByUserID: &inviterUserID,
	}
	if _, err := libraryRepo.Create(ctx, library); err != nil {
		t.Fatalf("Create(contract redeem library) returned error: %v", err)
	}
	libraryScope := canonicalLibraryScope(library.ID)

	// 1. Happy library redemption.
	libraryInvite := &models.Invitation{
		TargetEmail:     identityContractPrefix + "redeem-library@example.test",
		LibraryScope:    libraryScope,
		Role:            models.InvitationRoleReader,
		TokenHash:       mustIdentityContractInvitationHash(t, "redeem-library-invite-token-hash"),
		ExpiresAt:       farFuture,
		CreatedByUserID: &inviterUserID,
	}
	if _, err := invitationRepo.Create(ctx, libraryInvite); err != nil {
		t.Fatalf("Create(library redeem invitation) returned error: %v", err)
	}
	libraryUser := &models.User{DisplayName: "Contract Redeem Library User", Email: identityContractPrefix + "redeem-library-user@example.test"}
	librarySession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "redeem-library-session-token-hash"),
		ExpiresAt: farFuture,
		UserAgent: "identity-contract-redeem-library",
		IPAddress: "127.0.0.1",
	}
	libraryGrant, err := bootstrapRepo.RedeemInvitation(ctx, libraryInvite.TokenHash, libraryUser, librarySession, false, &inviterUserID)
	if err != nil {
		t.Fatalf("RedeemInvitation(library) returned error: %v", err)
	}
	if libraryGrant.InstanceAdmin != nil || libraryGrant.LibraryMembership == nil {
		t.Fatalf("RedeemInvitation(library) grant = %+v, want library membership only", libraryGrant)
	}
	if libraryUser.ID <= 0 || librarySession.ID <= 0 || librarySession.UserID != libraryUser.ID {
		t.Fatalf("library redemption IDs not populated: user=%+v session=%+v", libraryUser, librarySession)
	}
	freshLibraryUser, err := userRepo.GetByID(ctx, libraryUser.ID)
	if err != nil {
		t.Fatalf("GetByID(redeemed library user) returned error: %v", err)
	}
	if freshLibraryUser.Status != models.UserStatusActive {
		t.Fatalf("redeemed library user status = %q, want %q", freshLibraryUser.Status, models.UserStatusActive)
	}
	if _, err := adminRepo.GetByUserID(ctx, libraryUser.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("library redemption created instance-admin row for non-admin role: err=%v", err)
	}
	gotMembership, err := membershipRepo.Get(ctx, library.ID, libraryUser.ID)
	if err != nil {
		t.Fatalf("Get(library redemption membership) returned error: %v", err)
	}
	assertLibraryMembership(t, gotMembership, library.ID, libraryUser.ID, models.InvitationRoleReader, &inviterUserID)
	gotLibraryInvite, err := invitationRepo.GetByTokenHash(ctx, libraryInvite.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(library invite after redeem) returned error: %v", err)
	}
	if gotLibraryInvite.RedeemedAt == nil || gotLibraryInvite.RedeemedByUserID == nil || *gotLibraryInvite.RedeemedByUserID != libraryUser.ID {
		t.Fatalf("library invite not marked redeemed by new user: %+v", gotLibraryInvite)
	}

	// 1a. Already-redeemed rejected with ErrNotFound.
	replayUser := &models.User{DisplayName: "Contract Redeem Replay User", Email: identityContractPrefix + "redeem-replay-user@example.test"}
	replaySession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "redeem-replay-session-token-hash"),
		ExpiresAt: farFuture,
	}
	if _, err := bootstrapRepo.RedeemInvitation(ctx, libraryInvite.TokenHash, replayUser, replaySession, false, &inviterUserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RedeemInvitation(already-redeemed) error = %v, want ErrNotFound", err)
	}
	if replayUser.ID != 0 || replaySession.ID != 0 {
		t.Fatalf("replay redemption leaked IDs: user=%+v session=%+v", replayUser, replaySession)
	}

	// 2. Happy instance-admin redemption: grants admin row.
	adminInvite := &models.Invitation{
		TargetEmail:     identityContractPrefix + "redeem-admin@example.test",
		Role:            models.InvitationRoleInstanceAdmin,
		TokenHash:       mustIdentityContractInvitationHash(t, "redeem-admin-invite-token-hash"),
		ExpiresAt:       farFuture,
		CreatedByUserID: &inviterUserID,
	}
	if _, err := invitationRepo.Create(ctx, adminInvite); err != nil {
		t.Fatalf("Create(admin redeem invitation) returned error: %v", err)
	}
	adminUser := &models.User{DisplayName: "Contract Redeem Admin User", Email: identityContractPrefix + "redeem-admin-user@example.test"}
	adminSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "redeem-admin-session-token-hash"),
		ExpiresAt: farFuture,
	}
	adminGrant, err := bootstrapRepo.RedeemInvitation(ctx, adminInvite.TokenHash, adminUser, adminSession, true, &inviterUserID)
	if err != nil {
		t.Fatalf("RedeemInvitation(admin) returned error: %v", err)
	}
	if adminGrant.LibraryMembership != nil {
		t.Fatalf("RedeemInvitation(admin) returned a library grant: %+v", adminGrant.LibraryMembership)
	}
	gotAdminGrant := adminGrant.InstanceAdmin
	if gotAdminGrant == nil || gotAdminGrant.UserID != adminUser.ID || gotAdminGrant.Bootstrap || gotAdminGrant.GrantedByUserID == nil || *gotAdminGrant.GrantedByUserID != inviterUserID {
		t.Fatalf("admin redemption grant = %+v, want non-bootstrap grant for user %d granted by %d", gotAdminGrant, adminUser.ID, inviterUserID)
	}
	if _, err := adminRepo.GetByUserID(ctx, adminUser.ID); err != nil {
		t.Fatalf("GetByUserID(redeemed admin) returned error: %v", err)
	}

	// 3. Expired invitation rejected; user/session/admin not committed.
	expiredInvite := &models.Invitation{
		Label:           identityContractPrefix + "Expired Redeem Invite",
		Role:            models.InvitationRoleReader,
		LibraryScope:    libraryScope,
		TokenHash:       mustIdentityContractInvitationHash(t, "redeem-expired-invite-token-hash"),
		ExpiresAt:       farPast,
		CreatedByUserID: &inviterUserID,
	}
	if _, err := invitationRepo.Create(ctx, expiredInvite); err != nil {
		t.Fatalf("Create(expired redeem invitation) returned error: %v", err)
	}
	expiredUser := &models.User{DisplayName: "Contract Redeem Expired User", Email: identityContractPrefix + "redeem-expired-user@example.test"}
	expiredSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "redeem-expired-session-token-hash"),
		ExpiresAt: farFuture,
	}
	if _, err := bootstrapRepo.RedeemInvitation(ctx, expiredInvite.TokenHash, expiredUser, expiredSession, false, &inviterUserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RedeemInvitation(expired) error = %v, want ErrNotFound", err)
	}
	if expiredUser.ID != 0 || expiredSession.ID != 0 {
		t.Fatalf("expired redemption leaked IDs: user=%+v session=%+v", expiredUser, expiredSession)
	}

	// 4. Revoked invitation rejected; user/session not committed.
	revokedInvite := &models.Invitation{
		Label:           identityContractPrefix + "Revoked Redeem Invite",
		Role:            models.InvitationRoleReader,
		LibraryScope:    libraryScope,
		TokenHash:       mustIdentityContractInvitationHash(t, "redeem-revoked-invite-token-hash"),
		ExpiresAt:       farFuture,
		CreatedByUserID: &inviterUserID,
	}
	if _, err := invitationRepo.Create(ctx, revokedInvite); err != nil {
		t.Fatalf("Create(revoked redeem invitation) returned error: %v", err)
	}
	if err := invitationRepo.RevokeByID(ctx, revokedInvite.ID, models.Now()); err != nil {
		t.Fatalf("RevokeByID(revoked redeem invitation) returned error: %v", err)
	}
	revokedUser := &models.User{DisplayName: "Contract Redeem Revoked User", Email: identityContractPrefix + "redeem-revoked-user@example.test"}
	revokedSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "redeem-revoked-session-token-hash"),
		ExpiresAt: farFuture,
	}
	if _, err := bootstrapRepo.RedeemInvitation(ctx, revokedInvite.TokenHash, revokedUser, revokedSession, false, &inviterUserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RedeemInvitation(revoked) error = %v, want ErrNotFound", err)
	}
	if revokedUser.ID != 0 || revokedSession.ID != 0 {
		t.Fatalf("revoked redemption leaked IDs: user=%+v session=%+v", revokedUser, revokedSession)
	}

	// 5. Missing token returns ErrNotFound via invalid pre-fetch path
	// (validateInvitationTokenHash fails on raw input; well-formed but
	// unknown hash is the closer-to-real path).
	unknownHash := mustIdentityContractInvitationHash(t, "redeem-unknown-invite-token-hash")
	unknownUser := &models.User{DisplayName: "Contract Redeem Unknown User"}
	unknownSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "redeem-unknown-session-token-hash"),
		ExpiresAt: farFuture,
	}
	if _, err := bootstrapRepo.RedeemInvitation(ctx, unknownHash, unknownUser, unknownSession, false, &inviterUserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RedeemInvitation(unknown token) error = %v, want ErrNotFound", err)
	}
	if unknownUser.ID != 0 || unknownSession.ID != 0 {
		t.Fatalf("unknown-token redemption leaked IDs: user=%+v session=%+v", unknownUser, unknownSession)
	}

	// 6. Raw (non-canonical) token hash rejected with validation error.
	rawHashUser := &models.User{DisplayName: "Contract Redeem Raw Token User"}
	rawHashSession := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "redeem-raw-session-token-hash"),
		ExpiresAt: farFuture,
	}
	if _, err := bootstrapRepo.RedeemInvitation(ctx, identityContractPrefix+"not-a-canonical-hash", rawHashUser, rawHashSession, false, &inviterUserID); err == nil {
		t.Fatal("RedeemInvitation(raw token hash) returned nil error, want canonical hash validation error")
	}
	if rawHashUser.ID != 0 || rawHashSession.ID != 0 {
		t.Fatalf("raw-hash redemption leaked IDs: user=%+v session=%+v", rawHashUser, rawHashSession)
	}

	// Sanity: redeemed library invite token hash is still storage-only.
	encoded, marshalErr := json.Marshal(gotLibraryInvite)
	if marshalErr != nil {
		t.Fatalf("marshaling redeemed library invitation JSON: %v", marshalErr)
	}
	if strings.Contains(string(encoded), libraryInvite.TokenHash) {
		t.Fatalf("redeemed library invitation JSON exposed token hash: %s", string(encoded))
	}
	runLibraryInvitationRedemptionMembershipContract(t, database, bootstrapRepo, invitationRepo, inviterUserID)
	_ = database
}

func filterIdentityContractUsers(users []models.User) []models.User {
	var filtered []models.User
	for _, user := range users {
		if strings.HasPrefix(user.Email, identityContractPrefix) {
			filtered = append(filtered, user)
		}
	}
	return filtered
}

func filterIdentityContractInvitations(invitations []models.Invitation) []models.Invitation {
	var filtered []models.Invitation
	for _, invitation := range invitations {
		if strings.HasPrefix(invitation.TargetEmail, identityContractPrefix) ||
			strings.HasPrefix(invitation.Label, identityContractPrefix) {
			filtered = append(filtered, invitation)
		}
	}
	return filtered
}

func mustIdentityContractSessionHash(t *testing.T, label string) string {
	t.Helper()

	tokenHash, err := models.HashSessionToken(identityContractPrefix + label)
	if err != nil {
		t.Fatalf("HashSessionToken(%q) returned error: %v", label, err)
	}
	return tokenHash
}

func mustIdentityContractInvitationHash(t *testing.T, label string) string {
	t.Helper()

	tokenHash, err := models.HashInvitationToken(identityContractPrefix + label)
	if err != nil {
		t.Fatalf("HashInvitationToken(%q) returned error: %v", label, err)
	}
	return tokenHash
}

func mustIdentityContractOIDCStateHash(t *testing.T, label string) string {
	t.Helper()

	tokenHash, err := models.HashOIDCState(identityContractPrefix + label)
	if err != nil {
		t.Fatalf("HashOIDCState(%q) returned error: %v", label, err)
	}
	return tokenHash
}

func assertSessionTokenHashDBBoundary(t *testing.T, database *DB, sessionRepo *SessionRepository, userID int64) {
	t.Helper()

	ctx := context.Background()
	now := models.FromUnixMilli(1_700_000_510_000)
	expiresAt := models.FromUnixMilli(1_800_000_000_000)
	rawTokenHash := identityContractPrefix + "db-raw-bearer-token"
	canonicalTokenHash := mustIdentityContractSessionHash(t, "db-canonical-session-token-hash")
	insertQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO sessions (
			session_token_hash, user_id, expires_at, revoked_at, user_agent,
			ip_address, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)

	//#nosec G701 -- test-owned SQL is routed through the dialect placeholder rewriter; token values are still bound as parameters
	if _, err := database.Writer().ExecContext(ctx,
		insertQuery,
		rawTokenHash,
		userID,
		expiresAt,
		now,
		"identity-contract-db-boundary",
		"127.0.0.1",
		now,
		now,
	); err == nil {
		t.Fatal("direct DB insert with raw session_token_hash succeeded, want CHECK constraint violation")
	}

	//#nosec G701 -- test-owned SQL is routed through the dialect placeholder rewriter; token values are still bound as parameters
	if _, err := database.Writer().ExecContext(ctx,
		insertQuery,
		canonicalTokenHash,
		userID,
		expiresAt,
		now,
		"identity-contract-db-boundary",
		"127.0.0.1",
		now,
		now,
	); err != nil {
		t.Fatalf("direct DB insert with canonical session_token_hash returned error: %v", err)
	}

	got, err := sessionRepo.GetByTokenHash(ctx, canonicalTokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(canonical DB-inserted session) returned error: %v", err)
	}
	if got.TokenHash != canonicalTokenHash {
		t.Fatalf("canonical DB-inserted session token hash = %q, want %q", got.TokenHash, canonicalTokenHash)
	}
}

func assertRawInvitationTokenHashRejected(t *testing.T, repo *InvitationRepository, rawTokenHash string, redeemedByUserID int64) {
	t.Helper()

	ctx := context.Background()
	if _, err := repo.GetByTokenHash(ctx, rawTokenHash); err == nil {
		t.Fatal("GetByTokenHash(raw invitation TokenHash) returned nil error, want canonical hash validation error")
	}
	if err := repo.MarkRedeemed(ctx, rawTokenHash, redeemedByUserID); err == nil {
		t.Fatal("MarkRedeemed(raw invitation TokenHash) returned nil error, want canonical hash validation error")
	}
	if err := repo.Revoke(ctx, rawTokenHash, models.Now()); err == nil {
		t.Fatal("Revoke(raw invitation TokenHash) returned nil error, want canonical hash validation error")
	}
}

func assertInvitationTokenHashDBBoundary(t *testing.T, database *DB, invitationRepo *InvitationRepository, createdByUserID int64) {
	t.Helper()

	ctx := context.Background()
	now := models.FromUnixMilli(1_700_000_610_000)
	expiresAt := models.FromUnixMilli(1_800_000_600_000)
	rawTokenHash := identityContractPrefix + "db-raw-invite-token"
	canonicalTokenHash := mustIdentityContractInvitationHash(t, "db-canonical-invite-token-hash")
	insertQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO invitations (
			target_email, label, library_scope, role, token_hash, expires_at,
			redeemed_at, redeemed_by_user_id, revoked_at, created_by_user_id,
			created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)

	//#nosec G701 -- test-owned SQL is routed through the dialect placeholder rewriter; token values are still bound as parameters
	if _, err := database.Writer().ExecContext(ctx,
		insertQuery,
		nil,
		"DB Boundary Invite",
		nil,
		models.InvitationRoleReader,
		rawTokenHash,
		expiresAt,
		nil,
		nil,
		nil,
		createdByUserID,
		now,
		now,
	); err == nil {
		t.Fatal("direct DB insert with raw invitation token_hash succeeded, want CHECK constraint violation")
	}

	//#nosec G701 -- test-owned SQL is routed through the dialect placeholder rewriter; token values are still bound as parameters
	if _, err := database.Writer().ExecContext(ctx,
		insertQuery,
		nil,
		"DB Boundary Invite",
		nil,
		models.InvitationRoleReader,
		canonicalTokenHash,
		expiresAt,
		nil,
		nil,
		nil,
		createdByUserID,
		now,
		now,
	); err != nil {
		t.Fatalf("direct DB insert with canonical invitation token_hash returned error: %v", err)
	}

	got, err := invitationRepo.GetByTokenHash(ctx, canonicalTokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(canonical DB-inserted invitation) returned error: %v", err)
	}
	if got.TokenHash != canonicalTokenHash {
		t.Fatalf("canonical DB-inserted invitation token hash = %q, want %q", got.TokenHash, canonicalTokenHash)
	}
}

func assertUserFields(t *testing.T, got, want *models.User) {
	t.Helper()
	if got.ID != want.ID ||
		got.DisplayName != want.DisplayName ||
		got.Email != want.Email ||
		got.AvatarURL != want.AvatarURL ||
		got.AvatarAssetRef != want.AvatarAssetRef ||
		got.Status != want.Status ||
		got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("user = %+v, want %+v", got, want)
	}
}

func assertExternalIdentityFields(t *testing.T, got, want *models.ExternalIdentity) {
	t.Helper()
	if got.ID != want.ID ||
		got.UserID != want.UserID ||
		got.Provider != want.Provider ||
		got.Issuer != want.Issuer ||
		got.Subject != want.Subject ||
		got.EmailSnapshot != want.EmailSnapshot ||
		got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("external identity = %+v, want %+v", got, want)
	}
	assertUnixTimePtrEqual(t, "external identity LastLoginAt", got.LastLoginAt, want.LastLoginAt)
}

func assertSessionFields(t *testing.T, got, want *models.Session) {
	t.Helper()
	if got.ID != want.ID ||
		got.TokenHash != want.TokenHash ||
		got.UserID != want.UserID ||
		got.ExpiresAt.Time.UnixMilli() != want.ExpiresAt.Time.UnixMilli() ||
		got.UserAgent != want.UserAgent ||
		got.IPAddress != want.IPAddress ||
		got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("session = %+v, want %+v", got, want)
	}
	assertUnixTimePtrEqual(t, "session RevokedAt", got.RevokedAt, want.RevokedAt)
}

func assertRawSessionTokenNotPersistedOrReturned(t *testing.T, database *DB, session *models.Session, rawToken string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM sessions WHERE session_token_hash = ?")
	var rawTokenRows int
	//#nosec G701 -- test-owned SQL is routed through the dialect placeholder rewriter; raw token probe is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, rawToken).Scan(&rawTokenRows); err != nil {
		t.Fatalf("checking raw session token persistence: %v", err)
	}
	if rawTokenRows != 0 {
		t.Fatalf("raw session token persisted in sessions: rows = %d, want 0", rawTokenRows)
	}

	encoded, err := json.Marshal(session)
	if err != nil {
		t.Fatalf("marshaling session JSON: %v", err)
	}
	if strings.Contains(string(encoded), rawToken) {
		t.Fatalf("session JSON exposed raw token %q: %s", rawToken, string(encoded))
	}

	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("unmarshaling session JSON: %v", err)
	}
	if _, ok := payload["token"]; ok {
		t.Fatalf("session JSON exposed raw token field: %s", string(encoded))
	}
	if _, ok := payload["sessionId"]; ok {
		t.Fatalf("session JSON exposed legacy sessionId field: %s", string(encoded))
	}
	if _, ok := payload["tokenHash"]; ok {
		t.Fatalf("session JSON exposed tokenHash field: %s", string(encoded))
	}
}

func assertInvitationTokenHashStorageOnly(t *testing.T, database *DB, invitation *models.Invitation, rawTokenHash, canonicalTokenHash string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM invitations WHERE token_hash = ?")
	var rawTokenRows int
	//#nosec G701 -- test-owned SQL is routed through the dialect placeholder rewriter; raw token probe is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, rawTokenHash).Scan(&rawTokenRows); err != nil {
		t.Fatalf("checking raw invitation token persistence: %v", err)
	}
	if rawTokenRows != 0 {
		t.Fatalf("raw invitation token persisted in invitations: rows = %d, want 0", rawTokenRows)
	}

	encoded, err := json.Marshal(invitation)
	if err != nil {
		t.Fatalf("marshaling invitation JSON: %v", err)
	}
	if strings.Contains(string(encoded), rawTokenHash) || strings.Contains(string(encoded), canonicalTokenHash) {
		t.Fatalf("invitation JSON exposed token verifier material: %s", string(encoded))
	}

	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("unmarshaling invitation JSON: %v", err)
	}
	if _, ok := payload["tokenHash"]; ok {
		t.Fatalf("invitation JSON exposed tokenHash field: %s", string(encoded))
	}
}

func assertInvitationFields(t *testing.T, got, want *models.Invitation) {
	t.Helper()
	if got.ID != want.ID ||
		got.TargetEmail != want.TargetEmail ||
		got.Label != want.Label ||
		got.LibraryScope != want.LibraryScope ||
		got.Role != want.Role ||
		got.TokenHash != want.TokenHash ||
		got.ExpiresAt.Time.UnixMilli() != want.ExpiresAt.Time.UnixMilli() ||
		got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("invitation = %+v, want %+v", got, want)
	}
	assertUnixTimePtrEqual(t, "invitation RedeemedAt", got.RedeemedAt, want.RedeemedAt)
	assertUnixTimePtrEqual(t, "invitation RevokedAt", got.RevokedAt, want.RevokedAt)
	assertInt64PtrEqual(t, "invitation RedeemedByUserID", got.RedeemedByUserID, want.RedeemedByUserID)
	assertInt64PtrEqual(t, "invitation CreatedByUserID", got.CreatedByUserID, want.CreatedByUserID)
}

func assertUnixTimePtrEqual(t *testing.T, label string, got, want *models.UnixTime) {
	t.Helper()
	if got == nil || want == nil {
		if got != want {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		return
	}
	if got.Time.UnixMilli() != want.Time.UnixMilli() {
		t.Fatalf("%s = %d, want %d", label, got.Time.UnixMilli(), want.Time.UnixMilli())
	}
}

func assertUnixTimeEqual(t *testing.T, label string, got, want models.UnixTime) {
	t.Helper()
	if got.Time.UnixMilli() != want.Time.UnixMilli() {
		t.Fatalf("%s = %d, want %d", label, got.Time.UnixMilli(), want.Time.UnixMilli())
	}
}

func assertInt64PtrEqual(t *testing.T, label string, got, want *int64) {
	t.Helper()
	if got == nil || want == nil {
		if got != want {
			t.Fatalf("%s = %v, want %v", label, got, want)
		}
		return
	}
	if *got != *want {
		t.Fatalf("%s = %d, want %d", label, *got, *want)
	}
}

func assertIdentityColumnNullState(t *testing.T, database *DB, table, column string, id int64, wantNull bool) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN " + column + " IS NULL THEN 1 ELSE 0 END FROM " + table + " WHERE id = ?",
	)
	var isNull int
	//#nosec G701 -- test-owned SQL is assembled from fixed table/column literals and routed through the dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("checking %s.%s null state for id %d: %v", table, column, id, err)
	}
	gotNull := isNull == 1
	if gotNull != wantNull {
		t.Fatalf("%s.%s null state for id %d = %v, want %v", table, column, id, gotNull, wantNull)
	}
}

func assertUserNotFound(t *testing.T, repo *UserRepository, id int64) {
	t.Helper()
	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) user = %+v, want nil", id, got)
	}
}

func assertExternalIdentityNotFound(t *testing.T, repo *ExternalIdentityRepository, provider, issuer, subject string) {
	t.Helper()
	got, err := repo.GetByProviderIssuerSubject(context.Background(), provider, issuer, subject)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByProviderIssuerSubject(%q, %q, %q) error = %v, want ErrNotFound", provider, issuer, subject, err)
	}
	if got != nil {
		t.Fatalf("GetByProviderIssuerSubject(%q, %q, %q) identity = %+v, want nil", provider, issuer, subject, got)
	}
}

func assertSessionNotFound(t *testing.T, repo *SessionRepository, tokenHash string) {
	t.Helper()
	got, err := repo.GetByTokenHash(context.Background(), tokenHash)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByTokenHash(%q) error = %v, want ErrNotFound", tokenHash, err)
	}
	if got != nil {
		t.Fatalf("GetByTokenHash(%q) session = %+v, want nil", tokenHash, got)
	}
}

func assertInvitationNotFound(t *testing.T, repo *InvitationRepository, tokenHash string) {
	t.Helper()
	got, err := repo.GetByTokenHash(context.Background(), tokenHash)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByTokenHash(%q) error = %v, want ErrNotFound", tokenHash, err)
	}
	if got != nil {
		t.Fatalf("GetByTokenHash(%q) invitation = %+v, want nil", tokenHash, got)
	}
}

func assertOIDCStateNotFound(t *testing.T, repo *OIDCAuthStateRepository, stateHash string) {
	t.Helper()
	got, err := repo.Consume(context.Background(), stateHash)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Consume(%q) error = %v, want ErrNotFound", stateHash, err)
	}
	if got != nil {
		t.Fatalf("Consume(%q) state = %+v, want nil", stateHash, got)
	}
}

func identityRepositoryRoot(t *testing.T) string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
}

func readIdentityContractFile(t *testing.T, path string) string {
	t.Helper()

	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(source)
}

// TestIdentityBootstrapRepository_RedeemInvitationIsAtomicUnderConcurrency
// spawns multiple goroutines redeeming the same invitation token with
// distinct session tokens and asserts that exactly one succeeds. This
// is the load-bearing concurrency proof for the redemption guard's
// "single source of truth" property: the WHERE clause on the UPDATE
// must reject all but one redeemer even when the pre-fetch sees the
// invitation as unredeemed in every goroutine's snapshot.
func TestIdentityBootstrapRepository_RedeemInvitationIsAtomicUnderConcurrency(t *testing.T) {
	runRepositoryContract(t, identityContractSlug, func(t *testing.T, database *DB) {
		cleanIdentityContractTables(t, database)
		t.Cleanup(func() {
			cleanIdentityContractTables(t, database)
		})

		ctx := context.Background()
		userRepo := NewUserRepository(database)
		bootstrapRepo := NewIdentityBootstrapRepository(database)
		invitationRepo := NewInvitationRepository(database)
		libraryRepo := NewLibraryRepository(database)
		membershipRepo := NewLibraryMembershipRepository(database)

		inviter := &models.User{
			DisplayName: "Contract Concurrency Inviter",
			Email:       identityContractPrefix + "concurrency-inviter@example.test",
		}
		if _, err := userRepo.Create(ctx, inviter); err != nil {
			t.Fatalf("Create(concurrency inviter) returned error: %v", err)
		}
		library := &models.Library{
			Name:            "Contract Concurrency Library",
			CreatedByUserID: &inviter.ID,
		}
		if _, err := libraryRepo.Create(ctx, library); err != nil {
			t.Fatalf("Create(concurrency library) returned error: %v", err)
		}

		farFuture := models.FromUnixMilli(4_102_444_800_000)
		invite := &models.Invitation{
			TargetEmail:     identityContractPrefix + "concurrency-redeemer@example.test",
			LibraryScope:    canonicalLibraryScope(library.ID),
			Role:            models.InvitationRoleReader,
			TokenHash:       mustIdentityContractInvitationHash(t, "concurrency-invite-token-hash"),
			ExpiresAt:       farFuture,
			CreatedByUserID: &inviter.ID,
		}
		if _, err := invitationRepo.Create(ctx, invite); err != nil {
			t.Fatalf("Create(concurrency invitation) returned error: %v", err)
		}

		// Baseline row counts so we can prove "exactly +1 user, +1 session"
		// holds for the entire concurrent fan-out.
		baselineUsers := countTableRows(t, database, "users")
		baselineSessions := countTableRows(t, database, "sessions")

		const goroutines = 8

		// Pre-hash all session tokens on the caller goroutine: HashSessionToken
		// is cheap but doing it inside the worker increases the window
		// between fetch and update, blunting the test. The runtime racing
		// scheduler still serializes the UPDATE.
		type attempt struct {
			user    *models.User
			session *models.Session
		}
		attempts := make([]attempt, goroutines)
		for i := 0; i < goroutines; i++ {
			attempts[i] = attempt{
				user: &models.User{
					DisplayName: "Contract Concurrency Redeemer",
					Email:       fmt.Sprintf("%sconcurrency-redeemer-%d@example.test", identityContractPrefix, i),
				},
				session: &models.Session{
					TokenHash: mustIdentityContractSessionHash(t, fmt.Sprintf("concurrency-session-%d-token-hash", i)),
					ExpiresAt: farFuture,
					UserAgent: "identity-contract-concurrency",
					IPAddress: "127.0.0.1",
				},
			}
		}

		results := make([]error, goroutines)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(goroutines)
		for i := 0; i < goroutines; i++ {
			i := i
			go func() {
				defer wg.Done()
				<-start
				_, err := bootstrapRepo.RedeemInvitation(
					ctx,
					invite.TokenHash,
					attempts[i].user,
					attempts[i].session,
					false,
					&inviter.ID,
				)
				results[i] = err
			}()
		}
		close(start)
		wg.Wait()

		successes := 0
		var winnerIndex = -1
		for i, err := range results {
			switch {
			case err == nil:
				successes++
				winnerIndex = i
			case errors.Is(err, ErrNotFound):
				// expected loser path
			default:
				t.Fatalf("redemption goroutine %d returned unexpected error: %v", i, err)
			}
		}
		if successes != 1 {
			t.Fatalf("concurrent redemption successes = %d, want exactly 1", successes)
		}
		if winnerIndex < 0 {
			t.Fatal("winnerIndex not recorded despite single success")
		}

		// Net delta MUST be exactly +1 user and +1 session — loser
		// transactions are required to roll back their inserts.
		afterUsers := countTableRows(t, database, "users")
		afterSessions := countTableRows(t, database, "sessions")
		if afterUsers-baselineUsers != 1 {
			t.Fatalf("users delta = %d, want 1 (rolled-back loser users committed?)", afterUsers-baselineUsers)
		}
		if afterSessions-baselineSessions != 1 {
			t.Fatalf("sessions delta = %d, want 1 (rolled-back loser sessions committed?)", afterSessions-baselineSessions)
		}
		if memberships, err := membershipRepo.ListByLibrary(ctx, library.ID); err != nil {
			t.Fatalf("ListByLibrary(concurrency library) returned error: %v", err)
		} else if len(memberships) != 1 {
			t.Fatalf("library memberships after concurrent redemption = %+v, want exactly one", memberships)
		}

		// Invitation must record exactly the winner.
		got, err := invitationRepo.GetByTokenHash(ctx, invite.TokenHash)
		if err != nil {
			t.Fatalf("GetByTokenHash(post-concurrency) returned error: %v", err)
		}
		if got.RedeemedAt == nil || got.RedeemedByUserID == nil {
			t.Fatalf("post-concurrency invitation not marked redeemed: %+v", got)
		}
		winner := attempts[winnerIndex]
		if winner.user.ID == 0 || *got.RedeemedByUserID != winner.user.ID {
			t.Fatalf("invitation.redeemed_by_user_id = %v, want winning user %d", got.RedeemedByUserID, winner.user.ID)
		}
		if winner.session.ID == 0 {
			t.Fatal("winner session ID not populated")
		}
	})
}

func countTableRows(t *testing.T, database *DB, table string) int {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM " + table)
	var count int
	//#nosec G701 -- query is test-owned with a fixed table literal and routed through the dialect placeholder rewriter
	if err := database.Reader().QueryRowContext(context.Background(), query).Scan(&count); err != nil {
		t.Fatalf("counting rows in %q: %v", table, err)
	}
	return count
}

func assertIdentitySQLiteTokenConstraint(t *testing.T, source, column, prefix string, hashLength int) {
	t.Helper()

	want := []string{
		"length(" + column + ") = " + strconv.Itoa(hashLength),
		"substr(" + column + ", 1, " + strconv.Itoa(len(prefix)) + ") = '" + prefix + "'",
		"substr(" + column + ", " + strconv.Itoa(len(prefix)+1) + ") NOT GLOB '*[^0-9a-f]*'",
	}
	for _, fragment := range want {
		if !strings.Contains(source, fragment) {
			t.Fatalf("identity migration must keep %s CHECK constraint aligned with model constants; missing %q", column, fragment)
		}
	}
}

func assertIdentityPostgresTokenConstraint(t *testing.T, source, column, prefix string, hashLength int) {
	t.Helper()

	want := column + " ~ '^" + prefix + "[0-9a-f]{" + strconv.Itoa(hashLength-len(prefix)) + "}$'"
	if !strings.Contains(source, want) {
		t.Fatalf("identity migration must keep %s CHECK constraint aligned with model constants; missing %q", column, want)
	}
}

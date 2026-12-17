package db

import (
	"context"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const identityPurgePrefix = "contract.purge."

func newIdentityPurgeDB(t *testing.T) *DB {
	t.Helper()

	database := newTestDB(t)
	if err := RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations() returned error: %v", err)
	}
	return database
}

func mustPurgeUser(t *testing.T, repo *UserRepository, label string) int64 {
	t.Helper()

	user := &models.User{
		DisplayName: identityPurgePrefix + label,
		Email:       identityPurgePrefix + label + "@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := repo.Create(context.Background(), user); err != nil {
		t.Fatalf("Create(user %q) returned error: %v", label, err)
	}
	return user.ID
}

func mustPurgeSessionHash(t *testing.T, label string) string {
	t.Helper()

	tokenHash, err := models.HashSessionToken(identityPurgePrefix + label)
	if err != nil {
		t.Fatalf("HashSessionToken(%q) returned error: %v", label, err)
	}
	return tokenHash
}

func mustPurgeInvitationHash(t *testing.T, label string) string {
	t.Helper()

	tokenHash, err := models.HashInvitationToken(identityPurgePrefix + label)
	if err != nil {
		t.Fatalf("HashInvitationToken(%q) returned error: %v", label, err)
	}
	return tokenHash
}

func mustPurgeOIDCStateHash(t *testing.T, label string) string {
	t.Helper()

	tokenHash, err := models.HashOIDCState(identityPurgePrefix + label)
	if err != nil {
		t.Fatalf("HashOIDCState(%q) returned error: %v", label, err)
	}
	return tokenHash
}

func TestOIDCAuthStateRepositoryDeleteExpired(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newIdentityPurgeDB(t)
	repo := NewOIDCAuthStateRepository(database)

	expired := &models.OIDCAuthState{
		StateHash:    mustPurgeOIDCStateHash(t, "oidc-expired-state"),
		NonceHash:    mustPurgeOIDCStateHash(t, "oidc-expired-nonce"),
		CodeVerifier: identityPurgePrefix + "oidc-expired-verifier",
		RedirectURI:  "https://app.example.test/auth/callback",
		ExpiresAt:    models.FromUnixMilli(1_000_000_000_000),
	}
	live := &models.OIDCAuthState{
		StateHash:    mustPurgeOIDCStateHash(t, "oidc-live-state"),
		NonceHash:    mustPurgeOIDCStateHash(t, "oidc-live-nonce"),
		CodeVerifier: identityPurgePrefix + "oidc-live-verifier",
		RedirectURI:  "https://app.example.test/auth/callback",
		ExpiresAt:    models.FromUnixMilli(4_102_444_800_000),
	}
	for _, s := range []*models.OIDCAuthState{expired, live} {
		if _, err := repo.Create(ctx, s); err != nil {
			t.Fatalf("Create(oidc state) returned error: %v", err)
		}
	}

	// Cutoff at exactly the expired row's expires_at: expires_at <= before is
	// inclusive, so the expired row goes and the live row survives.
	deleted, err := repo.DeleteExpired(ctx, models.FromUnixMilli(1_000_000_000_000))
	if err != nil {
		t.Fatalf("DeleteExpired returned error: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("DeleteExpired count = %d, want 1", deleted)
	}
	if _, err := repo.Consume(ctx, live.StateHash); err != nil {
		t.Fatalf("live OIDC state should survive purge, Consume error: %v", err)
	}
	assertOIDCStateNotFound(t, repo, expired.StateHash)
}

func TestSessionRepositoryDeleteTerminalBefore(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newIdentityPurgeDB(t)
	userRepo := NewUserRepository(database)
	repo := NewSessionRepository(database)
	userID := mustPurgeUser(t, userRepo, "session-owner")

	const (
		oldMs    = 1_000_000_000_000
		recentMs = 4_102_444_800_000
		cutoffMs = 2_000_000_000_000
	)
	old := models.FromUnixMilli(oldMs)
	recent := models.FromUnixMilli(recentMs)

	active := &models.Session{
		TokenHash: mustPurgeSessionHash(t, "session-active"),
		UserID:    userID,
		ExpiresAt: recent,
	}
	revokedRecent := &models.Session{
		TokenHash: mustPurgeSessionHash(t, "session-revoked-recent"),
		UserID:    userID,
		ExpiresAt: recent,
		RevokedAt: &recent,
	}
	revokedOld := &models.Session{
		TokenHash: mustPurgeSessionHash(t, "session-revoked-old"),
		UserID:    userID,
		ExpiresAt: recent,
		RevokedAt: &old,
	}
	// COALESCE-precedence (survive direction): an old expires_at is masked by
	// a recent revoked_at, so this row survives — the symmetric counterpart of
	// revokedOld (which is deleted because both are old).
	revokedRecentExpiredOld := &models.Session{
		TokenHash: mustPurgeSessionHash(t, "session-revoked-recent-expired-old"),
		UserID:    userID,
		ExpiresAt: old,
		RevokedAt: &recent,
	}
	expiredOld := &models.Session{
		TokenHash: mustPurgeSessionHash(t, "session-expired-old"),
		UserID:    userID,
		ExpiresAt: old,
	}
	for _, s := range []*models.Session{active, revokedRecent, revokedOld, revokedRecentExpiredOld, expiredOld} {
		if _, err := repo.Create(ctx, s); err != nil {
			t.Fatalf("Create(session %q) returned error: %v", s.TokenHash, err)
		}
	}

	deleted, err := repo.DeleteTerminalBefore(ctx, models.FromUnixMilli(cutoffMs))
	if err != nil {
		t.Fatalf("DeleteTerminalBefore returned error: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("DeleteTerminalBefore count = %d, want 2 (revoked-old + expired-old)", deleted)
	}

	survivors := []*models.Session{active, revokedRecent, revokedRecentExpiredOld}
	for _, s := range survivors {
		if _, err := repo.GetByTokenHash(ctx, s.TokenHash); err != nil {
			t.Fatalf("session %q should survive purge, GetByTokenHash error: %v", s.TokenHash, err)
		}
	}
	for _, s := range []*models.Session{revokedOld, expiredOld} {
		if _, err := repo.GetByTokenHash(ctx, s.TokenHash); err != ErrNotFound {
			t.Fatalf("session %q should be purged, GetByTokenHash error = %v, want ErrNotFound", s.TokenHash, err)
		}
	}
}

func TestInvitationRepositoryDeleteTerminalBefore(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newIdentityPurgeDB(t)
	userRepo := NewUserRepository(database)
	repo := NewInvitationRepository(database)
	userID := mustPurgeUser(t, userRepo, "invite-creator")

	const (
		oldMs    = 1_000_000_000_000
		recentMs = 4_102_444_800_000
		cutoffMs = 2_000_000_000_000
	)
	old := models.FromUnixMilli(oldMs)
	recent := models.FromUnixMilli(recentMs)

	pending := &models.Invitation{
		TargetEmail: identityPurgePrefix + "pending@example.test",
		Role:        models.InvitationRoleReader,
		TokenHash:   mustPurgeInvitationHash(t, "invite-pending"),
		ExpiresAt:   recent,
	}
	redeemedRecent := &models.Invitation{
		TargetEmail:      identityPurgePrefix + "redeemed-recent@example.test",
		Role:             models.InvitationRoleReader,
		TokenHash:        mustPurgeInvitationHash(t, "invite-redeemed-recent"),
		ExpiresAt:        recent,
		RedeemedAt:       &recent,
		RedeemedByUserID: &userID,
	}
	redeemedOld := &models.Invitation{
		TargetEmail:      identityPurgePrefix + "redeemed-old@example.test",
		Role:             models.InvitationRoleReader,
		TokenHash:        mustPurgeInvitationHash(t, "invite-redeemed-old"),
		ExpiresAt:        recent,
		RedeemedAt:       &old,
		RedeemedByUserID: &userID,
	}
	revokedOld := &models.Invitation{
		TargetEmail: identityPurgePrefix + "revoked-old@example.test",
		Role:        models.InvitationRoleReader,
		TokenHash:   mustPurgeInvitationHash(t, "invite-revoked-old"),
		ExpiresAt:   recent,
		RevokedAt:   &old,
	}
	// COALESCE-precedence (survive direction): an old expires_at is masked by
	// a recent revoked_at, so this row survives — the symmetric counterpart of
	// revokedOld (which is deleted because both are old).
	revokedRecentExpiredOld := &models.Invitation{
		TargetEmail: identityPurgePrefix + "revoked-recent-expired-old@example.test",
		Role:        models.InvitationRoleReader,
		TokenHash:   mustPurgeInvitationHash(t, "invite-revoked-recent-expired-old"),
		ExpiresAt:   old,
		RevokedAt:   &recent,
	}
	expiredOld := &models.Invitation{
		TargetEmail: identityPurgePrefix + "expired-old@example.test",
		Role:        models.InvitationRoleReader,
		TokenHash:   mustPurgeInvitationHash(t, "invite-expired-old"),
		ExpiresAt:   old,
	}
	for _, inv := range []*models.Invitation{pending, redeemedRecent, redeemedOld, revokedOld, revokedRecentExpiredOld, expiredOld} {
		if _, err := repo.Create(ctx, inv); err != nil {
			t.Fatalf("Create(invitation %q) returned error: %v", inv.TokenHash, err)
		}
	}

	deleted, err := repo.DeleteTerminalBefore(ctx, models.FromUnixMilli(cutoffMs))
	if err != nil {
		t.Fatalf("DeleteTerminalBefore returned error: %v", err)
	}
	if deleted != 3 {
		t.Fatalf("DeleteTerminalBefore count = %d, want 3 (redeemed-old + revoked-old + expired-old)", deleted)
	}

	for _, inv := range []*models.Invitation{pending, redeemedRecent, revokedRecentExpiredOld} {
		if _, err := repo.GetByTokenHash(ctx, inv.TokenHash); err != nil {
			t.Fatalf("invitation %q should survive purge, GetByTokenHash error: %v", inv.TokenHash, err)
		}
	}
	for _, inv := range []*models.Invitation{redeemedOld, revokedOld, expiredOld} {
		if _, err := repo.GetByTokenHash(ctx, inv.TokenHash); err != ErrNotFound {
			t.Fatalf("invitation %q should be purged, GetByTokenHash error = %v, want ErrNotFound", inv.TokenHash, err)
		}
	}
}

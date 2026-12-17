package services

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// bumpSessionExpiry forces a session's expires_at forward via SQL so a test
// can isolate the absolute-cap branch (active session, clock past the cap).
func bumpSessionExpiry(t *testing.T, database *db.DB, sessionID int64, expiresAt models.UnixTime) {
	t.Helper()
	q := database.Dialect().RewritePlaceholders(`UPDATE sessions SET expires_at = ?, updated_at = ? WHERE id = ?`)
	if _, err := database.Writer().ExecContext(context.Background(), q, expiresAt, expiresAt, sessionID); err != nil {
		t.Fatalf("bumping session expiry: %v", err)
	}
}

// bootstrapRefreshPrincipal bootstraps a first admin with a deterministic
// session token and clock, returning the issued principal, the raw bearer
// token, and the service for follow-up refresh/reuse exercises. The clock is
// pinned so absolute-lifetime and sliding-window arithmetic is exact.
func bootstrapRefreshPrincipal(t *testing.T, svc *IdentityService, now models.UnixTime, token string) *BootstrapAdminResult {
	t.Helper()
	svc.now = func() models.UnixTime { return now }
	svc.token = func() (string, error) { return token, nil }
	result, err := svc.BootstrapFirstAdmin(context.Background(), BootstrapAdminInput{
		DisplayName: "Refresh Test Admin",
		UserAgent:   "bootstrap-agent",
		IPAddress:   "203.0.113.10",
	})
	if err != nil {
		t.Fatalf("BootstrapFirstAdmin returned error: %v", err)
	}
	return result
}

func TestIdentityServiceRefreshSessionRotatesAndCapsExpiry(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, database := newTestIdentityServiceWithDB(t)

	createdAt := models.FromUnixMilli(1_700_000_000_000)
	bootstrap := bootstrapRefreshPrincipal(t, svc, createdAt, "refresh-rotate-bootstrap-token")

	// Refresh well inside the absolute lifetime (and inside the current
	// session's sliding window): the sliding window applies in full, so the
	// new expiry is now + sessionTTL (< absolute cap).
	refreshAt := models.UnixTime{Time: createdAt.Time.Add(sessionTTL / 2)}
	svc.now = func() models.UnixTime { return refreshAt }
	svc.token = func() (string, error) { return "refresh-rotate-successor-token", nil }

	result, err := svc.RefreshSession(ctx, &bootstrap.Principal, RefreshSessionInput{
		UserAgent: "refresh-agent",
		IPAddress: "203.0.113.11",
	})
	if err != nil {
		t.Fatalf("RefreshSession returned error: %v", err)
	}
	if result.SessionToken != "refresh-rotate-successor-token" {
		t.Fatalf("SessionToken = %q, want refresh-rotate-successor-token", result.SessionToken)
	}
	if result.Principal.Session.ID == bootstrap.Principal.Session.ID {
		t.Fatalf("successor session ID = %d, want a fresh id distinct from %d",
			result.Principal.Session.ID, bootstrap.Principal.Session.ID)
	}
	if result.Principal.User.ID != bootstrap.Principal.User.ID {
		t.Fatalf("successor user ID = %d, want %d", result.Principal.User.ID, bootstrap.Principal.User.ID)
	}
	if !result.Principal.InstanceAdmin {
		t.Fatal("successor InstanceAdmin = false, want true (admin principal preserved)")
	}
	if result.Principal.Session.UserAgent != "refresh-agent" {
		t.Fatalf("successor UserAgent = %q, want refresh-agent", result.Principal.Session.UserAgent)
	}

	wantExpiry := refreshAt.Time.Add(sessionTTL)
	if !result.Principal.Session.ExpiresAt.Time.Equal(wantExpiry) {
		t.Fatalf("successor ExpiresAt = %v, want now+sessionTTL %v", result.Principal.Session.ExpiresAt.Time, wantExpiry)
	}
	if result.Principal.Session.AbsoluteExpiresAt == nil {
		t.Fatal("successor AbsoluteExpiresAt = nil, want inherited absolute cap")
	}
	wantAbsolute := createdAt.Time.Add(sessionMaxLifetime)
	if !result.Principal.Session.AbsoluteExpiresAt.Time.Equal(wantAbsolute) {
		t.Fatalf("successor AbsoluteExpiresAt = %v, want inherited %v",
			result.Principal.Session.AbsoluteExpiresAt.Time, wantAbsolute)
	}

	// The original session is now revoked.
	original, err := db.NewSessionRepository(database).GetByID(ctx, bootstrap.Principal.Session.ID)
	if err != nil {
		t.Fatalf("GetByID(original) returned error: %v", err)
	}
	if original.RevokedAt == nil {
		t.Fatal("original session RevokedAt = nil, want revoked after refresh")
	}
}

func TestIdentityServiceRefreshSessionPreservesBearerOnPrincipalReadFailure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, database := newTestIdentityServiceWithDB(t)
	bootstrap := bootstrapRefreshPrincipal(t, svc, models.Now(), "refresh-reader-bootstrap")
	libraries := db.NewLibraryRepository(database)
	memberships := db.NewLibraryMembershipRepository(database)
	svc.WithLibraries(libraries).WithMemberships(memberships)
	library := &models.Library{Name: "Reader library"}
	if _, err := libraries.Create(ctx, library); err != nil {
		t.Fatal(err)
	}
	svc.token = func() (string, error) { return "refresh-reader-invitation", nil }
	invite, err := svc.CreateInvitation(ctx, CreateInvitationInput{
		Label:        "Invited Reader",
		Role:         models.InvitationRoleReader,
		LibraryScope: models.FormatLibraryScope(library.ID),
		CreatedByID:  bootstrap.Principal.User.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.token = func() (string, error) { return "refresh-reader-original", nil }
	reader, err := svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: invite.InvitationToken})
	if err != nil {
		t.Fatal(err)
	}
	current, err := svc.AuthenticateBearerToken(ctx, reader.SessionToken)
	if err != nil {
		t.Fatal(err)
	}

	unavailable := newTestIdentityDB(t)
	if err := unavailable.Reader().Close(); err != nil {
		t.Fatal(err)
	}
	svc.WithMemberships(db.NewLibraryMembershipRepository(unavailable))
	svc.token = func() (string, error) { return "refresh-reader-successor", nil }
	result, err := svc.RefreshSession(ctx, current, RefreshSessionInput{})
	if result != nil || !errors.Is(err, ErrSessionRefreshNotStarted) || !strings.Contains(err.Error(), "loading library memberships") {
		t.Fatalf("RefreshSession with unavailable memberships returned result=%+v, err=%v, want membership read failure", result, err)
	}

	svc.WithMemberships(memberships)
	current, err = svc.AuthenticateBearerToken(ctx, reader.SessionToken)
	if err != nil {
		t.Fatalf("original bearer after failed refresh: %v", err)
	}
	refreshed, err := svc.RefreshSession(ctx, current, RefreshSessionInput{})
	if err != nil {
		t.Fatalf("retrying refresh: %v", err)
	}
	wantRoles := map[int64]string{library.ID: models.InvitationRoleReader}
	if refreshed.Principal.InstanceAdmin || !maps.Equal(refreshed.Principal.LibraryRoles, wantRoles) {
		t.Fatalf("refreshed principal admin=%t, roles=%v, want reader roles %v",
			refreshed.Principal.InstanceAdmin, refreshed.Principal.LibraryRoles, wantRoles)
	}
	active, err := svc.AuthenticateBearerToken(ctx, refreshed.SessionToken)
	if err != nil {
		t.Fatalf("authenticating refreshed bearer: %v", err)
	}
	if active.Session.ID != refreshed.Principal.Session.ID || !maps.Equal(active.LibraryRoles, wantRoles) {
		t.Fatalf("active session=%d, roles=%v, want session=%d and roles=%v",
			active.Session.ID, active.LibraryRoles, refreshed.Principal.Session.ID, wantRoles)
	}

	audit := db.NewAuditEventRepository(database)
	events, total, err := audit.List(ctx, db.AuditEventListFilter{
		EventType:   models.AuditEventSessionRefreshed,
		ActorUserID: current.User.ID,
	})
	if err != nil || total != 1 || len(events) != 1 {
		t.Fatalf("refresh audit events=%d, total=%d, err=%v, want one successful rotation", len(events), total, err)
	}

	membership, err := memberships.Get(ctx, library.ID, current.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	now := svc.now()
	membership.Role = models.InvitationRoleRevoked
	membership.RevokedAt = &now
	if err := memberships.Upsert(ctx, membership); err != nil {
		t.Fatal(err)
	}
	active, err = svc.AuthenticateBearerToken(ctx, refreshed.SessionToken)
	if err != nil {
		t.Fatalf("authenticating refreshed bearer after membership revocation: %v", err)
	}
	if len(active.LibraryRoles) != 0 {
		t.Fatalf("revoked reader still has library roles %v", active.LibraryRoles)
	}
}

func TestIdentityServiceRefreshSessionClampsToAbsoluteCap(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, database := newTestIdentityServiceWithDB(t)

	createdAt := models.FromUnixMilli(1_700_000_000_000)
	bootstrap := bootstrapRefreshPrincipal(t, svc, createdAt, "refresh-clamp-bootstrap-token")

	// Refresh near the absolute cap: now + sessionTTL would exceed the
	// absolute cap, so the successor expiry is clamped to the cap. Bump the
	// session's own expiry forward so it is still active that late in the
	// absolute lifetime (a real client would have refreshed along the way).
	absolute := createdAt.Time.Add(sessionMaxLifetime)
	refreshAt := models.UnixTime{Time: absolute.Add(-1 * sessionTTL / 2)}
	bumpSessionExpiry(t, database, bootstrap.Principal.Session.ID, *bootstrap.Principal.Session.AbsoluteExpiresAt)
	svc.now = func() models.UnixTime { return refreshAt }
	svc.token = func() (string, error) { return "refresh-clamp-successor-token", nil }

	result, err := svc.RefreshSession(ctx, &bootstrap.Principal, RefreshSessionInput{})
	if err != nil {
		t.Fatalf("RefreshSession returned error: %v", err)
	}
	if result.Principal.Session.ExpiresAt.Time.After(absolute) {
		t.Fatalf("successor ExpiresAt = %v, must not exceed absolute cap %v",
			result.Principal.Session.ExpiresAt.Time, absolute)
	}
	if !result.Principal.Session.ExpiresAt.Time.Equal(absolute) {
		t.Fatalf("successor ExpiresAt = %v, want clamped to absolute cap %v",
			result.Principal.Session.ExpiresAt.Time, absolute)
	}
}

func TestIdentityServiceRefreshSessionNonRefreshableRecoverySession(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc := newTestIdentityService(t)

	createdAt := models.FromUnixMilli(1_700_000_000_000)
	// Bootstrap an admin so a recovery session can be issued for it.
	bootstrapRefreshPrincipal(t, svc, createdAt, "recovery-bootstrap-token")

	svc.now = func() models.UnixTime { return createdAt }
	svc.token = func() (string, error) { return "recovery-session-token", nil }
	recovery, err := svc.CreateRecoverySession(ctx, RecoverySessionInput{})
	if err != nil {
		t.Fatalf("CreateRecoverySession returned error: %v", err)
	}
	// Recovery sessions deliberately have nil AbsoluteExpiresAt.
	if recovery.Principal.Session.AbsoluteExpiresAt != nil {
		t.Fatalf("recovery session AbsoluteExpiresAt = %v, want nil (non-refreshable)",
			*recovery.Principal.Session.AbsoluteExpiresAt)
	}

	// Refresh inside the recovery TTL so the only blocker is non-refreshability.
	svc.now = func() models.UnixTime { return models.UnixTime{Time: createdAt.Time.Add(recoverySessionTTL / 2)} }
	svc.token = func() (string, error) { return "recovery-refresh-attempt-token", nil }
	result, err := svc.RefreshSession(ctx, &recovery.Principal, RefreshSessionInput{})
	if result != nil || !errors.Is(err, ErrSessionNotRefreshable) {
		t.Fatalf("RefreshSession(recovery) result=%+v err=%v, want ErrSessionNotRefreshable", result, err)
	}
}

func TestIdentityServiceRefreshSessionRejectsTerminalAndMissingSessions(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("nil principal", func(t *testing.T) {
		t.Parallel()
		svc := newTestIdentityService(t)
		if _, err := svc.RefreshSession(ctx, nil, RefreshSessionInput{}); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("RefreshSession(nil) err = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("revoked session", func(t *testing.T) {
		t.Parallel()
		svc := newTestIdentityService(t)
		createdAt := models.FromUnixMilli(1_700_000_000_000)
		bootstrap := bootstrapRefreshPrincipal(t, svc, createdAt, "refresh-revoked-bootstrap-token")

		if err := svc.LogoutPrincipal(ctx, &bootstrap.Principal); err != nil {
			t.Fatalf("LogoutPrincipal returned error: %v", err)
		}
		svc.now = func() models.UnixTime { return models.UnixTime{Time: createdAt.Time.Add(sessionTTL)} }
		if _, err := svc.RefreshSession(ctx, &bootstrap.Principal, RefreshSessionInput{}); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("RefreshSession(revoked) err = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("expired session", func(t *testing.T) {
		t.Parallel()
		svc := newTestIdentityService(t)
		createdAt := models.FromUnixMilli(1_700_000_000_000)
		bootstrap := bootstrapRefreshPrincipal(t, svc, createdAt, "refresh-expired-bootstrap-token")

		// Past the per-session sliding window but inside the absolute cap;
		// the session simply expired and must force a full re-auth.
		svc.now = func() models.UnixTime { return models.UnixTime{Time: createdAt.Time.Add(sessionTTL + 1)} }
		if _, err := svc.RefreshSession(ctx, &bootstrap.Principal, RefreshSessionInput{}); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("RefreshSession(expired) err = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("past absolute cap", func(t *testing.T) {
		t.Parallel()
		svc, database := newTestIdentityServiceWithDB(t)
		createdAt := models.FromUnixMilli(1_700_000_000_000)
		bootstrap := bootstrapRefreshPrincipal(t, svc, createdAt, "refresh-absolute-bootstrap-token")

		// Force the persisted session expiry forward so it is still active at
		// a clock past the absolute cap, isolating the absolute-cap branch.
		future := models.UnixTime{Time: createdAt.Time.Add(sessionMaxLifetime + sessionTTL)}
		bumpSessionExpiry(t, database, bootstrap.Principal.Session.ID, future)

		svc.now = func() models.UnixTime { return models.UnixTime{Time: createdAt.Time.Add(sessionMaxLifetime + 1)} }
		if _, err := svc.RefreshSession(ctx, &bootstrap.Principal, RefreshSessionInput{}); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("RefreshSession(past absolute cap) err = %v, want ErrUnauthenticated", err)
		}
	})
}

// TestIdentityServiceAuthenticateBearerTokenReuseDetectionCollapsesFamily
// exercises the reuse-detection contract: after a refresh rotates the
// session, replaying the now-revoked predecessor token must (a) authenticate
// as unauthenticated AND (b) collapse the whole rotation family, so the
// freshly issued successor is also revoked.
func TestIdentityServiceAuthenticateBearerTokenReuseDetectionCollapsesFamily(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, database := newTestIdentityServiceWithDB(t)

	createdAt := models.FromUnixMilli(1_700_000_000_000)
	bootstrap := bootstrapRefreshPrincipal(t, svc, createdAt, "reuse-original-token")

	refreshAt := models.UnixTime{Time: createdAt.Time.Add(sessionTTL / 2)}
	svc.now = func() models.UnixTime { return refreshAt }
	svc.token = func() (string, error) { return "reuse-successor-token", nil }
	refreshed, err := svc.RefreshSession(ctx, &bootstrap.Principal, RefreshSessionInput{})
	if err != nil {
		t.Fatalf("RefreshSession returned error: %v", err)
	}

	// Successor authenticates fine immediately after refresh.
	if _, err := svc.AuthenticateBearerToken(ctx, "reuse-successor-token"); err != nil {
		t.Fatalf("AuthenticateBearerToken(successor) returned error: %v", err)
	}

	// Replay the superseded predecessor token: reuse detection fires.
	if _, err := svc.AuthenticateBearerToken(ctx, "reuse-original-token"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("AuthenticateBearerToken(replayed predecessor) err = %v, want ErrUnauthenticated", err)
	}

	// The whole family is now dead: the previously valid successor is revoked.
	if _, err := svc.AuthenticateBearerToken(ctx, "reuse-successor-token"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("AuthenticateBearerToken(successor after reuse) err = %v, want ErrUnauthenticated (family collapsed)", err)
	}

	// Confirm at the repository level that the successor row is revoked.
	successor, err := db.NewSessionRepository(database).GetByID(ctx, refreshed.Principal.Session.ID)
	if err != nil {
		t.Fatalf("GetByID(successor) returned error: %v", err)
	}
	if successor.RevokedAt == nil {
		t.Fatal("successor RevokedAt = nil, want revoked after family collapse")
	}
}

// TestIdentityServiceRefreshMultiGenerationLineageCollapsesEntireFamily walks a
// session through THREE generations of rotation (gen-0 → gen-1 → gen-2) and
// proves two load-bearing invariants the single-refresh tests do not exercise:
//
//  1. Lineage stays FLAT: every successor records the ORIGINAL gen-0 root as its
//     lineage_id (via `if current.LineageID != nil { lineageRoot = *current.LineageID }`),
//     NOT its immediate gen-1 parent. A tree-shaped lineage would break the
//     COALESCE-on-family-root reuse-detection revoke.
//  2. Replaying ANY mid-lineage revoked token (here gen-1) collapses the WHOLE
//     family — gen-0, gen-1, AND gen-2 — not just the replayed generation.
func TestIdentityServiceRefreshMultiGenerationLineageCollapsesEntireFamily(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, database := newTestIdentityServiceWithDB(t)
	sessionRepo := db.NewSessionRepository(database)

	// gen-0: bootstrap the original refreshable session.
	createdAt := models.FromUnixMilli(1_700_000_000_000)
	bootstrap := bootstrapRefreshPrincipal(t, svc, createdAt, "multigen-gen0-token")
	gen0ID := bootstrap.Principal.Session.ID

	// gen-0 is a self-root: its persisted lineage_id is nil.
	gen0Row, err := sessionRepo.GetByID(ctx, gen0ID)
	if err != nil {
		t.Fatalf("GetByID(gen-0) returned error: %v", err)
	}
	if gen0Row.LineageID != nil {
		t.Fatalf("gen-0 LineageID = %v, want nil (self-root)", *gen0Row.LineageID)
	}

	// gen-1: refresh gen-0. Refresh inside the sliding window so it succeeds.
	refreshAt1 := models.UnixTime{Time: createdAt.Time.Add(sessionTTL / 2)}
	svc.now = func() models.UnixTime { return refreshAt1 }
	svc.token = func() (string, error) { return "multigen-gen1-token", nil }
	gen1, err := svc.RefreshSession(ctx, &bootstrap.Principal, RefreshSessionInput{})
	if err != nil {
		t.Fatalf("RefreshSession(gen-0 -> gen-1) returned error: %v", err)
	}
	gen1ID := gen1.Principal.Session.ID

	gen1Row, err := sessionRepo.GetByID(ctx, gen1ID)
	if err != nil {
		t.Fatalf("GetByID(gen-1) returned error: %v", err)
	}
	if gen1Row.LineageID == nil || *gen1Row.LineageID != gen0ID {
		t.Fatalf("gen-1 LineageID = %v, want original root %d", gen1Row.LineageID, gen0ID)
	}

	// gen-2: refresh gen-1. Lineage must still point at the ORIGINAL gen-0 root,
	// NOT at gen-1 (the immediate parent) — this is the flat-lineage branch.
	refreshAt2 := models.UnixTime{Time: createdAt.Time.Add(sessionTTL)}
	svc.now = func() models.UnixTime { return refreshAt2 }
	svc.token = func() (string, error) { return "multigen-gen2-token", nil }
	gen2, err := svc.RefreshSession(ctx, &gen1.Principal, RefreshSessionInput{})
	if err != nil {
		t.Fatalf("RefreshSession(gen-1 -> gen-2) returned error: %v", err)
	}
	gen2ID := gen2.Principal.Session.ID

	gen2Row, err := sessionRepo.GetByID(ctx, gen2ID)
	if err != nil {
		t.Fatalf("GetByID(gen-2) returned error: %v", err)
	}
	if gen2Row.LineageID == nil || *gen2Row.LineageID != gen0ID {
		t.Fatalf("gen-2 LineageID = %v, want original root %d (flat lineage, NOT gen-1 %d)",
			gen2Row.LineageID, gen0ID, gen1ID)
	}

	// Sanity: the three generations are distinct rows.
	if gen0ID == gen1ID || gen1ID == gen2ID || gen0ID == gen2ID {
		t.Fatalf("generation ids must be distinct: gen0=%d gen1=%d gen2=%d", gen0ID, gen1ID, gen2ID)
	}

	// Replay the gen-1 RAW token: a revoked, MID-lineage credential. Reuse
	// detection must fire and collapse the whole family.
	if _, err := svc.AuthenticateBearerToken(ctx, "multigen-gen1-token"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("AuthenticateBearerToken(replayed gen-1 mid-lineage token) err = %v, want ErrUnauthenticated", err)
	}

	// The ENTIRE family is now revoked: gen-0, gen-1, AND gen-2.
	for _, gen := range []struct {
		label string
		id    int64
	}{
		{"gen-0", gen0ID},
		{"gen-1", gen1ID},
		{"gen-2", gen2ID},
	} {
		row, err := sessionRepo.GetByID(ctx, gen.id)
		if err != nil {
			t.Fatalf("GetByID(%s) returned error: %v", gen.label, err)
		}
		if row.RevokedAt == nil {
			t.Fatalf("%s RevokedAt = nil, want revoked after mid-lineage reuse collapsed the family", gen.label)
		}
	}
}

package services

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

func TestIdentityServiceCreateInvitationValidationUsesRequestFieldNames(t *testing.T) {
	t.Parallel()

	svc := newTestIdentityService(t)
	_, err := svc.CreateInvitation(context.Background(), CreateInvitationInput{
		TargetEmail:  "not-email",
		LibraryScope: "library:main",
		Role:         models.InvitationRoleReader,
	})
	if err == nil {
		t.Fatal("CreateInvitation() error = nil, want validation error")
	}
	var valErr *ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("CreateInvitation() error type = %T, want *ValidationError", err)
	}
	if valErr.Field != "targetEmail" {
		t.Fatalf("validation field = %q, want targetEmail", valErr.Field)
	}
	if err.Error() != "targetEmail: must be a valid email address" {
		t.Fatalf("validation message = %q, want targetEmail-specific email validation", err.Error())
	}
}

func TestIdentityServiceInvitationOutputsExcludeTokenVerifierMaterial(t *testing.T) {
	t.Parallel()

	svc := newTestIdentityService(t)
	svc.token = func() (string, error) {
		return "raw-invitation-token", nil
	}

	result, err := svc.CreateInvitation(context.Background(), CreateInvitationInput{
		TargetEmail:  "reader@example.test",
		LibraryScope: "library:main",
		Role:         models.InvitationRoleReader,
	})
	if err != nil {
		t.Fatalf("CreateInvitation() returned error: %v", err)
	}
	assertInvitationViewHasNoTokenHashField(t, result.Invitation)

	invitations, total, err := svc.ListInvitations(context.Background(), 10, 0)
	if err != nil {
		t.Fatalf("ListInvitations() returned error: %v", err)
	}
	if total != 1 || len(invitations) != 1 {
		t.Fatalf("ListInvitations() total=%d len=%d, want total=1 len=1", total, len(invitations))
	}
	assertInvitationViewHasNoTokenHashField(t, invitations[0])
	if invitations[0].ID != result.Invitation.ID {
		t.Fatalf("listed invitation ID = %d, want created ID %d", invitations[0].ID, result.Invitation.ID)
	}
}

func TestIdentityServiceAuthPrincipalOutputsExcludeTokenVerifierMaterial(t *testing.T) {
	t.Parallel()

	svc := newTestIdentityService(t)
	svc.token = func() (string, error) {
		return "raw-session-token", nil
	}

	result, err := svc.BootstrapFirstAdmin(context.Background(), BootstrapAdminInput{
		DisplayName: "Admin",
	})
	if err != nil {
		t.Fatalf("BootstrapFirstAdmin() returned error: %v", err)
	}
	assertNoVerifierFieldNames(t, result.Principal)
	assertNoVerifierFieldNames(t, result.Principal.Session)

	principal, err := svc.AuthenticateBearerToken(context.Background(), result.SessionToken)
	if err != nil {
		t.Fatalf("AuthenticateBearerToken() returned error: %v", err)
	}
	assertNoVerifierFieldNames(t, *principal)
	assertNoVerifierFieldNames(t, principal.Session)

	if err := svc.LogoutPrincipal(context.Background(), principal); err != nil {
		t.Fatalf("LogoutPrincipal() returned error: %v", err)
	}
}

func assertInvitationViewHasNoTokenHashField(t *testing.T, invitation InvitationView) {
	t.Helper()
	assertNoVerifierFieldNames(t, invitation)
}

func assertNoVerifierFieldNames(t *testing.T, value any) {
	t.Helper()
	valueType := reflect.TypeOf(value)
	for i := 0; i < valueType.NumField(); i++ {
		field := valueType.Field(i)
		if strings.Contains(strings.ToLower(field.Name), "tokenhash") {
			t.Fatalf("%T must not expose token verifier field %q", value, field.Name)
		}
	}
}

func TestIdentityServiceRedeemInvitation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	type setup struct {
		svc                  *IdentityService
		database             *db.DB
		inviterID            int64
		issuedRawInviteToken func(role, label, scope, target string) string
	}

	newSetup := func(t *testing.T, sessionToken string) *setup {
		t.Helper()
		database := newTestIdentityDB(t)
		svc := NewIdentityService(
			db.NewIdentityBootstrapRepository(database),
			db.NewUserRepository(database),
			db.NewSessionRepository(database),
			db.NewInstanceAdminRepository(database),
			db.NewInvitationRepository(database),
		)
		// Bootstrap an inviter so invitation rows can reference a creator.
		svc.token = func() (string, error) { return "bootstrap-token-for-redeem-tests", nil }
		bootstrap, err := svc.BootstrapFirstAdmin(ctx, BootstrapAdminInput{DisplayName: "Redeem Test Bootstrap"})
		if err != nil {
			t.Fatalf("BootstrapFirstAdmin returned error: %v", err)
		}
		inviterID := bootstrap.Principal.User.ID
		issued := 0
		issuedTokens := map[string]struct{}{}
		issueFn := func(role, label, scope, target string) string {
			issued++
			scopeKey := scope
			if scopeKey == "" {
				scopeKey = "any"
			}
			raw := "raw-invitation-token-" + role + "-" + label + "-" + scopeKey
			if _, dup := issuedTokens[raw]; dup {
				raw = raw + "-" + sessionToken
			}
			issuedTokens[raw] = struct{}{}
			svc.token = func() (string, error) { return raw, nil }
			input := CreateInvitationInput{
				TargetEmail:  target,
				Label:        label,
				LibraryScope: scope,
				Role:         role,
				CreatedByID:  inviterID,
			}
			result, err := svc.CreateInvitation(ctx, input)
			if err != nil {
				t.Fatalf("CreateInvitation(role=%q) returned error: %v", role, err)
			}
			return result.InvitationToken
		}
		// Re-arm token generator for redemption sessions.
		svc.token = func() (string, error) { return sessionToken, nil }
		return &setup{svc: svc, database: database, inviterID: inviterID, issuedRawInviteToken: issueFn}
	}

	t.Run("happy library role", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-library-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Library Invitee", "library:main", "")
		s.svc.token = func() (string, error) { return "redeem-library-session", nil }
		result, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{
			InvitationToken: rawInvite,
			DisplayName:     "Library User",
			Email:           "library-user@example.test",
			UserAgent:       "redeem-library-test",
			IPAddress:       "127.0.0.1",
		})
		if err != nil {
			t.Fatalf("RedeemInvitation returned error: %v", err)
		}
		if result.SessionToken != "redeem-library-session" {
			t.Fatalf("SessionToken = %q, want %q", result.SessionToken, "redeem-library-session")
		}
		if result.Principal.InstanceAdmin {
			t.Fatal("InstanceAdmin = true, want false for library role")
		}
		if result.Principal.User.DisplayName != "Library User" {
			t.Fatalf("DisplayName = %q, want Library User", result.Principal.User.DisplayName)
		}
		if result.Principal.User.Email != "library-user@example.test" {
			t.Fatalf("Email = %q, want library-user@example.test", result.Principal.User.Email)
		}
		if result.Principal.User.Status != models.UserStatusActive {
			t.Fatalf("Status = %q, want active", result.Principal.User.Status)
		}
		if result.Principal.Session.UserAgent != "redeem-library-test" {
			t.Fatalf("Session UserAgent = %q, want redeem-library-test", result.Principal.Session.UserAgent)
		}
	})

	t.Run("happy override display name", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-override-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleContributor, "Stored Label", "library:override", "")
		s.svc.token = func() (string, error) { return "redeem-override-session", nil }
		result, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{
			InvitationToken: rawInvite,
			DisplayName:     "   Override Name   ",
		})
		if err != nil {
			t.Fatalf("RedeemInvitation returned error: %v", err)
		}
		if result.Principal.User.DisplayName != "Override Name" {
			t.Fatalf("DisplayName = %q, want trimmed Override Name", result.Principal.User.DisplayName)
		}
	})

	t.Run("happy instance admin grants admin", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-admin-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleInstanceAdmin, "Admin Invitee", "", "")
		s.svc.token = func() (string, error) { return "redeem-admin-session", nil }
		result, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{
			InvitationToken: rawInvite,
			DisplayName:     "Admin User",
		})
		if err != nil {
			t.Fatalf("RedeemInvitation returned error: %v", err)
		}
		if !result.Principal.InstanceAdmin {
			t.Fatal("InstanceAdmin = false, want true for instance_admin role")
		}
		// Confirm the admin row exists.
		adminRepo := db.NewInstanceAdminRepository(s.database)
		gotAdmin, err := adminRepo.GetByUserID(ctx, result.Principal.User.ID)
		if err != nil {
			t.Fatalf("GetByUserID(redeemed admin) returned error: %v", err)
		}
		if gotAdmin.Bootstrap {
			t.Fatal("Bootstrap = true on redeemed admin, want false (non-bootstrap grant)")
		}
		if gotAdmin.GrantedByUserID == nil || *gotAdmin.GrantedByUserID != s.inviterID {
			t.Fatalf("GrantedByUserID = %v, want inviter id %d", gotAdmin.GrantedByUserID, s.inviterID)
		}
	})

	t.Run("unknown token", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-unknown-session")
		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{
			InvitationToken: "raw-unknown-invitation-token",
		})
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("RedeemInvitation(unknown) error = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("empty token", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-empty-session")
		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: "   "})
		if !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("RedeemInvitation(empty) error = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("expired", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-expired-session")
		past := models.FromUnixMilli(1)
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Expired Invite", "library:expired", "")
		// Manually expire it.
		if _, err := s.database.Writer().ExecContext(ctx,
			s.database.Dialect().RewritePlaceholders("UPDATE invitations SET expires_at = ? WHERE token_hash IS NOT NULL"),
			past); err != nil {
			t.Fatalf("expiring invitation: %v", err)
		}
		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite})
		if !errors.Is(err, ErrInvitationGone) {
			t.Fatalf("RedeemInvitation(expired) error = %v, want ErrInvitationGone", err)
		}
	})

	t.Run("revoked", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-revoked-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Revoked Invite", "library:revoked", "")
		now := models.Now()
		if _, err := s.database.Writer().ExecContext(ctx,
			s.database.Dialect().RewritePlaceholders("UPDATE invitations SET revoked_at = ?, updated_at = ? WHERE token_hash IS NOT NULL"),
			now, now); err != nil {
			t.Fatalf("revoking invitation: %v", err)
		}
		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite})
		if !errors.Is(err, ErrInvitationGone) {
			t.Fatalf("RedeemInvitation(revoked) error = %v, want ErrInvitationGone", err)
		}
	})

	t.Run("already redeemed", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-already-session-1")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Replay Invite", "library:replay", "")
		s.svc.token = func() (string, error) { return "redeem-already-session-1", nil }
		if _, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite, DisplayName: "First"}); err != nil {
			t.Fatalf("first redemption returned error: %v", err)
		}
		s.svc.token = func() (string, error) { return "redeem-already-session-2", nil }
		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite, DisplayName: "Second"})
		if !errors.Is(err, ErrInvitationAlreadyRedeemed) {
			t.Fatalf("second redemption error = %v, want ErrInvitationAlreadyRedeemed", err)
		}
	})

	t.Run("bad email override", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-bad-email-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Bad Email Invite", "library:bademail", "")
		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{
			InvitationToken: rawInvite,
			DisplayName:     "Bad Email User",
			Email:           "not-email",
		})
		var valErr *ValidationError
		if !errors.As(err, &valErr) {
			t.Fatalf("RedeemInvitation(bad email) error type = %T, want *ValidationError", err)
		}
		if valErr.Field != "email" {
			t.Fatalf("ValidationError.Field = %q, want %q", valErr.Field, "email")
		}
	})

	t.Run("no display name nor label uses placeholder", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-placeholder-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "", "library:placeholder", "placeholder@example.test")
		s.svc.token = func() (string, error) { return "redeem-placeholder-session", nil }
		result, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite})
		if err != nil {
			t.Fatalf("RedeemInvitation returned error: %v", err)
		}
		if result.Principal.User.DisplayName != "Invited User" {
			t.Fatalf("DisplayName = %q, want placeholder %q", result.Principal.User.DisplayName, "Invited User")
		}
	})

	t.Run("falls back to invitation label", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-label-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Label Only Name", "library:label", "")
		s.svc.token = func() (string, error) { return "redeem-label-session", nil }
		result, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite})
		if err != nil {
			t.Fatalf("RedeemInvitation returned error: %v", err)
		}
		if result.Principal.User.DisplayName != "Label Only Name" {
			t.Fatalf("DisplayName = %q, want %q", result.Principal.User.DisplayName, "Label Only Name")
		}
	})

	t.Run("re-fetch transient error propagates", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-refetch-error-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Refetch Error Invite", "library:refetch", "")

		// Capture the canonical pre-fetch behaviour, then build a stub
		// that:
		//   1. Returns the real row on the first call (the pre-check),
		//      so the redemption path proceeds into the guarded UPDATE.
		//   2. On the second call (the re-fetch after the guarded UPDATE
		//      sees ErrNotFound), returns a synthetic transient error so
		//      the service can be asserted to wrap-and-propagate rather
		//      than collapsing into ErrInvitationAlreadyRedeemed.
		//
		// To trigger the guarded UPDATE's ErrNotFound branch we drive a
		// concurrent winner: redeem the invitation once on a sibling
		// service that shares the same database, then the under-test
		// service's second attempt observes a claimable row in its
		// snapshot (because the stub fakes it) but the conditional
		// UPDATE in the repo no longer matches an unredeemed row.
		siblingSvc := NewIdentityService(
			db.NewIdentityBootstrapRepository(s.database),
			db.NewUserRepository(s.database),
			db.NewSessionRepository(s.database),
			db.NewInstanceAdminRepository(s.database),
			db.NewInvitationRepository(s.database),
		)
		siblingSvc.token = func() (string, error) { return "redeem-refetch-sibling-session", nil }
		if _, err := siblingSvc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite, DisplayName: "Sibling Winner"}); err != nil {
			t.Fatalf("sibling redemption returned error: %v", err)
		}

		// Snapshot the claimable invitation by hashing the raw token and
		// fetching it directly (before the sibling redemption mutated it
		// the row would also satisfy this — we synthesise a "claimable"
		// view by clearing RedeemedAt on the snapshot to model the
		// pre-check seeing it as redeemable in its own MVCC view).
		tokenHash, hashErr := models.HashInvitationToken(rawInvite)
		if hashErr != nil {
			t.Fatalf("HashInvitationToken: %v", hashErr)
		}
		realRow, getErr := db.NewInvitationRepository(s.database).GetByTokenHash(ctx, tokenHash)
		if getErr != nil {
			t.Fatalf("snapshot fetch: %v", getErr)
		}
		claimable := *realRow
		claimable.RedeemedAt = nil
		claimable.RedeemedByUserID = nil

		transientErr := errors.New("synthetic re-fetch transient failure")
		var calls int
		s.svc.invitationLookupFn = func(_ context.Context, hash string) (*models.Invitation, error) {
			calls++
			if hash != tokenHash {
				t.Fatalf("unexpected tokenHash arg: %q", hash)
			}
			if calls == 1 {
				snapshot := claimable
				return &snapshot, nil
			}
			return nil, transientErr
		}
		s.svc.token = func() (string, error) { return "redeem-refetch-error-session", nil }

		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite, DisplayName: "Refetch Error"})
		if err == nil {
			t.Fatal("RedeemInvitation returned nil error, want wrapped transient failure")
		}
		if errors.Is(err, ErrInvitationAlreadyRedeemed) {
			t.Fatalf("error = %v, want non-ErrInvitationAlreadyRedeemed (transient DB failures must not be collapsed to 409)", err)
		}
		if errors.Is(err, ErrInvitationGone) {
			t.Fatalf("error = %v, want non-ErrInvitationGone (transient DB failures must not be collapsed to 410)", err)
		}
		if !errors.Is(err, transientErr) {
			t.Fatalf("error = %v, want wrapped transient failure (%v)", err, transientErr)
		}
		if calls != 2 {
			t.Fatalf("invitationLookupFn call count = %d, want 2 (one pre-check, one re-fetch)", calls)
		}
	})

	t.Run("revoked role rejected as gone", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-revoked-role-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Revoked Role Invite", "library:revokedrole", "")
		// Patch role to the revoked sentinel out-of-band so the
		// defensive role validation branch fires before the guarded
		// UPDATE. validInvitationRole rejects "revoked" so the service
		// returns ErrInvitationGone before touching the repo.
		if _, err := s.database.Writer().ExecContext(ctx,
			s.database.Dialect().RewritePlaceholders("UPDATE invitations SET role = ? WHERE token_hash IS NOT NULL"),
			models.InvitationRoleRevoked); err != nil {
			t.Fatalf("rewriting invitation role: %v", err)
		}
		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite, DisplayName: "Revoked Role"})
		if !errors.Is(err, ErrInvitationGone) {
			t.Fatalf("RedeemInvitation(revoked role) error = %v, want ErrInvitationGone", err)
		}
	})
}

func newTestIdentityService(t *testing.T) *IdentityService {
	t.Helper()
	database := newTestIdentityDB(t)
	return NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	)
}

func newTestIdentityDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.NewDB(filepath.Join(t.TempDir(), "identity-service-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB() returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Fatalf("Close() returned error: %v", err)
		}
	})
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations() returned error: %v", err)
	}
	return database
}

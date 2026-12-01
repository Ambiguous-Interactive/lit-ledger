package services

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

func TestIdentityServiceCreateInvitationValidationUsesRequestFieldNames(t *testing.T) {
	t.Parallel()

	svc := newTestIdentityService(t)
	_, err := svc.CreateInvitation(context.Background(), CreateInvitationInput{
		TargetEmail:  "not-email",
		LibraryScope: models.FormatLibraryScope(1),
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

func TestIdentityServiceCreateInvitationValidatesCanonicalLibraryScope(t *testing.T) {
	t.Parallel()

	database := newTestIdentityDB(t)
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithLibraries(db.NewLibraryRepository(database))

	for _, tc := range []struct {
		name    string
		scope   string
		message string
	}{
		{name: "malformed", scope: "library:main", message: "must be a valid library scope"},
		{name: "missing", scope: models.FormatLibraryScope(999_999_999), message: "must reference an existing library"},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateInvitation(context.Background(), CreateInvitationInput{
				Label:        "Scoped Invite",
				LibraryScope: tc.scope,
				Role:         models.InvitationRoleReader,
			})
			var valErr *ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("CreateInvitation(%s) error type = %T, want *ValidationError", tc.name, err)
			}
			if valErr.Field != "libraryScope" || valErr.Message != tc.message {
				t.Fatalf("ValidationError = %s: %s, want libraryScope: %s", valErr.Field, valErr.Message, tc.message)
			}
		})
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
		LibraryScope: models.FormatLibraryScope(1),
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

func TestIdentityServiceRevalidateSessionRequiresOriginalSessionAndUser(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc := newTestIdentityService(t)
	grant, err := svc.BootstrapFirstAdmin(ctx, BootstrapAdminInput{DisplayName: "Stream Operator"})
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := models.HashSessionToken(grant.SessionToken)
	if err != nil {
		t.Fatal(err)
	}
	unknownVerifier, err := models.HashSessionToken("unissued-stream-session")
	if err != nil {
		t.Fatal(err)
	}
	differentSession := grant.Principal
	differentSession.Session.ID++
	differentUser := grant.Principal
	differentUser.User.ID++

	for _, tc := range []struct {
		name      string
		principal *AuthPrincipal
		verifier  string
	}{
		{name: "no principal", verifier: verifier},
		{name: "no verifier", principal: &grant.Principal},
		{name: "unknown verifier", principal: &grant.Principal, verifier: unknownVerifier},
		{name: "different session", principal: &differentSession, verifier: verifier},
		{name: "different user", principal: &differentUser, verifier: verifier},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current, err := svc.RevalidateSession(ctx, tc.principal, tc.verifier)
			if current != nil || !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("RevalidateSession returned a principal or the wrong error: principal=%v err=%v", current != nil, err)
			}
		})
	}

	current, err := svc.RevalidateSession(ctx, &grant.Principal, verifier)
	if err != nil || current == nil || current.Session.ID != grant.Principal.Session.ID {
		t.Fatalf("original session should remain valid: %v", err)
	}
}

func TestIdentityServiceCreateRecoverySessionNoActiveAdminReturnsUnauthenticated(t *testing.T) {
	t.Parallel()

	svc := newTestIdentityService(t)
	result, err := svc.CreateRecoverySession(context.Background(), RecoverySessionInput{})
	if result != nil || !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("CreateRecoverySession() result=%+v err=%v, want ErrUnauthenticated", result, err)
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

func ensureServiceTestLibraryScope(t *testing.T, database *db.DB, role, scope string) string {
	t.Helper()
	if role == models.InvitationRoleInstanceAdmin || strings.TrimSpace(scope) == "" {
		return scope
	}
	if _, err := models.ParseLibraryScopeID(scope); err == nil {
		return scope
	}
	library := &models.Library{Name: "Service Test Library " + strings.TrimPrefix(scope, models.LibraryScopePrefix)}
	if _, err := db.NewLibraryRepository(database).Create(context.Background(), library); err != nil {
		t.Fatalf("Create(test library for scope %q) returned error: %v", scope, err)
	}
	return models.FormatLibraryScope(library.ID)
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
			scope = ensureServiceTestLibraryScope(t, database, role, scope)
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

	t.Run("returns the committed role when membership reads are unavailable", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-without-membership-reader")
		library := &models.Library{Name: "Invitation reader"}
		if _, err := db.NewLibraryRepository(s.database).Create(ctx, library); err != nil {
			t.Fatal(err)
		}
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Reader", models.FormatLibraryScope(library.ID), "")
		readUnavailable := newTestIdentityDB(t)
		if err := readUnavailable.Reader().Close(); err != nil {
			t.Fatal(err)
		}
		s.svc.WithMemberships(db.NewLibraryMembershipRepository(readUnavailable))
		s.svc.token = func() (string, error) { return "redeem-without-membership-reader", nil }
		result, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{InvitationToken: rawInvite})
		tokenHash, hashErr := models.HashInvitationToken(rawInvite)
		if hashErr != nil {
			t.Fatal(hashErr)
		}
		redeemed, lookupErr := db.NewInvitationRepository(s.database).GetByTokenHash(ctx, tokenHash)
		if lookupErr != nil || redeemed.RedeemedByUserID == nil {
			t.Fatalf("redemption did not commit: invitation = %+v, err = %v", redeemed, lookupErr)
		}
		if err != nil {
			t.Fatalf("RedeemInvitation with unavailable membership reader: %v", err)
		}
		if result.Principal.User.ID != *redeemed.RedeemedByUserID {
			t.Fatalf("response user = %d, want redeemed user %d", result.Principal.User.ID, *redeemed.RedeemedByUserID)
		}
		want := map[int64]string{library.ID: models.InvitationRoleReader}
		if !maps.Equal(result.Principal.LibraryRoles, want) {
			t.Fatalf("redemption roles = %v, want %v", result.Principal.LibraryRoles, want)
		}

		s.svc.WithMemberships(db.NewLibraryMembershipRepository(s.database))
		principal, err := s.svc.AuthenticateBearerToken(ctx, result.SessionToken)
		if err != nil {
			t.Fatalf("authenticating the returned session: %v", err)
		}
		if principal.User.ID != result.Principal.User.ID || !maps.Equal(principal.LibraryRoles, want) {
			t.Fatalf("session user = %d, roles = %v, want user %d and roles %v", principal.User.ID, principal.LibraryRoles, result.Principal.User.ID, want)
		}
	})

	t.Run("targeted invite accepts matching normalized email", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-target-match-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Target Match Invitee", "library:target-match", "target-match@example.test")
		s.svc.token = func() (string, error) { return "redeem-target-match-session", nil }
		result, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{
			InvitationToken: rawInvite,
			DisplayName:     "Target Match User",
			Email:           " TARGET-MATCH@EXAMPLE.TEST ",
		})
		if err != nil {
			t.Fatalf("RedeemInvitation returned error: %v", err)
		}
		if result.Principal.User.Email != "target-match@example.test" {
			t.Fatalf("Email = %q, want normalized target-match@example.test", result.Principal.User.Email)
		}
	})

	t.Run("targeted invite rejects mismatched email", func(t *testing.T) {
		t.Parallel()
		s := newSetup(t, "redeem-target-mismatch-session")
		rawInvite := s.issuedRawInviteToken(models.InvitationRoleReader, "Target Mismatch Invitee", "library:target-mismatch", "target-mismatch@example.test")
		_, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{
			InvitationToken: rawInvite,
			DisplayName:     "Wrong Target User",
			Email:           "other@example.test",
		})
		var valErr *ValidationError
		if !errors.As(err, &valErr) {
			t.Fatalf("RedeemInvitation(target mismatch) error type = %T, want *ValidationError", err)
		}
		if valErr.Field != "email" {
			t.Fatalf("ValidationError.Field = %q, want %q", valErr.Field, "email")
		}
		if valErr.Message != "must match invitation target email" {
			t.Fatalf("ValidationError.Message = %q, want target-email mismatch message", valErr.Message)
		}

		s.svc.token = func() (string, error) { return "redeem-target-mismatch-retry-session", nil }
		result, err := s.svc.RedeemInvitation(ctx, RedeemInvitationInput{
			InvitationToken: rawInvite,
			DisplayName:     "Right Target User",
			Email:           "target-mismatch@example.test",
		})
		if err != nil {
			t.Fatalf("RedeemInvitation(after mismatch) returned error: %v", err)
		}
		if result.Principal.User.Email != "target-mismatch@example.test" {
			t.Fatalf("Email = %q, want target-mismatch@example.test", result.Principal.User.Email)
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

func TestIdentityServiceOIDCLogin(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	provider := &fakeOIDCProvider{
		identity: OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "subject-1",
			Email:       "OIDC-USER@EXAMPLE.TEST",
			DisplayName: "OIDC User",
		},
	}
	userRepo := db.NewUserRepository(database)
	identityRepo := db.NewExternalIdentityRepository(database)
	linkedUser := &models.User{
		DisplayName: "OIDC User",
		Email:       "oidc-user@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, linkedUser); err != nil {
		t.Fatalf("Create(linked user) returned error: %v", err)
	}
	if _, err := identityRepo.Create(ctx, &models.ExternalIdentity{
		UserID:        linkedUser.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "subject-1",
		EmailSnapshot: "oidc-user@example.test",
	}); err != nil {
		t.Fatalf("Create(external identity) returned error: %v", err)
	}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepository(database),
		provider,
	)

	tokens := []string{"raw-state", "raw-nonce", "raw-verifier", "raw-handoff", "raw-session", "next-state", "next-nonce", "next-verifier", "next-handoff", "next-session"}
	svc.token = func() (string, error) {
		if len(tokens) == 0 {
			t.Fatal("token generator exhausted")
		}
		token := tokens[0]
		tokens = tokens[1:]
		return token, nil
	}

	start, err := svc.StartOIDCLogin(ctx, OIDCStartInput{
		RedirectURI: "https://app.example.test/auth/callback",
		UserAgent:   "oidc-start-agent",
		IPAddress:   "203.0.113.10",
	})
	if err != nil {
		t.Fatalf("StartOIDCLogin returned error: %v", err)
	}
	if !strings.Contains(start.AuthorizationURL, "state=raw-state") || !strings.Contains(start.AuthorizationURL, "code_challenge=") {
		t.Fatalf("authorization URL missing state or PKCE challenge: %s", start.AuthorizationURL)
	}
	if provider.lastNonce != "raw-nonce" {
		t.Fatalf("provider nonce = %q, want raw-nonce", provider.lastNonce)
	}

	provider.identity.Nonce = "raw-nonce"
	for _, proof := range []string{"", start.HandoffVerifier, "browser:" + start.HandoffVerifier} {
		result, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{
			Code: "provider-code", State: "raw-state", HandoffVerifier: proof,
		})
		if result != nil || !errors.Is(err, ErrUnauthenticated) || provider.exchangeCalls != 0 {
			t.Fatal("browser flow must require proof from the browser before provider exchange")
		}
	}
	result, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{
		Code:            "provider-code",
		State:           "raw-state",
		HandoffVerifier: start.HandoffVerifier,
		BrowserHandoff:  true,
		UserAgent:       "oidc-callback-agent",
		IPAddress:       "203.0.113.11",
	})
	if err != nil {
		t.Fatalf("CompleteOIDCCallback returned error: %v", err)
	}
	if result.SessionToken != "raw-session" {
		t.Fatalf("SessionToken = %q, want raw-session", result.SessionToken)
	}
	if result.Principal.User.DisplayName != "OIDC User" {
		t.Fatalf("DisplayName = %q, want OIDC User", result.Principal.User.DisplayName)
	}
	if result.Principal.User.Email != "oidc-user@example.test" {
		t.Fatalf("Email = %q, want normalized email", result.Principal.User.Email)
	}
	if result.Principal.Session.UserAgent != "oidc-callback-agent" {
		t.Fatalf("session UserAgent = %q, want callback agent", result.Principal.Session.UserAgent)
	}
	if strings.Contains(fmt.Sprintf("%+v", result.Principal), "sha256:") {
		t.Fatalf("principal leaked token hash: %+v", result.Principal)
	}

	replay, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{Code: "provider-code", State: "raw-state", HandoffVerifier: start.HandoffVerifier, BrowserHandoff: true})
	if err == nil || replay != nil || !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("replayed callback result=%+v err=%v, want ErrUnauthenticated", replay, err)
	}

	secondStart, err := svc.StartOIDCLogin(ctx, OIDCStartInput{RedirectURI: "https://app.example.test/auth/callback"})
	if err != nil {
		t.Fatalf("second StartOIDCLogin returned error: %v", err)
	}
	if !strings.Contains(secondStart.AuthorizationURL, "state=next-state") {
		t.Fatalf("second authorization URL = %s, want next-state", secondStart.AuthorizationURL)
	}
	provider.identity.DisplayName = "Changed Name"
	provider.identity.Email = "changed@example.test"
	provider.identity.Nonce = "next-nonce"
	second, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{Code: "provider-code-2", State: "next-state", HandoffVerifier: secondStart.HandoffVerifier, BrowserHandoff: true})
	if err != nil {
		t.Fatalf("second CompleteOIDCCallback returned error: %v", err)
	}
	if second.Principal.User.ID != result.Principal.User.ID {
		t.Fatalf("second login user ID = %d, want existing %d", second.Principal.User.ID, result.Principal.User.ID)
	}
	if second.Principal.User.DisplayName != "OIDC User" {
		t.Fatalf("second login display name = %q, want existing profile unchanged", second.Principal.User.DisplayName)
	}
	identities, err := identityRepo.ListByUserID(ctx, result.Principal.User.ID)
	if err != nil {
		t.Fatalf("ListByUserID returned error: %v", err)
	}
	if len(identities) != 1 || identities[0].EmailSnapshot != "changed@example.test" || identities[0].LastLoginAt == nil {
		t.Fatalf("external identity after second login = %+v, want one updated snapshot", identities)
	}
}

func TestIdentityServiceOIDCLoginDoesNotIssueSessionOnPrincipalReadFailure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, database := newTestIdentityServiceWithDB(t)
	identityRepo := db.NewExternalIdentityRepository(database)
	svc.identityRepo = identityRepo
	user := &models.User{DisplayName: "OIDC Reader", Status: models.UserStatusActive}
	if _, err := svc.userRepo.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	identity := OIDCProviderIdentity{Issuer: "https://issuer.example.test", Subject: "reader", Email: "reader@example.test"}
	if _, err := identityRepo.Create(ctx, &models.ExternalIdentity{
		UserID: user.ID, Provider: "oidc", Issuer: identity.Issuer, Subject: identity.Subject,
	}); err != nil {
		t.Fatal(err)
	}
	tokenHash, err := models.HashSessionToken("oidc-principal-read-failure")
	if err != nil {
		t.Fatal(err)
	}
	unavailable := newTestIdentityDB(t)
	if err := unavailable.Reader().Close(); err != nil {
		t.Fatal(err)
	}
	svc.WithMemberships(db.NewLibraryMembershipRepository(unavailable))

	principal, err := svc.completeOIDCIdentityLogin(ctx, identity, tokenHash, "", "")
	if principal != nil || err == nil || errors.Is(err, ErrUnauthenticated) || !strings.Contains(err.Error(), "loading library memberships") {
		t.Fatalf("OIDC login with unavailable memberships returned principal=%+v, err=%v, want membership read failure", principal, err)
	}
	if _, err := svc.sessionRepo.GetByTokenHash(ctx, tokenHash); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("lookup of session from failed OIDC login returned %v, want ErrNotFound", err)
	}
	events, total, err := db.NewAuditEventRepository(database).List(ctx, db.AuditEventListFilter{ActorUserID: user.ID})
	if err != nil || total != 0 || len(events) != 0 {
		t.Fatalf("audit events=%d, total=%d, err=%v, want no successful login", len(events), total, err)
	}
}

func TestIdentityServiceOIDCCallbackAllowsStateToExpireDuringExchange(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	now := models.FromUnixMilli(1_700_000_000_000)
	database := newTestIdentityDB(t)
	provider := &fakeOIDCProvider{
		identity: OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "slow-subject",
			Email:       "slow-user@example.test",
			DisplayName: "Slow OIDC User",
		},
		exchangeHook: func(input OIDCExchangeInput) {
			now = models.UnixTime{Time: now.Time.Add(oidcAuthStateTTL + time.Millisecond)}
		},
	}
	userRepo := db.NewUserRepository(database)
	identityRepo := db.NewExternalIdentityRepository(database)
	linkedUser := &models.User{
		DisplayName: "Slow OIDC User",
		Email:       "slow-user@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, linkedUser); err != nil {
		t.Fatalf("Create(linked user) returned error: %v", err)
	}
	if _, err := identityRepo.Create(ctx, &models.ExternalIdentity{
		UserID:        linkedUser.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "slow-subject",
		EmailSnapshot: "slow-user@example.test",
	}); err != nil {
		t.Fatalf("Create(external identity) returned error: %v", err)
	}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepositoryWithClock(database, func() models.UnixTime {
			return now
		}),
		provider,
	)
	svc.now = func() models.UnixTime { return now }
	tokens := []string{"slow-state", "slow-nonce", "slow-verifier", "slow-handoff", "slow-session"}
	svc.token = func() (string, error) {
		if len(tokens) == 0 {
			t.Fatal("token generator exhausted")
		}
		token := tokens[0]
		tokens = tokens[1:]
		return token, nil
	}

	start, err := svc.StartOIDCLogin(ctx, OIDCStartInput{
		RedirectURI: "https://app.example.test/auth/callback",
	})
	if err != nil {
		t.Fatalf("StartOIDCLogin returned error: %v", err)
	}
	provider.identity.Nonce = "slow-nonce"

	result, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{
		Code:            "provider-code",
		State:           "slow-state",
		HandoffVerifier: start.HandoffVerifier,
		BrowserHandoff:  true,
	})
	if err != nil {
		t.Fatalf("CompleteOIDCCallback returned error after state expired during exchange: %v", err)
	}
	if result.SessionToken != "slow-session" {
		t.Fatalf("SessionToken = %q, want slow-session", result.SessionToken)
	}
	var stateCount int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM oidc_auth_states").Scan(&stateCount); err != nil {
		t.Fatalf("counting oidc_auth_states: %v", err)
	}
	if stateCount != 0 {
		t.Fatalf("oidc_auth_states count = %d, want consumed before exchange", stateCount)
	}
}

func TestIdentityServiceOIDCCallbackExchangeFailureConsumesState(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	exchangeErr := errors.New("issuer unavailable")
	provider := &fakeOIDCProvider{exchangeErr: exchangeErr}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	tokens := []string{"exchange-failure-state", "exchange-failure-nonce", "exchange-failure-verifier", "exchange-failure-handoff"}
	svc.token = func() (string, error) {
		if len(tokens) == 0 {
			t.Fatal("token generator exhausted")
		}
		token := tokens[0]
		tokens = tokens[1:]
		return token, nil
	}
	start, err := svc.StartOIDCLogin(ctx, OIDCStartInput{
		RedirectURI: "https://app.example.test/auth/callback",
	})
	if err != nil {
		t.Fatalf("StartOIDCLogin returned error: %v", err)
	}

	result, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{
		Code:            "provider-code",
		State:           "exchange-failure-state",
		HandoffVerifier: start.HandoffVerifier,
		BrowserHandoff:  true,
	})
	if result != nil || !errors.Is(err, exchangeErr) {
		t.Fatalf("CompleteOIDCCallback exchange failure result=%+v err=%v, want wrapped exchangeErr", result, err)
	}
	if provider.exchangeCalls != 1 {
		t.Fatalf("Exchange call count = %d, want 1", provider.exchangeCalls)
	}
	var stateCount int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM oidc_auth_states").Scan(&stateCount); err != nil {
		t.Fatalf("counting oidc_auth_states: %v", err)
	}
	if stateCount != 0 {
		t.Fatalf("oidc_auth_states count = %d, want state consumed after exchange attempt", stateCount)
	}

	replay, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{
		Code:            "provider-code",
		State:           "exchange-failure-state",
		HandoffVerifier: start.HandoffVerifier,
		BrowserHandoff:  true,
	})
	if replay != nil || !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("replayed callback result=%+v err=%v, want ErrUnauthenticated", replay, err)
	}
	if provider.exchangeCalls != 1 {
		t.Fatalf("Exchange call count after replay = %d, want 1", provider.exchangeCalls)
	}
}

// TestIdentityServiceStartOIDCLoginAuthURLErrorPersistsNoState is the
// orphan-prevention regression test for item 3: when the provider's
// AuthCodeURL fails, StartOIDCLogin returns the wrapped error and persists
// no oidc_auth_state row (the PKCE verifier is never written without a
// usable authorization URL).
func TestIdentityServiceStartOIDCLoginAuthURLErrorPersistsNoState(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	provider := &fakeOIDCProvider{authErr: errors.New("discovery unreachable")}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		provider,
	)

	_, err := svc.StartOIDCLogin(ctx, OIDCStartInput{RedirectURI: "https://app.example.test/auth/callback"})
	if err == nil || !strings.Contains(err.Error(), "discovery unreachable") {
		t.Fatalf("StartOIDCLogin error = %v, want wrapped AuthCodeURL error", err)
	}

	var count int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM oidc_auth_states").Scan(&count); err != nil {
		t.Fatalf("counting oidc_auth_states returned error: %v", err)
	}
	if count != 0 {
		t.Fatalf("oidc_auth_states count = %d, want 0 (no orphan row on AuthCodeURL failure)", count)
	}
}

func TestIdentityServiceStartOIDCLoginMissingRedirectIsMisconfigured(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		&fakeOIDCProvider{},
	)

	result, err := svc.StartOIDCLogin(ctx, OIDCStartInput{RedirectURI: "   "})
	if result != nil || !errors.Is(err, ErrOIDCNotConfigured) {
		t.Fatalf("StartOIDCLogin missing redirect result=%+v err=%v, want ErrOIDCNotConfigured", result, err)
	}
	var valErr *ValidationError
	if errors.As(err, &valErr) {
		t.Fatalf("StartOIDCLogin missing redirect error = %v, must not be *ValidationError", err)
	}
}

func TestIdentityServiceOIDCCallbackRejectsUnknownIdentity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	provider := &fakeOIDCProvider{
		identity: OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "unknown-subject",
			Email:       "unknown@example.test",
			DisplayName: "Unknown User",
		},
	}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	tokens := []string{"state-unknown", "nonce-unknown", "verifier-unknown", "handoff-unknown", "session-unknown"}
	svc.token = func() (string, error) {
		token := tokens[0]
		tokens = tokens[1:]
		return token, nil
	}
	start, err := svc.StartOIDCLogin(ctx, OIDCStartInput{RedirectURI: "https://app.example.test/auth/callback"})
	if err != nil {
		t.Fatalf("StartOIDCLogin returned error: %v", err)
	}
	provider.identity.Nonce = "nonce-unknown"
	result, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{Code: "code", State: "state-unknown", HandoffVerifier: start.HandoffVerifier, BrowserHandoff: true})
	if result != nil || !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("CompleteOIDCCallback unknown identity result=%+v err=%v, want ErrUnauthenticated", result, err)
	}
	var userCount int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&userCount); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if userCount != 0 {
		t.Fatalf("users created for unknown OIDC identity = %d, want 0", userCount)
	}
}

func TestIdentityServiceOIDCCallbackRejectsInvalidProviderEmailAsUnauthenticated(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	provider := &fakeOIDCProvider{
		identity: OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "bad-email-subject",
			Email:       "not-an-email",
			DisplayName: "Bad Email User",
		},
	}
	userRepo := db.NewUserRepository(database)
	identityRepo := db.NewExternalIdentityRepository(database)
	linkedUser := &models.User{
		DisplayName: "Bad Email User",
		Email:       "bad-email@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(ctx, linkedUser); err != nil {
		t.Fatalf("Create(linked user) returned error: %v", err)
	}
	if _, err := identityRepo.Create(ctx, &models.ExternalIdentity{
		UserID:        linkedUser.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "bad-email-subject",
		EmailSnapshot: "bad-email@example.test",
	}); err != nil {
		t.Fatalf("Create(external identity) returned error: %v", err)
	}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	tokens := []string{"state-bad-email", "nonce-bad-email", "verifier-bad-email", "handoff-bad-email", "session-bad-email"}
	svc.token = func() (string, error) {
		token := tokens[0]
		tokens = tokens[1:]
		return token, nil
	}
	start, err := svc.StartOIDCLogin(ctx, OIDCStartInput{RedirectURI: "https://app.example.test/auth/callback"})
	if err != nil {
		t.Fatalf("StartOIDCLogin returned error: %v", err)
	}
	provider.identity.Nonce = "nonce-bad-email"
	result, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{Code: "code", State: "state-bad-email", HandoffVerifier: start.HandoffVerifier, BrowserHandoff: true})
	if result != nil || !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("CompleteOIDCCallback invalid provider email result=%+v err=%v, want ErrUnauthenticated", result, err)
	}
	var valErr *ValidationError
	if errors.As(err, &valErr) {
		t.Fatalf("CompleteOIDCCallback invalid provider email error = %v, must not be *ValidationError", err)
	}
	var sessionCount int
	if err := database.Reader().QueryRowContext(ctx, database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM sessions WHERE user_id = ?"), linkedUser.ID).Scan(&sessionCount); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessionCount != 0 {
		t.Fatalf("sessions created for invalid provider email = %d, want 0", sessionCount)
	}
}

func TestIdentityServiceOIDCCallbackRejectsDisabledUserWithoutSession(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	provider := &fakeOIDCProvider{
		identity: OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "disabled-subject",
			Email:       "disabled@example.test",
			DisplayName: "Disabled User",
		},
	}
	userRepo := db.NewUserRepository(database)
	identityRepo := db.NewExternalIdentityRepository(database)
	disabledUser := &models.User{
		DisplayName: "Disabled User",
		Email:       "disabled@example.test",
		Status:      models.UserStatusDisabled,
	}
	if _, err := userRepo.Create(ctx, disabledUser); err != nil {
		t.Fatalf("Create(disabled user) returned error: %v", err)
	}
	if _, err := identityRepo.Create(ctx, &models.ExternalIdentity{
		UserID:        disabledUser.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "disabled-subject",
		EmailSnapshot: "disabled@example.test",
	}); err != nil {
		t.Fatalf("Create(disabled external identity) returned error: %v", err)
	}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	tokens := []string{"state-disabled", "nonce-disabled", "verifier-disabled", "handoff-disabled", "session-disabled"}
	svc.token = func() (string, error) {
		token := tokens[0]
		tokens = tokens[1:]
		return token, nil
	}
	start, err := svc.StartOIDCLogin(ctx, OIDCStartInput{RedirectURI: "https://app.example.test/auth/callback"})
	if err != nil {
		t.Fatalf("StartOIDCLogin returned error: %v", err)
	}
	provider.identity.Nonce = "nonce-disabled"
	result, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{Code: "code", State: "state-disabled", HandoffVerifier: start.HandoffVerifier, BrowserHandoff: true})
	if result != nil || !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("CompleteOIDCCallback disabled user result=%+v err=%v, want ErrUnauthenticated", result, err)
	}
	var sessionCount int
	if err := database.Reader().QueryRowContext(ctx, database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM sessions WHERE user_id = ?"), disabledUser.ID).Scan(&sessionCount); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessionCount != 0 {
		t.Fatalf("sessions created for disabled OIDC user = %d, want 0", sessionCount)
	}
}

func TestIdentityServiceOIDCCallbackRejectsMissingLinkedUserWithoutSession(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	provider := &fakeOIDCProvider{
		identity: OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "orphan-subject",
			Email:       "orphan@example.test",
			DisplayName: "Orphan User",
		},
	}
	identityRepo := db.NewExternalIdentityRepository(database)
	const missingUserID int64 = 987654
	if _, err := database.Writer().ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatalf("disable foreign keys: %v", err)
	}
	_, err := identityRepo.Create(ctx, &models.ExternalIdentity{
		UserID:        missingUserID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "orphan-subject",
		EmailSnapshot: "orphan@example.test",
	})
	if _, pragmaErr := database.Writer().ExecContext(ctx, "PRAGMA foreign_keys = ON"); pragmaErr != nil {
		t.Fatalf("reenable foreign keys: %v", pragmaErr)
	}
	if err != nil {
		t.Fatalf("Create(orphan external identity): %v", err)
	}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	tokens := []string{"state-orphan", "nonce-orphan", "verifier-orphan", "handoff-orphan", "session-orphan"}
	svc.token = func() (string, error) {
		token := tokens[0]
		tokens = tokens[1:]
		return token, nil
	}
	start, err := svc.StartOIDCLogin(ctx, OIDCStartInput{RedirectURI: "https://app.example.test/auth/callback"})
	if err != nil {
		t.Fatalf("StartOIDCLogin returned error: %v", err)
	}
	provider.identity.Nonce = "nonce-orphan"
	result, err := svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{Code: "code", State: "state-orphan", HandoffVerifier: start.HandoffVerifier, BrowserHandoff: true})
	if result != nil || !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("CompleteOIDCCallback missing linked user result=%+v err=%v, want ErrUnauthenticated", result, err)
	}
	var sessionCount int
	if err := database.Reader().QueryRowContext(ctx, database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM sessions WHERE user_id = ?"), missingUserID).Scan(&sessionCount); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessionCount != 0 {
		t.Fatalf("sessions created for missing linked OIDC user = %d, want 0", sessionCount)
	}
}

func TestIdentityServiceOIDCCallbackRejectsNonceMismatch(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	database := newTestIdentityDB(t)
	provider := &fakeOIDCProvider{
		identity: OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "subject-mismatch",
			Email:       "user@example.test",
			DisplayName: "User",
			Nonce:       "wrong-nonce",
		},
	}
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	tokens := []string{"state-mismatch", "nonce-mismatch", "verifier-mismatch", "handoff-mismatch"}
	svc.token = func() (string, error) {
		token := tokens[0]
		tokens = tokens[1:]
		return token, nil
	}
	start, err := svc.StartOIDCLogin(ctx, OIDCStartInput{RedirectURI: "https://app.example.test/auth/callback"})
	if err != nil {
		t.Fatalf("StartOIDCLogin returned error: %v", err)
	}
	_, err = svc.CompleteOIDCCallback(ctx, OIDCCallbackInput{Code: "code", State: "state-mismatch", HandoffVerifier: start.HandoffVerifier, BrowserHandoff: true})
	if !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("CompleteOIDCCallback nonce mismatch error = %v, want ErrUnauthenticated", err)
	}
	var userCount int
	if err := database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&userCount); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if userCount != 0 {
		t.Fatalf("users created after nonce mismatch = %d, want 0", userCount)
	}
}

type fakeOIDCProvider struct {
	identity      OIDCProviderIdentity
	lastNonce     string
	authErr       error
	exchangeErr   error
	exchangeCalls int
	exchangeHook  func(OIDCExchangeInput)
}

func (p *fakeOIDCProvider) AuthCodeURL(ctx context.Context, state, nonce, codeChallenge, redirectURI string) (string, error) {
	if p.authErr != nil {
		return "", p.authErr
	}
	p.lastNonce = nonce
	return "https://issuer.example.test/auth?state=" + state + "&code_challenge=" + codeChallenge + "&redirect_uri=" + redirectURI, nil
}

func (p *fakeOIDCProvider) Exchange(ctx context.Context, input OIDCExchangeInput) (OIDCProviderIdentity, error) {
	if input.Code == "" || input.CodeVerifier == "" || input.RedirectURI == "" {
		return OIDCProviderIdentity{}, errors.New("missing exchange input")
	}
	p.exchangeCalls++
	if p.exchangeErr != nil {
		return OIDCProviderIdentity{}, p.exchangeErr
	}
	if p.exchangeHook != nil {
		p.exchangeHook(input)
	}
	return p.identity, nil
}

func newTestIdentityService(t *testing.T) *IdentityService {
	t.Helper()
	svc, _ := newTestIdentityServiceWithDB(t)
	return svc
}

func newTestIdentityServiceWithDB(t *testing.T) (*IdentityService, *db.DB) {
	t.Helper()
	database := newTestIdentityDB(t)
	svc := NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	)
	return svc, database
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

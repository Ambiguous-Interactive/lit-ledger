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

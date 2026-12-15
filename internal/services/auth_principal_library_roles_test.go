package services

import (
	"context"
	"reflect"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// TestAuthPrincipalLibraryRoleHelpers pins the pure (no-DB) decision logic of
// the AuthPrincipal library-admin helpers so the middleware/handler gates have
// a single, well-understood source of truth.
func TestAuthPrincipalLibraryRoleHelpers(t *testing.T) {
	t.Parallel()

	t.Run("nil principal denies everything", func(t *testing.T) {
		t.Parallel()
		var p *AuthPrincipal
		if p.IsLibraryAdminOf(1) {
			t.Error("nil principal IsLibraryAdminOf = true, want false")
		}
		if p.IsLibraryAdminOfAny() {
			t.Error("nil principal IsLibraryAdminOfAny = true, want false")
		}
		if got := p.AdminLibraryIDs(); got != nil {
			t.Errorf("nil principal AdminLibraryIDs = %v, want nil", got)
		}
		if _, ok := p.LibraryRole(1); ok {
			t.Error("nil principal LibraryRole ok = true, want false")
		}
	})

	t.Run("instance admin administers every library", func(t *testing.T) {
		t.Parallel()
		// No LibraryRoles at all: instance-admin scope is "all libraries".
		p := &AuthPrincipal{InstanceAdmin: true}
		for _, id := range []int64{1, 2, 9_999} {
			if !p.IsLibraryAdminOf(id) {
				t.Errorf("instance admin IsLibraryAdminOf(%d) = false, want true", id)
			}
		}
		if !p.IsLibraryAdminOfAny() {
			t.Error("instance admin IsLibraryAdminOfAny = false, want true")
		}
		// AdminLibraryIDs lists only explicit library_admin memberships; an
		// instance admin with none returns nil (callers branch on InstanceAdmin).
		if got := p.AdminLibraryIDs(); got != nil {
			t.Errorf("instance admin AdminLibraryIDs = %v, want nil", got)
		}
	})

	t.Run("library admin scoped to its own libraries", func(t *testing.T) {
		t.Parallel()
		p := &AuthPrincipal{
			LibraryRoles: map[int64]string{
				7:  models.InvitationRoleLibraryAdmin,
				3:  models.InvitationRoleLibraryAdmin,
				5:  models.InvitationRoleReader,
				11: models.InvitationRoleContributor,
			},
		}
		if !p.IsLibraryAdminOf(7) || !p.IsLibraryAdminOf(3) {
			t.Error("library_admin not recognized for administered libraries")
		}
		if p.IsLibraryAdminOf(5) {
			t.Error("reader treated as library_admin")
		}
		if p.IsLibraryAdminOf(11) {
			t.Error("contributor treated as library_admin")
		}
		if p.IsLibraryAdminOf(999) {
			t.Error("non-member library treated as administered")
		}
		if p.IsLibraryAdminOf(0) {
			t.Error("legacy zero library treated as administered without a default-library admin role")
		}
		if !p.IsLibraryAdminOfAny() {
			t.Error("IsLibraryAdminOfAny = false, want true")
		}
		// AdminLibraryIDs is sorted ascending and contains only library_admin rows.
		if got, want := p.AdminLibraryIDs(), []int64{3, 7}; !reflect.DeepEqual(got, want) {
			t.Errorf("AdminLibraryIDs = %v, want %v", got, want)
		}
		if role, ok := p.LibraryRole(5); !ok || role != models.InvitationRoleReader {
			t.Errorf("LibraryRole(5) = %q,%v, want reader,true", role, ok)
		}
	})

	t.Run("legacy zero library id maps to default library on read", func(t *testing.T) {
		t.Parallel()
		p := &AuthPrincipal{
			LibraryRoles: map[int64]string{
				models.DefaultLibraryID: models.InvitationRoleLibraryAdmin,
			},
		}
		if !p.IsLibraryAdminOf(0) {
			t.Error("IsLibraryAdminOf(0) = false, want default-library admin")
		}
		if role, ok := p.LibraryRole(0); !ok || role != models.InvitationRoleLibraryAdmin {
			t.Errorf("LibraryRole(0) = %q,%v, want library_admin,true", role, ok)
		}
	})

	t.Run("reader/contributor only is not any admin", func(t *testing.T) {
		t.Parallel()
		p := &AuthPrincipal{
			LibraryRoles: map[int64]string{
				5:  models.InvitationRoleReader,
				11: models.InvitationRoleContributor,
			},
		}
		if p.IsLibraryAdminOfAny() {
			t.Error("reader/contributor IsLibraryAdminOfAny = true, want false")
		}
		if got := p.AdminLibraryIDs(); got != nil {
			t.Errorf("reader/contributor AdminLibraryIDs = %v, want nil", got)
		}
	})
}

// TestAuthenticateBearerTokenLoadsLibraryRoles proves the end-to-end wiring:
// AuthenticateBearerToken eager-loads the user's active memberships into
// AuthPrincipal.LibraryRoles, excludes revoked memberships, and only does so
// when WithMemberships is wired.
func TestAuthenticateBearerTokenLoadsLibraryRoles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := newTestIdentityDB(t)

	userRepo := db.NewUserRepository(database)
	sessionRepo := db.NewSessionRepository(database)
	libraryRepo := db.NewLibraryRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)

	user := &models.User{DisplayName: "Library Admin User", Status: models.UserStatusActive}
	if _, err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("creating user: %v", err)
	}

	adminLib := &models.Library{Name: "Admin Library"}
	if _, err := libraryRepo.Create(ctx, adminLib); err != nil {
		t.Fatalf("creating admin library: %v", err)
	}
	readerLib := &models.Library{Name: "Reader Library"}
	if _, err := libraryRepo.Create(ctx, readerLib); err != nil {
		t.Fatalf("creating reader library: %v", err)
	}
	revokedLib := &models.Library{Name: "Revoked Library"}
	if _, err := libraryRepo.Create(ctx, revokedLib); err != nil {
		t.Fatalf("creating revoked library: %v", err)
	}

	for _, m := range []models.LibraryMembership{
		{LibraryID: adminLib.ID, UserID: user.ID, Role: models.InvitationRoleLibraryAdmin},
		{LibraryID: readerLib.ID, UserID: user.ID, Role: models.InvitationRoleReader},
		{LibraryID: revokedLib.ID, UserID: user.ID, Role: models.InvitationRoleRevoked},
	} {
		m := m
		if err := membershipRepo.Upsert(ctx, &m); err != nil {
			t.Fatalf("upserting membership (lib=%d role=%s): %v", m.LibraryID, m.Role, err)
		}
	}

	rawToken := "library-admin-session-token"
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		t.Fatalf("HashSessionToken: %v", err)
	}
	if _, err := sessionRepo.Create(ctx, &models.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating session: %v", err)
	}

	newSvc := func(withMemberships bool) *IdentityService {
		svc := NewIdentityService(
			db.NewIdentityBootstrapRepository(database),
			userRepo,
			sessionRepo,
			db.NewInstanceAdminRepository(database),
			db.NewInvitationRepository(database),
		)
		if withMemberships {
			svc = svc.WithMemberships(membershipRepo)
		}
		return svc
	}

	t.Run("memberships wired", func(t *testing.T) {
		principal, err := newSvc(true).AuthenticateBearerToken(ctx, rawToken)
		if err != nil {
			t.Fatalf("AuthenticateBearerToken: %v", err)
		}
		if principal.InstanceAdmin {
			t.Fatal("user unexpectedly authenticated as instance admin")
		}
		want := map[int64]string{
			adminLib.ID:  models.InvitationRoleLibraryAdmin,
			readerLib.ID: models.InvitationRoleReader,
		}
		if !reflect.DeepEqual(principal.LibraryRoles, want) {
			t.Fatalf("LibraryRoles = %v, want %v (revoked library %d must be excluded)", principal.LibraryRoles, want, revokedLib.ID)
		}
		if !principal.IsLibraryAdminOf(adminLib.ID) {
			t.Error("IsLibraryAdminOf(adminLib) = false, want true")
		}
		if principal.IsLibraryAdminOf(readerLib.ID) {
			t.Error("IsLibraryAdminOf(readerLib) = true, want false")
		}
		if principal.IsLibraryAdminOf(revokedLib.ID) {
			t.Error("IsLibraryAdminOf(revokedLib) = true, want false (revoked)")
		}
	})

	t.Run("memberships not wired degrades to none", func(t *testing.T) {
		principal, err := newSvc(false).AuthenticateBearerToken(ctx, rawToken)
		if err != nil {
			t.Fatalf("AuthenticateBearerToken: %v", err)
		}
		if principal.LibraryRoles != nil {
			t.Fatalf("LibraryRoles = %v, want nil when membership repo is not wired", principal.LibraryRoles)
		}
		if principal.IsLibraryAdminOfAny() {
			t.Error("IsLibraryAdminOfAny = true with no membership repo, want false")
		}
	})
}

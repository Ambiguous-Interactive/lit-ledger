package db

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

func TestLibraryMembershipRepositoryContract(t *testing.T) {
	runRepositoryContract(t, "library_membership", func(t *testing.T, database *DB) {
		runLibraryMembershipRepositoryContract(t, database)
	})
}

func runLibraryMembershipRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	userRepo := NewUserRepository(database)
	libraryRepo := NewLibraryRepository(database)
	membershipRepo := NewLibraryMembershipRepository(database)

	grantor := createLibraryContractUser(t, userRepo, "Library Contract Grantor", "library-contract-grantor@example.test")
	userA := createLibraryContractUser(t, userRepo, "Library Contract User A", "library-contract-user-a@example.test")
	userB := createLibraryContractUser(t, userRepo, "Library Contract User B", "library-contract-user-b@example.test")

	for _, bad := range []int64{0, -1} {
		if _, err := libraryRepo.GetByID(ctx, bad); err == nil {
			t.Fatalf("GetByID(libraryID=%d) returned nil error, want positive-libraryID guard failure", bad)
		}
		if _, err := membershipRepo.Get(ctx, bad, userA.ID); err == nil {
			t.Fatalf("Get(libraryID=%d) returned nil error, want positive-libraryID guard failure", bad)
		}
		if _, err := membershipRepo.ListByLibrary(ctx, bad); err == nil {
			t.Fatalf("ListByLibrary(libraryID=%d) returned nil error, want positive-libraryID guard failure", bad)
		}
	}
	for _, bad := range []int64{0, -1} {
		if _, err := membershipRepo.Get(ctx, 1, bad); err == nil {
			t.Fatalf("Get(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
		if _, err := membershipRepo.ListByUser(ctx, bad); err == nil {
			t.Fatalf("ListByUser(userID=%d) returned nil error, want positive-userID guard failure", bad)
		}
	}

	libraryAlpha := &models.Library{
		Name:            "Library Contract Alpha",
		Description:     "shared contract collection",
		CreatedByUserID: &grantor.ID,
	}
	if _, err := libraryRepo.Create(ctx, libraryAlpha); err != nil {
		t.Fatalf("Create(library alpha) returned error: %v", err)
	}
	if libraryAlpha.ID <= 0 {
		t.Fatalf("Create(library alpha) ID = %d, want > 0", libraryAlpha.ID)
	}
	gotLibrary, err := libraryRepo.GetByID(ctx, libraryAlpha.ID)
	if err != nil {
		t.Fatalf("GetByID(library alpha) returned error: %v", err)
	}
	if gotLibrary.Name != libraryAlpha.Name || gotLibrary.Description != libraryAlpha.Description ||
		gotLibrary.CreatedByUserID == nil || *gotLibrary.CreatedByUserID != grantor.ID {
		t.Fatalf("GetByID(library alpha) = %+v, want %+v", gotLibrary, libraryAlpha)
	}

	libraryBeta := &models.Library{Name: "Library Contract Beta"}
	if _, err := libraryRepo.Create(ctx, libraryBeta); err != nil {
		t.Fatalf("Create(library beta) returned error: %v", err)
	}

	if _, err := membershipRepo.Get(ctx, libraryAlpha.ID, userA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(missing membership) error = %v, want ErrNotFound", err)
	}
	for _, badRole := range []string{"", "instance_admin", "owner"} {
		err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
			LibraryID: libraryAlpha.ID,
			UserID:    userA.ID,
			Role:      badRole,
		})
		if err == nil {
			t.Fatalf("Upsert(role=%q) returned nil error, want role validation failure", badRole)
		}
	}
	activeWithRevokedAt := models.Now()
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryAlpha.ID,
		UserID:    userA.ID,
		Role:      models.InvitationRoleReader,
		RevokedAt: &activeWithRevokedAt,
	}); err == nil {
		t.Fatal("Upsert(active role with RevokedAt) returned nil error, want contradictory state rejection")
	}

	userAGrant := &models.LibraryMembership{
		LibraryID:       libraryAlpha.ID,
		UserID:          userA.ID,
		Role:            models.InvitationRoleReader,
		GrantedByUserID: &grantor.ID,
	}
	if err := membershipRepo.Upsert(ctx, userAGrant); err != nil {
		t.Fatalf("Upsert(userA reader) returned error: %v", err)
	}
	gotMembership, err := membershipRepo.Get(ctx, libraryAlpha.ID, userA.ID)
	if err != nil {
		t.Fatalf("Get(userA reader) returned error: %v", err)
	}
	assertLibraryMembership(t, gotMembership, libraryAlpha.ID, userA.ID, models.InvitationRoleReader, &grantor.ID)

	userAGrant.Role = models.InvitationRoleRevoked
	userAGrant.RevokedAt = nil
	if err := membershipRepo.Upsert(ctx, userAGrant); err != nil {
		t.Fatalf("Upsert(userA revoked update) returned error: %v", err)
	}
	gotMembership, err = membershipRepo.Get(ctx, libraryAlpha.ID, userA.ID)
	if err != nil {
		t.Fatalf("Get(userA revoked update) returned error: %v", err)
	}
	assertLibraryMembership(t, gotMembership, libraryAlpha.ID, userA.ID, models.InvitationRoleRevoked, &grantor.ID)
	if gotMembership.RevokedAt == nil {
		t.Fatalf("Get(userA revoked update) RevokedAt = nil, want persisted timestamp")
	}

	userAGrant.Role = models.InvitationRoleContributor
	userAGrant.RevokedAt = nil
	if err := membershipRepo.Upsert(ctx, userAGrant); err != nil {
		t.Fatalf("Upsert(userA contributor restore) returned error: %v", err)
	}
	gotMembership, err = membershipRepo.Get(ctx, libraryAlpha.ID, userA.ID)
	if err != nil {
		t.Fatalf("Get(userA contributor restore) returned error: %v", err)
	}
	assertLibraryMembership(t, gotMembership, libraryAlpha.ID, userA.ID, models.InvitationRoleContributor, &grantor.ID)
	if gotMembership.RevokedAt != nil {
		t.Fatalf("Get(userA contributor restore) RevokedAt = %v, want nil for active role", gotMembership.RevokedAt)
	}

	userBGrant := &models.LibraryMembership{
		LibraryID:       libraryAlpha.ID,
		UserID:          userB.ID,
		Role:            models.InvitationRoleLibraryAdmin,
		GrantedByUserID: &grantor.ID,
	}
	if err := membershipRepo.Upsert(ctx, userBGrant); err != nil {
		t.Fatalf("Upsert(userB admin) returned error: %v", err)
	}
	userABetaGrant := &models.LibraryMembership{
		LibraryID: libraryBeta.ID,
		UserID:    userA.ID,
		Role:      models.InvitationRoleReader,
	}
	if err := membershipRepo.Upsert(ctx, userABetaGrant); err != nil {
		t.Fatalf("Upsert(userA beta reader) returned error: %v", err)
	}

	alphaMemberships, err := membershipRepo.ListByLibrary(ctx, libraryAlpha.ID)
	if err != nil {
		t.Fatalf("ListByLibrary(alpha) returned error: %v", err)
	}
	if len(alphaMemberships) != 2 {
		t.Fatalf("ListByLibrary(alpha) len = %d, want 2 in %+v", len(alphaMemberships), alphaMemberships)
	}
	if alphaMemberships[0].UserID != userA.ID || alphaMemberships[1].UserID != userB.ID {
		t.Fatalf("ListByLibrary(alpha) order/users = %+v, want userA then userB", alphaMemberships)
	}

	userAMemberships, err := membershipRepo.ListByUser(ctx, userA.ID)
	if err != nil {
		t.Fatalf("ListByUser(userA) returned error: %v", err)
	}
	if len(userAMemberships) != 2 {
		t.Fatalf("ListByUser(userA) len = %d, want 2 in %+v", len(userAMemberships), userAMemberships)
	}
	if userAMemberships[0].LibraryID != libraryAlpha.ID || userAMemberships[1].LibraryID != libraryBeta.ID {
		t.Fatalf("ListByUser(userA) order/libraries = %+v, want alpha then beta", userAMemberships)
	}
}

func createLibraryContractUser(t *testing.T, repo *UserRepository, displayName, email string) *models.User {
	t.Helper()

	user := &models.User{DisplayName: displayName, Email: email}
	if _, err := repo.Create(context.Background(), user); err != nil {
		t.Fatalf("Create(%s) returned error: %v", email, err)
	}
	return user
}

func assertLibraryMembership(t *testing.T, got *models.LibraryMembership, libraryID, userID int64, role string, grantedBy *int64) {
	t.Helper()

	if got.LibraryID != libraryID || got.UserID != userID || got.Role != role {
		t.Fatalf("membership = %+v, want library=%d user=%d role=%s", got, libraryID, userID, role)
	}
	if grantedBy == nil {
		if got.GrantedByUserID != nil {
			t.Fatalf("membership GrantedByUserID = %d, want nil", *got.GrantedByUserID)
		}
		return
	}
	if got.GrantedByUserID == nil || *got.GrantedByUserID != *grantedBy {
		t.Fatalf("membership GrantedByUserID = %v, want %d", got.GrantedByUserID, *grantedBy)
	}
	if got.CreatedAt.Time.IsZero() || got.UpdatedAt.Time.IsZero() {
		t.Fatalf("membership timestamps not persisted: %+v", got)
	}
}

func canonicalLibraryScope(libraryID int64) string {
	return fmt.Sprintf("library:%d", libraryID)
}

func runLibraryInvitationRedemptionMembershipContract(
	t *testing.T,
	database *DB,
	bootstrapRepo *IdentityBootstrapRepository,
	invitationRepo *InvitationRepository,
	inviterUserID int64,
) {
	t.Helper()

	ctx := context.Background()
	sessionRepo := NewSessionRepository(database)
	libraryRepo := NewLibraryRepository(database)
	membershipRepo := NewLibraryMembershipRepository(database)

	library := &models.Library{
		Name:            "Library Redemption Contract",
		CreatedByUserID: &inviterUserID,
	}
	if _, err := libraryRepo.Create(ctx, library); err != nil {
		t.Fatalf("Create(redemption library) returned error: %v", err)
	}

	farFuture := models.FromUnixMilli(4_102_444_800_000)
	invite := &models.Invitation{
		TargetEmail:     "library-redemption-member@example.test",
		LibraryScope:    canonicalLibraryScope(library.ID),
		Role:            models.InvitationRoleContributor,
		TokenHash:       mustIdentityContractInvitationHash(t, "library-redemption-membership-invite"),
		ExpiresAt:       farFuture,
		CreatedByUserID: &inviterUserID,
	}
	if _, err := invitationRepo.Create(ctx, invite); err != nil {
		t.Fatalf("Create(redemption invite) returned error: %v", err)
	}
	user := &models.User{DisplayName: "Library Redemption Member", Email: "library-redemption-member@example.test"}
	session := &models.Session{
		TokenHash: mustIdentityContractSessionHash(t, "library-redemption-membership-session"),
		ExpiresAt: farFuture,
	}
	admin, err := bootstrapRepo.RedeemInvitation(ctx, invite.TokenHash, user, session, false, &inviterUserID)
	if err != nil {
		t.Fatalf("RedeemInvitation(library membership) returned error: %v", err)
	}
	if admin != nil {
		t.Fatalf("RedeemInvitation(library membership) admin = %+v, want nil", admin)
	}
	membership, err := membershipRepo.Get(ctx, library.ID, user.ID)
	if err != nil {
		t.Fatalf("Get(redemption membership) returned error: %v", err)
	}
	assertLibraryMembership(t, membership, library.ID, user.ID, models.InvitationRoleContributor, &inviterUserID)
	if _, err := sessionRepo.GetByTokenHash(ctx, session.TokenHash); err != nil {
		t.Fatalf("GetByTokenHash(redemption session) returned error: %v", err)
	}
	gotInvite, err := invitationRepo.GetByTokenHash(ctx, invite.TokenHash)
	if err != nil {
		t.Fatalf("GetByTokenHash(redemption invite) returned error: %v", err)
	}
	if gotInvite.RedeemedByUserID == nil || *gotInvite.RedeemedByUserID != user.ID {
		t.Fatalf("redemption invite not marked by redeemed user: %+v", gotInvite)
	}

	for _, tc := range []struct {
		name  string
		scope string
	}{
		{name: "missing scope", scope: ""},
		{name: "malformed scope", scope: "library:not-a-number"},
		{name: "missing library", scope: "library:999999999"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokenHash := mustIdentityContractInvitationHash(t, "library-redemption-"+tc.name)
			badInvite := &models.Invitation{
				Label:           "Library Redemption " + tc.name,
				LibraryScope:    tc.scope,
				Role:            models.InvitationRoleReader,
				TokenHash:       tokenHash,
				ExpiresAt:       farFuture,
				CreatedByUserID: &inviterUserID,
			}
			if _, err := invitationRepo.Create(ctx, badInvite); err != nil {
				t.Fatalf("Create(%s invite) returned error: %v", tc.name, err)
			}
			badUser := &models.User{
				DisplayName: "Library Redemption " + tc.name,
				Email:       "library-redemption-" + tc.name + "@example.test",
			}
			badSession := &models.Session{
				TokenHash: mustIdentityContractSessionHash(t, "library-redemption-session-"+tc.name),
				ExpiresAt: farFuture,
			}
			if _, err := bootstrapRepo.RedeemInvitation(ctx, badInvite.TokenHash, badUser, badSession, false, &inviterUserID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("RedeemInvitation(%s) error = %v, want ErrNotFound", tc.name, err)
			}
			if badUser.ID != 0 || badSession.ID != 0 {
				t.Fatalf("failed %s redemption leaked IDs: user=%+v session=%+v", tc.name, badUser, badSession)
			}
			assertNoUserWithEmail(t, database, badUser.Email)
			if _, err := sessionRepo.GetByTokenHash(ctx, badSession.TokenHash); !errors.Is(err, ErrNotFound) {
				t.Fatalf("GetByTokenHash(%s rollback session) error = %v, want ErrNotFound", tc.name, err)
			}
			gotBadInvite, err := invitationRepo.GetByTokenHash(ctx, badInvite.TokenHash)
			if err != nil {
				t.Fatalf("GetByTokenHash(%s invite after failed redeem) returned error: %v", tc.name, err)
			}
			if gotBadInvite.RedeemedAt != nil || gotBadInvite.RedeemedByUserID != nil {
				t.Fatalf("%s invite was marked redeemed despite failed membership binding: %+v", tc.name, gotBadInvite)
			}
			if memberships, err := membershipRepo.ListByUser(ctx, 999999999); err == nil && len(memberships) != 0 {
				t.Fatalf("%s failed redemption created unexpected memberships: %+v", tc.name, memberships)
			}
		})
	}
}

func assertNoUserWithEmail(t *testing.T, database *DB, email string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM users WHERE email = ?")
	var count int
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; email is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, email).Scan(&count); err != nil {
		t.Fatalf("counting users for email %q: %v", email, err)
	}
	if count != 0 {
		t.Fatalf("users with email %q = %d, want 0", email, count)
	}
}

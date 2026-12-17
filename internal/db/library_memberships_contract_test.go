package db

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestLibraryMembershipRepositoryContract(t *testing.T) {
	runRepositoryContract(t, "library_membership", func(t *testing.T, database *DB) {
		runLibraryMembershipRepositoryContract(t, database)
	})
}

func TestLibraryMembershipUpsertWithAuditNoopAndRevocationGrantorContract(t *testing.T) {
	runRepositoryContract(t, "library_membership_audit", func(t *testing.T, database *DB) {
		ctx := context.Background()
		userRepo := NewUserRepository(database)
		libraryRepo := NewLibraryRepository(database)
		membershipRepo := NewLibraryMembershipRepository(database)
		auditRepo := NewAuditEventRepository(database)

		grantor := createLibraryContractUser(t, userRepo, "Library Audit Grantor", "library-audit-grantor@example.test")
		revoker := createLibraryContractUser(t, userRepo, "Library Audit Revoker", "library-audit-revoker@example.test")
		member := createLibraryContractUser(t, userRepo, "Library Audit Member", "library-audit-member@example.test")
		library := &models.Library{
			Name:            "Library Audit Contract",
			CreatedByUserID: &grantor.ID,
		}
		if _, err := libraryRepo.CreateWithAudit(ctx, library, libraryContractAuditEvent(models.AuditEventLibraryCreated, grantor.ID, 0)); err != nil {
			t.Fatalf("CreateWithAudit(library audit contract) returned error: %v", err)
		}
		assertLibraryAuditCount(t, auditRepo, models.AuditEventLibraryCreated, library.ID, 1)

		library.Name = "Library Audit Contract Updated"
		library.Description = "updated description"
		if err := libraryRepo.UpdateWithAudit(ctx, library, libraryContractAuditEvent(models.AuditEventLibraryUpdated, revoker.ID, library.ID)); err != nil {
			t.Fatalf("UpdateWithAudit(library audit contract) returned error: %v", err)
		}
		assertLibraryAuditCount(t, auditRepo, models.AuditEventLibraryUpdated, library.ID, 1)
		updatedLibrary, err := libraryRepo.GetByID(ctx, library.ID)
		if err != nil {
			t.Fatalf("GetByID(after audited library update) returned error: %v", err)
		}
		if updatedLibrary.Name != library.Name || updatedLibrary.Description != library.Description {
			t.Fatalf("GetByID(after audited library update) = %+v, want name=%q description=%q", updatedLibrary, library.Name, library.Description)
		}

		grant := &models.LibraryMembership{
			LibraryID:       library.ID,
			UserID:          member.ID,
			Role:            models.InvitationRoleContributor,
			GrantedByUserID: &grantor.ID,
		}
		if err := membershipRepo.UpsertWithAudit(ctx, grant, libraryMembershipContractAuditEvent(
			models.AuditEventMembershipGranted,
			grantor.ID,
			member.ID,
			library.ID,
			models.InvitationRoleContributor,
		)); err != nil {
			t.Fatalf("UpsertWithAudit(initial grant) returned error: %v", err)
		}
		initialMembership, err := membershipRepo.Get(ctx, library.ID, member.ID)
		if err != nil {
			t.Fatalf("Get(after initial grant) returned error: %v", err)
		}
		assertLibraryMembershipAuditCount(t, auditRepo, models.AuditEventMembershipGranted, library.ID, member.ID, 1)

		duplicateGrant := &models.LibraryMembership{
			LibraryID:       library.ID,
			UserID:          member.ID,
			Role:            models.InvitationRoleContributor,
			GrantedByUserID: &revoker.ID,
		}
		if err := membershipRepo.UpsertWithAudit(ctx, duplicateGrant, libraryMembershipContractAuditEvent(
			models.AuditEventMembershipGranted,
			revoker.ID,
			member.ID,
			library.ID,
			models.InvitationRoleContributor,
		)); err != nil {
			t.Fatalf("UpsertWithAudit(duplicate grant) returned error: %v", err)
		}
		assertLibraryMembershipAuditCount(t, auditRepo, models.AuditEventMembershipGranted, library.ID, member.ID, 1)
		gotMembership, err := membershipRepo.Get(ctx, library.ID, member.ID)
		if err != nil {
			t.Fatalf("Get(after duplicate grant) returned error: %v", err)
		}
		assertLibraryMembership(t, gotMembership, library.ID, member.ID, models.InvitationRoleContributor, &grantor.ID)
		if !gotMembership.UpdatedAt.Time.Equal(initialMembership.UpdatedAt.Time) {
			t.Fatalf("duplicate grant UpdatedAt = %s, want unchanged %s", gotMembership.UpdatedAt.Time, initialMembership.UpdatedAt.Time)
		}

		member.Status = models.UserStatusDisabled
		if err := userRepo.Update(ctx, member); err != nil {
			t.Fatalf("Update(disable member) returned error: %v", err)
		}
		if err := membershipRepo.UpsertWithAudit(ctx, duplicateGrant, libraryMembershipContractAuditEvent(
			models.AuditEventMembershipGranted,
			revoker.ID,
			member.ID,
			library.ID,
			models.InvitationRoleContributor,
		)); err != nil {
			t.Fatalf("UpsertWithAudit(duplicate grant for disabled member) returned error: %v", err)
		}
		assertLibraryMembershipAuditCount(t, auditRepo, models.AuditEventMembershipGranted, library.ID, member.ID, 1)
		gotMembership, err = membershipRepo.Get(ctx, library.ID, member.ID)
		if err != nil {
			t.Fatalf("Get(after disabled duplicate grant) returned error: %v", err)
		}
		assertLibraryMembership(t, gotMembership, library.ID, member.ID, models.InvitationRoleContributor, &grantor.ID)
		if !gotMembership.UpdatedAt.Time.Equal(initialMembership.UpdatedAt.Time) {
			t.Fatalf("disabled duplicate grant UpdatedAt = %s, want unchanged %s", gotMembership.UpdatedAt.Time, initialMembership.UpdatedAt.Time)
		}
		member.Status = models.UserStatusActive
		if err := userRepo.Update(ctx, member); err != nil {
			t.Fatalf("Update(reactivate member) returned error: %v", err)
		}

		roleChange := &models.LibraryMembership{
			LibraryID:       library.ID,
			UserID:          member.ID,
			Role:            models.InvitationRoleReader,
			GrantedByUserID: &revoker.ID,
		}
		if err := membershipRepo.UpsertWithAudit(ctx, roleChange, libraryMembershipContractAuditEvent(
			models.AuditEventMembershipGranted,
			revoker.ID,
			member.ID,
			library.ID,
			models.InvitationRoleReader,
		)); err != nil {
			t.Fatalf("UpsertWithAudit(role change) returned error: %v", err)
		}
		assertLibraryMembershipAuditCount(t, auditRepo, models.AuditEventMembershipGranted, library.ID, member.ID, 2)
		gotMembership, err = membershipRepo.Get(ctx, library.ID, member.ID)
		if err != nil {
			t.Fatalf("Get(after role change) returned error: %v", err)
		}
		assertLibraryMembership(t, gotMembership, library.ID, member.ID, models.InvitationRoleReader, &revoker.ID)

		revoke := &models.LibraryMembership{
			LibraryID:       library.ID,
			UserID:          member.ID,
			Role:            models.InvitationRoleRevoked,
			GrantedByUserID: &revoker.ID,
		}
		if err := membershipRepo.UpsertWithAudit(ctx, revoke, libraryMembershipContractAuditEvent(
			models.AuditEventMembershipRevoked,
			revoker.ID,
			member.ID,
			library.ID,
			models.InvitationRoleRevoked,
		)); err != nil {
			t.Fatalf("UpsertWithAudit(revoke) returned error: %v", err)
		}
		assertLibraryMembershipAuditCount(t, auditRepo, models.AuditEventMembershipRevoked, library.ID, member.ID, 1)
		gotMembership, err = membershipRepo.Get(ctx, library.ID, member.ID)
		if err != nil {
			t.Fatalf("Get(after revoke) returned error: %v", err)
		}
		assertLibraryMembership(t, gotMembership, library.ID, member.ID, models.InvitationRoleRevoked, &revoker.ID)
		if gotMembership.RevokedAt == nil {
			t.Fatalf("Get(after revoke) RevokedAt = nil, want persisted timestamp")
		}

		regrant := &models.LibraryMembership{
			LibraryID:       library.ID,
			UserID:          member.ID,
			Role:            models.InvitationRoleContributor,
			GrantedByUserID: &grantor.ID,
		}
		if err := membershipRepo.UpsertWithAudit(ctx, regrant, libraryMembershipContractAuditEvent(
			models.AuditEventMembershipGranted,
			grantor.ID,
			member.ID,
			library.ID,
			models.InvitationRoleContributor,
		)); err != nil {
			t.Fatalf("UpsertWithAudit(regrant after revoke) returned error: %v", err)
		}
		assertLibraryMembershipAuditCount(t, auditRepo, models.AuditEventMembershipGranted, library.ID, member.ID, 3)
		gotMembership, err = membershipRepo.Get(ctx, library.ID, member.ID)
		if err != nil {
			t.Fatalf("Get(after regrant) returned error: %v", err)
		}
		assertLibraryMembership(t, gotMembership, library.ID, member.ID, models.InvitationRoleContributor, &grantor.ID)
		if gotMembership.RevokedAt != nil {
			t.Fatalf("Get(after regrant) RevokedAt = %v, want nil", gotMembership.RevokedAt)
		}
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
	libraryAlpha.Name = "  Library Contract Alpha Updated  "
	libraryAlpha.Description = "  "
	if err := libraryRepo.Update(ctx, libraryAlpha); err != nil {
		t.Fatalf("Update(library alpha) returned error: %v", err)
	}
	updatedLibraryAlpha, err := libraryRepo.GetByID(ctx, libraryAlpha.ID)
	if err != nil {
		t.Fatalf("GetByID(updated library alpha) returned error: %v", err)
	}
	if updatedLibraryAlpha.Name != "Library Contract Alpha Updated" || updatedLibraryAlpha.Description != "" {
		t.Fatalf("GetByID(updated library alpha) = %+v, want trimmed name and empty description", updatedLibraryAlpha)
	}
	if updatedLibraryAlpha.CreatedByUserID == nil || *updatedLibraryAlpha.CreatedByUserID != grantor.ID {
		t.Fatalf("GetByID(updated library alpha) CreatedByUserID = %v, want %d", updatedLibraryAlpha.CreatedByUserID, grantor.ID)
	}
	if err := libraryRepo.Update(ctx, &models.Library{ID: 9_999_999, Name: "Missing Library"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing library) error = %v, want ErrNotFound", err)
	}

	libraryBeta := &models.Library{Name: "Library Contract Beta"}
	if _, err := libraryRepo.Create(ctx, libraryBeta); err != nil {
		t.Fatalf("Create(library beta) returned error: %v", err)
	}
	allLibraries, allLibrariesTotal, err := libraryRepo.List(ctx, 10, 0)
	if err != nil {
		t.Fatalf("List(libraries) returned error: %v", err)
	}
	if allLibrariesTotal < 2 {
		t.Fatalf("List(libraries) total = %d, want at least 2", allLibrariesTotal)
	}
	assertLibraryListContains(t, allLibraries, libraryAlpha.ID, libraryBeta.ID)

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
	visibleToUserA, visibleToUserATotal, err := libraryRepo.ListVisibleToUser(ctx, userA.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListVisibleToUser(userA) returned error: %v", err)
	}
	if visibleToUserATotal != 2 {
		t.Fatalf("ListVisibleToUser(userA) total = %d, want 2", visibleToUserATotal)
	}
	assertLibraryListExactly(t, visibleToUserA, libraryAlpha.ID, libraryBeta.ID)
	visibleToUserB, visibleToUserBTotal, err := libraryRepo.ListVisibleToUser(ctx, userB.ID, 10, 0)
	if err != nil {
		t.Fatalf("ListVisibleToUser(userB) returned error: %v", err)
	}
	if visibleToUserBTotal != 1 {
		t.Fatalf("ListVisibleToUser(userB) total = %d, want 1", visibleToUserBTotal)
	}
	assertLibraryListExactly(t, visibleToUserB, libraryAlpha.ID)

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

	alphaMembershipDetails, err := membershipRepo.ListByLibraryWithUsers(ctx, libraryAlpha.ID)
	if err != nil {
		t.Fatalf("ListByLibraryWithUsers(alpha) returned error: %v", err)
	}
	if len(alphaMembershipDetails) != 2 {
		t.Fatalf("ListByLibraryWithUsers(alpha) len = %d, want 2 in %+v", len(alphaMembershipDetails), alphaMembershipDetails)
	}
	if alphaMembershipDetails[0].UserID != userA.ID || alphaMembershipDetails[0].UserDisplayName != userA.DisplayName ||
		alphaMembershipDetails[0].UserEmail != userA.Email || alphaMembershipDetails[0].UserStatus != models.UserStatusActive {
		t.Fatalf("ListByLibraryWithUsers(alpha)[0] = %+v, want userA details", alphaMembershipDetails[0])
	}
	if alphaMembershipDetails[1].UserID != userB.ID || alphaMembershipDetails[1].UserDisplayName != userB.DisplayName ||
		alphaMembershipDetails[1].UserEmail != userB.Email || alphaMembershipDetails[1].UserStatus != models.UserStatusActive {
		t.Fatalf("ListByLibraryWithUsers(alpha)[1] = %+v, want userB details", alphaMembershipDetails[1])
	}

	candidate := createLibraryContractUser(t, userRepo, "Library Contract CandidateQxz Active", "library-contract-candidateqxz-active@example.test")
	otherLibraryCandidate := createLibraryContractUser(t, userRepo, "Library Contract CandidateQxz Other Library", "library-contract-candidateqxz-other@example.test")
	disabledCandidate := createLibraryContractUser(t, userRepo, "Library Contract CandidateQxz Disabled", "library-contract-candidateqxz-disabled@example.test")
	existingCandidate := createLibraryContractUser(t, userRepo, "Library Contract CandidateQxz Existing", "library-contract-candidateqxz-existing@example.test")
	disabledCandidate.Status = models.UserStatusDisabled
	if err := userRepo.Update(ctx, disabledCandidate); err != nil {
		t.Fatalf("Update(disabled candidate) returned error: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryBeta.ID,
		UserID:    otherLibraryCandidate.ID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("Upsert(other-library candidate beta membership) returned error: %v", err)
	}
	if err := membershipRepo.Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryAlpha.ID,
		UserID:    existingCandidate.ID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("Upsert(existing candidate alpha membership) returned error: %v", err)
	}

	for _, tc := range []struct {
		name    string
		query   string
		wantIDs []int64
	}{
		{
			name:    "display name substring",
			query:   "CandidateQxz",
			wantIDs: []int64{candidate.ID, otherLibraryCandidate.ID},
		},
		{
			name:    "email substring case insensitive",
			query:   "CANDIDATEQXZ-ACTIVE",
			wantIDs: []int64{candidate.ID},
		},
	} {
		t.Run("ListLibraryMembershipCandidates/"+tc.name, func(t *testing.T) {
			got, total, err := userRepo.ListLibraryMembershipCandidates(ctx, libraryAlpha.ID, tc.query, 10, 0)
			if err != nil {
				t.Fatalf("ListLibraryMembershipCandidates(%q) returned error: %v", tc.query, err)
			}
			if total != len(tc.wantIDs) {
				t.Fatalf("ListLibraryMembershipCandidates(%q) total = %d, want %d in %+v", tc.query, total, len(tc.wantIDs), got)
			}
			assertUserIDs(t, got, tc.wantIDs)
		})
	}

	for _, tc := range []struct {
		name      string
		libraryID int64
		query     string
	}{
		{name: "bad library id", libraryID: 0, query: "CandidateQxz"},
		{name: "empty query", libraryID: libraryAlpha.ID, query: "   "},
	} {
		t.Run("ListLibraryMembershipCandidates/"+tc.name, func(t *testing.T) {
			if _, _, err := userRepo.ListLibraryMembershipCandidates(ctx, tc.libraryID, tc.query, 10, 0); err == nil {
				t.Fatalf("ListLibraryMembershipCandidates(%s) returned nil error, want validation failure", tc.name)
			}
		})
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

func libraryMembershipContractAuditEvent(eventType string, actorUserID, targetUserID, libraryID int64, role string) models.AuditEvent {
	return models.AuditEvent{
		EventType:    eventType,
		Outcome:      models.AuditOutcomeSuccess,
		ActorUserID:  &actorUserID,
		TargetUserID: &targetUserID,
		LibraryID:    &libraryID,
		TargetType:   models.AuditTargetLibraryMembership,
		TargetID:     fmt.Sprintf("%s:user:%d", canonicalLibraryScope(libraryID), targetUserID),
		Metadata: map[string]string{
			"role": role,
		},
	}
}

func libraryContractAuditEvent(eventType string, actorUserID, libraryID int64) models.AuditEvent {
	event := models.AuditEvent{
		EventType:   eventType,
		Outcome:     models.AuditOutcomeSuccess,
		ActorUserID: &actorUserID,
	}
	if libraryID > 0 {
		event.LibraryID = &libraryID
		event.TargetType = models.AuditTargetLibrary
		event.TargetID = canonicalLibraryScope(libraryID)
	}
	return event
}

func assertLibraryAuditCount(t *testing.T, repo *AuditEventRepository, eventType string, libraryID int64, want int) {
	t.Helper()

	events, _, err := repo.List(context.Background(), AuditEventListFilter{
		EventType: eventType,
		LibraryID: libraryID,
		Limit:     20,
	})
	if err != nil {
		t.Fatalf("List(audit events %s) returned error: %v", eventType, err)
	}
	if len(events) != want {
		t.Fatalf("audit event %s count = %d, want %d in %+v", eventType, len(events), want, events)
	}
	for _, event := range events {
		if event.TargetType != models.AuditTargetLibrary || event.TargetID != canonicalLibraryScope(libraryID) {
			t.Fatalf("audit event %s target = %s/%s, want library/%s", eventType, event.TargetType, event.TargetID, canonicalLibraryScope(libraryID))
		}
	}
}

func assertLibraryMembershipAuditCount(t *testing.T, repo *AuditEventRepository, eventType string, libraryID, userID int64, want int) {
	t.Helper()

	events, _, err := repo.List(context.Background(), AuditEventListFilter{
		EventType: eventType,
		LibraryID: libraryID,
		Limit:     20,
	})
	if err != nil {
		t.Fatalf("List(audit events %s) returned error: %v", eventType, err)
	}
	got := 0
	for _, event := range events {
		if event.TargetUserID != nil && *event.TargetUserID == userID {
			got++
		}
	}
	if got != want {
		t.Fatalf("audit event %s count = %d, want %d in %+v", eventType, got, want, events)
	}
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

func assertLibraryListContains(t *testing.T, libraries []models.Library, wantIDs ...int64) {
	t.Helper()
	seen := map[int64]bool{}
	for _, library := range libraries {
		seen[library.ID] = true
	}
	for _, id := range wantIDs {
		if !seen[id] {
			t.Fatalf("library list missing id %d in %+v", id, libraries)
		}
	}
}

func assertLibraryListExactly(t *testing.T, libraries []models.Library, wantIDs ...int64) {
	t.Helper()
	if len(libraries) != len(wantIDs) {
		t.Fatalf("library list len = %d, want %d: %+v", len(libraries), len(wantIDs), libraries)
	}
	for i, wantID := range wantIDs {
		if libraries[i].ID != wantID {
			t.Fatalf("library list[%d] id = %d, want %d in %+v", i, libraries[i].ID, wantID, libraries)
		}
	}
}

func assertUserIDs(t *testing.T, users []models.User, wantIDs []int64) {
	t.Helper()
	if len(users) != len(wantIDs) {
		t.Fatalf("user ids len = %d, want %d: %+v", len(users), len(wantIDs), users)
	}
	for i, wantID := range wantIDs {
		if users[i].ID != wantID {
			t.Fatalf("user ids[%d] = %d, want %d in %+v", i, users[i].ID, wantID, users)
		}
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
	grant, err := bootstrapRepo.RedeemInvitation(ctx, invite.TokenHash, user, session, false, &inviterUserID)
	if err != nil {
		t.Fatalf("RedeemInvitation(library membership) returned error: %v", err)
	}
	if grant.InstanceAdmin != nil || grant.LibraryMembership == nil {
		t.Fatalf("RedeemInvitation(library membership) grant = %+v, want library membership only", grant)
	}
	assertLibraryMembership(t, grant.LibraryMembership, library.ID, user.ID, models.InvitationRoleContributor, &inviterUserID)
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

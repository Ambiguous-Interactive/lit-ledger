package api_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

type libraryListAPIResponse struct {
	Data []models.Library `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

type libraryMembershipListAPIResponse struct {
	Data []models.LibraryMembershipWithUser `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

type libraryMembershipAPIResponse struct {
	Data models.LibraryMembershipWithUser `json:"data"`
}

func TestLibrariesListScopesToPrincipalMemberships(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := defaultAuthTokenForTest(t, e)
	alice := seedBookAuthzPrincipal(t, database, "libraries-list-alice@example.test")
	bob := seedBookAuthzPrincipal(t, database, "libraries-list-bob@example.test")
	libraryA := seedBookAuthzLibrary(t, database, "Visible Library A")
	libraryB := seedBookAuthzLibrary(t, database, "Hidden Library B")
	seedBookAuthzMembership(t, database, libraryA.ID, alice.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryB.ID, bob.UserID, models.InvitationRoleReader)

	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/libraries?limit=100", "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("member library list status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var memberResp libraryListAPIResponse
	parseJSON(t, rec.Body, &memberResp)
	if memberResp.Meta.Total != 1 {
		t.Fatalf("member library list total = %d, want 1: %+v", memberResp.Meta.Total, memberResp.Data)
	}
	assertLibraryIDs(t, memberResp.Data, []int64{libraryA.ID})

	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/libraries?limit=100", "", bearer(adminToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin library list status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var adminResp libraryListAPIResponse
	parseJSON(t, rec.Body, &adminResp)
	if adminResp.Meta.Total < 2 {
		t.Fatalf("admin library list total = %d, want at least 2: %+v", adminResp.Meta.Total, adminResp.Data)
	}
	assertLibraryContainsIDs(t, adminResp.Data, libraryA.ID, libraryB.ID)
}

func TestLibraryMembershipManagementPerLibraryAuthorizationAndAudit(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := defaultAuthTokenForTest(t, e)
	alice := seedBookAuthzPrincipal(t, database, "membership-admin-alice@example.test")
	carol := seedBookAuthzPrincipal(t, database, "membership-admin-carol@example.test")
	bob := seedBookAuthzPrincipal(t, database, "membership-target-bob@example.test")
	libraryA := seedBookAuthzLibrary(t, database, "Membership Managed A")
	libraryB := seedBookAuthzLibrary(t, database, "Membership Hidden B")
	seedBookAuthzMembership(t, database, libraryA.ID, alice.UserID, models.InvitationRoleLibraryAdmin)

	rec := doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/library-memberships?libraryId=%d", libraryA.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("library admin member list status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var listResp libraryMembershipListAPIResponse
	parseJSON(t, rec.Body, &listResp)
	if listResp.Meta.Total != 1 || len(listResp.Data) != 1 || listResp.Data[0].UserID != alice.UserID ||
		listResp.Data[0].UserDisplayName == "" || listResp.Data[0].UserStatus != models.UserStatusActive {
		t.Fatalf("member list response = %+v, want alice membership with user details", listResp)
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/library-memberships?libraryId=%d", libraryB.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-library member list status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	seedBookAuthzMembership(t, database, libraryA.ID, carol.UserID, models.InvitationRoleLibraryAdmin)

	grantBody := fmt.Sprintf(`{"libraryId":%d,"userId":%d,"role":"contributor"}`, libraryA.ID, bob.UserID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/library-memberships", grantBody, bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("grant membership status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var grantResp libraryMembershipAPIResponse
	parseJSON(t, rec.Body, &grantResp)
	if grantResp.Data.LibraryID != libraryA.ID || grantResp.Data.UserID != bob.UserID ||
		grantResp.Data.Role != models.InvitationRoleContributor ||
		grantResp.Data.GrantedByUserID == nil || *grantResp.Data.GrantedByUserID != alice.UserID {
		t.Fatalf("grant response = %+v, want bob contributor granted by alice", grantResp.Data)
	}
	assertAuditEventPresent(t, e, adminToken, models.AuditEventMembershipGranted, func(event models.AuditEvent) bool {
		return event.ActorUserID != nil && *event.ActorUserID == alice.UserID &&
			event.TargetUserID != nil && *event.TargetUserID == bob.UserID &&
			event.LibraryID != nil && *event.LibraryID == libraryA.ID &&
			event.TargetType == models.AuditTargetLibraryMembership &&
			event.Metadata["role"] == models.InvitationRoleContributor &&
			event.Metadata["newRole"] == models.InvitationRoleContributor &&
			event.Metadata["previousRole"] == ""
	})

	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/library-memberships", grantBody, bearer(carol.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate grant membership status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var duplicateGrantResp libraryMembershipAPIResponse
	parseJSON(t, rec.Body, &duplicateGrantResp)
	if duplicateGrantResp.Data.GrantedByUserID == nil || *duplicateGrantResp.Data.GrantedByUserID != alice.UserID {
		t.Fatalf("duplicate grant response grantedByUserId = %v, want original grantor alice", duplicateGrantResp.Data.GrantedByUserID)
	}
	assertAuditEventCount(t, e, adminToken, models.AuditEventMembershipGranted, libraryA.ID, func(event models.AuditEvent) bool {
		return event.TargetUserID != nil && *event.TargetUserID == bob.UserID
	}, 1)

	disableLibraryMembershipTestUser(t, database, bob.UserID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/library-memberships", grantBody, bearer(carol.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate grant for disabled target status = %d, want 200 no-op. body=%s", rec.Code, rec.Body.String())
	}
	var disabledDuplicateResp libraryMembershipAPIResponse
	parseJSON(t, rec.Body, &disabledDuplicateResp)
	if disabledDuplicateResp.Data.GrantedByUserID == nil || *disabledDuplicateResp.Data.GrantedByUserID != alice.UserID {
		t.Fatalf("disabled duplicate grant response grantedByUserId = %v, want original grantor alice", disabledDuplicateResp.Data.GrantedByUserID)
	}
	assertAuditEventCount(t, e, adminToken, models.AuditEventMembershipGranted, libraryA.ID, func(event models.AuditEvent) bool {
		return event.TargetUserID != nil && *event.TargetUserID == bob.UserID
	}, 1)

	crossBody := fmt.Sprintf(`{"libraryId":%d,"userId":%d,"role":"reader"}`, libraryB.ID, bob.UserID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/library-memberships", crossBody, bearer(alice.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-library grant status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	revokeBody := fmt.Sprintf(`{"libraryId":%d,"userId":%d,"role":"revoked"}`, libraryA.ID, bob.UserID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/library-memberships", revokeBody, bearer(carol.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke membership status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var revokeResp libraryMembershipAPIResponse
	parseJSON(t, rec.Body, &revokeResp)
	if revokeResp.Data.Role != models.InvitationRoleRevoked || revokeResp.Data.RevokedAt == nil ||
		revokeResp.Data.GrantedByUserID == nil || *revokeResp.Data.GrantedByUserID != alice.UserID {
		t.Fatalf("revoke response = %+v, want revoked role with timestamp and original grantor alice", revokeResp.Data)
	}
	assertAuditEventPresent(t, e, adminToken, models.AuditEventMembershipRevoked, func(event models.AuditEvent) bool {
		return event.ActorUserID != nil && *event.ActorUserID == carol.UserID &&
			event.TargetUserID != nil && *event.TargetUserID == bob.UserID &&
			event.LibraryID != nil && *event.LibraryID == libraryA.ID &&
			event.TargetType == models.AuditTargetLibraryMembership &&
			event.Metadata["role"] == models.InvitationRoleRevoked &&
			event.Metadata["previousRole"] == models.InvitationRoleContributor &&
			event.Metadata["newRole"] == models.InvitationRoleRevoked
	})
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/library-memberships", revokeBody, bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second revoke membership status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	assertAuditEventCount(t, e, adminToken, models.AuditEventMembershipRevoked, libraryA.ID, func(event models.AuditEvent) bool {
		return event.TargetUserID != nil && *event.TargetUserID == bob.UserID
	}, 1)
}

func disableLibraryMembershipTestUser(t *testing.T, database *db.DB, userID int64) {
	t.Helper()

	userRepo := db.NewUserRepository(database)
	user, err := userRepo.GetByID(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetByID(disable user %d) returned error: %v", userID, err)
	}
	user.Status = models.UserStatusDisabled
	if err := userRepo.Update(context.Background(), user); err != nil {
		t.Fatalf("Update(disable user %d) returned error: %v", userID, err)
	}
}

func assertLibraryIDs(t *testing.T, libraries []models.Library, want []int64) {
	t.Helper()
	if len(libraries) != len(want) {
		t.Fatalf("library ids len = %d, want %d: %+v", len(libraries), len(want), libraries)
	}
	for i, wantID := range want {
		if libraries[i].ID != wantID {
			t.Fatalf("library ids[%d] = %d, want %d in %+v", i, libraries[i].ID, wantID, libraries)
		}
	}
}

func assertLibraryContainsIDs(t *testing.T, libraries []models.Library, wantIDs ...int64) {
	t.Helper()
	seen := map[int64]bool{}
	for _, library := range libraries {
		seen[library.ID] = true
	}
	for _, wantID := range wantIDs {
		if !seen[wantID] {
			t.Fatalf("library list missing id %d in %+v", wantID, libraries)
		}
	}
}

func assertAuditEventCount(t *testing.T, e *echo.Echo, adminToken, eventType string, libraryID int64, match func(models.AuditEvent) bool, want int) {
	t.Helper()
	path := fmt.Sprintf("/api/audit/events?eventType=%s&libraryId=%d&limit=20", eventType, libraryID)
	rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", bearer(adminToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("audit count list status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp auditEventAPIResponse
	parseJSON(t, rec.Body, &resp)
	got := 0
	for _, event := range resp.Data {
		if event.EventType == eventType && match(event) {
			got++
		}
	}
	if got != want {
		t.Fatalf("audit event %s count = %d, want %d in %+v", eventType, got, want, resp.Data)
	}
}

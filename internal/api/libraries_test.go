package api_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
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

type libraryMembershipCandidateListAPIResponse struct {
	Data []struct {
		UserID          int64  `json:"userId"`
		UserDisplayName string `json:"userDisplayName"`
		UserEmail       string `json:"userEmail"`
	} `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

type libraryMembershipAPIResponse struct {
	Data models.LibraryMembershipWithUser `json:"data"`
}

type libraryAPIResponse struct {
	Data models.Library `json:"data"`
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

func TestLibraryMetadataManagementAuthorizationAndAudit(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := defaultAuthTokenForTest(t, e)
	alice := seedBookAuthzPrincipal(t, database, "library-metadata-alice@example.test")
	reader := seedBookAuthzPrincipal(t, database, "library-metadata-reader@example.test")
	seedBookAuthzMembership(t, database, models.DefaultLibraryID, reader.UserID, models.InvitationRoleReader)

	for _, tc := range []struct {
		name       string
		method     string
		body       string
		token      string
		wantStatus int
	}{
		{
			name:       "non-admin cannot create",
			method:     http.MethodPost,
			body:       `{"name":"Denied Library"}`,
			token:      alice.Token,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "reader cannot update",
			method:     http.MethodPut,
			body:       fmt.Sprintf(`{"libraryId":%d,"name":"Reader Update"}`, models.DefaultLibraryID),
			token:      reader.Token,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "admin update requires library id",
			method:     http.MethodPut,
			body:       `{"name":"Missing ID"}`,
			token:      adminToken,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "admin create rejects caller supplied id",
			method:     http.MethodPost,
			body:       `{"libraryId":99,"name":"ID Rejected"}`,
			token:      adminToken,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "admin create rejects explicit zero id",
			method:     http.MethodPost,
			body:       `{"libraryId":0,"name":"Zero ID Rejected"}`,
			token:      adminToken,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "admin create rejects explicit null id",
			method:     http.MethodPost,
			body:       `{"libraryId":null,"name":"Null ID Rejected"}`,
			token:      adminToken,
			wantStatus: http.StatusBadRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, tc.method, "/api/libraries", tc.body, bearer(tc.token))
			if rec.Code != tc.wantStatus {
				t.Fatalf("%s status = %d, want %d. body=%s", tc.name, rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}

	createBody := `{"name":"  Managed Metadata Library  ","description":"  Created from API  "}`
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/libraries", createBody, bearer(adminToken))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create library status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var createResp libraryAPIResponse
	parseJSON(t, rec.Body, &createResp)
	if createResp.Data.ID <= 0 || createResp.Data.Name != "Managed Metadata Library" ||
		createResp.Data.Description != "Created from API" || createResp.Data.CreatedByUserID == nil ||
		createResp.Data.CreatedAt.Time.IsZero() || createResp.Data.UpdatedAt.Time.IsZero() {
		t.Fatalf("create library response = %+v, want trimmed persisted library", createResp.Data)
	}
	assertAuditEventPresent(t, e, adminToken, models.AuditEventLibraryCreated, func(event models.AuditEvent) bool {
		return event.LibraryID != nil && *event.LibraryID == createResp.Data.ID &&
			event.TargetType == models.AuditTargetLibrary &&
			event.TargetID == models.FormatLibraryScope(createResp.Data.ID)
	})

	adminUpdateBody := fmt.Sprintf(`{"libraryId":%d,"name":"  Admin Renamed Library  ","description":"  Admin description  "}`, createResp.Data.ID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/libraries", adminUpdateBody, bearer(adminToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("instance-admin update library status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var adminUpdateResp libraryAPIResponse
	parseJSON(t, rec.Body, &adminUpdateResp)
	if adminUpdateResp.Data.ID != createResp.Data.ID || adminUpdateResp.Data.Name != "Admin Renamed Library" ||
		adminUpdateResp.Data.Description != "Admin description" {
		t.Fatalf("instance-admin update response = %+v, want trimmed updated library", adminUpdateResp.Data)
	}
	assertAuditEventPresent(t, e, adminToken, models.AuditEventLibraryUpdated, func(event models.AuditEvent) bool {
		return event.LibraryID != nil && *event.LibraryID == createResp.Data.ID &&
			event.TargetType == models.AuditTargetLibrary &&
			event.TargetID == models.FormatLibraryScope(createResp.Data.ID)
	})

	seedBookAuthzMembership(t, database, createResp.Data.ID, alice.UserID, models.InvitationRoleLibraryAdmin)
	libraryB := seedBookAuthzLibrary(t, database, "Library Metadata Hidden B")

	expectedAliceUpdateAudits := 0
	for _, tc := range []struct {
		name     string
		body     string
		wantName string
	}{
		{
			name:     "blank description clears",
			body:     fmt.Sprintf(`{"libraryId":%d,"name":"  Library Renamed  ","description":"  "}`, createResp.Data.ID),
			wantName: "Library Renamed",
		},
		{
			name:     "omitted description clears",
			body:     fmt.Sprintf(`{"libraryId":%d,"name":"  Library Omitted Description  "}`, createResp.Data.ID),
			wantName: "Library Omitted Description",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreBody := fmt.Sprintf(`{"libraryId":%d,"name":"  Library With Description  ","description":"  Restored description  "}`, createResp.Data.ID)
			rec := doRequestWithHeaders(t, e, http.MethodPut, "/api/libraries", restoreBody, bearer(adminToken))
			if rec.Code != http.StatusOK {
				t.Fatalf("restore library description status = %d, want 200. body=%s", rec.Code, rec.Body.String())
			}

			rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/libraries", tc.body, bearer(alice.Token))
			if rec.Code != http.StatusOK {
				t.Fatalf("library-admin update own library status = %d, want 200. body=%s", rec.Code, rec.Body.String())
			}
			var updateResp libraryAPIResponse
			parseJSON(t, rec.Body, &updateResp)
			if updateResp.Data.ID != createResp.Data.ID || updateResp.Data.Name != tc.wantName || updateResp.Data.Description != "" {
				t.Fatalf("update library response = %+v, want renamed library with empty description", updateResp.Data)
			}
			expectedAliceUpdateAudits++
			assertAuditEventCount(t, e, adminToken, models.AuditEventLibraryUpdated, createResp.Data.ID, func(event models.AuditEvent) bool {
				return event.ActorUserID != nil && *event.ActorUserID == alice.UserID &&
					event.LibraryID != nil && *event.LibraryID == createResp.Data.ID &&
					event.TargetType == models.AuditTargetLibrary &&
					event.TargetID == models.FormatLibraryScope(createResp.Data.ID)
			}, expectedAliceUpdateAudits)
		})
	}

	crossBody := fmt.Sprintf(`{"libraryId":%d,"name":"Cross Library Rename"}`, libraryB.ID)
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/libraries", crossBody, bearer(alice.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("library-admin cross-library update status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	missingBody := `{"libraryId":99999999,"name":"Missing Library"}`
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/libraries", missingBody, bearer(adminToken))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("admin update missing library status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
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

	candidatePath := fmt.Sprintf("/api/library-membership-candidates?libraryId=%d&query=target&limit=5", libraryA.ID)
	rec = doRequestWithHeaders(t, e, http.MethodGet, candidatePath, "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("library admin candidate search status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var candidateResp libraryMembershipCandidateListAPIResponse
	parseJSON(t, rec.Body, &candidateResp)
	if candidateResp.Meta.Total != 1 || candidateResp.Meta.Limit != 5 || len(candidateResp.Data) != 1 ||
		candidateResp.Data[0].UserID != bob.UserID || candidateResp.Data[0].UserDisplayName == "" ||
		candidateResp.Data[0].UserEmail != "membership-target-bob@example.test" {
		t.Fatalf("candidate search response = %+v, want bob only", candidateResp)
	}

	aliceCandidatePath := fmt.Sprintf("/api/library-membership-candidates?libraryId=%d&query=alice", libraryA.ID)
	rec = doRequestWithHeaders(t, e, http.MethodGet, aliceCandidatePath, "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("existing-member candidate search status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	parseJSON(t, rec.Body, &candidateResp)
	if candidateResp.Meta.Total != 0 || len(candidateResp.Data) != 0 {
		t.Fatalf("existing-member candidate search response = %+v, want empty", candidateResp)
	}

	shortQueryPath := fmt.Sprintf("/api/library-membership-candidates?libraryId=%d&query=x", libraryA.ID)
	rec = doRequestWithHeaders(t, e, http.MethodGet, shortQueryPath, "", bearer(alice.Token))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("short-query candidate search status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/library-memberships?libraryId=%d", libraryB.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-library member list status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/library-membership-candidates?libraryId=%d&query=target", libraryB.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-library candidate search status = %d, want 403. body=%s", rec.Code, rec.Body.String())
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

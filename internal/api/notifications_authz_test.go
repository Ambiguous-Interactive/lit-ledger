package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// TestNotificationsAreLibraryScoped proves the Phase 6 library-scoped
// notification authorization end-to-end over HTTP:
//   - unauthenticated requests are rejected with 401;
//   - an authenticated non-member does not see library-A notifications via
//     List/UnreadCount, a GET of an invisible id is 404, and MarkAsRead/Delete
//     of an invisible id are 404;
//   - a member of library A sees only library A's notification;
//   - the instance admin (default principal) sees every notification, including
//     the SYSTEM (NULL library) one that members never see.
func TestNotificationsAreLibraryScoped(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	libraryA := seedBookAuthzLibrary(t, database, "Notif Authz Library A")
	libraryB := seedBookAuthzLibrary(t, database, "Notif Authz Library B")
	memberA := seedBookAuthzPrincipal(t, database, "notif-authz-member-a@example.test")
	noMember := seedBookAuthzPrincipal(t, database, "notif-authz-nomember@example.test")
	seedBookAuthzMembership(t, database, libraryA.ID, memberA.UserID, models.InvitationRoleReader)

	notifRepo := db.NewNotificationRepository(database)
	notifA, err := notifRepo.Create(ctx, &models.Notification{
		Type: "info", Title: "Authz Scoped A", Category: "book_saved", LibraryID: &libraryA.ID,
	})
	if err != nil {
		t.Fatalf("seeding library A notification: %v", err)
	}
	notifB, err := notifRepo.Create(ctx, &models.Notification{
		Type: "info", Title: "Authz Scoped B", Category: "book_saved", LibraryID: &libraryB.ID,
	})
	if err != nil {
		t.Fatalf("seeding library B notification: %v", err)
	}
	systemNotif, err := notifRepo.Create(ctx, &models.Notification{
		Type: "info", Title: "Authz System", Category: "backup_failed",
	})
	if err != nil {
		t.Fatalf("seeding system notification: %v", err)
	}

	// Unauthenticated → 401 on every notification route.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/notifications"},
		{http.MethodGet, "/api/notifications/unread-count"},
		{http.MethodGet, "/api/notifications/" + strconv.FormatInt(notifA, 10)},
		{http.MethodPut, "/api/notifications/" + strconv.FormatInt(notifA, 10) + "/read"},
		{http.MethodPut, "/api/notifications/read-all"},
		{http.MethodDelete, "/api/notifications/" + strconv.FormatInt(notifA, 10)},
	} {
		rec := doRequestWithHeaders(t, e, tc.method, tc.path, "", bearer("definitely-not-a-valid-token"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d, want 401. body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Member of A sees only notifA (List + UnreadCount).
	assertNotificationListIDs(t, e, bearer(memberA.Token), []int64{notifA})
	if got := notificationUnreadCount(t, e, bearer(memberA.Token)); got != 1 {
		t.Fatalf("member A unread-count = %d, want 1", got)
	}
	// Member of A GETs notifA (200) but not notifB / system (404).
	rec := doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/notifications/%d", notifA), "", bearer(memberA.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("member A GET notifA status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	for _, id := range []int64{notifB, systemNotif} {
		rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/notifications/%d", id), "", bearer(memberA.Token))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("member A GET invisible notification %d status = %d, want 404. body=%s", id, rec.Code, rec.Body.String())
		}
	}

	// Non-member of any library sees nothing.
	assertNotificationListIDs(t, e, bearer(noMember.Token), nil)
	if got := notificationUnreadCount(t, e, bearer(noMember.Token)); got != 0 {
		t.Fatalf("non-member unread-count = %d, want 0", got)
	}
	// Non-member GET / MarkAsRead / Delete of an invisible id → 404 (cannot probe).
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/notifications/%d", notifA), "", bearer(noMember.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("non-member GET notifA status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/notifications/%d/read", notifA), "", bearer(noMember.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("non-member MarkAsRead notifA status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/notifications/%d", notifA), "", bearer(noMember.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("non-member Delete notifA status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	// Member-A's mark/delete of another library's notification → 404.
	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/notifications/%d/read", notifB), "", bearer(memberA.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("member A MarkAsRead notifB status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	// Instance admin (default principal, headers nil) sees all three.
	assertNotificationListIDs(t, e, nil, []int64{notifA, notifB, systemNotif})
	if got := notificationUnreadCount(t, e, nil); got != 3 {
		t.Fatalf("admin unread-count = %d, want 3", got)
	}
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/notifications/%d", systemNotif), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin GET system notification status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
}

// assertNotificationListIDs asserts GET /api/notifications returns exactly the
// expected set of notification ids (order-independent) for the given caller.
func assertNotificationListIDs(t *testing.T, e *echo.Echo, headers map[string]string, want []int64) {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/notifications", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/notifications status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			ID        int64  `json:"id"`
			LibraryID *int64 `json:"libraryId"`
		} `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Meta.Total != len(want) {
		t.Fatalf("GET /api/notifications total = %d, want %d; body=%s", resp.Meta.Total, len(want), rec.Body.String())
	}
	gotSet := make(map[int64]struct{}, len(resp.Data))
	for _, d := range resp.Data {
		gotSet[d.ID] = struct{}{}
	}
	for _, id := range want {
		if _, ok := gotSet[id]; !ok {
			t.Fatalf("GET /api/notifications missing expected id %d; got %+v", id, resp.Data)
		}
	}
}

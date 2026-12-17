package api_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// TestNotificationReadStateIsUserScoped proves the Phase 5 per-user notification
// read-state behavior end-to-end on Phase 6 library-scoped notifications: the
// notifications are scoped to a library the second user is an active member of,
// so both the instance admin (who sees all) and the member see them, but read
// state is per-user. One user marking a notification read does not change the
// other's unread count / list, and unauthenticated calls are rejected with 401.
func TestNotificationReadStateIsUserScoped(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	second := seedBookAuthzPrincipal(t, database, "notif-scope-second@example.test")
	secondToken := second.Token
	library := seedBookAuthzLibrary(t, database, "Notif Read State Scope Library")
	seedBookAuthzMembership(t, database, library.ID, second.UserID, models.InvitationRoleReader)

	// Seed two library-scoped notifications via the repository (notifications are
	// created by the system, not via a public POST endpoint). Both the admin and
	// the library member can see them.
	notifRepo := db.NewNotificationRepository(database)
	ctx := context.Background()
	id1, err := notifRepo.Create(ctx, &models.Notification{Type: "info", Title: "Scoped One", Category: "book_saved", LibraryID: &library.ID})
	if err != nil {
		t.Fatalf("seeding notification 1: %v", err)
	}
	id2, err := notifRepo.Create(ctx, &models.Notification{Type: "info", Title: "Scoped Two", Category: "book_saved", LibraryID: &library.ID})
	if err != nil {
		t.Fatalf("seeding notification 2: %v", err)
	}

	// Both users see both notifications as unread initially.
	if got := notificationUnreadCount(t, e, nil); got != 2 {
		t.Fatalf("admin initial unread = %d, want 2", got)
	}
	if got := notificationUnreadCount(t, e, bearer(secondToken)); got != 2 {
		t.Fatalf("second user initial unread = %d, want 2", got)
	}

	// Admin marks notification 1 read. This must NOT affect the second user.
	rec := doRequest(t, e, http.MethodPut, "/api/notifications/"+strconv.FormatInt(id1, 10)+"/read", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("admin mark-as-read status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	if got := notificationUnreadCount(t, e, nil); got != 1 {
		t.Fatalf("admin unread after mark-as-read = %d, want 1", got)
	}
	if got := notificationUnreadCount(t, e, bearer(secondToken)); got != 2 {
		t.Fatalf("second user unread after admin mark-as-read = %d, want 2 (cross-user read leak)", got)
	}

	// Admin's GetByID shows notification 1 read; second user's shows unread.
	if !notificationIsRead(t, e, nil, id1) {
		t.Fatalf("admin GetByID(notif1).isRead = false, want true")
	}
	if notificationIsRead(t, e, bearer(secondToken), id1) {
		t.Fatalf("second user GetByID(notif1).isRead = true, want false (cross-user read leak)")
	}

	// Second user marks all read; admin still has 1 unread.
	rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/notifications/read-all", "", bearer(secondToken))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("second user mark-all status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	if got := notificationUnreadCount(t, e, bearer(secondToken)); got != 0 {
		t.Fatalf("second user unread after mark-all = %d, want 0", got)
	}
	if got := notificationUnreadCount(t, e, nil); got != 1 {
		t.Fatalf("admin unread after second user mark-all = %d, want 1 (cross-user mark-all leak)", got)
	}

	// Admin deletes notification 2. Delete is an inbox hide for the caller, not
	// a global row delete: admin no longer sees it, but the second user still
	// can.
	rec = doRequest(t, e, http.MethodDelete, "/api/notifications/"+strconv.FormatInt(id2, 10), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("admin delete status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, e, http.MethodGet, "/api/notifications/"+strconv.FormatInt(id2, 10), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("admin GetByID(deleted notification) status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/notifications/"+strconv.FormatInt(id2, 10), "", bearer(secondToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("second user GetByID(admin-deleted notification) status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if got := notificationUnreadCount(t, e, nil); got != 0 {
		t.Fatalf("admin unread after delete = %d, want 0", got)
	}

	// Unauthenticated list / unread-count / mark-as-read / mark-all → 401.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/notifications", ""},
		{http.MethodGet, "/api/notifications/unread-count", ""},
		{http.MethodGet, "/api/notifications/" + strconv.FormatInt(id1, 10), ""},
		{http.MethodPut, "/api/notifications/" + strconv.FormatInt(id1, 10) + "/read", ""},
		{http.MethodPut, "/api/notifications/read-all", ""},
		{http.MethodDelete, "/api/notifications/" + strconv.FormatInt(id1, 10), ""},
	} {
		rec = doRequestWithHeaders(t, e, tc.method, tc.path, tc.body, bearer("definitely-not-a-valid-token"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d, want 401. body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// TestRecommendationDismissalIsUserScoped proves the Phase 5 per-user
// recommendation dismissal behavior end-to-end: recommendations are global
// broadcast rows, but dismissal state is per-user. One user dismissing a
// recommendation does not hide it from another user, and unauthenticated calls
// are rejected with 401.
func TestRecommendationDismissalIsUserScoped(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)

	bookID := seedRecommendationScopeBook(t, database)
	libraryID := mustBookAuthzBookLibraryID(t, database, bookID)
	second := seedBookAuthzPrincipal(t, database, "rec-scope-second@example.test")
	seedBookAuthzMembership(t, database, libraryID, second.UserID, models.InvitationRoleReader)
	recRepo := db.NewRecommendationRepository(database)
	ctx := context.Background()
	dismissID, err := recRepo.Create(ctx, &models.Recommendation{
		BookID: bookID, Title: "Rec To Dismiss", Confidence: 0.9, Source: "llm", GeneratedAt: models.Now(),
	})
	if err != nil {
		t.Fatalf("seeding recommendation to dismiss: %v", err)
	}
	keepID, err := recRepo.Create(ctx, &models.Recommendation{
		BookID: bookID, Title: "Rec To Keep", Confidence: 0.8, Source: "llm", GeneratedAt: models.Now(),
	})
	if err != nil {
		t.Fatalf("seeding recommendation to keep: %v", err)
	}
	_ = keepID

	bookPath := "/api/books/" + strconv.FormatInt(bookID, 10) + "/recommendations"

	// Both users see both recommendations for the book.
	if got := bookRecommendationCount(t, e, nil, bookPath); got != 2 {
		t.Fatalf("admin initial recommendations = %d, want 2", got)
	}
	if got := bookRecommendationCount(t, e, bearer(second.Token), bookPath); got != 2 {
		t.Fatalf("second user initial recommendations = %d, want 2", got)
	}

	// Admin dismisses one recommendation. It must vanish for the admin only.
	rec := doRequest(t, e, http.MethodPost, "/api/recommendations/"+strconv.FormatInt(dismissID, 10)+"/dismiss", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("admin dismiss status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	if got := bookRecommendationCount(t, e, nil, bookPath); got != 1 {
		t.Fatalf("admin recommendations after dismiss = %d, want 1", got)
	}
	if got := bookRecommendationCount(t, e, bearer(second.Token), bookPath); got != 2 {
		t.Fatalf("second user recommendations after admin dismiss = %d, want 2 (cross-user dismiss leak)", got)
	}

	// Admin's recent list also excludes the dismissed rec; second user's includes it.
	if adminRecent := recentRecommendationTitles(t, e, nil); containsTitle(adminRecent, "Rec To Dismiss") {
		t.Fatalf("admin recent list still contains the dismissed recommendation: %v", adminRecent)
	}
	if secondRecent := recentRecommendationTitles(t, e, bearer(second.Token)); !containsTitle(secondRecent, "Rec To Dismiss") {
		t.Fatalf("second user recent list missing the recommendation admin dismissed: %v", secondRecent)
	}

	// Unauthenticated dismiss / book-recommendations / recent → 401.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, bookPath, ""},
		{http.MethodGet, "/api/recommendations", ""},
		{http.MethodPost, "/api/recommendations/" + strconv.FormatInt(dismissID, 10) + "/dismiss", ""},
	} {
		rec = doRequestWithHeaders(t, e, tc.method, tc.path, tc.body, bearer("definitely-not-a-valid-token"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d, want 401. body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// --- helpers -----------------------------------------------------------------

func notificationUnreadCount(t *testing.T, e *echo.Echo, headers map[string]string) int {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/notifications/unread-count", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("unread-count status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	return resp.Data.Count
}

func notificationIsRead(t *testing.T, e *echo.Echo, headers map[string]string, id int64) bool {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/notifications/"+strconv.FormatInt(id, 10), "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("notification GetByID status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			IsRead bool `json:"isRead"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	return resp.Data.IsRead
}

func bookRecommendationCount(t *testing.T, e *echo.Echo, headers map[string]string, bookPath string) int {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, bookPath, "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("book recommendations status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			Title string `json:"title"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	return len(resp.Data)
}

func recentRecommendationTitles(t *testing.T, e *echo.Echo, headers map[string]string) []string {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/recommendations", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("recent recommendations status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			Title string `json:"title"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	out := make([]string, 0, len(resp.Data))
	for _, d := range resp.Data {
		out = append(out, d.Title)
	}
	return out
}

func containsTitle(titles []string, want string) bool {
	for _, t := range titles {
		if t == want {
			return true
		}
	}
	return false
}

func seedRecommendationScopeBook(t *testing.T, database *db.DB) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	if err := database.Writer().QueryRowContext(context.Background(), query,
		"Recommendation Scope Book", "manual", models.MediaTypeUnknown,
		int64(1_700_000_000_000), int64(1_700_000_000_000),
	).Scan(&id); err != nil {
		t.Fatalf("seeding recommendation scope book: %v", err)
	}
	return id
}

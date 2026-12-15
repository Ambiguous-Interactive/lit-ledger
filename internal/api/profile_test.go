package api_test

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// profileResp mirrors the ItemResponse[profilePayload] envelope.
type profileResp struct {
	Data struct {
		User struct {
			ID          int64  `json:"id"`
			DisplayName string `json:"displayName"`
			Status      string `json:"status"`
		} `json:"user"`
		Preferences struct {
			NotificationPreferences struct {
				EmailEnabled           bool `json:"emailEnabled"`
				PushEnabled            bool `json:"pushEnabled"`
				RecommendationsEnabled bool `json:"recommendationsEnabled"`
			} `json:"notificationPreferences"`
			ReadingPreferences struct {
				Theme           string `json:"theme"`
				DefaultBookView string `json:"defaultBookView"`
			} `json:"readingPreferences"`
		} `json:"preferences"`
	} `json:"data"`
}

func getProfile(t *testing.T, e *echo.Echo, headers map[string]string) profileResp {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/profile", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/profile status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp profileResp
	parseJSON(t, rec.Body, &resp)
	return resp
}

// TestProfileGetDefaults proves GET /api/profile returns the default
// preferences (every notification channel enabled, system theme, grid view)
// for a user with no stored preferences row.
func TestProfileGetDefaults(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	resp := getProfile(t, e, nil)
	prefs := resp.Data.Preferences
	if !prefs.NotificationPreferences.EmailEnabled ||
		!prefs.NotificationPreferences.PushEnabled ||
		!prefs.NotificationPreferences.RecommendationsEnabled {
		t.Fatalf("default notification prefs = %+v, want all true", prefs.NotificationPreferences)
	}
	if prefs.ReadingPreferences.Theme != "system" {
		t.Fatalf("default theme = %q, want system", prefs.ReadingPreferences.Theme)
	}
	if prefs.ReadingPreferences.DefaultBookView != "grid" {
		t.Fatalf("default defaultBookView = %q, want grid", prefs.ReadingPreferences.DefaultBookView)
	}
	if resp.Data.User.Status != "active" {
		t.Fatalf("default user status = %q, want active", resp.Data.User.Status)
	}
}

// TestProfilePreferenceTimestampsNullable proves the no-row default preferences
// emit JSON-null createdAt/updatedAt (the keys are always present, only the
// value may be null) and that after a preferences PUT they become non-null
// RFC3339 date-time strings. Asserted against the raw body so Go null→zero-value
// coercion cannot hide a regression.
func TestProfilePreferenceTimestampsNullable(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Fresh account: no preferences row → createdAt/updatedAt present and null.
	rec := doRequest(t, e, http.MethodGet, "/api/profile", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/profile status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"createdAt":null`, `"updatedAt":null`} {
		if !strings.Contains(body, want) {
			t.Fatalf("default preferences body missing %q (key must be present with null value): %s", want, body)
		}
	}

	// After a preferences PUT the row exists → both timestamps are non-null
	// RFC3339 strings.
	rec = doRequest(t, e, http.MethodPut, "/api/profile",
		`{"readingPreferences":{"theme":"dark","defaultBookView":"list"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/profile status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var put struct {
		Data struct {
			Preferences struct {
				CreatedAt *string `json:"createdAt"`
				UpdatedAt *string `json:"updatedAt"`
			} `json:"preferences"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &put)
	if put.Data.Preferences.CreatedAt == nil || put.Data.Preferences.UpdatedAt == nil {
		t.Fatalf("after PUT createdAt/updatedAt must be non-null: %+v", put.Data.Preferences)
	}
	for label, ts := range map[string]string{"createdAt": *put.Data.Preferences.CreatedAt, "updatedAt": *put.Data.Preferences.UpdatedAt} {
		if _, err := time.Parse(time.RFC3339, ts); err != nil {
			t.Fatalf("after PUT %s = %q is not an RFC3339 date-time: %v", label, ts, err)
		}
	}
}

// TestProfileUpdateDisplayName proves a display-name update is reflected both
// in the PUT response and a follow-up GET.
func TestProfileUpdateDisplayName(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPut, "/api/profile", `{"displayName":"Renamed Admin"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/profile status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var put profileResp
	parseJSON(t, rec.Body, &put)
	if put.Data.User.DisplayName != "Renamed Admin" {
		t.Fatalf("PUT response displayName = %q, want Renamed Admin", put.Data.User.DisplayName)
	}

	got := getProfile(t, e, nil)
	if got.Data.User.DisplayName != "Renamed Admin" {
		t.Fatalf("GET after update displayName = %q, want Renamed Admin", got.Data.User.DisplayName)
	}
}

// TestProfileUpdatePreferences proves notification and reading preferences are
// stored and returned, and that a partial update leaves untouched namespaces
// unchanged.
func TestProfileUpdatePreferences(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	// Update only notification preferences (flip all three to false).
	rec := doRequest(t, e, http.MethodPut, "/api/profile",
		`{"notificationPreferences":{"emailEnabled":false,"pushEnabled":false,"recommendationsEnabled":false}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT notification prefs status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var afterNotif profileResp
	parseJSON(t, rec.Body, &afterNotif)
	if afterNotif.Data.Preferences.NotificationPreferences.EmailEnabled ||
		afterNotif.Data.Preferences.NotificationPreferences.PushEnabled ||
		afterNotif.Data.Preferences.NotificationPreferences.RecommendationsEnabled {
		t.Fatalf("notification prefs after update = %+v, want all false", afterNotif.Data.Preferences.NotificationPreferences)
	}
	// Reading prefs untouched → still defaults.
	if afterNotif.Data.Preferences.ReadingPreferences.Theme != "system" ||
		afterNotif.Data.Preferences.ReadingPreferences.DefaultBookView != "grid" {
		t.Fatalf("reading prefs unexpectedly changed by notification-only update: %+v", afterNotif.Data.Preferences.ReadingPreferences)
	}

	// Now update only reading preferences.
	rec = doRequest(t, e, http.MethodPut, "/api/profile",
		`{"readingPreferences":{"theme":"dark","defaultBookView":"list"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT reading prefs status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	got := getProfile(t, e, nil)
	if got.Data.Preferences.ReadingPreferences.Theme != "dark" ||
		got.Data.Preferences.ReadingPreferences.DefaultBookView != "list" {
		t.Fatalf("reading prefs after update = %+v, want dark/list", got.Data.Preferences.ReadingPreferences)
	}
	// Notification prefs from the earlier partial update must persist.
	if got.Data.Preferences.NotificationPreferences.EmailEnabled ||
		got.Data.Preferences.NotificationPreferences.PushEnabled ||
		got.Data.Preferences.NotificationPreferences.RecommendationsEnabled {
		t.Fatalf("notification prefs lost across partial reading-prefs update: %+v", got.Data.Preferences.NotificationPreferences)
	}
}

// TestProfileUpdateValidation proves validation failures map to 400 with an
// error referencing the offending field.
func TestProfileUpdateValidation(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	cases := []struct {
		name      string
		body      string
		fieldHint string
	}{
		{"invalid theme", `{"readingPreferences":{"theme":"neon","defaultBookView":"grid"}}`, "theme"},
		{"invalid defaultBookView", `{"readingPreferences":{"theme":"system","defaultBookView":"carousel"}}`, "defaultBookView"},
		{"empty displayName", `{"displayName":"   "}`, "displayName"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodPut, "/api/profile", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("PUT %s status = %d, want 400. body=%s", tc.name, rec.Code, rec.Body.String())
			}
			var errResp struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &errResp)
			if errResp.Error.Message == "" {
				t.Fatalf("PUT %s returned empty error message. body=%s", tc.name, rec.Body.String())
			}
			if !strings.Contains(errResp.Error.Message, tc.fieldHint) {
				t.Fatalf("PUT %s error %q does not reference field %q", tc.name, errResp.Error.Message, tc.fieldHint)
			}
		})
	}
}

// TestProfileExport proves the export returns non-null arrays even with no
// owned content, includes seeded content for the caller, and excludes another
// user's content (cross-user isolation).
func TestProfileExport(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)

	// Empty export: arrays present and non-null.
	rec := doRequest(t, e, http.MethodGet, "/api/profile/export", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/profile/export status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	// Assert the JSON contains literal empty arrays, not null, for each
	// collection. Decoding into a Go slice would coerce null→nil and hide a
	// `null` regression, so check the raw body.
	body := rec.Body.String()
	for _, key := range []string{`"ratings":[]`, `"reviews":[]`, `"readingStatus":[]`} {
		if !strings.Contains(body, key) {
			t.Fatalf("empty export body missing non-null array %q: %s", key, body)
		}
	}

	// Resolve the default admin id (the first export above already triggered
	// the lazy default-admin bootstrap) and seed it a
	// rating/review/reading-status.
	adminID := userIDForEmail(t, database, "api-test-admin@example.test")
	bookID := seedRecommendationScopeBook(t, database)
	ctx := context.Background()

	if _, err := db.NewUserRatingRepository(database).Create(ctx, adminID, &models.UserRating{BookID: bookID, Rating: 5}); err != nil {
		t.Fatalf("seeding admin rating: %v", err)
	}
	if _, err := db.NewUserReviewRepository(database).Create(ctx, adminID, &models.UserReview{BookID: bookID, ReviewText: "admin review"}); err != nil {
		t.Fatalf("seeding admin review: %v", err)
	}
	if err := db.NewReadingStatusRepository(database).Upsert(ctx, adminID, &models.ReadingStatus{BookID: bookID, Status: "read"}); err != nil {
		t.Fatalf("seeding admin reading status: %v", err)
	}

	// Seed a SECOND user with their own content on a separate book; it must NOT
	// appear in the admin's export.
	secondToken := seedSecondUserSession(t, database, "profile-export-second@example.test")
	secondID := userIDForEmail(t, database, "profile-export-second@example.test")
	secondBookID := seedRecommendationScopeBook(t, database)
	if _, err := db.NewUserReviewRepository(database).Create(ctx, secondID, &models.UserReview{BookID: secondBookID, ReviewText: "second user review"}); err != nil {
		t.Fatalf("seeding second user review: %v", err)
	}

	// Admin export now includes the admin's content only.
	rec = doRequest(t, e, http.MethodGet, "/api/profile/export", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET admin export (seeded) status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var export struct {
		Data struct {
			Ratings       []models.UserRating    `json:"ratings"`
			Reviews       []models.UserReview    `json:"reviews"`
			ReadingStatus []models.ReadingStatus `json:"readingStatus"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &export)
	if len(export.Data.Ratings) != 1 || export.Data.Ratings[0].BookID != bookID {
		t.Fatalf("admin export ratings = %+v, want one for book %d", export.Data.Ratings, bookID)
	}
	if len(export.Data.Reviews) != 1 || export.Data.Reviews[0].ReviewText != "admin review" {
		t.Fatalf("admin export reviews = %+v, want only the admin review", export.Data.Reviews)
	}
	if len(export.Data.ReadingStatus) != 1 || export.Data.ReadingStatus[0].Status != "read" {
		t.Fatalf("admin export reading status = %+v, want one 'read' entry", export.Data.ReadingStatus)
	}
	// Cross-user isolation: the second user's review must not leak.
	for _, r := range export.Data.Reviews {
		if r.ReviewText == "second user review" {
			t.Fatalf("admin export leaked second user's review: %+v", export.Data.Reviews)
		}
	}

	// And the second user's own export contains their review, not the admin's
	// — proves the isolation assertion is non-vacuous in both directions.
	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/profile/export", "", bearer(secondToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET second user export status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var secondExport struct {
		Data struct {
			Reviews []models.UserReview `json:"reviews"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &secondExport)
	if len(secondExport.Data.Reviews) != 1 || secondExport.Data.Reviews[0].ReviewText != "second user review" {
		t.Fatalf("second user export reviews = %+v, want only their own review", secondExport.Data.Reviews)
	}
}

// TestProfileDeactivateNonAdmin proves a non-admin user can self-deactivate:
// the account becomes disabled and the session is revoked (subsequent
// authenticated requests with that session are rejected 401).
func TestProfileDeactivateNonAdmin(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)

	secondToken := seedSecondUserSession(t, database, "profile-deactivate-second@example.test")

	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/profile/deactivate", "", bearer(secondToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("non-admin deactivate status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.Status != "ok" {
		t.Fatalf("deactivate status payload = %q, want ok", resp.Data.Status)
	}

	// Status persisted as disabled.
	secondID := userIDForEmail(t, database, "profile-deactivate-second@example.test")
	if status := userStatus(t, database, secondID); status != "disabled" {
		t.Fatalf("second user status after deactivate = %q, want disabled", status)
	}

	// The session is revoked: a subsequent authenticated request is 401.
	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/profile", "", bearer(secondToken))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("request after deactivate status = %d, want 401 (session must be revoked). body=%s", rec.Code, rec.Body.String())
	}
}

// TestProfileDeactivateLastInstanceAdmin proves the last active instance admin
// cannot self-deactivate (409), but once a second instance admin exists the
// deactivation succeeds.
func TestProfileDeactivateLastInstanceAdmin(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)

	// The auto-bootstrapped default admin is the sole instance admin → 409.
	rec := doRequest(t, e, http.MethodPost, "/api/profile/deactivate", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("last-admin deactivate status = %d, want 409. body=%s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "cannot remove the last active instance admin" {
		t.Fatalf("409 message = %q, want the last-admin literal", errResp.Error.Message)
	}

	// Admin status is unchanged (no partial deactivation). The blocked
	// deactivate above already triggered the lazy default-admin bootstrap.
	adminID := userIDForEmail(t, database, "api-test-admin@example.test")
	if status := userStatus(t, database, adminID); status != "active" {
		t.Fatalf("admin status after blocked deactivate = %q, want active", status)
	}

	// Grant a second user instance-admin → now the default admin is no longer
	// the last one and can deactivate.
	seedInstanceAdmin(t, database, "profile-second-admin@example.test")

	rec = doRequest(t, e, http.MethodPost, "/api/profile/deactivate", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("non-last admin deactivate status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if status := userStatus(t, database, adminID); status != "disabled" {
		t.Fatalf("admin status after successful deactivate = %q, want disabled", status)
	}
}

// TestProfileDeleteNonAdmin proves a non-admin user can self-erase: the
// response is 204, the users row is tombstoned (status=deleted, display name
// replaced, email nulled), the caller's content is gone, and the previously
// valid session token can no longer authenticate (401 on a follow-up request).
func TestProfileDeleteNonAdmin(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)

	secondToken := seedSecondUserSession(t, database, "profile-delete-second@example.test")
	secondID := userIDForEmail(t, database, "profile-delete-second@example.test")

	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/profile/delete", "", bearer(secondToken))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("non-admin delete status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); body != "" {
		t.Fatalf("204 response body = %q, want empty", body)
	}

	// Tombstoned: status=deleted, display name replaced, email nulled.
	if status := userStatus(t, database, secondID); status != "deleted" {
		t.Fatalf("second user status after delete = %q, want deleted", status)
	}
	display, email := userDisplayNameAndEmail(t, database, secondID)
	if display != "Deleted user" {
		t.Fatalf("tombstone display_name = %q, want \"Deleted user\"", display)
	}
	if email.Valid {
		t.Fatalf("tombstone email = %q, want NULL", email.String)
	}

	// The session is revoked: a subsequent authenticated request is 401.
	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/profile", "", bearer(secondToken))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("request after delete status = %d, want 401 (session must be revoked). body=%s", rec.Code, rec.Body.String())
	}
}

// TestProfileDeleteLastInstanceAdmin proves the last active instance admin
// cannot self-erase (409, nothing erased), but once a second instance admin
// exists the erasure succeeds (204).
func TestProfileDeleteLastInstanceAdmin(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)

	// The auto-bootstrapped default admin is the sole instance admin → 409.
	rec := doRequest(t, e, http.MethodPost, "/api/profile/delete", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("last-admin delete status = %d, want 409. body=%s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "cannot remove the last active instance admin" {
		t.Fatalf("409 message = %q, want the last-admin literal", errResp.Error.Message)
	}

	// Admin status unchanged — no partial erasure. The blocked delete above
	// already triggered the lazy default-admin bootstrap.
	adminID := userIDForEmail(t, database, "api-test-admin@example.test")
	if status := userStatus(t, database, adminID); status != "active" {
		t.Fatalf("admin status after blocked delete = %q, want active", status)
	}

	// Grant a second user instance-admin → the default admin is no longer the
	// last one and can erase.
	seedInstanceAdmin(t, database, "profile-delete-second-admin@example.test")

	rec = doRequest(t, e, http.MethodPost, "/api/profile/delete", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("non-last admin delete status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	if status := userStatus(t, database, adminID); status != "deleted" {
		t.Fatalf("admin status after successful delete = %q, want deleted", status)
	}
}

// TestProfileDeleteCrossUserIsolation proves one user's self-erasure leaves
// another user's account and session intact.
func TestProfileDeleteCrossUserIsolation(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)

	victimToken := seedSecondUserSession(t, database, "profile-delete-victim@example.test")
	bystanderToken := seedSecondUserSession(t, database, "profile-delete-bystander@example.test")
	bystanderID := userIDForEmail(t, database, "profile-delete-bystander@example.test")

	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/profile/delete", "", bearer(victimToken))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("victim delete status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}

	// The bystander is untouched and can still authenticate.
	if status := userStatus(t, database, bystanderID); status != "active" {
		t.Fatalf("bystander status after victim delete = %q, want active", status)
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/profile", "", bearer(bystanderToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("bystander request after victim delete status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
}

// TestProfileUnauthenticated proves all profile routes reject requests
// without a valid bearer session with 401.
func TestProfileUnauthenticated(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)

	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/profile", ""},
		{http.MethodPut, "/api/profile", `{"displayName":"x"}`},
		{http.MethodGet, "/api/profile/export", ""},
		{http.MethodPost, "/api/profile/deactivate", ""},
		{http.MethodPost, "/api/profile/delete", ""},
	} {
		rec := doRequestWithHeaders(t, e, tc.method, tc.path, tc.body, bearer("definitely-not-a-valid-token"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d, want 401. body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// --- helpers -----------------------------------------------------------------

func userStatus(t *testing.T, database *db.DB, userID int64) string {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT status FROM users WHERE id = ?")
	var status string
	if err := database.Reader().QueryRowContext(context.Background(), query, userID).Scan(&status); err != nil {
		t.Fatalf("reading status for user %d: %v", userID, err)
	}
	return status
}

// userDisplayNameAndEmail reads a user's persisted display_name and (nullable)
// email so a delete test can assert the tombstone shape.
func userDisplayNameAndEmail(t *testing.T, database *db.DB, userID int64) (string, sql.NullString) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT display_name, email FROM users WHERE id = ?")
	var (
		display string
		email   sql.NullString
	)
	if err := database.Reader().QueryRowContext(context.Background(), query, userID).Scan(&display, &email); err != nil {
		t.Fatalf("reading display_name/email for user %d: %v", userID, err)
	}
	return display, email
}

// seedInstanceAdmin creates an active user and grants it instance-admin via raw
// SQL (the InstanceAdminRepository exposes no public Create), returning its id.
func seedInstanceAdmin(t *testing.T, database *db.DB, email string) int64 {
	t.Helper()
	ctx := context.Background()
	now := models.Now()
	userID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Instance Admin " + email,
		Email:       email,
		Status:      models.UserStatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		t.Fatalf("creating instance-admin user %q: %v", email, err)
	}
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO instance_admins (user_id, granted_by_user_id, bootstrap, granted_at)
		VALUES (?, NULL, 0, ?)`)
	if _, err := database.Writer().ExecContext(ctx, query, userID, now); err != nil {
		t.Fatalf("granting instance admin to user %d: %v", userID, err)
	}
	return userID
}

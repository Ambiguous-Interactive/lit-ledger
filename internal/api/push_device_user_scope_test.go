package api_test

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// seedSecondUserSession creates a second active user with an active session and
// returns its bearer token, so the per-user push/device handler tests can act as
// a DIFFERENT principal than the auto-bootstrapped default admin. Sessions are
// created directly via the repositories (mirroring auth_test.go), which is far
// simpler than the full invitation/redeem flow and exercises exactly the
// principal the handlers read.
func seedSecondUserSession(t *testing.T, database *db.DB, email string) string {
	t.Helper()

	ctx := context.Background()
	now := models.Now()
	userID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Second User " + email,
		Email:       email,
		Status:      models.UserStatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		t.Fatalf("creating second user %q: %v", email, err)
	}

	token := "push-device-scope-second-user-token-" + email
	tokenHash, err := models.HashSessionToken(token)
	if err != nil {
		t.Fatalf("HashSessionToken returned error: %v", err)
	}
	if _, err := db.NewSessionRepository(database).Create(ctx, &models.Session{
		TokenHash: tokenHash,
		UserID:    userID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating second user session: %v", err)
	}
	return token
}

func bearer(token string) map[string]string {
	return map[string]string{echo.HeaderAuthorization: "Bearer " + token}
}

// TestPushSubscriptionsAreUserScoped proves the Phase 5 per-user web push
// behavior end-to-end: a subscription is owned by the caller; List returns only
// the caller's own subscriptions; another user cannot unsubscribe the caller's
// subscription (cross-user → 404); the owner can; and unauthenticated calls are
// rejected with 401.
func TestPushSubscriptionsAreUserScoped(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	secondToken := seedSecondUserSession(t, database, "push-scope-second@example.test")

	// Default admin (auto-injected bearer) subscribes endpoint A.
	endpointA := "https://example.com/push/scope-admin"
	rec := doRequest(t, e, http.MethodPost, "/api/push/subscribe",
		`{"endpoint":"`+endpointA+`","keyP256dh":"abc","keyAuth":"def"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin subscribe status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}

	// Second user subscribes endpoint B.
	endpointB := "https://example.com/push/scope-second"
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/push/subscribe",
		`{"endpoint":"`+endpointB+`","keyP256dh":"ghi","keyAuth":"jkl"}`, bearer(secondToken))
	if rec.Code != http.StatusCreated {
		t.Fatalf("second user subscribe status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}

	// Admin's list contains only endpoint A.
	if endpoints := listPushEndpoints(t, e, nil); !containsOnly(endpoints, endpointA) {
		t.Fatalf("admin push list = %v, want only %q", endpoints, endpointA)
	}
	// Second user's list contains only endpoint B.
	if endpoints := listPushEndpoints(t, e, bearer(secondToken)); !containsOnly(endpoints, endpointB) {
		t.Fatalf("second user push list = %v, want only %q", endpoints, endpointB)
	}

	// Second user CANNOT unsubscribe the admin's endpoint A (cross-user → 404).
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/push/unsubscribe",
		`{"endpoint":"`+endpointA+`"}`, bearer(secondToken))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user unsubscribe status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	// Admin's endpoint A is still present.
	if endpoints := listPushEndpoints(t, e, nil); !containsOnly(endpoints, endpointA) {
		t.Fatalf("admin push list after cross-user unsubscribe = %v, want only %q (row must remain)", endpoints, endpointA)
	}

	// The owner CAN unsubscribe its own endpoint A.
	rec = doRequest(t, e, http.MethodPost, "/api/push/unsubscribe", `{"endpoint":"`+endpointA+`"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("owner unsubscribe status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	if endpoints := listPushEndpoints(t, e, nil); len(endpoints) != 0 {
		t.Fatalf("admin push list after owner unsubscribe = %v, want empty", endpoints)
	}

	// Unauthenticated subscribe / list / unsubscribe → 401.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/push/subscribe", `{"endpoint":"https://example.com/push/x","keyP256dh":"a","keyAuth":"b"}`},
		{http.MethodGet, "/api/push/subscriptions", ""},
		{http.MethodPost, "/api/push/unsubscribe", `{"endpoint":"https://example.com/push/x"}`},
	} {
		rec = doRequestWithHeaders(t, e, tc.method, tc.path, tc.body, bearer("definitely-not-a-valid-token"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d, want 401. body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// TestDeviceRegistrationsAreUserScoped proves the Phase 5 per-user SNS device
// behavior end-to-end: a device registration is owned by the caller; List
// returns only the caller's own devices; another user cannot delete the
// caller's device (cross-user → 404); the owner can; and unauthenticated calls
// are rejected with 401.
func TestDeviceRegistrationsAreUserScoped(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, database := setupTestServerWithConfig(t, &config.Config{DBPath: dbPath, DataDir: t.TempDir(), SNSEnabled: true})
	secondToken := seedSecondUserSession(t, database, "device-scope-second@example.test")

	// SNS RegisterDevice would call out to AWS, which is not available in tests.
	// Seed the rows directly through the repository so the per-user list/delete
	// HTTP behavior is exercised without a live SNS dependency. (RegisterDevice's
	// own user_id stamping is covered by the repository contract tests.)
	deviceRepo := db.NewDeviceRegistrationRepository(database)
	ctx := context.Background()

	adminID := defaultAdminUserID(t, e, database)
	adminDeviceID, err := deviceRepo.Create(ctx, &models.DeviceRegistration{
		DeviceToken: "device-scope-admin-token", Platform: "android", DeviceName: "Admin Phone",
	}, adminID)
	if err != nil {
		t.Fatalf("seeding admin device: %v", err)
	}

	secondUserID := userIDForEmail(t, database, "device-scope-second@example.test")
	if _, err := deviceRepo.Create(ctx, &models.DeviceRegistration{
		DeviceToken: "device-scope-second-token", Platform: "ios", DeviceName: "Second Phone",
	}, secondUserID); err != nil {
		t.Fatalf("seeding second user device: %v", err)
	}

	// Admin's list contains only its own device token (masked).
	if tokens := listDeviceTokens(t, e, nil); len(tokens) != 1 {
		t.Fatalf("admin device list len = %d, want 1: %v", len(tokens), tokens)
	}
	if tokens := listDeviceTokens(t, e, bearer(secondToken)); len(tokens) != 1 {
		t.Fatalf("second user device list len = %d, want 1: %v", len(tokens), tokens)
	}

	// Second user CANNOT delete the admin's device (cross-user → 404).
	rec := doRequestWithHeaders(t, e, http.MethodDelete,
		"/api/push/devices/"+strconv.FormatInt(adminDeviceID, 10), "", bearer(secondToken))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user device delete status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	if _, err := deviceRepo.GetByID(ctx, adminDeviceID); err != nil {
		t.Fatalf("admin device must remain after a cross-user delete attempt: %v", err)
	}

	// The owner CAN delete its own device.
	rec = doRequest(t, e, http.MethodDelete, "/api/push/devices/"+strconv.FormatInt(adminDeviceID, 10), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("owner device delete status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	if tokens := listDeviceTokens(t, e, nil); len(tokens) != 0 {
		t.Fatalf("admin device list after owner delete = %v, want empty", tokens)
	}

	// Unauthenticated register / list / delete → 401.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/push/devices", `{"deviceToken":"x","platform":"android"}`},
		{http.MethodGet, "/api/push/devices", ""},
		{http.MethodDelete, "/api/push/devices/1", ""},
	} {
		rec = doRequestWithHeaders(t, e, tc.method, tc.path, tc.body, bearer("definitely-not-a-valid-token"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d, want 401. body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// --- small helpers -----------------------------------------------------------

func listPushEndpoints(t *testing.T, e *echo.Echo, headers map[string]string) []string {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/push/subscriptions", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("push list status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			Endpoint string `json:"endpoint"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	out := make([]string, 0, len(resp.Data))
	for _, d := range resp.Data {
		out = append(out, d.Endpoint)
	}
	return out
}

func listDeviceTokens(t *testing.T, e *echo.Echo, headers map[string]string) []string {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/push/devices", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("device list status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			DeviceToken string `json:"deviceToken"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	out := make([]string, 0, len(resp.Data))
	for _, d := range resp.Data {
		out = append(out, d.DeviceToken)
	}
	return out
}

func containsOnly(got []string, want string) bool {
	return len(got) == 1 && got[0] == want
}

// defaultAdminUserID returns the auto-bootstrapped admin's user id. The default
// bearer is created lazily on the first auto-bearer request, so issue one such
// request (an auto-bearer, non-/api/auth path) to force the bootstrap, then read
// the admin user row by its well-known bootstrap email.
func defaultAdminUserID(t *testing.T, e *echo.Echo, database *db.DB) int64 {
	t.Helper()
	// /api/push/devices is an auto-bearer path; issuing it forces the lazy
	// default-admin bootstrap performed by defaultAuthTokenForTest.
	if rec := doRequest(t, e, http.MethodGet, "/api/push/devices", ""); rec.Code != http.StatusOK {
		t.Fatalf("triggering default bootstrap via /api/push/devices status = %d. body=%s", rec.Code, rec.Body.String())
	}
	return userIDForEmail(t, database, "api-test-admin@example.test")
}

func userIDForEmail(t *testing.T, database *db.DB, email string) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT id FROM users WHERE email = ?")
	var id int64
	if err := database.Reader().QueryRowContext(context.Background(), query, email).Scan(&id); err != nil {
		t.Fatalf("looking up user id for %q: %v", email, err)
	}
	return id
}

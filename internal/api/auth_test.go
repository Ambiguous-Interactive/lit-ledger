package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

func TestAuthBootstrapMeLogoutFlow(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/bootstrap",
		`{"displayName":" First Admin ","email":"ADMIN@EXAMPLE.TEST"}`,
		map[string]string{"User-Agent": "auth-bootstrap-test"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("bootstrap status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}

	var bootstrapResp struct {
		Data struct {
			SessionToken  string `json:"sessionToken"`
			InstanceAdmin bool   `json:"instanceAdmin"`
			User          struct {
				ID          int64  `json:"id"`
				DisplayName string `json:"displayName"`
				Email       string `json:"email"`
				Status      string `json:"status"`
			} `json:"user"`
			Session struct {
				ID        int64  `json:"id"`
				UserID    int64  `json:"userId"`
				UserAgent string `json:"userAgent"`
			} `json:"session"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &bootstrapResp)
	if bootstrapResp.Data.SessionToken == "" {
		t.Fatal("bootstrap sessionToken is empty")
	}
	if strings.Contains(rec.Body.String(), "tokenHash") || strings.Contains(rec.Body.String(), "sha256:") {
		t.Fatalf("bootstrap response leaked token verifier material: %s", rec.Body.String())
	}
	if !bootstrapResp.Data.InstanceAdmin {
		t.Fatal("bootstrap instanceAdmin = false, want true")
	}
	if bootstrapResp.Data.User.DisplayName != "First Admin" {
		t.Fatalf("bootstrap displayName = %q, want trimmed First Admin", bootstrapResp.Data.User.DisplayName)
	}
	if bootstrapResp.Data.User.Email != "admin@example.test" {
		t.Fatalf("bootstrap email = %q, want lowercased admin@example.test", bootstrapResp.Data.User.Email)
	}
	if bootstrapResp.Data.User.Status != models.UserStatusActive {
		t.Fatalf("bootstrap user status = %q, want %q", bootstrapResp.Data.User.Status, models.UserStatusActive)
	}
	if bootstrapResp.Data.Session.UserID != bootstrapResp.Data.User.ID {
		t.Fatalf("bootstrap session userId = %d, want user id %d", bootstrapResp.Data.Session.UserID, bootstrapResp.Data.User.ID)
	}
	if bootstrapResp.Data.Session.UserAgent != "auth-bootstrap-test" {
		t.Fatalf("bootstrap session userAgent = %q, want auth-bootstrap-test", bootstrapResp.Data.Session.UserAgent)
	}

	var adminRows int
	if err := database.Reader().QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM instance_admins WHERE user_id = ?", bootstrapResp.Data.User.ID).Scan(&adminRows); err != nil {
		t.Fatalf("counting instance_admins: %v", err)
	}
	if adminRows != 1 {
		t.Fatalf("instance_admin rows = %d, want 1", adminRows)
	}

	duplicate := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Second Admin"}`)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate bootstrap status = %d, want 409. body=%s", duplicate.Code, duplicate.Body.String())
	}
	invalidDuplicate := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{not-json`)
	if invalidDuplicate.Code != http.StatusConflict {
		t.Fatalf("invalid duplicate bootstrap status = %d, want 409. body=%s", invalidDuplicate.Code, invalidDuplicate.Body.String())
	}

	me := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + bootstrapResp.Data.SessionToken,
	})
	if me.Code != http.StatusOK {
		t.Fatalf("me status = %d, want 200. body=%s", me.Code, me.Body.String())
	}
	var meResp struct {
		Data struct {
			InstanceAdmin bool `json:"instanceAdmin"`
			User          struct {
				ID int64 `json:"id"`
			} `json:"user"`
			Session struct {
				ID int64 `json:"id"`
			} `json:"session"`
		} `json:"data"`
	}
	parseJSON(t, me.Body, &meResp)
	if !meResp.Data.InstanceAdmin || meResp.Data.User.ID != bootstrapResp.Data.User.ID || meResp.Data.Session.ID != bootstrapResp.Data.Session.ID {
		t.Fatalf("me payload = %+v, want bootstrap principal user=%d session=%d admin=true",
			meResp.Data, bootstrapResp.Data.User.ID, bootstrapResp.Data.Session.ID)
	}

	logout := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/logout", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + bootstrapResp.Data.SessionToken,
	})
	if logout.Code != http.StatusOK {
		t.Fatalf("logout status = %d, want 200. body=%s", logout.Code, logout.Body.String())
	}

	afterLogout := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + bootstrapResp.Data.SessionToken,
	})
	if afterLogout.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout status = %d, want 401. body=%s", afterLogout.Code, afterLogout.Body.String())
	}

	secondLogout := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/logout", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + bootstrapResp.Data.SessionToken,
	})
	if secondLogout.Code != http.StatusUnauthorized {
		t.Fatalf("second logout status = %d, want 401. body=%s", secondLogout.Code, secondLogout.Body.String())
	}

	expiredToken := "auth-expired-session-token"
	expiredTokenHash, err := models.HashSessionToken(expiredToken)
	if err != nil {
		t.Fatalf("HashSessionToken(expired) returned error: %v", err)
	}
	if _, err := db.NewSessionRepository(database).Create(context.Background(), &models.Session{
		TokenHash: expiredTokenHash,
		UserID:    bootstrapResp.Data.User.ID,
		ExpiresAt: models.FromUnixMilli(1),
	}); err != nil {
		t.Fatalf("Create(expired session) returned error: %v", err)
	}
	expiredLogout := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/logout", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + expiredToken,
	})
	if expiredLogout.Code != http.StatusUnauthorized {
		t.Fatalf("expired logout status = %d, want 401. body=%s", expiredLogout.Code, expiredLogout.Body.String())
	}

	disabledToken := "auth-disabled-user-session-token"
	disabledTokenHash, err := models.HashSessionToken(disabledToken)
	if err != nil {
		t.Fatalf("HashSessionToken(disabled) returned error: %v", err)
	}
	if _, err := db.NewSessionRepository(database).Create(context.Background(), &models.Session{
		TokenHash: disabledTokenHash,
		UserID:    bootstrapResp.Data.User.ID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("Create(disabled user session) returned error: %v", err)
	}
	if _, err := database.Writer().ExecContext(context.Background(),
		"UPDATE users SET status = ?, updated_at = ? WHERE id = ?",
		models.UserStatusDisabled,
		models.FromUnixMilli(1_800_000_000_000),
		bootstrapResp.Data.User.ID,
	); err != nil {
		t.Fatalf("disabling bootstrap user: %v", err)
	}
	disabledLogout := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/logout", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + disabledToken,
	})
	if disabledLogout.Code != http.StatusUnauthorized {
		t.Fatalf("disabled user logout status = %d, want 401. body=%s", disabledLogout.Code, disabledLogout.Body.String())
	}
}

func TestAuthBootstrapValidationAndMissingBearer(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "empty display name", body: `{"displayName":"   "}`},
		{name: "invalid email", body: `{"displayName":"Admin","email":"not-email"}`},
		{name: "invalid json", body: `{not-json`},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("bootstrap validation status = %d, want 400. body=%s", rec.Code, rec.Body.String())
			}
		})
	}

	rec := doRequest(t, e, http.MethodGet, "/api/auth/me", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("me without bearer status = %d, want 401. body=%s", rec.Code, rec.Body.String())
	}
}

func TestRouteAuthenticationMiddlewareRejectsUnauthenticatedProtectedRoutes(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(t.TempDir(), "route-auth.db"),
		DataDir: t.TempDir(),
	})
	e.GET("/api/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, api.ItemResponse[api.StatusPayload]{
			Data: api.StatusPayload{Status: "ok"},
		})
	})

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "books", method: http.MethodGet, path: "/api/books"},
		{name: "config", method: http.MethodGet, path: "/api/config"},
		{name: "system status", method: http.MethodGet, path: "/api/system/status"},
		{name: "push vapid", method: http.MethodGet, path: "/api/push/vapid-key"},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestRaw(t, e, tc.method, tc.path, tc.body, "", nil)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("%s %s status = %d, want 401. body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
			}
		})
	}

	health := doRequestRaw(t, e, http.MethodGet, "/api/health", "", "", nil)
	if health.Code != http.StatusOK {
		t.Fatalf("GET /api/health status = %d, want 200. body=%s", health.Code, health.Body.String())
	}

	bootstrap := doRequestRaw(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Route Auth Admin"}`, "", nil)
	if bootstrap.Code != http.StatusCreated {
		t.Fatalf("POST /api/auth/bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
	}

	webhook := doRequestRaw(t, e, http.MethodPost, "/api/webhooks/ebook-ready", `{}`, "", nil)
	if webhook.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/webhooks/ebook-ready status = %d, want webhook-level 401. body=%s", webhook.Code, webhook.Body.String())
	}

	unsafeDisabled := doRequestRaw(t, e, http.MethodPost, "/api/push/test", "", "127.0.0.1:4567", nil)
	if unsafeDisabled.Code != http.StatusNotFound {
		t.Fatalf("POST /api/push/test disabled status = %d, want delegated 404. body=%s", unsafeDisabled.Code, unsafeDisabled.Body.String())
	}
}

func TestRouteAuthenticationMiddlewareKeepsUnsafeAdminDelegated(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:               filepath.Join(t.TempDir(), "route-auth-unsafe.db"),
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	loopback := doRequestRaw(t, e, http.MethodPost, "/api/push/test", "", "127.0.0.1:4567", nil)
	if loopback.Code != http.StatusOK {
		t.Fatalf("loopback unsafe admin status = %d, want delegated 200. body=%s", loopback.Code, loopback.Body.String())
	}

	public := doRequestRaw(t, e, http.MethodPost, "/api/push/test", "", "198.51.100.8:4567", nil)
	if public.Code != http.StatusForbidden {
		t.Fatalf("public unsafe admin status = %d, want delegated 403. body=%s", public.Code, public.Body.String())
	}
}

func TestAuthRecoverySessionSuccess(t *testing.T) {
	t.Parallel()

	e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
	bootstrap := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Recovery Admin","email":"recover@example.test"}`)
	if bootstrap.Code != http.StatusCreated {
		t.Fatalf("bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
	}

	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", map[string]string{
		"X-Recovery-Token": "expected-recovery-token",
		"User-Agent":       "recovery-test",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("recovery status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tokenHash") || strings.Contains(rec.Body.String(), "sha256:") {
		t.Fatalf("recovery response leaked token verifier material: %s", rec.Body.String())
	}

	var recoveryResp struct {
		Data struct {
			SessionToken  string `json:"sessionToken"`
			InstanceAdmin bool   `json:"instanceAdmin"`
			User          struct {
				ID          int64  `json:"id"`
				DisplayName string `json:"displayName"`
				Email       string `json:"email"`
			} `json:"user"`
			Session struct {
				ID        int64  `json:"id"`
				UserID    int64  `json:"userId"`
				UserAgent string `json:"userAgent"`
				IPAddress string `json:"ipAddress"`
			} `json:"session"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &recoveryResp)
	if recoveryResp.Data.SessionToken == "" {
		t.Fatal("recovery sessionToken is empty")
	}
	if !recoveryResp.Data.InstanceAdmin {
		t.Fatal("recovery instanceAdmin = false, want true")
	}
	if recoveryResp.Data.User.DisplayName != "Recovery Admin" || recoveryResp.Data.User.Email != "recover@example.test" {
		t.Fatalf("recovery user = %+v, want bootstrap admin", recoveryResp.Data.User)
	}
	if recoveryResp.Data.Session.UserID != recoveryResp.Data.User.ID {
		t.Fatalf("recovery session userId = %d, want user id %d", recoveryResp.Data.Session.UserID, recoveryResp.Data.User.ID)
	}
	if recoveryResp.Data.Session.UserAgent != "recovery-test" {
		t.Fatalf("recovery session userAgent = %q, want recovery-test", recoveryResp.Data.Session.UserAgent)
	}
	if recoveryResp.Data.Session.IPAddress != "127.0.0.1" {
		t.Fatalf("recovery session ipAddress = %q, want 127.0.0.1", recoveryResp.Data.Session.IPAddress)
	}

	me := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + recoveryResp.Data.SessionToken,
	})
	if me.Code != http.StatusOK {
		t.Fatalf("me with recovery token status = %d, want 200. body=%s", me.Code, me.Body.String())
	}
}

func TestAuthRecoverySessionRejectsMissingConfigOrToken(t *testing.T) {
	t.Parallel()

	t.Run("missing config", func(t *testing.T) {
		t.Parallel()

		e, _ := setupRecoveryTestServer(t, "")
		bootstrap := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Recovery Admin"}`)
		if bootstrap.Code != http.StatusCreated {
			t.Fatalf("bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
		}

		rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", map[string]string{
			"X-Recovery-Token": "expected-recovery-token",
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("recovery status = %d, want 401. body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("missing token", func(t *testing.T) {
		t.Parallel()

		e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
		bootstrap := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Recovery Admin"}`)
		if bootstrap.Code != http.StatusCreated {
			t.Fatalf("bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
		}

		rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("recovery status = %d, want 401. body=%s", rec.Code, rec.Body.String())
		}
	})
}

func TestAuthRecoverySessionRejectsBadTokenWithoutAdminDisclosure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		bootstrapAdmin bool
	}{
		{name: "admin exists", bootstrapAdmin: true},
		{name: "admin missing", bootstrapAdmin: false},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
			if tc.bootstrapAdmin {
				bootstrap := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Recovery Admin"}`)
				if bootstrap.Code != http.StatusCreated {
					t.Fatalf("bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
				}
			}

			rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", map[string]string{
				"X-Recovery-Token": "wrong-recovery-token",
			})
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("recovery status = %d, want 401. body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAuthRecoverySessionRateLimitsRepeatedBadAttempts(t *testing.T) {
	t.Parallel()

	e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
	first := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", map[string]string{
		"X-Recovery-Token": "wrong-recovery-token",
	})
	if first.Code != http.StatusUnauthorized {
		t.Fatalf("first recovery status = %d, want 401. body=%s", first.Code, first.Body.String())
	}

	second := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:9876", map[string]string{
		"X-Recovery-Token": "wrong-recovery-token",
	})
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second recovery status = %d, want 429. body=%s", second.Code, second.Body.String())
	}
}

// TestAuthRecoverySessionRateLimitSharedAcrossLoopbackFamilies is the
// regression test for the recovery-limiter bucket-key bug: prior to the
// canonical bucket-key change, requestRemoteIdentifier returned the raw
// IP string, so alternating between "127.0.0.1" and "::1" produced two
// independent buckets and doubled the allowed attempt rate during the
// cooldown window. With rateLimitBucketKey collapsing every loopback
// alias onto the literal "loopback", the second attempt now trips the
// shared bucket.
func TestAuthRecoverySessionRateLimitSharedAcrossLoopbackFamilies(t *testing.T) {
	t.Parallel()

	e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
	first := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", map[string]string{
		"X-Recovery-Token": "wrong-recovery-token",
	})
	if first.Code != http.StatusUnauthorized {
		t.Fatalf("first recovery status = %d, want 401. body=%s", first.Code, first.Body.String())
	}

	second := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "[::1]:4321", map[string]string{
		"X-Recovery-Token": "wrong-recovery-token",
	})
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second recovery status from [::1] = %d, want 429 (bucket must be shared with 127.0.0.1). body=%s", second.Code, second.Body.String())
	}
}

func TestAuthRecoverySessionAllowsIPv4MappedLoopback(t *testing.T) {
	t.Parallel()

	e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
	bootstrap := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Recovery Admin"}`)
	if bootstrap.Code != http.StatusCreated {
		t.Fatalf("bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
	}

	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "[::ffff:127.0.0.1]:4321", map[string]string{
		"X-Recovery-Token": "expected-recovery-token",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("recovery status = %d, want 201 for IPv4-mapped loopback. body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuthRecoverySessionRejectsForwardedClientHeaders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "forwarded", key: "Forwarded", value: "for=203.0.113.10"},
		{name: "x forwarded for", key: "X-Forwarded-For", value: "203.0.113.10"},
		{name: "x real ip", key: "X-Real-IP", value: "203.0.113.10"},
		{name: "x client ip", key: "X-Client-IP", value: "203.0.113.10"},
		{name: "cloudflare connecting ip", key: "CF-Connecting-IP", value: "203.0.113.10"},
		{name: "akamai true client ip", key: "True-Client-IP", value: "203.0.113.10"},
		{name: "fastly client ip", key: "Fastly-Client-IP", value: "203.0.113.10"},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
			bootstrap := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Recovery Admin"}`)
			if bootstrap.Code != http.StatusCreated {
				t.Fatalf("bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
			}

			rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", map[string]string{
				"X-Recovery-Token": "expected-recovery-token",
				tc.key:             tc.value,
			})
			if rec.Code != http.StatusForbidden {
				t.Fatalf("recovery status = %d, want 403. body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAuthRecoverySessionRejectedForwardedHeaderDoesNotConsumeRateLimit(t *testing.T) {
	t.Parallel()

	e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
	bootstrap := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Recovery Admin"}`)
	if bootstrap.Code != http.StatusCreated {
		t.Fatalf("bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
	}

	rejected := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", map[string]string{
		"X-Recovery-Token": "expected-recovery-token",
		"X-Forwarded-For":  "203.0.113.10",
	})
	if rejected.Code != http.StatusForbidden {
		t.Fatalf("forwarded recovery status = %d, want 403. body=%s", rejected.Code, rejected.Body.String())
	}

	accepted := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:9876", map[string]string{
		"X-Recovery-Token": "expected-recovery-token",
	})
	if accepted.Code != http.StatusCreated {
		t.Fatalf("recovery after forwarded rejection status = %d, want 201. body=%s", accepted.Code, accepted.Body.String())
	}
}

func TestAuthRecoverySessionRejectsNonLoopback(t *testing.T) {
	t.Parallel()

	e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
	bootstrap := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Recovery Admin"}`)
	if bootstrap.Code != http.StatusCreated {
		t.Fatalf("bootstrap status = %d, want 201. body=%s", bootstrap.Code, bootstrap.Body.String())
	}

	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "198.51.100.7:4321", map[string]string{
		"X-Recovery-Token": "expected-recovery-token",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("recovery status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "forbidden" {
		t.Fatalf("error message = %q, want forbidden", errResp.Error.Message)
	}
}

func TestAuthRecoverySessionNoActiveAdmin(t *testing.T) {
	t.Parallel()

	e, _ := setupRecoveryTestServer(t, "expected-recovery-token")
	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/recovery-session", "", "127.0.0.1:4321", map[string]string{
		"X-Recovery-Token": "expected-recovery-token",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("recovery status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuthInvitationManagementFlow(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	adminToken := bootstrapAdminSessionToken(t, e, "Invitation Admin")

	create := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations",
		`{"targetEmail":" INVITE@EXAMPLE.TEST ","label":" Reader Invite ","libraryScope":" library:main ","role":"reader"}`,
		map[string]string{echo.HeaderAuthorization: "Bearer " + adminToken})
	if create.Code != http.StatusCreated {
		t.Fatalf("create invitation status = %d, want 201. body=%s", create.Code, create.Body.String())
	}
	if strings.Contains(create.Body.String(), "tokenHash") || strings.Contains(create.Body.String(), "sha256:") {
		t.Fatalf("create invitation response leaked token verifier material: %s", create.Body.String())
	}

	var createResp struct {
		Data struct {
			ID              int64  `json:"id"`
			TargetEmail     string `json:"targetEmail"`
			Label           string `json:"label"`
			Role            string `json:"role"`
			LibraryScope    string `json:"libraryScope"`
			InvitationToken string `json:"invitationToken"`
			CreatedByUserID *int64 `json:"createdByUserId"`
		} `json:"data"`
	}
	parseJSON(t, create.Body, &createResp)
	if createResp.Data.InvitationToken == "" {
		t.Fatal("create invitationToken is empty")
	}
	if createResp.Data.TargetEmail != "invite@example.test" {
		t.Fatalf("targetEmail = %q, want normalized invite@example.test", createResp.Data.TargetEmail)
	}
	if createResp.Data.Label != "Reader Invite" {
		t.Fatalf("label = %q, want trimmed Reader Invite", createResp.Data.Label)
	}
	if createResp.Data.Role != models.InvitationRoleReader {
		t.Fatalf("role = %q, want %q", createResp.Data.Role, models.InvitationRoleReader)
	}
	if createResp.Data.LibraryScope != "library:main" {
		t.Fatalf("libraryScope = %q, want trimmed library:main", createResp.Data.LibraryScope)
	}
	if createResp.Data.CreatedByUserID == nil || *createResp.Data.CreatedByUserID == 0 {
		t.Fatalf("createdByUserId = %v, want admin user id", createResp.Data.CreatedByUserID)
	}

	list := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/invitations?limit=10&offset=0", "",
		map[string]string{echo.HeaderAuthorization: "Bearer " + adminToken})
	if list.Code != http.StatusOK {
		t.Fatalf("list invitations status = %d, want 200. body=%s", list.Code, list.Body.String())
	}
	if strings.Contains(list.Body.String(), "tokenHash") ||
		strings.Contains(list.Body.String(), "sha256:") ||
		strings.Contains(list.Body.String(), createResp.Data.InvitationToken) {
		t.Fatalf("list invitation response leaked token material: %s", list.Body.String())
	}

	var listResp struct {
		Data []struct {
			ID              int64  `json:"id"`
			InvitationToken string `json:"invitationToken"`
			RevokedAt       any    `json:"revokedAt"`
		} `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, list.Body, &listResp)
	if listResp.Meta.Total != 1 || listResp.Meta.Limit != 10 || listResp.Meta.Offset != 0 {
		t.Fatalf("list meta = %+v, want total=1 limit=10 offset=0", listResp.Meta)
	}
	if len(listResp.Data) != 1 || listResp.Data[0].ID != createResp.Data.ID {
		t.Fatalf("list data = %+v, want created invitation id %d", listResp.Data, createResp.Data.ID)
	}
	if listResp.Data[0].InvitationToken != "" {
		t.Fatalf("list invitationToken = %q, want omitted", listResp.Data[0].InvitationToken)
	}

	revoke := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/revoke",
		`{"id":`+strconv.FormatInt(createResp.Data.ID, 10)+`}`,
		map[string]string{echo.HeaderAuthorization: "Bearer " + adminToken})
	if revoke.Code != http.StatusOK {
		t.Fatalf("revoke invitation status = %d, want 200. body=%s", revoke.Code, revoke.Body.String())
	}
	if strings.Contains(revoke.Body.String(), createResp.Data.InvitationToken) || strings.Contains(revoke.Body.String(), "sha256:") {
		t.Fatalf("revoke invitation response leaked token material: %s", revoke.Body.String())
	}

	afterRevoke := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/invitations", "",
		map[string]string{echo.HeaderAuthorization: "Bearer " + adminToken})
	if afterRevoke.Code != http.StatusOK {
		t.Fatalf("list after revoke status = %d, want 200. body=%s", afterRevoke.Code, afterRevoke.Body.String())
	}
	parseJSON(t, afterRevoke.Body, &listResp)
	if len(listResp.Data) != 1 || listResp.Data[0].RevokedAt == nil {
		t.Fatalf("revoked invitation = %+v, want revokedAt set", listResp.Data)
	}

	secondRevoke := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/revoke",
		`{"id":`+strconv.FormatInt(createResp.Data.ID, 10)+`}`,
		map[string]string{echo.HeaderAuthorization: "Bearer " + adminToken})
	if secondRevoke.Code != http.StatusNotFound {
		t.Fatalf("second revoke status = %d, want 404. body=%s", secondRevoke.Code, secondRevoke.Body.String())
	}
}

func TestAuthInvitationManagementRequiresInstanceAdminBearer(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	missing := doRequest(t, e, http.MethodPost, "/api/auth/invitations", `{"label":"Invite","role":"reader"}`)
	if missing.Code != http.StatusUnauthorized {
		t.Fatalf("create invitation without bearer status = %d, want 401. body=%s", missing.Code, missing.Body.String())
	}

	nonAdminToken := createNonAdminSessionToken(t, database)
	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "create", method: http.MethodPost, path: "/api/auth/invitations", body: `{"label":"Invite","libraryScope":"library:main","role":"reader"}`},
		{name: "list", method: http.MethodGet, path: "/api/auth/invitations"},
		{name: "revoke", method: http.MethodPost, path: "/api/auth/invitations/revoke", body: `{"id":1}`},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, tc.method, tc.path, tc.body, map[string]string{
				echo.HeaderAuthorization: "Bearer " + nonAdminToken,
			})
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s status = %d, want 403. body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAdminScopedRoutesRejectNonAdminBearer(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(t.TempDir(), "test.db"),
		DataDir: t.TempDir(),
	})
	adminToken := bootstrapAdminSessionToken(t, e, "Route Admin")
	nonAdminToken := createNonAdminSessionToken(t, database)

	tests := []struct {
		name   string
		method string
		path   string
	}{
		{name: "config list", method: http.MethodGet, path: "/api/config"},
		{name: "config key", method: http.MethodGet, path: "/api/config/google_books_api_key"},
		{name: "deps list", method: http.MethodGet, path: "/api/deps"},
		{name: "deps detail", method: http.MethodGet, path: "/api/deps/calibre"},
		{name: "source configs", method: http.MethodGet, path: "/api/source-configs"},
		{name: "sync configs", method: http.MethodGet, path: "/api/sync/configs"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			missing := doRequest(t, e, tc.method, tc.path, "")
			if missing.Code != http.StatusUnauthorized {
				t.Fatalf("%s without bearer status = %d, want 401. body=%s", tc.name, missing.Code, missing.Body.String())
			}

			nonAdmin := doRequestWithHeaders(t, e, tc.method, tc.path, "", map[string]string{
				echo.HeaderAuthorization: "Bearer " + nonAdminToken,
			})
			if nonAdmin.Code != http.StatusForbidden {
				t.Fatalf("%s non-admin status = %d, want 403. body=%s", tc.name, nonAdmin.Code, nonAdmin.Body.String())
			}

			admin := doRequestWithHeaders(t, e, tc.method, tc.path, "", map[string]string{
				echo.HeaderAuthorization: "Bearer " + adminToken,
			})
			if admin.Code == http.StatusUnauthorized || admin.Code == http.StatusForbidden {
				t.Fatalf("%s admin status = %d, want handler response after authz. body=%s", tc.name, admin.Code, admin.Body.String())
			}
		})
	}
}

func TestAuthInvitationCreateValidation(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	adminToken := bootstrapAdminSessionToken(t, e, "Invitation Validation Admin")
	for _, tc := range []struct {
		name        string
		body        string
		wantMessage string
	}{
		{name: "missing target", body: `{"role":"reader"}`},
		{name: "bad email", body: `{"targetEmail":"not-email","role":"reader"}`, wantMessage: "targetEmail: must be a valid email address"},
		{name: "bad role", body: `{"label":"Invite","role":"revoked"}`},
		{name: "library role missing scope", body: `{"label":"Invite","role":"reader"}`},
		{name: "instance admin with scope", body: `{"label":"Invite","libraryScope":"library:main","role":"instance_admin"}`},
		{name: "past expiry", body: `{"label":"Invite","libraryScope":"library:main","role":"reader","expiresAt":"2000-01-01T00:00:00Z"}`},
		{name: "invalid json", body: `{not-json`},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations", tc.body, map[string]string{
				echo.HeaderAuthorization: "Bearer " + adminToken,
			})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("create invitation validation status = %d, want 400. body=%s", rec.Code, rec.Body.String())
			}
			if tc.wantMessage != "" {
				var errResp api.ErrorResponse
				parseJSON(t, rec.Body, &errResp)
				if errResp.Error.Message != tc.wantMessage {
					t.Fatalf("error message = %q, want %q", errResp.Error.Message, tc.wantMessage)
				}
			}
		})
	}
}

func bootstrapAdminSessionToken(t *testing.T, e *echo.Echo, displayName string) string {
	t.Helper()

	rec := doRequest(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"`+displayName+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bootstrap status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			SessionToken string `json:"sessionToken"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.SessionToken == "" {
		t.Fatal("bootstrap sessionToken is empty")
	}
	return resp.Data.SessionToken
}

func createNonAdminSessionToken(t *testing.T, database *db.DB) string {
	t.Helper()

	ctx := context.Background()
	user := &models.User{
		DisplayName: "Invitation Non Admin",
		Status:      models.UserStatusActive,
	}
	if _, err := db.NewUserRepository(database).Create(ctx, user); err != nil {
		t.Fatalf("creating non-admin user: %v", err)
	}

	rawToken := "non-admin-invitation-session-token"
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		t.Fatalf("HashSessionToken(non-admin) returned error: %v", err)
	}
	if _, err := db.NewSessionRepository(database).Create(ctx, &models.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating non-admin session: %v", err)
	}
	return rawToken
}

func setupRecoveryTestServer(t *testing.T, recoveryToken string) (*echo.Echo, *db.DB) {
	t.Helper()

	return setupTestServerWithConfig(t, &config.Config{
		DBPath:        filepath.Join(t.TempDir(), "test.db"),
		DataDir:       t.TempDir(),
		RecoveryToken: recoveryToken,
	})
}

func setupTestServerWithoutDefaultAuth(t *testing.T, cfg *config.Config) (*echo.Echo, *db.DB) {
	t.Helper()

	database, err := db.NewDB(cfg.DBPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	api.RegisterRoutes(e, database, cfg, nil, nil, nil)
	return e, database
}

func doRequestWithHeaders(t *testing.T, e *echo.Echo, method, path string, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	if headers == nil {
		headers = map[string]string{}
	}
	rec := doRequestRaw(t, e, method, path, body, "", headers)

	if !json.Valid(rec.Body.Bytes()) && rec.Body.Len() > 0 {
		t.Fatalf("response body is not valid JSON: %s", rec.Body.String())
	}
	return rec
}

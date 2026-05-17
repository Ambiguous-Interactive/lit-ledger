package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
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

func doRequestWithHeaders(t *testing.T, e *echo.Echo, method, path string, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	reader := strings.NewReader(body)
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if !json.Valid(rec.Body.Bytes()) && rec.Body.Len() > 0 {
		t.Fatalf("response body is not valid JSON: %s", rec.Body.String())
	}
	return rec
}

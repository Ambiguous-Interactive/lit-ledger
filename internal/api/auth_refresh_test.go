package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

func TestAuthRefreshSessionRotatesToken(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	original := bootstrapAdminSessionToken(t, e, "Refresh Rotate Admin")

	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + original,
		"User-Agent":             "refresh-rotate-agent",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("refresh status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tokenHash") ||
		strings.Contains(rec.Body.String(), "sha256:") ||
		strings.Contains(rec.Body.String(), original) {
		t.Fatalf("refresh response leaked token material: %s", rec.Body.String())
	}

	var resp struct {
		Data struct {
			SessionToken  string `json:"sessionToken"`
			InstanceAdmin bool   `json:"instanceAdmin"`
			Session       struct {
				UserAgent string `json:"userAgent"`
			} `json:"session"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.SessionToken == "" {
		t.Fatal("refresh response sessionToken is empty")
	}
	if resp.Data.SessionToken == original {
		t.Fatal("refresh returned the same token; want a rotated successor")
	}
	if !resp.Data.InstanceAdmin {
		t.Fatal("refresh InstanceAdmin = false, want true (admin principal preserved)")
	}
	if resp.Data.Session.UserAgent != "refresh-rotate-agent" {
		t.Fatalf("refresh session UserAgent = %q, want refresh-rotate-agent", resp.Data.Session.UserAgent)
	}

	// The new token works for /api/auth/me.
	me := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + resp.Data.SessionToken,
	})
	if me.Code != http.StatusOK {
		t.Fatalf("me with refreshed token status = %d, want 200. body=%s", me.Code, me.Body.String())
	}

	// Replaying the original (now superseded) token triggers reuse detection
	// and collapses the family: both old and new tokens are now rejected.
	replay := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + original,
	})
	if replay.Code != http.StatusUnauthorized {
		t.Fatalf("me with replayed original status = %d, want 401. body=%s", replay.Code, replay.Body.String())
	}
	afterReuse := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + resp.Data.SessionToken,
	})
	if afterReuse.Code != http.StatusUnauthorized {
		t.Fatalf("me with successor after reuse status = %d, want 401 (family collapsed). body=%s",
			afterReuse.Code, afterReuse.Body.String())
	}
}

func TestAuthRefreshSessionAuthenticationFailureReportsNoRotation(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	token := bootstrapAdminSessionToken(t, e, "Refresh unavailable admin")
	if err := database.Reader().Close(); err != nil {
		t.Fatalf("closing reader: %v", err)
	}

	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + token,
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("refresh status = %d, want 503. body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &response)
	if response.Error.Code != http.StatusServiceUnavailable || response.Error.Message != "session renewal did not start" {
		t.Fatalf("refresh error = %+v, want explicit pre-rotation failure", response.Error)
	}
}

func TestAuthRefreshSessionReplayCleanupFailureIsNotRecoverable(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	original := bootstrapAdminSessionToken(t, e, "Refresh replay admin")
	headers := map[string]string{echo.HeaderAuthorization: "Bearer " + original}
	rotation := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", headers)
	if rotation.Code != http.StatusCreated {
		t.Fatalf("initial rotation status = %d, want 201. body=%s", rotation.Code, rotation.Body.String())
	}
	if err := database.Writer().Close(); err != nil {
		t.Fatalf("closing writer: %v", err)
	}

	replay := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", headers)
	if replay.Code != http.StatusInternalServerError {
		t.Fatalf("replay with unavailable family cleanup status = %d, want 500. body=%s", replay.Code, replay.Body.String())
	}
}

func TestAuthRefreshSessionMissingBearerReturnsUnauthorized(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doRequest(t, e, http.MethodPost, "/api/auth/session/refresh", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh without bearer status = %d, want 401. body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuthRefreshSessionNonRefreshableReturnsForbidden(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	// Materialize an active user so the non-refreshable session resolves a
	// principal up to the AbsoluteExpiresAt==nil refusal.
	ctx := context.Background()
	user := &models.User{DisplayName: "Refresh Non Refreshable", Status: models.UserStatusActive}
	if _, err := db.NewUserRepository(database).Create(ctx, user); err != nil {
		t.Fatalf("creating user: %v", err)
	}

	rawToken := "non-refreshable-session-token"
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		t.Fatalf("HashSessionToken returned error: %v", err)
	}
	// Active session (far-future expiry) with nil AbsoluteExpiresAt mirrors a
	// recovery / legacy session: refresh must refuse with 403.
	if _, err := db.NewSessionRepository(database).Create(ctx, &models.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating non-refreshable session: %v", err)
	}

	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + rawToken,
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("refresh non-refreshable status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	// The 403 body is the generic opaque "forbidden" message shared by every
	// StatusForbidden response (no policy-detail leakage); the 403 status code
	// is the documented non-refreshable signal.
	if !strings.Contains(rec.Body.String(), "forbidden") {
		t.Fatalf("refresh 403 body = %q, want generic forbidden message", rec.Body.String())
	}
}

func TestAuthRefreshSessionRateLimited(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	token := bootstrapAdminSessionToken(t, e, "Refresh Rate Limit Admin")

	// First refresh succeeds and consumes the per-user cooldown bucket.
	first := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + token,
	})
	if first.Code != http.StatusCreated {
		t.Fatalf("first refresh status = %d, want 201. body=%s", first.Code, first.Body.String())
	}
	var firstResp struct {
		Data struct {
			SessionToken string `json:"sessionToken"`
		} `json:"data"`
	}
	parseJSON(t, first.Body, &firstResp)

	// An immediate second refresh with the rotated token is bucketed per user,
	// so it is rate-limited before any rotation work runs.
	second := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/session/refresh", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + firstResp.Data.SessionToken,
	})
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second refresh status = %d, want 429. body=%s", second.Code, second.Body.String())
	}
}

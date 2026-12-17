package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/labstack/echo/v5"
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

	duplicate := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/bootstrap", `{"displayName":"Second Admin"}`, uniqueNonLoopbackRemoteAddrForTest(t), nil)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate bootstrap status = %d, want 409. body=%s", duplicate.Code, duplicate.Body.String())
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
			rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/bootstrap", tc.body, uniqueNonLoopbackRemoteAddrForTest(t), nil)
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

func TestAuthOIDCStartCallbackFlow(t *testing.T) {
	t.Parallel()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "oidc-api-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	provider := &apiFakeOIDCProvider{
		identity: services.OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "api-subject",
			Email:       "API-OIDC@EXAMPLE.TEST",
			DisplayName: "API OIDC User",
		},
	}
	userRepo := db.NewUserRepository(database)
	identityRepo := db.NewExternalIdentityRepository(database)
	linkedUser := &models.User{
		DisplayName: "API OIDC User",
		Email:       "api-oidc@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(context.Background(), linkedUser); err != nil {
		t.Fatalf("Create(linked user): %v", err)
	}
	if _, err := identityRepo.Create(context.Background(), &models.ExternalIdentity{
		UserID:        linkedUser.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "api-subject",
		EmailSnapshot: "api-oidc@example.test",
	}); err != nil {
		t.Fatalf("Create(external identity): %v", err)
	}
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{OIDCRedirectURL: "https://app.example.test/auth/callback"})
	e.GET("/api/auth/oidc/start", auth.StartOIDCLogin)
	e.POST("/api/auth/oidc/callback", auth.CompleteOIDCCallback)

	start := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/oidc/start", "", map[string]string{
		"User-Agent": "oidc-api-start",
	})
	if start.Code != http.StatusOK {
		t.Fatalf("oidc start status = %d, want 200. body=%s", start.Code, start.Body.String())
	}
	var startResp struct {
		Data struct {
			AuthorizationURL string `json:"authorizationUrl"`
		} `json:"data"`
	}
	parseJSON(t, start.Body, &startResp)
	if startResp.Data.AuthorizationURL == "" {
		t.Fatal("authorizationUrl is empty")
	}
	if !strings.Contains(startResp.Data.AuthorizationURL, "code_challenge_method=S256") {
		t.Fatalf("authorizationUrl missing S256 PKCE method: %s", startResp.Data.AuthorizationURL)
	}
	proof := webOIDCCallbackCookie(t, start)
	state, nonce := provider.lastState, provider.lastNonce
	otherStart := doRequestRaw(t, e, http.MethodGet, "/api/auth/oidc/start", "", uniqueNonLoopbackRemoteAddrForTest(t), nil)
	otherProof := webOIDCCallbackCookie(t, otherStart)
	otherState, otherNonce := provider.lastState, provider.lastNonce
	if proof.Name == otherProof.Name || proof.Value == otherProof.Value {
		t.Fatal("overlapping OIDC sign-ins must have distinct cookies")
	}
	callbackBody := fmt.Sprintf(`{"code":"provider-code","state":%q}`, state)
	foreign := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback", callbackBody,
		uniqueNonLoopbackRemoteAddrForTest(t), map[string]string{"Cookie": cookieHeader(otherProof)})
	if foreign.Code != http.StatusUnauthorized || len(foreign.Result().Cookies()) != 0 || provider.lastExchangeRedirect != "" {
		t.Fatalf("callback without the matching browser cookie: status=%d, want 401 before provider exchange", foreign.Code)
	}
	if _, err := database.Writer().ExecContext(context.Background(), `
		CREATE TRIGGER reject_oidc_state_consume BEFORE DELETE ON oidc_auth_states
		BEGIN SELECT RAISE(ABORT, 'state store temporarily unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	transient := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback", callbackBody,
		uniqueNonLoopbackRemoteAddrForTest(t), map[string]string{"Cookie": cookieHeader(proof)})
	if len(transient.Result().Cookies()) != 0 {
		t.Fatal("an unavailable state store must leave the browser proof available for retry")
	}
	if transient.Code != http.StatusServiceUnavailable || provider.lastExchangeRedirect != "" {
		t.Fatalf("unavailable state store: status=%d, want 503 before provider exchange", transient.Code)
	}
	if _, err := database.Writer().ExecContext(context.Background(), "DROP TRIGGER reject_oidc_state_consume"); err != nil {
		t.Fatal(err)
	}
	provider.identity.Nonce = nonce

	ready := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		remoteAddr := uniqueNonLoopbackRemoteAddrForTest(t)
		go func() {
			<-ready
			responses <- doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback", callbackBody, remoteAddr,
				map[string]string{"User-Agent": "oidc-api-callback", "Cookie": cookieHeader(proof)})
		}()
	}
	close(ready)
	callback, duplicate := <-responses, <-responses
	if duplicate.Code == http.StatusCreated {
		callback, duplicate = duplicate, callback
	}
	if callback.Code != http.StatusCreated || duplicate.Code != http.StatusUnauthorized || provider.exchangeCalls != 1 {
		t.Fatalf("concurrent callback statuses = %d, %d with %d exchanges, want 201 and 401 with one exchange",
			callback.Code, duplicate.Code, provider.exchangeCalls)
	}
	cleared := callback.Result().Cookies()
	if len(cleared) != 1 || cleared[0].Name != proof.Name || cleared[0].Path != proof.Path ||
		cleared[0].Secure != proof.Secure || cleared[0].Domain != proof.Domain || cleared[0].MaxAge >= 0 {
		t.Fatal("OIDC callback must expire the completed browser cookie")
	}
	if strings.Contains(callback.Body.String(), "tokenHash") || strings.Contains(callback.Body.String(), "sha256:") {
		t.Fatalf("oidc callback leaked verifier material: %s", callback.Body.String())
	}
	var callbackResp struct {
		Data struct {
			SessionToken string `json:"sessionToken"`
			User         struct {
				Email       string `json:"email"`
				DisplayName string `json:"displayName"`
			} `json:"user"`
			Session struct {
				UserAgent string `json:"userAgent"`
			} `json:"session"`
		} `json:"data"`
	}
	parseJSON(t, callback.Body, &callbackResp)
	if callbackResp.Data.SessionToken == "" {
		t.Fatal("sessionToken is empty")
	}
	if callbackResp.Data.User.Email != "api-oidc@example.test" {
		t.Fatalf("email = %q, want normalized api-oidc@example.test", callbackResp.Data.User.Email)
	}
	if callbackResp.Data.User.DisplayName != "API OIDC User" {
		t.Fatalf("displayName = %q, want API OIDC User", callbackResp.Data.User.DisplayName)
	}
	if callbackResp.Data.Session.UserAgent != "oidc-api-callback" {
		t.Fatalf("session userAgent = %q, want oidc-api-callback", callbackResp.Data.Session.UserAgent)
	}

	replay := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback", callbackBody,
		uniqueNonLoopbackRemoteAddrForTest(t), map[string]string{"Cookie": cookieHeader(proof)})
	if replay.Code != http.StatusUnauthorized {
		t.Fatalf("oidc replay status = %d, want 401. body=%s", replay.Code, replay.Body.String())
	}
	provider.identity.Nonce = otherNonce
	otherCallback := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback",
		fmt.Sprintf(`{"code":"other-provider-code","state":%q}`, otherState),
		uniqueNonLoopbackRemoteAddrForTest(t), map[string]string{"Cookie": cookieHeader(otherProof)})
	if otherCallback.Code != http.StatusCreated {
		t.Fatalf("second valid OIDC callback status = %d, want 201. body=%s", otherCallback.Code, otherCallback.Body)
	}
}

func cookieHeader(cookie *http.Cookie) string { return cookie.Name + "=" + cookie.Value }

func webOIDCCallbackCookie(t *testing.T, start *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := start.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("OIDC start set %d browser cookies, want 1", len(cookies))
	}
	proof := cookies[0]
	if !proof.HttpOnly || !proof.Secure || proof.Domain != "" || proof.SameSite != http.SameSiteLaxMode ||
		!strings.HasPrefix(proof.Name, "__Host-") || proof.Path != "/" || proof.Value == "" || !proof.Expires.After(time.Now()) {
		t.Fatal("OIDC start must set a short-lived, host-only callback cookie")
	}
	if start.Header().Get("Cache-Control") != "no-store" || strings.Contains(start.Body.String(), proof.Value) {
		t.Fatal("OIDC start must keep the browser verifier out of cached responses and the response body")
	}
	return proof
}

func TestAuthNativeOIDCStartCallbackFlow(t *testing.T) {
	t.Parallel()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "oidc-api-native-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	const nativeRedirectURI = "litledger:///auth/callback"
	provider := &apiFakeOIDCProvider{
		identity: services.OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "api-native-subject",
			Email:       "API-NATIVE-OIDC@EXAMPLE.TEST",
			DisplayName: "API Native OIDC User",
		},
	}
	userRepo := db.NewUserRepository(database)
	identityRepo := db.NewExternalIdentityRepository(database)
	linkedUser := &models.User{
		DisplayName: "API Native OIDC User",
		Email:       "api-native-oidc@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(context.Background(), linkedUser); err != nil {
		t.Fatalf("Create(linked user): %v", err)
	}
	if _, err := identityRepo.Create(context.Background(), &models.ExternalIdentity{
		UserID:        linkedUser.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "api-native-subject",
		EmailSnapshot: "api-native-oidc@example.test",
	}); err != nil {
		t.Fatalf("Create(external identity): %v", err)
	}
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{
		OIDCRedirectURL:        "https://app.example.test/auth/callback",
		OIDCNativeRedirectURLs: []string{nativeRedirectURI},
	})
	e.POST("/api/auth/oidc/start", auth.StartNativeOIDCLogin)
	e.POST("/api/auth/oidc/callback", auth.CompleteOIDCCallback)

	start := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/oidc/start",
		fmt.Sprintf(`{"redirectUri":%q}`, nativeRedirectURI),
		map[string]string{"User-Agent": "oidc-api-native-start"},
	)
	if start.Code != http.StatusOK {
		t.Fatalf("native oidc start status = %d, want 200. body=%s", start.Code, start.Body.String())
	}
	var startResp struct {
		Data struct {
			AuthorizationURL      string `json:"authorizationUrl"`
			NativeHandoffVerifier string `json:"nativeHandoffVerifier"`
		} `json:"data"`
	}
	parseJSON(t, start.Body, &startResp)
	if !strings.Contains(startResp.Data.AuthorizationURL, "redirect_uri="+nativeRedirectURI) {
		t.Fatalf("authorizationUrl = %s, missing native redirect URI", startResp.Data.AuthorizationURL)
	}
	if startResp.Data.NativeHandoffVerifier == "" {
		t.Fatal("nativeHandoffVerifier is empty")
	}
	provider.identity.Nonce = provider.lastNonce

	missingVerifier := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback",
		fmt.Sprintf(`{"code":"provider-native-code","state":%q}`, provider.lastState),
		"198.51.100.20:4321",
		map[string]string{"User-Agent": "oidc-api-native-callback-missing"},
	)
	if missingVerifier.Code != http.StatusUnauthorized {
		t.Fatalf("native oidc callback without verifier status = %d, want 401. body=%s", missingVerifier.Code, missingVerifier.Body.String())
	}

	callback := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback",
		fmt.Sprintf(`{"code":"provider-native-code","state":%q,"nativeHandoffVerifier":%q}`, provider.lastState, startResp.Data.NativeHandoffVerifier),
		"198.51.100.21:4321",
		map[string]string{"User-Agent": "oidc-api-native-callback"},
	)
	if callback.Code != http.StatusCreated {
		t.Fatalf("native oidc callback status = %d, want 201. body=%s", callback.Code, callback.Body.String())
	}
	if provider.lastExchangeRedirect != nativeRedirectURI {
		t.Fatalf("exchange redirect URI = %q, want %q", provider.lastExchangeRedirect, nativeRedirectURI)
	}
}

func TestAuthOIDCStartStoresTrustedProxyClientIP(t *testing.T) {
	t.Parallel()

	const nativeRedirectURI = "litledger:///auth/callback"
	proxyCIDR := netip.MustParsePrefix("192.0.2.0/24")
	for _, tc := range []struct {
		name   string
		method string
		body   string
		cfg    *config.Config
	}{
		{
			name:   "browser",
			method: http.MethodGet,
			cfg: &config.Config{
				OIDCRedirectURL:   "https://app.example.test/auth/callback",
				TrustProxyHeaders: true,
				TrustedProxyCIDRs: []netip.Prefix{proxyCIDR},
			},
		},
		{
			name:   "native",
			method: http.MethodPost,
			body:   fmt.Sprintf(`{"redirectUri":%q}`, nativeRedirectURI),
			cfg: &config.Config{
				OIDCNativeRedirectURLs: []string{nativeRedirectURI},
				TrustProxyHeaders:      true,
				TrustedProxyCIDRs:      []netip.Prefix{proxyCIDR},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			database := newTestIdentityAPIURLDB(t)
			svc := services.NewIdentityService(
				db.NewIdentityBootstrapRepository(database),
				db.NewUserRepository(database),
				db.NewSessionRepository(database),
				db.NewInstanceAdminRepository(database),
				db.NewInvitationRepository(database),
			).WithOIDC(
				db.NewExternalIdentityRepository(database),
				db.NewOIDCAuthStateRepository(database),
				&apiFakeOIDCProvider{},
			)
			e := echo.New()
			e.HTTPErrorHandler = api.ErrorHandler
			auth := api.NewAuthHandler(svc, tc.cfg)
			if tc.method == http.MethodPost {
				e.POST("/api/auth/oidc/start", auth.StartNativeOIDCLogin)
			} else {
				e.GET("/api/auth/oidc/start", auth.StartOIDCLogin)
			}

			rec := doRequestRaw(t, e, tc.method, "/api/auth/oidc/start", tc.body, "192.0.2.10:54321", map[string]string{
				"X-Forwarded-For": "198.51.100.52",
			})
			if rec.Code != http.StatusOK {
				t.Fatalf("oidc start status = %d, want 200. body=%s", rec.Code, rec.Body.String())
			}

			var ipAddress string
			query := database.Dialect().RewritePlaceholders("SELECT ip_address FROM oidc_auth_states")
			if err := database.Reader().QueryRowContext(context.Background(), query).Scan(&ipAddress); err != nil {
				t.Fatalf("reading oidc auth-state ip_address: %v", err)
			}
			if ipAddress != "198.51.100.52" {
				t.Fatalf("oidc auth-state ip_address = %q, want trusted forwarded client IP", ipAddress)
			}
		})
	}
}

func TestAuthNativeOIDCStartRejectsUnallowlistedRedirect(t *testing.T) {
	t.Parallel()

	database := newTestIdentityAPIURLDB(t)
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		&apiFakeOIDCProvider{},
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{
		OIDCRedirectURL:        "https://app.example.test/auth/callback",
		OIDCNativeRedirectURLs: []string{"litledger:///auth/callback"},
	})
	e.POST("/api/auth/oidc/start", auth.StartNativeOIDCLogin)

	rec := doRequest(t, e, http.MethodPost, "/api/auth/oidc/start", `{"redirectUri":"evil:///auth/callback"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("native oidc unallowlisted status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "litledger:///auth/callback") {
		t.Fatalf("native oidc unallowlisted response leaked allowlist: %s", rec.Body.String())
	}
}

func TestAuthNativeOIDCStartAcceptsDefaultOfficialRedirect(t *testing.T) {
	// A stock self-hosted server: OIDC configured through the web variables,
	// OIDC_NATIVE_REDIRECT_URLS never set. Load must default the allowlist to
	// the official app callback so the app can sign in with no extra setup.
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("OIDC_ISSUER_URL", "https://issuer.example.test")
	t.Setenv("OIDC_CLIENT_ID", "lit-ledger")
	t.Setenv("OIDC_CLIENT_SECRET", "secret")
	t.Setenv("OIDC_REDIRECT_URL", "https://app.example.test/auth/callback")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if len(cfg.OIDCNativeRedirectURLs) != 1 || cfg.OIDCNativeRedirectURLs[0] != config.DefaultOIDCNativeRedirectURL {
		t.Fatalf("stock config OIDCNativeRedirectURLs = %q, want [%q]", cfg.OIDCNativeRedirectURLs, config.DefaultOIDCNativeRedirectURL)
	}

	database := newTestIdentityAPIURLDB(t)
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		&apiFakeOIDCProvider{},
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, cfg)
	e.POST("/api/auth/oidc/start", auth.StartNativeOIDCLogin)

	start := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/start",
		fmt.Sprintf(`{"redirectUri":%q}`, config.DefaultOIDCNativeRedirectURL),
		"198.51.100.30:4321",
		map[string]string{"User-Agent": "oidc-api-native-default-start"},
	)
	if start.Code != http.StatusOK {
		t.Fatalf("native oidc start with the default official redirect status = %d, want 200. body=%s", start.Code, start.Body.String())
	}
	var startResp struct {
		Data struct {
			AuthorizationURL      string `json:"authorizationUrl"`
			NativeHandoffVerifier string `json:"nativeHandoffVerifier"`
		} `json:"data"`
	}
	parseJSON(t, start.Body, &startResp)
	if !strings.Contains(startResp.Data.AuthorizationURL, "redirect_uri="+config.DefaultOIDCNativeRedirectURL) {
		t.Fatalf("authorizationUrl = %s, missing the default official redirect", startResp.Data.AuthorizationURL)
	}
	if startResp.Data.NativeHandoffVerifier == "" {
		t.Fatal("nativeHandoffVerifier is empty")
	}

	rejected := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/start",
		`{"redirectUri":"evil:///auth/callback"}`,
		"198.51.100.31:4321",
		map[string]string{"User-Agent": "oidc-api-native-default-reject"},
	)
	if rejected.Code != http.StatusBadRequest {
		t.Fatalf("native oidc start with a non-official redirect status = %d, want 400. body=%s", rejected.Code, rejected.Body.String())
	}
}

func TestAuthNativeOIDCStartDisabledWhenNativeRedirectsUnconfigured(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		svc  func(*db.DB) *services.IdentityService
		cfg  *config.Config
	}{
		{
			name: "oidc provider unconfigured",
			svc: func(database *db.DB) *services.IdentityService {
				return services.NewIdentityService(
					db.NewIdentityBootstrapRepository(database),
					db.NewUserRepository(database),
					db.NewSessionRepository(database),
					db.NewInstanceAdminRepository(database),
					db.NewInvitationRepository(database),
				)
			},
			cfg: &config.Config{
				OIDCRedirectURL:        "https://app.example.test/auth/callback",
				OIDCNativeRedirectURLs: []string{"litledger:///auth/callback"},
			},
		},
		{
			name: "native redirects unconfigured",
			svc: func(database *db.DB) *services.IdentityService {
				return services.NewIdentityService(
					db.NewIdentityBootstrapRepository(database),
					db.NewUserRepository(database),
					db.NewSessionRepository(database),
					db.NewInstanceAdminRepository(database),
					db.NewInvitationRepository(database),
				).WithOIDC(
					db.NewExternalIdentityRepository(database),
					db.NewOIDCAuthStateRepository(database),
					&apiFakeOIDCProvider{},
				)
			},
			cfg: &config.Config{OIDCRedirectURL: "https://app.example.test/auth/callback"},
		},
		{
			name: "native redirects explicitly empty",
			svc: func(database *db.DB) *services.IdentityService {
				return services.NewIdentityService(
					db.NewIdentityBootstrapRepository(database),
					db.NewUserRepository(database),
					db.NewSessionRepository(database),
					db.NewInstanceAdminRepository(database),
					db.NewInvitationRepository(database),
				).WithOIDC(
					db.NewExternalIdentityRepository(database),
					db.NewOIDCAuthStateRepository(database),
					&apiFakeOIDCProvider{},
				)
			},
			cfg: &config.Config{
				OIDCRedirectURL:        "https://app.example.test/auth/callback",
				OIDCNativeRedirectURLs: []string{},
			},
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			database := newTestIdentityAPIURLDB(t)
			e := echo.New()
			e.HTTPErrorHandler = api.ErrorHandler
			auth := api.NewAuthHandler(tc.svc(database), tc.cfg)
			e.POST("/api/auth/oidc/start", auth.StartNativeOIDCLogin)

			rec := doRequest(t, e, http.MethodPost, "/api/auth/oidc/start", `{"redirectUri":"https://evil.example.test/auth/callback"}`)
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("native oidc unconfigured status = %d, want 503. body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAuthOIDCCallbackInvalidProviderEmailReturnsUnauthorized(t *testing.T) {
	t.Parallel()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "oidc-api-bad-email-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	provider := &apiFakeOIDCProvider{
		identity: services.OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "api-bad-email-subject",
			Email:       "not-an-email",
			DisplayName: "Bad Email User",
		},
	}
	userRepo := db.NewUserRepository(database)
	identityRepo := db.NewExternalIdentityRepository(database)
	linkedUser := &models.User{
		DisplayName: "Bad Email User",
		Email:       "bad-email@example.test",
		Status:      models.UserStatusActive,
	}
	if _, err := userRepo.Create(context.Background(), linkedUser); err != nil {
		t.Fatalf("Create(linked user): %v", err)
	}
	if _, err := identityRepo.Create(context.Background(), &models.ExternalIdentity{
		UserID:        linkedUser.ID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "api-bad-email-subject",
		EmailSnapshot: "bad-email@example.test",
	}); err != nil {
		t.Fatalf("Create(external identity): %v", err)
	}
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		userRepo,
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{OIDCRedirectURL: "https://app.example.test/auth/callback"})
	e.GET("/api/auth/oidc/start", auth.StartOIDCLogin)
	e.POST("/api/auth/oidc/callback", auth.CompleteOIDCCallback)

	start := doRequest(t, e, http.MethodGet, "/api/auth/oidc/start", "")
	if start.Code != http.StatusOK {
		t.Fatalf("oidc start status = %d, want 200. body=%s", start.Code, start.Body.String())
	}
	provider.identity.Nonce = provider.lastNonce

	callback := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/oidc/callback",
		fmt.Sprintf(`{"code":"provider-code","state":%q}`, provider.lastState),
		map[string]string{"Cookie": cookieHeader(webOIDCCallbackCookie(t, start))})
	if callback.Code != http.StatusUnauthorized {
		t.Fatalf("oidc callback status = %d, want 401. body=%s", callback.Code, callback.Body.String())
	}
	var resp api.ErrorResponse
	parseJSON(t, callback.Body, &resp)
	if resp.Error.Message != "unauthorized" {
		t.Fatalf("oidc callback error message = %q, want unauthorized", resp.Error.Message)
	}
	if strings.Contains(callback.Body.String(), "email") || strings.Contains(callback.Body.String(), "valid email") {
		t.Fatalf("oidc callback leaked provider email validation detail: %s", callback.Body.String())
	}
	var sessionCount int
	if err := database.Reader().QueryRowContext(context.Background(), database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM sessions WHERE user_id = ?"), linkedUser.ID).Scan(&sessionCount); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessionCount != 0 {
		t.Fatalf("sessions created for invalid provider email = %d, want 0", sessionCount)
	}
}

func TestAuthOIDCStartMissingRedirectReturnsMisconfigured(t *testing.T) {
	t.Parallel()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "oidc-api-missing-redirect-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		&apiFakeOIDCProvider{},
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{OIDCRedirectURL: "   "})
	e.GET("/api/auth/oidc/start", auth.StartOIDCLogin)

	rec := doRequest(t, e, http.MethodGet, "/api/auth/oidc/start", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("oidc start status = %d, want 503. body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "redirectUri") {
		t.Fatalf("oidc start leaked server-side redirect config as request field: %s", rec.Body.String())
	}
}

func TestAuthOIDCCallbackMissingLinkedUserReturnsUnauthorized(t *testing.T) {
	t.Parallel()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "oidc-api-orphan-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	provider := &apiFakeOIDCProvider{
		identity: services.OIDCProviderIdentity{
			Issuer:      "https://issuer.example.test",
			Subject:     "api-orphan-subject",
			Email:       "orphan@example.test",
			DisplayName: "Orphan User",
		},
	}
	identityRepo := db.NewExternalIdentityRepository(database)
	const missingUserID int64 = 987654
	if _, err := database.Writer().ExecContext(context.Background(), "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatalf("disable foreign keys: %v", err)
	}
	_, err = identityRepo.Create(context.Background(), &models.ExternalIdentity{
		UserID:        missingUserID,
		Provider:      "oidc",
		Issuer:        "https://issuer.example.test",
		Subject:       "api-orphan-subject",
		EmailSnapshot: "orphan@example.test",
	})
	if _, pragmaErr := database.Writer().ExecContext(context.Background(), "PRAGMA foreign_keys = ON"); pragmaErr != nil {
		t.Fatalf("reenable foreign keys: %v", pragmaErr)
	}
	if err != nil {
		t.Fatalf("Create(orphan external identity): %v", err)
	}
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		identityRepo,
		db.NewOIDCAuthStateRepository(database),
		provider,
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{OIDCRedirectURL: "https://app.example.test/auth/callback"})
	e.GET("/api/auth/oidc/start", auth.StartOIDCLogin)
	e.POST("/api/auth/oidc/callback", auth.CompleteOIDCCallback)

	start := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/oidc/start", "", nil)
	if start.Code != http.StatusOK {
		t.Fatalf("oidc start status = %d, want 200. body=%s", start.Code, start.Body.String())
	}
	provider.identity.Nonce = provider.lastNonce
	callback := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/oidc/callback",
		fmt.Sprintf(`{"code":"provider-code","state":%q}`, provider.lastState),
		map[string]string{"Cookie": cookieHeader(webOIDCCallbackCookie(t, start))},
	)
	if callback.Code != http.StatusUnauthorized {
		t.Fatalf("oidc callback status = %d, want 401 for missing linked user. body=%s", callback.Code, callback.Body.String())
	}
	if strings.Contains(callback.Body.String(), "not found") {
		t.Fatalf("oidc callback leaked not-found detail: %s", callback.Body.String())
	}
}

func TestAuthOIDCCallbackRateLimited(t *testing.T) {
	t.Parallel()

	database := newTestIdentityAPIURLDB(t)
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		&apiFakeOIDCProvider{},
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{OIDCRedirectURL: "https://app.example.test/auth/callback"})
	e.POST("/api/auth/oidc/callback", auth.CompleteOIDCCallback)

	first := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback",
		`{"code":"provider-code","state":"missing-state"}`, "203.0.113.8:1234", nil)
	if first.Code == http.StatusTooManyRequests {
		t.Fatalf("first oidc callback status = 429, want first request to consume limiter after service handling")
	}
	second := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback",
		`{"code":"provider-code","state":"missing-state"}`, "203.0.113.8:1234", nil)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second oidc callback status = %d, want 429. body=%s", second.Code, second.Body.String())
	}
}

func TestAuthOIDCStartRateLimited(t *testing.T) {
	t.Parallel()

	database := newTestIdentityAPIURLDB(t)
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		&apiFakeOIDCProvider{},
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{OIDCRedirectURL: "https://app.example.test/auth/callback"})
	e.GET("/api/auth/oidc/start", auth.StartOIDCLogin)

	first := doRequestRaw(t, e, http.MethodGet, "/api/auth/oidc/start", "", "203.0.113.9:1234", nil)
	if first.Code == http.StatusTooManyRequests {
		t.Fatalf("first oidc start status = 429, want first request to consume limiter after service handling")
	}
	second := doRequestRaw(t, e, http.MethodGet, "/api/auth/oidc/start", "", "203.0.113.9:1234", nil)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second oidc start status = %d, want 429. body=%s", second.Code, second.Body.String())
	}
}

func TestAuthNativeOIDCStartRateLimited(t *testing.T) {
	t.Parallel()

	const nativeRedirectURI = "litledger:///auth/callback"

	database := newTestIdentityAPIURLDB(t)
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	).WithOIDC(
		db.NewExternalIdentityRepository(database),
		db.NewOIDCAuthStateRepository(database),
		&apiFakeOIDCProvider{},
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{OIDCNativeRedirectURLs: []string{nativeRedirectURI}})
	e.POST("/api/auth/oidc/start", auth.StartNativeOIDCLogin)

	body := fmt.Sprintf(`{"redirectUri":%q}`, nativeRedirectURI)
	first := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/start", body, "203.0.113.10:1234", nil)
	if first.Code != http.StatusOK {
		t.Fatalf("first native oidc start status = %d, want 200. body=%s", first.Code, first.Body.String())
	}
	second := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/start", body, "203.0.113.10:1234", nil)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second native oidc start status = %d, want 429. body=%s", second.Code, second.Body.String())
	}
}

func TestAuthOIDCStartDisabledWhenUnconfigured(t *testing.T) {
	t.Parallel()

	database := newTestIdentityAPIURLDB(t)
	svc := services.NewIdentityService(
		db.NewIdentityBootstrapRepository(database),
		db.NewUserRepository(database),
		db.NewSessionRepository(database),
		db.NewInstanceAdminRepository(database),
		db.NewInvitationRepository(database),
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	auth := api.NewAuthHandler(svc, &config.Config{})
	e.GET("/api/auth/oidc/start", auth.StartOIDCLogin)

	rec := doRequest(t, e, http.MethodGet, "/api/auth/oidc/start", "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("oidc start unconfigured status = %d, want 503. body=%s", rec.Code, rec.Body.String())
	}
}

type apiFakeOIDCProvider struct {
	exchangeMu           sync.Mutex
	exchangeCalls        int
	identity             services.OIDCProviderIdentity
	lastState            string
	lastNonce            string
	lastExchangeRedirect string
}

func (p *apiFakeOIDCProvider) AuthCodeURL(ctx context.Context, state, nonce, codeChallenge, redirectURI string) (string, error) {
	p.lastState = state
	p.lastNonce = nonce
	return "https://issuer.example.test/auth?state=" + state + "&nonce=" + nonce + "&code_challenge=" + codeChallenge + "&code_challenge_method=S256&redirect_uri=" + redirectURI, nil
}

func (p *apiFakeOIDCProvider) Exchange(ctx context.Context, input services.OIDCExchangeInput) (services.OIDCProviderIdentity, error) {
	if input.Code == "" || input.CodeVerifier == "" || input.RedirectURI == "" {
		return services.OIDCProviderIdentity{}, errors.New("missing exchange input")
	}
	p.exchangeMu.Lock()
	defer p.exchangeMu.Unlock()
	p.exchangeCalls++
	p.lastExchangeRedirect = input.RedirectURI
	return p.identity, nil
}

func newTestIdentityAPIURLDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.NewDB(filepath.Join(t.TempDir(), "oidc-unconfigured.db"), 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestRouteAuthenticationMiddlewareRejectsUnauthenticatedProtectedRoutes(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(t.TempDir(), "route-auth.db"),
		DataDir: t.TempDir(),
	})
	e.GET("/api/health", func(c *echo.Context) error {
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

	oidcStart := doRequestRaw(t, e, http.MethodGet, "/api/auth/oidc/start", "", "", nil)
	if oidcStart.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /api/auth/oidc/start status = %d, want handler-level 503. body=%s", oidcStart.Code, oidcStart.Body.String())
	}

	oidcCallback := doRequestRaw(t, e, http.MethodPost, "/api/auth/oidc/callback", `{}`, "", nil)
	if oidcCallback.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST /api/auth/oidc/callback status = %d, want handler-level 503. body=%s", oidcCallback.Code, oidcCallback.Body.String())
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
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("recovery status = %d, want 401. body=%s", rec.Code, rec.Body.String())
	}
}

func TestAuthInvitationManagementFlow(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := bootstrapAdminSessionToken(t, e, "Invitation Admin")
	libraryScope := createAuthTestLibraryScope(t, database, "Invitation Management Library")

	create := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations",
		fmt.Sprintf(`{"targetEmail":" INVITE@EXAMPLE.TEST ","label":" Reader Invite ","libraryScope":" %s ","role":"reader"}`, libraryScope),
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
	if createResp.Data.LibraryScope != libraryScope {
		t.Fatalf("libraryScope = %q, want trimmed %s", createResp.Data.LibraryScope, libraryScope)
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

func TestAuthInvitationCreateAllowsLibraryAdminForOwnedLibrary(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ownedScope := createAuthTestLibraryScope(t, database, "Owned Invite Library")
	otherScope := createAuthTestLibraryScope(t, database, "Other Invite Library")
	ownedLibraryID := mustParseLibraryScopeIDForTest(t, ownedScope)
	libraryAdminToken := createLibraryAdminSessionToken(t, database, ownedLibraryID)

	create := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations",
		fmt.Sprintf(`{"targetEmail":"reader@example.test","libraryScope":"%s","role":"reader"}`, ownedScope),
		map[string]string{echo.HeaderAuthorization: "Bearer " + libraryAdminToken})
	if create.Code != http.StatusCreated {
		t.Fatalf("library-admin create invitation status = %d, want 201. body=%s", create.Code, create.Body.String())
	}

	var createResp struct {
		Data struct {
			LibraryScope    string `json:"libraryScope"`
			Role            string `json:"role"`
			InvitationToken string `json:"invitationToken"`
		} `json:"data"`
	}
	parseJSON(t, create.Body, &createResp)
	if createResp.Data.LibraryScope != ownedScope || createResp.Data.Role != models.InvitationRoleReader || createResp.Data.InvitationToken == "" {
		t.Fatalf("library-admin invite payload = %+v, want scope=%s role=%s token set", createResp.Data, ownedScope, models.InvitationRoleReader)
	}

	crossLibrary := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations",
		fmt.Sprintf(`{"targetEmail":"other@example.test","libraryScope":"%s","role":"reader"}`, otherScope),
		map[string]string{echo.HeaderAuthorization: "Bearer " + libraryAdminToken})
	if crossLibrary.Code != http.StatusForbidden {
		t.Fatalf("library-admin cross-library invite status = %d, want 403. body=%s", crossLibrary.Code, crossLibrary.Body.String())
	}

	instanceAdminInvite := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations",
		`{"label":"Server Admin","role":"instance_admin"}`,
		map[string]string{echo.HeaderAuthorization: "Bearer " + libraryAdminToken})
	if instanceAdminInvite.Code != http.StatusForbidden {
		t.Fatalf("library-admin instance-admin invite status = %d, want 403. body=%s", instanceAdminInvite.Code, instanceAdminInvite.Body.String())
	}

	list := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/invitations", "",
		map[string]string{echo.HeaderAuthorization: "Bearer " + libraryAdminToken})
	if list.Code != http.StatusForbidden {
		t.Fatalf("library-admin list invitations status = %d, want 403. body=%s", list.Code, list.Body.String())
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
		{name: "filesystem roots", method: http.MethodGet, path: "/api/fs/roots"},
		{name: "filesystem browse", method: http.MethodGet, path: "/api/fs/browse"},
		{name: "backups list", method: http.MethodGet, path: "/api/backups"},
		{name: "backup detail", method: http.MethodGet, path: "/api/backups/1"},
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

// createInvitationAsAdmin issues a fresh invitation via the admin API
// and returns the one-time raw invitation token plus the invitation id.
func createInvitationAsAdmin(t *testing.T, e *echo.Echo, database *db.DB, adminToken, body string) (string, int64) {
	t.Helper()
	body = canonicalizeInvitationLibraryScopeForTest(t, database, body)
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations", body, map[string]string{
		echo.HeaderAuthorization: "Bearer " + adminToken,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invitation status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			ID              int64  `json:"id"`
			InvitationToken string `json:"invitationToken"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.InvitationToken == "" || resp.Data.ID == 0 {
		t.Fatalf("create invitation response missing token/id: %s", rec.Body.String())
	}
	return resp.Data.InvitationToken, resp.Data.ID
}

func canonicalizeInvitationLibraryScopeForTest(t *testing.T, database *db.DB, body string) string {
	t.Helper()
	if database == nil || !strings.Contains(body, `"libraryScope"`) {
		return body
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return body
	}
	role, _ := payload["role"].(string)
	scope, _ := payload["libraryScope"].(string)
	if role == models.InvitationRoleInstanceAdmin || strings.TrimSpace(scope) == "" {
		return body
	}
	if _, err := models.ParseLibraryScopeID(scope); err == nil {
		return body
	}
	payload["libraryScope"] = createAuthTestLibraryScope(t, database, "Auth Test Library "+strings.TrimPrefix(scope, models.LibraryScopePrefix))
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal canonicalized invitation request: %v", err)
	}
	return string(encoded)
}

func createAuthTestLibraryScope(t *testing.T, database *db.DB, name string) string {
	t.Helper()
	library := &models.Library{Name: name}
	if _, err := db.NewLibraryRepository(database).Create(context.Background(), library); err != nil {
		t.Fatalf("Create(test library %q) returned error: %v", name, err)
	}
	return models.FormatLibraryScope(library.ID)
}

func TestAuthRedeemInvitationHappyLibrary(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := bootstrapAdminSessionToken(t, e, "Redeem Library Admin")
	rawInvite, _ := createInvitationAsAdmin(t, e, database, adminToken,
		`{"targetEmail":"redeem-library@example.test","label":"Library Invitee","libraryScope":"library:main","role":"reader"}`)

	body := `{"invitationToken":"` + rawInvite + `","displayName":"Library Invitee Override","email":" REDEEM-LIBRARY@EXAMPLE.TEST "}`
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem", body, map[string]string{
		"User-Agent": "redeem-library-test-agent",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("redeem status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tokenHash") ||
		strings.Contains(rec.Body.String(), "sha256:") ||
		strings.Contains(rec.Body.String(), rawInvite) {
		t.Fatalf("redeem response leaked token material: %s", rec.Body.String())
	}
	var resp struct {
		Data struct {
			SessionToken  string `json:"sessionToken"`
			InstanceAdmin bool   `json:"instanceAdmin"`
			User          struct {
				DisplayName string `json:"displayName"`
				Email       string `json:"email"`
				Status      string `json:"status"`
			} `json:"user"`
			Session struct {
				UserAgent string `json:"userAgent"`
			} `json:"session"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.SessionToken == "" {
		t.Fatal("redeem response sessionToken is empty")
	}
	if resp.Data.InstanceAdmin {
		t.Fatal("redeem library invite InstanceAdmin = true, want false")
	}
	if resp.Data.User.DisplayName != "Library Invitee Override" {
		t.Fatalf("DisplayName = %q, want override", resp.Data.User.DisplayName)
	}
	if resp.Data.User.Email != "redeem-library@example.test" {
		t.Fatalf("Email = %q, want normalized target email", resp.Data.User.Email)
	}
	if resp.Data.User.Status != models.UserStatusActive {
		t.Fatalf("Status = %q, want %q", resp.Data.User.Status, models.UserStatusActive)
	}
	if resp.Data.Session.UserAgent != "redeem-library-test-agent" {
		t.Fatalf("Session UserAgent = %q, want redeem-library-test-agent", resp.Data.Session.UserAgent)
	}

	// Confirm the issued bearer session works for /api/auth/me and
	// reports instanceAdmin=false.
	me := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + resp.Data.SessionToken,
	})
	if me.Code != http.StatusOK {
		t.Fatalf("me with redeemed session status = %d, want 200. body=%s", me.Code, me.Body.String())
	}
	var meResp struct {
		Data struct {
			InstanceAdmin bool `json:"instanceAdmin"`
		} `json:"data"`
	}
	parseJSON(t, me.Body, &meResp)
	if meResp.Data.InstanceAdmin {
		t.Fatal("me InstanceAdmin = true on library redemption, want false")
	}
}

func TestAuthMeIncludesLibraryRoles(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := bootstrapAdminSessionToken(t, e, "Role Payload Admin")

	library := &models.Library{Name: "Role Payload Library"}
	if _, err := db.NewLibraryRepository(database).Create(context.Background(), library); err != nil {
		t.Fatalf("Create(role payload library) returned error: %v", err)
	}
	scope := models.FormatLibraryScope(library.ID)
	rawInvite, _ := createInvitationAsAdmin(t, e, database, adminToken,
		fmt.Sprintf(`{"targetEmail":"role-payload@example.test","label":"Role Payload User","libraryScope":%q,"role":"library_admin"}`, scope))

	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		`{"invitationToken":"`+rawInvite+`","displayName":"Role Payload User","email":"role-payload@example.test"}`,
		map[string]string{"User-Agent": "role-payload-test-agent"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("redeem status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	key := strconv.FormatInt(library.ID, 10)
	var redeemResp struct {
		Data struct {
			SessionToken  string            `json:"sessionToken"`
			InstanceAdmin bool              `json:"instanceAdmin"`
			LibraryRoles  map[string]string `json:"libraryRoles"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &redeemResp)
	if redeemResp.Data.SessionToken == "" {
		t.Fatal("redeem response sessionToken is empty")
	}
	if redeemResp.Data.InstanceAdmin {
		t.Fatal("redeem InstanceAdmin = true, want false for library_admin invitation")
	}
	if got := redeemResp.Data.LibraryRoles[key]; got != models.InvitationRoleLibraryAdmin {
		t.Fatalf("redeem libraryRoles[%q] = %q, want %q (body=%s)", key, got, models.InvitationRoleLibraryAdmin, rec.Body.String())
	}

	me := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + redeemResp.Data.SessionToken,
	})
	if me.Code != http.StatusOK {
		t.Fatalf("me with redeemed session status = %d, want 200. body=%s", me.Code, me.Body.String())
	}
	var meResp struct {
		Data struct {
			InstanceAdmin bool              `json:"instanceAdmin"`
			LibraryRoles  map[string]string `json:"libraryRoles"`
		} `json:"data"`
	}
	parseJSON(t, me.Body, &meResp)
	if meResp.Data.InstanceAdmin {
		t.Fatal("me InstanceAdmin = true, want false for library_admin invitation")
	}
	if got := meResp.Data.LibraryRoles[key]; got != models.InvitationRoleLibraryAdmin {
		t.Fatalf("me libraryRoles[%q] = %q, want %q (body=%s)", key, got, models.InvitationRoleLibraryAdmin, me.Body.String())
	}
}

func TestAuthRedeemInvitationHappyInstanceAdmin(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := bootstrapAdminSessionToken(t, e, "Redeem Admin Inviter")
	rawInvite, _ := createInvitationAsAdmin(t, e, database, adminToken,
		`{"label":"New Admin Invite","role":"instance_admin"}`)

	body := `{"invitationToken":"` + rawInvite + `","displayName":"New Admin"}`
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem", body, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("redeem admin status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			SessionToken  string `json:"sessionToken"`
			InstanceAdmin bool   `json:"instanceAdmin"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if !resp.Data.InstanceAdmin {
		t.Fatal("redeem admin InstanceAdmin = false, want true")
	}
	if resp.Data.SessionToken == "" {
		t.Fatal("redeem admin sessionToken is empty")
	}

	me := doRequestWithHeaders(t, e, http.MethodGet, "/api/auth/me", "", map[string]string{
		echo.HeaderAuthorization: "Bearer " + resp.Data.SessionToken,
	})
	if me.Code != http.StatusOK {
		t.Fatalf("me with admin redeemed session status = %d, want 200. body=%s", me.Code, me.Body.String())
	}
	var meResp struct {
		Data struct {
			InstanceAdmin bool `json:"instanceAdmin"`
		} `json:"data"`
	}
	parseJSON(t, me.Body, &meResp)
	if !meResp.Data.InstanceAdmin {
		t.Fatal("me InstanceAdmin = false after instance_admin redemption, want true")
	}
}

func TestAuthRedeemInvitationErrorMapping(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		setup      func(t *testing.T, e *echo.Echo, database *db.DB, adminToken string) string
		body       func(invite string) string
		wantCode   int
		wantMsg    string
		bodyDirect string
	}{
		{
			name: "unknown token returns 401",
			setup: func(t *testing.T, e *echo.Echo, database *db.DB, adminToken string) string {
				return "raw-unknown-invite-token"
			},
			body:     func(invite string) string { return `{"invitationToken":"` + invite + `"}` },
			wantCode: http.StatusUnauthorized,
		},
		{
			name:       "empty token returns 401",
			bodyDirect: `{"invitationToken":"  "}`,
			wantCode:   http.StatusUnauthorized,
		},
		{
			name:       "missing token returns 401",
			bodyDirect: `{"displayName":"No Token"}`,
			wantCode:   http.StatusUnauthorized,
		},
		{
			name:       "malformed json returns 400",
			bodyDirect: `{not-json`,
			wantCode:   http.StatusBadRequest,
		},
		{
			name: "targeted invite rejects mismatched email",
			setup: func(t *testing.T, e *echo.Echo, database *db.DB, adminToken string) string {
				rawInvite, _ := createInvitationAsAdmin(t, e, database, adminToken,
					`{"targetEmail":"targeted@example.test","label":"Targeted","libraryScope":"library:targeted","role":"reader"}`)
				return rawInvite
			},
			body:     func(invite string) string { return `{"invitationToken":"` + invite + `","email":"other@example.test"}` },
			wantCode: http.StatusBadRequest,
			wantMsg:  "email: must match invitation target email",
		},
		{
			// The expired branch is handled by a dedicated switch arm
			// in the test body so the setup closure can share the
			// per-subtest `database` handle. The placeholder closures
			// here keep the test-table tuple valid; the real setup is
			// inline below.
			name:     "expired token returns 410",
			body:     func(invite string) string { return `{"invitationToken":"` + invite + `"}` },
			wantCode: http.StatusGone,
			wantMsg:  "invitation expired or revoked",
		},
		{
			name: "revoked token returns 410",
			setup: func(t *testing.T, e *echo.Echo, database *db.DB, adminToken string) string {
				rawInvite, id := createInvitationAsAdmin(t, e, database, adminToken,
					`{"label":"Revoked","libraryScope":"library:revoked","role":"reader"}`)
				revokeBody := `{"id":` + strconv.FormatInt(id, 10) + `}`
				rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/revoke", revokeBody,
					map[string]string{echo.HeaderAuthorization: "Bearer " + adminToken})
				if rec.Code != http.StatusOK {
					t.Fatalf("revoke setup status = %d, want 200. body=%s", rec.Code, rec.Body.String())
				}
				return rawInvite
			},
			body:     func(invite string) string { return `{"invitationToken":"` + invite + `"}` },
			wantCode: http.StatusGone,
			wantMsg:  "invitation expired or revoked",
		},
		{
			name: "already redeemed returns 409",
			setup: func(t *testing.T, e *echo.Echo, database *db.DB, adminToken string) string {
				rawInvite, _ := createInvitationAsAdmin(t, e, database, adminToken,
					`{"label":"AlreadyRedeemed","libraryScope":"library:already","role":"reader"}`)
				// First redemption succeeds. Use a distinct
				// non-loopback remote so it does not consume the
				// limiter budget for the assertion request.
				body := `{"invitationToken":"` + rawInvite + `","displayName":"First"}`
				setupRemote := uniqueNonLoopbackRemoteAddrForTest(t)
				rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem", body, setupRemote, nil)
				if rec.Code != http.StatusCreated {
					t.Fatalf("first redemption setup status = %d, want 201. body=%s", rec.Code, rec.Body.String())
				}
				return rawInvite
			},
			body:     func(invite string) string { return `{"invitationToken":"` + invite + `","displayName":"Second"}` },
			wantCode: http.StatusConflict,
			wantMsg:  "invitation already redeemed",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e, database := setupTestServer(t)
			adminToken := bootstrapAdminSessionToken(t, e, "Redeem Error "+tc.name)

			var body string
			switch {
			case tc.bodyDirect != "":
				body = tc.bodyDirect
			case tc.name == "expired token returns 410":
				rawInvite, _ := createInvitationAsAdmin(t, e, database, adminToken,
					`{"label":"Expired","libraryScope":"library:expired","role":"reader"}`)
				expireInvitationDirectly(t, database, rawInvite)
				body = `{"invitationToken":"` + rawInvite + `"}`
			case tc.setup != nil:
				invite := tc.setup(t, e, database, adminToken)
				body = tc.body(invite)
			default:
				body = tc.body("")
			}

			// Use a distinct remote address per sub-test so the 5s
			// per-bucket-key redeem cooldown from `setup` actions (e.g.
			// the "already redeemed" pre-redemption) does not bleed
			// into the assertion request.
			remoteAddr := uniqueNonLoopbackRemoteAddrForTest(t)
			rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem", body, remoteAddr, nil)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d. body=%s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "tokenHash") || strings.Contains(rec.Body.String(), "sha256:") {
				t.Fatalf("error response leaked token material: %s", rec.Body.String())
			}
			if tc.wantMsg != "" {
				var errResp struct {
					Error struct {
						Message string `json:"message"`
					} `json:"error"`
				}
				parseJSON(t, rec.Body, &errResp)
				if errResp.Error.Message != tc.wantMsg {
					t.Fatalf("error message = %q, want %q", errResp.Error.Message, tc.wantMsg)
				}
			}
		})
	}
}

func TestAuthRedeemInvitationDoesNotLeakRawTokenOnUnknownInvite(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rawInvite := "raw-attacker-supplied-invitation-token"
	body := `{"invitationToken":"` + rawInvite + `"}`
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem", body, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401. body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), rawInvite) {
		t.Fatalf("error response echoed raw invitation token: %s", rec.Body.String())
	}
}

func TestAuthRedeemInvitationRateLimitSharedAcrossLoopbackFamilies(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	adminToken := bootstrapAdminSessionToken(t, e, "Redeem RateLimit Admin")
	rawInvite, _ := createInvitationAsAdmin(t, e, database, adminToken,
		`{"label":"RateLimitInvite","libraryScope":"library:ratelimit","role":"reader"}`)

	first := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		`{"invitationToken":"`+rawInvite+`","displayName":"First Attempt"}`, "127.0.0.1:4321", nil)
	if first.Code != http.StatusCreated {
		t.Fatalf("first redeem status = %d, want 201. body=%s", first.Code, first.Body.String())
	}

	// Same loopback bucket-key — even from a different family — must
	// trip the limiter (the redemption itself would otherwise return
	// 409, so observing 429 specifically proves the limiter fired first).
	second := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		`{"invitationToken":"`+rawInvite+`","displayName":"Second Attempt"}`, "[::1]:4321", nil)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second redeem status from [::1] = %d, want 429 (loopback bucket shared with 127.0.0.1). body=%s", second.Code, second.Body.String())
	}
}

func TestAuthBootstrapRateLimitSharedAcrossLoopbackFamilies(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	first := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/bootstrap",
		`{"displayName":"Bootstrap Rate One"}`, "127.0.0.1:4321", nil)
	if first.Code != http.StatusCreated {
		t.Fatalf("first bootstrap status = %d, want 201. body=%s", first.Code, first.Body.String())
	}

	// Second bootstrap from [::1] must trip the limiter — if it did not,
	// the singleton guard would return 409, so observing 429 specifically
	// proves the bucket-key collapse worked.
	second := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/bootstrap",
		`{"displayName":"Bootstrap Rate Two"}`, "[::1]:4321", nil)
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second bootstrap status from [::1] = %d, want 429 (loopback bucket shared with 127.0.0.1). body=%s", second.Code, second.Body.String())
	}
}

// TestAuthRedeemInvitationProxyHeadersGiveSeparateBuckets covers the
// reverse-proxy regression flagged by the adversarial review: behind a
// trusted proxy the redeem rate limiter was hardcoded to
// trustProxyHeaders=false, so every real client collapsed onto the
// proxy's RemoteAddr and the 5s cooldown effectively throttled the
// entire deployment to 1 redemption per cooldown window.
//
// Construct an Echo with cfg.TrustProxyHeaders=true and a trusted CIDR
// covering the test request's RemoteAddr. Two redemption requests
// carrying different X-Forwarded-For values must each bucket
// independently — observing the second request as a non-429 status
// (here 201 because each call uses a fresh invitation) proves the
// limiter routed through the handler's proxy configuration.
func TestAuthRedeemInvitationProxyHeadersGiveSeparateBuckets(t *testing.T) {
	t.Parallel()

	proxyCIDR := netip.MustParsePrefix("192.0.2.0/24")
	cfg := &config.Config{
		DBPath:            filepath.Join(t.TempDir(), "redeem-proxy.db"),
		DataDir:           t.TempDir(),
		TrustProxyHeaders: true,
		TrustedProxyCIDRs: []netip.Prefix{proxyCIDR},
	}
	e, database := setupTestServerWithConfig(t, cfg)
	adminToken := bootstrapAdminSessionToken(t, e, "Redeem Proxy Admin")

	rawInviteA, _ := createInvitationAsAdmin(t, e, database, adminToken,
		`{"label":"Proxy Invite A","libraryScope":"library:proxy-a","role":"reader"}`)
	rawInviteB, _ := createInvitationAsAdmin(t, e, database, adminToken,
		`{"label":"Proxy Invite B","libraryScope":"library:proxy-b","role":"reader"}`)

	// Both requests arrive from the same proxy RemoteAddr (within the
	// trusted CIDR) but advertise distinct real-client IPs via
	// X-Forwarded-For. Each must take its own bucket — i.e. the second
	// request must NOT 429.
	proxyRemoteAddr := "192.0.2.10:54321"
	first := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		`{"invitationToken":"`+rawInviteA+`","displayName":"Proxy User A"}`, proxyRemoteAddr, map[string]string{
			"X-Forwarded-For": "198.51.100.41",
		})
	if first.Code != http.StatusCreated {
		t.Fatalf("first proxy redeem status = %d, want 201. body=%s", first.Code, first.Body.String())
	}
	second := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		`{"invitationToken":"`+rawInviteB+`","displayName":"Proxy User B"}`, proxyRemoteAddr, map[string]string{
			"X-Forwarded-For": "198.51.100.42",
		})
	if second.Code == http.StatusTooManyRequests {
		t.Fatalf("second proxy redeem status = 429, want non-429 (distinct X-Forwarded-For values must bucket independently). body=%s", second.Body.String())
	}
	if second.Code != http.StatusCreated {
		t.Fatalf("second proxy redeem status = %d, want 201. body=%s", second.Code, second.Body.String())
	}
}

// TestAuthBootstrapValidationFailureRefundsLimiter exercises Fix 4:
// the bootstrap limiter must refund its bucket entry on validation
// failures so a legitimate operator who fat-fingers their first attempt
// is not throttled on the retry.
//
// Pre-fix: rate-limit check fires before bind/validation, so an
// invalid-JSON 400 left the limiter armed and a corrected retry inside
// the 2s cooldown returned 429.
// Post-fix: the bucket is refunded on bind/validation failure, so the
// corrected retry from the same RemoteAddr produces the success path
// instead of being throttled.
func TestAuthBootstrapValidationFailureRefundsLimiter(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	remoteAddr := "198.51.100.50:54321"

	bad := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/bootstrap", `{not-json`, remoteAddr, nil)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("malformed bootstrap status = %d, want 400. body=%s", bad.Code, bad.Body.String())
	}

	good := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/auth/bootstrap",
		`{"displayName":"Refund Bootstrap"}`, remoteAddr, nil)
	if good.Code == http.StatusTooManyRequests {
		t.Fatalf("corrected bootstrap status = 429, want 201 (limiter must refund on validation failure). body=%s", good.Body.String())
	}
	if good.Code != http.StatusCreated {
		t.Fatalf("corrected bootstrap status = %d, want 201. body=%s", good.Code, good.Body.String())
	}
}

func TestAuthRedeemInvitationIsPublicRoute(t *testing.T) {
	t.Parallel()

	// Route requires NO Authorization header — confirm a redeem POST
	// without any bearer reaches the handler (we expect 401 from the
	// unknown token, not the middleware's 401). The signal here is that
	// the redeem 401 carries the canonical "unauthorized" message AND
	// the body is JSON-decodable (which happens after the handler
	// processes the request, not from the middleware short-circuit).
	e, _ := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(t.TempDir(), "redeem-public.db"),
		DataDir: t.TempDir(),
	})

	rec := doRequestRaw(t, e, http.MethodPost, "/api/auth/invitations/redeem",
		`{"invitationToken":"raw-unknown-public-redeem-token"}`, uniqueNonLoopbackRemoteAddrForTest(t), nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("public redeem unknown token status = %d, want 401. body=%s", rec.Code, rec.Body.String())
	}

	// Crucially: malformed JSON without a bearer must still produce 400
	// (it had to reach the handler's body-parse) rather than 401 from
	// the middleware. This proves the route was public. The redeem
	// limiter rejects same-bucket repeat requests within the cooldown,
	// so use a fresh client identifier so we observe the handler's 400
	// rather than the limiter's 429.
	bad := doRequestRaw(t, e, http.MethodPost, "/api/auth/invitations/redeem", `{not-json`, uniqueNonLoopbackRemoteAddrForTest(t), nil)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("public redeem malformed body status = %d, want 400 (route must be public). body=%s", bad.Code, bad.Body.String())
	}
}

// uniqueNonLoopbackRemoteAddrForTest returns a unique-per-call non-loopback
// IPv4 RemoteAddr drawn from TEST-NET-3 (203.0.113.0/24, RFC 5737). The
// rate limiter bucket-key collapses every loopback alias to "loopback",
// so loopback addresses cannot be used to defeat the limiter — but
// public IPv4 addresses each bucket independently, so distinct
// addresses break cross-test interference inside a single sub-test
// pair. The address counter is process-global; that's fine because
// each Echo instance has its own limiter.
//
// Despite the historical (incorrect) name, the returned address is
// explicitly NOT a loopback IP — it is documentation-only TEST-NET-3
// space chosen so each call observes an independent limiter bucket.
var redeemRemoteAddrCounter uint64

func uniqueNonLoopbackRemoteAddrForTest(t *testing.T) string {
	t.Helper()
	n := atomic.AddUint64(&redeemRemoteAddrCounter, 1)
	// 203.0.113.0/24 is documentation-only space (RFC 5737); safe for
	// tests that never make a real outbound connection.
	return fmt.Sprintf("203.0.113.%d:%d", (n%250)+1, 30000+(n%1000))
}

// expireInvitationDirectly cheats the invitation's expires_at via SQL so
// the redemption path observes a stale invite. This bypasses the create
// endpoint's "must be in the future" guard.
func expireInvitationDirectly(t *testing.T, database *db.DB, rawInvite string) {
	t.Helper()
	tokenHash, err := models.HashInvitationToken(rawInvite)
	if err != nil {
		t.Fatalf("HashInvitationToken: %v", err)
	}
	expired := models.FromUnixMilli(1)
	q := database.Dialect().RewritePlaceholders(`UPDATE invitations SET expires_at = ?, updated_at = ? WHERE token_hash = ?`)
	if _, err := database.Writer().ExecContext(context.Background(), q, expired, expired, tokenHash); err != nil {
		t.Fatalf("expiring invitation directly: %v", err)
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

func createLibraryAdminSessionToken(t *testing.T, database *db.DB, libraryID int64) string {
	t.Helper()

	ctx := context.Background()
	user := &models.User{
		DisplayName: "Invitation Library Admin",
		Status:      models.UserStatusActive,
	}
	if _, err := db.NewUserRepository(database).Create(ctx, user); err != nil {
		t.Fatalf("creating library admin user: %v", err)
	}

	rawToken := fmt.Sprintf("library-admin-invitation-session-token-%d-%d", user.ID, libraryID)
	tokenHash, err := models.HashSessionToken(rawToken)
	if err != nil {
		t.Fatalf("HashSessionToken(library admin) returned error: %v", err)
	}
	if _, err := db.NewSessionRepository(database).Create(ctx, &models.Session{
		TokenHash: tokenHash,
		UserID:    user.ID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating library admin session: %v", err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryID,
		UserID:    user.ID,
		Role:      models.InvitationRoleLibraryAdmin,
	}); err != nil {
		t.Fatalf("granting library admin membership: %v", err)
	}
	return rawToken
}

func mustParseLibraryScopeIDForTest(t *testing.T, scope string) int64 {
	t.Helper()
	id, err := models.ParseLibraryScopeID(scope)
	if err != nil {
		t.Fatalf("ParseLibraryScopeID(%q) returned error: %v", scope, err)
	}
	return id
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
	return setupTestServerWithoutDefaultAuthWithBus(t, cfg, nil)
}

func setupTestServerWithoutDefaultAuthWithBus(t *testing.T, cfg *config.Config, bus *eventbus.Bus) (*echo.Echo, *db.DB) {
	t.Helper()
	database := openAPITestDB(t, cfg.DBPath)

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	svcs := api.RegisterRoutes(e, database, cfg, nil, nil, bus, nil)
	t.Cleanup(svcs.StopBackground)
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

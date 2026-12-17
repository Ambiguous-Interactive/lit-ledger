package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/settings"
	"github.com/labstack/echo/v5"
)

// resetTestKey is the registered Setting the reset tests rely on. It is
// created once per test, registered under a unique key so parallel
// tests do not collide on the package-global registry, and its entry
// in the registry is left in place because the registry has no
// Unregister surface.
//
// Why a unique key: settings.Register panics on duplicate key, and the
// registry is a package-global. Tests that share the same key would
// step on one another even when they are not parallel.
var resetTestKeyCounter int64

// newResetTestSetting registers a fresh test setting and returns its
// key. The key is unique per call.
func newResetTestSetting(t *testing.T, group string, kind settings.Kind, def any, sensitivity settings.Sensitivity, resetable bool, testOnly bool) string {
	t.Helper()
	counter := atomic.AddInt64(&resetTestKeyCounter, 1)
	key := strings.ToLower(t.Name())
	// t.Name may include slashes (subtest) and spaces; collapse to a
	// stable, registry-legal token.
	key = strings.NewReplacer("/", "_", " ", "_", "(", "_", ")", "_", "=", "_", ",", "_").Replace(key)
	if !strings.HasPrefix(key, "test_reset_") {
		key = "test_reset_" + key
	}
	// Append a per-call counter so the test can register multiple
	// settings without colliding.
	key = key + "_" + strconv.FormatInt(counter, 10)
	settings.Register(settings.Setting{
		Key:         key,
		Kind:        kind,
		Group:       group,
		Label:       key,
		Description: "test setting registered by config_reset_test.go",
		Default:     def,
		Surfaced:    true,
		Resetable:   resetable,
		Sensitivity: sensitivity,
		TestOnly:    testOnly,
	})
	return key
}

// resetTestFixture is a thin wrapper over a real ConfigService that
// gives the reset handler tests a working repository AND direct DB
// access for assertions. Each test gets its own DB so the parallel
// settings registrations do not race.
type resetTestFixture struct {
	echo    *echo.Echo
	handler *ConfigHandler
	repo    *db.ConfigRepository
}

func newResetTestFixture(t *testing.T) *resetTestFixture {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "reset.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	repo := db.NewConfigRepository(database)
	svc := services.NewConfigService(repo)
	handler := NewConfigHandler(svc)

	e := echo.New()
	e.HTTPErrorHandler = ErrorHandler
	e.GET("/api/config", handler.List)
	e.GET("/api/config/:key", handler.Get)
	e.PUT("/api/config/:key", handler.Set)
	e.POST("/api/config/reset", handler.ResetAll)
	e.POST("/api/config/:key/reset", handler.ResetKey)

	return &resetTestFixture{echo: e, handler: handler, repo: repo}
}

func (f *resetTestFixture) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return f.doRemote(t, method, path, body, "")
}

// doRemote dispatches a request through the test echo instance with an
// explicit RemoteAddr override. An empty remoteAddr falls back to
// httptest.NewRequest's default ("192.0.2.1:1234") so existing call
// sites that go through (*resetTestFixture).do retain their original
// bucket-key identity.
func (f *resetTestFixture) doRemote(t *testing.T, method, path, body, remoteAddr string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	if method == http.MethodPost || method == http.MethodPut {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	rec := httptest.NewRecorder()
	f.echo.ServeHTTP(rec, req)
	return rec
}

// resetResponseShape mirrors the wire payload's data envelope.
type resetResponseShape struct {
	Data resetResponse `json:"data"`
}

func TestConfigResetAll_NoKeysResetsEveryResetable(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	publicKey := newResetTestSetting(t, "Test", settings.KindString, "default-public", settings.SensPublic, true, false)
	credentialKey := newResetTestSetting(t, "Test", settings.KindString, "default-redact", settings.SensRedactInList, true, false)
	secretKey := newResetTestSetting(t, "Test", settings.KindString, "default-secret", settings.SensSecret, true, false)

	// Pre-populate the keys with non-default values.
	if err := f.repo.Set(context.Background(), publicKey, "user-set-public"); err != nil {
		t.Fatalf("Set publicKey: %v", err)
	}
	if err := f.repo.Set(context.Background(), credentialKey, "user-api-key"); err != nil {
		t.Fatalf("Set credentialKey: %v", err)
	}
	if err := f.repo.Set(context.Background(), secretKey, "user-set-secret"); err != nil {
		t.Fatalf("Set secretKey: %v", err)
	}

	rec := f.do(t, http.MethodPost, "/api/config/reset", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp resetResponseShape
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}

	// Public key MUST be reset; credential and secret keys MUST NOT
	// (default behavior preserves any Sensitivity >= SensRedactInList
	// — both API-key-shaped values and SensSecret values are treated
	// as credentials that the user must explicitly opt to wipe).
	if v, ok := resp.Data.Reset[publicKey]; !ok || v != "default-public" {
		t.Fatalf("public reset value = %q (present=%v), want %q", v, ok, "default-public")
	}
	if _, present := resp.Data.Reset[credentialKey]; present {
		t.Fatalf("SensRedactInList credential key %q was reset without IncludeSecrets=true; API keys must persist by default", credentialKey)
	}
	if _, present := resp.Data.Reset[secretKey]; present {
		t.Fatalf("secret key %q was reset without IncludeSecrets=true", secretKey)
	}

	// Verify the repository state matches.
	got, err := f.repo.Get(context.Background(), publicKey)
	if err != nil {
		t.Fatalf("repo.Get(publicKey): %v", err)
	}
	if got.Value != "default-public" {
		t.Fatalf("publicKey value after reset = %q, want %q", got.Value, "default-public")
	}
	gotCredential, err := f.repo.Get(context.Background(), credentialKey)
	if err != nil {
		t.Fatalf("repo.Get(credentialKey): %v", err)
	}
	if gotCredential.Value != "user-api-key" {
		t.Fatalf("credentialKey preserved value = %q, want %q (untouched)", gotCredential.Value, "user-api-key")
	}
	gotSecret, err := f.repo.Get(context.Background(), secretKey)
	if err != nil {
		t.Fatalf("repo.Get(secretKey): %v", err)
	}
	if gotSecret.Value != "user-set-secret" {
		t.Fatalf("secretKey preserved value = %q, want %q (untouched)", gotSecret.Value, "user-set-secret")
	}
}

func TestConfigResetAll_IncludeSecretsTrueResetsSecretKey(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	secretKey := newResetTestSetting(t, "Test", settings.KindString, "default-secret", settings.SensSecret, true, false)

	if err := f.repo.Set(context.Background(), secretKey, "user-set-secret"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodPost, "/api/config/reset", `{"includeSecrets":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp resetResponseShape
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if v, ok := resp.Data.Reset[secretKey]; !ok || v != "default-secret" {
		t.Fatalf("secret reset value = %q (present=%v), want %q", v, ok, "default-secret")
	}

	got, err := f.repo.Get(context.Background(), secretKey)
	if err != nil {
		t.Fatalf("repo.Get: %v", err)
	}
	if got.Value != "default-secret" {
		t.Fatalf("secretKey value after include-secrets reset = %q, want %q", got.Value, "default-secret")
	}
}

// TestConfigResetAll_IncludeSecretsTrueResetsCredentialKey locks in the
// SensRedactInList side of the credential gate. With the user-aligned
// "credentials persist by default" rule (Fix 4), API-key-shaped settings
// (Sensitivity == SensRedactInList) follow the same opt-in path as
// SensSecret — passing includeSecrets=true MUST reset both classes.
func TestConfigResetAll_IncludeSecretsTrueResetsCredentialKey(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	credentialKey := newResetTestSetting(t, "Test", settings.KindString, "default-redact", settings.SensRedactInList, true, false)

	if err := f.repo.Set(context.Background(), credentialKey, "user-api-key"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodPost, "/api/config/reset", `{"includeSecrets":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp resetResponseShape
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if v, ok := resp.Data.Reset[credentialKey]; !ok || v != "default-redact" {
		t.Fatalf("credential reset value = %q (present=%v), want %q", v, ok, "default-redact")
	}

	got, err := f.repo.Get(context.Background(), credentialKey)
	if err != nil {
		t.Fatalf("repo.Get: %v", err)
	}
	if got.Value != "default-redact" {
		t.Fatalf("credentialKey value after include-secrets reset = %q, want %q", got.Value, "default-redact")
	}
}

func TestConfigResetAll_ExplicitKeysScopesOperation(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	keyA := newResetTestSetting(t, "Test", settings.KindString, "default-a", settings.SensPublic, true, false)
	keyB := newResetTestSetting(t, "Test", settings.KindString, "default-b", settings.SensPublic, true, false)

	if err := f.repo.Set(context.Background(), keyA, "user-a"); err != nil {
		t.Fatalf("Set keyA: %v", err)
	}
	if err := f.repo.Set(context.Background(), keyB, "user-b"); err != nil {
		t.Fatalf("Set keyB: %v", err)
	}

	body := `{"keys":["` + keyA + `"]}`
	rec := f.do(t, http.MethodPost, "/api/config/reset", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp resetResponseShape
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if _, present := resp.Data.Reset[keyB]; present {
		t.Errorf("keyB was reset despite not being in explicit keys list")
	}
	if v, ok := resp.Data.Reset[keyA]; !ok || v != "default-a" {
		t.Errorf("keyA reset value = %q (present=%v), want %q", v, ok, "default-a")
	}

	gotB, err := f.repo.Get(context.Background(), keyB)
	if err != nil {
		t.Fatalf("repo.Get(keyB): %v", err)
	}
	if gotB.Value != "user-b" {
		t.Errorf("keyB preserved value = %q, want %q (untouched)", gotB.Value, "user-b")
	}
}

func TestConfigResetAll_UnknownKeyReturns400(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	rec := f.do(t, http.MethodPost, "/api/config/reset", `{"keys":["definitely-not-registered-anywhere"]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}
}

func TestConfigResetAll_NonResetableKeyReturns400(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	frozenKey := newResetTestSetting(t, "Test", settings.KindString, "default", settings.SensPublic, false, false)

	body := `{"keys":["` + frozenKey + `"]}`
	rec := f.do(t, http.MethodPost, "/api/config/reset", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}
}

func TestConfigResetAll_TestOnlyKeyReturns400(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	testOnlyKey := newResetTestSetting(t, "Test", settings.KindString, "default", settings.SensPublic, true, true)

	body := `{"keys":["` + testOnlyKey + `"]}`
	rec := f.do(t, http.MethodPost, "/api/config/reset", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}
}

func TestConfigResetKey_UnknownKeyReturns404(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	rec := f.do(t, http.MethodPost, "/api/config/this-key-is-not-registered/reset", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
}

func TestConfigResetKey_NonResetableKeyReturns400(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "default", settings.SensPublic, false, false)

	rec := f.do(t, http.MethodPost, "/api/config/"+key+"/reset", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}
}

func TestConfigResetKey_SuccessReturnsDefault(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "canonical-default", settings.SensPublic, true, false)

	if err := f.repo.Set(context.Background(), key, "user-value"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodPost, "/api/config/"+key+"/reset", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp resetResponseShape
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if v, ok := resp.Data.Reset[key]; !ok || v != "canonical-default" {
		t.Errorf("reset value = %q (present=%v), want %q", v, ok, "canonical-default")
	}

	got, err := f.repo.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("repo.Get: %v", err)
	}
	if got.Value != "canonical-default" {
		t.Errorf("repo value = %q, want %q", got.Value, "canonical-default")
	}
}

// TestConfigResetKey_CredentialWithoutOptInReturns400 covers BOTH ends
// of the credential gate (Sensitivity >= SensRedactInList). Each
// subtest seeds a fresh registry entry and asserts the per-key reset
// endpoint refuses without ?includeSecrets=true. The error message MUST
// use the new "credential" wording so the wire-level surface matches
// the user-facing checkbox label ("Also wipe credentials").
func TestConfigResetKey_CredentialWithoutOptInReturns400(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		sensitivity settings.Sensitivity
	}{
		{name: "SensRedactInList", sensitivity: settings.SensRedactInList},
		{name: "SensSecret", sensitivity: settings.SensSecret},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newResetTestFixture(t)
			key := newResetTestSetting(t, "Test", settings.KindString, "default", tc.sensitivity, true, false)

			rec := f.do(t, http.MethodPost, "/api/config/"+key+"/reset", "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400. body=%s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "credential") {
				t.Fatalf("body does not mention 'credential' (got %q); the wire error must match the UI 'wipe credentials' opt-in copy", rec.Body.String())
			}
		})
	}
}

// TestConfigResetKey_SecretWithIncludeSecretsTrueResets keeps the
// historical SensSecret coverage; pair with the credential-class test
// below for SensRedactInList.
func TestConfigResetKey_SecretWithIncludeSecretsTrueResets(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "secret-default", settings.SensSecret, true, false)

	if err := f.repo.Set(context.Background(), key, "user-secret"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodPost, "/api/config/"+key+"/reset?includeSecrets=true", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
}

// TestConfigResetKey_CredentialWithIncludeSecretsTrueResets verifies
// the opt-in path works for SensRedactInList settings (the API-key
// class). With ?includeSecrets=true the per-key endpoint MUST reset
// the credential just like it would a SensSecret value.
func TestConfigResetKey_CredentialWithIncludeSecretsTrueResets(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "credential-default", settings.SensRedactInList, true, false)

	if err := f.repo.Set(context.Background(), key, "user-credential"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodPost, "/api/config/"+key+"/reset?includeSecrets=true", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	got, err := f.repo.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("repo.Get: %v", err)
	}
	if got.Value != "credential-default" {
		t.Fatalf("credential value after opt-in reset = %q, want %q", got.Value, "credential-default")
	}
}

// TestConfigResetKey_WireFormatIsQueryParamOnly locks the wire shape
// for the per-key reset endpoint to `?includeSecrets=true` (S2). A
// JSON body containing `{"includeSecrets": true}` MUST NOT satisfy the
// credential gate because the handler reads only `c.QueryParam`. This
// is the regression fence against the original silent-400 bug where
// the frontend sent a body and the handler ignored it. Pair this test
// with the matching Vitest in `web/src/lib/__tests__/api.test.ts` so
// the contract is asserted on both sides.
func TestConfigResetKey_WireFormatIsQueryParamOnly(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "credential-default", settings.SensRedactInList, true, false)

	if err := f.repo.Set(context.Background(), key, "user-credential"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	// 1) Body-only opt-in MUST be ignored. The credential gate trips
	// because the query param is absent, returning 400.
	rec := f.do(t, http.MethodPost, "/api/config/"+key+"/reset", `{"includeSecrets":true}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("body-only includeSecrets status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "credential") {
		t.Fatalf("400 body does not mention 'credential' (got %q)", rec.Body.String())
	}

	// 2) Repository value MUST be untouched (no silent reset).
	got, err := f.repo.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("repo.Get: %v", err)
	}
	if got.Value != "user-credential" {
		t.Fatalf("credential value after body-only request = %q, want %q (untouched)", got.Value, "user-credential")
	}

	// 3) Query-param opt-in MUST succeed and reset the value. The
	// rate limiter shares state across the two POSTs in this test; the
	// 10-second cooldown is real behavior, so we reset the limiter's
	// table for THIS identifier rather than waiting it out (the
	// per-handler limiter is exposed for exactly this kind of test
	// orchestration — see `TestConfigResetRateLimit_*` for prior art).
	limiter := f.handler.rateLimiter()
	limiter.mu.Lock()
	delete(limiter.hits, "192.0.2.1")
	limiter.mu.Unlock()

	rec = f.do(t, http.MethodPost, "/api/config/"+key+"/reset?includeSecrets=true", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("query-param status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	got, err = f.repo.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("repo.Get: %v", err)
	}
	if got.Value != "credential-default" {
		t.Fatalf("credential value after query-param reset = %q, want %q", got.Value, "credential-default")
	}
}

// TestConfigResetAll_ExplicitCredentialWithoutOptInReturns400 covers
// the explicit-Keys path (the same gate as ResetKey). A SensRedactInList
// key in the explicit list MUST be refused unless includeSecrets=true.
//
// Note: the credential is registered with a real Default so the
// registry accepts it (Resetable=true requires either Required=true or
// a Default). The credential gate fires regardless because Defaults(false)
// now omits any Sensitivity >= SensRedactInList key, so `present` is
// false in the explicit-keys branch and the sensitivity check trips.
func TestConfigResetAll_ExplicitCredentialWithoutOptInReturns400(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "default-redact", settings.SensRedactInList, true, false)

	body := `{"keys":["` + key + `"]}`
	rec := f.do(t, http.MethodPost, "/api/config/reset", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "credential") {
		t.Fatalf("body does not mention 'credential' (got %q)", rec.Body.String())
	}
}

func TestConfigResetRateLimit_429AfterFirstHit(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	// Force the rate-limiter into the "already-tripped" state by
	// pre-recording a hit for the test request's identifier. The
	// httptest.NewRequest default RemoteAddr is "192.0.2.1:1234".
	limiter := f.handler.rateLimiter()
	limiter.hits["192.0.2.1"] = time.Now()

	rec := f.do(t, http.MethodPost, "/api/config/reset", `{}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429. body=%s", rec.Code, rec.Body.String())
	}
}

func TestConfigResetRateLimit_AllowsAfterCooldownExpires(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	limiter := f.handler.rateLimiter()
	// Pre-seed with an old timestamp; cooldown should have elapsed.
	limiter.hits["192.0.2.1"] = time.Now().Add(-1 * time.Hour)

	rec := f.do(t, http.MethodPost, "/api/config/reset", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
}

// TestConfigResetRateLimitSharedAcrossLoopbackFamilies locks in the
// canonical bucket-key behavior for the reset endpoint: a caller that
// already tripped the limiter from 127.0.0.1 cannot circumvent the
// cooldown by switching to ::1 (and vice versa). Both addresses share
// the literal "loopback" bucket via rateLimitBucketKey.
func TestConfigResetRateLimitSharedAcrossLoopbackFamilies(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		firstAddr   string
		secondAddr  string
		sharedBuck  string
		decoyAddrV4 string
	}{
		{
			name:        "ipv4 loopback then ipv6 loopback",
			firstAddr:   "127.0.0.1:1234",
			secondAddr:  "[::1]:5678",
			sharedBuck:  "loopback",
			decoyAddrV4: "127.0.0.5:9999",
		},
		{
			name:        "ipv6 loopback then ipv4 loopback",
			firstAddr:   "[::1]:1234",
			secondAddr:  "127.0.0.1:5678",
			sharedBuck:  "loopback",
			decoyAddrV4: "127.0.0.99:9999",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newResetTestFixture(t)

			first := f.doRemote(t, http.MethodPost, "/api/config/reset", `{}`, tc.firstAddr)
			if first.Code != http.StatusOK {
				t.Fatalf("first status = %d, want 200. body=%s", first.Code, first.Body.String())
			}

			second := f.doRemote(t, http.MethodPost, "/api/config/reset", `{}`, tc.secondAddr)
			if second.Code != http.StatusTooManyRequests {
				t.Fatalf("second status = %d, want 429 (loopback families MUST share a bucket). body=%s", second.Code, second.Body.String())
			}

			// Different 127/8 alias must also be rate-limited — every
			// loopback address collapses onto the same bucket key.
			third := f.doRemote(t, http.MethodPost, "/api/config/reset", `{}`, tc.decoyAddrV4)
			if third.Code != http.StatusTooManyRequests {
				t.Fatalf("decoy 127/8 status = %d, want 429 (entire 127/8 MUST share the loopback bucket). body=%s", third.Code, third.Body.String())
			}

			// Sanity check: the shared bucket is the literal "loopback".
			limiter := f.handler.rateLimiter()
			limiter.mu.Lock()
			_, present := limiter.hits[tc.sharedBuck]
			limiter.mu.Unlock()
			if !present {
				t.Fatalf("limiter.hits missing expected shared bucket key %q", tc.sharedBuck)
			}
		})
	}
}

func TestConfigList_RedactsSensRedactInList(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "", settings.SensRedactInList, true, false)
	if err := f.repo.Set(context.Background(), key, "real-value-do-not-leak"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodGet, "/api/config", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []models.AppConfig `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	found := false
	for _, row := range resp.Data {
		if row.Key == key {
			found = true
			if row.Value != "***" {
				t.Errorf("redact-in-list value = %q, want %q", row.Value, "***")
			}
			if strings.Contains(row.Value, "real-value-do-not-leak") {
				t.Errorf("redact-in-list value leaked real value: %q", row.Value)
			}
			break
		}
	}
	if !found {
		t.Errorf("redacted key %q absent from list", key)
	}
}

func TestConfigList_OmitsSensSecret(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "", settings.SensSecret, true, false)
	if err := f.repo.Set(context.Background(), key, "secret-must-never-leak"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodGet, "/api/config", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []models.AppConfig `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, row := range resp.Data {
		if row.Key == key {
			t.Errorf("secret key %q surfaced in /api/config list (value=%q)", key, row.Value)
		}
	}
}

func TestConfigList_OmitsTestOnly(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	key := newResetTestSetting(t, "Test", settings.KindString, "default", settings.SensPublic, true, true)
	if err := f.repo.Set(context.Background(), key, "value"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodGet, "/api/config", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []models.AppConfig `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, row := range resp.Data {
		if row.Key == key {
			t.Errorf("TestOnly key %q surfaced in /api/config list", key)
		}
	}
}

func TestConfigList_PassesThroughLegacyKey(t *testing.T) {
	t.Parallel()

	f := newResetTestFixture(t)
	// Use a key not registered in the settings registry.
	if err := f.repo.Set(context.Background(), "legacy_unregistered_key", "legacy-value"); err != nil {
		t.Fatalf("Set: %v", err)
	}

	rec := f.do(t, http.MethodGet, "/api/config", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []models.AppConfig `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	found := false
	for _, row := range resp.Data {
		if row.Key == "legacy_unregistered_key" {
			found = true
			if row.Value != "legacy-value" {
				t.Errorf("legacy value = %q, want %q (unchanged passthrough)", row.Value, "legacy-value")
			}
		}
	}
	if !found {
		t.Errorf("legacy key absent from /api/config list")
	}
}

// TestListAfterRedaction covers the pure filter directly so the matrix
// of registry states is exercised without spinning up a database.
func TestListAfterRedaction(t *testing.T) {
	t.Parallel()

	publicKey := newResetTestSetting(t, "Test", settings.KindString, "", settings.SensPublic, true, false)
	redactKey := newResetTestSetting(t, "Test", settings.KindString, "", settings.SensRedactInList, true, false)
	secretKey := newResetTestSetting(t, "Test", settings.KindString, "", settings.SensSecret, true, false)
	testOnlyKey := newResetTestSetting(t, "Test", settings.KindString, "", settings.SensPublic, true, true)

	in := []models.AppConfig{
		{Key: publicKey, Value: "public-value"},
		{Key: redactKey, Value: "redact-value"},
		{Key: secretKey, Value: "secret-value"},
		{Key: testOnlyKey, Value: "test-only-value"},
		{Key: "legacy", Value: "legacy-value"},
	}
	out := listAfterRedaction(in)

	keyValues := map[string]string{}
	for _, row := range out {
		keyValues[row.Key] = row.Value
	}

	if v, ok := keyValues[publicKey]; !ok || v != "public-value" {
		t.Errorf("public key passthrough: got %q (present=%v), want %q", v, ok, "public-value")
	}
	if v, ok := keyValues[redactKey]; !ok || v != "***" {
		t.Errorf("redact-in-list value = %q (present=%v), want %q", v, ok, "***")
	}
	if _, ok := keyValues[secretKey]; ok {
		t.Errorf("secret key surfaced (must be omitted)")
	}
	if _, ok := keyValues[testOnlyKey]; ok {
		t.Errorf("test-only key surfaced (must be omitted)")
	}
	if v, ok := keyValues["legacy"]; !ok || v != "legacy-value" {
		t.Errorf("legacy passthrough: got %q (present=%v), want %q", v, ok, "legacy-value")
	}
}

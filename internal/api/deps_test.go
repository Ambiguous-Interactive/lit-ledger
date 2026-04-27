package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/deps"
)

// newDepsTestEcho constructs an Echo instance with the deps endpoints
// wired against the given Registry. The HealthCache is fresh per
// fixture so cached results from other tests do not leak in.
func newDepsTestEcho(t *testing.T, reg *deps.Registry) *echo.Echo {
	t.Helper()
	cache := deps.NewHealthCache(0)
	handler := api.NewDepsHandler(reg, cache)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/deps", handler.List)
	e.GET("/api/deps/:id", handler.Get)
	return e
}

func TestDepsHandler_ListEmpty(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	e := newDepsTestEcho(t, reg)

	req := httptest.NewRequest(http.MethodGet, "/api/deps", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []api.DepStatus `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if len(resp.Data) != 0 {
		t.Errorf("data = %d entries, want 0", len(resp.Data))
	}
	if resp.Meta.Total != 0 {
		t.Errorf("meta.total = %d, want 0", resp.Meta.Total)
	}
}

func TestDepsHandler_ListWithHealthyManager(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:       "happy",
		Mode:     deps.ModeExternal,
		Healthy:  true,
		Endpoint: "http://happy.local",
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if len(resp.Data) != 1 {
		t.Fatalf("data = %d entries, want 1", len(resp.Data))
	}
	got := resp.Data[0]
	if got.ID != "happy" {
		t.Errorf("id = %q, want %q", got.ID, "happy")
	}
	if !got.Health.Healthy {
		t.Errorf("health.healthy = false, want true (reason=%q)", got.Health.Reason)
	}
	if got.Endpoint.URL != "http://happy.local" {
		t.Errorf("endpoint.url = %q, want %q", got.Endpoint.URL, "http://happy.local")
	}
	if !got.Endpoint.Ready {
		t.Errorf("endpoint.ready = false, want true")
	}
	if got.EnabledKey != "dep.happy.enabled" {
		t.Errorf("enabledKey = %q, want %q", got.EnabledKey, "dep.happy.enabled")
	}
	if got.Mode != string(deps.ModeExternal) {
		t.Errorf("mode = %q, want %q", got.Mode, deps.ModeExternal)
	}
}

func TestDepsHandler_ListWithUnhealthyManager(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:       "sad",
		Mode:     deps.ModeAuto,
		Healthy:  false,
		Endpoint: "http://sad.local",
		Reason:   "supervisor unreachable",
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}
	e := newDepsTestEcho(t, reg)

	req := httptest.NewRequest(http.MethodGet, "/api/deps", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data) != 1 {
		t.Fatalf("data = %d entries, want 1", len(resp.Data))
	}
	if resp.Data[0].Health.Healthy {
		t.Errorf("health.healthy = true, want false")
	}
	if resp.Data[0].Health.Reason != "supervisor unreachable" {
		t.Errorf("health.reason = %q, want %q", resp.Data[0].Health.Reason, "supervisor unreachable")
	}
}

func TestDepsHandler_ListIncludesDisabled(t *testing.T) {
	t.Parallel()

	// All() returns every registered manager regardless of enable
	// state; the contract is that /api/deps surfaces them all so the
	// frontend can render a disabled card. The system-status payload
	// is the surface that filters to enabled-only.
	reg := deps.NewRegistry(deps.WithEnabledFunc(func(depID string) bool {
		return depID != "off"
	}))
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "on",
		Healthy: true,
	})); err != nil {
		t.Fatalf("Register on: %v", err)
	}
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "off",
		Healthy: true,
	})); err != nil {
		t.Fatalf("Register off: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Data) != 2 {
		t.Errorf("data = %d entries, want 2 (disabled deps must still appear)", len(resp.Data))
	}
}

func TestDepsHandler_GetSingleDep(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:       "found",
		Healthy:  true,
		Endpoint: "http://found.local",
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}
	e := newDepsTestEcho(t, reg)

	req := httptest.NewRequest(http.MethodGet, "/api/deps/found", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Data.ID != "found" {
		t.Errorf("id = %q, want %q", resp.Data.ID, "found")
	}
}

func TestDepsHandler_GetUnknownReturns404(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/never-registered", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
}

func TestDepsHandler_NilDependenciesPanic(t *testing.T) {
	t.Parallel()

	t.Run("nil registry", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic for nil registry")
			}
		}()
		_ = api.NewDepsHandler(nil, deps.NewHealthCache(0))
	})
	t.Run("nil cache", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic for nil cache")
			}
		}()
		_ = api.NewDepsHandler(deps.NewRegistry(), nil)
	})
}

// TestSystemStatusHandler_WithDeps covers the per-dep summary in the
// /api/system/status payload — exercising the Phase 6 plumbing that
// joins the existing Calibre/EbookSync availability with the deps
// banner data.
func TestSystemStatusHandler_WithDeps(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "ok",
		Mode:    deps.ModeExternal,
		Healthy: true,
	})); err != nil {
		t.Fatalf("Register ok: %v", err)
	}
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "fail",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  "container down",
	})); err != nil {
		t.Fatalf("Register fail: %v", err)
	}

	calibre := stubCalibreLister{}
	ebook := stubEbookSyncLister{}
	cache := deps.NewHealthCache(time.Hour)
	handler := api.NewSystemStatusHandler(calibre, ebook).WithDeps(reg, cache)

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/system/status", handler.GetStatus)

	req := httptest.NewRequest(http.MethodGet, "/api/system/status", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.SystemStatusPayload `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(resp.Data.Deps) != 2 {
		t.Fatalf("deps = %d entries, want 2", len(resp.Data.Deps))
	}
	byID := map[string]api.DepStatusSummary{}
	for _, d := range resp.Data.Deps {
		byID[d.ID] = d
	}
	if !byID["ok"].Healthy {
		t.Errorf("ok dep healthy = false, want true")
	}
	if byID["fail"].Healthy {
		t.Errorf("fail dep healthy = true, want false")
	}
	if byID["fail"].Reason != "container down" {
		t.Errorf("fail dep reason = %q, want %q", byID["fail"].Reason, "container down")
	}
	if resp.Data.Healthy {
		t.Errorf("roll-up healthy = true; want false because fail dep is unhealthy")
	}

	// Reasons should name the offending dep.
	foundFailReason := false
	for _, r := range resp.Data.Reasons {
		if r == "fail: container down" {
			foundFailReason = true
		}
	}
	if !foundFailReason {
		t.Errorf("reasons = %v, want to contain %q", resp.Data.Reasons, "fail: container down")
	}
}

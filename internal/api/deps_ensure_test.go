package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/labstack/echo/v5"
)

// fakeTriggerer implements api.EnsureTriggerer for the Ensure / Restart
// route tests. The struct records every TriggerEnsure call so the
// assertions can inspect call counts, the depID seen, and the
// programmable phase / error pair.
type fakeTriggerer struct {
	calls  atomic.Int32
	lastID atomic.Value // string
	phase  deps.Phase
	err    error
}

func (f *fakeTriggerer) TriggerEnsure(_ context.Context, depID string) (deps.Phase, error) {
	f.calls.Add(1)
	f.lastID.Store(depID)
	return f.phase, f.err
}

func newEnsureTestEcho(t *testing.T, reg *deps.Registry, trig api.EnsureTriggerer) *echo.Echo {
	t.Helper()
	cache := deps.NewHealthCache(0)
	handler := api.NewDepsHandler(reg, cache).WithReconciler(trig)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/deps/:id", handler.Get)
	e.POST("/api/deps/:id/ensure", handler.Ensure)
	e.POST("/api/deps/:id/restart", handler.Restart)
	return e
}

type panickingStopManager struct {
	deps.Manager
}

func (p panickingStopManager) Stop(context.Context) error {
	panic("stop boom")
}

// TestDepsHandler_EnsureRoute_TriggersReconciler verifies the happy
// path: a registered enabled dep returns 200 with the terminal phase
// the triggerer reported.
func TestDepsHandler_EnsureRoute_TriggersReconciler(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "ok",
		Mode:    deps.ModeAuto,
		Healthy: false,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}
	trig := &fakeTriggerer{phase: deps.PhaseStarting}
	e := newEnsureTestEcho(t, reg, trig)

	req := httptest.NewRequest(http.MethodPost, "/api/deps/ok/ensure", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if got := trig.calls.Load(); got != 1 {
		t.Errorf("TriggerEnsure calls = %d, want 1", got)
	}
	if got, _ := trig.lastID.Load().(string); got != "ok" {
		t.Errorf("TriggerEnsure depID = %q, want %q", got, "ok")
	}
	var envelope api.ItemResponse[api.EnsureResponse]
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	resp := envelope.Data
	if resp.Phase != string(deps.PhaseStarting) {
		t.Errorf("phase = %q, want %q", resp.Phase, deps.PhaseStarting)
	}
}

// TestDepsHandler_EnsureRoute_404OnUnknownDep pins the not-registered
// branch: 404 before the handler reaches the triggerer.
func TestDepsHandler_EnsureRoute_404OnUnknownDep(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	trig := &fakeTriggerer{phase: deps.PhaseStarting}
	e := newEnsureTestEcho(t, reg, trig)

	req := httptest.NewRequest(http.MethodPost, "/api/deps/missing/ensure", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	if got := trig.calls.Load(); got != 0 {
		t.Errorf("TriggerEnsure called %d time(s); must NOT be invoked for an unknown dep", got)
	}
}

// TestDepsHandler_EnsureRoute_409WhenDisabled pins the disabled-dep
// branch: 409 with phase=disabled.
func TestDepsHandler_EnsureRoute_409WhenDisabled(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry(deps.WithEnabledFunc(func(depID string) bool {
		return depID != "off"
	}))
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "off",
		Mode:    deps.ModeAuto,
		Healthy: true,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}
	trig := &fakeTriggerer{phase: deps.PhaseStarting}
	e := newEnsureTestEcho(t, reg, trig)

	req := httptest.NewRequest(http.MethodPost, "/api/deps/off/ensure", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409. body=%s", rec.Code, rec.Body.String())
	}
	if got := trig.calls.Load(); got != 0 {
		t.Errorf("TriggerEnsure called %d time(s); must NOT be invoked for a disabled dep", got)
	}
	var envelope api.ItemResponse[api.EnsureResponse]
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	resp := envelope.Data
	if resp.Phase != string(deps.PhaseDisabled) {
		t.Errorf("phase = %q, want %q", resp.Phase, deps.PhaseDisabled)
	}
}

// TestDepsHandler_EnsureRoute_502OnTriggerError pins the supervisor RPC
// failure branch: TriggerEnsure returns an error, the handler returns
// 502 with phase=failed.
func TestDepsHandler_EnsureRoute_502OnTriggerError(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "boom",
		Mode:    deps.ModeAuto,
		Healthy: false,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}
	trig := &fakeTriggerer{phase: deps.PhaseFailed, err: errors.New("supervisor RPC dial: refused")}
	e := newEnsureTestEcho(t, reg, trig)

	req := httptest.NewRequest(http.MethodPost, "/api/deps/boom/ensure", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502. body=%s", rec.Code, rec.Body.String())
	}
	var envelope api.ItemResponse[api.EnsureResponse]
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	resp := envelope.Data
	if resp.Phase != string(deps.PhaseFailed) {
		t.Errorf("phase = %q, want %q", resp.Phase, deps.PhaseFailed)
	}
	if resp.Reason == "" {
		t.Errorf("reason is empty; want the error message echoed")
	}
}

// TestDepsHandler_RestartRoute_StopsAndTriggersEnsure pins the Restart
// flow: the handler invokes Manager.Stop and then TriggerEnsure. We
// assert TriggerEnsure was called and the response phase came from the
// triggerer.
func TestDepsHandler_RestartRoute_StopsAndTriggersEnsure(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "restartme",
		Mode:    deps.ModeAuto,
		Healthy: false,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}
	trig := &fakeTriggerer{phase: deps.PhaseStarting}
	e := newEnsureTestEcho(t, reg, trig)

	req := httptest.NewRequest(http.MethodPost, "/api/deps/restartme/restart", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if got := trig.calls.Load(); got != 1 {
		t.Errorf("TriggerEnsure calls = %d, want 1 (Restart must dispatch to TriggerEnsure)", got)
	}
	var envelope api.ItemResponse[api.EnsureResponse]
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp := envelope.Data
	if resp.Phase != string(deps.PhaseStarting) {
		t.Errorf("phase = %q, want %q", resp.Phase, deps.PhaseStarting)
	}
}

func TestDepsHandler_RestartRoute_RecoversStopPanicAndTriggersEnsure(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	mgr := panickingStopManager{Manager: deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "stop_panic",
		Mode:    deps.ModeAuto,
		Healthy: false,
	})}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	trig := &fakeTriggerer{phase: deps.PhaseStarting}
	e := newEnsureTestEcho(t, reg, trig)

	req := httptest.NewRequest(http.MethodPost, "/api/deps/stop_panic/restart", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if got := trig.calls.Load(); got != 1 {
		t.Errorf("TriggerEnsure calls = %d, want 1 after Stop panic", got)
	}
	var envelope api.ItemResponse[api.EnsureResponse]
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if envelope.Data.Phase != string(deps.PhaseStarting) {
		t.Errorf("phase = %q, want %q", envelope.Data.Phase, deps.PhaseStarting)
	}
}

// TestDepsHandler_RestartRoute_404OnUnknownDep mirrors the Ensure
// missing-dep branch.
func TestDepsHandler_RestartRoute_404OnUnknownDep(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	trig := &fakeTriggerer{}
	e := newEnsureTestEcho(t, reg, trig)
	req := httptest.NewRequest(http.MethodPost, "/api/deps/missing/restart", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
}

// TestDepsHandler_EnsureRoute_503WhenReconcilerNotWired pins the
// degraded-router branch: a router that didn't construct a reconciler
// must not 500; it surfaces 503 so the operator knows the lifecycle
// path is unavailable.
func TestDepsHandler_EnsureRoute_503WhenReconcilerNotWired(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:   "unwired",
		Mode: deps.ModeAuto,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}
	cache := deps.NewHealthCache(0)
	handler := api.NewDepsHandler(reg, cache) // no WithReconciler
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.POST("/api/deps/:id/ensure", handler.Ensure)
	e.POST("/api/deps/:id/restart", handler.Restart)

	req := httptest.NewRequest(http.MethodPost, "/api/deps/unwired/ensure", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503. body=%s", rec.Code, rec.Body.String())
	}
}

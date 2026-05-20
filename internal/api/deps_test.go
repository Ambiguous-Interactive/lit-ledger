package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/deps"
	"github.com/wallstop/lit-ledger/internal/supervisor"
)

type fakeDepsReconciler struct {
	snapshot deps.PhaseSnapshot
}

func (f fakeDepsReconciler) TriggerEnsure(_ context.Context, _ string) (deps.Phase, error) {
	return f.snapshot.Phase, nil
}

func (f fakeDepsReconciler) PhaseSnapshotFor(_ string) deps.PhaseSnapshot {
	return f.snapshot
}

type endpointPrimedManager struct {
	endpoint string
}

func (m *endpointPrimedManager) DependencyID() string   { return "primed" }
func (m *endpointPrimedManager) DefaultMode() deps.Mode { return deps.ModeAuto }
func (m *endpointPrimedManager) SupportedModes() []deps.Mode {
	return []deps.Mode{deps.ModeAuto, deps.ModeExternal}
}
func (m *endpointPrimedManager) SettingKeys() deps.ManagedKeys {
	return deps.ManagedKeys{EnabledKey: "dep.primed.enabled", ModeKey: "dep.primed.mode"}
}
func (m *endpointPrimedManager) EnsureRunning(context.Context) error { return nil }
func (m *endpointPrimedManager) HealthCheck(context.Context) deps.Health {
	m.endpoint = "http://127.0.0.1:19134"
	return deps.Health{Reported: deps.ModeAuto, Effective: deps.ModeAuto, Healthy: true}
}
func (m *endpointPrimedManager) Endpoint() (string, bool, string) {
	if m.endpoint == "" {
		return "", false, "not yet running"
	}
	return m.endpoint, true, ""
}
func (m *endpointPrimedManager) Stop(context.Context) error { return nil }
func (m *endpointPrimedManager) String() string             { return "primed@auto" }

type dependencyIDPanicsAfterRegisterManager struct {
	id    string
	calls atomic.Int32
}

func (m *dependencyIDPanicsAfterRegisterManager) DependencyID() string {
	if m.calls.Add(1) > 1 {
		panic("dependency id boom")
	}
	return m.id
}
func (m *dependencyIDPanicsAfterRegisterManager) DefaultMode() deps.Mode { return deps.ModeAuto }
func (m *dependencyIDPanicsAfterRegisterManager) SupportedModes() []deps.Mode {
	return []deps.Mode{deps.ModeAuto, deps.ModeExternal}
}
func (m *dependencyIDPanicsAfterRegisterManager) SettingKeys() deps.ManagedKeys {
	return deps.ManagedKeys{EnabledKey: "dep." + m.id + ".enabled", ModeKey: "dep." + m.id + ".mode"}
}
func (m *dependencyIDPanicsAfterRegisterManager) EnsureRunning(context.Context) error { return nil }
func (m *dependencyIDPanicsAfterRegisterManager) HealthCheck(context.Context) deps.Health {
	return deps.Health{Reported: deps.ModeAuto, Effective: deps.ModeAuto, Healthy: true}
}
func (m *dependencyIDPanicsAfterRegisterManager) Endpoint() (string, bool, string) {
	return "http://" + m.id + ".invalid", true, ""
}
func (m *dependencyIDPanicsAfterRegisterManager) Stop(context.Context) error { return nil }
func (m *dependencyIDPanicsAfterRegisterManager) String() string             { return m.id + "@auto" }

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

func TestDepsHandler_ListUsesRegisteredIDAfterRegistration(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	mgr := &dependencyIDPanicsAfterRegisterManager{id: "stable"}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register stable: %v", err)
	}
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{ID: "zzz", Healthy: true})); err != nil {
		t.Fatalf("Register zzz: %v", err)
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
		t.Fatalf("deps length = %d, want 2", len(resp.Data))
	}
	if resp.Data[0].ID != "stable" {
		t.Fatalf("first dep ID = %q, want stable", resp.Data[0].ID)
	}
	if !resp.Data[0].Health.Healthy {
		t.Fatalf("stable health = %+v, want healthy", resp.Data[0].Health)
	}
	if calls := mgr.calls.Load(); calls != 1 {
		t.Fatalf("DependencyID calls after registration = %d, want 1", calls)
	}
}

func TestDepsHandler_EndpointObservedAfterHealthCheck(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(&endpointPrimedManager{}); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/primed", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if resp.Data.Endpoint.URL != "http://127.0.0.1:19134" {
		t.Fatalf("endpoint.url = %q, want endpoint primed by HealthCheck", resp.Data.Endpoint.URL)
	}
	if !resp.Data.Endpoint.Ready {
		t.Fatalf("endpoint.ready = false, want true")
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

func TestDepsHandler_ListOverlaysReconcilerPhase(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "ollama",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  "supervisor reports ollama is not running",
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}
	cache := deps.NewHealthCache(0)
	handler := api.NewDepsHandler(reg, cache).WithReconciler(fakeDepsReconciler{
		snapshot: deps.PhaseSnapshot{
			Phase:            deps.PhasePulling,
			AttemptStartedAt: time.Date(2026, 5, 9, 3, 44, 0, 0, time.UTC),
			Reason:           "supervisor ensure started; image pull/create/start may take up to 5m0s",
		},
	})
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/deps", handler.List)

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
	if resp.Data[0].Health.Phase != deps.PhasePulling {
		t.Fatalf("health.phase = %q, want %q", resp.Data[0].Health.Phase, deps.PhasePulling)
	}
	if resp.Data[0].Health.Reason == "supervisor reports ollama is not running" {
		t.Fatalf("health.reason was not enriched with reconciler diagnostic: %+v", resp.Data[0].Health)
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

// TestDepStatus_DialUnixIncludesRemediation pins the dev-no-supervisor
// remediation: an auto-mode manager whose health.Reason mentions
// "dial unix" must surface a structured Remediation pointing at
// `scripts/dev.sh --with-deps` so the frontend can render an actionable
// banner instead of leaving the operator to puzzle out the raw error.
func TestDepStatus_DialUnixIncludesRemediation(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "calibre",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  "auto-host enabled but supervisor RPC unreachable: supervisor Status failed: dial unix /run/lit-ledger/supervisor.sock: connect: no such file or directory",
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/calibre", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if resp.Data.Remediation == nil {
		t.Fatalf("expected non-nil remediation; body=%s", rec.Body.String())
	}
	if resp.Data.Remediation.Kind != "dev-no-supervisor" {
		t.Errorf("remediation.kind = %q, want %q", resp.Data.Remediation.Kind, "dev-no-supervisor")
	}
	if resp.Data.Remediation.Command == "" {
		t.Errorf("remediation.command is empty; want a non-empty hint")
	}
	if !strings.Contains(resp.Data.Remediation.Command, "dev.sh") {
		t.Errorf("remediation.command = %q, want to contain dev.sh", resp.Data.Remediation.Command)
	}
}

// TestDepStatus_HostBindMissingIncludesRemediation pins the post-cutover
// host-bind-missing remediation: an auto-mode manager whose health.Reason
// carries the docker daemon's "bind source path does not exist" phrase
// must surface a structured Remediation with kind="host-bind-missing"
// and a non-empty doc URL so the frontend can render an actionable
// runbook link instead of leaving the operator to puzzle out why the
// supervisor's bind source disappeared.
func TestDepStatus_HostBindMissingIncludesRemediation(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "calibre",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  "dep EnsureRunning failed: Error response from daemon: invalid mount config for type \"bind\": bind source path does not exist: /var/lib/lit-ledger/calibre-config",
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/calibre", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if resp.Data.Remediation == nil {
		t.Fatalf("expected non-nil remediation; body=%s", rec.Body.String())
	}
	if resp.Data.Remediation.Kind != "host-bind-missing" {
		t.Errorf("remediation.kind = %q, want %q", resp.Data.Remediation.Kind, "host-bind-missing")
	}
	if resp.Data.Remediation.Doc == "" {
		t.Errorf("remediation.doc is empty; want a non-empty runbook URL")
	}
	if !strings.Contains(resp.Data.Remediation.Doc, "supervisor-host-bind") {
		t.Errorf("remediation.doc = %q, want to mention supervisor-host-bind runbook", resp.Data.Remediation.Doc)
	}
	if resp.Data.Remediation.Command != "" {
		t.Errorf("remediation.command = %q, want empty (fix is operator-side compose config, not a shell command)", resp.Data.Remediation.Command)
	}
}

func TestDepStatus_DepRuntimeSpecIncompatibleIncludesRemediation(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "calibre",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  `supervisor Status failed: supervisor: container "lit-ledger-calibre" is restarting (kind=runtime-spec-incompatible state=restarting restartCount=7 exitCode=126 startedAt=2026-05-09T16:59:00Z finishedAt=2026-05-09T16:59:00Z mounts=[bind:/srv/test/calibre-config->/config(rw)] logTail="/package/admin/s6-overlay-3.2.1.0/libexec/stage0: 87: exec: /run/s6/basedir/bin/init: Permission denied")`,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/calibre", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if resp.Data.Remediation == nil {
		t.Fatalf("expected non-nil remediation; body=%s", rec.Body.String())
	}
	if resp.Data.Remediation.Kind != "dep-runtime-spec-incompatible" {
		t.Fatalf("remediation.kind = %q, want %q", resp.Data.Remediation.Kind, "dep-runtime-spec-incompatible")
	}
	if !strings.Contains(resp.Data.Remediation.Doc, "supervisor-dep-runtime-spec") {
		t.Fatalf("remediation.doc = %q, want runtime-spec runbook", resp.Data.Remediation.Doc)
	}
}

func TestDepStatus_DepRuntimeSpecIncompatibleFromRealSupervisorStatusError(t *testing.T) {
	t.Parallel()

	statusErr := supervisor.FormatStatusErrorForInspect(supervisor.ServiceSpec{
		ContainerName: "lit-ledger-calibre",
	}, container.InspectResponse{
		ContainerJSONBase: &container.ContainerJSONBase{
			State: &container.State{
				Status:     "restarting",
				Restarting: true,
				ExitCode:   126,
				StartedAt:  "2026-05-09T16:59:00Z",
				FinishedAt: "2026-05-09T16:59:01Z",
			},
			RestartCount: 7,
		},
		Config: &container.Config{
			Labels: map[string]string{
				"lit-ledger.last-log-tail": "/package/admin/s6-overlay-3.2.1.0/libexec/stage0: 87: exec: /run/s6/basedir/bin/init: Permission denied",
			},
		},
		Mounts: []container.MountPoint{{
			Type:        mount.TypeBind,
			Source:      "/srv/test/calibre-config",
			Destination: "/config",
			RW:          true,
		}},
	})
	if statusErr == nil {
		t.Fatal("FormatStatusErrorForInspect returned nil")
	}

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "calibre",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  "supervisor Status failed: " + statusErr.Error(),
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/calibre", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if resp.Data.Remediation == nil || resp.Data.Remediation.Kind != "dep-runtime-spec-incompatible" {
		t.Fatalf("remediation = %#v, want runtime-spec remediation", resp.Data.Remediation)
	}
}

func TestDepStatus_DepDataDirUnwritableIncludesRemediation(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "ollama",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  `supervisor Status failed: supervisor: container "lit-ledger-ollama" is not running (kind=data-dir-unwritable state=exited restartCount=2 exitCode=1 startedAt=2026-05-09T16:59:00Z finishedAt=2026-05-09T16:59:00Z mounts=[bind:/srv/test/ollama->/root/.ollama(rw)] logTail="Error: open /root/.ollama/id_ed25519: permission denied")`,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/ollama", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if resp.Data.Remediation == nil {
		t.Fatalf("expected non-nil remediation; body=%s", rec.Body.String())
	}
	if resp.Data.Remediation.Kind != "dep-data-dir-unwritable" {
		t.Fatalf("remediation.kind = %q, want %q", resp.Data.Remediation.Kind, "dep-data-dir-unwritable")
	}
	if !strings.Contains(resp.Data.Remediation.Doc, "supervisor-dep-data-dir") {
		t.Fatalf("remediation.doc = %q, want data-dir runbook", resp.Data.Remediation.Doc)
	}
}

func TestDepStatus_DepDataDirUnwritableFromRealSupervisorStatusError(t *testing.T) {
	t.Parallel()

	statusErr := supervisor.FormatStatusErrorForInspect(supervisor.ServiceSpec{
		ContainerName: "lit-ledger-ollama",
	}, container.InspectResponse{
		ContainerJSONBase: &container.ContainerJSONBase{
			State: &container.State{
				Status:     "exited",
				ExitCode:   1,
				StartedAt:  "2026-05-09T16:59:00Z",
				FinishedAt: "2026-05-09T16:59:01Z",
			},
			RestartCount: 2,
		},
		Config: &container.Config{
			Labels: map[string]string{
				"lit-ledger.last-log-tail": "Error: open /root/.ollama/id_ed25519: permission denied",
			},
		},
		Mounts: []container.MountPoint{{
			Type:        mount.TypeBind,
			Source:      "/srv/test/ollama",
			Destination: "/root/.ollama",
			RW:          true,
		}},
	})
	if statusErr == nil {
		t.Fatal("FormatStatusErrorForInspect returned nil")
	}

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "ollama",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  "supervisor Status failed: " + statusErr.Error(),
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/ollama", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if resp.Data.Remediation == nil || resp.Data.Remediation.Kind != "dep-data-dir-unwritable" {
		t.Fatalf("remediation = %#v, want data-dir remediation", resp.Data.Remediation)
	}
}

func TestDepStatus_DepRestartLoopIncludesRemediation(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "calibre",
		Mode:    deps.ModeAuto,
		Healthy: false,
		Reason:  `supervisor Status failed: supervisor: container "lit-ledger-calibre" is restarting (kind=restart-loop state=restarting restartCount=7 exitCode=126 startedAt=2026-05-09T16:59:00Z finishedAt=2026-05-09T16:59:00Z mounts=[bind:/srv/test/calibre-config->/config(rw)])`,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/calibre", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if resp.Data.Remediation == nil {
		t.Fatalf("expected non-nil remediation; body=%s", rec.Body.String())
	}
	if resp.Data.Remediation.Kind != "dep-restart-loop" {
		t.Fatalf("remediation.kind = %q, want %q", resp.Data.Remediation.Kind, "dep-restart-loop")
	}
	if !strings.Contains(resp.Data.Remediation.Doc, "supervisor-dep-restart-loop") {
		t.Fatalf("remediation.doc = %q, want restart-loop runbook", resp.Data.Remediation.Doc)
	}
}

// TestDepStatus_NoRemediationWhenHealthy pins the omitempty contract:
// healthy managers must never carry a remediation, and the JSON wire
// payload must omit the field entirely so consumers do not branch on a
// nil-but-present value.
func TestDepStatus_NoRemediationWhenHealthy(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "happy",
		Mode:    deps.ModeAuto,
		Healthy: true,
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/happy", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	// Decode into the struct first to assert field-level absence.
	var resp struct {
		Data api.DepStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Data.Remediation != nil {
		t.Errorf("remediation = %+v, want nil for healthy dep", resp.Data.Remediation)
	}
	// And confirm the wire payload omits the key entirely (omitempty).
	if strings.Contains(rec.Body.String(), `"remediation"`) {
		t.Errorf("response body contains remediation key; want omitempty: %s", rec.Body.String())
	}
}

// TestDepStatus_NoRemediationWhenExternalMode pins the mode gate:
// a manager whose configured mode is external must never carry the
// dev-no-supervisor remediation, even if its reason happens to include
// "dial unix". The banner is for auto-mode users only — an external-mode
// failure is the operator's own URL config to fix.
func TestDepStatus_NoRemediationWhenExternalMode(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{
		ID:      "ext",
		Mode:    deps.ModeExternal,
		Healthy: false,
		Reason:  "ollama at \"unix:///tmp/ollama.sock\" unreachable: dial unix /tmp/ollama.sock: connect: refused",
	})); err != nil {
		t.Fatalf("Register: %v", err)
	}

	e := newDepsTestEcho(t, reg)
	req := httptest.NewRequest(http.MethodGet, "/api/deps/ext", nil)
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
	if resp.Data.Remediation != nil {
		t.Errorf("remediation = %+v, want nil for external-mode dep", resp.Data.Remediation)
	}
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

func TestSystemStatusHandler_UsesRegisteredIDAfterRegistration(t *testing.T) {
	t.Parallel()

	reg := deps.NewRegistry()
	mgr := &dependencyIDPanicsAfterRegisterManager{id: "stable"}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register stable: %v", err)
	}
	if err := reg.Register(deps.NewNoopManager(deps.NoopManagerOptions{ID: "zzz", Healthy: true})); err != nil {
		t.Fatalf("Register zzz: %v", err)
	}
	handler := api.NewSystemStatusHandler(stubCalibreLister{}, stubEbookSyncLister{}).
		WithDeps(reg, deps.NewHealthCache(time.Hour))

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
	if resp.Data.Deps[0].ID != "stable" {
		t.Fatalf("first dep ID = %q, want stable", resp.Data.Deps[0].ID)
	}
	if !resp.Data.Deps[0].Healthy {
		t.Fatalf("stable summary = %+v, want healthy", resp.Data.Deps[0])
	}
	if calls := mgr.calls.Load(); calls != 1 {
		t.Fatalf("DependencyID calls after registration = %d, want 1", calls)
	}
}

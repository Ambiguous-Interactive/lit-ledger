package calibre_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor/proto"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// fakeConfig is an in-memory ConfigReader for table-driven tests. It
// captures the (key, value, found) tuples a test wants to expose
// without pulling in SQLite.
type fakeConfig struct {
	mu      sync.Mutex
	values  map[string]string
	missing map[string]bool
	getErr  map[string]error
}

func newFakeConfig(values map[string]string) *fakeConfig {
	return &fakeConfig{
		values:  values,
		missing: map[string]bool{},
		getErr:  map[string]error{},
	}
}

func (f *fakeConfig) Get(_ context.Context, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.getErr[key]; ok {
		return "", false, err
	}
	if f.missing[key] {
		return "", false, nil
	}
	v, ok := f.values[key]
	return v, ok, nil
}

// fakeBinary is an in-memory BinaryProbe.
type fakeBinary struct {
	available bool
	version   string
	err       error
}

func (f *fakeBinary) IsAvailable(_ context.Context) (bool, string, error) {
	return f.available, f.version, f.err
}

// fakeSupervisor is a minimal HTTP-over-unix-socket fake server that
// records inbound RPC requests and lets tests program canned
// responses.
type fakeSupervisor struct {
	mu       sync.Mutex
	requests []proto.Request
	resp     proto.Response
	status   int
	respErr  error // when set, server hangs up before writing

	listener net.Listener
	srv      *http.Server
}

func newFakeSupervisor(t *testing.T) (*fakeSupervisor, string) {
	t.Helper()
	socket := testutil.TempUnixSocketPath(t, "sup.sock")
	ln := testutil.MustListenUnixSocket(t, socket)
	fs := &fakeSupervisor{listener: ln, status: http.StatusOK}
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc", fs.handleRPC)
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	fs.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	go func() { _ = fs.srv.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = fs.srv.Shutdown(ctx)
	})
	return fs, socket
}

func (s *fakeSupervisor) handleRPC(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var in proto.Request
	_ = json.Unmarshal(body, &in)
	s.mu.Lock()
	s.requests = append(s.requests, in)
	resp := s.resp
	status := s.status
	respErr := s.respErr
	s.mu.Unlock()
	if respErr != nil {
		// Hijack the connection and close it without writing to simulate
		// a transport error.
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			return
		}
		_ = conn.Close()
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *fakeSupervisor) setResponse(resp proto.Response, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resp = resp
	s.status = status
}

func (s *fakeSupervisor) recorded() []proto.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]proto.Request, len(s.requests))
	copy(out, s.requests)
	return out
}

func TestManager_DependencyIDAndKeys(t *testing.T) {
	t.Parallel()
	cfg := newFakeConfig(nil)
	bin := &fakeBinary{}
	m := calibre.New(cfg, nil, bin)
	if got := m.DependencyID(); got != "calibre" {
		t.Errorf("DependencyID = %q, want %q", got, "calibre")
	}
	if got := m.DefaultMode(); got != deps.ModeAuto {
		t.Errorf("DefaultMode = %q, want %q", got, deps.ModeAuto)
	}
	keys := m.SettingKeys()
	if keys.EnabledKey != "dep.calibre.enabled" {
		t.Errorf("EnabledKey = %q", keys.EnabledKey)
	}
	if keys.ModeKey != "dep.calibre.mode" {
		t.Errorf("ModeKey = %q", keys.ModeKey)
	}
	supported := m.SupportedModes()
	if len(supported) != 2 {
		t.Fatalf("SupportedModes = %v, want 2", supported)
	}
}

func TestManager_EnsureRunning(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		settings map[string]string
		supResp  proto.Response
		supErr   error // if set, the fakeSup will hang up
		nilSup   bool  // skip wiring a supervisor at all
		wantErr  string
		wantSent bool // whether a supervisor RPC was sent
	}{
		{
			name:     "auto/happy",
			settings: map[string]string{"dep.calibre.enabled": "true", "dep.calibre.mode": "auto"},
			supResp:  proto.Response{Running: true, Endpoint: calibre.AutoEndpoint},
			wantSent: true,
		},
		{
			name:     "auto/supervisor-error",
			settings: map[string]string{"dep.calibre.enabled": "true", "dep.calibre.mode": "auto"},
			supErr:   errors.New("hangup"),
			wantErr:  "supervisor Ensure",
			wantSent: true,
		},
		{
			name:     "auto/no-supervisor-wired",
			settings: map[string]string{"dep.calibre.enabled": "true", "dep.calibre.mode": "auto"},
			nilSup:   true,
			wantErr:  "supervisor RPC client is not configured",
		},
		{
			name:     "external/no-op",
			settings: map[string]string{"dep.calibre.enabled": "true", "dep.calibre.mode": "external"},
		},
		{
			name:     "disabled/no-op",
			settings: map[string]string{"dep.calibre.enabled": "false", "dep.calibre.mode": "auto"},
		},
		{
			name:     "default-mode-when-unset",
			settings: map[string]string{"dep.calibre.enabled": "true"},
			supResp:  proto.Response{Running: true},
			wantSent: true,
		},
		{
			name:     "bad-mode-value",
			settings: map[string]string{"dep.calibre.enabled": "true", "dep.calibre.mode": "wat"},
			wantErr:  "unknown mode",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs, socket := newFakeSupervisor(t)
			fs.setResponse(tc.supResp, http.StatusOK)
			if tc.supErr != nil {
				fs.mu.Lock()
				fs.respErr = tc.supErr
				fs.mu.Unlock()
			}
			var sup *supervisor.Client
			if !tc.nilSup {
				sup = supervisor.NewClient(socket, 2*time.Second)
			}
			cfg := newFakeConfig(tc.settings)
			bin := &fakeBinary{available: true}
			m := calibre.New(cfg, sup, bin)
			err := m.EnsureRunning(context.Background())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("EnsureRunning err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("EnsureRunning err = %v", err)
			}
			rec := fs.recorded()
			if tc.wantSent {
				if len(rec) != 1 {
					t.Fatalf("supervisor recorded %d requests, want 1", len(rec))
				}
				if rec[0].Action != proto.ActionEnsure {
					t.Errorf("action = %q, want %q", rec[0].Action, proto.ActionEnsure)
				}
				if rec[0].DepID != "calibre" {
					t.Errorf("depID = %q, want %q", rec[0].DepID, "calibre")
				}
			} else if len(rec) != 0 {
				t.Errorf("supervisor recorded %d requests, want 0", len(rec))
			}
		})
	}
}

func TestManager_HealthCheck(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		settings    map[string]string
		supResp     proto.Response
		supErr      error
		nilSup      bool
		binAvail    bool
		binErr      error
		wantHealthy bool
		wantReason  string // substring
	}{
		{
			name:        "auto/running",
			settings:    map[string]string{"dep.calibre.mode": "auto"},
			supResp:     proto.Response{Running: true, Version: "v1"},
			wantHealthy: true,
		},
		{
			name:       "auto/not-running",
			settings:   map[string]string{"dep.calibre.mode": "auto"},
			supResp:    proto.Response{Running: false},
			wantReason: "not running",
		},
		{
			name:       "auto/supervisor-error-bubbles-with-supplied-error-msg",
			settings:   map[string]string{"dep.calibre.mode": "auto"},
			supResp:    proto.Response{Running: false, Error: "no docker"},
			wantReason: "no docker",
		},
		{
			name:       "auto/supervisor-unreachable",
			settings:   map[string]string{"dep.calibre.mode": "auto"},
			supErr:     errors.New("hangup"),
			wantReason: "supervisor Status failed",
		},
		{
			name:       "auto/no-supervisor-wired",
			settings:   map[string]string{"dep.calibre.mode": "auto"},
			nilSup:     true,
			wantReason: "supervisor RPC client is not configured",
		},
		{
			name:        "external/binary-found",
			settings:    map[string]string{"dep.calibre.mode": "external"},
			binAvail:    true,
			wantHealthy: true,
		},
		{
			name:       "external/binary-missing",
			settings:   map[string]string{"dep.calibre.mode": "external"},
			binAvail:   false,
			wantReason: "calibredb",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs, socket := newFakeSupervisor(t)
			fs.setResponse(tc.supResp, http.StatusOK)
			if tc.supErr != nil {
				fs.mu.Lock()
				fs.respErr = tc.supErr
				fs.mu.Unlock()
			}
			var sup *supervisor.Client
			if !tc.nilSup {
				sup = supervisor.NewClient(socket, 2*time.Second)
			}
			cfg := newFakeConfig(tc.settings)
			bin := &fakeBinary{available: tc.binAvail, err: tc.binErr}
			m := calibre.New(cfg, sup, bin)
			h := m.HealthCheck(context.Background())
			if h.Healthy != tc.wantHealthy {
				t.Errorf("Healthy = %v, want %v (reason=%q)", h.Healthy, tc.wantHealthy, h.Reason)
			}
			if tc.wantReason != "" && !strings.Contains(h.Reason, tc.wantReason) {
				t.Errorf("Reason = %q, want substring %q", h.Reason, tc.wantReason)
			}
			if h.Reported == "" || h.Effective == "" {
				t.Errorf("Reported/Effective must be populated; got %+v", h)
			}
		})
	}
}

// TestManager_HealthCheck_AutoDialUnixWrapped pins the auto-host wrapper:
// when the supervisor RPC fails with a "dial unix" transport error
// (the dev-no-supervisor pitfall this whole scaffold exists to fix),
// the reason MUST start with the operator-facing prefix the API surface
// (`internal/api/deps.go::remediationForHealth`) keys off so the dev
// remediation banner fires. A non-dial transport error must NOT carry
// the prefix — the existing "auto/supervisor-unreachable" subcase pins
// that side of the contract.
func TestManager_HealthCheck_AutoDialUnixWrapped(t *testing.T) {
	t.Parallel()
	// Non-existent socket path: the client's Dial fails with the exact
	// "dial unix … no such file or directory" shape we need to assert.
	dir := t.TempDir()
	missingSocket := dir + "/missing.sock"
	sup := supervisor.NewClient(missingSocket, 200*time.Millisecond)
	m := calibre.New(
		newFakeConfig(map[string]string{"dep.calibre.mode": "auto"}),
		sup,
		&fakeBinary{},
	)
	h := m.HealthCheck(context.Background())
	if h.Healthy {
		t.Fatalf("Healthy = true, want false (reason=%q)", h.Reason)
	}
	if !strings.Contains(h.Reason, "auto-host enabled but supervisor RPC unreachable") {
		t.Errorf("Reason = %q, want auto-host wrapper prefix", h.Reason)
	}
	if !strings.Contains(h.Reason, "dial unix") {
		t.Errorf("Reason = %q, want inner dial unix detail preserved", h.Reason)
	}
}

func TestManager_Endpoint(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		settings  map[string]string
		nilSup    bool
		wantURL   string
		wantReady bool
		wantSubs  string
	}{
		{
			name:      "auto/well-known-address",
			settings:  map[string]string{"dep.calibre.mode": "auto"},
			wantURL:   calibre.AutoEndpoint,
			wantReady: true,
		},
		{
			name:     "auto/no-supervisor-wired",
			settings: map[string]string{"dep.calibre.mode": "auto"},
			nilSup:   true,
			wantSubs: "supervisor RPC client is not configured",
		},
		{
			name:     "external/no-http",
			settings: map[string]string{"dep.calibre.mode": "external"},
			wantSubs: "Calibre is invoked via local binary",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, socket := newFakeSupervisor(t)
			var sup *supervisor.Client
			if !tc.nilSup {
				sup = supervisor.NewClient(socket, 2*time.Second)
			}
			cfg := newFakeConfig(tc.settings)
			bin := &fakeBinary{}
			m := calibre.New(cfg, sup, bin)
			url, ready, reason := m.Endpoint()
			if url != tc.wantURL {
				t.Errorf("url = %q, want %q", url, tc.wantURL)
			}
			if ready != tc.wantReady {
				t.Errorf("ready = %v, want %v", ready, tc.wantReady)
			}
			if tc.wantSubs != "" && !strings.Contains(reason, tc.wantSubs) {
				t.Errorf("reason = %q, want substring %q", reason, tc.wantSubs)
			}
		})
	}
}

func TestManager_EndpointUsesSupervisorReportedAutoEndpoint(t *testing.T) {
	t.Parallel()
	fs, socket := newFakeSupervisor(t)
	fs.setResponse(proto.Response{Running: true, Endpoint: "http://127.0.0.1:18083"}, http.StatusOK)
	m := calibre.New(
		newFakeConfig(map[string]string{"dep.calibre.mode": "auto"}),
		supervisor.NewClient(socket, 2*time.Second),
		&fakeBinary{},
	)
	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	url, ready, reason := m.Endpoint()
	if !ready {
		t.Fatalf("Endpoint ready=false reason=%q", reason)
	}
	if url != "http://127.0.0.1:18083" {
		t.Fatalf("Endpoint url=%q, want supervisor-reported host endpoint", url)
	}
}

func TestManager_Stop(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		settings map[string]string
		nilSup   bool
		supResp  proto.Response
		wantSent bool
		wantErr  string
	}{
		{
			name:     "auto/sends-stop",
			settings: map[string]string{"dep.calibre.mode": "auto"},
			supResp:  proto.Response{Running: false},
			wantSent: true,
		},
		{
			name:     "auto/no-supervisor-wired-noop",
			settings: map[string]string{"dep.calibre.mode": "auto"},
			nilSup:   true,
		},
		{
			name:     "external/no-op",
			settings: map[string]string{"dep.calibre.mode": "external"},
		},
		{
			name:     "auto/error-from-supervisor",
			settings: map[string]string{"dep.calibre.mode": "auto"},
			supResp:  proto.Response{Error: "boom"},
			wantSent: true,
			wantErr:  "boom",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs, socket := newFakeSupervisor(t)
			status := http.StatusOK
			if tc.supResp.Error != "" {
				status = http.StatusServiceUnavailable
			}
			fs.setResponse(tc.supResp, status)
			var sup *supervisor.Client
			if !tc.nilSup {
				sup = supervisor.NewClient(socket, 2*time.Second)
			}
			cfg := newFakeConfig(tc.settings)
			m := calibre.New(cfg, sup, &fakeBinary{})
			err := m.Stop(context.Background())
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Stop err = %v, want substring %q", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("Stop err = %v", err)
			}
			rec := fs.recorded()
			if tc.wantSent {
				if len(rec) != 1 {
					t.Fatalf("supervisor recorded %d requests, want 1", len(rec))
				}
				if rec[0].Action != proto.ActionStop {
					t.Errorf("action = %q, want %q", rec[0].Action, proto.ActionStop)
				}
			} else if len(rec) != 0 {
				t.Errorf("supervisor recorded %d requests, want 0", len(rec))
			}
		})
	}
}

func TestManager_NilArgsPanic(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		fn   func()
	}{
		{"nil-config", func() { calibre.New(nil, nil, &fakeBinary{}) }},
		{"nil-binary", func() { calibre.New(newFakeConfig(nil), nil, nil) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("expected panic")
				}
			}()
			tc.fn()
		})
	}
}

func TestManager_ConfigReadErrorPropagates(t *testing.T) {
	t.Parallel()
	cfg := newFakeConfig(nil)
	cfg.getErr["dep.calibre.enabled"] = errors.New("db down")
	m := calibre.New(cfg, nil, &fakeBinary{})
	err := m.EnsureRunning(context.Background())
	if err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("err = %v, want db down", err)
	}
}

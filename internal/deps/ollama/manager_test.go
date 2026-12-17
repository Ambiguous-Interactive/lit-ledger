package ollama_test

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
	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps/ollama"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor/proto"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// fakeConfig — same shape as the calibre test's fake.
type fakeConfig struct {
	mu     sync.Mutex
	values map[string]string
	getErr map[string]error
}

func newFakeConfig(values map[string]string) *fakeConfig {
	return &fakeConfig{values: values, getErr: map[string]error{}}
}

func (f *fakeConfig) Get(_ context.Context, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.getErr[key]; ok {
		return "", false, err
	}
	v, ok := f.values[key]
	return v, ok, nil
}

// fakeProbe records the URL it was called with and returns canned values.
type fakeProbe struct {
	mu        sync.Mutex
	calledURL string
	available bool
	err       error
}

func (f *fakeProbe) IsAvailable(_ context.Context, url string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calledURL = url
	return f.available, f.err
}

// fakeSupervisor (HTTP-over-unix-socket) — same shape as the calibre test's.
type fakeSupervisor struct {
	mu       sync.Mutex
	requests []proto.Request
	resp     proto.Response
	status   int
	hangup   bool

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
	hangup := s.hangup
	s.mu.Unlock()
	if hangup {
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
	m := ollama.New(newFakeConfig(nil), nil, &fakeProbe{})
	if got := m.DependencyID(); got != "ollama" {
		t.Errorf("DependencyID = %q, want %q", got, "ollama")
	}
	if got := m.DefaultMode(); got != deps.ModeAuto {
		t.Errorf("DefaultMode = %q, want %q", got, deps.ModeAuto)
	}
	keys := m.SettingKeys()
	if keys.EnabledKey != "dep.ollama.enabled" {
		t.Errorf("EnabledKey = %q", keys.EnabledKey)
	}
	if keys.ModeKey != "dep.ollama.mode" {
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
		hangup   bool
		nilSup   bool
		wantErr  string
		wantSent bool
	}{
		{
			name:     "auto/happy",
			settings: map[string]string{"dep.ollama.enabled": "true", "dep.ollama.mode": "auto"},
			supResp:  proto.Response{Running: true, Endpoint: ollama.AutoEndpoint},
			wantSent: true,
		},
		{
			name:     "auto/supervisor-error",
			settings: map[string]string{"dep.ollama.enabled": "true", "dep.ollama.mode": "auto"},
			hangup:   true,
			wantErr:  "supervisor Ensure",
			wantSent: true,
		},
		{
			name:     "auto/no-supervisor-wired",
			settings: map[string]string{"dep.ollama.enabled": "true", "dep.ollama.mode": "auto"},
			nilSup:   true,
			wantErr:  "supervisor RPC client is not configured",
		},
		{
			name:     "external/no-op",
			settings: map[string]string{"dep.ollama.enabled": "true", "dep.ollama.mode": "external"},
		},
		{
			name:     "disabled/no-op",
			settings: map[string]string{"dep.ollama.enabled": "false", "dep.ollama.mode": "auto"},
		},
		{
			name:     "default-mode-when-unset",
			settings: map[string]string{"dep.ollama.enabled": "true"},
			supResp:  proto.Response{Running: true},
			wantSent: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs, socket := newFakeSupervisor(t)
			fs.setResponse(tc.supResp, http.StatusOK)
			if tc.hangup {
				fs.mu.Lock()
				fs.hangup = true
				fs.mu.Unlock()
			}
			var sup *supervisor.Client
			if !tc.nilSup {
				sup = supervisor.NewClient(socket, 2*time.Second)
			}
			m := ollama.New(newFakeConfig(tc.settings), sup, &fakeProbe{available: true})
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
					t.Errorf("action = %q", rec[0].Action)
				}
				if rec[0].DepID != "ollama" {
					t.Errorf("depID = %q", rec[0].DepID)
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
		hangup      bool
		nilSup      bool
		probeAvail  bool
		probeErr    error
		wantHealthy bool
		wantReason  string
	}{
		{
			name:        "auto/running",
			settings:    map[string]string{"dep.ollama.mode": "auto"},
			supResp:     proto.Response{Running: true, Version: "v1"},
			wantHealthy: true,
		},
		{
			name:       "auto/not-running",
			settings:   map[string]string{"dep.ollama.mode": "auto"},
			supResp:    proto.Response{Running: false},
			wantReason: "not running",
		},
		{
			name:       "auto/supervisor-unreachable",
			settings:   map[string]string{"dep.ollama.mode": "auto"},
			hangup:     true,
			wantReason: "supervisor Status failed",
		},
		{
			name:       "auto/no-supervisor-wired",
			settings:   map[string]string{"dep.ollama.mode": "auto"},
			nilSup:     true,
			wantReason: "supervisor RPC client is not configured",
		},
		{
			name: "external/probe-ok",
			settings: map[string]string{
				"dep.ollama.mode": "external",
				"dep.ollama.url":  "http://localhost:11434",
			},
			probeAvail:  true,
			wantHealthy: true,
		},
		{
			name: "external/probe-fails",
			settings: map[string]string{
				"dep.ollama.mode": "external",
				"dep.ollama.url":  "http://localhost:11434",
			},
			probeAvail: false,
			probeErr:   errors.New("connection refused"),
			wantReason: "unreachable",
		},
		{
			name: "external/empty-url",
			settings: map[string]string{
				"dep.ollama.mode": "external",
			},
			wantReason: "is empty",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs, socket := newFakeSupervisor(t)
			fs.setResponse(tc.supResp, http.StatusOK)
			if tc.hangup {
				fs.mu.Lock()
				fs.hangup = true
				fs.mu.Unlock()
			}
			var sup *supervisor.Client
			if !tc.nilSup {
				sup = supervisor.NewClient(socket, 2*time.Second)
			}
			m := ollama.New(newFakeConfig(tc.settings), sup, &fakeProbe{available: tc.probeAvail, err: tc.probeErr})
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
// when the supervisor RPC fails with a "dial unix" transport error, the
// reason MUST start with the operator-facing prefix the API surface
// (`internal/api/deps.go::remediationForHealth`) keys off so the dev
// remediation banner fires. A non-dial transport error must NOT carry
// the prefix — wrapping universally would drown legitimate transport
// errors in misleading "auto-host enabled but supervisor RPC unreachable"
// chatter.
func TestManager_HealthCheck_AutoDialUnixWrapped(t *testing.T) {
	t.Parallel()
	// Non-existent socket path: the client's Dial fails with the exact
	// "dial unix … no such file or directory" shape we need to assert.
	dir := t.TempDir()
	missingSocket := dir + "/missing.sock"
	sup := supervisor.NewClient(missingSocket, 200*time.Millisecond)
	m := ollama.New(
		newFakeConfig(map[string]string{"dep.ollama.mode": "auto"}),
		sup,
		&fakeProbe{available: true},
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

func TestManager_HealthCheck_ExternalProbeReceivesURL(t *testing.T) {
	t.Parallel()
	probe := &fakeProbe{available: true}
	cfg := newFakeConfig(map[string]string{
		"dep.ollama.mode": "external",
		"dep.ollama.url":  "http://example.invalid:11434",
	})
	m := ollama.New(cfg, nil, probe)
	_ = m.HealthCheck(context.Background())
	if probe.calledURL != "http://example.invalid:11434" {
		t.Errorf("probe URL = %q, want %q", probe.calledURL, "http://example.invalid:11434")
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
			settings:  map[string]string{"dep.ollama.mode": "auto"},
			wantURL:   ollama.AutoEndpoint,
			wantReady: true,
		},
		{
			name:     "auto/no-supervisor-wired",
			settings: map[string]string{"dep.ollama.mode": "auto"},
			nilSup:   true,
			wantSubs: "supervisor RPC client is not configured",
		},
		{
			name: "external/url-set",
			settings: map[string]string{
				"dep.ollama.mode": "external",
				"dep.ollama.url":  "http://localhost:11434",
			},
			wantURL:   "http://localhost:11434",
			wantReady: true,
		},
		{
			name:     "external/empty-url",
			settings: map[string]string{"dep.ollama.mode": "external"},
			wantSubs: "is empty",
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
			m := ollama.New(newFakeConfig(tc.settings), sup, &fakeProbe{})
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
	fs.setResponse(proto.Response{Running: true, Endpoint: "http://127.0.0.1:18082"}, http.StatusOK)
	m := ollama.New(
		newFakeConfig(map[string]string{"dep.ollama.mode": "auto"}),
		supervisor.NewClient(socket, 2*time.Second),
		&fakeProbe{},
	)
	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	url, ready, reason := m.Endpoint()
	if !ready {
		t.Fatalf("Endpoint ready=false reason=%q", reason)
	}
	if url != "http://127.0.0.1:18082" {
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
			settings: map[string]string{"dep.ollama.mode": "auto"},
			supResp:  proto.Response{Running: false},
			wantSent: true,
		},
		{
			name:     "auto/no-supervisor-wired-noop",
			settings: map[string]string{"dep.ollama.mode": "auto"},
			nilSup:   true,
		},
		{
			name:     "external/no-op",
			settings: map[string]string{"dep.ollama.mode": "external"},
		},
		{
			name:     "auto/error-from-supervisor",
			settings: map[string]string{"dep.ollama.mode": "auto"},
			supResp:  proto.Response{Error: "kapow"},
			wantSent: true,
			wantErr:  "kapow",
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
			m := ollama.New(newFakeConfig(tc.settings), sup, &fakeProbe{})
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
					t.Errorf("action = %q", rec[0].Action)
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
		{"nil-config", func() { ollama.New(nil, nil, &fakeProbe{}) }},
		{"nil-probe", func() { ollama.New(newFakeConfig(nil), nil, nil) }},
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
	cfg.getErr["dep.ollama.enabled"] = errors.New("db down")
	m := ollama.New(cfg, nil, &fakeProbe{})
	err := m.EnsureRunning(context.Background())
	if err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("err = %v, want db down", err)
	}
}

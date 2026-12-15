package supervisor_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor/proto"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// recordingServer is a minimal unix-socket HTTP server that records every
// inbound /rpc body and lets the test program a canned response.
type recordingServer struct {
	mu       sync.Mutex
	requests []proto.Request
	resp     proto.Response
	status   int
	delay    time.Duration

	listener net.Listener
	srv      *http.Server
}

func newRecordingServer(t *testing.T) (*recordingServer, string) {
	t.Helper()
	socket := testutil.TempUnixSocketPath(t, "fake.sock")
	listener := testutil.MustListenUnixSocket(t, socket)
	rs := &recordingServer{
		listener: listener,
		status:   http.StatusOK,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/rpc", rs.handleRPC)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	rs.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	go func() { _ = rs.srv.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = rs.srv.Shutdown(ctx)
	})
	return rs, socket
}

func (r *recordingServer) handleRPC(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	var in proto.Request
	_ = json.Unmarshal(body, &in)
	r.mu.Lock()
	r.requests = append(r.requests, in)
	delay := r.delay
	status := r.status
	resp := r.resp
	r.mu.Unlock()
	if delay > 0 {
		select {
		case <-req.Context().Done():
			return
		case <-time.After(delay):
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func TestClient_EachActionRoundTrips(t *testing.T) {
	t.Parallel()
	rs, socket := newRecordingServer(t)
	rs.mu.Lock()
	rs.resp = proto.Response{Running: true, Version: "v1", Endpoint: "https://lit-ledger-calibre:8181"}
	rs.mu.Unlock()

	client := supervisor.NewClient(socket, 2*time.Second)
	ctx := context.Background()

	tests := []struct {
		name string
		fn   func() (proto.Response, error)
		want proto.Action
	}{
		{"Ensure", func() (proto.Response, error) { return client.Ensure(ctx, "calibre") }, proto.ActionEnsure},
		{"Stop", func() (proto.Response, error) { return client.Stop(ctx, "calibre") }, proto.ActionStop},
		{"Restart", func() (proto.Response, error) { return client.Restart(ctx, "calibre") }, proto.ActionRestart},
		{"Status", func() (proto.Response, error) { return client.Status(ctx, "calibre") }, proto.ActionStatus},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.fn()
			if err != nil {
				t.Fatalf("err: %v", err)
			}
			if !resp.Running {
				t.Errorf("Running=false")
			}
		})
	}

	rs.mu.Lock()
	defer rs.mu.Unlock()
	if len(rs.requests) != len(tests) {
		t.Fatalf("got %d requests, want %d", len(rs.requests), len(tests))
	}
	for i, req := range rs.requests {
		if req.Action != tests[i].want {
			t.Errorf("request[%d].Action = %q, want %q", i, req.Action, tests[i].want)
		}
		if req.DepID != "calibre" {
			t.Errorf("request[%d].DepID = %q, want %q", i, req.DepID, "calibre")
		}
	}
}

func TestClient_RejectsEmptyDepIDLocally(t *testing.T) {
	t.Parallel()
	rs, socket := newRecordingServer(t)
	client := supervisor.NewClient(socket, 2*time.Second)
	if _, err := client.Ensure(context.Background(), ""); err == nil {
		t.Fatal("expected error for empty depID")
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if len(rs.requests) != 0 {
		t.Errorf("client should not have hit the wire; got %d requests", len(rs.requests))
	}
}

func TestClient_PropagatesServerError(t *testing.T) {
	t.Parallel()
	rs, socket := newRecordingServer(t)
	rs.mu.Lock()
	rs.status = http.StatusServiceUnavailable
	rs.resp = proto.Response{Error: "docker daemon unreachable"}
	rs.mu.Unlock()

	client := supervisor.NewClient(socket, 2*time.Second)
	resp, err := client.Ensure(context.Background(), "calibre")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "docker daemon unreachable") {
		t.Errorf("err = %v should contain server message", err)
	}
	if resp.Error != "docker daemon unreachable" {
		t.Errorf("resp.Error = %q", resp.Error)
	}
}

func TestClient_TimeoutCancels(t *testing.T) {
	t.Parallel()
	rs, socket := newRecordingServer(t)
	rs.mu.Lock()
	rs.delay = 500 * time.Millisecond
	rs.mu.Unlock()

	client := supervisor.NewClient(socket, 50*time.Millisecond)
	start := time.Now()
	_, err := client.Ensure(context.Background(), "calibre")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed > 400*time.Millisecond {
		t.Errorf("client did not honor timeout; elapsed=%v", elapsed)
	}
}

func TestClient_ReachableTrue(t *testing.T) {
	t.Parallel()
	_, socket := newRecordingServer(t)
	client := supervisor.NewClient(socket, time.Second)
	if !client.Reachable(context.Background()) {
		t.Fatal("Reachable should be true for up server")
	}
}

func TestClient_ReachableFalseForMissingSocket(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	socket := filepath.Join(dir, "missing.sock")
	client := supervisor.NewClient(socket, time.Second)
	if client.Reachable(context.Background()) {
		t.Fatal("Reachable should be false for missing socket")
	}
}

func TestClient_ContextCancelPropagates(t *testing.T) {
	t.Parallel()
	rs, socket := newRecordingServer(t)
	rs.mu.Lock()
	rs.delay = time.Second
	rs.mu.Unlock()

	client := supervisor.NewClient(socket, 5*time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	_, err := client.Ensure(ctx, "calibre")
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

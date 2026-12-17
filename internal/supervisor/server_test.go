package supervisor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor/proto"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// fakeDriver is an in-memory Driver. Each method records the depID it was
// called with and returns whatever the test pre-configured.
type fakeDriver struct {
	mu sync.Mutex

	ensureCalls  []string
	stopCalls    []string
	restartCalls []string
	statusCalls  []string
	pingCalls    int

	ensureRunning  bool
	ensureVersion  string
	ensureEndpoint string
	ensureErr      error

	statusRunning  bool
	statusVersion  string
	statusEndpoint string
	statusErr      error

	stopErr    error
	restartErr error
	pingErr    error
}

func (f *fakeDriver) Ensure(_ context.Context, depID string) (bool, string, string, error) {
	f.mu.Lock()
	f.ensureCalls = append(f.ensureCalls, depID)
	f.mu.Unlock()
	return f.ensureRunning, f.ensureVersion, f.ensureEndpoint, f.ensureErr
}

func (f *fakeDriver) Stop(_ context.Context, depID string) error {
	f.mu.Lock()
	f.stopCalls = append(f.stopCalls, depID)
	f.mu.Unlock()
	return f.stopErr
}

func (f *fakeDriver) Restart(_ context.Context, depID string) error {
	f.mu.Lock()
	f.restartCalls = append(f.restartCalls, depID)
	f.mu.Unlock()
	return f.restartErr
}

func (f *fakeDriver) Status(_ context.Context, depID string) (bool, string, string, error) {
	f.mu.Lock()
	f.statusCalls = append(f.statusCalls, depID)
	f.mu.Unlock()
	return f.statusRunning, f.statusVersion, f.statusEndpoint, f.statusErr
}

func (f *fakeDriver) Ping(_ context.Context) error {
	f.mu.Lock()
	f.pingCalls++
	err := f.pingErr
	f.mu.Unlock()
	return err
}

// startTestServer wires up a Server on an ephemeral unix socket and returns
// the socket path plus a teardown.
func startTestServer(t *testing.T, driver supervisor.Driver, allowed []string) (string, func()) {
	t.Helper()

	socket := testutil.TempUnixSocketPath(t, "supervisor.sock")

	srv := supervisor.NewServer(driver, allowed)
	if err := srv.Listen(socket); err != nil {
		t.Fatalf("Listen: %v", err)
	}

	doneCh := make(chan error, 1)
	go func() { doneCh <- srv.Serve() }()

	teardown := func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			t.Logf("Shutdown: %v", err)
		}
		select {
		case err := <-doneCh:
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				t.Logf("Serve returned: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Log("Serve did not return after Shutdown")
		}
	}
	return socket, teardown
}

func unixHTTPClient(socket string) *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socket)
			},
		},
	}
}

func postRPC(t *testing.T, socket string, body any) (*http.Response, []byte) {
	t.Helper()
	hc := unixHTTPClient(socket)
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encoding request: %v", err)
		}
	}
	req, err := http.NewRequest(http.MethodPost, "http://supervisor/rpc", &buf)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("hc.Do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body2, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, body2
}

func decodeProtoResp(t *testing.T, body []byte) proto.Response {
	t.Helper()
	var out proto.Response
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode: %v body=%q", err, string(body))
	}
	return out
}

func TestServer_DispatchesEachAction(t *testing.T) {
	t.Parallel()

	driver := &fakeDriver{
		ensureRunning:  true,
		ensureVersion:  "v1",
		ensureEndpoint: "https://lit-ledger-calibre:8181",
		statusRunning:  true,
		statusVersion:  "v1",
		statusEndpoint: "https://lit-ledger-calibre:8181",
	}
	socket, teardown := startTestServer(t, driver, []string{"calibre", "ollama"})
	defer teardown()

	cases := []struct {
		name     string
		req      proto.Request
		recorder func() []string
	}{
		{"ensure", proto.Request{Action: proto.ActionEnsure, DepID: "calibre"}, func() []string { return driver.ensureCalls }},
		{"stop", proto.Request{Action: proto.ActionStop, DepID: "calibre"}, func() []string { return driver.stopCalls }},
		{"restart", proto.Request{Action: proto.ActionRestart, DepID: "ollama"}, func() []string { return driver.restartCalls }},
		{"status", proto.Request{Action: proto.ActionStatus, DepID: "ollama"}, func() []string { return driver.statusCalls }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := postRPC(t, socket, tc.req)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d body=%q", resp.StatusCode, string(body))
			}
			out := decodeProtoResp(t, body)
			if out.Error != "" {
				t.Errorf("unexpected error: %q", out.Error)
			}
			driver.mu.Lock()
			calls := tc.recorder()
			driver.mu.Unlock()
			found := false
			for _, c := range calls {
				if c == tc.req.DepID {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("driver did not record call for %s/%s; calls=%v", tc.req.Action, tc.req.DepID, calls)
			}
		})
	}
}

func TestServer_RejectsUnknownDepID(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	resp, body := postRPC(t, socket, proto.Request{Action: proto.ActionEnsure, DepID: "evilcontainer"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d body=%q", resp.StatusCode, string(body))
	}
	out := decodeProtoResp(t, body)
	if !strings.Contains(out.Error, "evilcontainer") {
		t.Errorf("error %q should reference rejected depId", out.Error)
	}
	if len(driver.ensureCalls) != 0 {
		t.Errorf("driver should not have been called: %v", driver.ensureCalls)
	}
}

func TestServer_RejectsUnknownAction(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	resp, body := postRPC(t, socket, map[string]string{
		"action": "delete",
		"depId":  "calibre",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d body=%q", resp.StatusCode, string(body))
	}
	out := decodeProtoResp(t, body)
	if !strings.Contains(out.Error, "allowlist") {
		t.Errorf("error %q should reference allowlist", out.Error)
	}
}

func TestServer_RejectsMalformedJSON(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	hc := unixHTTPClient(socket)
	req, _ := http.NewRequest(http.MethodPost, "http://supervisor/rpc", strings.NewReader("{not json"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("hc.Do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestServer_RejectsUnknownFields(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	// DisallowUnknownFields blocks the "smuggled extra arg" attack at the
	// JSON layer in addition to the static AST contract test.
	resp, body := postRPC(t, socket, map[string]string{
		"action":    "ensure",
		"depId":     "calibre",
		"imagePath": "/etc/shadow",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d body=%q", resp.StatusCode, string(body))
	}
}

func TestServer_DriverErrorReturns503(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{ensureErr: errors.New("boom")}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	resp, body := postRPC(t, socket, proto.Request{Action: proto.ActionEnsure, DepID: "calibre"})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%q", resp.StatusCode, string(body))
	}
	out := decodeProtoResp(t, body)
	if !strings.Contains(out.Error, "boom") {
		t.Errorf("error %q should propagate driver message", out.Error)
	}
}

func TestServer_HealthEndpoint(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	hc := unixHTTPClient(socket)
	resp, err := hc.Get("http://supervisor/health")
	if err != nil {
		t.Fatalf("Get /health: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "ok" {
		t.Errorf("body = %q want %q", string(body), "ok")
	}
}

func TestServer_UnknownPathReturns404(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	hc := unixHTTPClient(socket)
	resp, err := hc.Get("http://supervisor/admin")
	if err != nil {
		t.Fatalf("Get /admin: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

// B2: a 1MB body must be rejected before reaching the JSON decoder. The
// supervisor canonical request is two short JSON strings (well under 4KB);
// anything larger is either a bug or a memory-exhaustion attack.
func TestServer_RejectsOversizedBody(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	// 1MB of valid-looking JSON. The handler should not even attempt to
	// decode it; MaxBytesReader trips first.
	big := bytes.NewBuffer(make([]byte, 0, 1<<20+64))
	big.WriteString(`{"action":"ensure","depId":"calibre","junk":"`)
	big.Write(bytes.Repeat([]byte("A"), 1<<20))
	big.WriteString(`"}`)

	hc := unixHTTPClient(socket)
	req, _ := http.NewRequest(http.MethodPost, "http://supervisor/rpc", big)
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("hc.Do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d; want 400 or 413", resp.StatusCode)
	}
	if len(driver.ensureCalls) != 0 {
		t.Errorf("driver should not have been called for an oversized body")
	}
}

// B2 (regression): a 5MB body must also be rejected.
func TestServer_Rejects5MBBody(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	big := bytes.NewBuffer(make([]byte, 0, 5*(1<<20)+64))
	big.WriteString(`{"action":"ensure","depId":"calibre","junk":"`)
	big.Write(bytes.Repeat([]byte("A"), 5*(1<<20)))
	big.WriteString(`"}`)

	hc := unixHTTPClient(socket)
	req, _ := http.NewRequest(http.MethodPost, "http://supervisor/rpc", big)
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("hc.Do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d; want 400 or 413", resp.StatusCode)
	}
}

// I4: /health flips to 503 when the driver's Ping fails. The previous
// implementation returned 200 unconditionally, which would tell
// lit-ledger's UI banner "we're up" while docker.sock was gone.
func TestServer_HealthFailsWhenDriverPingFails(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{pingErr: errors.New("daemon unreachable")}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	hc := unixHTTPClient(socket)
	resp, err := hc.Get("http://supervisor/health")
	if err != nil {
		t.Fatalf("Get /health: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d; want 503", resp.StatusCode)
	}
	driver.mu.Lock()
	defer driver.mu.Unlock()
	if driver.pingCalls < 1 {
		t.Errorf("expected /health to call driver.Ping; pingCalls=%d", driver.pingCalls)
	}
}

// I9: the body of an oversized or malformed request is NOT echoed back
// in the response body. We send a body containing a fake secret and
// assert that the response body never contains it.
func TestServer_DoesNotEchoBodyOnError(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	const sentinel = "AKIA-SECRET-NEVER-LEAK"
	body := bytes.NewBufferString(`{"action":"ensure","depId":"calibre","junk":"` + sentinel + `"}`)

	hc := unixHTTPClient(socket)
	req, _ := http.NewRequest(http.MethodPost, "http://supervisor/rpc", body)
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("hc.Do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(resp.Body)
	if bytes.Contains(respBody, []byte(sentinel)) {
		t.Fatalf("response body echoes raw request bytes; this leaks secrets:\n  body=%q", string(respBody))
	}
}

func TestServer_RPCRejectsGET(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	socket, teardown := startTestServer(t, driver, []string{"calibre"})
	defer teardown()

	hc := unixHTTPClient(socket)
	resp, err := hc.Get("http://supervisor/rpc")
	if err != nil {
		t.Fatalf("Get /rpc: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func logSocketPermissionDiagnostics(t *testing.T, phase, parent, socket string, parentInfo, sockInfo os.FileInfo) {
	t.Helper()
	t.Logf(
		"%s: goos=%s parent=%q parentMode=%v parentPerm=%#o socket=%q socketMode=%v socketPerm=%#o socketIsModeSocket=%t",
		phase,
		runtime.GOOS,
		parent,
		parentInfo.Mode(),
		parentInfo.Mode().Perm(),
		socket,
		sockInfo.Mode(),
		sockInfo.Mode().Perm(),
		sockInfo.Mode()&os.ModeSocket != 0,
	)
}

// TestListenSocketDirAndFilePerms locks in the file-mode invariants that
// the cross-container gid story rests on:
//
//   - The socket parent dir MUST end up at mode 0o770. The supervisor
//     image chowns /run/lit-ledger to supervisor:runtime at build time;
//     the runtime gid (RUNTIME_GID, default 1100) must be group-traversable
//     so the main image's appuser (member of the same gid) can dial the
//     socket. Listen() unconditionally Chmods the dir on every start so
//     stale ownership from prior installs (the CHANGELOG documents
//     `docker volume rm lit-ledger_supervisor-socket` as the manual recovery)
//     is self-healed.
//   - The socket file itself MUST end up at mode 0o660 (group rw). A future
//     refactor that drops socketPerms to 0o600 would silently break every
//     dial from the main image — this assertion catches that at test time.
//
// The test does NOT cross uid boundaries (would require fork-exec); the
// file-mode assertions alone are load-bearing for the contract.
func TestListenSocketDirAndFilePerms(t *testing.T) {
	t.Parallel()

	dir := testutil.ShortTempDir(t, "llperm-")
	parent := filepath.Join(dir, "run", "lit-ledger")
	socket := filepath.Join(parent, "supervisor.sock")

	srv := supervisor.NewServer(&fakeDriver{}, []string{"calibre"})
	if err := srv.Listen(socket); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("skipping unix socket permission contract on %s: Listen(%q) failed: %v", runtime.GOOS, socket, err)
		}
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			t.Logf("Shutdown: %v", err)
		}
	})

	// Parent dir and socket file should always exist after Listen.
	parentInfo, err := os.Stat(parent)
	if err != nil {
		t.Fatalf("Stat parent dir: %v", err)
	}
	sockInfo, err := os.Stat(socket)
	if err != nil {
		t.Fatalf("Stat socket: %v", err)
	}
	logSocketPermissionDiagnostics(t, "initial-listen", parent, socket, parentInfo, sockInfo)

	if runtime.GOOS == "windows" {
		t.Skipf(
			"skipping unix permission contract on %s: os.Chmod only uses the owner-writable bit; parentPerm=%#o socketPerm=%#o",
			runtime.GOOS,
			parentInfo.Mode().Perm(),
			sockInfo.Mode().Perm(),
		)
	}

	exactPermChecks := []struct {
		name      string
		got       os.FileMode
		want      os.FileMode
		rationale string
	}{
		{
			name:      "parent-dir",
			got:       parentInfo.Mode().Perm(),
			want:      0o770,
			rationale: "runtime-gid group must traverse",
		},
		{
			name:      "socket-file",
			got:       sockInfo.Mode().Perm(),
			want:      0o660,
			rationale: "runtime-gid group must read+write",
		},
	}
	for _, tc := range exactPermChecks {
		tc := tc
		t.Run("exact-perm-"+tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Fatalf("%s mode = %#o, want %#o (%s)", tc.name, tc.got, tc.want, tc.rationale)
			}
		})
	}

	if sockInfo.Mode()&os.ModeSocket == 0 {
		t.Fatalf("expected ModeSocket on %s, got mode %v", socket, sockInfo.Mode())
	}

	// Idempotency drill: a stale parent dir at 0o700 (the prior contract)
	// MUST be self-healed to 0o770 by a fresh Listen(). This is the path
	// triggered when an operator forgets `docker volume rm` on upgrade.
	if err := os.Chmod(parent, 0o700); err != nil {
		t.Fatalf("Chmod parent to stale 0o700: %v", err)
	}
	srv2 := supervisor.NewServer(&fakeDriver{}, []string{"calibre"})
	socket2 := filepath.Join(parent, "supervisor2.sock")
	if err := srv2.Listen(socket2); err != nil {
		t.Fatalf("Listen on stale-perm parent: %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv2.Shutdown(shutdownCtx); err != nil {
			t.Logf("Shutdown srv2: %v", err)
		}
	})
	info, err := os.Stat(parent)
	if err != nil {
		t.Fatalf("Stat parent after self-heal: %v", err)
	}
	sockInfo2, err := os.Stat(socket2)
	if err != nil {
		t.Fatalf("Stat second socket after self-heal: %v", err)
	}
	logSocketPermissionDiagnostics(t, "after-self-heal", parent, socket2, info, sockInfo2)
	if got := info.Mode().Perm(); got != 0o770 {
		t.Fatalf("parent dir mode after self-heal = %#o, want %#o (Listen must Chmod unconditionally)", got, 0o770)
	}
	if got := sockInfo2.Mode().Perm(); got != 0o660 {
		t.Fatalf("second socket mode after self-heal = %#o, want %#o (runtime-gid group must read+write)", got, 0o660)
	}
}

func TestServer_ListenRejectsTwice(t *testing.T) {
	t.Parallel()
	driver := &fakeDriver{}
	srv := supervisor.NewServer(driver, []string{"calibre"})
	socket := testutil.TempUnixSocketPath(t, "supervisor.sock")
	if err := srv.Listen(socket); err != nil {
		t.Fatalf("Listen: %v", err)
	}
	if err := srv.Listen(socket); err == nil {
		t.Fatalf("expected error on second Listen")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		t.Logf("Shutdown: %v", err)
	}
}

func TestServer_AllowedDepIDsReturnsSorted(t *testing.T) {
	t.Parallel()
	srv := supervisor.NewServer(&fakeDriver{}, []string{"ollama", "calibre", ""})
	got := srv.AllowedDepIDs()
	want := []string{"calibre", "ollama"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

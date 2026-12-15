// Package supervisor contains both the client used by lit-ledger to talk to
// the lit-ledger-supervisor sidecar, and the server-side dispatcher and
// Docker driver hosted inside the supervisor binary.
//
// Process topology (see plan: Phase 4 / Feature 3):
//
//	┌──────────────────────────┐  unix socket  ┌──────────────────────────┐
//	│ lit-ledger (no socket)   │ ─── narrow ──▶│ lit-ledger-supervisor     │
//	│  user: appuser            │      RPC     │ user: root (or socket gid)│
//	│  docker socket: NO        │              │ docker socket: YES        │
//	└──────────────────────────┘              └──────────────────────────┘
//
// The unix socket lives at /run/lit-ledger/supervisor.sock with mode 0660,
// group-owned by the runtime gid; both containers join that gid. There is
// no token-based authn — process boundaries plus filesystem permissions are
// the auth surface.
package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor/proto"
)

// DefaultSocketPath is the canonical filesystem location of the supervisor
// unix socket. cmd/supervisor and lit-ledger both read SUPERVISOR_SOCKET_PATH
// (falling back to this constant) so the value can be remapped in tests.
const DefaultSocketPath = "/run/lit-ledger/supervisor.sock"

// DefaultTimeout bounds a single RPC round-trip. Supervisor operations like
// pulling an image can take longer than this; callers that need a longer
// budget construct a Client with NewClient(..., longerTimeout).
const DefaultTimeout = 30 * time.Second

// reachableTimeout caps the Reachable() probe so a wedged supervisor cannot
// stall the UI banner. Per the plan: "returns within ~500ms".
const reachableTimeout = 500 * time.Millisecond

// Client is the lit-ledger-side handle to the supervisor RPC. It is safe
// for concurrent use; the underlying http.Client and unix-socket transport
// are shared.
type Client struct {
	socketPath string
	httpClient *http.Client
	timeout    time.Duration
}

// NewClient constructs a Client that POSTs JSON over a unix socket. The
// per-call timeout defaults to DefaultTimeout when timeout <= 0 so callers
// cannot accidentally configure a zero-deadline client.
func NewClient(socketPath string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}

	transport := &http.Transport{
		// HTTP-over-unix-socket: dialer ignores the synthetic Host: header
		// and connects to the configured socket path instead. Round-trip
		// timeouts are enforced via context.WithTimeout in each method,
		// not via Transport.IdleConnTimeout, so a slow handshake on a
		// reused connection still gets cancelled.
		//
		// Cancellation note: a canceled client request cancels the
		// supervisor's docker operation transitively via r.Context() on
		// the server side. ResponseHeaderTimeout is the BACKSTOP that
		// trips when the supervisor never even starts writing a response
		// (e.g. driver wedge); the per-request context still wins for
		// any operation that does receive headers in time.
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socketPath)
		},
		// We keep a small pool so concurrent EnsureRunning / Status
		// callers don't serialize behind one socket conn.
		MaxIdleConns:          4,
		IdleConnTimeout:       60 * time.Second,
		ResponseHeaderTimeout: timeout,
	}

	return &Client{
		socketPath: socketPath,
		httpClient: &http.Client{Transport: transport},
		timeout:    timeout,
	}
}

// Ensure asks the supervisor to start depID if it is not already running.
// Idempotent.
func (c *Client) Ensure(ctx context.Context, depID string) (proto.Response, error) {
	return c.do(ctx, proto.Request{Action: proto.ActionEnsure, DepID: depID})
}

// Stop asks the supervisor to gracefully stop depID.
func (c *Client) Stop(ctx context.Context, depID string) (proto.Response, error) {
	return c.do(ctx, proto.Request{Action: proto.ActionStop, DepID: depID})
}

// Restart asks the supervisor to restart depID.
func (c *Client) Restart(ctx context.Context, depID string) (proto.Response, error) {
	return c.do(ctx, proto.Request{Action: proto.ActionRestart, DepID: depID})
}

// Status asks the supervisor to report depID's running state without changing
// it.
func (c *Client) Status(ctx context.Context, depID string) (proto.Response, error) {
	return c.do(ctx, proto.Request{Action: proto.ActionStatus, DepID: depID})
}

// Reachable returns true iff the supervisor responds 200 to GET /health
// within reachableTimeout. It is meant for fast UI banners and wizard
// pre-flights; an unreachable supervisor is reported as "false" rather than
// surfacing the underlying error so callers can fall back gracefully.
func (c *Client) Reachable(ctx context.Context) bool {
	probeCtx, cancel := context.WithTimeout(ctx, reachableTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://supervisor/health", nil)
	if err != nil {
		return false
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

// do is the shared request path. It enforces the per-call timeout, encodes
// the Request, decodes the Response, and wraps every failure with the action
// + depID for log greppability.
func (c *Client) do(ctx context.Context, req proto.Request) (proto.Response, error) {
	if err := req.Validate(); err != nil {
		return proto.Response{}, fmt.Errorf("supervisor RPC %s/%s: %w", req.Action, req.DepID, err)
	}

	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	body, err := json.Marshal(req)
	if err != nil {
		return proto.Response{}, fmt.Errorf("supervisor RPC %s/%s: encoding request: %w", req.Action, req.DepID, err)
	}

	httpReq, err := http.NewRequestWithContext(callCtx, http.MethodPost, "http://supervisor/rpc", bytes.NewReader(body))
	if err != nil {
		return proto.Response{}, fmt.Errorf("supervisor RPC %s/%s: building request: %w", req.Action, req.DepID, err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return proto.Response{}, fmt.Errorf("supervisor RPC %s/%s: %w", req.Action, req.DepID, err)
	}
	defer func() { _ = httpResp.Body.Close() }()

	respBody, readErr := io.ReadAll(httpResp.Body)
	if readErr != nil {
		return proto.Response{}, fmt.Errorf("supervisor RPC %s/%s: reading response: %w", req.Action, req.DepID, readErr)
	}

	switch httpResp.StatusCode {
	case http.StatusOK:
		var out proto.Response
		if err := json.Unmarshal(respBody, &out); err != nil {
			return proto.Response{}, fmt.Errorf("supervisor RPC %s/%s: decoding response: %w", req.Action, req.DepID, err)
		}
		return out, nil
	case http.StatusBadRequest, http.StatusServiceUnavailable:
		// Supervisor returned a structured error response; decode it so the
		// caller can show Error to the user without a second round trip.
		var out proto.Response
		if err := json.Unmarshal(respBody, &out); err == nil && out.Error != "" {
			return out, fmt.Errorf("supervisor RPC %s/%s: %w", req.Action, req.DepID, errors.New(out.Error))
		}
		return proto.Response{}, fmt.Errorf("supervisor RPC %s/%s: HTTP %d: %q", req.Action, req.DepID, httpResp.StatusCode, string(respBody))
	default:
		return proto.Response{}, fmt.Errorf("supervisor RPC %s/%s: unexpected HTTP %d: %q", req.Action, req.DepID, httpResp.StatusCode, string(respBody))
	}
}

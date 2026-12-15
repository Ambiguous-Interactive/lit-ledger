package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor/proto"
)

// socketPerms is the canonical mode for the supervisor unix socket.
// chmod 0660, group-owned by the runtime gid, is the auth surface — both
// containers join that gid; anyone else on the host cannot reach it.
const socketPerms os.FileMode = 0o660

// Driver is the supervisor-side abstraction over the container runtime. The
// production implementation is DockerDriver in dockerdriver.go; the unit tests
// supply a fake. Returning a structured error from the four methods is
// preferable to setting Error in a Response: the server is responsible for
// translating driver failures into HTTP status codes consistently.
type Driver interface {
	// Ensure starts depID if it isn't already running. Idempotent.
	Ensure(ctx context.Context, depID string) (running bool, version, endpoint string, err error)
	// Stop gracefully stops depID. No-op if it isn't running.
	Stop(ctx context.Context, depID string) error
	// Restart restarts depID.
	Restart(ctx context.Context, depID string) error
	// Status reports depID's running state without changing it.
	Status(ctx context.Context, depID string) (running bool, version, endpoint string, err error)
	// Ping reports whether the underlying container runtime is reachable.
	// Used by /health to fail fast when docker is unreachable; the
	// implementation should be cheap (a single round trip) and respect the
	// caller's context deadline.
	Ping(ctx context.Context) error
}

// maxRPCBodyBytes caps the JSON body the server will accept on /rpc. The
// canonical Request is two short strings so 4KB is comfortably above any
// legitimate payload. Larger bodies are rejected before the JSON decoder
// even sees them — this is the cheapest defense against a misbehaving or
// malicious lit-ledger trying to OOM the supervisor.
const maxRPCBodyBytes = 4096

// healthPingTimeout bounds the docker daemon ping issued from /health. If
// docker doesn't answer in this much time we report unhealthy; making this
// shorter means a faster signal to operators when the daemon is wedged.
const healthPingTimeout = 250 * time.Millisecond

// SocketDirChmodPolicy controls how Listen handles permission errors from the
// parent socket-dir chmod step.
type SocketDirChmodPolicy uint8

const (
	// SocketDirChmodPolicyStrict is the default and fails startup on any parent
	// socket-dir chmod error.
	SocketDirChmodPolicyStrict SocketDirChmodPolicy = iota
	// SocketDirChmodPolicyRelaxed allows continuing only when the parent
	// socket-dir chmod fails with a permission error.
	SocketDirChmodPolicyRelaxed
)

// ServerConfig controls optional supervisor server behavior. Zero values keep
// historical behavior.
type ServerConfig struct {
	SocketDirChmodPolicy SocketDirChmodPolicy

	chmodFn func(path string, mode os.FileMode) error
}

// Server hosts the unix-socket HTTP endpoint that lit-ledger talks to. Only
// POST /rpc and GET /health are exposed; every other path returns 404.
type Server struct {
	driver        Driver
	allowedDepIDs map[string]struct{}
	logger        *slog.Logger

	socketDirChmodPolicy SocketDirChmodPolicy
	chmodFn              func(path string, mode os.FileMode) error

	mu       sync.Mutex
	listener net.Listener
	httpSrv  *http.Server
	addr     string
}

// SetLogger overrides the default no-op logger. Pass nil to leave the
// existing logger in place.
func (s *Server) SetLogger(logger *slog.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

// NewServer wires a Driver and the DepID allowlist together. The allowed
// slice MUST be the supervisor's authoritative set; an empty allowlist means
// every Ensure/Stop/Restart/Status request is rejected with HTTP 400.
func NewServer(driver Driver, allowed []string) *Server {
	return NewServerWithConfig(driver, allowed, ServerConfig{})
}

// NewServerWithConfig wires a Driver and the DepID allowlist with optional
// behavior overrides.
func NewServerWithConfig(driver Driver, allowed []string, cfg ServerConfig) *Server {
	allowSet := make(map[string]struct{}, len(allowed))
	for _, id := range allowed {
		if id == "" {
			continue
		}
		allowSet[id] = struct{}{}
	}
	chmodFn := cfg.chmodFn
	if chmodFn == nil {
		chmodFn = os.Chmod
	}
	return &Server{
		driver:               driver,
		allowedDepIDs:        allowSet,
		logger:               slog.New(slog.NewTextHandler(io.Discard, nil)),
		socketDirChmodPolicy: cfg.SocketDirChmodPolicy,
		chmodFn:              chmodFn,
	}
}

// Listen creates the unix socket at socketPath with mode 0660, removing any
// stale file that might have survived a prior crash. Listen MUST be called
// before Serve. Callers that want a deterministic test harness can pass an
// in-memory listener via ServeListener instead.
func (s *Server) Listen(socketPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.listener != nil {
		return errors.New("supervisor: Listen called twice")
	}

	if socketPath == "" {
		return errors.New("supervisor: empty socket path")
	}

	// Stale-socket cleanup: a unix socket left behind by a hard kill blocks
	// net.Listen("unix", ...) with EADDRINUSE. Remove only if it is in fact
	// a socket — never a regular file (defense in depth: avoid ever rming a
	// user's data).
	if info, err := os.Lstat(socketPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("supervisor: refusing to remove non-socket file %q", socketPath)
		}
		if err := os.Remove(socketPath); err != nil {
			return fmt.Errorf("supervisor: removing stale socket %q: %w", socketPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("supervisor: stat socket %q: %w", socketPath, err)
	}

	// Symlink-attack guard (defense in depth). Phase 8 owns dir creation
	// inside the supervisor container, so the parent dir SHOULD already
	// exist as a real directory; if it's a symlink an attacker may have
	// pre-staged the parent to redirect MkdirAll into a privileged path.
	parentDir := filepath.Dir(socketPath)
	if info, err := os.Lstat(parentDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("supervisor: refusing to create socket under symlinked parent %q", parentDir)
		}
	}

	// Group-traversable parent dir: the supervisor socket dir is 0o770 so
	// the runtime-gid group can traverse and dial. The supervisor user owns
	// the directory; the main image's appuser is a supplementary member of
	// the same RUNTIME_GID group (see docker/Dockerfile, docker/Dockerfile.supervisor)
	// and reaches the 0o660 socket file via that group bit.
	//
	// MkdirAll only sets permissions on directories it CREATES; it leaves
	// existing dirs untouched. The follow-up Chmod is unconditional and
	// load-bearing for idempotency: if a stale supervisor-socket volume
	// from an older build (where the dir was created as 0o700) survives a
	// `docker volume rm` miss, the supervisor self-heals the perms here so
	// the cross-container gid contract holds across volume resets. In
	// relaxed policy mode we continue only on permission errors from this
	// parent-dir chmod step.
	//#nosec G301 -- 0o770 is intentional: socket dir is shared with appuser via supplementary RUNTIME_GID group membership (see docker/Dockerfile{,.supervisor}); 0o750 would break cross-container dial
	if err := os.MkdirAll(parentDir, 0o770); err != nil {
		return fmt.Errorf("supervisor: ensuring socket dir for %q: %w", socketPath, err)
	}
	if err := s.chmodFn(parentDir, 0o770); err != nil {
		if s.socketDirChmodPolicy == SocketDirChmodPolicyRelaxed && (errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)) {
			s.logger.Warn(
				"supervisor: continuing after parent socket-dir chmod permission error (relaxed policy)",
				slog.String("dir", parentDir),
				slog.Any("err", err),
			)
		} else {
			return fmt.Errorf("supervisor: chmod socket dir %q: %w", parentDir, err)
		}
	}

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("supervisor: listening on %q: %w", socketPath, err)
	}

	if err := s.chmodFn(socketPath, socketPerms); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath)
		return fmt.Errorf("supervisor: chmod %q: %w", socketPath, err)
	}

	s.listener = listener
	s.addr = socketPath
	return nil
}

// Serve blocks serving HTTP on the listener established by Listen. Returns
// http.ErrServerClosed after Shutdown.
func (s *Server) Serve() error {
	s.mu.Lock()
	if s.listener == nil {
		s.mu.Unlock()
		return errors.New("supervisor: Serve called before Listen")
	}
	if s.httpSrv != nil {
		s.mu.Unlock()
		return errors.New("supervisor: Serve called twice")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/rpc", s.handleRPC)
	mux.HandleFunc("/health", s.handleHealth)

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		// MaxHeaderBytes hardens against pathologically large header
		// payloads; the canonical request has only Content-Type, so 4KB is
		// generous. Combined with http.MaxBytesReader on the body in
		// handleRPC, the supervisor caps total per-request memory usage.
		MaxHeaderBytes: 4096,
	}
	listener := s.listener
	s.mu.Unlock()

	return s.httpSrv.Serve(listener)
}

// Shutdown gracefully stops the HTTP server and removes the unix socket file.
// Safe to call multiple times.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpSrv
	addr := s.addr
	s.mu.Unlock()

	var shutdownErr error
	if srv != nil {
		if err := srv.Shutdown(ctx); err != nil {
			shutdownErr = fmt.Errorf("supervisor: http shutdown: %w", err)
		}
	}
	if addr != "" {
		if err := os.Remove(addr); err != nil && !errors.Is(err, os.ErrNotExist) {
			rmErr := fmt.Errorf("supervisor: removing socket %q: %w", addr, err)
			if shutdownErr == nil {
				shutdownErr = rmErr
			} else {
				shutdownErr = errors.Join(shutdownErr, rmErr)
			}
		}
	}
	return shutdownErr
}

// AllowedDepIDs returns the configured allowlist as a sorted, defensively
// copied slice. Used by tests and by the cmd/supervisor startup banner.
func (s *Server) AllowedDepIDs() []string {
	out := make([]string, 0, len(s.allowedDepIDs))
	for id := range s.allowedDepIDs {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Probe the underlying driver. /health that returns 200 unconditionally
	// would tell lit-ledger's UI banner "we're up" while docker.sock is
	// gone — making the wizard unable to surface the real problem. Use a
	// short deadline (healthPingTimeout) so a wedged daemon doesn't stall
	// the probe. Errors here are intentionally NOT bubbled into the
	// response body (no stack traces, no daemon paths) — only the status
	// code differentiates healthy from unhealthy.
	pingCtx, cancel := context.WithTimeout(r.Context(), healthPingTimeout)
	defer cancel()
	if err := s.driver.Ping(pingCtx); err != nil {
		s.logger.Warn("supervisor: /health driver ping failed", slog.Any("err", err))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("driver unreachable"))
		}
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = w.Write([]byte("ok"))
	}
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		s.writeError(w, http.StatusMethodNotAllowed, "method not allowed", "", "")
		return
	}

	// http.MaxBytesReader caps the read at maxRPCBodyBytes and surfaces
	// any over-limit read as a *http.MaxBytesError on Decode below. The
	// canonical request is two short JSON strings; anything larger is
	// either a bug or a memory-exhaustion attack.
	r.Body = http.MaxBytesReader(w, r.Body, maxRPCBodyBytes)

	var req proto.Request
	dec := json.NewDecoder(r.Body)
	// DisallowUnknownFields is critical for the security boundary: the
	// supervisor MUST refuse smuggled extra fields (e.g. an attacker
	// adding "imagePath": "/etc/shadow" hoping a future server reads it).
	// rpc_contract_test.go has an AST assertion that this call exists
	// inside handleRPC; do not move or rename without updating the test.
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		// Sanitize: log the raw error server-side (where ops can debug),
		// but show the caller a generic message. The raw err can include
		// fragments of the request body (e.g. "json: unknown field
		// \"<smuggled-secret>\""), which we never want to echo back.
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			s.logger.Warn("supervisor: rejecting oversized request body", slog.Any("err", err))
			s.writeError(w, http.StatusRequestEntityTooLarge, "request body too large", "", "")
			return
		}
		s.logger.Warn("supervisor: rejecting malformed request", slog.Any("err", err))
		s.writeError(w, http.StatusBadRequest, "request body could not be parsed", "", "")
		return
	}

	if err := req.Validate(); err != nil {
		s.logger.Warn("supervisor: rejecting request",
			slog.String("action", string(req.Action)),
			slog.String("dep_id", req.DepID),
			slog.Any("err", err),
		)
		s.writeError(w, http.StatusBadRequest, err.Error(), string(req.Action), req.DepID)
		return
	}

	if _, allowed := s.allowedDepIDs[req.DepID]; !allowed {
		s.logger.Warn("supervisor: rejecting unknown depId",
			slog.String("action", string(req.Action)),
			slog.String("dep_id", req.DepID),
		)
		s.writeError(w, http.StatusBadRequest, fmt.Sprintf("depId %q is not allowlisted", req.DepID), string(req.Action), req.DepID)
		return
	}

	s.logger.Info("supervisor: dispatching",
		slog.String("action", string(req.Action)),
		slog.String("dep_id", req.DepID),
	)

	// Server-side dispatch is the canonical place where new Actions get
	// hooked in. The rpc_contract_test.go AST scan asserts this switch
	// covers exactly proto.AllActions and nothing else.
	switch req.Action {
	case proto.ActionEnsure:
		s.dispatchEnsureLike(w, r.Context(), req, s.driver.Ensure)
	case proto.ActionStatus:
		s.dispatchEnsureLike(w, r.Context(), req, s.driver.Status)
	case proto.ActionStop:
		s.dispatchVoid(w, r.Context(), req, s.driver.Stop)
	case proto.ActionRestart:
		s.dispatchVoid(w, r.Context(), req, s.driver.Restart)
	default:
		// Unreachable given Validate(), but defense in depth for future
		// refactors that add an Action to AllActions but forget the
		// handler arm. The contract test catches this at compile-time
		// for the test binary; this catches it at runtime for prod.
		s.logger.Warn("supervisor: dispatch fell through",
			slog.String("action", string(req.Action)),
			slog.String("dep_id", req.DepID),
		)
		s.writeError(w, http.StatusBadRequest, "action has no handler", string(req.Action), req.DepID)
	}
}

type ensureLikeFunc func(ctx context.Context, depID string) (running bool, version, endpoint string, err error)

type voidFunc func(ctx context.Context, depID string) error

func (s *Server) dispatchEnsureLike(w http.ResponseWriter, ctx context.Context, req proto.Request, fn ensureLikeFunc) {
	running, version, endpoint, err := fn(ctx, req.DepID)
	if err != nil {
		// The driver error is already sanitized at construction time
		// (we wrap with %w from a known-good string template). Surface
		// the message to lit-ledger because the operator needs it for
		// the wizard's diagnostic banner; the raw err goes to the log
		// only via its sanitized form below (no request body fragments).
		s.logger.Error("supervisor: driver error",
			slog.String("action", string(req.Action)),
			slog.String("dep_id", req.DepID),
			slog.Any("err", err),
		)
		s.writeError(w, http.StatusServiceUnavailable, err.Error(), string(req.Action), req.DepID)
		return
	}
	s.writeJSON(w, http.StatusOK, proto.Response{
		Running:  running,
		Version:  version,
		Endpoint: endpoint,
	})
}

func (s *Server) dispatchVoid(w http.ResponseWriter, ctx context.Context, req proto.Request, fn voidFunc) {
	if err := fn(ctx, req.DepID); err != nil {
		s.logger.Error("supervisor: driver error",
			slog.String("action", string(req.Action)),
			slog.String("dep_id", req.DepID),
			slog.Any("err", err),
		)
		s.writeError(w, http.StatusServiceUnavailable, err.Error(), string(req.Action), req.DepID)
		return
	}
	s.writeJSON(w, http.StatusOK, proto.Response{})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload proto.Response) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		s.logger.Error("supervisor: encoding response", slog.Any("err", err))
	}
}

// writeError shapes a proto.Response with Error populated and writes it with
// the given HTTP status code. Action and depID are logged with %q (rule #16).
func (s *Server) writeError(w http.ResponseWriter, status int, message, action, depID string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(proto.Response{Error: message}); err != nil {
		s.logger.Error("supervisor: encoding error response",
			slog.String("action", action),
			slog.String("dep_id", depID),
			slog.Any("err", err),
		)
	}
}

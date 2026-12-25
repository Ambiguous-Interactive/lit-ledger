// Package main is the entrypoint for the lit-ledger-supervisor sidecar.
//
// The supervisor owns Docker daemon access on behalf of the lit-ledger main
// process. lit-ledger talks to it over a unix socket via the narrow RPC
// defined in internal/supervisor/proto. Per the security design (see
// .llm/skills/supervisor-rpc-contract/SKILL.md, once Phase 4 lands the skill):
//
//   - The supervisor binary runs in its own container that mounts
//     /var/run/docker.sock; the lit-ledger image MUST NOT mount it.
//   - The unix socket at /run/lit-ledger/supervisor.sock is chmod 0660
//     and group-owned by the runtime gid; both containers join that gid.
//   - There is no token-based authn — process boundaries plus filesystem
//     permissions are the auth surface.
//
// Required environment variables (production docker-compose.yml /
// docker-compose.dev-deps.yml set these):
//
//   - SUPERVISOR_SOCKET_PATH               (default: /run/lit-ledger/supervisor.sock)
//   - SUPERVISOR_IMAGE_CALIBRE             (default: linuxserver/calibre:9.20.0)
//   - SUPERVISOR_IMAGE_OLLAMA              (default: ollama/ollama:0.40.25)
//   - SUPERVISOR_CALIBRE_CONFIG_HOST_PATH  (REQUIRED — host filesystem path the
//     calibre dep container should bind-mount; the supervisor forwards this
//     to the host docker daemon, never reads it itself)
//   - SUPERVISOR_OLLAMA_STORAGE_MODE       (default: bind; bind|volume)
//   - SUPERVISOR_OLLAMA_DATA_HOST_PATH     (REQUIRED in bind mode — host
//     filesystem path the ollama dep container should bind-mount; same semantics)
//   - SUPERVISOR_OLLAMA_DATA_VOLUME_NAME   (default: ollama-data; used in volume mode)
//   - SUPERVISOR_NETWORK_NAME              (default: lit-ledger-deps)
//   - SUPERVISOR_SOCKET_DIR_CHMOD_POLICY (default: strict; strict|relaxed)
//
// HARD CUTOVER: the *_HOST_PATH variants are the only accepted form. The
// previous SUPERVISOR_CALIBRE_LIBRARY_PATH / SUPERVISOR_OLLAMA_DATA_PATH
// names referenced the supervisor's in-container view, which the host
// docker daemon could not resolve; they are no longer recognised. The
// supervisor will fail at startup with a remediation hint if either
// *_HOST_PATH env is unset or points at /var/lib/lit-ledger/.
//
// Security invariant: docker/Dockerfile.supervisor runs this binary as a
// non-root `supervisor` user in the host docker gid plus shared runtime
// gid, so docker.sock access does not require uid 0. See
// .llm/skills/supervisor-rpc-contract/SKILL.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor"
)

const (
	defaultSocketPath       = "/run/lit-ledger/supervisor.sock"
	shutdownTimeout         = 10 * time.Second
	socketDirChmodPolicyEnv = "SUPERVISOR_SOCKET_DIR_CHMOD_POLICY"
	// pingTimeout bounds the startup ping so a wedged daemon doesn't keep
	// the supervisor stuck in "starting up" forever. 1s is generous; the
	// docker SDK ping is a single round trip on a unix socket.
	pingTimeout = 1 * time.Second
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("supervisor: %v", err)
	}
}

func parseSocketDirChmodPolicy(raw string) (supervisor.SocketDirChmodPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "strict":
		return supervisor.SocketDirChmodPolicyStrict, nil
	case "relaxed":
		return supervisor.SocketDirChmodPolicyRelaxed, nil
	default:
		return supervisor.SocketDirChmodPolicyStrict, fmt.Errorf(
			"invalid %s=%q: must be strict or relaxed",
			socketDirChmodPolicyEnv,
			raw,
		)
	}
}

// supervisorEnvKeys enumerates every SUPERVISOR_* env var the supervisor
// honours at startup. Logging the resolved values up front makes a
// misconfigured operator's life easier: a single grep of the container
// logs reveals whether the env reached the binary, and whether it points
// at the path the operator intended. The HOST_PATH variants are
// load-bearing post-cutover (defaultServiceSpecs refuses to start when
// they are unset) so an "unset" line in this log is the actionable
// signal. Keep this list in sync with defaultServiceSpecs and
// parseSocketDirChmodPolicy.
var supervisorEnvKeys = []string{
	"SUPERVISOR_SOCKET_PATH",
	"SUPERVISOR_SOCKET_DIR_CHMOD_POLICY",
	"SUPERVISOR_NETWORK_NAME",
	"SUPERVISOR_IMAGE_CALIBRE",
	"SUPERVISOR_IMAGE_OLLAMA",
	"SUPERVISOR_CALIBRE_CONFIG_HOST_PATH",
	"SUPERVISOR_OLLAMA_STORAGE_MODE",
	"SUPERVISOR_OLLAMA_DATA_HOST_PATH",
	"SUPERVISOR_OLLAMA_DATA_VOLUME_NAME",
}

// logSupervisorEnv emits one structured log line per env var the
// supervisor honours, prefixed with "supervisor.env" so an operator can
// filter container logs cleanly. Empty values are surfaced as "<unset>"
// rather than the zero string so a missing required var is unambiguous.
func logSupervisorEnv(logger *slog.Logger) {
	for _, key := range supervisorEnvKeys {
		val := os.Getenv(key)
		if val == "" {
			val = "<unset>"
		}
		logger.Info("supervisor.env", slog.String("key", key), slog.String("value", val))
	}
}

func run() error {
	startupLogger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	logSupervisorEnv(startupLogger)

	socketPath := defaultSocketPath
	if v := os.Getenv("SUPERVISOR_SOCKET_PATH"); v != "" {
		socketPath = v
	}

	socketDirChmodPolicy, err := parseSocketDirChmodPolicy(os.Getenv(socketDirChmodPolicyEnv))
	if err != nil {
		return err
	}

	driver, err := supervisor.NewDockerDriver()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := driver.Close(); cerr != nil {
			log.Printf("supervisor: closing docker client: %v", cerr)
		}
	}()

	// Fail-fast on a missing docker socket. NewDockerDriver only constructs
	// an SDK client; it does NOT open a connection. If the operator forgot
	// to mount /var/run/docker.sock into the supervisor container, every
	// RPC would fail at first use with a confusing "permission denied" or
	// "connection refused"; instead we bounce the supervisor up front with
	// a loud log line so the misconfiguration is obvious.
	pingCtx, pingCancel := context.WithTimeout(context.Background(), pingTimeout)
	defer pingCancel()
	if err := driver.Ping(pingCtx); err != nil {
		log.Printf("supervisor: docker daemon NOT REACHABLE: %v", err)
		log.Printf("supervisor: hint: did you mount /var/run/docker.sock into this container?")
		return err
	}

	allowed := driver.AllowedDepIDs()
	server := supervisor.NewServerWithConfig(driver, allowed, supervisor.ServerConfig{
		SocketDirChmodPolicy: socketDirChmodPolicy,
	})
	server.SetLogger(startupLogger)

	if err := server.Listen(socketPath); err != nil {
		return err
	}

	log.Printf("supervisor: listening on socket=%q allowed=%q", socketPath, allowed)

	// Mirror the graceful-shutdown pattern in cmd/server/main.go:52-237.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		if serveErr := server.Serve(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
	}()

	select {
	case <-ctx.Done():
		log.Printf("supervisor: shutdown signal received")
	case serveErr := <-errCh:
		// Best-effort cleanup before bubbling up.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			log.Printf("supervisor: shutdown after serve error: %v", shutdownErr)
		}
		return serveErr
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return err
	}
	return nil
}

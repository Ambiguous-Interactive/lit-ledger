// Package main is the entrypoint for the lit-ledger-supervisor sidecar.
//
// The supervisor owns Docker daemon access on behalf of the lit-ledger main
// process. lit-ledger talks to it over a unix socket via the narrow RPC
// defined in internal/supervisor/proto. Per the security design (see
// .llm/skills/supervisor-rpc-contract.md, once Phase 4 lands the skill):
//
//   - The supervisor binary runs in its own container that mounts
//     /var/run/docker.sock; the lit-ledger image MUST NOT mount it.
//   - The unix socket at /run/lit-ledger/supervisor.sock is chmod 0660
//     and group-owned by the runtime gid; both containers join that gid.
//   - There is no token-based authn — process boundaries plus filesystem
//     permissions are the auth surface.
//
// Required environment variables (Phase 8 / docker-compose.yml will set):
//
//   - SUPERVISOR_SOCKET_PATH           (default: /run/lit-ledger/supervisor.sock)
//   - SUPERVISOR_IMAGE_CALIBRE         (default: linuxserver/calibre:7.16.0)
//   - SUPERVISOR_IMAGE_OLLAMA          (default: ollama/ollama:0.1.48)
//   - SUPERVISOR_CALIBRE_LIBRARY_PATH  (default: /var/lib/lit-ledger/calibre-libraries)
//   - SUPERVISOR_OLLAMA_DATA_PATH      (default: /var/lib/lit-ledger/ollama)
//   - SUPERVISOR_NETWORK_NAME          (default: lit-ledger-deps)
//
// Security invariant: docker/Dockerfile.supervisor runs this binary as a
// non-root `supervisor` user in the host docker gid plus shared runtime
// gid, so docker.sock access does not require uid 0. See
// .llm/skills/supervisor-rpc-contract.md.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wallstop/lit-ledger/internal/supervisor"
)

const (
	defaultSocketPath = "/run/lit-ledger/supervisor.sock"
	shutdownTimeout   = 10 * time.Second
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

func run() error {
	socketPath := defaultSocketPath
	if v := os.Getenv("SUPERVISOR_SOCKET_PATH"); v != "" {
		socketPath = v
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
	server := supervisor.NewServer(driver, allowed)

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

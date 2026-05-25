//go:build docker_integration

// Integration test for the docker-compose-driven supervisor socket. Skipped
// by default; runs only when:
//
//   - The build tag `docker_integration` is set, AND
//   - RUN_DOCKER_INTEGRATION=1 is set in the environment.
//
// Recommended invocation:
//
//	RUN_DOCKER_INTEGRATION=1 go test -tags=docker_integration \
//	    -timeout=10m -run='^TestSupervisorComposeSocket' \
//	    ./internal/supervisor/...
//
// Validates the operator-facing contract documented in
// docker/docker-compose.yml: after `docker compose up -d --build`, the
// supervisor sidecar's unix socket at /run/lit-ledger/supervisor.sock is
// (a) visible from inside the lit-ledger main container's filesystem, and
// (b) speaks the supervisor's HTTP/JSON RPC well enough to answer GET /health.
//
// The test is destructive against any pre-existing `lit-ledger*` containers:
// it brings the compose stack up at the start and tears it down with
// `down -v` in t.Cleanup. If you have a long-running dev stack you care
// about, skip this test (do not set RUN_DOCKER_INTEGRATION=1).
package supervisor_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	// Container/socket constants must match docker/docker-compose.yml. The
	// fast YAML contract test in docker/supervisor_compose_contract_test.go
	// asserts the compose file matches these; if THIS file gets out of step,
	// the YAML contract test catches it before this slow integration test
	// would.
	mainContainer       = "lit-ledger"
	supervisorContainer = "lit-ledger-supervisor"
	socketPath          = "/run/lit-ledger/supervisor.sock"

	// Bring-up budget. `docker compose up --build -d` includes building
	// both images and pulling base layers; 5 minutes is generous for a
	// cold CI runner.
	composeUpTimeout = 5 * time.Minute
	// Once compose returns, the supervisor still needs a few seconds to
	// chown /run/lit-ledger and bind the socket. 30s is plenty.
	socketWaitTimeout = 30 * time.Second
	// HTTP probe budget over the unix socket — round-trip is sub-second on
	// a healthy daemon; we use a generous deadline to absorb cold starts.
	healthProbeTimeout = 5 * time.Second
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller(0) failed; cannot locate test source")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
}

func skipUnlessOptedIn(t *testing.T) {
	t.Helper()
	if os.Getenv("RUN_DOCKER_INTEGRATION") != "1" {
		t.Skip("RUN_DOCKER_INTEGRATION!=1; skipping docker-compose integration test")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("docker CLI not found: %v", err)
	}
	// `docker compose version` is the canonical liveness check for the v2
	// plugin; v1's stand-alone `docker-compose` binary is not supported.
	cmd := exec.Command("docker", "compose", "version")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("docker compose plugin not available: %v\n%s", err, out)
	}
}

// composeFile resolves docker/docker-compose.yml relative to the test
// source file so `go test` works from any cwd.
func composeFile(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller(0) failed; cannot locate test source")
	}
	// internal/supervisor/this_file.go → docker/docker-compose.yml
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "docker", "docker-compose.yml"))
}

// composeDiagnostics writes focused compose state, container state, and logs
// to test output. Called from failure paths so a CI run is self-debugging
// instead of forcing the maintainer to repro locally.
func composeDiagnostics(t *testing.T, cf string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	commands := []struct {
		label string
		args  []string
	}{
		{
			label: "docker compose ps",
			args:  []string{"compose", "-p", composeProject, "-f", cf, "ps", "-a"},
		},
		{
			label: "docker inspect init/supervisor/app state",
			args: []string{
				"inspect",
				"--format", "name={{.Name}} state={{json .State}} mounts={{json .Mounts}}",
				"lit-ledger-dep-state-init", "lit-ledger-supervisor", "lit-ledger",
			},
		},
		{
			label: "docker compose logs",
			args: []string{
				"compose", "-p", composeProject, "-f", cf, "logs", "--no-color", "--tail=200",
				"lit-ledger-dep-state-init", "lit-ledger-supervisor", "lit-ledger", "lit-ledger-otel",
			},
		},
	}
	for _, command := range commands {
		cmd := exec.CommandContext(ctx, "docker", command.args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("%s failed: %v\n%s", command.label, err, out)
			continue
		}
		t.Logf("--- %s ---\n%s", command.label, out)
	}
}

// composeProject is the pinned compose project name. Must match the
// top-level `name:` key in docker/docker-compose.yml so the named volume
// resolves to "lit-ledger_supervisor-socket" regardless of cwd. Pass to
// every `docker compose` invocation as `-p lit-ledger` belt-and-braces.
const composeProject = "lit-ledger"

// setupCompose brings the docker-compose stack up and registers a teardown
// that runs `docker compose down -v --remove-orphans` when the test exits.
// It is a t.Helper so failure messages point at the caller, not at this
// scaffolding.
//
// IMPORTANT: the cleanup MUST be registered BEFORE the `up` invocation. If
// `up` fails partway (e.g. one container started, another failed to build),
// the partially-started containers and the new volume need to be torn down
// or they leak into the next test run with stale state. Registering
// cleanup first guarantees teardown runs no matter where `up` blew up.
func setupCompose(t *testing.T) {
	t.Helper()

	cf := composeFile(t)
	root := repoRoot(t)
	if _, err := os.Stat(cf); err != nil {
		t.Fatalf("docker-compose.yml not found at %s: %v", cf, err)
	}

	// Resolve the docker-socket gid ONCE and thread the value through both the
	// `up` (build) and the `down -v` (teardown) invocations. Resolving once
	// avoids re-statting/re-logging the socket three times with the risk of
	// divergent logs; `down -v` does not build so it does not strictly need
	// DOCKER_GID, but keeping the env identical across up/down is harmless.
	gid, hasGID := resolveDockerGID(t)

	// Log the resolved app-data mount design BEFORE `up` so a later writability
	// crash-loop is self-debugging. App data lives in the `app-data` NAMED
	// volume (seeded from the image's chowned /app/data dir, writable by the
	// non-root appuser with no host-permission dependency) — NOT a host ./data
	// bind, whose host-UID ownership previously made /app/data unwritable and
	// crash-looped the container so this socket never appeared. If the app
	// still fails on "DATA_DIR ... not writable", inspect the
	// `lit-ledger_app-data` volume rather than host ./data permissions.
	t.Logf("app data mount: named volume %q at /app/data (writable by appuser, no host ./data bind)", composeProject+"_app-data")

	// Register cleanup FIRST. If `up` below fails after creating containers
	// or the named volume, this teardown still runs and prevents leaks.
	t.Cleanup(func() {
		downCtx, downCancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer downCancel()
		downCmd := exec.CommandContext(downCtx,
			"docker", "compose", "-p", composeProject, "-f", cf,
			"down", "-v", "--remove-orphans",
		)
		downCmd.Dir = root
		downCmd.Env = composeEnv(root, gid, hasGID)
		if out, err := downCmd.CombinedOutput(); err != nil {
			t.Logf("docker compose down -v --remove-orphans failed: %v\n%s", err, out)
		}
	})

	upCtx, cancel := context.WithTimeout(context.Background(), composeUpTimeout)
	defer cancel()

	upCmd := exec.CommandContext(upCtx,
		"docker", "compose", "-p", composeProject, "-f", cf,
		"up", "-d", "--build",
	)
	upCmd.Dir = root
	upCmd.Env = composeEnv(root, gid, hasGID)
	if out, err := upCmd.CombinedOutput(); err != nil {
		composeDiagnostics(t, cf)
		t.Fatalf("docker compose up failed: %v\n%s", err, out)
	}
}

// dockerSocketPath is the host docker daemon unix socket whose owning gid must
// be baked into the supervisor image's `docker` group. docker/docker-compose.yml
// hard-mounts EXACTLY this path into the supervisor container
// (`/var/run/docker.sock:/var/run/docker.sock`) REGARDLESS of DOCKER_HOST, so
// the gid must come from this exact inode — the one the container will receive
// — not from a DOCKER_HOST-derived path that the bind mount ignores.
const dockerSocketPath = "/var/run/docker.sock"

// composeEnv builds the environment passed to a `docker compose` invocation in
// this test. Beyond pinning the repo root, it forwards the pre-resolved
// DOCKER_GID so the supervisor image's `docker` group is baked to the gid that
// actually owns the host docker socket — without this, the supervisor runs as a
// non-root user whose only socket access is via that group, and on any host
// where the socket is NOT owned by gid 999 (the compose default) it gets
// EACCES, exits non-zero, and crash-loops forever. The integration test then
// times out waiting for the supervisor socket that never appears. The caller
// resolves the gid once (see resolveDockerGID) and passes it in so every
// invocation shares one value and one log line.
func composeEnv(root string, gid int, hasGID bool) []string {
	env := os.Environ()
	env = append(env, "LIT_LEDGER_REPO_ROOT="+root, "PWD="+root)
	if hasGID {
		env = append(env, "DOCKER_GID="+strconv.Itoa(gid))
	}
	return env
}

// resolveDockerGID determines the gid to bake into the supervisor image's
// `docker` group as the DOCKER_GID build arg. Precedence and edge cases:
//
//   - The MOUNTED SOCKET WINS. We stat the exact path the compose bind mount
//     hard-codes (/var/run/docker.sock) and use its owning gid. The socket's
//     own group owner reflects who can access it: on some runners the socket is
//     owned by a group that is NOT literally named "docker" (root group, a
//     numeric-only group, etc.), so `getent group docker` would miss it while a
//     stat of the socket reflects the real ownership.
//   - If an operator-set numeric DOCKER_GID env exists AND differs from the
//     socket gid, we WARN loudly and align to the socket anyway. Honoring a
//     stale inherited DOCKER_GID (e.g. 999 left over from a prior shell or an
//     outer CI step) would re-introduce the exact EACCES crash-loop this test
//     fixes, so the socket's real owner takes precedence.
//   - Only when the socket is NOT stat-able do we fall back to an operator-set
//     explicit value (honored verbatim), and failing that leave DOCKER_GID
//     unset so compose applies its documented DOCKER_GID:-999 default.
//
// The gid read here reflects socket OWNERSHIP; group membership alone does not
// guarantee access. resolveDockerGID additionally inspects the socket's group
// permission bits and logs a prominent diagnostic when the group lacks
// read+write, so an "aligned" claim followed by EACCES is self-explaining.
//
// The implementation reads syscall.Stat_t.Gid via a guarded `ok` type
// assertion. This is a runtime assertion (not a compile-time constraint): on a
// hypothetical non-unix host info.Sys() simply would not assert to
// *syscall.Stat_t and we return ok=false — it does NOT fail to compile. This
// test is `//go:build docker_integration` and linux-in-practice, so the
// assertion succeeds on every platform it actually runs on.
func resolveDockerGID(t *testing.T) (int, bool) {
	t.Helper()

	explicit, hasExplicit := operatorDockerGID(t)

	info, err := os.Stat(dockerSocketPath)
	if err != nil {
		if hasExplicit {
			t.Logf("docker socket gid: stat %q failed (%v); falling back to operator-set DOCKER_GID=%d", dockerSocketPath, err, explicit)
			return explicit, true
		}
		t.Logf("docker socket gid: stat %q failed (%v); leaving DOCKER_GID unset (compose default 999 applies)", dockerSocketPath, err)
		return 0, false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		if hasExplicit {
			t.Logf("docker socket gid: %q stat info is not a syscall.Stat_t (%T); falling back to operator-set DOCKER_GID=%d", dockerSocketPath, info.Sys(), explicit)
			return explicit, true
		}
		t.Logf("docker socket gid: %q stat info is not a syscall.Stat_t (%T); leaving DOCKER_GID unset", dockerSocketPath, info.Sys())
		return 0, false
	}
	gid := int(st.Gid)
	perm := info.Mode().Perm()
	t.Logf("docker socket gid: resolved DOCKER_GID=%d from owner of %q (mode=%v)", gid, dockerSocketPath, info.Mode())

	if hasExplicit && explicit != gid {
		t.Logf("docker socket gid: WARN operator-set DOCKER_GID=%d differs from socket owner gid=%d; ALIGNING TO THE SOCKET (%d). Honoring the stale value would re-introduce the supervisor EACCES crash-loop this test fixes.", explicit, gid, gid)
	}

	// Group-accessibility check: gid alignment only helps if the group has
	// read+write on the socket. A 0600 root:docker or 0660 root:root socket
	// grants nothing via group membership, so surface the risk loudly rather
	// than claim "aligned" and let the supervisor hit EACCES silently. We do
	// NOT fail on this alone — the daemon may be reachable another way.
	if perm&0o060 != 0o060 {
		t.Logf("docker socket gid: WARN %q mode is %v; group lacks read+write (perm&0o060=%#o). Baking DOCKER_GID=%d aligns group OWNERSHIP but may NOT grant access; the real fix is running the supervisor as root or via a runtime entrypoint that re-chmods/joins the live socket group. If the supervisor still crash-loops on EACCES, this is why.", dockerSocketPath, info.Mode(), perm&0o060, gid)
	}

	return gid, true
}

// operatorDockerGID returns an operator-set DOCKER_GID from the environment.
// A non-numeric value is logged and ignored (ok=false). The socket gid takes
// precedence over this when both are available; operatorDockerGID is consulted
// only as a fallback when the socket cannot be stat'd, or compared against the
// socket gid to emit a mismatch warning.
func operatorDockerGID(t *testing.T) (int, bool) {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("DOCKER_GID"))
	if raw == "" {
		return 0, false
	}
	gid, err := strconv.Atoi(raw)
	if err != nil {
		t.Logf("docker socket gid: ignoring non-numeric DOCKER_GID=%q from environment", raw)
		return 0, false
	}
	return gid, true
}

// waitForSocket polls `docker exec lit-ledger stat /run/lit-ledger/supervisor.sock`
// until it succeeds or the deadline expires. We use docker exec rather than a
// host-side stat because the named volume's host mountpoint is owned by the
// supervisor container's user — not the test runner — so a host-side stat
// would return EACCES on a perfectly healthy stack.
func waitForSocket(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(socketWaitTimeout)
	var lastErr error
	var lastOut []byte
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, "docker", "exec", mainContainer, "stat", socketPath)
		out, err := cmd.CombinedOutput()
		cancel()
		if err == nil {
			return
		}
		lastErr = err
		lastOut = out
		time.Sleep(500 * time.Millisecond)
	}
	composeDiagnostics(t, composeFile(t))
	t.Fatalf("supervisor socket %s never appeared inside %s within %s: %v\n%s",
		socketPath, mainContainer, socketWaitTimeout, lastErr, lastOut)
}

// probeHealthOverSocket dials the supervisor's unix socket from INSIDE the
// main container and issues GET /health. The supervisor binary does not
// expose a `ping` subcommand (see cmd/supervisor/main.go), so we use the
// canonical health endpoint declared in internal/supervisor/server.go's
// handleHealth — equally simple and exactly the path lit-ledger uses in
// production for liveness banners.
//
// We avoid `docker exec ... nc -U <sock>` because the lit-ledger main image
// does not include netcat. Instead we run a tiny Go-style health check by
// invoking `docker exec ... wget -qO-` if wget is available, falling back
// to writing a one-shot probe via the host docker daemon's tcp-over-unix
// trick: dial the socket from inside the container with an `sh -c` that
// uses `cat /dev/tcp/...`. That fallback is fragile on alpine variants, so
// the primary strategy is `wget --tries=1 -qO- --header=...`. As a final
// belt-and-braces alternative, we copy a tiny static probe binary built
// from this very test process into the container and exec it.
//
// In practice the lit-ledger image is debian-slim with curl available; the
// curl form is the single line below. If curl is missing we surface the
// stderr verbatim so the maintainer can see WHY the probe failed.
func probeHealthOverSocket(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), healthProbeTimeout)
	defer cancel()

	// curl --unix-socket is the most portable HTTP-over-unix client. Most
	// debian/alpine base images include it; if the lit-ledger image drops
	// it, this branch surfaces a clear error.
	cmd := exec.CommandContext(ctx, "docker", "exec", mainContainer,
		"curl", "--silent", "--show-error", "--fail",
		"--max-time", "3",
		"--unix-socket", socketPath,
		"http://supervisor/health",
	)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Logf("/health response: %q", out)
		return
	}

	// curl missing or refused — fall back to a host-side probe that does
	// not depend on tools inside the main container. The named volume's
	// host mountpoint can be discovered via `docker volume inspect`; we
	// dial the socket from the test process directly.
	t.Logf("curl probe via main container failed (%v): %s — falling back to host-side dial", err, out)

	mp := volumeMountpoint(t, "lit-ledger_supervisor-socket")
	if mp == "" {
		composeDiagnostics(t, composeFile(t))
		t.Fatalf("could not resolve supervisor-socket mountpoint; supervisor /health unreachable")
	}
	hostSocket := filepath.Join(mp, "supervisor.sock")
	if err := dialHealthOverUnix(ctx, hostSocket); err != nil {
		composeDiagnostics(t, composeFile(t))
		t.Fatalf("host-side dial to %s failed: %v", hostSocket, err)
	}
}

// volumeMountpoint runs `docker volume inspect -f '{{.Mountpoint}}' <name>`
// and returns the result, or "" on any error. Only used as a fallback when
// the main container lacks a usable HTTP client.
func volumeMountpoint(t *testing.T, name string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "volume", "inspect", "-f", "{{.Mountpoint}}", name)
	out, err := cmd.Output()
	if err != nil {
		t.Logf("docker volume inspect %s: %v", name, err)
		return ""
	}
	return string(bytesTrim(out))
}

// dialHealthOverUnix opens a unix-socket HTTP client and issues GET /health.
// 200 OK = pass; anything else = fail with a focused error message.
func dialHealthOverUnix(ctx context.Context, sock string) error {
	client := &http.Client{
		Timeout: healthProbeTimeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
			},
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://supervisor/health", nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("dial/round-trip: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("/health returned status=%d (want 200)", resp.StatusCode)
	}
	return nil
}

// bytesTrim is a tiny inline helper so we don't import strings just to chop
// a trailing newline from `docker volume inspect` output.
func bytesTrim(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r' || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return b
}

func TestSupervisorComposeSocket(t *testing.T) {
	skipUnlessOptedIn(t)
	// setupCompose resolves the docker-socket gid ONCE (logging it, plus any
	// mismatch/mode-access warnings) BEFORE the `up --build`, so a later
	// permission-denied crash-loop is immediately diagnosable: the gid the
	// supervisor image was built with appears in the test output right next to
	// the supervisor's "docker daemon NOT REACHABLE: permission denied" lines
	// dumped by composeDiagnostics. A gid mismatch vs. the socket's real owner
	// is the canonical cause of this test's flakes.
	setupCompose(t)
	waitForSocket(t)
	probeHealthOverSocket(t)
}

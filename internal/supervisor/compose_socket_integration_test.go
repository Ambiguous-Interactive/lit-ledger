//go:build docker_integration

// Integration test for the docker-compose-driven supervisor socket. Skipped
// by default; runs only when:
//
//   - The build tag `docker_integration` is set, AND
//   - RUN_DOCKER_INTEGRATION=1 is set in the environment.
//
// Run on a disposable Docker host and checkout:
//
//	RUN_DOCKER_INTEGRATION=1 bash scripts/run-supervisor-compose-ci.sh
//
// After `docker compose up -d --build`, the app serves GET /api/health and
// the app container can reach the supervisor through its shared Unix socket.
//
// The stack reuses the lit-ledger project name and repository-local state paths.
// Compose initialization can migrate local state, and cleanup removes project volumes.
package supervisor_test

import (
	"bytes"
	"context"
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
	// Compose returns after starting containers. Their HTTP listeners can
	// take longer to become ready, especially during database initialization.
	healthWaitTimeout = 30 * time.Second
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
		t.Fatalf("docker CLI not found: %v", err)
	}
	// `docker compose version` is the canonical liveness check for the v2
	// plugin; v1's stand-alone `docker-compose` binary is not supported.
	cmd := exec.Command("docker", "compose", "version")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("docker compose plugin not available: %v\n%s", err, out)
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

// waitForContainerHealth uses the app image's default user so a host-side
// success cannot hide missing socket permissions in the app container.
func waitForContainerHealth(t *testing.T, endpoint string, curlOptions ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), healthWaitTimeout)
	defer cancel()

	args := []string{"exec", mainContainer, "curl", "--silent", "--show-error", "--noproxy", "*",
		"--max-time", "3", "--write-out", "\n%{http_code}"}
	args = append(args, curlOptions...)
	args = append(args, endpoint)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	var lastOutput, lastStderr []byte
	var lastError error
	for ctx.Err() == nil {
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, "docker", args...)
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err == nil && bytes.HasSuffix(out, []byte("\n200")) {
			t.Logf("%s from inside %s is healthy: %q", endpoint, mainContainer, out)
			return
		}
		if ctx.Err() == nil {
			lastOutput, lastStderr, lastError = out, stderr.Bytes(), err
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	composeDiagnostics(t, composeFile(t))
	t.Fatalf("%s from inside %s did not return HTTP 200 within %s: last curl error=%v, stdout=%q, stderr=%q",
		endpoint, mainContainer, healthWaitTimeout, lastError, lastOutput, lastStderr)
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
	waitForContainerHealth(t, "http://127.0.0.1:8080/api/health")
	waitForContainerHealth(t, "http://supervisor/health", "--unix-socket", socketPath)
}

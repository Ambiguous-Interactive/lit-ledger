# Quick-Launch Dev Script

<!-- trigger: quick-launch, dev script, port finding, OSC-8, clickable URL, dev server, Vite proxy | Developer convenience scripts for local dev (NOT CI/CD or production) | Feature -->

## Trigger Keywords

quick-launch, dev script, port finding, OSC-8, clickable URL, dev
server, Vite proxy

## When to Use

Developer convenience scripts for local development. NOT for CI/CD
or production deployments.

## Mandatory Reliability Policy

Changes to `scripts/dev.sh`, `scripts/dev.ps1`, `scripts/dev.test.sh`,
or `web/vite.config.ts` MUST preserve this policy:

1. **Backend-first startup**: start backend, wait healthy, then start frontend.
2. **Fail-fast supervision**: if frontend exits unexpectedly, fail full script and cleanup.
3. **Health SLO policy**: cold start timeout 60s, warm start timeout 20s by default.
4. **Configurable timeout env vars**:
   `LIT_LEDGER_DEV_STARTUP_MODE` (`cold|warm`),
   `LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC`,
   `LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC`.
5. **FD preflight in Bash on Linux/macOS**:
   auto-raise soft `ulimit -n` when possible;
   fail with explicit remediation if still below target.
6. **Watcher resilience**: optional Vite polling must be opt-in via env flags;
   default behavior remains performant (non-polling).
7. **Test enforcement**: update behavior tests for any relevant behavior
   change (`scripts/dev.test.sh` for Bash, `scripts/dev.ps1.test.ps1`
   for PowerShell; shared behavior changes must update both suites).
8. **Inotify preflight on Linux**: detect constrained
   `max_user_instances` / `max_user_watches` and auto-engage
   `LIT_LEDGER_VITE_USE_POLLING=1` as a non-failing fallback. Honor user-set
   `LIT_LEDGER_VITE_USE_POLLING` only when its value is truthy by Vite's own
   interpretation (`1|true|yes`, case-insensitive); falsy literals
   (e.g. `0`, `false`) are overridden to `1` with a loud WARN naming
   the original value, because reliability beats stubborn obedience that
   crashes. Operator escape hatch: `LIT_LEDGER_DEV_AUTO_POLLING=0`.
9. **One-shot EMFILE/ENOSPC recovery**: on frontend watcher-error exit,
   restart exactly once with `LIT_LEDGER_VITE_USE_POLLING=1` (overriding any
   preset falsy user value with a loud WARN); fail fast if the restarted
   frontend also exits with watcher-error or any non-zero status.
   Operator escape hatch: `LIT_LEDGER_DEV_EMFILE_RESTART=0`.
10. **Supervisor parity (mandatory)**: `dev.sh` MUST keep the
    dependency-stack boundary honest. Either start the supervisor sidecar
    via `docker/docker-compose.dev-deps.yml` so the natively-running Go
    server can dial `${REPO_ROOT}/.dev/run/supervisor.sock` for auto-mode
    Calibre/Ollama, OR export `LIT_LEDGER_DEPS_DEV_FALLBACK=1` so the
    backend wiring (`internal/api/deps_wiring.go`) flips auto-mode dep
    resolution to external for the running process only (no settings
    persistence). Both modes are visible in the boot log; never let the
    script fall into a state where auto-mode is in force but no supervisor
    is running, because the resulting
    `dial unix … no such file or directory` error is precisely the bug
    this clause exists to prevent. CLI flags `--with-deps` / `--no-deps`
    are explicit overrides; `LIT_LEDGER_DEV_WITH_DEPS=1|true|yes` is the
    env fallback; auto-detect (via `docker info`) is the default. Dev bind-
    mount mode MUST set `SUPERVISOR_SOCKET_DIR_CHMOD_POLICY=relaxed` on the
    sidecar, while production keeps the strict default.
11. **Dependency host ports are dynamic unless explicit**: when launching
    the dev supervisor stack, `scripts/dev.sh` and
    `scripts/dev-deps-up.sh` MUST assign `SUPERVISOR_CALIBRE_HOST_PORT`
    and `SUPERVISOR_OLLAMA_HOST_PORT` with the same occupied-port skip
    discipline as the API/Vite ports before composing the stack. Caller-set
    values are honored after TCP-port validation; unset values start at
    Calibre `8181` / Ollama `11434` and increment when occupied. `OLLAMA_URL`
    MUST be derived from the selected Ollama port so a local host Ollama on
    `11434` cannot hijack managed-dev traffic.
12. **Container dev host-path contract**: when the dev launcher itself runs
    inside a container but talks to the host Docker daemon, it MUST NOT pass
    the in-container checkout path as a Docker bind source. Operators must
    set `LIT_LEDGER_DOCKER_HOST_REPO_ROOT` to the host filesystem path
    mounted at the container repo path; launchers fail before compose when
    this is missing.
13. **Dep state paths follow the permanent cutover**: dev launchers must
    create `data/calibre-config` and `.dev/state/ollama`, never revive
    `data/calibre-libraries` or repo-tracked `data/ollama` as defaults.
    `scripts/dep-state-init.sh` owns the one-time Calibre move and Ollama
    legacy import, rejects `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH`, and refuses
    ambiguous old+new populated state instead of guessing.
14. **Managed-dev dep startup is host-preflighted and fail-closed**:
    before compose, launchers must remove stale
    `managed-by=lit-ledger-supervisor` dep containers, run the host-side
    `scripts/dep-state-init.sh` preflight, and refuse startup if
    `docker compose config` cannot prove the rendered
    `SUPERVISOR_*_HOST_PATH` values match the launcher's expected host paths.
    Native-dev dep-state ownership auto-heal, if implemented, must stay
    bounded to one attempt per launch and only for the repo-path allowlist
    `data/calibre-config`, `data/calibre-config/Calibre Library`, and
    `.dev/state/ollama`. A short-lived Docker helper may be used only as a
    fallback for that same allowlist. Containerized-dev and
    production/standalone semantics stay non-mutating: surface failure
    reasons/remediations, do not silently `chown` arbitrary host paths or
    named volumes.

If these constraints cannot be maintained, stop and request user guidance.

---

## Port-Finding Idioms

### Bash (`scripts/dev.sh`)

Primary probe via `/dev/tcp/127.0.0.1/$port` connect test. Falls
back to `python3` socket-bind probe for environments where
`/dev/tcp` is disabled (e.g., some containers, zsh).

```bash
(echo >/dev/tcp/127.0.0.1/$port) 2>/dev/null  # returns 0 if occupied
```

```python
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
s.bind(('127.0.0.1', port))  # raises OSError if occupied
s.close()
```

Loop starts at the requested port, increments by 1, up to 100
attempts.

### PowerShell (`scripts/dev.ps1`)

```powershell
$listener = [System.Net.Sockets.TcpListener]::new(
    [System.Net.IPAddress]::Loopback, $port)
$listener.Start()   # throws if occupied
$listener.Stop()
```

**Why TcpListener bind is more reliable**: The `/dev/tcp` connect-probe
only detects ports with an active listener. A bind-probe (Python
fallback or TcpListener) catches ports in TIME_WAIT, SO_REUSEADDR
conflicts, or bound-but-not-listening states.

---

## Environment Variable Contract

| Variable              | Consumer                                 | Default | Purpose           |
| --------------------- | ---------------------------------------- | ------- | ----------------- |
| `PORT`                | Go backend (`internal/config/config.go`) | `8080`  | HTTP listen port  |
| `LIT_LEDGER_API_PORT` | Vite (`web/vite.config.ts`)              | `8080`  | Proxy target port |

The dev scripts set both variables to the same dynamically chosen
port so the Vite proxy always reaches the Go backend.

When supervisor-managed dev dependencies are enabled, the launchers also
export `SUPERVISOR_CALIBRE_HOST_PORT` and `SUPERVISOR_OLLAMA_HOST_PORT`
before invoking compose. Raw compose files retain documented defaults, but
operator launchers own occupied-port avoidance.

The same launch path now owns dep storage defaults: Calibre binds
`SUPERVISOR_CALIBRE_CONFIG_HOST_PATH=${LIT_LEDGER_REPO_ROOT}/data/calibre-config`
into `/config`, and Ollama defaults to
`SUPERVISOR_OLLAMA_STORAGE_MODE=bind` plus
`SUPERVISOR_OLLAMA_DATA_HOST_PATH=${LIT_LEDGER_REPO_ROOT}/.dev/state/ollama`.
The launcher must not silently accept the removed
`SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH` name.

For containerized dev using the host Docker daemon, `LIT_LEDGER_REPO_ROOT`
is the host root passed to compose. The in-container checkout path remains
the backend's local path for the supervisor socket; the two must refer to
the same bind-mounted workspace.

Dep-state ownership auto-heal does not run in this topology. Containerized-dev
launchers must diagnose host-path ownership drift without mutating the
host-resolved repo checkout, and must never target supervisor-internal
`/var/lib/lit-ledger/...` paths.

### Reliability knobs (`scripts/dev.sh`)

| Variable                                  | Default                                   | Purpose                                                 |
| ----------------------------------------- | ----------------------------------------- | ------------------------------------------------------- |
| `LIT_LEDGER_DEV_FD_SOFT_TARGET`           | `8192`                                    | Min soft `ulimit -n` for FD preflight                   |
| `LIT_LEDGER_DEV_STARTUP_MODE`             | `cold`                                    | Health-timeout profile (`cold`/`warm`)                  |
| `LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC`  | `60`                                      | Cold-profile health timeout                             |
| `LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC`  | `20`                                      | Warm-profile health timeout                             |
| `LIT_LEDGER_DEV_INOTIFY_INSTANCES_TARGET` | `256`                                     | Min `max_user_instances` for native watching            |
| `LIT_LEDGER_DEV_INOTIFY_WATCHES_TARGET`   | `16384`                                   | Min `max_user_watches` for native watching              |
| `LIT_LEDGER_DEV_INOTIFY_INSTANCES_PATH`   | `/proc/sys/fs/inotify/max_user_instances` | Test override hook                                      |
| `LIT_LEDGER_DEV_INOTIFY_WATCHES_PATH`     | `/proc/sys/fs/inotify/max_user_watches`   | Test override hook                                      |
| `LIT_LEDGER_DEV_AUTO_POLLING`             | unset (= on)                              | Auto-engage polling on constrained inotify              |
| `LIT_LEDGER_DEV_EMFILE_RESTART`           | unset (= on)                              | One-shot frontend restart on EMFILE/ENOSPC watcher exit |
| `LIT_LEDGER_VITE_USE_POLLING`             | unset (= off)                             | Force Vite polling (consumed by `web/vite.config.ts:6`) |
| `LIT_LEDGER_VITE_POLL_INTERVAL_MS`        | `250`                                     | Polling interval when polling is engaged                |

`LIT_LEDGER_DEV_AUTO_POLLING`, `LIT_LEDGER_DEV_EMFILE_RESTART`, and
`LIT_LEDGER_VITE_USE_POLLING` use the same truthy table as
`vite_polling_user_truthy`: enabled on `1|true|yes` (case-insensitive),
disabled on anything else. The first two default to _enabled_ when unset;
`LIT_LEDGER_VITE_USE_POLLING` defaults to _disabled_ when unset.

---

## Vite `--strictPort false`

By default, Vite fails if the requested port is occupied. Passing
`--strictPort false` lets Vite auto-increment to the next free port.
The dev script already picks a free port, but this flag adds a safety
net for race conditions between port selection and Vite startup.

---

## OSC-8 Clickable URL Escape Sequence

```bash
printf '\e]8;;%s\e\\%s\e]8;;\e\\\n' "$url" "$url"
```

```powershell
$esc = [char]27
"${esc}]8;;${Url}${esc}\${Url}${esc}]8;;${esc}\"
```

### Terminal Compatibility

- Supported: VS Code terminal, Windows Terminal (1.9+), iTerm2,
  GNOME Terminal (VTE 0.50+), Kitty, Hyper, WezTerm, Alacritty (0.13+)
- Not supported: older macOS Terminal.app, some SSH multiplexers
- Graceful degradation: unsupported terminals display the raw URL
  text without the hyperlink — still usable

---

## Health Poll Pattern

Poll `GET /api/health` with `curl -sf` (Bash) or
`Invoke-RestMethod` (PowerShell):

- Interval: 0.5 seconds
- Timeout policy:
  - Cold profile default: 60 seconds
  - Warm profile default: 20 seconds
  - Configurable via `LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC` /
    `LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC`
  - Profile selection via `LIT_LEDGER_DEV_STARTUP_MODE=cold|warm`
- Visual feedback: prints `.` per attempt
- Fails immediately if backend exits during health wait
- Fails with clear timeout/remediation diagnostics

## Preflight, Watcher Fallbacks, and Recovery

FD/inotify preflight, EMFILE/ENOSPC handling, Vite watcher guidance,
deps-stack health recovery, and the process-cleanup pattern all live in
[quick-launch-dev-troubleshooting](./quick-launch-dev-troubleshooting.md).
That sibling is the operator-facing reference when a launch fails or a
watcher fallback triggers.

---

## Script Invocation

```bash
# Full stack (Go + Vite)
bash scripts/dev.sh
npm run dev:quick
make quick-launch

# Backend only
bash scripts/dev.sh --backend-only

# PowerShell equivalent
pwsh scripts/dev.ps1
pwsh scripts/dev.ps1 -BackendOnly
```

---

## Bundled OTel collector

`scripts/dev.sh` brings up the bundled OTLP collector before backend
launch. A `docker compose up` failure is fatal unless the operator
passed `--no-otel`. See [otel-first-logging](./otel-first-logging.md)
("Bundled collector startup must fail loud") for rationale.

## Future Extensions

- Live-reload via `air` (when `.air.toml` is present); `--air` flag.
- `--open` flag for `xdg-open`/`open` browser auto-launch.

---

## Related Skills

- [quick-launch-dev-troubleshooting](./quick-launch-dev-troubleshooting.md) —
  FD/inotify preflight, EMFILE/ENOSPC fallbacks, deps-stack recovery,
  process cleanup, and the dev script test surface.
- [otel-first-logging](./otel-first-logging.md) — bundled OTLP collector
  startup contract.

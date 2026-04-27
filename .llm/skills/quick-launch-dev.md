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

## FD Limit Preflight (Bash)

On Linux/macOS, `scripts/dev.sh` reads soft/hard limits via
`ulimit -Sn`/`-Hn`, raises soft to `LIT_LEDGER_DEV_FD_SOFT_TARGET`
(default `8192`, capped by hard), and fails fast with Linux/macOS
remediation if still below target.

## Inotify Preflight (Linux)

Node's `fs.watch` (chokidar) creates one inotify _instance_ per
watched directory. `ulimit -n` is insufficient — the failing syscall
is `inotify_init1` / `inotify_add_watch`. `max_user_instances`
saturation returns `EMFILE`; `max_user_watches` returns `ENOSPC`.
Defaults are low in containers/WSL/older distros. `scripts/dev.sh`
probes both on Linux (no-op elsewhere); see the Reliability knobs
table for the targets and test-override hooks. Remediation (no
auto-write): `sudo sysctl -w fs.inotify.max_user_instances=512` and
`max_user_watches=524288`. Preflight never hard-fails.

## EMFILE / ENOSPC Troubleshooting

Symptom: `Error: EMFILE: too many open files, watch '...'` or
`ENOSPC: System limit for number of file watchers reached`. Three
remediations (any one suffices): raise the sysctls above; set a
truthy `LIT_LEDGER_VITE_USE_POLLING` before launch; let preflight
auto-fallback engage (and `monitor_children` does a one-shot restart
with polling on watcher-error exit). See the Reliability knobs table
for the disable switches.

## Vite Watcher Guidance

`web/vite.config.ts` keeps performant defaults; polling is opt-in:

- `LIT_LEDGER_VITE_USE_POLLING=1|true|yes` (case-insensitive) enables polling
- `LIT_LEDGER_VITE_POLL_INTERVAL_MS` configures polling interval (default 250ms)
- Auto-fallback may set `LIT_LEDGER_VITE_USE_POLLING=1` at preflight or on
  EMFILE/ENOSPC restart. User-set values are honored only when they
  parse as truthy by Vite's interpretation (`1|true|yes`); falsy
  literals (`0`, `false`, `off`, …) on a constrained kernel are
  overridden to `1` with a loud warning naming the original value.
  Reliability beats stubborn obedience that crashes.

---

## Process Cleanup Pattern

Bash uses `setsid` (when available) to start background processes in
their own process group, then reaps via the helper
`_reap_pid_or_group` (process-group kill `kill -- -"$pid"` followed by
direct-PID `kill "$pid"` fallback). The fallback is required on hosts
without `setsid` (older macOS, minimal containers) where the group kill
is a no-op. Both `cleanup` (trap) and the EMFILE-restart branch in
`monitor_children` route through this helper. PowerShell uses the
`try { ... } finally { ... }` tree-kill block in `scripts/dev.ps1`.
Both approaches ensure child processes are killed on Ctrl+C, script
error, or normal exit.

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

## Testing

```bash
bash scripts/dev.test.sh
make test-scripts
```

Core test coverage: port range + bind, occupied-port skip, cold/warm
timeout policy, fail-fast when backend exits during health wait,
inotify preflight (unconstrained / constrained instances / watches),
auto-polling fallback (engage / user-override / `LIT_LEDGER_DEV_AUTO_POLLING=0`),
`frontend_log_has_emfile` detection of `EMFILE|ENOSPC + watch`, and
`monitor_children` one-shot EMFILE restart (single retry then
fail-fast; non-EMFILE failures preserve the original fail-fast path).

---

## Future Extensions

- Replace `go run` with [`air`](https://github.com/air-verse/air)
  for Go live-reload when a `.air.toml` is present
- Add `--open` flag to auto-launch browser via `xdg-open` / `open`
- Add `--air` flag to prefer air over go run when available

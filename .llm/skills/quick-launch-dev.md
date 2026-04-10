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
   `ALEX_DEV_STARTUP_MODE` (`cold|warm`),
   `ALEX_DEV_HEALTH_TIMEOUT_COLD_SEC`,
   `ALEX_DEV_HEALTH_TIMEOUT_WARM_SEC`.
5. **FD preflight in Bash on Linux/macOS**:
   auto-raise soft `ulimit -n` when possible;
   fail with explicit remediation if still below target.
6. **Watcher resilience**: optional Vite polling must be opt-in via env flags;
   default behavior remains performant (non-polling).
7. **Test enforcement**: update behavior tests for any relevant behavior
   change:

- `scripts/dev.test.sh` (Bash path)
- `scripts/dev.ps1.test.ps1` (PowerShell path)
- Shared behavior changes must update both test suites.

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

| Variable        | Consumer                                 | Default | Purpose           |
| --------------- | ---------------------------------------- | ------- | ----------------- |
| `PORT`          | Go backend (`internal/config/config.go`) | `8080`  | HTTP listen port  |
| `ALEX_API_PORT` | Vite (`web/vite.config.ts`)              | `8080`  | Proxy target port |

The dev scripts set both variables to the same dynamically chosen
port so the Vite proxy always reaches the Go backend.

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
  - Configurable via `ALEX_DEV_HEALTH_TIMEOUT_COLD_SEC` /
    `ALEX_DEV_HEALTH_TIMEOUT_WARM_SEC`
  - Profile selection via `ALEX_DEV_STARTUP_MODE=cold|warm`
- Visual feedback: prints `.` per attempt
- Fails immediately if backend exits during health wait
- Fails with clear timeout/remediation diagnostics

## FD Limit Preflight (Bash)

On Linux/macOS, `scripts/dev.sh` performs an open-file descriptor
preflight:

- Reads soft/hard limits via `ulimit -Sn` and `ulimit -Hn`
- Target soft limit from `ALEX_DEV_FD_SOFT_TARGET` (default `4096`)
- Attempts to raise soft limit to target (or hard limit if lower)
- Fails fast if resulting soft limit is still below target
- Prints explicit remediation instructions for Linux and macOS

This check exists to prevent common Vite watcher failures like `EMFILE`.

## Vite Watcher Guidance

`web/vite.config.ts` should keep performant defaults and support
constrained environments via opt-in polling only:

- `ALEX_VITE_USE_POLLING=1|true|yes` enables polling
- `ALEX_VITE_POLL_INTERVAL_MS` configures polling interval (default 250ms)
- Do not enable polling by default

---

## Process Cleanup Pattern

### Bash

```bash
CHILD_PIDS=()
trap cleanup EXIT INT TERM

cleanup() {
  for pid in "${CHILD_PIDS[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      kill -- -"$pid" 2>/dev/null || kill "$pid" 2>/dev/null || true
    fi
  done
}
```

Uses `setsid` (when available) to start background processes in their
own process group. Process group kill (`kill -- -"$pid"`) then reaps all
child processes spawned by `go run` and subshells. Falls back to direct
kill if `setsid` is unavailable or group kill fails.

### PowerShell

```powershell
try { ... }
finally {
    foreach ($proc in $script:childProcesses) {
        if (-not $proc.HasExited) {
            Get-Process | Where-Object { $_.Id -ne $proc.Id } | Where-Object {
                try { $_.Parent.Id -eq $proc.Id } catch { $false }
            } | ForEach-Object {
                Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue
            }
            Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
        }
    }
}
```

Tree kill ensures child processes from `go run` / `npm` are not
orphaned.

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

Core test coverage includes:

1. Returned port is in valid range [1024, 65535]
2. Returned port can actually be bound
3. Occupied ports are skipped
4. Timeout policy selection (cold/warm defaults and env overrides)
5. Fail-fast behavior when backend exits during health wait

---

## Future Extensions

- Replace `go run` with [`air`](https://github.com/air-verse/air)
  for Go live-reload when a `.air.toml` is present
- Add `--open` flag to auto-launch browser via `xdg-open` / `open`
- Add `--air` flag to prefer air over go run when available

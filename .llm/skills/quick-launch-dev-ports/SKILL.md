---
name: "quick-launch-dev-ports"
description: "Port-finding idioms for the lit-ledger dev launchers (Bash /dev/tcp + python bind probe, PowerShell TcpListener), the Vite --strictPort false safety net, and the dev script invocation commands (npm run dev:quick, make quick-launch, --backend-only). Use when changing port selection or launcher entry points."
metadata:
  trigger: "port finding, occupied port, /dev/tcp, TcpListener, bind probe, TIME_WAIT, strictPort, dev:quick, quick-launch, backend-only"
  category: "feature"
---

# Skill: Quick-Launch Dev — Ports & Invocation

Child of [quick-launch-dev](../quick-launch-dev/SKILL.md); the mandatory reliability
policy and env-var contract live in the parent and
[quick-launch-dev-env-vars](../quick-launch-dev-env-vars/SKILL.md).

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

## Vite `--strictPort false`

By default, Vite fails if the requested port is occupied. Passing
`--strictPort false` lets Vite auto-increment to the next free port.
The dev script already picks a free port, but this flag adds a safety
net for race conditions between port selection and Vite startup.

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

## Related Skills

- [quick-launch-dev](../quick-launch-dev/SKILL.md) — parent skill: reliability policy.
- [quick-launch-dev-env-vars](../quick-launch-dev-env-vars/SKILL.md) —
  the port variables (`PORT`, `LIT_LEDGER_API_PORT`,
  `SUPERVISOR_*_HOST_PORT`) these idioms select.

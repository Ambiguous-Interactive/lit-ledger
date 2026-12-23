---
name: "quick-launch-dev-env-vars"
description: "Environment variable contract for the lit-ledger dev launchers: PORT / LIT_LEDGER_API_PORT, SUPERVISOR_*_HOST_PORT and dep storage paths, the LIT_LEDGER_DEV_* reliability knobs table (FD, inotify, polling, EMFILE restart), truthy-value rules, and the /api/health poll pattern with cold/warm timeout profiles. Use when adding or changing dev launcher env vars or health wait behavior."
metadata:
  trigger: "LIT_LEDGER_DEV, LIT_LEDGER_VITE_USE_POLLING, LIT_LEDGER_API_PORT, PORT, SUPERVISOR_CALIBRE_HOST_PORT, SUPERVISOR_OLLAMA_HOST_PORT, reliability knobs, health poll, cold warm timeout, env var contract"
  category: "feature"
---

# Skill: Quick-Launch Dev — Environment Variables & Health Poll

Child of [quick-launch-dev](SKILL.md); the policy these knobs
implement lives in the parent.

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

## Related Skills

- [quick-launch-dev](SKILL.md) — parent skill: reliability policy.
- [quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md) —
  what to do when a health wait or preflight fails.

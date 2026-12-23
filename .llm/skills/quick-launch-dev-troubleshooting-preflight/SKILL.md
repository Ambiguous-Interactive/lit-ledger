---
name: "quick-launch-dev-troubleshooting-preflight"
description: "Dev-launcher preflight and watcher remediations: FD soft-limit raise via ulimit, Linux inotify max_user_instances/max_user_watches probes and sysctl fixes, EMFILE/ENOSPC three-remediation ladder, Vite polling opt-in and truthy-value overrides, and the setsid/finally process-cleanup pattern. Use when a dev launch fails an FD/inotify banner or a watcher dies."
metadata:
  trigger: "fd preflight, ulimit -n, inotify, max_user_instances, max_user_watches, EMFILE, ENOSPC, LIT_LEDGER_VITE_USE_POLLING, polling fallback, process cleanup, setsid, reap"
  category: "feature"
---

# Skill: Dev Troubleshooting — Preflight & Watchers

Child of [quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md); the reliability
knobs referenced below are tabled in
[quick-launch-dev-env-vars](../quick-launch-dev-env-vars/SKILL.md).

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
table in [quick-launch-dev](../quick-launch-dev/SKILL.md) for the targets and
test-override hooks. Remediation (no auto-write):
`sudo sysctl -w fs.inotify.max_user_instances=512` and
`max_user_watches=524288`. Preflight never hard-fails.

## EMFILE / ENOSPC Troubleshooting

Symptom: `Error: EMFILE: too many open files, watch '...'` or
`ENOSPC: System limit for number of file watchers reached`. Three
remediations (any one suffices): raise the sysctls above; set a
truthy `LIT_LEDGER_VITE_USE_POLLING` before launch; let preflight
auto-fallback engage (and `monitor_children` does a one-shot restart
with polling on watcher-error exit). See the Reliability knobs table
in [quick-launch-dev](../quick-launch-dev/SKILL.md) for the disable switches.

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

## Process Cleanup Pattern

Bash uses `setsid` (when available) to start background processes in
their own process group, then reaps via `_reap_pid_or_group`
(process-group kill `kill -- -"$pid"` with direct-PID fallback for
hosts without `setsid`). Both `cleanup` (trap) and the EMFILE-restart
branch in `monitor_children` route through this helper. PowerShell
uses a `try { ... } finally { ... }` tree-kill block. Both ensure
children die on Ctrl+C, script error, or normal exit.

## Related Skills

- [quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md) — parent skill and
  symptom index.
- [quick-launch-dev](../quick-launch-dev/SKILL.md) — reliability policy
  and env-var knobs.

# Skill: Quick-Launch Dev Troubleshooting

<!-- trigger: dev script troubleshooting, EMFILE, ENOSPC, inotify, max_user_instances, max_user_watches, watcher fallback, deps stack failure, /api/deps health, fd preflight | Diagnose and recover from common dev.sh / dev.ps1 startup failures (FD limits, inotify saturation, EMFILE/ENOSPC, deps stack health) | Feature -->

**Trigger**: A dev-launch script run failed at preflight, during health
wait, or with a watcher / deps-stack error; or you are extending the
preflight / fallback logic.

---

## When to Use

- `scripts/dev.sh` exited with an FD/inotify remediation banner
- Vite frontend died with `EMFILE`/`ENOSPC` or watcher errors
- `/api/deps` reports `health.phase=failed` after `dev.sh --with-deps`
- Adding a new preflight, fallback, or remediation hint

## When NOT to Use

- Authoring or modifying the core dev startup contract — see
  [quick-launch-dev](./quick-launch-dev.md).
- Production deploys; this skill is local-dev only.

---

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
table in [quick-launch-dev](./quick-launch-dev.md) for the targets and
test-override hooks. Remediation (no auto-write):
`sudo sysctl -w fs.inotify.max_user_instances=512` and
`max_user_watches=524288`. Preflight never hard-fails.

## Deps Stack Troubleshooting

If `/api/deps` reports `health.phase=failed` after `dev.sh --with-deps`:
check the reconciler's slog output for the dep. Manual recovery:
`curl -X POST http://localhost:$port/api/deps/<id>/ensure`. Code path:
[`internal/deps/reconciler.go::TriggerEnsure`](../../internal/deps/reconciler.go).

When the supervisor socket exists but a managed dep is exited/restarting,
run the dedicated read-only doctor:

```bash
bash scripts/dev-deps-doctor.sh
```

Use it before changing permissions or retrying containers manually. The doctor
is responsible for surfacing the resolved host-path env, host directory stats,
managed dep state/restart count, health tail, and recent logs in one place.

For the native-dev dep-state ownership plan, expect exactly one bounded
auto-heal attempt before the doctor/runbook path becomes operator-visible. That
attempt is only valid for the repo-backed allowlist
`data/calibre-config`, `data/calibre-config/Calibre Library`, and
`.dev/state/ollama`. If the launcher cannot repair ownership directly from the
host shell, it may fall back to a short-lived Docker helper for that same
allowlist. Do not extend the fallback to arbitrary bind paths or named
volumes, and do not auto-heal from containerized-dev launchers.

If the supervisor never came up because the init helper failed first, inspect
the matching `dep-state-init` container logs. The usual causes are:

- `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed` — switch to
  `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH`
- `Calibre migration is ambiguous` — both `data/calibre-libraries` and
  `data/calibre-config` contain data
- `Ollama ... import is ambiguous` — both legacy `data/ollama` and the new
  target (`.dev/state/ollama` in dev or the volume mount in production) contain
  data

Resolve the ambiguity by keeping one authoritative copy; the helper is
supposed to refuse guessing.

If `lit-ledger-calibre` or `lit-ledger-ollama` still exist from an older
launcher run, do not debug them as live supervisor output. Managed-dev
launchers are expected to delete stale `managed-by=lit-ledger-supervisor`
dep containers before compose bring-up; a surviving same-name container now
points to cleanup drift or a foreign name collision that must be resolved
before retrying startup.

For host-port conflicts, the launchers should already skip occupied
defaults and print the selected Calibre/Ollama endpoints. If a caller sets
`SUPERVISOR_CALIBRE_HOST_PORT` or `SUPERVISOR_OLLAMA_HOST_PORT`
explicitly, that value is authoritative; Docker create/start failures such
as `address already in use` mean the operator-provided port must change.

If the launcher runs inside a container and exits with a
`LIT_LEDGER_DOCKER_HOST_REPO_ROOT` diagnostic, set that variable to the host
path that backs the checkout mounted inside the dev container. The host
Docker daemon cannot resolve `/workspaces/...` unless that exact path exists
on the host.

For warmup failures, do not stop at the phase string. The reconciler's
`warmup elapsed before healthy: ...` diagnostic should preserve the latest
manager/supervisor health reason, including Docker healthcheck tail output
or non-running container state, so `/activity/dep/<id>` has a concrete next
probe.

If the doctor shows a restart loop, treat that as a symptom and follow the
underlying remediation:

- `bind source path does not exist` → host-bind contract / host path fix
- `read-only file system` or init `Permission denied` → runtime-spec mismatch
- bootstrap write `permission denied` under the dep data dir → native-dev
  allowlisted-path auto-heal may run once; otherwise ownership or data-dir
  writability fix
- no dep container / failed init helper → storage-cutover migration or removed
  env-var fix before retrying the stack

Failure reason/remediation expectations for this path:

- native-dev should name the concrete failing dep-state path and whether
  auto-heal was skipped, attempted, or exhausted
- `dep-data-dir-unwritable` is the expected diagnosis/remediation family when
  the bind exists but bootstrap writes still fail
- production/standalone should not imply automatic mutation; they should point
  to the host path or volume to repair and, when available, this runbook

## Windows npm launch (`%1 is not a valid Win32 application`)

Symptom: `scripts/dev.ps1` aborts on Windows with
`%1 is not a valid Win32 application` when launching the frontend (npm).
Cause: a bare `Start-Process -FilePath 'npm'` makes Windows `CreateProcess`
run the extensionless npm Bash shim, which is not a PE binary. Fix (already
shipped): `.cmd`/`.bat`/extensionless launches route through
`cmd.exe /d /c` via the pure `Resolve-LaunchInvocation` helper. If you see
this again, do not patch a call site to `Start-Process` npm directly — restore
the `cmd.exe` routing through `Resolve-LaunchInvocation`.

## Vite Reports `Failed to resolve import "@lit-ledger/api-client"`

Symptom: launcher reports `STATE: running`, browser hits Vite, and the dev
server logs `Failed to resolve import "@lit-ledger/api-client" from
"src/lib/auth-api.ts"`. Or the launcher itself fails-fast with a diagnostic
mentioning workspace resolution (`STATE: verify_workspace` followed by a
fail-fast banner).

Most likely root causes (in order):

1. **Cross-platform install state churn** — `node_modules/` was populated by
   WSL/Linux, you switched to Windows-native, npm reconciles platform binaries
   but the Linux symlinks at `node_modules/@lit-ledger/api-client` aren't
   readable by Windows tools and aren't always recreated cleanly. The
   `npm install` exits 0 even when workspace symlinks are missing/broken.
2. **`file:` workspace dep spec** — the old spec form has been replaced with
   `"*"`; if `"file:..."` reappears in `web/package.json` or
   `packages/api-client/package.json`, that is the regression.
   `scripts/workspace-dep-spec-contracts.test.sh` should catch it pre-push.
3. **Stale build artifact in `packages/api-client/dist`** — rebuild via
   `npm run build:packages`.

Remediation:

- **Easy:** run `make clean-node-modules` (Unix) or
  `pwsh scripts/clean-node-modules.ps1` (Windows), then re-run the launcher.
  The launcher will reinstall and re-probe automatically.
- **Manual:** the launcher auto-heals on first probe failure (one-shot per
  run). If `LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1` is set, that disables the
  auto-heal — clear it: `unset LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED` (bash) /
  `Remove-Item Env:LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED` (pwsh).
- **Hard:** if heal fails too, run `scripts/clean-node-modules.sh` directly,
  then `npm install --workspaces --include-workspace-root --include=dev
--include=optional`. Diagnose with
  `cd web && node --input-type=module -e "console.log(import.meta.resolve('@lit-ledger/api-client'))"`
  — should print the resolved URL; failure prints `ERR_MODULE_NOT_FOUND`.

`clean-node-modules` ordering: workspace `node_modules/` are deleted FIRST
(sorted), root `node_modules/` LAST. rimraf lives in root, so root-first
order would wipe rimraf out from under every subsequent workspace
deletion — on modern npm that surfaces as
`npx canceled due to missing packages and no YES option` (interactive
"OK to proceed?" prompt rejected on a non-TTY pipe). The cleaner invokes
rimraf via `node <resolved-bin> <target>` (no npm/npx) and re-probes
rimraf before each deletion; if rimraf becomes unresolvable mid-script
it logs `rimraf no longer resolvable; switching to native deletion mode`
and falls back to `rm -rf` / `Remove-Item -Recurse -Force`.

Related contracts:
`scripts/dev-launcher-workspace-resolution-contracts.test.sh`,
`scripts/workspace-dep-spec-contracts.test.sh`,
`scripts/clean-node-modules-contracts.test.sh`.

## Vite Missing Or Stale Shim

Symptom: frontend startup reports `vite` is not recognized, or a Vite shim fails
on Windows ARM64 after Node/npm changed architecture. The launchers run npm from
the repo root and verify all three readiness checks before backend build:
`node_modules/vite/package.json`, the platform shim
(`node_modules/.bin/vite` or `.bin/vite.cmd`), and
`npm exec --no --workspace web -- vite --version`. If readiness fails and
`LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL` is not truthy, they run:

```bash
npm install --workspaces --include-workspace-root --include=dev --include=optional
```

Falsey skip values are empty, `0`, and `false` (case-insensitive); any other
non-empty value skips auto-install and should produce a warning naming the
failed readiness check. Do not fix this by `cd web && npm run ...`; root
workspace execution is the contract.

## Backend health-wait timeout (cold build no longer counts)

A `wait_backend_healthy` timeout no longer reflects a slow `go build`: the
bounded `build_backend` step (`go build -tags fts5`) compiles the backend to
completion BEFORE the timed health wait, in both `scripts/dev.sh` and
`scripts/dev.ps1`. So a timeout now means a real readiness failure (the binary
started but never became healthy) — investigate the backend logs / startup, do
NOT just raise `LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC` /
`LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC`.

## EMFILE / ENOSPC Troubleshooting

Symptom: `Error: EMFILE: too many open files, watch '...'` or
`ENOSPC: System limit for number of file watchers reached`. Three
remediations (any one suffices): raise the sysctls above; set a
truthy `LIT_LEDGER_VITE_USE_POLLING` before launch; let preflight
auto-fallback engage (and `monitor_children` does a one-shot restart
with polling on watcher-error exit). See the Reliability knobs table
in [quick-launch-dev](./quick-launch-dev.md) for the disable switches.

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

## Related Skills

- [quick-launch-dev](./quick-launch-dev.md) — parent skill: reliability
  policy, env-var contract, port-finding, OSC-8 URLs, health poll.
- [otel-first-logging](./otel-first-logging.md) — bundled OTEL collector
  startup is fail-loud unless opted out.

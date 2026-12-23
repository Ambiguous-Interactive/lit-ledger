---
name: "quick-launch-dev-troubleshooting-frontend"
description: "Frontend launch failure diagnostics: the Windows '%1 is not a valid Win32 application' npm shim fix via Resolve-LaunchInvocation/cmd.exe routing, Vite 'Failed to resolve import @lit-ledger/api-client' workspace root causes and clean-node-modules remediation ladder, the missing/stale Vite shim readiness checks with root-workspace npm install, and the backend health-wait timeout semantics after bounded builds. Use when the dev frontend fails to start or resolve its workspace packages."
metadata:
  trigger: "Win32 application, dev.ps1 npm, api-client resolve import, workspace resolution, clean-node-modules, LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED, vite shim, vite --version, health-wait timeout, LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL"
  category: "feature"
---

# Skill: Dev Troubleshooting — Frontend Launch

Child of [quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md); the launcher
policy lives in [quick-launch-dev](../quick-launch-dev/SKILL.md).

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

## Related Skills

- [quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md) — parent skill and
  symptom index.
- [quick-launch-dev](../quick-launch-dev/SKILL.md) — reliability policy and
  health-wait contract.

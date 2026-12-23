---
name: "dev-launcher-contracts"
description: "Dev launcher and dependency-stack tests must model full fail-closed startup preflights"
metadata:
  trigger: "scripts/dev.sh, scripts/dev-deps-up.sh, dev-deps-runtime.sh, dep-state-init.sh, docker-compose.dev-deps.yml, dev-deps-otel-required"
  category: "feature"
---

# Skill: Dev Launcher Contracts

## When to Use

Use this when editing dev launcher, dependency-stack, or OTEL startup
surfaces:

- `scripts/dev.sh`, `scripts/dev-deps-up.sh`, `scripts/dev-deps-doctor.sh`
- `scripts/lib/dev-deps-runtime.sh`, `scripts/lib/otel-bundled-env.sh`
- `scripts/dep-state-init.sh` and matching tests
- `docker/docker-compose.yml`, `docker/docker-compose.dev-deps.yml`
- `.llm` instructions for quick-launch, auto-host deps, or OTEL startup

## Non-Negotiable Contracts

- Hook failures are last-resort. Default hooks are fast and changed-path
  scoped, so before staging launcher/deps changes run
  `npm run preflight:all-early`; this dispatches the focused
  `scripts/dev-deps-otel-required.test.sh` contract for changed launcher
  paths.
- Mocked Docker launcher tests must exercise the full success path, not just
  the feature under test. Stubs for `docker compose ... config` must render
  `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH` and
  `SUPERVISOR_OLLAMA_DATA_HOST_PATH` with the same host paths the wrapper
  exported.
- Prefer argument-position matching in Docker shims over `$*` substring
  globs. Whitespace-sensitive patterns silently rot when commands gain flags.
- Isolate wrapper tests in temp repo fixtures with noop dep-state scripts,
  explicit `LIT_LEDGER_DEV_DOCKER_TOPOLOGY`, and readiness stubs/sockets.
  Do not let tests depend on the real checkout's `.dev/` or `data/` state.
- Fatal-path tests should assert the stack does not progress to later compose
  `up` calls after a preflight failure.
- Windows launches of `.cmd`/`.bat`/extensionless shims (the npm Bash shim)
  MUST route through `cmd.exe /d /c` — a bare `Start-Process -FilePath 'npm'`
  fails with `%1 is not a valid Win32 application` because `CreateProcess` runs
  the extensionless shim. Build the invocation through the pure helper
  `Resolve-LaunchInvocation` (Platform is a parameter so a Linux test asserts
  Windows behavior).
- Backend compile and the health wait MUST be decoupled: a bounded
  `build_backend` step (`go build -tags fts5`) compiles to completion BEFORE the
  timed `wait_backend_healthy` wait, and the compiled binary is run directly
  (not `go run` / not compiled inside the wait), in both `scripts/dev.ps1` and
  `scripts/dev.sh`. Cold native-dep compile time must never be charged against
  the health timeout.
- Frontend npm commands MUST run from the repo root, not `web/`. Launch Vite as
  `npm run dev --workspace web -- --port <port> --strictPort false`.
- Frontend readiness is package + shim + smoke check:
  `node_modules/vite/package.json`, `node_modules/.bin/vite` (Unix) or
  `node_modules/.bin/vite.cmd` (Windows), and
  `npm exec --no --workspace web -- vite --version` from repo root.
- Auto-install uses `npm install --workspaces --include-workspace-root
--include=dev --include=optional`, then repeats full readiness verification.
  `LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL` is truthy for any non-empty value except
  `0`/`false` (case-insensitive); if truthy, warn with the failed check.
- Workspace-local `.npmrc` files are forbidden unless the contract test carries
  an explicit exemption; npm policy belongs in root `.npmrc`.
- After `install_frontend_deps` and BEFORE `wait_backend_healthy` / frontend
  start, both launchers MUST probe that `@lit-ledger/api-client` and
  `@lit-ledger/domain` resolve from `web/` via
  `node --input-type=module -e "const url = import.meta.resolve('<pkg>'); if (!url) process.exit(2);"`.
  Use `import.meta.resolve` — NOT `await import(...)`; the api-client `main`
  points at a `.ts` source which would require node 22+ TS stripping to execute.
  `import.meta.resolve` only resolves the URL. Probe runs `node` directly, NOT
  through `cmd.exe /d /c` — `node` is a real `.exe`, not an npm shim.
- On probe failure (and only if heal hasn't already been attempted this run —
  sentinel `LIT_LEDGER_WORKSPACE_HEAL_ATTEMPTED=1`), launchers emit
  `STATE: heal_workspace`, invoke `scripts/clean-node-modules.{sh,ps1}` to fully
  nuke `node_modules/` (root + per-workspace), re-run
  `npm install --workspaces --include-workspace-root --include=dev --include=optional`,
  then re-probe. Heal is one-shot per run, observable via `STATE: verify_workspace`
  and `STATE: heal_workspace`. On persistent failure (heal exhausted or
  `LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL` truthy), emit a fail-fast diagnostic on
  stderr including: which package failed, node/npm/OS versions, the captured
  probe stderr (verbatim), remediation pointer to `scripts/clean-node-modules.{sh,ps1}`,
  and a pointer to `.llm/skills/quick-launch-dev-troubleshooting/SKILL.md`.
  `LIT_LEDGER_DEV_SKIP_FRONTEND_INSTALL` truthy → probe still runs, heal is
  skipped, diagnostic explains "auto-heal disabled — you opted out of install
  management". The PowerShell `Invoke-WorkspaceHeal` MUST invoke
  `scripts/clean-node-modules.ps1` directly (`& $cleanScript`), NOT through a
  child `pwsh -NoProfile -File` — we're already in pwsh, saving ~500ms.
- Workspace dep specs in `web/package.json` and `packages/*/package.json` MUST
  be `"*"`, NOT `"file:..."`. The `file:` form is fragile on Windows (npm
  sometimes falls back to copy/pack-extract under cross-platform install state).
  Locked in by `scripts/workspace-dep-spec-contracts.test.sh`.
- The Windows dev-script reliability lane MUST run on `windows-11-arm`, remain
  in `ci-success.needs`, and run the isolated npm recovery fixture and
  `./scripts/dev.ps1.test.ps1`. platform-scope selects the lane by its inputs
  (`dev-windows-matrix`); events that change no dev-script input run a
  placeholder leg on `ubuntu-slim` so the lane still reports a verdict to the
  gate. The full-repo clean reinstall and Vite smoke
  run nightly and on manual dispatch. Both fixtures exercise the launcher’s production workspace probe and heal functions.

## Validation

Run the focused contracts first:

```bash
bash scripts/dev-deps-otel-required.test.sh
bash scripts/preflight-agent-contracts.test.sh
```

For the launcher cmd.exe-routing and compile/health-decoupling contracts, run
`make test-dev-ps1` (and `bash scripts/dev.test.sh`):
`Test-DevPs1WindowsLaunchRoutesThroughCmd`,
`Test-DevPs1WindowsNpmNeverBareStartProcess`,
`Test-DevPs1BuildBackendPrecedesHealthWait`,
`Test-DevPs1WindowsFrontendLaunchesViaCmd` (Windows-gated), the frontend
readiness/install tests in `scripts/dev.ps1.test.ps1` and
`scripts/dev.test.sh`, `scripts/npmrc-workspace-contracts.test.sh`,
`scripts/dev-launcher-workspace-resolution-contracts.test.sh` (locks in
verify+heal launcher invariants), `scripts/workspace-dep-spec-contracts.test.sh`
(locks in `"*"` dep spec form), both `scripts/clean-node-modules-contracts.test.sh` and
`scripts/clean-node-modules-behavior.test.sh` (recovery helpers), and
`scripts/check-ci-workflow-guards.test.mjs`.

For handoff on launcher/deps changes, run:

```bash
npm run preflight:all-early
make dev-reliability
make agent-workflow-checks
```

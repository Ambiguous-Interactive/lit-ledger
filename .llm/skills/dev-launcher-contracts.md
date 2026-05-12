# Skill: Dev Launcher Contracts

<!-- trigger: scripts/dev.sh, scripts/dev-deps-up.sh, dev-deps-runtime.sh, dep-state-init.sh, docker-compose.dev-deps.yml, dev-deps-otel-required | Dev launcher and dependency-stack tests must model full fail-closed startup preflights | Feature -->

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

## Validation

Run the focused contracts first:

```bash
bash scripts/dev-deps-otel-required.test.sh
bash scripts/preflight-agent-contracts.test.sh
```

For handoff on launcher/deps changes, run:

```bash
npm run preflight:all-early
make dev-reliability
make agent-workflow-checks
```

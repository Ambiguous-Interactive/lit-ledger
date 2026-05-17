# Runbook: Supervisor host-bind path missing

## Symptom

A dependency (calibre or ollama) is reported as unhealthy in `/api/deps` and
the Settings page renders a yellow remediation banner:

> The supervisor tried to bind-mount a path the host docker daemon cannot
> find.

The `health.reason` field carries the supervisor's relayed daemon error,
which contains the substring:

```text
bind source path does not exist
```

## Root cause

The supervisor sidecar runs inside its own container, but it does not run
the dep containers itself — it forwards `EnsureRunning` to the **host**
docker daemon over the bind-mounted `/var/run/docker.sock`. When the
supervisor passes a `mount.Mount{Source: ...}` to that daemon, the host
daemon resolves the path against the **host filesystem**, not against the
supervisor's in-container view.

The Docker-in-Docker bind-source bug appears whenever
`SUPERVISOR_*_HOST_PATH` env vars on the supervisor container are pointed
at the supervisor's own in-container mount root,
`/var/lib/lit-ledger/...`. The validator
`internal/supervisor/dockerspecs.go::validateHostBindPath` rejects this
shape outright. In older deploys it was the silent default; the host
daemon could not find such a directory and surfaced
`bind source path does not exist` on every dep `EnsureRunning` call.

Note: a separate failure mode — the env vars being unset entirely —
causes the supervisor to fail at startup, so the dep then surfaces with
`dial unix` instead and routes to the `dev-no-supervisor` banner. That
case is documented in the dev-no-supervisor remediation flow, not here.

## Fix

1. Confirm the env vars exist on the supervisor container and point at
   **host filesystem paths**:
   - `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH`
   - `SUPERVISOR_OLLAMA_DATA_HOST_PATH` when
     `SUPERVISOR_OLLAMA_STORAGE_MODE=bind`

   In dev they should resolve to
   `${LIT_LEDGER_REPO_ROOT}/data/calibre-config` and
   `${LIT_LEDGER_REPO_ROOT}/.dev/state/ollama`. In production, set
   `LIT_LEDGER_REPO_ROOT` to the absolute repository root when invoking
   compose outside the repo root, or set
   `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH` directly. The default production
   Calibre path resolves as
   `${SUPERVISOR_CALIBRE_CONFIG_HOST_PATH:-${LIT_LEDGER_REPO_ROOT:-${PWD}}/data/calibre-config}`.
   Ollama should usually stay on `SUPERVISOR_OLLAMA_STORAGE_MODE=volume` with
   `SUPERVISOR_OLLAMA_DATA_VOLUME_NAME=ollama-data` instead of a host bind.

2. The host paths must exist on disk before `docker compose up`. The dev
   launcher (`scripts/dev.sh::start_deps_stack`) `mkdir -p`'s them
   automatically. Production deploys must either pre-create the
   directories with the desired ownership, or accept docker's auto-create
   behaviour (root-owned, mode 0755).

3. The values must NOT point at `/var/lib/lit-ledger/...`. That prefix is
   the supervisor's own in-container mount root and is rejected at startup
   by `validateHostBindPath` with the message
   `points at a supervisor in-container path`.

4. Do not set `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH`. That legacy variable was
   removed during the Calibre `/config` cutover and the supervisor now fails
   loud with `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed; use
SUPERVISOR_CALIBRE_CONFIG_HOST_PATH instead`.

## Verification

Render the resolved compose config and confirm both env values are
absolute host paths when bind mode is in use:

```bash
LIT_LEDGER_REPO_ROOT="$(pwd)" \
docker compose -f docker/docker-compose.dev-deps.yml config \
  | grep -E 'SUPERVISOR_(CALIBRE_CONFIG_HOST_PATH|OLLAMA_(STORAGE_MODE|DATA_HOST_PATH|DATA_VOLUME_NAME))'
```

`SUPERVISOR_CALIBRE_CONFIG_HOST_PATH` should point at your repo-backed
`data/calibre-config`. In dev bind mode, `SUPERVISOR_OLLAMA_DATA_HOST_PATH`
should point at `.dev/state/ollama`; in production the expected default is
`SUPERVISOR_OLLAMA_STORAGE_MODE=volume` plus
`SUPERVISOR_OLLAMA_DATA_VOLUME_NAME=ollama-data`. No host path should start
with `/var/lib/lit-ledger/`.

Confirm the values reached the supervisor process:

```bash
docker exec lit-ledger-supervisor-dev env | grep SUPERVISOR_
```

The supervisor also logs every honoured `SUPERVISOR_*` env at startup
(prefix `supervisor.env`); a single grep of the container logs reveals
whether the env reached the binary.

## Related contracts and tests

- `internal/supervisor/host_bind_source_contract_test.go` — AST scan
  asserting no `mount.Mount` literal hardcodes a `/var/lib/lit-ledger/`
  source, and that `defaultServiceSpecs` only reads keys ending in
  `_HOST_PATH`.
- `internal/supervisor/dockerspecs_test.go` — table-driven coverage of
  `validateHostBindPath` (system-dir deny-list, in-container-path
  rejection, accepted shapes).
- `docker/dev_deps_compose_contract_test.go::TestDevDepsComposeHostPathEnvs`
  — pins dev to `${LIT_LEDGER_REPO_ROOT}/data/calibre-config`,
  `${LIT_LEDGER_REPO_ROOT}/.dev/state/ollama`, and `bind` storage mode.
- `docker/supervisor_compose_contract_test.go::TestProductionComposeHostPathEnvs`
  — pins production to the `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH` override,
  then `LIT_LEDGER_REPO_ROOT`, then `PWD` fallback expression and default
  Ollama volume storage (`ollama-data`).
- `scripts/dev.test.sh::test_start_deps_stack_fails_on_compose_env_drift`
  — asserts `start_deps_stack` aborts before `docker compose up` when the
  resolved host-path envs disagree with what dev.sh just `mkdir`'d.

# Skill: Supervisor Volume Hygiene

<!-- trigger: supervisor.sock, supervisor-doctor, supervisor-reset, RUNTIME_GID, lit-ledger_supervisor-socket, dial unix, no such file or directory, calibre unhealthy, ollama unhealthy, supervisor RPC, named volume, runtime group | Diagnose and recover from supervisor unix-socket / named-volume / RUNTIME_GID drift | Feature -->

**Trigger**: Any UI report of "supervisor RPC failed" or
`dial unix /run/lit-ledger/supervisor.sock: no such file or directory`;
any change to `docker/Dockerfile`, `docker/Dockerfile.supervisor`,
`docker/docker-compose.yml`, or the `RUNTIME_GID` defaults.

---

## When to Use

- Operator-visible: calibre or ollama showing "unhealthy" with the
  socket-missing error in Settings.
- Developer-visible: editing the supervisor Dockerfile, the main
  Dockerfile, the compose file, or any of the supervisor scripts.
- Reviewing CI failures from the YAML or live-compose contract tests.

## When NOT to Use

- Supervisor RPC widening — see
  [supervisor-rpc-contract](./supervisor-rpc-contract.md).
- Adding a new managed dependency — see
  [dependency-autohost](./dependency-autohost.md).

---

## Diagnose First (Always Safe)

```bash
make supervisor-doctor
```

Backed by
[`scripts/supervisor-doctor.sh`](../../scripts/supervisor-doctor.sh).
Reports:

- `getent group $(RUNTIME_GID)` — does the runtime gid resolve in
  both containers?
- Named-volume inode for `lit-ledger_supervisor-socket`.
- `stat` of `/run/lit-ledger/supervisor.sock` from BOTH the supervisor
  and the lit-ledger container.

Final line is one of:

```text
DIAGNOSIS: ok
DIAGNOSIS: volume gid mismatch
DIAGNOSIS: socket missing
DIAGNOSIS: supervisor process not running
DIAGNOSIS: lit-ledger container not running
DIAGNOSIS: inconclusive
```

The doctor is read-only. Run it first, every time.

## Reset (Destructive — Gated)

```bash
CONFIRM=1 make supervisor-reset
```

Without `CONFIRM=1`,
[`scripts/supervisor-reset.sh`](../../scripts/supervisor-reset.sh)
prints a REFUSAL banner showing the exact commands it would run, then
exits 0. With `CONFIRM=1`:

1. `docker compose down`
2. `docker volume rm lit-ledger_supervisor-socket`
3. `docker compose up --build -d`
4. Re-runs the doctor and requires `DIAGNOSIS: ok`.

The reset script is the only sanctioned destructive recovery path.
Do NOT manually `docker volume rm` without it — the post-reset doctor
check is the contract.

## How `RUNTIME_GID` Propagates

Default value: **1100**.

The `RUNTIME_GID` build arg is set in
[`docker/docker-compose.yml`](../../docker/docker-compose.yml) and
forwarded to BOTH:

- [`docker/Dockerfile`](../../docker/Dockerfile) — main lit-ledger
  image. Creates a `runtime` group at that gid; `appuser` joins it as
  a supplementary group.
- [`docker/Dockerfile.supervisor`](../../docker/Dockerfile.supervisor) —
  supervisor sidecar. Creates the same `runtime` group; the
  `supervisor` user's primary group is `runtime`.

At startup, the supervisor `chown`s `/run/lit-ledger` to
`supervisor:runtime` mode `0o770` and creates the socket mode `0o660`.
The directory group bit + socket group bit form the cross-container
auth surface — there is no token-based authn.

Locked in by:

- [`scripts/lint-runtime-gid-shared.sh`](../../scripts/lint-runtime-gid-shared.sh) —
  matching defaults, `addgroup -g` consumption, compose forwarding.
- [`docker/supervisor_compose_contract_test.go`](../../docker/supervisor_compose_contract_test.go) —
  YAML parse: volume exists, build args match across services, env
  socket path matches mount path. Runs every CI job.

## Symptoms vs. Root Cause vs. Fix

| Operator symptom                                                                | Likely root cause                   | Fix                                                        |
| ------------------------------------------------------------------------------- | ----------------------------------- | ---------------------------------------------------------- |
| Settings shows "calibre unhealthy" with socket-missing error                    | Stale named volume after rebuild    | `CONFIRM=1 make supervisor-reset`                          |
| Settings shows "ollama unhealthy" with the same socket-missing error            | Same as above (shared transport)    | `CONFIRM=1 make supervisor-reset`                          |
| `dial unix .../supervisor.sock: connect: no such file or directory` in app logs | Supervisor not running OR gid drift | `make supervisor-doctor` then act on `DIAGNOSIS:`          |
| Doctor says `volume gid mismatch`                                               | `RUNTIME_GID` changed without reset | `CONFIRM=1 make supervisor-reset`                          |
| Doctor says `supervisor process not running`                                    | Sidecar crashed or failed to start  | `docker compose up --build -d` and inspect supervisor logs |
| Doctor says `lit-ledger container not running`                                  | Stack not up                        | `docker compose up -d`                                     |
| Doctor says `inconclusive`                                                      | Unknown — escalate                  | Capture full doctor output and engage maintainer           |

## Test Fence

- [`internal/supervisor/compose_socket_integration_test.go`](../../internal/supervisor/compose_socket_integration_test.go)
  — build tag `docker_integration`, env `RUN_DOCKER_INTEGRATION=1`.
  Brings up compose, `docker exec`s the main container to `stat` the
  socket and send a `Ping` RPC, asserts both succeed, tears down. Runs
  in the `supervisor-integration` CI job.
- [`docker/supervisor_compose_contract_test.go`](../../docker/supervisor_compose_contract_test.go)
  — pure YAML parse, no docker required. Runs every CI job.

The fast YAML test catches structural drift (missing volume, mismatched
build args, wrong env path); the integration test catches runtime
drift (gid mismatch baked into the image, socket permissions wrong on
the volume).

## Operator Runbook Flow

1. `make supervisor-doctor` — read the `DIAGNOSIS:` line.
2. If anything other than `ok`, run `CONFIRM=1 make supervisor-reset`.
3. The reset script re-runs the doctor; if it does not report
   `DIAGNOSIS: ok`, escalate with the full doctor output.
4. Do NOT loop reset blindly — a second consecutive non-`ok` indicates
   something the reset cannot fix (image build issue, host-side
   docker daemon problem, volume-driver bug).

## Code References

- [`scripts/supervisor-doctor.sh`](../../scripts/supervisor-doctor.sh) —
  read-only diagnosis.
- [`scripts/supervisor-reset.sh`](../../scripts/supervisor-reset.sh) —
  destructive recovery, `CONFIRM=1` gated.
- [`docker/Dockerfile`](../../docker/Dockerfile) — main image,
  `RUNTIME_GID` build arg consumed.
- [`docker/Dockerfile.supervisor`](../../docker/Dockerfile.supervisor) —
  sidecar image, owns the socket directory.
- [`docker/docker-compose.yml`](../../docker/docker-compose.yml) —
  `lit-ledger_supervisor-socket` named volume, `RUNTIME_GID` build
  arg forwarded to both services.

---

## Related Skills

- [supervisor-rpc-contract](./supervisor-rpc-contract.md) — the RPC
  surface that travels over this socket; widening it is a separate
  audited gate.
- [dependency-autohost](./dependency-autohost.md) — the consumer
  contract that fails first when the socket is missing.
- [calibre-integration](./calibre-integration.md) — the most common
  symptom surface in Settings.
- [otel-first-logging](./otel-first-logging.md) — the bundled LGTM
  stack lives next to the supervisor in compose; both rely on
  named-volume hygiene during rebuilds.

---
name: "supervisor-volume-gid-internals"
description: "How RUNTIME_GID propagates into both container images to form the cross-container unix-socket auth surface, and the test fence (YAML contract test + docker integration test) that locks it in"
metadata:
  trigger: "RUNTIME_GID, runtime group, addgroup, chown socket, supervisor_compose_contract_test, compose_socket_integration_test, socket permissions, 0o770, 0o660"
  category: "feature"
---

# Skill: Supervisor Volume Hygiene — GID Internals

Parent skill: [supervisor-volume-hygiene](SKILL.md)

**Trigger**: When changing the supervisor Dockerfiles, the compose
file, or the `RUNTIME_GID` default — anything that affects how the
socket directory and its group permissions are built.

---

## How `RUNTIME_GID` Propagates

Default value: **1100**.

The `RUNTIME_GID` build arg is set in
[`docker/docker-compose.yml`](../../../docker/docker-compose.yml) and
forwarded to BOTH:

- [`docker/Dockerfile`](../../../docker/Dockerfile) — main lit-ledger
  image. Creates a `runtime` group at that gid; `appuser` joins it as
  a supplementary group.
- [`docker/Dockerfile.supervisor`](../../../docker/Dockerfile.supervisor) —
  supervisor sidecar. Creates the same `runtime` group; the
  `supervisor` user's primary group is `runtime`.

At startup, the supervisor `chown`s `/run/lit-ledger` to
`supervisor:runtime` mode `0o770` and creates the socket mode `0o660`.
The directory group bit + socket group bit form the cross-container
auth surface — there is no token-based authn.

Locked in by:

- [`scripts/lint-runtime-gid-shared.sh`](../../../scripts/lint-runtime-gid-shared.sh) —
  matching defaults, `addgroup -g` consumption, compose forwarding.
- [`docker/supervisor_compose_contract_test.go`](../../../docker/supervisor_compose_contract_test.go) —
  YAML parse: volume exists, build args match across services, env
  socket path matches mount path. Runs every CI job.

---

## Test Fence

- [`internal/supervisor/compose_socket_integration_test.go`](../../../internal/supervisor/compose_socket_integration_test.go)
  — build tag `docker_integration`, env `RUN_DOCKER_INTEGRATION=1`.
  Brings up compose, `docker exec`s the main container to `stat` the
  socket and send a `Ping` RPC, asserts both succeed, tears down. Runs
  in the `supervisor-integration` CI job.
- [`docker/supervisor_compose_contract_test.go`](../../../docker/supervisor_compose_contract_test.go)
  — pure YAML parse, no docker required. Runs every CI job.

The fast YAML test catches structural drift (missing volume, mismatched
build args, wrong env path); the integration test catches runtime
drift (gid mismatch baked into the image, socket permissions wrong on
the volume).

---

## Code References

- [`docker/Dockerfile`](../../../docker/Dockerfile) — main image,
  `RUNTIME_GID` build arg consumed.
- [`docker/Dockerfile.supervisor`](../../../docker/Dockerfile.supervisor) —
  sidecar image, owns the socket directory.
- [`docker/docker-compose.yml`](../../../docker/docker-compose.yml) —
  `lit-ledger_supervisor-socket` named volume, `RUNTIME_GID` build
  arg forwarded to both services.

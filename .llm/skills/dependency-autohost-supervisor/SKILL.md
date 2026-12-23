---
name: "dependency-autohost-supervisor"
description: "Supervisor/runtime invariants 9-16 for auto-hosted deps: Docker-socket-free main image with shared RUNTIME_GID, compose + dockerspecs.go service alignment, EnsureRunning lifecycle reconciliation, SUPERVISOR_*_HOST_PATH host-bind contract, runtime-aware endpoints with spec repair, lifecycle diagnostics, compatibility-first hardening, and runtime-path cutover migrations. Use when touching internal/supervisor, cmd/supervisor, or the dev-deps compose stack."
metadata:
  trigger: "supervisor, dockerspecs, RUNTIME_GID, EnsureRunning, reconciler, SUPERVISOR_HOST_PATH, bind-mount, ENDPOINT_MODE, HOST_BIND_IP, DEV_FALLBACK, dep-state-init, hardening, noexec, read-only"
  category: "feature"
---

# Skill: Dependency Auto-Host — Supervisor/Runtime Invariants

Child of [dependency-autohost](../dependency-autohost/SKILL.md). Covers invariants 9–16;
invariants 1–8 live in
[dependency-autohost-invariants](../dependency-autohost-invariants/SKILL.md).

9. **Supervisor scope + shared runtime gid**. `ModeAuto` MUST go through
   `supervisor.Client`; the Manager MUST NOT mount the Docker socket
   itself. The lit-ledger main image is socket-free, enforced by
   [`scripts/lint-no-docker-socket-in-main.sh`](../../../scripts/lint-no-docker-socket-in-main.sh).
   Cross-container access to the supervisor unix socket relies on the
   shared `RUNTIME_GID` build arg (default `1100`): both
   [`docker/Dockerfile`](../../../docker/Dockerfile) and
   [`docker/Dockerfile.supervisor`](../../../docker/Dockerfile.supervisor)
   declare the same `ARG RUNTIME_GID=`, create a `runtime` group at that
   gid, and add their respective service users to it; `/run/lit-ledger`
   is chowned at image build time to `supervisor:runtime` mode `0o770`
   (the supervisor binary re-`Chmod`s it on every `Listen()` so stale
   ownership from prior installs self-heals across volume resets). Drift
   in either direction (different defaults, missing `addgroup -g`,
   compose not forwarding the arg) breaks socket connectivity with
   `dial unix … no such file or directory`. Enforced by
   [`scripts/lint-runtime-gid-shared.sh`](../../../scripts/lint-runtime-gid-shared.sh).

10. **Docker service alignment**. Every Manager with `ModeAuto`
    support has a corresponding service in
    [`docker/docker-compose.dependencies.yml`](../../../docker/docker-compose.dependencies.yml) AND a
    matching entry in
    [`internal/supervisor/dockerspecs.go`](../../../internal/supervisor/dockerspecs.go)'s
    `defaultServiceSpecs` map. Enforced by
    [`scripts/lint-deps-yaml-services.sh`](../../../scripts/lint-deps-yaml-services.sh).

11. **Lifecycle reconciliation**. Every registered Manager whose mode is
    `auto` MUST have `EnsureRunning` invoked by the production reconciler
    at startup AND on retry after transient failure. `HealthCheck` alone
    is observation, not creation. Failure mode: "supervisor reports X is
    not running" stuck forever. Regression: `TestRouterServices_DepsReconcilerInvokesEnsure`
    in [`internal/api/router_deps_lifecycle_test.go`](../../../internal/api/router_deps_lifecycle_test.go).
    Static guard: [`scripts/lint-ensure-running-callers.sh`](../../../scripts/lint-ensure-running-callers.sh).

12. **Host-path bind contract**. The supervisor MUST read every dep
    bind-mount `Source` from a `SUPERVISOR_*_HOST_PATH` env var that
    names a path on the **host** filesystem, never on the supervisor's
    own. The host docker daemon resolves bind sources in its own mount
    namespace; an in-container path (e.g.,
    `/var/lib/lit-ledger/calibre-libraries`) will fail with
    `bind source path does not exist`. The validator in
    `internal/supervisor/dockerspecs.go::validateHostBindPath` rejects
    any path under `/var/lib/lit-ledger/`.

    Required Calibre env: `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH`
    (repo-backed `data/calibre-config`, mounted at `/config`). The legacy
    `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH` name is REMOVED and must fail loud, not alias.
    Ollama uses `SUPERVISOR_OLLAMA_STORAGE_MODE=bind|volume`: dev defaults to
    bind-backed `.dev/state/ollama`; production/standalone defaults to named
    volume `ollama-data`. In bind mode, `SUPERVISOR_OLLAMA_DATA_HOST_PATH` is required.
    Enforced by host-bind source, compose, and `dep-state-init` contract tests.

13. **Runtime-aware endpoints + Docker spec repair**. Auto-hosted dep
    endpoints are supervisor-reported, not hard-coded by Managers or LLM
    callers. Production compose returns Docker DNS (`lit-ledger-<dep>`).
    Host-native dev (`scripts/dev.sh --with-deps` and
    `scripts/dev-deps-up.sh`) sets `SUPERVISOR_ENDPOINT_MODE=host`, publishes
    loopback ports, and returns `http://127.0.0.1:<port>`. Containerized dev
    publishes on the detected host-gateway IP and returns that gateway
    endpoint; DNS fallback names require an explicit `SUPERVISOR_HOST_BIND_IP`
    instead of silently widening to `0.0.0.0`. `DockerDriver` recreates exact
    supervisor-labelled containers when immutable Docker state drifts: stale
    network start errors, wrong network mode/attachment, or stale host port
    bindings. `LIT_LEDGER_DEPS_DEV_FALLBACK=1` must affect both Manager
    health and Ollama LLM request routing. Covered by
    `internal/supervisor/dockerdriver_test.go`, `internal/api/deps_wiring_test.go`,
    `internal/deps/{calibre,ollama}/manager_test.go`, `internal/llm/ollama_test.go`,
    and `docker/dev_deps_compose_contract_test.go`.

14. **Lifecycle diagnostics are part of correctness**. Pulling/starting
    cannot be a silent spinner: dep phase events invalidate `["activity"]`,
    `/api/deps` overlays reconciler phase, Docker pulls log parsed progress,
    and supervisor `Status` respects cancellation and Docker health.
    When a managed dep exits or restarts, diagnostics MUST include concrete
    container-state signal (state, exit code, recent health/log tail) so
    `/api/deps` can route the operator to a specific remediation instead of a
    generic "not running" shrug.
15. **Compatibility-first hardening**. Third-party dep images may be hardened
    only to the extent they are proven compatible. Read-only root filesystems,
    `noexec` tmpfs mounts, and similar restrictions are opt-in per dep and
    MUST be backed by passing cold-start and restart integration coverage for
    the exact pinned image/spec pair. Keep the exception justified inline in
    `dockerspecs.go`; do not assume a hardening pattern that works for one dep
    also works for another.
16. **Runtime-path cutovers are migration work**. If a dep's persistent-path contract
    changes, update `scripts/dep-state-init.sh`, compose/spec defaults, and operator
    runbooks together. Migration/import helpers must refuse ambiguous "old and new
    both populated" states instead of guessing; new defaults must not introduce
    repo-tracked third-party runtime cache.

## Related Skills

- [dependency-autohost](../dependency-autohost/SKILL.md) — parent skill: invariant index,
  rationale, enforcement layers, playbook, and common mistakes.
- [supervisor-rpc-contract](../supervisor-rpc-contract/SKILL.md) — the
  unix-socket RPC contract these invariants sit on top of.

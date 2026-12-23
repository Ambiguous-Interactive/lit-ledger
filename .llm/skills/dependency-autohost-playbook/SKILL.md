---
name: "dependency-autohost-playbook"
description: "Enforcement layers, the step-by-step playbook for adding a new auto-hostable dependency, and the common-mistakes table (expectedManagers, ParseMode, lint failures, dev fallback wiring, host ports) for lit-ledger's deps.Manager contract. Use when adding, wiring, or debugging a new dep."
metadata:
  trigger: "add dep, new dependency, playbook, lint-deps-yaml-services, lint-no-docker-socket-in-main, lint-runtime-gid-shared, generate-settings-registry, expectedManagers, DependencyModeToggle, dev fallback, host port"
  category: "feature"
---

# Skill: Dependency Auto-Host — Playbook & Enforcement

Child of [dependency-autohost](../dependency-autohost/SKILL.md); the sixteen invariants live
in [dependency-autohost-invariants](../dependency-autohost-invariants/SKILL.md)
and [dependency-autohost-supervisor](../dependency-autohost-supervisor/SKILL.md).

## Enforcement Layers

| Layer                                                                                                                                                                           | What it catches                                                                                                              | Runner                              |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- | ----------------------------------- |
| Go test [`internal/deps/contract_test.go`](../../../internal/deps/contract_test.go)                                                                                             | `expectedManagers` table coverage; settings registration shape; `KindBool`/`KindEnum` Kind alignment                         | `go test ./internal/deps/...`       |
| Go test [`internal/deps/calibre/manager_test.go`](../../../internal/deps/calibre/manager_test.go) and [`ollama/manager_test.go`](../../../internal/deps/ollama/manager_test.go) | Per-Manager mode parsing, endpoint three-state, panic recovery                                                               | `go test -race ./internal/deps/...` |
| Go test [`internal/supervisor/rpc_contract_test.go`](../../../internal/supervisor/rpc_contract_test.go)                                                                         | Supervisor RPC narrowness (the Manager's auto-mode dispatch target)                                                          | `go test ./internal/supervisor/...` |
| Shell lint [`scripts/lint-no-docker-socket-in-main.sh`](../../../scripts/lint-no-docker-socket-in-main.sh)                                                                      | `lit-ledger` service in `docker-compose.yml` MUST NOT mount the Docker socket                                                | `agent-workflow-checks`             |
| Shell lint [`scripts/lint-deps-yaml-services.sh`](../../../scripts/lint-deps-yaml-services.sh)                                                                                  | Every Manager with `ModeAuto` has a service in `docker/docker-compose.dependencies.yml`                                      | `agent-workflow-checks`             |
| Shell lint [`scripts/lint-runtime-gid-shared.sh`](../../../scripts/lint-runtime-gid-shared.sh)                                                                                  | Both Dockerfiles declare matching `ARG RUNTIME_GID=`, consume it via `addgroup -g`, and compose forwards it to BOTH services | pre-push, `agent-workflow-checks`   |
| Vitest [`web/src/__tests__/settings-coverage.test.tsx`](../../../web/src/__tests__/settings-coverage.test.tsx)                                                                  | `dep.*` keys with `Surfaced=true` / `WizardStep` are rendered in the UI                                                      | `cd web && npx vitest run`          |

## When to Add a New Auto-Hostable Dep (Playbook)

1. **Pick a `[a-z][a-z0-9_]*` DepID**. Add it to the supervisor's
   allowlist in
   [`cmd/supervisor/main.go`](../../../cmd/supervisor/main.go) (or verify
   `internal/supervisor/dockerspecs.go`'s `defaultServiceSpecs` covers
   it; the supervisor refuses unknown DepIDs).
2. **Add a service definition** to
   [`docker/docker-compose.dependencies.yml`](../../../docker/docker-compose.dependencies.yml) AND to
   `dockerspecs.go`'s `defaultServiceSpecs` map. Pin the image tag —
   image tags are operator-controlled env vars on the supervisor
   container, never RPC arguments.
3. **Create `internal/deps/<id>/manager.go`** implementing
   `deps.Manager`. Include narrow `ConfigReader` and `Probe` adapter
   interfaces — the Manager only needs the subset of those services it
   uses; the real services satisfy them in production, fakes satisfy
   them in tests.
4. **Register `dep.<id>.{enabled,mode,…}`** in
   `internal/settings/<id>.go`. Follow
   [settings-registry](../settings-registry/SKILL.md) (KindBool, KindEnum
   with `auto`/`external` options, KindURL with http/https scheme,
   etc.). Run `make generate-settings-registry` to refresh the TS
   mirror.
5. **Append the row to `expectedManagers`** in
   [`internal/deps/contract_test.go`](../../../internal/deps/contract_test.go).
   Keep the table sorted by depID.

6. **Wire the Manager** into `internal/api/router.go`'s dependency
   registration (or per-dep helper). The Registry's `EnabledFunc` reads
   `dep.<id>.enabled` so a disabled Manager is short-circuited before
   `EnsureRunning` is called.

7. **Run** `go test -race ./internal/deps/... ./internal/settings/...
./internal/supervisor/... ./internal/api/...`.

8. **Run `make generate-settings-registry`** to update the TS mirror.

9. **Render the new dep** in the Settings UI's Dependencies card AND
   in the matching wizard step component (gated by the Manager's
   `WizardStep` setting). The wizard uses `<DependencyModeToggle>`
   followed by a supervisor pre-flight RPC.

10. **Update `CHANGELOG.md`** under `## [Unreleased]` — a new auto-host
    is user-facing and security-relevant.

---

## Common Mistakes

| Mistake                                                                                                                     | Consequence                                                                                                                                                                                                                                                                                                                                            |
| --------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Adding a Manager without appending to `expectedManagers`                                                                    | `TestDepsManagerContract` fails with "manager registered without an entry"                                                                                                                                                                                                                                                                             |
| Reading `dep.*.mode` directly from `ConfigRepository.Get` without `deps.ParseMode`                                          | A storage row stamped as `"AUTO"` compares unequal to `ModeAuto`; the Manager silently goes to external mode                                                                                                                                                                                                                                           |
| Returning `Healthy=true` from `HealthCheck` when the supervisor RPC failed                                                  | `/api/system/status` lies; the wizard pre-flight passes; auto-host appears to work but EnsureRunning never starts the container                                                                                                                                                                                                                        |
| `Endpoint()` returns a non-empty url with `ready=false`                                                                     | Callers dial an unready endpoint; connection refused storms; cache poisoning if the Manager pre-fills before EnsureRunning completes                                                                                                                                                                                                                   |
| Bypassing `CheckedHealth` for a request-handling iteration                                                                  | A panicking `calibredb` or Ollama probe crashes the goroutine; operator sees 502 instead of a structured `Reason`                                                                                                                                                                                                                                      |
| Mounting the Docker socket on the `lit-ledger` service in `docker-compose.yml`                                              | `scripts/lint-no-docker-socket-in-main.sh` fails in explicit gates; security boundary collapses (lit-ledger compromise → host root)                                                                                                                                                                                                                    |
| Adding a `ModeAuto` Manager without a service in `docker/docker-compose.dependencies.yml`                                   | `scripts/lint-deps-yaml-services.sh` fails; supervisor `Ensure` returns `service not declared` at runtime                                                                                                                                                                                                                                              |
| Hand-rolling a shell-out to `calibredb` from outside `internal/calibre/` or `internal/deps/calibre/`                        | Bypasses the Manager's mode switch; ModeAuto users hit the host CLI instead of the container; hard-to-diagnose drift                                                                                                                                                                                                                                   |
| Adding a new dep without appending its `dep.<id>.mode` key to `newDevFallbackConfigReader` in `internal/api/deps_wiring.go` | The dev `LIT_LEDGER_DEPS_DEV_FALLBACK=1` escape hatch silently leaves the new dep stuck in auto, so dev contributors without Docker hit the same `dial unix /run/lit-ledger/supervisor.sock` opacity this scaffold exists to fix. The dev launcher (`scripts/dev.sh --no-deps`) sets the env var; the wiring layer is the only place that consumes it. |
| Setting `SUPERVISOR_*_HOST_PATH` to the supervisor's in-container view of the dep dir                                       | host docker daemon cannot find the source path; dep stuck in `pulling`/`failed` with `bind source path does not exist`. Operator remediation runbook: `docs/runbooks/supervisor-host-bind.md`.                                                                                                                                                         |
| Assuming dev Calibre/Ollama host ports are fixed (`8081` / `11434`)                                                         | Native hosts often already run Ollama on `11434`; `scripts/dev.sh` and `scripts/dev-deps-up.sh` must select/export free `SUPERVISOR_*_HOST_PORT` values before compose and derive `OLLAMA_URL` from the selected port. Tests in `scripts/dev.test.sh` and `scripts/dev-deps.test.sh` pin this launcher-owned contract.                                 |
| Running the dev launcher in a container without `LIT_LEDGER_DOCKER_HOST_REPO_ROOT`                                          | The host Docker daemon receives `/workspaces/...` bind sources that may exist only inside the dev container. Launchers must fail before compose unless the host repo root is explicitly provided and used for `LIT_LEDGER_REPO_ROOT` / `SUPERVISOR_*_HOST_PATH`.                                                                                       |
| Forcing read-only / `noexec` hardening onto a dep image without proving compatibility                                       | The dep crash-loops before healthy (`read-only file system`, init `Permission denied`, or similar bootstrap failures). Fix the spec, add integration coverage, and route operators to the runtime-spec runbook instead of retrying blindly.                                                                                                            |

---

## Related Skills

- [dependency-autohost](../dependency-autohost/SKILL.md) — parent skill: invariant index and
  rationale.
- [security-review](../security-review/SKILL.md) — checklist that auto-host
  changes MUST run, since the supervisor sidecar is a security boundary.

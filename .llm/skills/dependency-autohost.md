# Skill: Dependency Auto-Host

<!-- trigger: deps.Manager, deps.Registry, dep.calibre, dep.ollama, internal/deps, internal/supervisor, cmd/supervisor, dependencies.yml, ModeAuto, ModeExternal, ParseMode, EnsureRunning, HealthCheck, CheckedHealth, expectedManagers, lit-ledger-supervisor, validateManagerInvariants, dockerspecs, lint-deps-yaml-services, lint-no-docker-socket-in-main, lint-runtime-gid-shared, RUNTIME_GID | Every auto-hosted third-party dep MUST honor the Manager contract, register dep.*.{enabled,mode} settings, and route ModeAuto through the supervisor sidecar | Feature -->

**Trigger**: When adding, editing, or reviewing any file under
`internal/deps/`, `internal/supervisor/`, `cmd/supervisor/`,
`docker/dependencies.yml`, `docker/Dockerfile.supervisor`, or any new
`dep.<id>.*` setting in `internal/settings/`.

**Audience**: Any contributor — human or LLM — adding a new auto-hostable
dependency (Calibre, Ollama, future LLM backends) or modifying an
existing `deps.Manager` adapter.

---

## The Invariant

Every concrete `deps.Manager` registered via `*deps.Registry.Register`
MUST simultaneously satisfy ALL of the following. A Manager that breaks
any of them either lies in `/api/system/status`, leaks an open Docker
socket into the main lit-ledger image, or makes the wizard pre-flight
silently fail:

1. **Manager contract**. The concrete type implements the full
   [`deps.Manager`](../../internal/deps/manager.go) interface AND passes
   `validateManagerInvariants`
   ([`manager.go:233`](../../internal/deps/manager.go#L233)). The
   `DependencyID()` MUST match `^[a-z][a-z0-9_]*$`
   ([`manager.go:226`](../../internal/deps/manager.go#L226)).

2. **expectedManagers table**. Every registered Manager has a row in
   [`internal/deps/contract_test.go`](../../internal/deps/contract_test.go)'s
   `expectedManagers` table with the canonical `EnabledKey` and
   `ModeKey`. Adding a Manager without appending the row makes the
   contract test fail.

3. **Settings registration**. For every Manager:
   - `dep.<id>.enabled` is registered in `internal/settings/<id>.go`
     as `KindBool`.
   - `dep.<id>.mode` is registered as `KindEnum` with options
     `[{Value:"auto"}, {Value:"external"}]`.
   - Per-mode optional keys (URL for ModeExternal, binary path for
     calibre, etc.) follow [settings-registry](./settings-registry.md).

4. **Mode parsing**. All reads of `dep.*.mode` from `app_config` MUST
   go through [`deps.ParseMode`](../../internal/deps/manager.go#L84) to
   canonicalize case. A direct `Mode(value)` cast is a contract bug — a
   storage row that crept in as `"AUTO"` would compare unequal to
   `ModeAuto`.

5. **Honest health**. `HealthCheck` returns
   [`deps.Health`](../../internal/deps/manager.go#L102) with both
   `Reported` (configured mode) and `Effective` (the mode actually
   exercised). For `ModeAuto` with an unreachable supervisor, return
   `Healthy=false` with a clear `Reason` — NEVER silently fall back to
   `ModeExternal` and report `Healthy=true`. The two-field shape is what
   keeps the system-status banner truthful.

6. **Endpoint three-state**.
   `Endpoint() (url string, ready bool, reason string)` returns one of:
   - `(url, true, "")` when ready,
   - `("", false, "not yet running")` when ModeAuto and the supervisor
     RPC has not yet returned,
   - `("", false, "misconfigured: <reason>")` when ModeExternal and
     the user URL is empty/invalid, or ModeAuto with a permanent
     supervisor failure.
     NEVER return a non-empty `url` with `ready=false`
     ([`manager.go:188-207`](../../internal/deps/manager.go#L188-L207)).

7. **Panic recovery**. `HealthCheck` implementations MAY panic
   (real-world `calibredb` and Ollama bugs do). The Manager wrapper
   recovers via [`deps.CheckedHealth`](../../internal/deps/health.go#L164)
   AND `recoveredFetch` inside the cache. Never bypass `CheckedHealth`
   for an iteration that's user-visible — a bare `m.HealthCheck(ctx)`
   call from a request goroutine puts the whole goroutine at risk.

8. **No raw HTTP/exec from outside Manager**. Code that needs to talk
   to Calibre or Ollama goes through the Manager's `Endpoint()` (for
   Ollama) or the existing `internal/calibre.Writer` (for Calibre).
   Don't add new shell-outs from elsewhere — the Manager is the single
   integration seam for ModeAuto/ModeExternal switching.

9. **Supervisor scope + shared runtime gid**. `ModeAuto` MUST go through
   `supervisor.Client`; the Manager MUST NOT mount the Docker socket
   itself. The lit-ledger main image is socket-free, enforced by
   [`scripts/lint-no-docker-socket-in-main.sh`](../../scripts/lint-no-docker-socket-in-main.sh).
   Cross-container access to the supervisor unix socket relies on the
   shared `RUNTIME_GID` build arg (default `1100`): both
   [`docker/Dockerfile`](../../docker/Dockerfile) and
   [`docker/Dockerfile.supervisor`](../../docker/Dockerfile.supervisor)
   declare the same `ARG RUNTIME_GID=`, create a `runtime` group at that
   gid, and add their respective service users to it; `/run/lit-ledger`
   is chowned at image build time to `supervisor:runtime` mode `0o770`
   (the supervisor binary re-`Chmod`s it on every `Listen()` so stale
   ownership from prior installs self-heals across volume resets). Drift
   in either direction (different defaults, missing `addgroup -g`,
   compose not forwarding the arg) breaks socket connectivity with
   `dial unix … no such file or directory`. Enforced by
   [`scripts/lint-runtime-gid-shared.sh`](../../scripts/lint-runtime-gid-shared.sh).

10. **Docker service alignment**. Every Manager with `ModeAuto`
    support has a corresponding service in
    [`docker/dependencies.yml`](../../docker/dependencies.yml) AND a
    matching entry in
    [`internal/supervisor/dockerspecs.go`](../../internal/supervisor/dockerspecs.go)'s
    `defaultServiceSpecs` map. Enforced by
    [`scripts/lint-deps-yaml-services.sh`](../../scripts/lint-deps-yaml-services.sh).

## Why

Without honest mode/health reporting, the UI banner lies — a
configured-auto Calibre that silently fell back to external looks
green to the operator while the auto path is wedged. Without
`CheckedHealth`, a panicking `calibredb` crashes the request goroutine
and the operator sees a 502 instead of a structured
`Healthy=false, Reason="HealthCheck panicked: …"`. Without the
supervisor boundary, a lit-ledger compromise becomes host root via
the Docker socket — the entire reason `cmd/supervisor` exists.

The `expectedManagers` table is the load-bearing enforcement layer for
"a new dep was added". Skipping it makes the contract test silently
under-cover the new Manager.

---

## Enforcement Layers

| Layer                                                                                                                                                                     | What it catches                                                                                                              | Runner                              |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- | ----------------------------------- |
| Go test [`internal/deps/contract_test.go`](../../internal/deps/contract_test.go)                                                                                          | `expectedManagers` table coverage; settings registration shape; `KindBool`/`KindEnum` Kind alignment                         | `go test ./internal/deps/...`       |
| Go test [`internal/deps/calibre/manager_test.go`](../../internal/deps/calibre/manager_test.go) and [`ollama/manager_test.go`](../../internal/deps/ollama/manager_test.go) | Per-Manager mode parsing, endpoint three-state, panic recovery                                                               | `go test -race ./internal/deps/...` |
| Go test [`internal/supervisor/rpc_contract_test.go`](../../internal/supervisor/rpc_contract_test.go)                                                                      | Supervisor RPC narrowness (the Manager's auto-mode dispatch target)                                                          | `go test ./internal/supervisor/...` |
| Shell lint [`scripts/lint-no-docker-socket-in-main.sh`](../../scripts/lint-no-docker-socket-in-main.sh)                                                                   | `lit-ledger` service in `docker-compose.yml` MUST NOT mount the Docker socket                                                | pre-push, `agent-workflow-checks`   |
| Shell lint [`scripts/lint-deps-yaml-services.sh`](../../scripts/lint-deps-yaml-services.sh)                                                                               | Every Manager with `ModeAuto` has a service in `docker/dependencies.yml`                                                     | pre-push, `agent-workflow-checks`   |
| Shell lint [`scripts/lint-runtime-gid-shared.sh`](../../scripts/lint-runtime-gid-shared.sh)                                                                               | Both Dockerfiles declare matching `ARG RUNTIME_GID=`, consume it via `addgroup -g`, and compose forwards it to BOTH services | pre-push, `agent-workflow-checks`   |
| Vitest [`web/src/__tests__/settings-coverage.test.tsx`](../../web/src/__tests__/settings-coverage.test.tsx)                                                               | `dep.*` keys with `Surfaced=true` / `WizardStep` are rendered in the UI                                                      | `cd web && npx vitest run`          |

Skill size ceiling enforced by `make lint-skill-sizes` (≤300 lines).

---

## When to Add a New Auto-Hostable Dep (Playbook)

1. **Pick a `[a-z][a-z0-9_]*` DepID**. Add it to the supervisor's
   allowlist in
   [`cmd/supervisor/main.go`](../../cmd/supervisor/main.go) (or verify
   `internal/supervisor/dockerspecs.go`'s `defaultServiceSpecs` covers
   it; the supervisor refuses unknown DepIDs).

2. **Add a service definition** to
   [`docker/dependencies.yml`](../../docker/dependencies.yml) AND to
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
   [settings-registry](./settings-registry.md) (KindBool, KindEnum
   with `auto`/`external` options, KindURL with http/https scheme,
   etc.). Run `make generate-settings-registry` to refresh the TS
   mirror.

5. **Append the row to `expectedManagers`** in
   [`internal/deps/contract_test.go`](../../internal/deps/contract_test.go).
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

| Mistake                                                                                              | Consequence                                                                                                                          |
| ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Adding a Manager without appending to `expectedManagers`                                             | `TestDepsManagerContract` fails with "manager registered without an entry"                                                           |
| Reading `dep.*.mode` directly from `ConfigRepository.Get` without `deps.ParseMode`                   | A storage row stamped as `"AUTO"` compares unequal to `ModeAuto`; the Manager silently goes to external mode                         |
| Returning `Healthy=true` from `HealthCheck` when the supervisor RPC failed                           | `/api/system/status` lies; the wizard pre-flight passes; auto-host appears to work but EnsureRunning never starts the container      |
| `Endpoint()` returns a non-empty url with `ready=false`                                              | Callers dial an unready endpoint; connection refused storms; cache poisoning if the Manager pre-fills before EnsureRunning completes |
| Bypassing `CheckedHealth` for a request-handling iteration                                           | A panicking `calibredb` or Ollama probe crashes the goroutine; operator sees 502 instead of a structured `Reason`                    |
| Mounting the Docker socket on the `lit-ledger` service in `docker-compose.yml`                       | `scripts/lint-no-docker-socket-in-main.sh` fails on pre-push; security boundary collapses (lit-ledger compromise → host root)        |
| Adding a `ModeAuto` Manager without a service in `docker/dependencies.yml`                           | `scripts/lint-deps-yaml-services.sh` fails; supervisor `Ensure` returns `service not declared` at runtime                            |
| Hand-rolling a shell-out to `calibredb` from outside `internal/calibre/` or `internal/deps/calibre/` | Bypasses the Manager's mode switch; ModeAuto users hit the host CLI instead of the container; hard-to-diagnose drift                 |

---

## Related Skills

- [settings-registry](./settings-registry.md) — every `dep.<id>.*`
  setting is one row in the registry; that skill covers the per-key
  contract (Sensitivity, Resetable, Defaults, TS mirror) that this
  skill assumes.
- [supervisor-rpc-contract](./supervisor-rpc-contract.md) — sibling
  skill for the unix-socket RPC the Manager dispatches to in ModeAuto.
- [calibre-integration](./calibre-integration.md) — the canonical
  consumer of this contract; its adapter at
  [`internal/deps/calibre/manager.go`](../../internal/deps/calibre/manager.go)
  follows every invariant above.
- [route-guards](./route-guards.md) — companion frontend invariant for
  the Dependencies card and the wizard pre-flight gate.
- [security-review](./security-review.md) — checklist that auto-host
  changes MUST run, since the supervisor sidecar is a security
  boundary.

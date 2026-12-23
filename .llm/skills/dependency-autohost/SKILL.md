---
name: "dependency-autohost"
description: "Every auto-hosted third-party dep MUST honor the Manager contract, register dep.*.{enabled,mode} settings, and route ModeAuto through the supervisor sidecar"
metadata:
  trigger: "deps.Manager, deps.Registry, dep.calibre, dep.ollama, internal/deps, internal/supervisor, cmd/supervisor, docker-compose.dependencies.yml, ModeAuto, ModeExternal, ParseMode, EnsureRunning, HealthCheck, CheckedHealth, expectedManagers, lit-ledger-supervisor, validateManagerInvariants, dockerspecs, lint-deps-yaml-services, lint-no-docker-socket-in-main, lint-runtime-gid-shared, RUNTIME_GID"
  category: "feature"
---

# Skill: Dependency Auto-Host

**Trigger**: When adding, editing, or reviewing any file under
`internal/deps/`, `internal/supervisor/`, `cmd/supervisor/`,
`docker/docker-compose.dependencies.yml`, `docker/Dockerfile.supervisor`, or any new
`dep.<id>.*` setting in `internal/settings/`.

**Audience**: Any contributor — human or LLM — adding a new auto-hostable
dependency (Calibre, Ollama, future LLM backends) or modifying an
existing `deps.Manager` adapter.

---

## The Invariant

Every concrete `deps.Manager` registered via `*deps.Registry.Register`
MUST simultaneously satisfy ALL sixteen invariants below. A Manager
that breaks any of them either lies in `/api/system/status`, leaks an
open Docker socket into the main lit-ledger image, or makes the wizard
pre-flight silently fail. The full normative text of each invariant
lives in this skill's children:

1. Manager contract — `deps.Manager` + `validateManagerInvariants`
2. `expectedManagers` table row per registered Manager
3. Settings registration — `dep.<id>.{enabled,mode}` (+ per-mode keys)
4. Mode parsing through `deps.ParseMode`
5. Honest health — `Reported` + `Effective`, never silent fallback
6. Endpoint three-state — `(url, ready, reason)`
7. Panic recovery + stable IDs — `deps.CheckedHealth`
8. No raw HTTP/exec from outside the Manager
9. Supervisor scope + shared runtime gid
10. Docker service alignment — compose + `dockerspecs.go`
11. Lifecycle reconciliation — `EnsureRunning` at startup and on retry
12. Host-path bind contract — `SUPERVISOR_*_HOST_PATH`
13. Runtime-aware endpoints + Docker spec repair
14. Lifecycle diagnostics are part of correctness
15. Compatibility-first hardening
16. Runtime-path cutovers are migration work

## Why

Without honest mode/health reporting, the UI banner lies — a configured-auto
Calibre that silently fell back to external looks green to the operator while
the auto path is wedged. Without
`CheckedHealth`, a panicking `calibredb` crashes the request goroutine
and the operator sees a 502 instead of a structured
`Healthy=false, Reason="HealthCheck panicked: …"`. Without the
supervisor boundary, a lit-ledger compromise becomes host root via
the Docker socket — the entire reason `cmd/supervisor` exists.

The `expectedManagers` table is the load-bearing enforcement layer for
"a new dep was added". Skipping it makes the contract test silently
under-cover the new Manager.

## Children

| Child                                                                        | Covers                                                                                           |
| ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| [dependency-autohost-invariants](../dependency-autohost-invariants/SKILL.md) | Invariants 1–8: Manager contract, contract-test table, settings, mode parsing, health, endpoints |
| [dependency-autohost-supervisor](../dependency-autohost-supervisor/SKILL.md) | Invariants 9–16: supervisor boundary, service alignment, reconciliation, host binds, hardening   |
| [dependency-autohost-playbook](../dependency-autohost-playbook/SKILL.md)     | Enforcement layers, the add-a-new-dep playbook, and the common-mistakes table                    |

---

## Related Skills

- [settings-registry](../settings-registry/SKILL.md) — every `dep.<id>.*`
  setting is one row in the registry; that skill covers the per-key
  contract (Sensitivity, Resetable, Defaults, TS mirror) that this
  skill assumes.
- [supervisor-rpc-contract](../supervisor-rpc-contract/SKILL.md) — sibling
  skill for the unix-socket RPC the Manager dispatches to in ModeAuto.
- [calibre-integration](../calibre-integration/SKILL.md) — the canonical
  consumer of this contract; its adapter at
  [`internal/deps/calibre/manager.go`](../../../internal/deps/calibre/manager.go)
  follows every invariant above.
- [route-guards](../route-guards/SKILL.md) — companion frontend invariant for
  the Dependencies card and the wizard pre-flight gate.
- [security-review](../security-review/SKILL.md) — checklist that auto-host
  changes MUST run, since the supervisor sidecar is a security
  boundary.
- [dep-image-pinning](../dep-image-pinning/SKILL.md) — six-location image-tag
  consistency contract + Docker Hub reachability gate; runs before any
  auto-host EnsureRunning.

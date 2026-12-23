---
name: "dependency-autohost-invariants"
description: "Manager-contract invariants 1-8 for every auto-hosted deps.Manager: validateManagerInvariants, expectedManagers table, dep.* settings registration, ParseMode, honest health, endpoint three-state, CheckedHealth panic recovery, and the no-raw-HTTP/exec integration seam. Use when writing or reviewing any deps.Manager adapter."
metadata:
  trigger: "deps.Manager, validateManagerInvariants, expectedManagers, dep.enabled, dep.mode, ParseMode, ModeAuto, ModeExternal, HealthCheck, CheckedHealth, Endpoint, contract_test"
  category: "feature"
---

# Skill: Dependency Auto-Host — Manager-Contract Invariants

Child of [dependency-autohost](../dependency-autohost/SKILL.md). Covers invariants 1–8;
invariants 9–16 live in
[dependency-autohost-supervisor](../dependency-autohost-supervisor/SKILL.md).

Every concrete `deps.Manager` registered via `*deps.Registry.Register`
MUST simultaneously satisfy ALL of the following. A Manager that breaks
any of them either lies in `/api/system/status`, leaks an open Docker
socket into the main lit-ledger image, or makes the wizard pre-flight
silently fail:

1. **Manager contract**. The concrete type implements the full
   [`deps.Manager`](../../../internal/deps/manager.go) interface AND passes
   `validateManagerInvariants`
   ([`manager.go:233`](../../../internal/deps/manager.go#L233)). The
   `DependencyID()` MUST match `^[a-z][a-z0-9_]*$`
   ([`manager.go:226`](../../../internal/deps/manager.go#L226)).

2. **expectedManagers table**. Every registered Manager has a row in
   [`internal/deps/contract_test.go`](../../../internal/deps/contract_test.go)'s
   `expectedManagers` table with the canonical `EnabledKey` and
   `ModeKey`. Adding a Manager without appending the row makes the
   contract test fail.

3. **Settings registration**. For every Manager:
   - `dep.<id>.enabled` is registered in `internal/settings/<id>.go`
     as `KindBool`.
   - `dep.<id>.mode` is registered as `KindEnum` with options
     `[{Value:"auto"}, {Value:"external"}]`.
   - Per-mode optional keys (URL for ModeExternal, binary path for
     calibre, etc.) follow
     [settings-registry](../settings-registry/SKILL.md).

4. **Mode parsing**. All reads of `dep.*.mode` from `app_config` MUST
   go through [`deps.ParseMode`](../../../internal/deps/manager.go#L84) to
   canonicalize case. A direct `Mode(value)` cast is a contract bug — a
   storage row that crept in as `"AUTO"` would compare unequal to
   `ModeAuto`.

5. **Honest health**. `HealthCheck` returns
   [`deps.Health`](../../../internal/deps/manager.go#L102) with both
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
     ([`manager.go:188-207`](../../../internal/deps/manager.go#L188-L207)).

7. **Panic recovery + stable IDs**. `HealthCheck` implementations MAY
   panic (real-world `calibredb` and Ollama bugs do). Use
   [`deps.CheckedHealth`](../../../internal/deps/health.go) for
   user-visible health, and keep reconciler / registry loops keyed by
   the ID captured at `Register` time. Do not call `DependencyID`,
   `HealthCheck`, `EnsureRunning`, `Stop`, publisher hooks, or cache
   change hooks before the local panic boundary is installed; one bad
   Manager must never abort a reconcile pass, restart request, shutdown
   fan-out, or request goroutine.

8. **No raw HTTP/exec from outside Manager**. Code that needs to talk
   to Calibre or Ollama goes through the Manager's `Endpoint()` (for
   Ollama) or the existing `internal/calibre.Writer` (for Calibre).
   Don't add new shell-outs from elsewhere — the Manager is the single
   integration seam for ModeAuto/ModeExternal switching.

## Related Skills

- [dependency-autohost](../dependency-autohost/SKILL.md) — parent skill: invariant index,
  rationale, enforcement layers, playbook, and common mistakes.
- [settings-registry](../settings-registry/SKILL.md) — the per-key
  settings contract assumed by invariant 3.

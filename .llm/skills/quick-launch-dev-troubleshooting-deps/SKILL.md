---
name: "quick-launch-dev-troubleshooting-deps"
description: "Recover the dev dependency stack: /api/deps health.phase=failed triage with dev-deps-doctor.sh, dep-state-init failure causes (removed Calibre env var, ambiguous migrations), stale managed dep containers, host-port conflict semantics, containerized LIT_LEDGER_DOCKER_HOST_REPO_ROOT failures, warmup diagnostics, restart-loop symptom→remediation mapping, and failure reason expectations. Use when dev.sh --with-deps leaves a dep failed."
metadata:
  trigger: "deps stack failure, /api/deps health, dev-deps-doctor, dep-state-init, bind source path does not exist, host port conflict, restart loop, dep-data-dir-unwritable, managed-by lit-ledger-supervisor"
  category: "feature"
---

# Skill: Dev Troubleshooting — Deps Stack

Child of [quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md); the launcher
policy that produces these failures lives in
[quick-launch-dev](../quick-launch-dev/SKILL.md).

If `/api/deps` reports `health.phase=failed` after `dev.sh --with-deps`:
check the reconciler's slog output for the dep. Manual recovery:
`curl -X POST http://localhost:$port/api/deps/<id>/ensure`. Code path:
[`internal/deps/reconciler.go::TriggerEnsure`](../../../internal/deps/reconciler.go).

When the supervisor socket exists but a managed dep is exited/restarting,
run the dedicated read-only doctor:

```bash
bash scripts/dev-deps-doctor.sh
```

Use it before changing permissions or retrying containers manually. The doctor
is responsible for surfacing the resolved host-path env, host directory stats,
managed dep state/restart count, health tail, and recent logs in one place.

For the native-dev dep-state ownership plan, expect exactly one bounded
auto-heal attempt before the doctor/runbook path becomes operator-visible. That
attempt is only valid for the repo-backed allowlist
`data/calibre-config`, `data/calibre-config/Calibre Library`, and
`.dev/state/ollama`. If the launcher cannot repair ownership directly from the
host shell, it may fall back to a short-lived Docker helper for that same
allowlist. Do not extend the fallback to arbitrary bind paths or named
volumes, and do not auto-heal from containerized-dev launchers.

If the supervisor never came up because the init helper failed first, inspect
the matching `dep-state-init` container logs. The usual causes are:

- `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH has been removed` — switch to
  `SUPERVISOR_CALIBRE_CONFIG_HOST_PATH`
- `Calibre migration is ambiguous` — both `data/calibre-libraries` and
  `data/calibre-config` contain data
- `Ollama ... import is ambiguous` — both legacy `data/ollama` and the new
  target (`.dev/state/ollama` in dev or the volume mount in production) contain
  data

Resolve the ambiguity by keeping one authoritative copy; the helper is
supposed to refuse guessing.

If `lit-ledger-calibre` or `lit-ledger-ollama` still exist from an older
launcher run, do not debug them as live supervisor output. Managed-dev
launchers are expected to delete stale `managed-by=lit-ledger-supervisor`
dep containers before compose bring-up; a surviving same-name container now
points to cleanup drift or a foreign name collision that must be resolved
before retrying startup.

For host-port conflicts, the launchers should already skip occupied
defaults and print the selected Calibre/Ollama endpoints. If a caller sets
`SUPERVISOR_CALIBRE_HOST_PORT` or `SUPERVISOR_OLLAMA_HOST_PORT`
explicitly, that value is authoritative; Docker create/start failures such
as `address already in use` mean the operator-provided port must change.

If the launcher runs inside a container and exits with a
`LIT_LEDGER_DOCKER_HOST_REPO_ROOT` diagnostic, set that variable to the host
path that backs the checkout mounted inside the dev container. The host
Docker daemon cannot resolve `/workspaces/...` unless that exact path exists
on the host.

For warmup failures, do not stop at the phase string. The reconciler's
`warmup elapsed before healthy: ...` diagnostic should preserve the latest
manager/supervisor health reason, including Docker healthcheck tail output
or non-running container state, so `/activity/dep/<id>` has a concrete next
probe.

If the doctor shows a restart loop, treat that as a symptom and follow the
underlying remediation:

- `bind source path does not exist` → host-bind contract / host path fix
- `read-only file system` or init `Permission denied` → runtime-spec mismatch
- bootstrap write `permission denied` under the dep data dir → native-dev
  allowlisted-path auto-heal may run once; otherwise ownership or data-dir
  writability fix
- no dep container / failed init helper → storage-cutover migration or removed
  env-var fix before retrying the stack

Failure reason/remediation expectations for this path:

- native-dev should name the concrete failing dep-state path and whether
  auto-heal was skipped, attempted, or exhausted
- `dep-data-dir-unwritable` is the expected diagnosis/remediation family when
  the bind exists but bootstrap writes still fail
- production/standalone should not imply automatic mutation; they should point
  to the host path or volume to repair and, when available, this runbook

## Related Skills

- [quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md) — parent skill and
  symptom index.
- [dependency-autohost](../dependency-autohost/SKILL.md) — the
  supervisor/dep contract behind these failure modes.

---
name: "quick-launch-dev"
description: "Developer convenience scripts for local dev (NOT CI/CD or production). Owns the mandatory reliability policy for scripts/dev.sh, scripts/dev.ps1, and web/vite.config.ts: backend-first startup, fail-fast supervision, health SLOs, supervisor parity, and dynamic dep ports."
metadata:
  trigger: "quick-launch, dev script, dev.sh, dev.ps1, port finding, dev server, Vite proxy, reliability policy, health timeout, supervisor parity, with-deps, no-deps"
  category: "feature"
---

## When to Use

Developer convenience scripts for local development. NOT for CI/CD
or production deployments.

## Mandatory Reliability Policy

Changes to `scripts/dev.sh`, `scripts/dev.ps1`, `scripts/dev.test.sh`,
or `web/vite.config.ts` MUST preserve this policy:

1. **Backend-first startup**: start backend, wait healthy, then start frontend.
2. **Fail-fast supervision**: if frontend exits unexpectedly, fail full script and cleanup.
3. **Health SLO policy**: cold start timeout 60s, warm start timeout 20s by default.
4. **Configurable timeout env vars**:
   `LIT_LEDGER_DEV_STARTUP_MODE` (`cold|warm`),
   `LIT_LEDGER_DEV_HEALTH_TIMEOUT_COLD_SEC`,
   `LIT_LEDGER_DEV_HEALTH_TIMEOUT_WARM_SEC`.
5. **FD preflight in Bash on Linux/macOS**:
   auto-raise soft `ulimit -n` when possible;
   fail with explicit remediation if still below target.
6. **Watcher resilience**: optional Vite polling must be opt-in via env flags;
   default behavior remains performant (non-polling).
7. **Test enforcement**: update behavior tests for any relevant behavior
   change (`scripts/dev.test.sh` for Bash, `scripts/dev.ps1.test.ps1`
   for PowerShell; shared behavior changes must update both suites).
8. **Inotify preflight on Linux**: detect constrained
   `max_user_instances` / `max_user_watches` and auto-engage
   `LIT_LEDGER_VITE_USE_POLLING=1` as a non-failing fallback. Honor user-set
   `LIT_LEDGER_VITE_USE_POLLING` only when its value is truthy by Vite's own
   interpretation (`1|true|yes`, case-insensitive); falsy literals
   (e.g. `0`, `false`) are overridden to `1` with a loud WARN naming
   the original value, because reliability beats stubborn obedience that
   crashes. Operator escape hatch: `LIT_LEDGER_DEV_AUTO_POLLING=0`.
9. **One-shot EMFILE/ENOSPC recovery**: on frontend watcher-error exit,
   restart exactly once with `LIT_LEDGER_VITE_USE_POLLING=1` (overriding any
   preset falsy user value with a loud WARN); fail fast if the restarted
   frontend also exits with watcher-error or any non-zero status.
   Operator escape hatch: `LIT_LEDGER_DEV_EMFILE_RESTART=0`.
10. **Supervisor parity (mandatory)**: `dev.sh` MUST keep the
    dependency-stack boundary honest. Either start the supervisor sidecar
    via `docker/docker-compose.dev-deps.yml` so the natively-running Go
    server can dial `${REPO_ROOT}/.dev/run/supervisor.sock` for auto-mode
    Calibre/Ollama, OR export `LIT_LEDGER_DEPS_DEV_FALLBACK=1` so the
    backend wiring (`internal/api/deps_wiring.go`) flips auto-mode dep
    resolution to external for the running process only (no settings
    persistence). Both modes are visible in the boot log; never let the
    script fall into a state where auto-mode is in force but no supervisor
    is running, because the resulting
    `dial unix … no such file or directory` error is precisely the bug
    this clause exists to prevent. CLI flags `--with-deps` / `--no-deps`
    are explicit overrides; `LIT_LEDGER_DEV_WITH_DEPS=1|true|yes` is the
    env fallback; auto-detect (via `docker info`) is the default. Dev bind-
    mount mode MUST set `SUPERVISOR_SOCKET_DIR_CHMOD_POLICY=relaxed` on the
    sidecar, while production keeps the strict default.
11. **Dependency host ports are dynamic unless explicit**: when launching
    the dev supervisor stack, `scripts/dev.sh` and
    `scripts/dev-deps-up.sh` MUST assign `SUPERVISOR_CALIBRE_HOST_PORT`
    and `SUPERVISOR_OLLAMA_HOST_PORT` with the same occupied-port skip
    discipline as the API/Vite ports before composing the stack. Caller-set
    values are honored after TCP-port validation; unset values start at
    Calibre `8181` / Ollama `11434` and increment when occupied. `OLLAMA_URL`
    MUST be derived from the selected Ollama port so a local host Ollama on
    `11434` cannot hijack managed-dev traffic.
12. **Container dev host-path contract**: when the dev launcher itself runs
    inside a container but talks to the host Docker daemon, it MUST NOT pass
    the in-container checkout path as a Docker bind source. Operators must
    set `LIT_LEDGER_DOCKER_HOST_REPO_ROOT` to the host filesystem path
    mounted at the container repo path; launchers fail before compose when
    this is missing.
13. **Dep state paths follow the permanent cutover**: dev launchers must
    create `data/calibre-config` and `.dev/state/ollama`, never revive
    `data/calibre-libraries` or repo-tracked `data/ollama` as defaults.
    `scripts/dep-state-init.sh` owns the one-time Calibre move and Ollama
    legacy import, rejects `SUPERVISOR_CALIBRE_LIBRARY_HOST_PATH`, and refuses
    ambiguous old+new populated state instead of guessing.
14. **Managed-dev dep startup is host-preflighted and fail-closed**:
    before compose, launchers must remove stale
    `managed-by=lit-ledger-supervisor` dep containers, run the host-side
    `scripts/dep-state-init.sh` preflight, and refuse startup if
    `docker compose config` cannot prove the rendered
    `SUPERVISOR_*_HOST_PATH` values match the launcher's expected host paths.
    Native-dev dep-state ownership auto-heal, if implemented, must stay
    bounded to one attempt per launch and only for the repo-path allowlist
    `data/calibre-config`, `data/calibre-config/Calibre Library`, and
    `.dev/state/ollama`. A short-lived Docker helper may be used only as a
    fallback for that same allowlist. Containerized-dev and
    production/standalone semantics stay non-mutating: surface failure
    reasons/remediations, do not silently `chown` arbitrary host paths or
    named volumes.

If these constraints cannot be maintained, stop and request user guidance.

---

## Preflight, Watcher Fallbacks, and Recovery

FD/inotify preflight, EMFILE/ENOSPC handling, Vite watcher guidance,
deps-stack health recovery, and the process-cleanup pattern all live in
[quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md).
That sibling is the operator-facing reference when a launch fails or a
watcher fallback triggers.

## Children

| Child                                                              | Covers                                                                              |
| ------------------------------------------------------------------ | ----------------------------------------------------------------------------------- |
| [quick-launch-dev-ports](../quick-launch-dev-ports/SKILL.md)       | Port-finding idioms (Bash/PowerShell), Vite `--strictPort false`, script invocation |
| [quick-launch-dev-env-vars](../quick-launch-dev-env-vars/SKILL.md) | Environment variable contract, reliability knobs, health poll pattern               |
| [quick-launch-dev-output](../quick-launch-dev-output/SKILL.md)     | OSC-8 clickable URLs, bundled OTel collector startup, future extensions             |

---

## Related Skills

- [quick-launch-dev-troubleshooting](../quick-launch-dev-troubleshooting/SKILL.md) —
  FD/inotify preflight, EMFILE/ENOSPC fallbacks, deps-stack recovery,
  process cleanup, and the dev script test surface.
- [otel-first-logging](../otel-first-logging/SKILL.md) — bundled OTLP collector
  startup contract.

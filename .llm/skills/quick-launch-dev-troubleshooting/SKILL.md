---
name: "quick-launch-dev-troubleshooting"
description: "Diagnose and recover from common dev.sh / dev.ps1 startup failures (FD limits, inotify saturation, EMFILE/ENOSPC, deps stack health)"
metadata:
  trigger: "dev script troubleshooting, EMFILE, ENOSPC, inotify, max_user_instances, max_user_watches, watcher fallback, deps stack failure, /api/deps health, fd preflight"
  category: "feature"
---

# Skill: Quick-Launch Dev Troubleshooting

**Trigger**: A dev-launch script run failed at preflight, during health
wait, or with a watcher / deps-stack error; or you are extending the
preflight / fallback logic.

---

## When to Use

- `scripts/dev.sh` exited with an FD/inotify remediation banner
- Vite frontend died with `EMFILE`/`ENOSPC` or watcher errors
- `/api/deps` reports `health.phase=failed` after `dev.sh --with-deps`
- Adding a new preflight, fallback, or remediation hint

## When NOT to Use

- Authoring or modifying the core dev startup contract — see
  [quick-launch-dev](../quick-launch-dev/SKILL.md).
- Production deploys; this skill is local-dev only.

---

## Symptom Index

| Symptom                                                                                                   | Where to look                                                         |
| --------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| FD/inotify banner, `EMFILE`/`ENOSPC`, polling questions, orphan processes                                 | […-preflight](../quick-launch-dev-troubleshooting-preflight/SKILL.md) |
| `/api/deps` failed, dep-state-init errors, host-path/port conflicts                                       | […-deps](../quick-launch-dev-troubleshooting-deps/SKILL.md)           |
| Windows npm launch, `@lit-ledger/api-client` import failure, stale Vite shim, backend health-wait timeout | […-frontend](../quick-launch-dev-troubleshooting-frontend/SKILL.md)   |

## Children

| Child                                                                                                | Covers                                                                                                                                 |
| ---------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| [quick-launch-dev-troubleshooting-preflight](../quick-launch-dev-troubleshooting-preflight/SKILL.md) | FD/inotify preflight, EMFILE/ENOSPC remediations, Vite polling guidance, process cleanup                                               |
| [quick-launch-dev-troubleshooting-deps](../quick-launch-dev-troubleshooting-deps/SKILL.md)           | Deps stack health, dep-state-init failures, host-path/port diagnostics, restart-loop triage                                            |
| [quick-launch-dev-troubleshooting-frontend](../quick-launch-dev-troubleshooting-frontend/SKILL.md)   | Windows npm shim, workspace `@lit-ledger/api-client` resolution, stale Vite shim, backend health-wait timeout, dev script test surface |

---

## Related Skills

- [quick-launch-dev](../quick-launch-dev/SKILL.md) — parent skill: reliability
  policy, env-var contract, port-finding, OSC-8 URLs, health poll.
- [otel-first-logging](../otel-first-logging/SKILL.md) — bundled OTEL collector
  startup is fail-loud unless opted out.

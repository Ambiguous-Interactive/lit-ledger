---
name: "calibre-multi-library-scheduling"
description: "Calibre per-library scheduling invariants: calibre_schedules keyed by (library_id, kind) with XOR cron/interval_seconds CHECK, 60-second interval floor enforced at the API, SchedulerService on gocron/v2 with DB reload, UpdateScheduleTick persistence with clock-skew clamp, panic recovery, per-registration locking, schedule-generation admission checks, and stale-edit 404 semantics. Use when touching the scheduler or calibre schedules."
metadata:
  trigger: "calibre_schedules, SchedulerService, gocron, interval_seconds, cron, clock-skew clamp, UpdateScheduleTick, panic recovery, schedule generation, per-registration lock"
  category: "feature"
---

# Skill: Calibre Multi-Library — Scheduling

Child of [calibre-multi-library](../calibre-multi-library/SKILL.md); the do-not-regress
checklist lives in the parent.

- Schedules live in `calibre_schedules`, keyed by
  `(library_id, kind)` where `kind IN ('sync','backup')`.
- XOR constraint: exactly one of `cron` and `interval_seconds` is
  non-NULL. CHECK enforces it; tests assert both the "neither" and
  "both" rejections.
- Interval floor: **60 seconds**. Reject lower values at the API layer
  with HTTP 400 before the DB sees them.
- Runtime: `SchedulerService` wraps `gocron/v2` in-process. It reloads
  every schedule from the DB on startup. It is not durable across
  process restarts beyond what the DB already persists.
- Tick persistence: `db.UpdateScheduleTick` writes `last_run_at`,
  `last_status` (`success`|`failure`), `last_error` (stack trace on
  panic), and advances `next_run_at`.
- **Clock-skew clamp**: `UpdateScheduleTick` bounds the observed run time
  by the current clock, then raises it to `created_at` when necessary.
  This keeps the schedule history valid through backward clock steps.
- **Panic recovery**: tick handlers run under a `defer recover()` that
  persists `last_status='failure'` with the stack trace in
  `last_error`. One panic must not crash the scheduler.
- Use the same per-registration lock for sync publication and registration
  edits or removal. Read Calibre metadata and files outside the lock.
- An obsolete sync must stop before publishing its next catalog change.
  Publish its final presence and tombstones with sync-log completion under
  the same lock.
- A timer captures the schedule generation at creation. Verify that
  generation on admission and in the same SQL statement that writes tick
  results. Skip tick writeback if eligibility could not be verified. SQLite
  can reuse both schedule and registration IDs, even when
  the new schedule has the same cadence. Order the persisted start and
  status event with schedule mutations, then let scans and backups run
  outside the scheduler lock. Retire affected timers when the registration is removed.
- Match the observed generation in the schedule PUT's conditional update.
  A stale edit returns 404 without an update event. A successful edit returns the original run history.

## Related Skills

- [calibre-multi-library](../calibre-multi-library/SKILL.md) — parent skill: overview and
  do-not-regress checklist.
- [calibre-multi-library-api-ui](../calibre-multi-library-api-ui/SKILL.md) —
  the schedule CRUD endpoints and their validation rules.
- [go-concurrency](../go-concurrency/SKILL.md) — scheduler lock patterns.

-- 015_calibre_schedules.sql
-- Per-library sync and backup schedules.
-- All tables use STRICT mode. Timestamps are INTEGER (Unix milliseconds).
--
-- Each row is either cron-driven (`cron` not null) or interval-driven
-- (`interval_seconds` not null) -- exactly one must be set (XOR). Intervals
-- are floored at 60 seconds because Calibre metadata.db reads on large
-- libraries routinely take 5-30s, so a tighter floor invites job pileup.
-- The pair (library_id, kind) is unique -- a library has at most one sync
-- schedule and at most one backup schedule at a time.
--
-- `idx_calibre_schedules_enabled_next_run` is a partial index that supports
-- the scheduler's hot-path poll
--   SELECT ... WHERE enabled = 1 AND next_run_at <= ? ORDER BY next_run_at
-- without a full scan and without indexing disabled rows.

CREATE TABLE calibre_schedules (
    id               INTEGER PRIMARY KEY,
    library_id       INTEGER NOT NULL REFERENCES calibre_libraries(id) ON DELETE CASCADE,
    kind             TEXT    NOT NULL CHECK (kind IN ('sync','backup')),
    cron             TEXT,
    interval_seconds INTEGER,
    enabled          INTEGER NOT NULL DEFAULT 1,
    next_run_at      INTEGER,
    last_run_at      INTEGER,
    last_status      TEXT,
    last_error       TEXT,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    CHECK ((cron IS NOT NULL AND interval_seconds IS NULL)
        OR (cron IS NULL AND interval_seconds IS NOT NULL)),
    CHECK (cron IS NULL OR length(cron) > 0),
    CHECK (interval_seconds IS NULL OR interval_seconds >= 60),
    CHECK (enabled IN (0, 1)),
    CHECK (last_status IS NULL
           OR last_status IN ('success', 'failure', 'skipped', 'running')),
    CHECK (next_run_at IS NULL OR next_run_at > 0),
    CHECK (last_run_at IS NULL OR last_run_at > 0),
    -- Clock-skew note (R2-4): the scheduler must clamp
    --   last_run_at = max(now, created_at)
    -- to survive NTP backward steps. Without the clamp, an NTP correction
    -- that moves the wall clock earlier than created_at would cause the
    -- first scheduler tick for a just-created row to violate this CHECK
    -- and the tick write would be rolled back. The clamp is enforced in
    -- the Phase 5 scheduler service + tests; this CHECK is the DB-level
    -- safety net that catches any future callers that forget it.
    CHECK (last_run_at IS NULL OR last_run_at >= created_at),
    UNIQUE(library_id, kind)
) STRICT;

-- Partial index: the scheduler only polls enabled rows, and including
-- disabled rows would bloat the index for no benefit.
CREATE INDEX idx_calibre_schedules_enabled_next_run
    ON calibre_schedules(next_run_at) WHERE enabled = 1;

-- next_run_at must not move backward on UPDATE except when the scheduler
-- clears it (NULL). This prevents accidental "re-fire immediately" bugs.
CREATE TRIGGER calibre_schedules_next_run_monotonic
BEFORE UPDATE OF next_run_at ON calibre_schedules
FOR EACH ROW
WHEN NEW.next_run_at IS NOT NULL
  AND OLD.next_run_at IS NOT NULL
  AND NEW.next_run_at < OLD.next_run_at
BEGIN
    SELECT RAISE(ABORT, 'calibre_schedules.next_run_at must not move backward');
END;

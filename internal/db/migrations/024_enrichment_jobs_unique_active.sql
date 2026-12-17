-- 024_enrichment_jobs_unique_active.sql
-- Storage-layer guard for the single-active-job invariant.
--
-- The application-level guard in services.EnrichmentJobService.Enqueue
-- calls GetActiveJob (reader pool) before CreateJob (writer pool). Two
-- concurrent goroutines can both observe "no active job" between the
-- read and the write — the invariant is in-process, not cross-process.
-- This partial unique index closes that window: SQLite rejects the
-- second insert with SQLITE_CONSTRAINT_UNIQUE, which Enqueue catches
-- and surfaces as ErrJobInProgress with the existing job's id.
--
-- The index is partial so completed/failed/cancelled rows can coexist
-- (the operator's history grows unbounded). The index is over the
-- constant expression `1` so EVERY active row buckets to the same key;
-- the second insert into that bucket fails the unique constraint
-- regardless of whether the first row is 'queued' or 'running'. (A
-- naive `UNIQUE(status) WHERE status IN ('queued','running')` would
-- permit one queued AND one running to coexist — exactly the race we
-- are trying to forbid — so it is NOT what we want here.)
--
-- Additive change: the existing idx_enrichment_jobs_status from 023
-- remains in place to support GetActiveJob's `status IN (...)` lookup
-- — the partial unique index is the cheaper guard, not a replacement
-- for the broader read path.

CREATE UNIQUE INDEX idx_enrichment_jobs_one_active
    ON enrichment_jobs((1))
    WHERE status IN ('queued', 'running');

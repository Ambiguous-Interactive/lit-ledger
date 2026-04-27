-- 023_enrichment_jobs.sql
-- Persistent bulk metadata enrichment job state. The single-active-job
-- invariant is enforced at the application level (services.EnrichmentJobService.
-- Enqueue rejects with ErrJobInProgress when GetActiveJob returns non-nil);
-- the schema permits multiple completed/failed/cancelled rows so operators
-- retain a history of past runs.
--
-- Two tables:
--   enrichment_jobs       — one row per submitted job (queued/running/...)
--   enrichment_job_books  — child rows recording per-book outcome
--
-- All timestamps are INTEGER milliseconds since the Unix epoch, matching the
-- models.UnixTime convention used elsewhere in the schema (see migration
-- 015_calibre_schedules.sql for prior art).
--
-- Why filter_json is stored:
--   When a job completes the operator can audit which filter produced the
--   result set; the resolved book-id list lives in enrichment_job_books, so
--   filter_json is metadata-only and is never replayed against the live
--   library (which would surprise-include books added after enqueue).
--
-- ON DELETE CASCADE on the child table keeps the operator-visible "Delete
-- old job history" affordance (a future Phase) trivial: a single DELETE on
-- the parent removes the per-book audit rows atomically.
--
-- The status CHECK lists the legal terminal + transient values; transitions
-- between them are enforced at the repository layer (illegal moves return
-- a Go-side error rather than a DB constraint violation, so the failure
-- surfaces with a clearer caller-visible message).

CREATE TABLE enrichment_jobs (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    status          TEXT    NOT NULL CHECK(status IN ('queued','running','completed','failed','cancelled')),
    filter_json     TEXT    NOT NULL,
    total_books     INTEGER NOT NULL DEFAULT 0,
    processed_books INTEGER NOT NULL DEFAULT 0,
    succeeded_books INTEGER NOT NULL DEFAULT 0,
    failed_books    INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    started_at      INTEGER,
    finished_at     INTEGER,
    last_error      TEXT
);

-- Index for GetActiveJob (status IN ('queued','running')) and for the
-- status-tab views in the UI history panel.
CREATE INDEX idx_enrichment_jobs_status ON enrichment_jobs(status);
-- Index for the recent-jobs ListJobs query (ORDER BY created_at DESC).
CREATE INDEX idx_enrichment_jobs_created_at ON enrichment_jobs(created_at DESC);

CREATE TABLE enrichment_job_books (
    job_id       INTEGER NOT NULL REFERENCES enrichment_jobs(id) ON DELETE CASCADE,
    book_id      INTEGER NOT NULL,
    status       TEXT    NOT NULL CHECK(status IN ('pending','succeeded','failed','skipped')),
    error        TEXT,
    processed_at INTEGER,
    PRIMARY KEY (job_id, book_id)
);

-- Composite index supports both the ListJobBooks paginated query and the
-- worker's per-book status updates. Putting status second lets a partial
-- per-status filter still benefit from the index seek on job_id.
CREATE INDEX idx_enrichment_job_books_job_status
    ON enrichment_job_books(job_id, status);

-- 047_enrichment_library_scope.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent additive library scope column lives in
-- migrations/043_enrichment_library_scope.sql.
-- The column intentionally remains nullable for rolling deploy compatibility.
-- Postgres uses DEFAULT 1 as the old-binary effective-default mechanism for
-- rows inserted by a binary that does not yet bind library_id. Do not convert
-- this rollout column to NOT NULL without a separate compatibility plan. The
-- single-active-job partial unique index (baseline 027) is intentionally left
-- untouched: it stays global (one active job server-wide).

ALTER TABLE enrichment_jobs
    ADD COLUMN library_id BIGINT REFERENCES libraries(id) ON DELETE RESTRICT DEFAULT 1;
UPDATE enrichment_jobs SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_enrichment_jobs_library_id ON enrichment_jobs(library_id);

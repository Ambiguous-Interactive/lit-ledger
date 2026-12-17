-- 043_enrichment_library_scope.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive library scope column lives in
-- migrations/postgres/047_enrichment_library_scope.sql.
-- Phase 6 library scope for bulk metadata enrichment jobs. enrichment_jobs
-- gains a nullable library_id so its routes can move from instance-admin-only
-- into per-library library-admin enforcement, mirroring the books ownership
-- stamp in migration 040 and the sync scope in migration 042. Every job
-- belongs to exactly one library; the resolved per-book set in
-- enrichment_job_books is already constrained to that library at enqueue time,
-- so only the parent row carries the dimension. The column stays nullable
-- during rollout because older binaries do not bind it; an AFTER INSERT repair
-- trigger claims omitted values for the migration-created default library. The
-- single-active-job partial unique index (migration 024) is intentionally left
-- untouched: it stays global (one active job server-wide).

ALTER TABLE enrichment_jobs ADD COLUMN library_id INTEGER REFERENCES libraries(id) ON DELETE RESTRICT;
UPDATE enrichment_jobs SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_enrichment_jobs_library_id ON enrichment_jobs(library_id);

CREATE TRIGGER enrichment_jobs_library_id_default_ai
AFTER INSERT ON enrichment_jobs
WHEN NEW.library_id IS NULL
BEGIN
    UPDATE enrichment_jobs SET library_id = 1 WHERE id = NEW.id;
END;

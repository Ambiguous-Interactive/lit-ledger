-- lit-ledger:db-portability portable
--
-- DB-backed job leases (Phase 10 server readiness): one row per background
-- job name. During a rolling deploy the old and the new container contend
-- for the same row; only the holder of the unexpired lease runs the job's
-- side effects, so enrichments, syncs, backups, and cleanup sweeps never
-- double-run while both containers are live. owner_token identifies the
-- acquiring process so renew and release only ever affect the holder's own
-- lease, and expires_at (unix milliseconds, matching the models.UnixTime
-- convention) lets a crashed holder's lease be stolen after the TTL instead
-- of blocking the job forever.
CREATE TABLE job_leases (
    job_name    TEXT PRIMARY KEY,
    owner_token TEXT NOT NULL,
    expires_at  BIGINT NOT NULL
);

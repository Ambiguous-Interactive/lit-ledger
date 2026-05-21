-- 031_session_refresh.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent additive session-refresh schema lives in
-- migrations/029_session_refresh.sql.
-- Session refresh + rotation support for Phase 4. This migration is
-- additive: it adds two nullable BIGINT columns to the existing `sessions`
-- table so old binaries keep their current write paths during rolling
-- deploys. Existing rows correctly default to NULL/NULL.
--
-- NULL semantics:
--   lineage_id           NULL = this row is its own rotation-family root;
--                        otherwise it points at the family root's session id.
--   absolute_expires_at  NULL = NOT refreshable (recovery sessions and any
--                        legacy session created before refresh support);
--                        otherwise it is the absolute lifetime cap that the
--                        sliding per-session TTL is clamped to on rotation.

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS lineage_id BIGINT;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS absolute_expires_at BIGINT;

CREATE INDEX IF NOT EXISTS idx_sessions_lineage_id ON sessions(lineage_id) WHERE lineage_id IS NOT NULL;

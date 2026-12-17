-- 029_session_refresh.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive session-refresh schema lives in
-- migrations/postgres/031_session_refresh.sql.
-- Session refresh + rotation support for Phase 4. This migration is
-- additive: it adds two nullable columns to the existing STRICT `sessions`
-- table (ADD COLUMN with INTEGER, nullable, no default is allowed on a
-- STRICT table), so old binaries keep their current write paths during
-- rolling deploys. Existing rows correctly default to NULL/NULL.
--
-- NULL semantics:
--   lineage_id           NULL = this row is its own rotation-family root;
--                        otherwise it points at the family root's session id.
--   absolute_expires_at  NULL = NOT refreshable (recovery sessions and any
--                        legacy session created before refresh support);
--                        otherwise it is the absolute lifetime cap that the
--                        sliding per-session TTL is clamped to on rotation.

ALTER TABLE sessions ADD COLUMN lineage_id INTEGER;
ALTER TABLE sessions ADD COLUMN absolute_expires_at INTEGER;

CREATE INDEX idx_sessions_lineage_id ON sessions(lineage_id) WHERE lineage_id IS NOT NULL;

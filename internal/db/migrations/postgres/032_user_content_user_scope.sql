-- 032_user_content_user_scope.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent per-user scoping schema lives in
-- migrations/030_user_content_user_scope.sql.
--
-- BREAKING CHANGE — requires a full stop/start restart, NOT rolling-deploy
-- safe. Replacing the single-column `UNIQUE(book_id)` with the composite
-- `UNIQUE(user_id, book_id)` removes the unique index a previously-shipped
-- binary's `ON CONFLICT(book_id)` upsert targets, so an old instance running
-- concurrently with the new schema errors on rating/review/status writes.
-- Per-user scoping is fundamentally incompatible with `UNIQUE(book_id)`. This
-- is an accepted trade-off at the current single-node/pre-production stage;
-- strict expand/contract for uniqueness-key changes is deferred to the Phase 10
-- AWS multi-instance work. Operators must stop the old binary before applying
-- this migration and start the new one.
--
-- Phase 5 (Per-User Profiles And Data Migration): make the three core
-- "reading data" tables — user_ratings, user_reviews, reading_status —
-- per-user. Each table gains a nullable `user_id` BIGINT column referencing
-- users(id) ON DELETE CASCADE, and its single-column `UNIQUE(book_id)`
-- becomes the composite `UNIQUE(user_id, book_id)` so two different users
-- can each hold their own rating/review/status for the same book.
--
-- Dual-path backfill of pre-existing single-user rows. There are two upgrade
-- orderings and each is handled by a different, complementary backfill:
--   1. Already-bootstrapped, THEN migrate (the common upgrade path): a row
--      already exists in identity_bootstrap (id = 1, created by migration 029
--      which runs before this one, so the table is safe to reference here).
--      The UPDATE below stamps each pre-existing row (still user_id IS NULL
--      right after the ADD COLUMN) with that completed bootstrap admin's id via
--      `(SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)`,
--      and runs BEFORE the constraint swap. Because BootstrapFirstAdmin only
--      ever runs once and would never run again for such an instance, doing the
--      backfill here is the only thing that keeps those rows visible to the new
--      per-user queries.
--   2. Migrate, THEN bootstrap (a fresh install): identity_bootstrap is empty,
--      so the EXISTS guard prevents the UPDATE from touching any rows and the
--      rows remain orphaned (user_id = NULL).
--      IdentityBootstrapRepository.BootstrapFirstAdmin (see
--      internal/db/identity.go) later UPDATEs every `user_id IS NULL` row to
--      the new admin's id in the same transaction that creates that admin.
-- The EXISTS guard when bootstrap is incomplete is exactly what defers case 2
-- to BootstrapFirstAdmin; the two paths never collide because each only
-- touches rows the other left untouched.
--
-- This mirrors the SQLite migration's column/index outcome exactly. Unlike
-- SQLite, Postgres can drop and add named constraints in place, so no
-- table rebuild is needed. The inline `UNIQUE(book_id)` in the baseline
-- (migration 027) is auto-named `<table>_book_id_key` by Postgres; we drop
-- it (IF EXISTS, matching the idempotent style of migration 031) and add
-- the composite constraint.
--
-- Why neither backfill path can collide on the new composite UNIQUE: the
-- UPDATE stamps every matched row with the SAME completed-bootstrap admin id
-- (or is a no-op on the fresh-install path, leaving them all NULL). The legacy
-- `UNIQUE(book_id)` guaranteed at most one row per book_id, so a single owner
-- value yields distinct (user_id, book_id) tuples; and NULLs are DISTINCT in a
-- Postgres UNIQUE constraint, so no (NULL, book_id) pair can duplicate another.

-- --- user_ratings -----------------------------------------------------------
ALTER TABLE user_ratings ADD COLUMN IF NOT EXISTS user_id BIGINT REFERENCES users(id) ON DELETE CASCADE;
UPDATE user_ratings
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);
ALTER TABLE user_ratings DROP CONSTRAINT IF EXISTS user_ratings_book_id_key;
ALTER TABLE user_ratings ADD CONSTRAINT user_ratings_user_id_book_id_key UNIQUE (user_id, book_id);
CREATE INDEX IF NOT EXISTS idx_user_ratings_user_id ON user_ratings(user_id);

-- --- user_reviews -----------------------------------------------------------
ALTER TABLE user_reviews ADD COLUMN IF NOT EXISTS user_id BIGINT REFERENCES users(id) ON DELETE CASCADE;
UPDATE user_reviews
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);
ALTER TABLE user_reviews DROP CONSTRAINT IF EXISTS user_reviews_book_id_key;
ALTER TABLE user_reviews ADD CONSTRAINT user_reviews_user_id_book_id_key UNIQUE (user_id, book_id);
CREATE INDEX IF NOT EXISTS idx_user_reviews_user_id ON user_reviews(user_id);

-- --- reading_status ---------------------------------------------------------
ALTER TABLE reading_status ADD COLUMN IF NOT EXISTS user_id BIGINT REFERENCES users(id) ON DELETE CASCADE;
UPDATE reading_status
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);
ALTER TABLE reading_status DROP CONSTRAINT IF EXISTS reading_status_book_id_key;
ALTER TABLE reading_status ADD CONSTRAINT reading_status_user_id_book_id_key UNIQUE (user_id, book_id);
CREATE INDEX IF NOT EXISTS idx_reading_status_user_id ON reading_status(user_id);
-- Supports the per-user CountByStatus aggregation (WHERE user_id = ? GROUP BY status).
CREATE INDEX IF NOT EXISTS idx_reading_status_user_status ON reading_status(user_id, status);

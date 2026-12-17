-- 033_user_content_push_user_scope.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent per-user scoping schema lives in
-- migrations/031_user_content_push_user_scope.sql.
--
-- ADDITIVE / SCHEMA-COMPATIBLE — NOT a breaking change. Unlike migration 032
-- (which swapped a uniqueness key), this migration only ADDS a nullable
-- `user_id` column and a supporting index to push_subscriptions and
-- device_registrations. The pre-existing GLOBAL uniqueness invariants are left
-- completely intact: push_subscriptions.endpoint stays globally UNIQUE (the
-- inline UNIQUE in baseline migration 027) and device_registrations.device_token
-- stays globally UNIQUE (idx_device_registrations_token from baseline migration
-- 027). No DROP / ALTER COLUMN / DROP CONSTRAINT is performed, so a previously
-- shipped binary that INSERTs without user_id keeps working (the column is
-- nullable and defaults to NULL) and its endpoint/device_token writes still
-- target the same unchanged unique indexes.
--
-- Important mixed-version constraint: this migration's UPDATE can only backfill
-- rows that exist when it runs. Migration 034 and the runtime repository repair
-- path handle later old-binary inserts by stamping remaining NULL-user rows to
-- the completed bootstrap admin. Operators relying on rolling deployment must
-- run the full migration set through 034 before considering the new per-user
-- push/device APIs fully repaired.
--
-- Phase 5 (Per-User Profiles And Data Migration): make web push subscriptions
-- and SNS device registrations user-owned so each account sees only its own
-- registrations while the system broadcast paths continue to enumerate every
-- row. Each table gains a nullable `user_id` BIGINT column referencing users(id)
-- ON DELETE CASCADE, plus an index for the per-user list/delete queries.
--
-- Dual-path backfill of pre-existing single-user rows. This mirrors the
-- migration-032 reasoning exactly. There are two upgrade orderings, each
-- handled by a different, complementary backfill:
--   1. Already-bootstrapped, THEN migrate (the common upgrade path): a row
--      already exists in identity_bootstrap (id = 1, created by Postgres
--      migration 029 which runs before this one, so the table is safe to
--      reference here). The UPDATE below stamps each pre-existing row (still
--      user_id IS NULL right after the ADD COLUMN) with that completed
--      bootstrap admin's id via `(SELECT completed_by_user_id FROM
--      identity_bootstrap WHERE id = 1)`. Because BootstrapFirstAdmin only ever
--      runs once and would never run again for such an instance, doing the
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
-- Neither backfill path can violate any unique constraint: endpoint /
-- device_token uniqueness is unchanged by this migration, and user_id carries
-- no unique constraint at all, so stamping every row to a single owner (or
-- leaving them all NULL) is always accepted. The ADD COLUMN / CREATE INDEX use
-- IF NOT EXISTS for idempotent re-runs, matching the style of migration 032.

-- --- push_subscriptions ------------------------------------------------------
ALTER TABLE push_subscriptions ADD COLUMN IF NOT EXISTS user_id BIGINT REFERENCES users(id) ON DELETE CASCADE;
UPDATE push_subscriptions
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);
CREATE INDEX IF NOT EXISTS idx_push_subscriptions_user_id ON push_subscriptions(user_id);

-- --- device_registrations ----------------------------------------------------
ALTER TABLE device_registrations ADD COLUMN IF NOT EXISTS user_id BIGINT REFERENCES users(id) ON DELETE CASCADE;
UPDATE device_registrations
SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)
WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1);
CREATE INDEX IF NOT EXISTS idx_device_registrations_user_id ON device_registrations(user_id);

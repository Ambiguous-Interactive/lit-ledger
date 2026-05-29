-- 036_personal_recommendation_user_scope.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent per-user scoping schema lives in
-- migrations/postgres/038_personal_recommendation_user_scope.sql.
--
-- BREAKING CHANGE — requires a full stop/start restart, NOT rolling-deploy
-- safe. Replacing the composite `UNIQUE(book_id, contact_id)` with the
-- per-user `UNIQUE(user_id, book_id, contact_id)` removes the unique index a
-- previously-shipped binary's writes target, so an old instance running
-- concurrently with the new schema would no longer enforce the same
-- duplicate-prevention key. Per-user scoping of recommendations is
-- fundamentally incompatible with the old global `UNIQUE(book_id, contact_id)`.
-- This is an accepted trade-off at the current single-node/pre-production stage;
-- strict expand/contract for uniqueness-key changes is deferred to the Phase 10
-- AWS multi-instance work. Operators must stop the old binary before applying
-- this migration and start the new one.
--
-- Phase 5 (Per-User Profiles And Data Migration): make personal_recommendations
-- — the last remaining per-user content table — truly per-user. The table gains
-- a nullable `user_id` column referencing users(id) ON DELETE CASCADE, and its
-- composite `UNIQUE(book_id, contact_id)` becomes the per-user
-- `UNIQUE(user_id, book_id, contact_id)` so two different users can each
-- recommend the same book to the same contact.
--
-- Dual-path backfill of pre-existing single-user rows. There are two upgrade
-- orderings and each is handled by a different, complementary backfill:
--   1. Already-bootstrapped, THEN migrate (the common upgrade path): a row
--      already exists in identity_bootstrap (id = 1, created by migration 027
--      which runs before this one, so the table is safe to reference here).
--      The copy below stamps each pre-existing row with that completed
--      bootstrap admin's id via `(SELECT completed_by_user_id FROM
--      identity_bootstrap WHERE id = 1)`. Because BootstrapFirstAdmin only ever
--      runs once and would never run again for such an instance, doing the
--      backfill here is the only thing that keeps those rows visible to the new
--      per-user queries.
--   2. Migrate, THEN bootstrap (a fresh install): identity_bootstrap is empty,
--      so the subquery yields NULL and the copied rows are left orphaned
--      (user_id = NULL). IdentityBootstrapRepository.BootstrapFirstAdmin (see
--      internal/db/identity.go) later UPDATEs every `user_id IS NULL` row to
--      the new admin's id in the same transaction that creates that admin.
-- The subquery returning NULL when bootstrap is incomplete is exactly what
-- defers case 2 to BootstrapFirstAdmin; the two paths never collide because
-- each only touches rows the other left untouched.
--
-- Neither backfill path can collide on the new
-- `UNIQUE(user_id, book_id, contact_id)`: the pre-migration
-- `UNIQUE(book_id, contact_id)` invariant guaranteed at most one row per
-- (book, contact) pair, so stamping every row to a single user (or leaving them
-- all NULL) always yields distinct (user_id, book_id, contact_id) tuples. On
-- the NULL path, NULLs are DISTINCT in a SQLite UNIQUE index, so every
-- (NULL, book_id, contact_id) tuple is treated as unique regardless.
--
-- Why the table-rebuild pattern (vs. ALTER TABLE)? SQLite cannot drop the
-- auto-created index backing an inline `UNIQUE(book_id, contact_id)` constraint
-- — there is no `ALTER TABLE ... DROP CONSTRAINT` and no way to name/drop the
-- implicit unique index — so we rebuild the table: create
-- `personal_recommendations_new` with the new shape, copy rows (the stamped or
-- NULL owner into the new user_id slot), drop the old table, rename
-- `personal_recommendations_new` into place, then recreate every index.
--
-- Why the rebuild is transaction-safe with PRAGMA foreign_keys ON:
-- internal/db/migrate.go runs every migration inside a single transaction
-- and SQLite forbids toggling `PRAGMA foreign_keys` mid-transaction. A
-- DROP TABLE on a table that is the *target* of a foreign key would
-- normally be unsafe, but personal_recommendations is a LEAF table —
-- nothing references it (it only references books(id) / contacts(id) /
-- users(id)) — so dropping and recreating it cannot orphan any child rows.
-- The DROP/CREATE round-trip is fully contained in the migration transaction;
-- a partial failure rolls the whole file back.

CREATE TABLE personal_recommendations_new (
    id         INTEGER PRIMARY KEY,
    book_id    INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    contact_id INTEGER NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
    user_id    INTEGER REFERENCES users(id) ON DELETE CASCADE,
    note       TEXT,
    created_at INTEGER NOT NULL,
    UNIQUE(user_id, book_id, contact_id)
) STRICT;

INSERT INTO personal_recommendations_new (id, book_id, contact_id, user_id, note, created_at)
SELECT id, book_id, contact_id, (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1), note, created_at FROM personal_recommendations;

DROP TABLE personal_recommendations;
ALTER TABLE personal_recommendations_new RENAME TO personal_recommendations;

CREATE INDEX idx_personal_recommendations_book_id ON personal_recommendations(book_id);
CREATE INDEX idx_personal_recommendations_contact_id ON personal_recommendations(contact_id);
CREATE INDEX idx_personal_recommendations_user_id ON personal_recommendations(user_id);

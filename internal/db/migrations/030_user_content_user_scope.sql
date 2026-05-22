-- 030_user_content_user_scope.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent per-user scoping schema lives in
-- migrations/postgres/032_user_content_user_scope.sql.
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
-- per-user. Each table gains a nullable `user_id` column referencing
-- users(id) ON DELETE CASCADE, and its single-column `UNIQUE(book_id)`
-- becomes the composite `UNIQUE(user_id, book_id)` so two different users
-- can each hold their own rating/review/status for the same book.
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
-- Neither backfill path can collide on the new `UNIQUE(user_id, book_id)`: the
-- pre-migration `UNIQUE(book_id)` invariant guaranteed at most one row per
-- book, so stamping every row to a single user (or leaving them all NULL)
-- always yields distinct (user_id, book_id) tuples.
--
-- Why the table-rebuild pattern (vs. ALTER TABLE)? SQLite cannot drop the
-- auto-created index backing an inline `UNIQUE(book_id)` constraint — there
-- is no `ALTER TABLE ... DROP CONSTRAINT` and no way to name/drop the
-- implicit unique index — so we rebuild each table: create `<t>_new` with
-- the new shape, copy rows (NULL into the new user_id slot), drop the old
-- table, rename `<t>_new` into place, then recreate every index.
--
-- Why the rebuild is transaction-safe with PRAGMA foreign_keys ON:
-- internal/db/migrate.go runs every migration inside a single transaction
-- and SQLite forbids toggling `PRAGMA foreign_keys` mid-transaction. A
-- DROP TABLE on a table that is the *target* of a foreign key would
-- normally be unsafe, but all three of these tables are LEAF tables —
-- nothing references them (only they reference books(id) / users(id)) — so
-- dropping and recreating them cannot orphan any child rows. The
-- DROP/CREATE round-trip is fully contained in the migration transaction;
-- a partial failure rolls the whole file back.
--
-- Why the copy cannot collide on the new composite UNIQUE: each SELECT below
-- stamps every copied row with the SAME value — either the completed bootstrap
-- admin's id (already-bootstrapped path) or NULL (fresh-install path). The
-- legacy `UNIQUE(book_id)` invariant guaranteed at most one row per book_id, so
-- the copy can never produce two rows sharing a book_id. With a single owner
-- value, every (owner, book_id) tuple is therefore distinct; and on the NULL
-- path, NULLs are DISTINCT in a SQLite UNIQUE index, so every (NULL, book_id)
-- tuple is treated as unique regardless.

-- --- user_ratings -----------------------------------------------------------
CREATE TABLE user_ratings_new (
    id         INTEGER PRIMARY KEY,
    book_id    INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    user_id    INTEGER REFERENCES users(id) ON DELETE CASCADE,
    rating     INTEGER NOT NULL CHECK(rating >= 1 AND rating <= 5),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(user_id, book_id)
) STRICT;

INSERT INTO user_ratings_new (id, book_id, user_id, rating, created_at, updated_at)
SELECT id, book_id, (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1), rating, created_at, updated_at FROM user_ratings;

DROP TABLE user_ratings;
ALTER TABLE user_ratings_new RENAME TO user_ratings;

CREATE INDEX idx_user_ratings_book_id ON user_ratings(book_id);
CREATE INDEX idx_user_ratings_rating ON user_ratings(rating);
CREATE INDEX idx_user_ratings_user_id ON user_ratings(user_id);

-- --- user_reviews -----------------------------------------------------------
CREATE TABLE user_reviews_new (
    id                INTEGER PRIMARY KEY,
    book_id           INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    user_id           INTEGER REFERENCES users(id) ON DELETE CASCADE,
    review_text       TEXT    NOT NULL,
    contains_spoilers INTEGER NOT NULL DEFAULT 0,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    UNIQUE(user_id, book_id)
) STRICT;

INSERT INTO user_reviews_new (id, book_id, user_id, review_text, contains_spoilers, created_at, updated_at)
SELECT id, book_id, (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1), review_text, contains_spoilers, created_at, updated_at FROM user_reviews;

DROP TABLE user_reviews;
ALTER TABLE user_reviews_new RENAME TO user_reviews;

CREATE INDEX idx_user_reviews_book_id ON user_reviews(book_id);
CREATE INDEX idx_user_reviews_user_id ON user_reviews(user_id);

-- --- reading_status ---------------------------------------------------------
CREATE TABLE reading_status_new (
    id          INTEGER PRIMARY KEY,
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    user_id     INTEGER REFERENCES users(id) ON DELETE CASCADE,
    status      TEXT    NOT NULL CHECK(status IN ('want_to_read', 'reading', 'read', 'abandoned')),
    started_at  INTEGER,
    finished_at INTEGER,
    updated_at  INTEGER NOT NULL,
    UNIQUE(user_id, book_id)
) STRICT;

INSERT INTO reading_status_new (id, book_id, user_id, status, started_at, finished_at, updated_at)
SELECT id, book_id, (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1), status, started_at, finished_at, updated_at FROM reading_status;

DROP TABLE reading_status;
ALTER TABLE reading_status_new RENAME TO reading_status;

CREATE INDEX idx_reading_status_book_id ON reading_status(book_id);
CREATE INDEX idx_reading_status_status ON reading_status(status);
CREATE INDEX idx_reading_status_user_id ON reading_status(user_id);
-- Supports the per-user CountByStatus aggregation (WHERE user_id = ? GROUP BY status).
CREATE INDEX idx_reading_status_user_status ON reading_status(user_id, status);

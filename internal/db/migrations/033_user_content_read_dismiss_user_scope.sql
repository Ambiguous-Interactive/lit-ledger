-- 033_user_content_read_dismiss_user_scope.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent per-user read/dismiss-state schema lives in
-- migrations/postgres/035_user_content_read_dismiss_user_scope.sql.
--
-- ADDITIVE / SCHEMA-COMPATIBLE — NOT a breaking change. Unlike session 068
-- (which swapped a uniqueness key on the user-content tables, a deliberate
-- restart-required migration), this migration only ADDS two per-user join
-- tables and leaves the existing GLOBAL flag columns and their indexes
-- completely intact:
--   * notifications.is_read (idx_notifications_read_created) is RETAINED.
--   * recommendations.dismissed (idx_recommendations_dismissed) is RETAINED.
-- The notifications and recommendations rows themselves STAY global broadcast
-- rows — per-user TARGETING / OWNERSHIP of those rows is a Phase 6 concern and
-- is explicitly OUT OF SCOPE here. Only the read/dismiss STATE becomes
-- per-user, computed by the new read paths via a LEFT JOIN on these join
-- tables. No DROP / RENAME / DROP COLUMN / DROP INDEX is performed, so an old
-- binary that still writes/reads is_read / dismissed keeps working unchanged
-- during a rolling deploy. The global columns are vestigial for NEW reads (the
-- per-user join is authoritative) but are kept for old-binary compatibility.
--
-- Phase 5 (Per-User Profiles And Data Migration): make notification read state
-- and recommendation dismissals user-owned so each account tracks its own read
-- / dismissed state independently. Two new join tables carry the per-user
-- state; each row's existence IS the flag (a present row means read / dismissed
-- for that user). read_at / dismissed_at store Unix MILLISECONDS to match the
-- parent timestamp convention (models.UnixTime; notifications.created_at and
-- recommendations.generated_at are both stored as millis), so backfilling them
-- from the parent row's timestamp is unit-consistent.
--
-- Dual-path backfill of the pre-existing single-user flags. This mirrors the
-- migration-031 reasoning exactly. There are two upgrade orderings, each
-- handled by a different, complementary backfill:
--   1. Already-bootstrapped, THEN migrate (the common upgrade path): a row
--      already exists in identity_bootstrap (id = 1, created by SQLite
--      migration 027 which runs before this one, so the table is safe to
--      reference here). For every notification with is_read = 1 (and every
--      recommendation with dismissed = 1), the INSERT...SELECT below creates
--      a per-user join row for the completed bootstrap admin
--      (`(SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1)`),
--      stamping read_at / dismissed_at from the parent row's timestamp. Because
--      BootstrapFirstAdmin only ever runs once and would never run again for
--      such an instance, doing the backfill here is the only thing that keeps
--      that read/dismiss state visible to the new per-user queries.
--   2. Migrate, THEN bootstrap (a fresh install): identity_bootstrap is empty,
--      so the EXISTS guard prevents the INSERT...SELECT from inserting any
--      rows; the flags stay carried only by the global columns until
--      IdentityBootstrapRepository.BootstrapFirstAdmin (see
--      internal/db/identity.go) inserts the join rows for the new admin in the
--      same transaction that creates that admin.
-- The EXISTS guard when bootstrap is incomplete is exactly what defers case 2
-- to BootstrapFirstAdmin; the two paths never collide because each only
-- inserts join rows the other left uninserted. ON CONFLICT DO NOTHING keeps
-- both paths idempotent should they ever overlap.
--
-- Neither backfill path can violate any constraint: the join tables are empty
-- before this migration, the parent FKs are satisfied by construction
-- (INSERT...SELECT only references existing parent ids), and ON CONFLICT
-- DO NOTHING on the composite PK makes a duplicate insert a no-op.

-- --- notification read state -------------------------------------------------
CREATE TABLE notification_read_state (
    notification_id INTEGER NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
    user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    read_at         INTEGER NOT NULL,
    PRIMARY KEY (notification_id, user_id)
) STRICT;
CREATE INDEX idx_notification_read_state_user_id ON notification_read_state(user_id);

INSERT INTO notification_read_state (notification_id, user_id, read_at)
SELECT n.id, (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1), n.created_at
FROM notifications n
WHERE n.is_read = 1
  AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1)
ON CONFLICT DO NOTHING;

-- --- recommendation dismissals -----------------------------------------------
CREATE TABLE recommendation_dismissals (
    recommendation_id INTEGER NOT NULL REFERENCES recommendations(id) ON DELETE CASCADE,
    user_id           INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    dismissed_at      INTEGER NOT NULL,
    PRIMARY KEY (recommendation_id, user_id)
) STRICT;
CREATE INDEX idx_recommendation_dismissals_user_id ON recommendation_dismissals(user_id);

INSERT INTO recommendation_dismissals (recommendation_id, user_id, dismissed_at)
SELECT r.id, (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = 1), r.generated_at
FROM recommendations r
WHERE r.dismissed = 1
  AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = 1)
ON CONFLICT DO NOTHING;

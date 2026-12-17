-- 036_user_preferences.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent per-user preferences schema lives in
-- migrations/034_user_preferences.sql.
--
-- ADDITIVE / NET-NEW — NOT a breaking change and NOT a backfill. Unlike
-- migrations 032-035 (which made already-existing single-user reading data,
-- push/device ownership, and notification read / recommendation dismiss STATE
-- per-user, each carrying a dual-path backfill of the pre-existing global flag),
-- per-user preferences are brand new: there was NEVER a prior global preference
-- row anywhere in the schema, so there is NOTHING to migrate. This migration only
-- ADDS one per-user table and touches no existing table, column, or index.
--
-- Absence-of-row == defaults. A user that has never written preferences simply
-- has NO row in user_preferences. The service layer
-- (services.ProfileService.GetProfile / UpdateProfile, backed by
-- db.UserPreferenceRepository.Get returning ErrNotFound) resolves a missing row
-- to models.DefaultUserPreferences(). The defaults therefore live in Go, not in
-- the SQL DEFAULT '{}' (which only guards a partially-populated INSERT); an empty
-- JSON document deserializes into the zero-value typed struct, and the service
-- composes the real defaults from the absent-row signal rather than from '{}'.
--
-- Rolling-deploy safe. Because the table is net-new and read only by the new
-- profile/preferences code paths, an OLD binary deployed alongside this schema
-- simply never references user_preferences and is wholly unaffected; a NEW binary
-- reading a user with no row falls back to defaults. There is therefore no
-- backfill INSERT...SELECT here and NO change to
-- IdentityBootstrapRepository.BootstrapFirstAdmin (internal/db/identity.go):
-- backfill in migrations 032-035 existed precisely because those slices had prior
-- global state to claim for the first admin; this slice has none, so the bootstrap
-- admin (like every other user) just gets default preferences on first read until
-- it writes its own.
--
-- user_id is the PRIMARY KEY (one preferences document per user) and FK-cascades
-- from users(id), so deleting a user removes its preferences row and no extra
-- index is needed for the user_id lookup. notification_preferences and
-- reading_preferences are stored as JSON TEXT documents (matching the
-- enrichment_jobs.filter_json precedent in internal/db/enrichment_jobs.go);
-- the typed sub-structs are marshalled/unmarshalled in
-- internal/db/user_preferences.go. created_at / updated_at are BIGINT storing
-- Unix MILLISECONDS to match the models.UnixTime convention used everywhere else.
-- CREATE TABLE IF NOT EXISTS keeps the migration idempotent on re-runs, matching
-- the style of migration 035 (Postgres stream).
CREATE TABLE IF NOT EXISTS user_preferences (
    user_id                  BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    notification_preferences TEXT NOT NULL DEFAULT '{}',
    reading_preferences      TEXT NOT NULL DEFAULT '{}',
    created_at               BIGINT NOT NULL,
    updated_at               BIGINT NOT NULL
);

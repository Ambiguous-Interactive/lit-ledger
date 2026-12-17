-- 041_notification_library_scope.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive notification scope column lives in
-- migrations/postgres/045_notification_library_scope.sql.
-- Phase 6 library-scoped notifications. notifications gain a nullable
-- library_id: a non-NULL value scopes the notification to that library's
-- active members; a NULL value is a SYSTEM notification visible only to
-- instance admins. The column stays nullable during rollout because older
-- binaries do not bind it (their INSERTs omit library_id, which is exactly the
-- SYSTEM/NULL case and harmless until a producer threads a library id through).
-- ON DELETE CASCADE because a deleted library's notifications are meaningless.
-- SQLite permits ADD COLUMN with a nullable REFERENCES on a STRICT table when
-- the implicit default is NULL, which is the case here.

ALTER TABLE notifications ADD COLUMN library_id INTEGER REFERENCES libraries(id) ON DELETE CASCADE;

-- One-time backfill of pre-existing rows ONLY. Rows that predate this migration
-- were authored in the global-broadcast era and belong to the default library
-- (id = 1). Guard with an EXISTS check on the default library so fresh /
-- not-yet-seeded installs (no library row 1 yet) do not churn rows by rewriting
-- NULL to NULL. Mirrors the rolling-deploy-compat EXISTS-guard convention.
UPDATE notifications SET library_id = 1 WHERE library_id IS NULL AND EXISTS (SELECT 1 FROM libraries WHERE id = 1);

CREATE INDEX idx_notifications_library_id ON notifications(library_id);

-- DELIBERATELY NO NULL->1 default-repair trigger (unlike books / source_configs
-- / import_history in migration 040). For those tables NULL library_id is an
-- old-binary omission that must be reclaimed to the default library. For
-- NOTIFICATIONS, NULL is a MEANINGFUL value: it denotes a SYSTEM
-- (instance-admin-only) notification. A NULL->1 repair trigger would silently
-- promote every intentional system notification into the default library,
-- leaking admin-only notifications to that library's members. The one-time
-- guarded backfill above only touches pre-existing rows authored before this
-- column existed; new SYSTEM notifications keep their NULL library_id.

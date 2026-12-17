-- 045_notification_library_scope.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent additive notification scope column lives in
-- migrations/041_notification_library_scope.sql.
-- Phase 6 library-scoped notifications. notifications gain a nullable
-- library_id: a non-NULL value scopes the notification to that library's
-- active members; a NULL value is a SYSTEM notification visible only to
-- instance admins. The column stays nullable (NO column default) during
-- rollout because older binaries omit it on INSERT (the SYSTEM/NULL case) and
-- because NULL is a meaningful, intentional value here, not an omission to
-- reclaim. ON DELETE CASCADE because a deleted library's notifications are
-- meaningless.

ALTER TABLE notifications
    ADD COLUMN library_id BIGINT REFERENCES libraries(id) ON DELETE CASCADE;

-- One-time backfill of pre-existing rows ONLY. Rows authored in the
-- global-broadcast era belong to the default library (id = 1). Guard with an
-- EXISTS check on the default library so fresh / not-yet-seeded installs do not
-- churn rows by rewriting NULL to NULL.
UPDATE notifications SET library_id = 1 WHERE library_id IS NULL AND EXISTS (SELECT 1 FROM libraries WHERE id = 1);

CREATE INDEX idx_notifications_library_id ON notifications(library_id);

-- DELIBERATELY NO NULL->1 default-repair: unlike books/source_configs ownership
-- (where NULL is an old-binary omission to reclaim), NOTIFICATIONS treat NULL
-- as a MEANINGFUL value denoting a SYSTEM (instance-admin-only) notification.
-- Repairing NULL->1 would leak admin-only notifications into the default
-- library's member views. New SYSTEM notifications keep their NULL library_id.

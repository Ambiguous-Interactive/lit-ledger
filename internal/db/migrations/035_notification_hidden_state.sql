-- 035_notification_hidden_state.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent per-user hidden-state schema lives in
-- migrations/postgres/037_notification_hidden_state.sql.
--
-- Notification rows are global broadcast content. This table records the
-- authenticated users that have hidden a notification from their own inbox so a
-- public DELETE /api/notifications/:id cannot remove the shared row for every
-- account. A row's existence means "hidden for this user"; the parent
-- notification still cascades hidden/read state when internal retention purges
-- old broadcast rows.

CREATE TABLE notification_hidden_state (
    notification_id INTEGER NOT NULL REFERENCES notifications(id) ON DELETE CASCADE,
    user_id         INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    hidden_at       INTEGER NOT NULL,
    PRIMARY KEY (notification_id, user_id)
) STRICT;

CREATE INDEX idx_notification_hidden_state_user_id ON notification_hidden_state(user_id);

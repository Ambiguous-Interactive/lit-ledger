-- 008_notifications.sql
-- Notification system: persistent notifications.

CREATE TABLE notifications (
    id         INTEGER PRIMARY KEY,
    type       TEXT    NOT NULL CHECK(type IN ('success', 'error', 'warning', 'info')),
    title      TEXT    NOT NULL,
    body       TEXT,
    category   TEXT    NOT NULL,
    is_read    INTEGER NOT NULL DEFAULT 0,
    metadata   TEXT,
    created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_notifications_read_created ON notifications(is_read, created_at DESC);
CREATE INDEX idx_notifications_category ON notifications(category);

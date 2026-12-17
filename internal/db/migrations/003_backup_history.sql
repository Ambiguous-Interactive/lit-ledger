CREATE TABLE backup_history (
    id           INTEGER PRIMARY KEY,
    filename     TEXT    NOT NULL,
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    type         TEXT    NOT NULL DEFAULT 'manual',
    status       TEXT    NOT NULL DEFAULT 'running',
    started_at   INTEGER NOT NULL,
    completed_at INTEGER,
    error_message TEXT,
    notes        TEXT
) STRICT;

CREATE INDEX idx_backup_history_started_at ON backup_history(started_at);

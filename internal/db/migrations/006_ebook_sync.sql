-- Ebook builder sync configuration and event tracking.
-- All tables use STRICT mode. Timestamps are INTEGER (Unix milliseconds).

CREATE TABLE ebook_sync_configs (
    id              INTEGER PRIMARY KEY,
    name            TEXT    NOT NULL,
    method          TEXT    NOT NULL,  -- 'folder_watch', 'webhook'
    folder_path     TEXT,
    file_patterns   TEXT    NOT NULL DEFAULT '*.epub,*.pdf,*.mobi,*.cbz,*.azw3,*.fb2,*.djvu',
    webhook_secret  TEXT,
    is_active       INTEGER NOT NULL DEFAULT 1,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
) STRICT;

CREATE TABLE ebook_sync_events (
    id              INTEGER PRIMARY KEY,
    config_id       INTEGER REFERENCES ebook_sync_configs(id) ON DELETE SET NULL,
    source          TEXT    NOT NULL,  -- 'folder_watch', 'webhook', 'manual'
    file_path       TEXT,
    file_name       TEXT    NOT NULL,
    format          TEXT    NOT NULL,
    status          TEXT    NOT NULL DEFAULT 'pending',  -- 'pending', 'processing', 'completed', 'failed'
    book_id         INTEGER REFERENCES books(id) ON DELETE SET NULL,
    error_message   TEXT,
    created_at      INTEGER NOT NULL,
    completed_at    INTEGER
) STRICT;

CREATE INDEX idx_ebook_sync_events_config ON ebook_sync_events(config_id);
CREATE INDEX idx_ebook_sync_events_status ON ebook_sync_events(status);
CREATE INDEX idx_ebook_sync_events_created ON ebook_sync_events(created_at);

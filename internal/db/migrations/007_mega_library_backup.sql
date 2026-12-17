-- Mega Library backup history and file manifest tables.

CREATE TABLE IF NOT EXISTS mega_backup_history (
    id                    INTEGER PRIMARY KEY,
    source_path           TEXT    NOT NULL,
    destination_path      TEXT    NOT NULL,
    backup_type           TEXT    NOT NULL DEFAULT 'manual',
    status                TEXT    NOT NULL DEFAULT 'pending',
    total_files           INTEGER NOT NULL DEFAULT 0,
    total_size            INTEGER NOT NULL DEFAULT 0,
    files_copied          INTEGER NOT NULL DEFAULT 0,
    bytes_copied          INTEGER NOT NULL DEFAULT 0,
    files_skipped         INTEGER NOT NULL DEFAULT 0,
    metadata_db_backed_up INTEGER NOT NULL DEFAULT 0,
    verification_status   TEXT    NOT NULL DEFAULT '',
    verification_details  TEXT    NOT NULL DEFAULT '',
    error_message         TEXT    NOT NULL DEFAULT '',
    started_at            INTEGER NOT NULL DEFAULT (unixepoch() * 1000),
    completed_at          INTEGER,
    duration_ms           INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE IF NOT EXISTS mega_backup_manifest (
    id            INTEGER PRIMARY KEY,
    backup_id     INTEGER NOT NULL,
    file_path     TEXT    NOT NULL,
    relative_path TEXT    NOT NULL,
    file_size     INTEGER NOT NULL,
    mod_time      INTEGER NOT NULL,
    sha256_hash   TEXT    NOT NULL DEFAULT '',
    created_at    INTEGER NOT NULL DEFAULT (unixepoch() * 1000),
    FOREIGN KEY (backup_id) REFERENCES mega_backup_history(id) ON DELETE CASCADE
) STRICT;

CREATE INDEX IF NOT EXISTS idx_mega_backup_manifest_backup_id ON mega_backup_manifest(backup_id);
CREATE INDEX IF NOT EXISTS idx_mega_backup_manifest_relative_path ON mega_backup_manifest(backup_id, relative_path);
CREATE INDEX IF NOT EXISTS idx_mega_backup_history_status ON mega_backup_history(status);

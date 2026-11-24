-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent tables and constraints live in postgres/054_upload_sessions.sql.
CREATE TABLE upload_sessions (
    id TEXT NOT NULL CHECK(length(id) = 36),
    library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    uploader_user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    file_name TEXT NOT NULL,
    size_bytes INTEGER NOT NULL CHECK(size_bytes > 0),
    sha256 TEXT NOT NULL,
    storage_key TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL CHECK(status IN ('uploading', 'uploaded', 'rejected')),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    discarded_at INTEGER,
    purge_requested_at INTEGER,
    CHECK(discarded_at IS NULL OR status = 'rejected'),
    CHECK((purge_requested_at IS NULL AND length(sha256) = 64)
        OR (purge_requested_at IS NOT NULL AND status = 'rejected' AND file_name = '' AND sha256 = '')),
    PRIMARY KEY(library_id, uploader_user_id, id)
) STRICT;

CREATE INDEX idx_upload_sessions_pending_library ON upload_sessions(library_id)
    WHERE discarded_at IS NULL;
CREATE INDEX idx_upload_sessions_uploader ON upload_sessions(uploader_user_id);
CREATE INDEX idx_upload_sessions_pending_key ON upload_sessions(storage_key)
    WHERE discarded_at IS NULL;

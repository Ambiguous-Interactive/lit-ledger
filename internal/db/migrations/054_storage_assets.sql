-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: the equivalent migration uses BIGINT catalog keys and timestamps.
ALTER TABLE upload_sessions ADD COLUMN published_at INTEGER;

CREATE TABLE storage_assets (
    id TEXT PRIMARY KEY NOT NULL CHECK (length(id) = 36),
    library_id INTEGER REFERENCES libraries(id) ON DELETE SET NULL,
    edition_id INTEGER REFERENCES editions(id) ON DELETE SET NULL,
    uploader_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    source_upload_key TEXT UNIQUE,
    storage_key TEXT NOT NULL UNIQUE,
    provider TEXT NOT NULL CHECK (provider = 'local'),
    format TEXT NOT NULL CHECK (format = 'epub'),
    content_type TEXT NOT NULL CHECK (content_type = 'application/epub+zip'),
    size_bytes INTEGER NOT NULL CHECK (size_bytes > 0),
    sha256 TEXT NOT NULL CHECK (length(sha256) = 64),
    original_filename TEXT NOT NULL,
    scan_status TEXT NOT NULL CHECK (scan_status = 'clean'),
    created_at INTEGER NOT NULL,
    published_at INTEGER,
    CHECK (published_at IS NOT NULL OR source_upload_key IS NOT NULL)
) STRICT;

CREATE INDEX idx_storage_assets_edition ON storage_assets(edition_id);
CREATE INDEX idx_storage_assets_library ON storage_assets(library_id);
CREATE INDEX idx_storage_assets_uploader ON storage_assets(uploader_user_id);
CREATE INDEX idx_storage_assets_cleanup ON storage_assets(id) WHERE edition_id IS NULL OR library_id IS NULL;

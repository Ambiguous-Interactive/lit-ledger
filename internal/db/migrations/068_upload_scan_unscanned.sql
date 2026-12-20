-- 068_upload_scan_unscanned.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: the equivalent CHECK widenings live in
-- migrations/postgres/072_upload_scan_unscanned.sql.
-- Scannerless deployments record the explicit "unscanned" verdict so
-- validated uploads stay reviewable and publishable; SQLite cannot alter an
-- inline CHECK, so both upload_sessions and storage_assets rebuild in place
-- with the widened constraint. Neither table has children, so the copy-aside
-- dance only needs to preserve the rows themselves.

CREATE TABLE upload_sessions_068_new (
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
    epub_title TEXT NOT NULL DEFAULT '',
    epub_creator TEXT NOT NULL DEFAULT '',
    validation_error TEXT NOT NULL DEFAULT ''
        CHECK (validation_error IN ('', 'invalid_epub', 'content_mismatch')),
    scan_status TEXT NOT NULL DEFAULT ''
        CHECK (scan_status IN ('', 'scanning', 'clean', 'unscanned', 'infected', 'failed')),
    review_book_id INTEGER REFERENCES books(id) ON DELETE SET NULL,
    review_edition_id INTEGER REFERENCES editions(id) ON DELETE SET NULL,
    review_new_edition INTEGER NOT NULL DEFAULT 0 CHECK (review_new_edition IN (0, 1)),
    published_at INTEGER,
    CHECK(discarded_at IS NULL OR status = 'rejected'),
    CHECK((purge_requested_at IS NULL AND length(sha256) = 64)
        OR (purge_requested_at IS NOT NULL AND status = 'rejected' AND file_name = '' AND sha256 = '')),
    PRIMARY KEY(library_id, uploader_user_id, id)
) STRICT;

INSERT INTO upload_sessions_068_new (
    id, library_id, uploader_user_id, file_name, size_bytes, sha256, storage_key,
    status, created_at, updated_at, discarded_at, purge_requested_at,
    epub_title, epub_creator, validation_error, scan_status,
    review_book_id, review_edition_id, review_new_edition, published_at
)
SELECT
    id, library_id, uploader_user_id, file_name, size_bytes, sha256, storage_key,
    status, created_at, updated_at, discarded_at, purge_requested_at,
    epub_title, epub_creator, validation_error, scan_status,
    review_book_id, review_edition_id, review_new_edition, published_at
FROM upload_sessions;
DROP TABLE upload_sessions;
ALTER TABLE upload_sessions_068_new RENAME TO upload_sessions;

CREATE INDEX idx_upload_sessions_pending_library ON upload_sessions(library_id)
    WHERE discarded_at IS NULL;
CREATE INDEX idx_upload_sessions_uploader ON upload_sessions(uploader_user_id);
CREATE INDEX idx_upload_sessions_pending_key ON upload_sessions(storage_key)
    WHERE discarded_at IS NULL;
CREATE INDEX idx_upload_sessions_epub_validation ON upload_sessions(storage_key)
    WHERE status = 'uploaded' AND epub_title = '' AND purge_requested_at IS NULL;
CREATE INDEX idx_upload_sessions_scan_queue ON upload_sessions(storage_key)
    WHERE status = 'uploaded' AND epub_title <> '' AND purge_requested_at IS NULL
        AND scan_status IN ('', 'scanning', 'failed');
CREATE INDEX idx_upload_sessions_review_book ON upload_sessions(review_book_id) WHERE review_book_id IS NOT NULL;
CREATE INDEX idx_upload_sessions_review_edition ON upload_sessions(review_edition_id) WHERE review_edition_id IS NOT NULL;

CREATE TABLE storage_assets_068_new (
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
    scan_status TEXT NOT NULL CHECK (scan_status IN ('clean', 'unscanned')),
    created_at INTEGER NOT NULL,
    published_at INTEGER,
    epub_cover_path TEXT NOT NULL DEFAULT '',
    epub_cover_checked INTEGER NOT NULL DEFAULT 0 CHECK (epub_cover_checked IN (0, 1)),
    epub_extended_cover_path TEXT,
    CHECK (published_at IS NOT NULL OR source_upload_key IS NOT NULL)
) STRICT;

INSERT INTO storage_assets_068_new (
    id, library_id, edition_id, uploader_user_id, source_upload_key, storage_key,
    provider, format, content_type, size_bytes, sha256, original_filename,
    scan_status, created_at, published_at,
    epub_cover_path, epub_cover_checked, epub_extended_cover_path
)
SELECT
    id, library_id, edition_id, uploader_user_id, source_upload_key, storage_key,
    provider, format, content_type, size_bytes, sha256, original_filename,
    scan_status, created_at, published_at,
    epub_cover_path, epub_cover_checked, epub_extended_cover_path
FROM storage_assets;
DROP TABLE storage_assets;
ALTER TABLE storage_assets_068_new RENAME TO storage_assets;

CREATE INDEX idx_storage_assets_edition ON storage_assets(edition_id);
CREATE INDEX idx_storage_assets_library ON storage_assets(library_id);
CREATE INDEX idx_storage_assets_uploader ON storage_assets(uploader_user_id);
CREATE INDEX idx_storage_assets_cleanup ON storage_assets(id) WHERE edition_id IS NULL OR library_id IS NULL;
CREATE INDEX idx_storage_assets_pending_cover ON storage_assets (id)
    WHERE epub_cover_checked = 0 AND epub_cover_path = '' AND published_at IS NOT NULL
        AND edition_id IS NOT NULL AND library_id IS NOT NULL;
CREATE INDEX idx_storage_assets_pending_extended_cover ON storage_assets (id)
    WHERE epub_extended_cover_path IS NULL AND epub_cover_path = '' AND published_at IS NOT NULL
        AND edition_id IS NOT NULL AND library_id IS NOT NULL
        AND provider = 'local' AND format = 'epub' AND scan_status IN ('clean', 'unscanned');
CREATE INDEX idx_storage_assets_coverless_epub ON storage_assets (id)
    WHERE epub_extended_cover_path = '' AND epub_cover_path = '' AND published_at IS NOT NULL
        AND edition_id IS NOT NULL AND library_id IS NOT NULL
        AND provider = 'local' AND format = 'epub' AND scan_status IN ('clean', 'unscanned');

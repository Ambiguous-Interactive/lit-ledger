-- 069_storage_assets_s3_provider.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: the equivalent CHECK widening lives in
-- migrations/postgres/073_storage_assets_s3_provider.sql.
-- Publications on an S3 deployment record the backend that holds their
-- bytes, so the provider CHECK widens from 'local' to the configured
-- kinds ('local', 's3'). SQLite cannot alter an inline CHECK, so
-- storage_assets rebuilds in place with the widened constraint. Rows copy
-- verbatim: old binaries only ever insert 'local', which the widened CHECK
-- still accepts, and the provider-filtered partial indexes keep their
-- 'local' predicates until cover indexing follows the asset store onto the
-- provider boundary.

CREATE TABLE storage_assets_069_new (
    id TEXT PRIMARY KEY NOT NULL CHECK (length(id) = 36),
    library_id INTEGER REFERENCES libraries(id) ON DELETE SET NULL,
    edition_id INTEGER REFERENCES editions(id) ON DELETE SET NULL,
    uploader_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    source_upload_key TEXT UNIQUE,
    storage_key TEXT NOT NULL UNIQUE,
    provider TEXT NOT NULL CHECK (provider IN ('local', 's3')),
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

INSERT INTO storage_assets_069_new (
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
ALTER TABLE storage_assets_069_new RENAME TO storage_assets;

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

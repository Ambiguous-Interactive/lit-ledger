-- lit-ledger:db-portability portable
-- Keep the cleanup record when an older binary deletes its parent EPUB.
CREATE TABLE epub_generated_covers (
    asset_id TEXT PRIMARY KEY NOT NULL,
    sha256 TEXT NOT NULL DEFAULT '' CHECK (length(sha256) IN (0, 64))
);

CREATE INDEX idx_storage_assets_coverless_epub ON storage_assets (id)
    WHERE epub_extended_cover_path = '' AND epub_cover_path = '' AND published_at IS NOT NULL
        AND edition_id IS NOT NULL AND library_id IS NOT NULL
        AND provider = 'local' AND format = 'epub' AND scan_status = 'clean';

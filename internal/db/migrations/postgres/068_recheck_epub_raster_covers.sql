-- lit-ledger:db-portability portable
-- Keep GIF and WebP out of the paths that older readers advertise.
ALTER TABLE storage_assets ADD COLUMN epub_extended_cover_path TEXT;

CREATE INDEX idx_storage_assets_pending_extended_cover ON storage_assets (id)
    WHERE epub_extended_cover_path IS NULL AND epub_cover_path = '' AND published_at IS NOT NULL
        AND edition_id IS NOT NULL AND library_id IS NOT NULL
        AND provider = 'local' AND format = 'epub' AND scan_status = 'clean';

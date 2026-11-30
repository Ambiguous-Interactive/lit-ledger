-- lit-ledger:db-portability portable
ALTER TABLE storage_assets ADD COLUMN epub_cover_checked INTEGER NOT NULL DEFAULT 0 CHECK (epub_cover_checked IN (0, 1));

CREATE INDEX idx_storage_assets_pending_cover ON storage_assets (id)
    WHERE epub_cover_checked = 0 AND epub_cover_path = '' AND published_at IS NOT NULL
        AND edition_id IS NOT NULL AND library_id IS NOT NULL;

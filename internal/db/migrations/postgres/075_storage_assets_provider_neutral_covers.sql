-- 075_storage_assets_provider_neutral_covers.sql
-- lit-ledger:db-portability portable
-- Same schema change as 070_storage_assets_provider_neutral_covers.sql:
-- cover indexing and generated covers follow published assets onto the
-- provider boundary, so these partial indexes drop their provider = 'local'
-- predicates and an s3 deployment's published copies enter the cover queues.
-- The rebuilt pending-extended-cover and coverless indexes also pick up the
-- widened scan_status IN ('clean', 'unscanned') verdicts the SQLite indexes
-- have carried since the 069 table rebuild, and equal the predicates the
-- cover-queue queries actually run. Index predicates never reject a write,
-- so old binaries keep inserting 'local' rows unchanged during a rolling
-- deploy.
DROP INDEX idx_storage_assets_pending_extended_cover;
CREATE INDEX idx_storage_assets_pending_extended_cover ON storage_assets (id)
    WHERE epub_extended_cover_path IS NULL AND epub_cover_path = '' AND published_at IS NOT NULL
        AND edition_id IS NOT NULL AND library_id IS NOT NULL
        AND format = 'epub' AND scan_status IN ('clean', 'unscanned');
DROP INDEX idx_storage_assets_coverless_epub;
CREATE INDEX idx_storage_assets_coverless_epub ON storage_assets (id)
    WHERE epub_extended_cover_path = '' AND epub_cover_path = '' AND published_at IS NOT NULL
        AND edition_id IS NOT NULL AND library_id IS NOT NULL
        AND format = 'epub' AND scan_status IN ('clean', 'unscanned');

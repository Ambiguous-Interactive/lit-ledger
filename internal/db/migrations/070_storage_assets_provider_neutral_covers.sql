-- 070_storage_assets_provider_neutral_covers.sql
-- lit-ledger:db-portability portable
-- Postgres: the equivalent index widening lives in
-- migrations/postgres/075_storage_assets_provider_neutral_covers.sql.
-- Cover indexing and generated covers follow published assets onto the
-- provider boundary: these partial indexes drop their provider = 'local'
-- predicates so an s3 deployment's published copies enter the cover queues
-- the same way a single-host server's do. Index predicates never reject a
-- write, so old binaries keep inserting 'local' rows unchanged during a
-- rolling deploy, and a rebuilt index still carries every row the old one
-- did.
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

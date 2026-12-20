-- lit-ledger:db-portability portable
-- Same schema change as 068_upload_scan_unscanned.sql: widen the two inline
-- scan-status CHECKs so scannerless deployments can record the explicit
-- "unscanned" verdict on upload_sessions and publish it onto storage_assets.
-- The constraints were created unnamed in 056/058, so PostgreSQL's
-- auto-generated <table>_scan_status_check names are the stable targets.

ALTER TABLE upload_sessions DROP CONSTRAINT IF EXISTS upload_sessions_scan_status_check;
ALTER TABLE upload_sessions ADD CONSTRAINT upload_sessions_scan_status_check
    CHECK (scan_status IN ('', 'scanning', 'clean', 'unscanned', 'infected', 'failed'));

ALTER TABLE storage_assets DROP CONSTRAINT IF EXISTS storage_assets_scan_status_check;
ALTER TABLE storage_assets ADD CONSTRAINT storage_assets_scan_status_check
    CHECK (scan_status IN ('clean', 'unscanned'));

-- 073_calibre_field_refresh.sql
-- lit-ledger:db-portability portable
-- Postgres: the equivalent migration lives in
-- migrations/postgres/078_calibre_field_refresh.sql with the same statements.
-- Mirrors 046_calibre_title_refresh.sql.

-- Field ownership for the second Calibre sync, extending the title machinery
-- to the remaining metadata fields. source_fields_baseline is the JSON of the
-- source-side values observed for the mapping's book (authors, rating,
-- description, language, publisher, series, series position); a NULL baseline
-- is the legacy shape, where the first re-sync adopts equal values and
-- reports unequal ones. field_conflicts is the sync log's JSON array of
-- per-field conflict records (source value vs catalog value), the same shape
-- title_conflicts already carries for titles. Both columns are additive: an
-- old binary keeps syncing without them, and no existing query changes shape.
ALTER TABLE calibre_book_mappings ADD COLUMN source_fields_baseline TEXT;
ALTER TABLE calibre_sync_log ADD COLUMN field_conflicts TEXT NOT NULL DEFAULT '[]';

-- lit-ledger:db-portability portable
ALTER TABLE calibre_book_mappings ADD COLUMN source_title_baseline TEXT;
ALTER TABLE calibre_book_mappings ADD COLUMN source_book_uuid TEXT NOT NULL DEFAULT '';
ALTER TABLE calibre_sync_log ADD COLUMN title_conflicts TEXT NOT NULL DEFAULT '[]';
CREATE INDEX idx_calibre_sync_log_completed ON calibre_sync_log(library_id, id DESC)
    WHERE status = 'completed';

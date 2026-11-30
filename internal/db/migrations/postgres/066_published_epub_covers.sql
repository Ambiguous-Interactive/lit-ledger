-- lit-ledger:db-portability portable
ALTER TABLE storage_assets ADD COLUMN epub_cover_path TEXT NOT NULL DEFAULT '';

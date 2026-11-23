-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: Migration 051 uses a BIGINT mapping ID to match the referenced key.
ALTER TABLE calibre_book_mappings ADD COLUMN asset_root TEXT;
ALTER TABLE calibre_book_mappings ADD COLUMN source_cover_path TEXT NOT NULL DEFAULT '';
ALTER TABLE calibre_book_mappings ADD COLUMN source_cover_available INTEGER NOT NULL DEFAULT 0
    CHECK (source_cover_available = 0 OR (source_cover_available = 1 AND source_cover_path <> ''));
ALTER TABLE digital_files ADD COLUMN calibre_mapping_id INTEGER REFERENCES calibre_book_mappings(id) ON DELETE CASCADE;
ALTER TABLE digital_files ADD COLUMN calibre_format TEXT
    CHECK ((calibre_mapping_id IS NULL AND calibre_format IS NULL) OR
           (calibre_mapping_id IS NOT NULL AND calibre_format IS NOT NULL AND calibre_format <> ''));
ALTER TABLE digital_files ADD COLUMN calibre_available INTEGER NOT NULL DEFAULT 0
    CHECK (calibre_available = 0 OR (calibre_available = 1 AND calibre_mapping_id IS NOT NULL));

-- A digest identifies the bytes, which may occur in several Calibre copies.
-- Retain the legacy invariant for rows without source ownership.
DROP INDEX idx_digital_files_file_hash;
CREATE UNIQUE INDEX idx_digital_files_file_hash ON digital_files(file_hash)
    WHERE file_hash IS NOT NULL AND calibre_mapping_id IS NULL;
CREATE UNIQUE INDEX idx_digital_files_calibre_mapping_format ON digital_files(calibre_mapping_id, calibre_format);

-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: Migration 053 uses a BIGINT mapping ID to match the referenced key.
ALTER TABLE books ADD COLUMN cover_calibre_mapping_id INTEGER REFERENCES calibre_book_mappings(id) ON DELETE SET NULL;
CREATE INDEX idx_books_cover_calibre_mapping_id ON books(cover_calibre_mapping_id) WHERE cover_calibre_mapping_id IS NOT NULL;

-- Clear the catalog path before the foreign key clears the selection.
CREATE TRIGGER clear_calibre_cover_before_mapping_delete
BEFORE DELETE ON calibre_book_mappings
BEGIN
    UPDATE books
    SET cover_image_path = NULL,
        cover_generation = cover_generation + 1,
        updated_at = CAST(unixepoch('subsec') * 1000 AS INTEGER)
    WHERE id = OLD.book_id AND cover_calibre_mapping_id = OLD.id
      AND cover_image_path = OLD.source_cover_path;
END;

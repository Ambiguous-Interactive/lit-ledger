-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: Migration 049 uses INTEGER for the foreign key in the STRICT table.
ALTER TABLE books ADD COLUMN cover_calibre_mapping_id BIGINT REFERENCES calibre_book_mappings(id) ON DELETE SET NULL;
CREATE INDEX idx_books_cover_calibre_mapping_id ON books(cover_calibre_mapping_id) WHERE cover_calibre_mapping_id IS NOT NULL;

-- Clear the catalog path before the foreign key clears the selection.
CREATE FUNCTION clear_calibre_cover_before_mapping_delete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE books
    SET cover_image_path = NULL,
        cover_generation = cover_generation + 1,
        updated_at = (EXTRACT(EPOCH FROM clock_timestamp()) * 1000)::BIGINT
    WHERE id = OLD.book_id AND cover_calibre_mapping_id = OLD.id
      AND cover_image_path = OLD.source_cover_path;
    RETURN OLD;
END;
$$;

CREATE TRIGGER clear_calibre_cover_before_mapping_delete
BEFORE DELETE ON calibre_book_mappings
FOR EACH ROW EXECUTE FUNCTION clear_calibre_cover_before_mapping_delete();

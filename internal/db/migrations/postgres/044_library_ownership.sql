-- 044_library_ownership.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: equivalent additive ownership columns live in
-- migrations/040_library_ownership.sql.

ALTER TABLE books
    ADD COLUMN library_id BIGINT REFERENCES libraries(id) ON DELETE RESTRICT DEFAULT 1;
UPDATE books SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_books_library_id ON books(library_id);
DROP INDEX IF EXISTS idx_books_work_key_unique;
CREATE UNIQUE INDEX idx_books_library_work_key_unique
    ON books(library_id, work_key)
    WHERE work_key IS NOT NULL;

ALTER TABLE source_configs
    ADD COLUMN library_id BIGINT REFERENCES libraries(id) ON DELETE RESTRICT DEFAULT 1;
UPDATE source_configs SET library_id = 1 WHERE library_id IS NULL;
ALTER TABLE source_configs DROP CONSTRAINT IF EXISTS source_configs_source_id_label_key;
CREATE UNIQUE INDEX idx_source_configs_library_source_label_unique
    ON source_configs(library_id, source_id, label);

ALTER TABLE import_history
    ADD COLUMN library_id BIGINT REFERENCES libraries(id) ON DELETE RESTRICT DEFAULT 1;
UPDATE import_history SET library_id = 1 WHERE library_id IS NULL;
CREATE INDEX idx_import_history_library_imported_id
    ON import_history(library_id, imported_at DESC, id DESC);

ALTER TABLE calibre_libraries
    ADD COLUMN owner_library_id BIGINT REFERENCES libraries(id) ON DELETE RESTRICT DEFAULT 1;
UPDATE calibre_libraries SET owner_library_id = 1 WHERE owner_library_id IS NULL;
CREATE INDEX idx_calibre_libraries_owner_library_id
    ON calibre_libraries(owner_library_id);

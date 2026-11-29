-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: Migration 062 uses BIGINT and a regular expression for digest validation.
CREATE TABLE calibre_book_presence_formats (
    presence_id INTEGER NOT NULL REFERENCES calibre_book_presence(id) ON DELETE CASCADE,
    file_hash TEXT NOT NULL CHECK (length(file_hash) = 64 AND file_hash NOT GLOB '*[^0-9a-f]*'),
    PRIMARY KEY (presence_id, file_hash)
) STRICT;

-- Only use assets that still describe the latest completed source observation.
-- A newer failed or running sync can already have changed those asset rows.
-- An empty representative cannot verify the old mapping's identity.
WITH latest_sync AS (
    SELECT library_id, MAX(id) AS id FROM calibre_sync_log GROUP BY library_id
)
INSERT INTO calibre_book_presence_formats (presence_id, file_hash)
SELECT DISTINCT p.id, f.file_hash
FROM latest_sync latest
JOIN calibre_sync_log s ON s.id = latest.id AND s.status = 'completed'
JOIN calibre_book_presence p ON p.sync_log_id = latest.id AND p.library_id = latest.library_id
JOIN calibre_libraries l ON l.id = p.library_id
JOIN books b ON b.id = p.book_id AND b.library_id = l.owner_library_id
JOIN calibre_book_mappings m ON m.library_id = p.library_id AND m.calibre_book_id = p.calibre_book_id
    AND m.book_id = p.book_id AND m.asset_root = l.library_path
JOIN digital_files f ON f.calibre_mapping_id = m.id AND f.calibre_available = 1
JOIN editions e ON e.id = f.edition_id AND e.book_id = m.book_id
WHERE p.file_hash IS NOT NULL AND f.file_hash <> p.file_hash AND m.source_book_uuid <> ''
    AND 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855' NOT IN (p.file_hash, f.file_hash);

CREATE INDEX idx_calibre_presence_formats_hash ON calibre_book_presence_formats(file_hash, presence_id);

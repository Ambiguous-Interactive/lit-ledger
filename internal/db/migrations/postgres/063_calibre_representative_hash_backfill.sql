-- lit-ledger:db-portability portable
-- Preserve representative digests before a new sync can change scoped assets.
-- Only the latest attempt can corroborate an unmarked observation. Failed and
-- running attempts may already have updated the live file records.
WITH latest_sync AS (
    SELECT library_id, MAX(id) AS id FROM calibre_sync_log GROUP BY library_id
)
INSERT INTO calibre_book_presence_formats (presence_id, file_hash)
SELECT p.id, p.file_hash
FROM latest_sync latest
JOIN calibre_sync_log s ON s.id = latest.id AND s.status = 'completed'
JOIN calibre_book_presence p ON p.sync_log_id = latest.id AND p.library_id = latest.library_id
JOIN calibre_libraries l ON l.id = p.library_id
JOIN books b ON b.id = p.book_id AND b.library_id = l.owner_library_id
JOIN calibre_book_mappings m ON m.library_id = p.library_id AND m.calibre_book_id = p.calibre_book_id
    AND m.book_id = p.book_id AND m.asset_root = l.library_path
WHERE m.source_book_uuid <> ''
    AND p.file_hash <> 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855'
    AND EXISTS (
        SELECT 1
        FROM digital_files f
        JOIN editions e ON e.id = f.edition_id AND e.book_id = m.book_id AND e.source_id = 'calibre'
        WHERE f.calibre_mapping_id = m.id AND f.calibre_available = 1 AND f.file_hash = p.file_hash
    )
ON CONFLICT (presence_id, file_hash) DO NOTHING;

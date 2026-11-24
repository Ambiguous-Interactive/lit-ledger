-- lit-ledger:db-portability portable
-- Also applied by postgres/055_upload_epub_validation.sql.
ALTER TABLE upload_sessions ADD COLUMN epub_title TEXT NOT NULL DEFAULT '';
ALTER TABLE upload_sessions ADD COLUMN epub_creator TEXT NOT NULL DEFAULT '';
ALTER TABLE upload_sessions ADD COLUMN validation_error TEXT NOT NULL DEFAULT ''
    CHECK (validation_error IN ('', 'invalid_epub', 'content_mismatch'));

CREATE INDEX idx_upload_sessions_epub_validation ON upload_sessions(storage_key)
    WHERE status = 'uploaded' AND epub_title = '' AND purge_requested_at IS NULL;

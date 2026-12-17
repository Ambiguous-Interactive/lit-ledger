-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: the corresponding migration uses BIGINT catalog foreign keys.
ALTER TABLE upload_sessions ADD COLUMN review_book_id INTEGER REFERENCES books(id) ON DELETE SET NULL;
ALTER TABLE upload_sessions ADD COLUMN review_edition_id INTEGER REFERENCES editions(id) ON DELETE SET NULL;
ALTER TABLE upload_sessions ADD COLUMN review_new_edition INTEGER NOT NULL DEFAULT 0 CHECK (review_new_edition IN (0, 1));

CREATE INDEX idx_upload_sessions_review_book ON upload_sessions(review_book_id) WHERE review_book_id IS NOT NULL;
CREATE INDEX idx_upload_sessions_review_edition ON upload_sessions(review_edition_id) WHERE review_edition_id IS NOT NULL;

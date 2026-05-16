-- 028_books_search_vector.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: the SQLite search path continues to use the books_fts FTS5 table
-- created in the SQLite migration stream.

DROP INDEX IF EXISTS idx_books_search_vector;

ALTER TABLE books
    ADD COLUMN IF NOT EXISTS search_vector tsvector GENERATED ALWAYS AS (
        to_tsvector('simple', coalesce(title, '') || ' ' || coalesce(subtitle, '') || ' ' || coalesce(description, ''))
    ) STORED;

CREATE INDEX idx_books_search_vector ON books USING GIN (search_vector);

-- 042_books_title_search_vector.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: dedicated normalized FTS5 tables provide the same fuzzy-dedupe
-- candidate prefilter.

ALTER TABLE books
    ADD COLUMN IF NOT EXISTS title_search_vector tsvector GENERATED ALWAYS AS (
        to_tsvector('simple', lit_fuzzy_key(title))
    ) STORED;

CREATE INDEX IF NOT EXISTS idx_books_title_search_vector
    ON books USING GIN (title_search_vector);

ALTER TABLE authors
    ADD COLUMN IF NOT EXISTS name_search_vector tsvector GENERATED ALWAYS AS (
        to_tsvector('simple', lit_fuzzy_key(name))
    ) STORED;

CREATE INDEX IF NOT EXISTS idx_authors_name_search_vector
    ON authors USING GIN (name_search_vector);

-- 041_books_title_author_match_indexes.sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: matching expression indexes and FTS candidate tables live in
-- migrations/038_books_title_author_match_indexes.sql.

CREATE INDEX IF NOT EXISTS idx_books_title_match
    ON books(LOWER(TRIM(title)));

CREATE INDEX IF NOT EXISTS idx_authors_name_match
    ON authors(LOWER(TRIM(name)));

-- Keep fuzzy import dedupe candidate predicates aligned with the final Go
-- scorer's accent-stripping normalization without depending on optional
-- Postgres extensions. This SQL function covers the Latin-script accent set
-- present in existing import tests and remains immutable for generated
-- tsvector columns/indexes.

CREATE OR REPLACE FUNCTION lit_fuzzy_key(raw TEXT)
RETURNS TEXT
LANGUAGE SQL
IMMUTABLE
PARALLEL SAFE
AS $$
    SELECT btrim(
        regexp_replace(
            translate(
                lower(coalesce(raw, '')),
                'àáâãäåāăąçćčďđèéêëēėęěìíîïīįłñńňòóôõöøōőřśšťùúûüūůűýÿžźż',
                'aaaaaaaaacccddeeeeeeeeiiiiiilnnnoooooooorsstuuuuuuuyyzzz'
            ),
            '[^[:alnum:]]+',
            ' ',
            'g'
        )
    );
$$;

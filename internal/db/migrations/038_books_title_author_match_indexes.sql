-- 038_books_title_author_match_indexes.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent expression indexes and fuzzy-dedupe search-vector
-- indexes live in postgres/041_books_title_author_match_indexes.sql and
-- postgres/042_books_title_search_vector.sql.
-- Add expression indexes for the exact title+author dedupe probe that runs
-- before the fuzzy fallback. The repository predicate is LOWER(TRIM(...)), so
-- the index expression is byte-aligned with that query shape.

CREATE INDEX IF NOT EXISTS idx_books_title_match
    ON books(LOWER(TRIM(title)));

CREATE INDEX IF NOT EXISTS idx_authors_name_match
    ON authors(LOWER(TRIM(name)));

-- Fuzzy import dedupe candidate surfaces are separate from catalog search:
-- these index only title and author text, not subtitle/description. SQLite's
-- unicode61 FTS tokenizer removes Latin diacritics by default, keeping the
-- candidate prefilter aligned with the final fuzzy scorer for accented legacy
-- rows without requiring older binaries to register any new SQL function.

CREATE VIRTUAL TABLE IF NOT EXISTS books_title_fuzzy_fts USING fts5(
    title,
    content='books',
    content_rowid='id'
);

INSERT INTO books_title_fuzzy_fts(rowid, title)
    SELECT id, title FROM books;

CREATE TRIGGER books_title_fuzzy_ai AFTER INSERT ON books BEGIN
    INSERT INTO books_title_fuzzy_fts(rowid, title)
    VALUES (new.id, new.title);
END;

CREATE TRIGGER books_title_fuzzy_ad AFTER DELETE ON books BEGIN
    INSERT INTO books_title_fuzzy_fts(books_title_fuzzy_fts, rowid, title)
    VALUES ('delete', old.id, old.title);
END;

CREATE TRIGGER books_title_fuzzy_au AFTER UPDATE OF title ON books BEGIN
    INSERT INTO books_title_fuzzy_fts(books_title_fuzzy_fts, rowid, title)
    VALUES ('delete', old.id, old.title);
    INSERT INTO books_title_fuzzy_fts(rowid, title)
    VALUES (new.id, new.title);
END;

CREATE VIRTUAL TABLE IF NOT EXISTS authors_fuzzy_fts USING fts5(
    name,
    content='authors',
    content_rowid='id'
);

INSERT INTO authors_fuzzy_fts(rowid, name)
    SELECT id, name FROM authors;

CREATE TRIGGER authors_fuzzy_ai AFTER INSERT ON authors BEGIN
    INSERT INTO authors_fuzzy_fts(rowid, name)
    VALUES (new.id, new.name);
END;

CREATE TRIGGER authors_fuzzy_ad AFTER DELETE ON authors BEGIN
    INSERT INTO authors_fuzzy_fts(authors_fuzzy_fts, rowid, name)
    VALUES ('delete', old.id, old.name);
END;

CREATE TRIGGER authors_fuzzy_au AFTER UPDATE OF name ON authors BEGIN
    INSERT INTO authors_fuzzy_fts(authors_fuzzy_fts, rowid, name)
    VALUES ('delete', old.id, old.name);
    INSERT INTO authors_fuzzy_fts(rowid, name)
    VALUES (new.id, new.name);
END;

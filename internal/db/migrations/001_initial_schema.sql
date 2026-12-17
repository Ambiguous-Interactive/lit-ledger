-- 001_initial_schema.sql
-- Initial database schema for lit-ledger.
-- All tables use STRICT mode. Timestamps are INTEGER (Unix milliseconds).
-- Foreign keys require PRAGMA foreign_keys = ON per connection.

--------------------------------------------------------------------------------
-- Core entities
--------------------------------------------------------------------------------

CREATE TABLE books (
    id               INTEGER PRIMARY KEY,
    title            TEXT    NOT NULL,
    subtitle         TEXT,
    description      TEXT,
    page_count       INTEGER,
    language         TEXT,
    publication_date TEXT,
    cover_image_path TEXT,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL
) STRICT;

CREATE TABLE authors (
    id           INTEGER PRIMARY KEY,
    name         TEXT NOT NULL,
    sort_name    TEXT,
    bio          TEXT,
    external_ids TEXT  -- JSON object of external identifiers
) STRICT;

CREATE TABLE publishers (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
) STRICT;

CREATE TABLE series (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT
) STRICT;

CREATE TABLE categories (
    id        INTEGER PRIMARY KEY,
    name      TEXT    NOT NULL,
    parent_id INTEGER REFERENCES categories(id) ON DELETE CASCADE,
    slug      TEXT    NOT NULL UNIQUE
) STRICT;

CREATE TABLE tags (
    id    INTEGER PRIMARY KEY,
    name  TEXT NOT NULL UNIQUE,
    color TEXT
) STRICT;

CREATE TABLE contacts (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL,
    email      TEXT,
    phone      TEXT,
    address    TEXT,
    notes      TEXT,
    created_at INTEGER NOT NULL
) STRICT;

--------------------------------------------------------------------------------
-- Join tables
--------------------------------------------------------------------------------

CREATE TABLE book_authors (
    book_id   INTEGER NOT NULL REFERENCES books(id)   ON DELETE CASCADE,
    author_id INTEGER NOT NULL REFERENCES authors(id)  ON DELETE CASCADE,
    role      TEXT    NOT NULL DEFAULT 'author'
              CHECK(role IN ('author', 'editor', 'illustrator', 'translator')),
    PRIMARY KEY (book_id, author_id, role)
) STRICT;

CREATE TABLE book_publishers (
    book_id      INTEGER NOT NULL REFERENCES books(id)      ON DELETE CASCADE,
    publisher_id INTEGER NOT NULL REFERENCES publishers(id)  ON DELETE CASCADE,
    PRIMARY KEY (book_id, publisher_id)
) STRICT;

CREATE TABLE book_categories (
    book_id     INTEGER NOT NULL REFERENCES books(id)      ON DELETE CASCADE,
    category_id INTEGER NOT NULL REFERENCES categories(id)  ON DELETE CASCADE,
    PRIMARY KEY (book_id, category_id)
) STRICT;

CREATE TABLE book_tags (
    book_id INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    tag_id  INTEGER NOT NULL REFERENCES tags(id)  ON DELETE CASCADE,
    PRIMARY KEY (book_id, tag_id)
) STRICT;

CREATE TABLE book_series (
    book_id   INTEGER NOT NULL REFERENCES books(id)  ON DELETE CASCADE,
    series_id INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    position  REAL,
    PRIMARY KEY (book_id, series_id)
) STRICT;

--------------------------------------------------------------------------------
-- Identifiers, editions, and instances
--------------------------------------------------------------------------------

CREATE TABLE identifiers (
    id      INTEGER PRIMARY KEY,
    book_id INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    type    TEXT    NOT NULL
            CHECK(type IN ('isbn10', 'isbn13', 'lccn', 'oclc',
                           'openlibrary', 'google', 'asin',
                           'librarything', 'custom')),
    value   TEXT    NOT NULL,
    UNIQUE(book_id, type, value)
) STRICT;

CREATE TABLE editions (
    id          INTEGER PRIMARY KEY,
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    format      TEXT    NOT NULL
                CHECK(format IN ('hardcover', 'paperback', 'epub', 'pdf',
                                 'mobi', 'cbz', 'cbr', 'djvu', 'azw3',
                                 'audiobook', 'other')),
    is_physical INTEGER NOT NULL DEFAULT 1,
    isbn        TEXT,
    pages       INTEGER,
    dimensions  TEXT,
    weight      TEXT,
    notes       TEXT
) STRICT;

CREATE TABLE book_instances (
    id                 INTEGER PRIMARY KEY,
    edition_id         INTEGER NOT NULL REFERENCES editions(id) ON DELETE CASCADE,
    condition          TEXT,
    acquisition_date   TEXT,
    acquisition_source TEXT,
    acquisition_price  TEXT,
    location           TEXT,
    notes              TEXT,
    is_active          INTEGER NOT NULL DEFAULT 1
) STRICT;

CREATE TABLE digital_files (
    id             INTEGER PRIMARY KEY,
    edition_id     INTEGER NOT NULL REFERENCES editions(id) ON DELETE CASCADE,
    file_path      TEXT    NOT NULL,
    file_size      INTEGER,
    file_hash      TEXT,
    calibre_id     INTEGER,
    last_synced_at INTEGER
) STRICT;

--------------------------------------------------------------------------------
-- Lending
--------------------------------------------------------------------------------

CREATE TABLE loans (
    id                   INTEGER PRIMARY KEY,
    book_instance_id     INTEGER NOT NULL REFERENCES book_instances(id) ON DELETE CASCADE,
    contact_id           INTEGER NOT NULL REFERENCES contacts(id)       ON DELETE RESTRICT,
    type                 TEXT    NOT NULL CHECK(type IN ('lend', 'give', 'borrow')),
    date_out             INTEGER NOT NULL,
    expected_return_date INTEGER,
    actual_return_date   INTEGER,
    notes                TEXT,
    created_at           INTEGER NOT NULL
) STRICT;

--------------------------------------------------------------------------------
-- Metadata and configuration
--------------------------------------------------------------------------------

CREATE TABLE custom_metadata (
    id           INTEGER PRIMARY KEY,
    book_id      INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    key          TEXT    NOT NULL,
    value_text   TEXT,
    value_number REAL,
    value_date   INTEGER,
    value_type   TEXT    NOT NULL
                 CHECK(value_type IN ('text', 'number', 'date', 'boolean')),
    UNIQUE(book_id, key)
) STRICT;

CREATE TABLE metadata_sources (
    id          INTEGER PRIMARY KEY,
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    source      TEXT    NOT NULL
                CHECK(source IN ('openlibrary', 'google', 'isbndb',
                                 'loc', 'manual', 'import')),
    external_id TEXT,
    fetched_at  INTEGER NOT NULL,
    raw_data    TEXT
) STRICT;

CREATE TABLE app_config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;

CREATE TABLE import_history (
    id           INTEGER PRIMARY KEY,
    source       TEXT    NOT NULL,
    filename     TEXT,
    record_count INTEGER,
    imported_at  INTEGER NOT NULL,
    status       TEXT    NOT NULL,
    errors       TEXT
) STRICT;

--------------------------------------------------------------------------------
-- Indexes
--------------------------------------------------------------------------------

CREATE INDEX idx_identifiers_type_value
    ON identifiers(type, value);

CREATE INDEX idx_book_authors_author_id
    ON book_authors(author_id);

CREATE INDEX idx_loans_contact_return
    ON loans(contact_id, actual_return_date);

CREATE INDEX idx_loans_instance_return
    ON loans(book_instance_id, actual_return_date);

CREATE INDEX idx_digital_files_calibre_id
    ON digital_files(calibre_id);

CREATE INDEX idx_custom_metadata_book_key
    ON custom_metadata(book_id, key);

CREATE INDEX idx_categories_parent_id
    ON categories(parent_id);

--------------------------------------------------------------------------------
-- Full-text search (FTS5)
-- FTS5 virtual tables cannot use STRICT mode.
-- content-sync approach: the FTS table mirrors books via triggers.
--------------------------------------------------------------------------------

CREATE VIRTUAL TABLE books_fts USING fts5(
    title,
    subtitle,
    description,
    content='books',
    content_rowid='id'
);

-- Keep FTS index in sync with the books table.

CREATE TRIGGER books_ai AFTER INSERT ON books BEGIN
    INSERT INTO books_fts(rowid, title, subtitle, description)
    VALUES (new.id, new.title, new.subtitle, new.description);
END;

CREATE TRIGGER books_ad AFTER DELETE ON books BEGIN
    INSERT INTO books_fts(books_fts, rowid, title, subtitle, description)
    VALUES ('delete', old.id, old.title, old.subtitle, old.description);
END;

CREATE TRIGGER books_au AFTER UPDATE ON books BEGIN
    INSERT INTO books_fts(books_fts, rowid, title, subtitle, description)
    VALUES ('delete', old.id, old.title, old.subtitle, old.description);
    INSERT INTO books_fts(rowid, title, subtitle, description)
    VALUES (new.id, new.title, new.subtitle, new.description);
END;

-- 004_calibre_sync.sql
-- Calibre integration tables for library syncing.
-- All tables use STRICT mode. Timestamps are INTEGER (Unix milliseconds).

CREATE TABLE calibre_libraries (
    id           INTEGER PRIMARY KEY,
    name         TEXT    NOT NULL,
    library_path TEXT    NOT NULL UNIQUE,
    is_active    INTEGER NOT NULL DEFAULT 1,
    last_sync_at INTEGER,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL
) STRICT;

CREATE TABLE calibre_sync_log (
    id            INTEGER PRIMARY KEY,
    library_id    INTEGER NOT NULL REFERENCES calibre_libraries(id) ON DELETE CASCADE,
    status        TEXT    NOT NULL DEFAULT 'running',
    books_added   INTEGER NOT NULL DEFAULT 0,
    books_updated INTEGER NOT NULL DEFAULT 0,
    books_skipped INTEGER NOT NULL DEFAULT 0,
    error_message TEXT,
    started_at    INTEGER NOT NULL,
    completed_at  INTEGER
) STRICT;

CREATE TABLE calibre_book_mappings (
    id              INTEGER PRIMARY KEY,
    library_id      INTEGER NOT NULL REFERENCES calibre_libraries(id) ON DELETE CASCADE,
    calibre_book_id INTEGER NOT NULL,
    book_id         INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    last_sync_at    INTEGER NOT NULL,
    UNIQUE(library_id, calibre_book_id)
) STRICT;

CREATE INDEX idx_calibre_book_mappings_book_id
    ON calibre_book_mappings(book_id);

CREATE INDEX idx_calibre_sync_log_library_started
    ON calibre_sync_log(library_id, started_at);

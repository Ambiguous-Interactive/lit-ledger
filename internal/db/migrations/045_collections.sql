-- 045_collections.sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: equivalent additive collection schema lives in
-- migrations/postgres/049_collections.sql.
-- Phase 6 collection tables. Collections are optional groupings inside one
-- library; collection_books intentionally cannot cross library boundaries.

CREATE TABLE collections (
    id INTEGER PRIMARY KEY,
    library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    description TEXT,
    created_by_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    UNIQUE(id, library_id),
    UNIQUE(library_id, name)
) STRICT;

CREATE INDEX idx_collections_library_id ON collections(library_id);
CREATE INDEX idx_collections_created_by_user_id ON collections(created_by_user_id)
    WHERE created_by_user_id IS NOT NULL;
CREATE UNIQUE INDEX idx_books_id_library_id ON books(id, library_id);

CREATE TABLE collection_books (
    collection_id INTEGER NOT NULL,
    book_id INTEGER NOT NULL,
    library_id INTEGER NOT NULL,
    added_by_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY(collection_id, book_id),
    FOREIGN KEY(collection_id, library_id)
        REFERENCES collections(id, library_id) ON DELETE CASCADE,
    FOREIGN KEY(book_id, library_id)
        REFERENCES books(id, library_id) ON DELETE CASCADE
) STRICT;

CREATE INDEX idx_collection_books_book_id ON collection_books(book_id);
CREATE INDEX idx_collection_books_collection_created_book
    ON collection_books(collection_id, created_at, book_id);
CREATE INDEX idx_collection_books_added_by_user_id ON collection_books(added_by_user_id)
    WHERE added_by_user_id IS NOT NULL;

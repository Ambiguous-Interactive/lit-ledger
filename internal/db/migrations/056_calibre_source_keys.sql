-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: the matching migration uses BIGINT for catalog keys.
CREATE TABLE calibre_source_keys (
    library_id INTEGER NOT NULL,
    source_key TEXT NOT NULL,
    book_id INTEGER NOT NULL,
    PRIMARY KEY (library_id, source_key),
    FOREIGN KEY (book_id, library_id) REFERENCES books(id, library_id)
        ON UPDATE CASCADE ON DELETE CASCADE
) STRICT;

CREATE INDEX idx_calibre_source_keys_book ON calibre_source_keys(book_id, library_id);

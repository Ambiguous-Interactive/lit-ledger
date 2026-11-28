-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: the matching migration uses INTEGER for catalog keys.
CREATE TABLE calibre_source_keys (
    library_id BIGINT NOT NULL,
    source_key TEXT NOT NULL,
    book_id BIGINT NOT NULL,
    PRIMARY KEY (library_id, source_key),
    FOREIGN KEY (book_id, library_id) REFERENCES books(id, library_id)
        ON UPDATE CASCADE ON DELETE CASCADE
);

CREATE INDEX idx_calibre_source_keys_book ON calibre_source_keys(book_id, library_id);

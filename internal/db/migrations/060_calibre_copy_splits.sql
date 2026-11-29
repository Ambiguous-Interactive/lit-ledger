-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: Migration 064 uses BIGINT references for the equivalent catalog keys.
ALTER TABLE books ADD COLUMN calibre_split_participant INTEGER NOT NULL DEFAULT 0
    CHECK (calibre_split_participant IN (0, 1));

CREATE TABLE calibre_copy_splits (
    original_book_id INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    source_mapping_id INTEGER NOT NULL REFERENCES calibre_book_mappings(id) ON DELETE CASCADE,
    new_book_id INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    proposal_token TEXT NOT NULL,
    PRIMARY KEY (original_book_id, source_mapping_id),
    CHECK (original_book_id <> new_book_id)
) STRICT;

CREATE INDEX idx_calibre_copy_splits_new_book ON calibre_copy_splits(new_book_id);


-- Preserve the observation itself. Deleting the destination retires its
-- evidence for matching without reviving the observation's original book.
CREATE TABLE calibre_copy_split_presence (
    presence_id INTEGER PRIMARY KEY REFERENCES calibre_book_presence(id) ON DELETE CASCADE,
    destination_book_id INTEGER REFERENCES books(id) ON DELETE SET NULL
) STRICT;

CREATE INDEX idx_calibre_copy_split_presence_destination ON calibre_copy_split_presence(destination_book_id);

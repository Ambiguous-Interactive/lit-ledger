-- 012_book_source.sql
-- Add first-class `source` column to books so every row records provenance.
-- The CHECK constraint list must match internal/sources/registry.go IDs; the
-- registry test asserts drift at build time.
--
-- Backfill strategy:
--   * 'calibre'     — via calibre_book_mappings (reliable join table).
--   * 'ebook_sync'  — via ebook_sync_events.book_id (the event records the
--     exact book row it created, so this is a deterministic linkage).
--   * Rows without a known provenance fall back to the 'manual' default,
--     which matches the user-facing pre-migration assumption that
--     un-attributed books are manually added.
--   * 'librarything' / 'csv' / 'json' are NOT backfilled: import_history
--     records the import event, not the linkage to individual book rows,
--     so we cannot tell which books came from which import. Going forward,
--     ImportService stamps the correct source on newly-imported books.
--
-- The CHECK literals below are sorted alphabetically; this matches
-- sources.SortedIDs() and is asserted by migrations_book_source_test.go
-- against sources.CheckConstraintList().
--
-- SQLite cannot add a column with a CHECK that references other columns
-- in-table, but a scalar IN (...) CHECK is supported and is what we need.

ALTER TABLE books
    ADD COLUMN source TEXT NOT NULL DEFAULT 'manual'
    CHECK (source IN ('calibre','csv','ebook_sync','json','librarything','manual'));

UPDATE books
SET    source = 'calibre'
WHERE  id IN (SELECT book_id FROM calibre_book_mappings);

UPDATE books
SET    source = 'ebook_sync'
WHERE  source = 'manual'
  AND  id IN (SELECT book_id FROM ebook_sync_events WHERE book_id IS NOT NULL);

CREATE INDEX idx_books_source ON books(source);

-- 020_book_media_type.sql
-- PR-3 (Workstream 4a/4b): derive a first-class `media_type` axis on every
-- book so the UI can filter, badge, and dashboard-strip by "digital vs
-- physical vs both". Pre-migration, physical-only (LibraryThing TSV /
-- RSS) and digital-only (Calibre ebook formats) books are data-indistinguishable
-- once they hit the `books` table — users could not answer "show me every
-- paperback I own" in the UI.
--
-- Column shape:
--   media_type  TEXT NOT NULL DEFAULT 'unknown' CHECK (media_type IN
--               ('unknown','digital','physical','both')).
--
-- Backfill rules (idempotent — the UPDATE ... WHERE media_type = 'unknown'
-- guard means re-running this migration on a partially-populated table
-- leaves already-stamped rows alone):
--
--   digital   → the book has at least one row in `book_formats`. Every
--               format lit-ledger records today is digital (epub, pdf,
--               mobi, azw3, cbz, cbr, djvu, txt, rtf), so presence of
--               any format row is sufficient.
--   physical  → the book's `source='librarything'` AND it has zero
--               rows in `book_formats`. LibraryThing is physical-only
--               by contract (TSV + RSS carry no ebook-file metadata).
--   both      → CANNOT be set at backfill time without edition-level
--               data. PR-4 (Workstream 4c) introduces an `editions`
--               table + dedupe path that folds a Calibre ebook and a
--               LibraryThing paperback of the same work into a single
--               Book row and re-derives media_type='both' from the
--               edition set. Until then, rows that look like they
--               should be 'both' (same work imported from both
--               sources) remain as two separate Book rows and retain
--               their per-source media_type here.
--   unknown   → everything else — `source='manual'` books with no
--               formats, CSV/JSON imports, ebook_sync rows that haven't
--               attached a format row yet. The default keeps new
--               inserts that forget to stamp media_type legible rather
--               than mislabelling them.
--
-- The index primarily supports `WHERE media_type IN (...)` predicates
-- combined with other filters (e.g. `WHERE media_type IN ('digital')
-- AND source = 'calibre'` from the Library list handler in
-- internal/api/books.go). It does NOT meaningfully accelerate the
-- pure `SELECT media_type, COUNT(*) ... GROUP BY media_type` used by
-- /api/books/media-type-counts: at four-value cardinality SQLite
-- will seq-scan either way, and may actively prefer it over an index
-- traversal. The index is kept because (a) it is cheap on a BOOL-ish
-- column, (b) it benefits mixed-predicate Library queries, and (c)
-- SQLite's planner is free to use it whenever it estimates a win.

ALTER TABLE books
    ADD COLUMN media_type TEXT NOT NULL DEFAULT 'unknown'
    CHECK (media_type IN ('unknown','digital','physical','both'));

-- Digital: any book with at least one format row.
UPDATE books
SET    media_type = 'digital'
WHERE  media_type = 'unknown'
  AND  id IN (SELECT DISTINCT book_id FROM book_formats);

-- Physical: LibraryThing-sourced books that have no digital format rows.
-- Evaluated AFTER the digital pass so a LibraryThing row that somehow
-- carries a format (not expected today, but defensive) stays digital.
UPDATE books
SET    media_type = 'physical'
WHERE  media_type = 'unknown'
  AND  source = 'librarything'
  AND  id NOT IN (SELECT DISTINCT book_id FROM book_formats);

CREATE INDEX IF NOT EXISTS idx_books_media_type ON books(media_type);

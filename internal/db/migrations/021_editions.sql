-- 021_editions.sql
-- PR-4 (Workstream 4c): lightweight edition hierarchy + cross-source dedupe
-- via a work key. The `editions` table was introduced in migration 001 as a
-- placeholder format + is_physical row; this migration widens it with the
-- source-aware columns required to (a) fold a Calibre ebook and a
-- LibraryThing paperback of the same work into a single Book row with two
-- Editions, and (b) re-derive media_type from the combined edition set.
--
-- Idempotency note: `internal/db/migrate.go::runMigration` wraps every
-- migration in a single `BEGIN` … `COMMIT` transaction and only records
-- the row in `schema_migrations` when the whole file succeeds. That means
-- SQLite's lack of `ADD COLUMN IF NOT EXISTS` is NOT an idempotency
-- concern here: a partial failure rolls the whole file back (including
-- the ALTER TABLE statements), so a re-run starts from a clean state and
-- the ALTERs never see pre-existing columns. Callers MUST NOT split this
-- migration into multiple files or remove the transactional wrapper
-- without reconsidering every ALTER below.
--
-- Design choice: EXTEND the existing `editions` table rather than creating
-- a parallel table. Prior to migration 021, the calibre sync path (see
-- internal/db/calibre.go) wrote edition rows inline with digital_files
-- writes via the now-retired InsertDigitalFileForCalibreFormat helper; the
-- `book_instances` / `digital_files` / `loans` chain all FK into
-- `editions(id)`, so a parallel table would orphan those chains. As of
-- the dedup fix in step 0 below, all edition writes are funneled through
-- EditionsRepository.UpsertByBookSourceFormat, which is idempotent against
-- editions_unique_bst; InsertDigitalFileForEdition only writes digital_files
-- against a pre-existing edition id.
--
-- Columns added to `editions`:
--   source_id   TEXT     — registry id of the connector that produced this
--                           edition (calibre / librarything / manual / ...).
--                           Nullable so existing rows written before this
--                           migration keep round-tripping.
--   external_id TEXT     — the source-native id for the row (Calibre book id,
--                           LibraryThing work id, etc.). Used as a hint for
--                           re-sync idempotency.
--   created_at INTEGER   — Unix milliseconds. Nullable for historical rows
--                           (the 001-schema editions table did not carry a
--                           timestamp).
--
-- A new column on `books`:
--   work_key   TEXT      — canonical dedupe key (normalized ISBN-13 when
--                           available, else normalized title+author). Nullable
--                           because backfill leaves historical rows blank;
--                           the ingest path computes + stamps it on every
--                           new write.
--
-- Indexes:
--   editions_book_source     supports cross-source edition lookup on a book.
--   editions_external        partial index on (source_id, external_id) —
--                             skipped for rows with NULL external_id so
--                             historical editions do not pollute the index.
--   editions_unique_bst      partial UNIQUE index on
--                             (book_id, source_id, COALESCE(format,'')) so
--                             re-running a Calibre sync on the same library
--                             is a no-op and the same LibraryThing row
--                             cannot attach a duplicate physical edition.
--                             Partial on source_id IS NOT NULL so legacy
--                             rows (where source_id was never set) do not
--                             collide across the same format/book pair.
--   idx_books_work_key       supports FindByWorkKey lookups during ingest.
--
-- Backfill (idempotent — the WHERE source_id IS NULL guards prevent re-stamping
-- when the migration runs twice):
--   0. Dedup pass (ADDED 2026 to fix migration-021 replay failure): before
--      stamping legacy NULL-source editions, collapse the duplicates the
--      runtime code used to generate. The legacy calibre sync path wrote a
--      fresh `(book_id, NULL, format)` editions row on EVERY re-sync (see the
--      pre-fix InsertDigitalFileForCalibreFormat), so real user DBs can hold
--      N >= 2 rows per (book, format). Stamping them all to 'calibre' at
--      once trips editions_unique_bst and rolls the whole migration back.
--      The dedup block picks a single survivor per (book_id, format) —
--      preferring whichever row already owns a digital_files or
--      book_instances FK child so the cascade-delete in 001 does not orphan
--      user data — repoints any stray FKs from losers onto the survivor,
--      then deletes the losers. Only AFTER that is safe do we run steps
--      1-4 below.
--   1. Every existing `book_formats` row becomes one edition with
--      source_id=<books.source>, is_physical=0, format=book_formats.format,
--      external_id=NULL. We use INSERT OR IGNORE against the partial
--      UNIQUE index so a pre-existing calibre-written edition row does
--      not collide.
--   2. Every existing `books.source='librarything'` row with zero
--      `book_formats` rows gets one physical edition inserted:
--      source_id='librarything', is_physical=1, format=NULL.
--   3. Historical editions rows (from 001-schema writes by the retired
--      InsertDigitalFileForCalibreFormat path) get source_id='calibre'
--      stamped when they have NULL source_id and belong to a
--      calibre-sourced book.
--      A symmetric stamp pass covers LibraryThing-sourced books for
--      whichever legacy NULL-source rows made it in before migration 016
--      reattributed the book rows to 'librarything'.
--   4. Re-derive books.media_type from the edition set: both physical AND
--      digital → 'both'; only digital → 'digital'; only physical →
--      'physical'; none → 'unknown' (preserves the unknown default for
--      books that have no editions at all).

ALTER TABLE editions ADD COLUMN source_id TEXT;
ALTER TABLE editions ADD COLUMN external_id TEXT;
ALTER TABLE editions ADD COLUMN created_at INTEGER;

ALTER TABLE books ADD COLUMN work_key TEXT;

CREATE INDEX IF NOT EXISTS editions_book_source ON editions(book_id, source_id);
CREATE INDEX IF NOT EXISTS editions_external ON editions(source_id, external_id)
    WHERE external_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS editions_unique_bst
    ON editions(book_id, source_id, COALESCE(format, ''))
    WHERE source_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_books_work_key ON books(work_key)
    WHERE work_key IS NOT NULL;

-- Partial UNIQUE index so two concurrent ingests (Calibre + LibraryThing)
-- that both compute the same work key cannot both win a race to Create().
-- The services.FindExistingBook helper catches the UNIQUE violation on
-- the losing writer and re-runs the lookup so the second edition attaches
-- to the existing Book row. NULL work_key rows (legacy pre-PR-4 rows and
-- rows where neither ISBN nor title+author was available) are allowed
-- multiple times so the constraint never blocks an unkeyable import.
CREATE UNIQUE INDEX IF NOT EXISTS idx_books_work_key_unique
    ON books(work_key) WHERE work_key IS NOT NULL;

-- Step 0a (dedup): drop any pre-stamped 'calibre' upsert rows that share
-- (book_id, format) with a surviving NULL-source legacy row. On a pre-021
-- DB no row can carry source_id='calibre' yet (the column doesn't exist
-- until this migration's ALTER above), but the block is left in place as
-- a defensive no-op so that a replay on a hand-edited DB (an interrupted
-- older attempt that DID get source_id filled in out-of-band) converges
-- to the same final state. The legacy row wins because
-- digital_files.edition_id and book_instances.edition_id FK into it via
-- the ON DELETE CASCADE chain from migration 001; deleting it would
-- cascade-drop user data.
--
-- Sibling-migration audit (2026 review):
--   * 012 (book_source.sql) — UPDATE books SET source = 'calibre' | 'ebook_sync'.
--     Safe: the books.source column is a scalar with a CHECK list; no
--     UNIQUE index targets it, so stamping duplicate values cannot
--     collide.
--   * 016 (librarything_backfill.sql) — UPDATE books SET source='librarything'
--     on 'manual' rows. Same safety argument as 012.
--   * 019 (book_formats.sql) — pure CREATE TABLE + CREATE INDEX; no
--     backfill. The UNIQUE(book_id, format) index is populated only by
--     runtime writers, which route through BookFormatRepository.Replace
--     (delete-then-insert inside a tx).
--   * 020 (book_media_type.sql) — UPDATE books SET media_type =
--     'digital'|'physical'. Four-value CHECK, no UNIQUE index; cannot
--     collide.
-- The 021 bug was unique to editions: a partial UNIQUE index on a
-- nullable column that the migration then stamps to a non-NULL value,
-- which promotes duplicates into the constrained set for the first time.
-- No other current migration has that shape.
DELETE FROM editions
WHERE  source_id = 'calibre'
  AND  EXISTS (
        SELECT 1 FROM editions legacy
         WHERE legacy.book_id = editions.book_id
           AND legacy.source_id IS NULL
           AND COALESCE(legacy.format,'') = COALESCE(editions.format,'')
  );

-- Step 0b (dedup): collapse duplicate NULL-source rows for the same
-- (book_id, format). Survivor-preference rule: whichever row already owns
-- a digital_files child wins (canonical FK target); fall back to MIN(id).
-- book_instances children are repointed onto the survivor before the
-- losing rows are deleted, so no user data is lost to ON DELETE CASCADE.
--
-- Implementation note: SQLite scopes WITH-clauses to a single statement,
-- so we materialize the survivor set into a temp table first, reuse it
-- across the three write statements below, and drop it at the end.
CREATE TEMP TABLE _editions_021_survivors AS
SELECT book_id,
       COALESCE(format,'') AS fmt,
       COALESCE(
         (SELECT e.id FROM editions e
            JOIN digital_files df ON df.edition_id = e.id
           WHERE e.book_id = editions.book_id
             AND COALESCE(e.format,'') = COALESCE(editions.format,'')
             AND e.source_id IS NULL
           ORDER BY e.id ASC LIMIT 1),
         MIN(id)
       ) AS survivor_id
  FROM editions
 WHERE source_id IS NULL
 GROUP BY book_id, COALESCE(format,'');

UPDATE digital_files
   SET edition_id = (
       SELECT s.survivor_id FROM _editions_021_survivors s
         JOIN editions e ON e.id = digital_files.edition_id
        WHERE s.book_id = e.book_id
          AND s.fmt = COALESCE(e.format,'')
   )
 WHERE edition_id IN (SELECT id FROM editions WHERE source_id IS NULL);

UPDATE book_instances
   SET edition_id = (
       SELECT s.survivor_id FROM _editions_021_survivors s
         JOIN editions e ON e.id = book_instances.edition_id
        WHERE s.book_id = e.book_id
          AND s.fmt = COALESCE(e.format,'')
   )
 WHERE edition_id IN (SELECT id FROM editions WHERE source_id IS NULL);

DELETE FROM editions
 WHERE source_id IS NULL
   AND id NOT IN (SELECT survivor_id FROM _editions_021_survivors);

DROP TABLE _editions_021_survivors;

-- Step 3 (calibre stamp): stamp source_id='calibre' on historical editions
-- rows that were written by the calibre sync path. These rows have NULL
-- source_id and belong to calibre-sourced books. After the dedup block
-- above, at most one NULL-source row per (book, format) remains, so the
-- stamp can no longer collide on editions_unique_bst.
UPDATE editions
SET    source_id = 'calibre'
WHERE  source_id IS NULL
  AND  book_id IN (SELECT id FROM books WHERE source = 'calibre');

-- Step 3 (librarything stamp): symmetric pass for NULL-source rows that
-- belong to a LibraryThing-sourced book. Historical LT imports that landed
-- before migration 016 reattributed their source column CAN leave a
-- NULL-source edition row behind; stamp it to match the parent book.
UPDATE editions
SET    source_id = 'librarything'
WHERE  source_id IS NULL
  AND  book_id IN (SELECT id FROM books WHERE source = 'librarything');

-- Step 1: one edition per existing book_formats row. Skip when a matching
-- (book_id, source_id='calibre', format) edition already exists (which is
-- the common case after step 3 above, since the calibre sync inserts
-- editions at ingest time).
--
-- `editions.format` carries a CHECK constraint whitelisting exactly
-- ('hardcover','paperback','epub','pdf','mobi','cbz','cbr','djvu','azw3',
-- 'audiobook','other'). Real Calibre libraries ship `txt`, `rtf`, `lit`,
-- `fb2`, `chm`, and a long tail of weirder extensions — and some
-- historical `book_formats` rows carry the format uppercased (e.g. "TXT",
-- "EPUB") because early mappers did not normalize. Raw-copying the
-- bf.format into the editions row would fail the CHECK on both counts
-- and abort the migration on otherwise-healthy libraries. LOWER() first,
-- then fold anything outside the whitelist down to 'other'.
INSERT OR IGNORE INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
SELECT bf.book_id,
       (SELECT b.source FROM books b WHERE b.id = bf.book_id),
       0,
       CASE
           WHEN LOWER(bf.format) IN (
               'hardcover','paperback','epub','pdf','mobi',
               'cbz','cbr','djvu','azw3','audiobook'
           ) THEN LOWER(bf.format)
           ELSE 'other'
       END,
       NULL,
       unixepoch('now') * 1000
FROM   book_formats bf
WHERE  (SELECT b.source FROM books b WHERE b.id = bf.book_id) IS NOT NULL;

-- Step 2: one physical edition per LibraryThing-sourced book with no
-- book_formats rows. INSERT OR IGNORE keeps replay idempotent against the
-- partial UNIQUE index (book_id, source_id, COALESCE(format,'')).
INSERT OR IGNORE INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
SELECT b.id,
       'librarything',
       1,
       'other',
       NULL,
       unixepoch('now') * 1000
FROM   books b
WHERE  b.source = 'librarything'
  AND  NOT EXISTS (SELECT 1 FROM book_formats bf WHERE bf.book_id = b.id);

-- Step 4: re-derive media_type on every book from its edition set. Rows
-- with no editions retain whatever media_type migration 020 stamped
-- (typically 'unknown', but possibly 'digital' or 'physical' from the
-- step-3 rules there).
UPDATE books
SET media_type = CASE
    WHEN EXISTS (SELECT 1 FROM editions e WHERE e.book_id = books.id AND e.is_physical = 1)
         AND EXISTS (SELECT 1 FROM editions e WHERE e.book_id = books.id AND e.is_physical = 0)
    THEN 'both'
    WHEN EXISTS (SELECT 1 FROM editions e WHERE e.book_id = books.id AND e.is_physical = 1)
    THEN 'physical'
    WHEN EXISTS (SELECT 1 FROM editions e WHERE e.book_id = books.id AND e.is_physical = 0)
    THEN 'digital'
    ELSE media_type
END
WHERE EXISTS (SELECT 1 FROM editions e WHERE e.book_id = books.id);

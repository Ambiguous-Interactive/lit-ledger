-- 018_book_enrichment.sql
-- Wave 2 data-model enrichment: widen `books` to carry metadata that Calibre
-- and LibraryThing already surface but lit-ledger currently drops on import.
-- This migration ONLY changes schema; the mapper/importer layers keep their
-- existing behavior until the Wave 3 slice lands.
--
-- Canonical series representation: the new scalar columns `books.series_id`
-- and `books.series_position` are the canonical source of series membership
-- and position from this migration onward. The legacy `book_series` join
-- table (migration 001) is DEPRECATED and will be removed in a future
-- migration once every reader has been migrated to the scalar columns. Do
-- not add new readers or writers against `book_series`.
--
-- Duplicate-name pre-existing rows caveat:
--   The UNIQUE INDEX on series(name) created below will fail if any legacy
--   database somehow has duplicate series.name rows. No production code path
--   currently writes to `series`, so this is theoretical — but if operators
--   hit it, they must dedupe manually before re-running the migration. A
--   commented-out pre-flight DELETE is provided below as a template; leave
--   it commented for fresh installs.
--
-- New columns on `books`:
--   publisher_id     INTEGER — FK to publishers(id), ON DELETE SET NULL.
--   series_id        INTEGER — FK to series(id),     ON DELETE SET NULL.
--   series_position  REAL    — float position within the series (1, 1.5, 2).
--   summary          TEXT    — short blurb, distinct from description.
--                              TODO: add to FTS5 index in a follow-up migration.
--   rating           REAL    — 0.0–5.0 normalized user rating from LT.
--   cover_image_url  TEXT    — remote cover URL (LibraryThing), complement
--                              to the existing local cover_image_path.
--
-- Nullability: every new column is nullable by design. Zero-valued Go fields
-- on *models.Book serialize to SQL NULL via the nullString/nullInt/nullFloat64Ptr
-- helpers in internal/db/books.go; conversely SELECT paths scan through
-- sql.Null* wrappers so NULLs round-trip as the zero value. The API DTO layer
-- omits `omitempty` zero values so clients never see "ratings":0 for unrated
-- books.
--
-- Why FK ON DELETE SET NULL (not RESTRICT, not CASCADE):
--   - CASCADE would nuke the book row if a publisher is deleted, which is
--     never what the user wants — publisher metadata is secondary provenance.
--   - RESTRICT would force manual cleanup before a publisher can be removed,
--     which is hostile in a desktop-library app where users reorganise freely.
--   - SET NULL preserves the book, drops only the dangling link, and matches
--     how other soft references behave in this schema.
--
-- Series table augmentation:
--   The initial schema (migration 001) created `series(id, name, description)`
--   with neither a sort_name column nor a UNIQUE on name. Wave 3's UpsertSeries
--   path needs both. We add sort_name via ALTER TABLE and add a UNIQUE INDEX
--   on name (equivalent to a UNIQUE constraint for ON CONFLICT upserts).
--
-- Publishers table is left untouched: migration 001 already declared
-- publishers(id, name TEXT NOT NULL UNIQUE).
--
-- Idempotency: every statement below uses IF NOT EXISTS where SQLite supports
-- it. ALTER TABLE ADD COLUMN is NOT idempotent in SQLite, but migration 018
-- runs exactly once per database (gated by schema_migrations), so we do not
-- need CREATE-OR-ADD guards — re-running would fail with "duplicate column",
-- which is loud and correct because it would indicate the migration runner
-- itself is broken.
--
-- STRICT note: the `books` table is STRICT; the new columns use SQLite STRICT
-- types (INTEGER, REAL, TEXT). `series` is STRICT; sort_name TEXT is fine.

ALTER TABLE books ADD COLUMN publisher_id    INTEGER REFERENCES publishers(id) ON DELETE SET NULL;
ALTER TABLE books ADD COLUMN series_id       INTEGER REFERENCES series(id)     ON DELETE SET NULL;
ALTER TABLE books ADD COLUMN series_position REAL;
ALTER TABLE books ADD COLUMN summary         TEXT;
ALTER TABLE books ADD COLUMN rating          REAL;
ALTER TABLE books ADD COLUMN cover_image_url TEXT;

-- Partial indexes: the FK columns are nullable and the overwhelming majority
-- of books have no publisher/series yet. Indexing only non-NULL rows keeps
-- the index tight and skips NULL bookkeeping on INSERT for the common case.
CREATE INDEX IF NOT EXISTS idx_books_publisher_id ON books(publisher_id) WHERE publisher_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_books_series_id    ON books(series_id)    WHERE series_id    IS NOT NULL;

-- Augment series so UpsertSeries can use ON CONFLICT(name) and carry a
-- canonical sort form (e.g. "Foundation, The" for "The Foundation").
ALTER TABLE series ADD COLUMN sort_name TEXT;

-- uncomment if your DB has legacy duplicate series rows:
-- DELETE FROM series WHERE id NOT IN (SELECT MIN(id) FROM series GROUP BY name);

CREATE UNIQUE INDEX IF NOT EXISTS idx_series_name_unique ON series(name);

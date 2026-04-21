-- 019_book_formats.sql
-- Wave 4 Slice E: surface Calibre-observed file-format copies on the book
-- detail page. Calibre's `data` table carries (book, format, name, size)
-- rows that lit-ledger has historically dropped on import, leaving the
-- "Editions & Copies" panel empty. This migration adds a dedicated
-- book_formats table that the Calibre sync service replaces wholesale per
-- book on each sync so the set always reflects the canonical Calibre view.
--
-- Table shape:
--   id            surrogate key (autoincrement for stable client IDs).
--   book_id       FK into books(id), ON DELETE CASCADE so orphaned rows
--                 can never accumulate when a user deletes a book.
--   format        lowercase normalized extension (epub, pdf, mobi, azw3,
--                 cbz, txt, ...). Stored lowercased by the mapper; the
--                 column intentionally has no CHECK constraint so new
--                 Calibre extensions roll in without a schema bump.
--   relative_path Calibre-relative path to the on-disk file (relative to
--                 the active library root). Nullable because non-Calibre
--                 future sources may surface formats without a local file.
--   size_bytes    uncompressed bytes from Calibre's `data.uncompressed_size`.
--                 Nullable for the same reason.
--   created_at    Unix milliseconds — matches the project convention used
--                 by UnixTime and migration 007 (unixepoch() * 1000).
--
-- Uniqueness: (book_id, format) — each (book, format) pair appears at most
-- once. A book with two epub copies in Calibre is a data-modelling bug on
-- the Calibre side; collapsing here matches how the detail page renders.
--
-- Idempotency: every statement uses IF NOT EXISTS so repeated application
-- of migration 019 is a no-op. The migration runner already gates this
-- by schema_migrations, but the redundant guards keep the file safe to
-- hand-apply during development.

CREATE TABLE IF NOT EXISTS book_formats (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    book_id       INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    format        TEXT    NOT NULL,
    relative_path TEXT,
    size_bytes    INTEGER,
    created_at    INTEGER NOT NULL DEFAULT (unixepoch() * 1000)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_book_formats_book_format
    ON book_formats(book_id, format);

CREATE INDEX IF NOT EXISTS idx_book_formats_book
    ON book_formats(book_id);

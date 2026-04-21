-- 016_librarything_backfill.sql
-- Reattribute historical LibraryThing imports whose books fell back to
-- source='manual' during migration 012. Migration 012 deliberately skipped
-- this because `import_history` records the import event, not the linkage
-- to individual book rows. We can now heuristically rebuild that linkage via
-- timestamp-window matching: any `books` row still tagged 'manual' whose
-- `created_at` falls inside a completed LibraryThing import's execution
-- window almost certainly came from that import.
--
-- The `import_history` schema (migration 001) stores a single `imported_at`
-- timestamp — there is no separate `started_at` / `completed_at`. Single-file
-- LT imports are fast relative to any plausible human cadence (seconds, not
-- hours), so we widen the window by ±1 hour around `imported_at`. That is
-- generous enough to cover slow imports and clock drift between the database
-- clock and the process clock, but tight enough that multiple same-day
-- manual-added books do not get accidentally swept up.
--
-- Idempotency: the WHERE clause restricts updates to rows still tagged
-- 'manual'. After the first run these rows are tagged 'librarything' and
-- will not match again. Re-running is a no-op.
--
-- Scope: only 'manual' rows are touched. Rows already carrying 'calibre',
-- 'ebook_sync', 'csv', 'json', or any other non-manual source are left alone.
--
-- `imported_at` is stored in milliseconds (UnixTime), so the ±1h window is
-- 3_600_000 ms.
--
-- Escape hatch: users whose LibraryThing imports completed outside this ±1h
-- window (e.g. very slow imports, or significant clock drift) can re-run an
-- equivalent flip against a custom date range via
-- `POST /api/admin/reattribute-source`. Unlike this migration, the admin
-- endpoint does not require a matching `import_history` row — it flips every
-- `source='manual'` book whose `created_at` lies in the supplied window, so
-- operators must pick a window that does not overlap periods of genuine
-- manual book creation.

UPDATE books
SET    source     = 'librarything',
       updated_at = (unixepoch() * 1000)
WHERE  source = 'manual'
  AND  EXISTS (
           SELECT 1
           FROM   import_history ih
           WHERE  ih.source      = 'librarything'
             AND  ih.status      = 'completed'
             AND  books.created_at >= ih.imported_at - 3600000
             AND  books.created_at <= ih.imported_at + 3600000
       );

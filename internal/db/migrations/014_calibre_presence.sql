-- 014_calibre_presence.sql
-- Per-sync presence snapshots and tombstones for Calibre books.
-- All tables use STRICT mode. Timestamps are INTEGER (Unix milliseconds).
--
-- NULL-safety idiom: the triggers below use SQLite's `IS` / `IS NOT`
-- operators rather than `=` / `!=` whenever a column may be NULL. `IS` is
-- the NULL-safe equality operator: NULL IS NULL is true, NULL = NULL is
-- NULL. This matters for book_id (nullable FK) and file_hash (nullable
-- optional hash) specifically. Every `IS`/`IS NOT` in this migration is
-- deliberate.
--
-- `calibre_book_presence` is append-only: one row per (sync_log_id,
-- library_id, calibre_book_id) observed during a sync run. It is never
-- updated in place -- a BEFORE UPDATE trigger enforces this at the DB.
--
-- `calibre_book_tombstones` is upserted the first sync after a book
-- disappears from a library and is updated (not duplicated) on
-- re-appearance. The invariants
--   last_seen_at >= first_seen_at
--   removed_at IS NULL OR removed_at >= last_seen_at
-- are enforced by CHECK constraints, and a BEFORE UPDATE trigger prevents
-- first_seen_at from ever decreasing (so re-appearance monotonically
-- preserves history).
--
-- `calibre_book_overlap` exposes cross-library presence for a given book_id
-- based on each library's most recent *completed* sync. A crashed,
-- running, or failed sync with a higher id than the last completed one
-- must NOT become the authoritative "latest" snapshot -- otherwise a
-- partial/aborted run could silently erase books from the overlap view.
-- The view therefore joins calibre_sync_log and filters
-- status = 'completed' before picking MAX(sync_log_id) per library. For
-- each (library_id, calibre_book_id) we then take the presence row from
-- that completed-sync snapshot and group by book_id; a book is "in
-- overlap" when it appears in >= 2 libraries on their respective latest
-- completed syncs. The view deliberately reads from calibre_book_presence
-- (not calibre_book_mappings) so the result reflects the latest observed
-- reality, not whatever stale state a writer happened to leave in the
-- mappings table.

CREATE TABLE calibre_book_presence (
    id              INTEGER PRIMARY KEY,
    sync_log_id     INTEGER NOT NULL REFERENCES calibre_sync_log(id)   ON DELETE CASCADE,
    library_id      INTEGER NOT NULL REFERENCES calibre_libraries(id)  ON DELETE CASCADE,
    calibre_book_id INTEGER NOT NULL,
    book_id         INTEGER          REFERENCES books(id)              ON DELETE SET NULL,
    file_hash       TEXT,
    observed_at     INTEGER NOT NULL,
    CHECK (observed_at > 0),
    CHECK (calibre_book_id > 0),
    CHECK (file_hash IS NULL
           OR (length(file_hash) = 64 AND file_hash NOT GLOB '*[^0-9a-f]*'))
) STRICT;

CREATE UNIQUE INDEX idx_calibre_book_presence_unique
    ON calibre_book_presence(sync_log_id, library_id, calibre_book_id);

CREATE INDEX idx_calibre_book_presence_library_calibre_id
    ON calibre_book_presence(library_id, calibre_book_id);

CREATE INDEX idx_calibre_book_presence_library_sync_log
    ON calibre_book_presence(library_id, sync_log_id DESC);

CREATE INDEX idx_calibre_book_presence_book_id
    ON calibre_book_presence(book_id);

CREATE INDEX idx_calibre_book_presence_file_hash
    ON calibre_book_presence(file_hash)
    WHERE file_hash IS NOT NULL;

-- calibre_book_presence is append-only; a BEFORE UPDATE trigger enforces
-- this at the DB so application bugs cannot silently mutate history. The
-- one permitted mutation is the ON DELETE SET NULL cascade on book_id when
-- a parent books row is deleted -- that path must remain open, otherwise
-- deleting a book would fail with a cascade error. We detect that case as
-- "book_id transitioning from non-NULL to NULL, every other column
-- unchanged" and let it through.
--
-- Known limitation (R2-2, accepted): SQLite cannot distinguish an
-- ON DELETE SET NULL cascade from a direct UPDATE that happens to set
-- book_id from non-NULL to NULL with all other columns unchanged. The
-- whitelist therefore trusts application code to not mutate book_id
-- directly. This invariant is enforced by the calibre-multi-library skill
-- and additional tests in Phase 8; no DB-level tightening is possible
-- without parsing the trigger's call context, which SQLite does not
-- expose.
CREATE TRIGGER calibre_book_presence_no_update
BEFORE UPDATE ON calibre_book_presence
FOR EACH ROW
WHEN NOT (
         NEW.book_id         IS NULL
     AND OLD.book_id         IS NOT NULL
     AND NEW.id              IS OLD.id
     AND NEW.sync_log_id     IS OLD.sync_log_id
     AND NEW.library_id      IS OLD.library_id
     AND NEW.calibre_book_id IS OLD.calibre_book_id
     AND NEW.file_hash       IS OLD.file_hash
     AND NEW.observed_at     IS OLD.observed_at
)
BEGIN
    SELECT RAISE(ABORT, 'calibre_book_presence is append-only');
END;

-- Cross-table temporal invariant: a presence row's observed_at must not
-- precede the sync run it belongs to. If observed_at < sync_log.started_at
-- then either the clock moved backward between rows of the same sync or
-- the row is being attributed to the wrong sync -- both are bugs the DB
-- should catch at write time. Cost is a single indexed PK lookup per
-- insert, well below the noise floor of the insert itself.
CREATE TRIGGER calibre_book_presence_observed_at_monotonic
BEFORE INSERT ON calibre_book_presence
FOR EACH ROW
WHEN NEW.observed_at < (
    SELECT started_at FROM calibre_sync_log WHERE id = NEW.sync_log_id
)
BEGIN
    SELECT RAISE(ABORT, 'calibre_book_presence.observed_at must be >= calibre_sync_log.started_at');
END;

CREATE TABLE calibre_book_tombstones (
    id              INTEGER PRIMARY KEY,
    library_id      INTEGER NOT NULL REFERENCES calibre_libraries(id) ON DELETE CASCADE,
    calibre_book_id INTEGER NOT NULL,
    book_id         INTEGER          REFERENCES books(id)             ON DELETE SET NULL,
    last_hash       TEXT,
    first_seen_at   INTEGER NOT NULL,
    last_seen_at    INTEGER NOT NULL,
    removed_at      INTEGER,
    CHECK (first_seen_at > 0),
    CHECK (last_seen_at > 0),
    CHECK (calibre_book_id > 0),
    CHECK (removed_at IS NULL OR removed_at > 0),
    CHECK (last_seen_at >= first_seen_at),
    CHECK (removed_at IS NULL OR removed_at >= last_seen_at),
    CHECK (last_hash IS NULL
           OR (length(last_hash) = 64 AND last_hash NOT GLOB '*[^0-9a-f]*')),
    UNIQUE(library_id, calibre_book_id)
) STRICT;

CREATE INDEX idx_calibre_book_tombstones_book_id
    ON calibre_book_tombstones(book_id);

-- Re-appearance must not rewrite history backwards. first_seen_at is the
-- earliest observation ever recorded for this (library, calibre_book_id)
-- pair; upserts may advance last_seen_at and clear removed_at but must
-- never move first_seen_at later in time.
CREATE TRIGGER calibre_book_tombstones_first_seen_monotonic
BEFORE UPDATE OF first_seen_at ON calibre_book_tombstones
FOR EACH ROW
WHEN NEW.first_seen_at > OLD.first_seen_at
BEGIN
    SELECT RAISE(ABORT, 'calibre_book_tombstones.first_seen_at must not increase');
END;

-- The view rebases onto calibre_book_presence and enforces the
-- completed-sync invariant described in the header. For each library we
-- take its single latest sync_log_id where status = 'completed' and
-- include only (library, calibre_book_id) pairs observed in that latest
-- completed sync; a book that rotated out of a library will therefore
-- drop from the overlap even if it still has presence rows from older
-- syncs, and a crashed/failed sync never shadows the previous successful
-- snapshot. We then group by book_id and require >= 2 distinct libraries
-- on their respective latest completed syncs.
--
-- library_ids is emitted as a JSON array so the Go side can unmarshal into
-- []int64 deterministically (GROUP_CONCAT loses ordering/type guarantees
-- and needs tokenization).
CREATE VIEW calibre_book_overlap AS
WITH library_latest_sync AS (
    SELECT p.library_id, MAX(p.sync_log_id) AS sync_log_id
    FROM   calibre_book_presence p
    JOIN   calibre_sync_log      s ON s.id = p.sync_log_id
    WHERE  s.status = 'completed'
    GROUP  BY p.library_id
),
latest_presence AS (
    SELECT p.library_id, p.book_id
    FROM   calibre_book_presence p
    JOIN   library_latest_sync l
      ON   l.library_id  = p.library_id
     AND   l.sync_log_id = p.sync_log_id
    WHERE  p.book_id IS NOT NULL
)
SELECT book_id,
       json_group_array(DISTINCT library_id) AS library_ids,
       COUNT(DISTINCT library_id)            AS library_count
FROM   latest_presence
GROUP  BY book_id
HAVING COUNT(DISTINCT library_id) > 1;

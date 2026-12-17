-- 022_editions_canonical_format.sql
-- Post-021 cleanup: migration 021 introduced the partial UNIQUE index
-- editions_unique_bst on (book_id, source_id, COALESCE(format,'')). That
-- expression collapses NULL and empty-string formats into the same bucket,
-- but it does NOT collapse them into the runtime-code canonical sentinel
-- "other" that UpsertByBookSourceFormat writes. Consequence: a legacy row
-- with format IS NULL has index key '' while a new upsert with empty
-- input format is canonicalized to 'other' and inserted with index key
-- 'other'. The two rows do not collide on the partial UNIQUE index and
-- the table acquires duplicate editions for the same logical tuple.
--
-- Fix plan (ordering is load-bearing):
--   1. DROP the old partial UNIQUE index FIRST. Running the backfill
--      UPDATE while the old index is still present can raise a UNIQUE
--      constraint violation — migration 021's Step 1 may already have
--      inserted 'other' rows for the same (book_id, source_id) tuple,
--      and rewriting a NULL/empty-format row to 'other' with both rows
--      live collides on the old (format,'') expression the moment
--      Step 021-3 stamped it (index key '' vs 'other' before the
--      rewrite, then '' vs '' post-rewrite which the partial UNIQUE
--      index forbids for the same (book_id, source_id) pair).
--   2. Dedup pass: for every (book_id, source_id) group that would
--      collide under the NEW canonical expression
--      `COALESCE(NULLIF(TRIM(format),''), 'other')`, keep exactly one
--      row. Preference order:
--        (a) the row with a non-NULL external_id (preserves source
--            attribution that would otherwise be lost),
--        (b) then the oldest created_at (idempotent identity wins),
--        (c) then the smallest id (deterministic tiebreaker).
--      All other rows in the group are deleted. This pass is a no-op
--      on clean DBs because clean DBs have no collisions under the
--      new canonical expression.
--   3. Backfill: UPDATE every row whose format is NULL / empty /
--      whitespace-only to 'other'. Safe now that the UNIQUE index is
--      dropped AND the dedup pass guarantees no collisions remain.
--      Idempotent — re-running the UPDATE on a DB where every row is
--      already 'other' changes zero rows.
--   4. CREATE the new partial UNIQUE index with the canonical
--      expression. The index keeps its name (editions_unique_bst) so
--      the repo-walk contract test continues asserting on the single
--      canonical name. The new expression collides NULL, '', '  ',
--      and 'other' into the same key even if a future raw INSERT
--      slips past the canonicalization layer.
--
-- migrate.go wraps this whole file in a transaction, so a partial failure
-- rolls back cleanly and a re-run starts from a clean state. Each
-- statement is individually replayable.

-- Step 1: drop the old partial UNIQUE index BEFORE any row mutation so
-- the Step 2 dedup DELETE and the Step 3 UPDATE cannot trip it.
DROP INDEX IF EXISTS editions_unique_bst;

-- Step 2: dedup collisions under the NEW canonical key. Keep the row
-- with a non-NULL external_id first, then oldest created_at, then
-- smallest id. Delete all other rows in the colliding group.
--
-- The inner CTE computes the canonical key for every row and numbers
-- rows inside each (book_id, source_id, canonical_format) group in
-- preference order. Rows ranked 2+ are losers and get deleted.
DELETE FROM editions
 WHERE id IN (
     SELECT id FROM (
         SELECT id,
                ROW_NUMBER() OVER (
                    PARTITION BY book_id,
                                 source_id,
                                 COALESCE(NULLIF(TRIM(format), ''), 'other')
                    ORDER BY CASE WHEN external_id IS NOT NULL AND TRIM(external_id) <> '' THEN 0 ELSE 1 END ASC,
                             COALESCE(created_at, 9223372036854775807) ASC,
                             id ASC
                ) AS rn
           FROM editions
          WHERE source_id IS NOT NULL
     )
      WHERE rn > 1
 );

-- Step 3: backfill legacy rows. TRIM handles whitespace-only edge cases
-- (e.g. a legacy row with format = '  ' that neither the old nor the new
-- index expression would collapse to the same bucket as a new 'other'
-- insert).
UPDATE editions
   SET format = 'other'
 WHERE format IS NULL
    OR TRIM(format) = '';

-- Step 4: recreate the partial UNIQUE index with the canonical
-- expression. The recreated index uses the same name so
-- editions_write_contract_test.go and the runtime SELECT fallback
-- continue to reference the stable identifier.
CREATE UNIQUE INDEX IF NOT EXISTS editions_unique_bst
    ON editions(book_id, source_id, COALESCE(NULLIF(TRIM(format), ''), 'other'))
    WHERE source_id IS NOT NULL;

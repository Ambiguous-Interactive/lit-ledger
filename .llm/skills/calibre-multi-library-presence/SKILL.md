---
name: "calibre-multi-library-presence"
description: "Calibre presence and tombstone semantics: append-only calibre_book_presence with trigger-enforced no-UPDATE, one row per (sync_log_id, library_id, calibre_book_id), tombstone UPSERT on (library_id, calibre_book_id) with immutable first_seen_at, and the read-only completed-syncs-only overlap view with UnmarshalLibraryIDs. Use when touching presence snapshots, tombstones, or the overlap view."
metadata:
  trigger: "calibre_book_presence, calibre_book_tombstones, removed_at, first_seen_at, last_seen_at, append-only, calibre_book_overlap, json_group_array, UnmarshalLibraryIDs, completed sync"
  category: "feature"
---

# Skill: Calibre Multi-Library — Presence, Tombstones & Overlap

Child of [calibre-multi-library](../calibre-multi-library/SKILL.md); the do-not-regress
checklist lives in the parent.

## Presence and Tombstone Semantics

- `calibre_book_presence` is **append-only**. A trigger rejects `UPDATE`
  statements. The only allowed _column mutation_ on presence rows is
  the `ON DELETE SET NULL` cascade on `book_id` when a book is deleted;
  the entire row is removed by `ON DELETE CASCADE` from library or
  sync_log. Never `UPDATE` presence rows from application code.
- One presence row per `(sync_log_id, library_id, calibre_book_id)`.
  A sync writes one row per observed book, per run.
- `calibre_book_tombstones` is **UPSERT on `(library_id, calibre_book_id)`**:
  - `first_seen_at` is immutable and monotonic (trigger-enforced). It
    marks the first sync run in which the book disappeared.
  - On re-appearance: set `removed_at = NULL`, advance `last_seen_at`.
    Do not rewrite `first_seen_at`.
  - Invariant: `removed_at IS NULL OR removed_at >= first_seen_at`.
  - Never set `removed_at` before `last_seen_at` for the same row.
- Only presence rows whose `calibre_sync_log.status = 'completed'`
  participate in downstream views. Always finish the sync log transition
  to `completed` before relying on a sync's presence rows.

## Overlap View

- `calibre_book_overlap` is a read-only SQL view over the **most recent
  completed** sync per library. It surfaces books observed in more than
  one library.
- Library IDs per row are aggregated via `json_group_array(library_id)`.
  In Go, parse with `models.UnmarshalLibraryIDs` — do **not** roll your
  own JSON parse.
- Never switch the view off the `status = 'completed'` filter. A
  library mid-sync must not poison overlap.
- The view joins on `calibre_book_mappings.book_id`. Do **not** delete
  `calibre_book_mappings` rows during sync — overlap relies on
  presence, not on mapping churn.

## Related Skills

- [calibre-multi-library](../calibre-multi-library/SKILL.md) — parent skill: overview and
  do-not-regress checklist.
- [calibre-multi-library-scheduling](../calibre-multi-library-scheduling/SKILL.md) —
  the sync runs these schedules drive.

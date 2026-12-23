---
name: "calibre-multi-library"
description: "Invariants for Calibre multi-library identity, presence/tombstone history, per-library scheduling, and hashing"
metadata:
  trigger: "calibre-multi-library, calibre-overlap, calibre-presence, calibre-tombstone, calibre-schedule, file-hash"
  category: "feature"
---

# Skill: Calibre Multi-Library

**Trigger**: When touching any Calibre multi-library code — identity
(`file_hash`, ISBN), presence snapshots, tombstones, the overlap view,
per-library schedules, or the `/calibre/*` UI.

See [ADR 0001: Calibre multi-library identity and history model](../../../docs/adr/0001-calibre-identity-model.md).

---

## When to Use

- Modifying `internal/calibre/` (reader, writer, mapper, watcher, hasher)
- Modifying `internal/services/calibre_sync_service.go`,
  `internal/services/overlap_service.go`, or
  `internal/services/scheduler_service.go`
- Changing migrations 013/014/015 or any table/view they define
- Changing `/api/calibre/**` handlers
- Changing `/calibre/*` web pages or their API client wrappers

## When NOT to Use

- Base Calibre read/write plumbing without multi-library impact — prefer
  [calibre-integration](../calibre-integration/SKILL.md)
- Pure lit-ledger domain changes that never touch Calibre tables

---

## Overview: Two Layered Identities

Two layered identities. Do not collapse them (full rules in
[calibre-multi-library-identity](../calibre-multi-library-identity/SKILL.md)):

1. **Version identity — SHA-256 of file bytes** (`digital_files.file_hash`,
   canonical lowercase hex, never uppercase/`0x`-prefixed/non-hex).
2. **Book identity — validated ISBN, file digest, or source coordinates**
   (registered-source binding, owner publication lock, representative digest
   in version history).

Presence is append-only, tombstones are UPSERT-keyed, the overlap view
reads only completed syncs, schedules are XOR `cron`/`interval` with a
60-second floor — full semantics in the children below.

## Children

| Child                                                                            | Covers                                                                                 |
| -------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| [calibre-multi-library-identity](../calibre-multi-library-identity/SKILL.md)     | Version/book identity rules, source asset locations, file path safety                  |
| [calibre-multi-library-presence](../calibre-multi-library-presence/SKILL.md)     | Append-only presence, tombstone UPSERT semantics, overlap view                         |
| [calibre-multi-library-scheduling](../calibre-multi-library-scheduling/SKILL.md) | `calibre_schedules` XOR constraint, tick persistence, clock-skew clamp, panic recovery |
| [calibre-multi-library-api-ui](../calibre-multi-library-api-ui/SKILL.md)         | API conventions, `/calibre/*` UI conventions, testing requirements                     |

---

## Do-Not-Regress Checklist

- Do not switch `calibre_book_overlap` off the
  `status = 'completed'` filter.
- Do not store uppercase or non-hex values in `file_hash`.
- Do not `UPDATE` `calibre_book_presence` rows from application code.
- Do not delete `calibre_book_mappings` rows during sync.
- Do not set `removed_at` before `last_seen_at` in a tombstone.
- Do not remove the interval floor (60 seconds).
- Do not bypass `SafeRelativeLibraryPath` when constructing paths.
- Do not return bare arrays from list endpoints — always
  `ListResponse[T]` with `meta`.

---

## Related Skills

- [calibre-integration](../calibre-integration/SKILL.md) — base read/write plumbing
- [comprehensive-testing](../comprehensive-testing/SKILL.md) — 7-tier coverage
- [go-sqlite](../go-sqlite/SKILL.md) — PRAGMAs, connection pooling, migrations
- [go-concurrency](../go-concurrency/SKILL.md) — scheduler lock patterns
- [ui-path-inputs](../ui-path-inputs/SKILL.md) — path input component
- [library-data-model](../library-data-model/SKILL.md) — `digital_files` schema
- [media-source-coverage](../media-source-coverage/SKILL.md) — source stamping on
  Calibre-imported books

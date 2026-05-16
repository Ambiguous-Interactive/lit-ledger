# Session 049 — CalibreRepository Postgres Contract Slice

> Phase 3 (Database Portability). Adds the 26th dual-DB repository contract
> slice — `CalibreRepository` — and retires the remaining explicit Calibre
> SQLite-only scalar-`MAX` portability debt.

## Summary

`CalibreRepository` is now routed through the dialect layer across the Calibre
integration surface that has placeholder-bearing statements: libraries, sync
logs, book mappings, digital files, presence rows, tombstones, and schedules.
Overlap/version projection parity is covered by the contract.

Every row-creating path that previously depended on `LastInsertId` now uses
portable `INSERT ... RETURNING id`, including the prepared bulk presence insert
inside `BulkCreateBookPresence`. Statement placeholders are rewritten through
the selected dialect before execution or preparation.

The two tombstone monotonic-write queries now choose a dialect-specific
greatest expression:

- SQLite: `MAX(left, right)`.
- Postgres: `GREATEST(left, right)`.

The version aggregation query now chooses a dialect-specific JSON aggregation
expression:

- SQLite: `json_group_array(DISTINCT library_id)`.
- Postgres: `json_agg(DISTINCT library_id ORDER BY library_id)::TEXT`.

The two Calibre scalar-`MAX` entries were removed from the SQLite-only SQL
allowlist. The remaining Calibre `json_group_array` allowlist entry is now
documented as an intentional SQLite branch paired with a Postgres branch, not
open portability debt.

## Files Changed

| File                                             | Change                                                                                                                                                                                                            |
| ------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `internal/db/calibre.go`                         | Routed statements through `RewritePlaceholders`; replaced all Calibre `LastInsertId` usage with `RETURNING id`; added dialect-selected greatest and JSON aggregation helpers.                                     |
| `internal/db/calibre_contract_test.go`           | New dual-DB contract covering Calibre libraries, sync logs, mappings, digital files, presence, tombstones, overlap/version projections, schedules, nullable raw probes, rollback behavior, and missing-row paths. |
| `internal/db/sqlite_only_query_contract_test.go` | Removed completed Calibre scalar-`MAX` debts and narrowed the JSON aggregation allowlist entry to the intentional SQLite branch.                                                                                  |
| `PLAN.md`                                        | Marked the 26th repository slice complete and removed `CalibreRepository` from the remaining SQLite-shaped repository list.                                                                                       |

## Behavioral Pins Added

- **Portable insert IDs**: library, sync-log, mapping, digital-file, presence,
  bulk-presence, schedule create, and schedule upsert all populate model IDs
  via `RETURNING id`.
- **Nullable storage**: raw `CASE WHEN ... IS NULL` probes pin NULL and
  NOT-NULL branches for `last_sync_at`, `error_message`, `completed_at`,
  `digital_files.file_hash`, presence `book_id` / `file_hash`, tombstone
  `removed_at`, and schedule `next_run_at` / `last_error`.
- **Bulk presence atomicity**: duplicate rows in a prepared bulk insert roll
  back the whole batch; a valid batch assigns IDs for each row.
- **Latest completed sync**: presence listing ignores running/failed logs and
  uses the latest completed sync.
- **Tombstone monotonicity**: older upserts cannot regress `last_seen_at`, and
  `ClearTombstone` clears `removed_at` while advancing `last_seen_at`.
- **Projection parity**: overlap rows and version rows parse JSON library ID
  arrays consistently, including a version observed in two libraries.
- **Schedule semantics**: duplicate schedule creation returns `ErrDuplicate`;
  upsert preserves the existing ID; enabled-list filtering, tick nullable
  clearing, scoped delete, and missing-row behavior are pinned.

## Review Notes

Two sub-agents were requested for adversarial review, but both review runs
timed out without returning findings. They were closed so no background
sessions remained. A local adversarial pass then added two extra contract
assertions: the empty-hash digital-file branch and multi-library version
aggregation.

## Verification

- `go test -count=1 ./internal/db -run 'TestCalibreRepositoryContract|TestNoNewSQLiteOnlyRepositorySQL'`
- `go test -count=1 ./internal/db`
- `go test -count=1 ./...`
- `go vet ./...`
- `go build ./...`

All verification passed locally. Postgres contract execution remains gated by
`LIT_LEDGER_TEST_POSTGRES_DSN`, matching the existing repository harness.

## Remaining Phase 3 Work

- Bulk-enrichment filter portability was completed in session 051.
- Search parity/quality tests beyond the core `BookRepository.Search` branch
  completed in session 050.
- Service-layer dual-DB parity.
- Old-app/new-schema rolling-deploy compatibility tests.

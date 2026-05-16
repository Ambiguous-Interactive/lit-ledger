# Session 050 - BookRepository Postgres Contract Slice

> Phase 3 (Database Portability). Adds the 27th dual-DB repository contract
> slice - `BookRepository` - and retires the `books.go` SQLite-only
> `COLLATE NOCASE` portability debt.

## Summary

`BookRepository` now routes parameterized catalog SQL through the dialect
placeholder rewriter and uses portable `INSERT ... RETURNING id` for book
creation, including the `CreateInTx` path.

Catalog search is dialect-selected:

- SQLite keeps the existing FTS5 `books_fts MATCH` branch.
- Postgres uses `to_tsvector('simple', ...) @@ plainto_tsquery('simple', ...)`
  with `ts_rank`, matching the Postgres baseline search-vector index.

List language filtering and title sorting no longer depend on SQLite
`COLLATE NOCASE`. They use portable `LOWER(...)` expressions with stable ID
tie-breakers for title ordering.

## Files Changed

| File                                             | Change                                                                                                                                                                                                                        |
| ------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `internal/db/books.go`                           | Rewrote parameterized CRUD/list/relationship/work-key/search SQL through the dialect; replaced book `LastInsertId` usage with `RETURNING id`; added dialect-selected SQLite FTS5/Postgres full-text search branches.          |
| `internal/db/books_contract_test.go`             | Added dual-DB contract coverage for book CRUD, list filters, counts, search, publisher/series upserts, relationship replacement, work keys, ISBN/title+author dedupe lookups, source/media updates, and missing-row behavior. |
| `internal/db/sqlite_only_query_contract_test.go` | Removed completed `books.go` `COLLATE NOCASE` debts and documented the remaining FTS5 match as the intentional SQLite branch paired with the Postgres search branch.                                                          |
| `PLAN.md`                                        | Marked the 27th repository slice complete and removed `BookRepository` from the remaining SQLite-shaped repository list.                                                                                                      |

## Behavioral Pins Added

- **Portable book IDs**: `Create` and `CreateInTx` populate IDs through
  `INSERT ... RETURNING id`.
- **Nullable persistence**: optional book fields round-trip through create,
  read, and update paths.
- **Portable list semantics**: language filtering and title ordering work
  case-insensitively without SQLite-only collation syntax.
- **Relationship replacement**: author/category/tag setters and the combined
  relationship setter replace only the intended rows and preserve deterministic
  retrieval.
- **Publisher/series upserts**: no-transaction and transaction paths preserve
  existing IDs on conflict, including series `sort_name` first-write
  semantics.
- **Native search parity**: SQLite and Postgres use their native full-text
  search paths behind the same repository method.
- **Catalog counters and updates**: total/source/media counts, manual-source
  reattribution, media-type updates, work-key lookup, and cover-generation
  bump behavior are pinned.
- **Dedupe lookups**: ISBN normalization and title+author lookup both exercise
  the routed join queries and missing-row paths.

## Verification

- `go test -count=1 ./internal/db -run 'TestBookRepositoryContract|TestCalibreRepositoryContract|TestNoNewSQLiteOnlyRepositorySQL'`

Postgres contract execution remains gated by `LIT_LEDGER_TEST_POSTGRES_DSN`,
matching the existing repository harness.

## Remaining Phase 3 Work

- Bulk-enrichment filter portability was completed in session 051.
- Search parity/quality tests beyond the core `BookRepository.Search` branch.
- Service-layer dual-DB parity.
- Old-app/new-schema rolling-deploy compatibility tests.

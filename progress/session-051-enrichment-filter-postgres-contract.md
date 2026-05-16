# Session 051 - Enrichment Filter Postgres Contract

> Phase 3 (Database Portability). Retires the bulk-enrichment
> `books_enrichment_filter.go` SQLite-only case-insensitive filter debt.

## Summary

`BookRepository.ListBookIDsForEnrichmentFilter` is now portable across SQLite
and Postgres. Both query shapes route through the repository dialect
placeholder rewriter:

- Explicit `BookIDs` selection with a dynamic `IN (...)` placeholder list.
- Dynamic filter selection with media/source, title/author substring, missing
  field, and author-join conditions.

The title and author substring filters no longer depend on SQLite
`COLLATE NOCASE`. They now use `LOWER(...) LIKE LOWER(?)`, which preserves the
case-insensitive substring contract on both SQLite and Postgres.

## Files Changed

| File                                                   | Change                                                                                                      |
| ------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| `internal/db/books_enrichment_filter.go`               | Routed filter queries through `RewritePlaceholders`; replaced `COLLATE NOCASE` title/author matching.       |
| `internal/db/books_enrichment_filter_contract_test.go` | Added isolated SQLite/Postgres repository contract coverage for the enrichment book-filter helper.          |
| `internal/db/enrichment_jobs_test.go`                  | Removed the old SQLite-only focused enrichment filter test after replacing it with contract coverage.       |
| `internal/db/sqlite_only_query_contract_test.go`       | Removed the two completed `books_enrichment_filter.go` `COLLATE NOCASE` allowlist entries.                  |
| `PLAN.md`                                              | Removed the stale note that enrichment filtering was deferred SQLite-shaped SQL and marked this slice done. |

## Behavioral Pins Added

- **Explicit selection portability**: dynamic `BookIDs` placeholders are
  rewritten for the active dialect, deduplicated, sorted, and filtered to
  existing rows.
- **Title filter parity**: uppercase caller input matches mixed-case stored
  titles without SQLite-only collation syntax.
- **Author filter parity**: author substring filtering is case-insensitive
  through the join table.
- **Join deduplication**: a book with multiple matching authors still returns
  one book ID.
- **AND semantics**: source and author filters combine to narrow results.
- **Existing filters preserved**: media-type filtering and missing-description
  filtering retain their prior behavior.
- **Contract isolation**: the contract inserts a non-contract decoy row and
  scopes exact list assertions to contract-owned title/author markers.

## Verification

- `go test -count=1 ./internal/db -run 'TestBookRepository_ListBookIDsForEnrichmentFilterContract|TestNoNewSQLiteOnlyRepositorySQL'`

Postgres execution remains gated by `LIT_LEDGER_TEST_POSTGRES_DSN`, consistent
with the repository contract harness.

## Remaining Phase 3 Work

- Service-layer dual-DB parity.
- Search parity and quality tests beyond the core `BookRepository.Search`
  branch.
- Old-app/new-schema rolling-deploy compatibility tests.

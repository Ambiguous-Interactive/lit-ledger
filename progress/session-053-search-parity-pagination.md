# Session 053: Search Parity Pagination

## Scope

- Continued Phase 3 database portability work from `PLAN.md`.
- Focused on the open search parity tests item.
- Kept the session to one completed PLAN item because the change touches core
  repository search behavior.

## Changes

- Normalized `BookRepository.Search` pagination before SQL execution:
  `limit <= 0` now defaults to `20`, `limit > 1000` clamps to `1000`, and
  negative offsets clamp to `0`.
- Added a deterministic SQLite search tie-breaker with
  `ORDER BY rank, b.id ASC` so equal-rank result windows are stable.
- Added focused unit/query-builder coverage for search pagination
  normalization and the SQLite equal-rank ORDER BY tie-breaker without a live
  database or a large fixture.
- Extended the dual-DB `TestBookRepositoryContract` search coverage for
  offset page shape and empty-query behavior across SQLite locally and
  Postgres when `LIT_LEDGER_TEST_POSTGRES_DSN` is set.
- Updated `PLAN.md` to mark the search parity tests item complete while
  leaving service-layer parity and rolling-deploy compatibility work open.

## Validation

- `go test -tags fts5 ./internal/db -run 'TestBookRepositoryContract|TestBookRepository_Search|TestNormalizeBookSearchPagination|TestBookRepositorySearchSQLiteOrderByTieBreaker|TestBookRepositorySearchPostgresFactorsFullTextExpressions' -count=1`
- `go test -tags fts5 ./internal/db -count=1`
- `git diff --check`
- `npm run preflight:all-early`

## Review

- Search inventory sub-agent identified the pagination-normalization gap and
  the SQLite/Postgres negative `LIMIT` / `OFFSET` behavior difference.
- Adversarial review recommendation implemented: focused non-DB assertions now
  pin the normalization helper and SQLite query-builder ORDER BY contract.
- Final adversarial review recommendation implemented: the offset-page
  contract now compares `Search(..., limit=1, offset=1)` against the second row
  from the same dialect's `limit=2, offset=0` result, so ignoring `OFFSET`
  fails without assuming SQLite and Postgres share rank scores.

## Notes

- The offset assertion compares against the same dialect's first-page ordering
  rather than a hard-coded book ID. SQLite FTS5 `rank` and Postgres `ts_rank`
  are not equivalent, so the contract avoids pinning a false cross-dialect
  ranking guarantee.

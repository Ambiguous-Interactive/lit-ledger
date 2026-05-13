# Session 027 - SQLite Query Portability Guardrail

## Scope

Phase 3: Postgres and database portability.

Completed one bounded item: add executable checks that prevent hidden
SQLite-only behavior in new shared repository queries.

## Changes

- Added `internal/db/sqlite_only_query_contract_test.go`.
- The contract walks production Go string literals under `internal/db`, using
  the shared `testutil.WalkGoSourceFiles` source walker and AST parsing.
- The guardrail detects obvious SQLite-only SQL constructs:
  - FTS5 `MATCH`.
  - SQLite JSON aggregate functions.
  - `unixepoch()`.
  - SQLite scalar `MAX` / `MIN` used as a `GREATEST` / `LEAST` equivalent.
  - `COLLATE NOCASE`.
  - SQLite `INSERT OR` conflict algorithms: `ROLLBACK`, `ABORT`, `FAIL`,
    `IGNORE`, and `REPLACE`.
  - `REPLACE INTO`.
  - `last_insert_rowid()` and `changes()`.
  - SQLite catalog tables.
  - `PRAGMA`.
  - `STRICT`, `CREATE VIRTUAL TABLE`, `USING fts5`, and `WITHOUT ROWID`.
- Existing occurrences are intentionally allowlisted with a file path, narrow
  snippet, detector name, reason, and expected detector-match count so stale or
  broadened exceptions fail. Exemptions apply to exact detector matches inside
  the approved snippet, not to the whole string literal.
- Follow-up: replaced scalar `MAX` / `MIN` regexp classification with a
  top-level-argument-aware helper so nested scalar calls such as
  `MAX(CAST(x AS INTEGER), ?)` are detected and aggregate calls such as
  `MAX(COALESCE(x, ''))` are not falsely flagged.
- Updated `PLAN.md` to mark the Phase 3 repository-query guardrail item done.
- Updated ADR 0003 with the new repository-query drift policy and status log.

## Validation

- `gofmt -w internal/db/sqlite_only_query_contract_test.go`
- `go test ./internal/db -run 'TestNoNewSQLiteOnlyRepositorySQL|TestSQLiteOnlySQLContractDetectorSmoke|TestSQLiteOnlySQLMatchesClassifyExactMatches|TestSQLiteOnlySQLScalarMinMaxKeepsMatchSpan|TestSQLiteOnlyAllowlistSnippetDoesNotExemptWholeLiteral'`

## Follow-Up

Remaining Phase 3 work still includes full Postgres migrations, dual-database
repository/service contract tests, Postgres-compatible search implementation,
and replacement of the allowlisted SQLite-only repository SQL with dialect-aware
queries.

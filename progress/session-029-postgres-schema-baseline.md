# Session 029 - Postgres Schema Baseline

## PLAN Items Advanced

- Phase 3: Postgres and database portability.
- Completed the bounded item "Postgres migration baseline for the full existing
  schema through migration 026."

## Changes

- Added `internal/db/migrations/postgres/027_postgres_schema_baseline.sql` as
  the first real Postgres migration stream.
- The baseline creates the current fresh-install schema through
  `026_book_cover_generation.sql`, including category seed data, a Postgres
  full-text search index, current overlap view behavior, and Postgres trigger
  functions for the existing monotonic/append-only invariants.
- Kept repository/runtime query portability explicitly out of scope. Existing
  repositories still use SQLite-shaped placeholders, FTS5 search SQL, and
  SQLite-specific aggregate/function calls until the planned dual-DB harness and
  repository refactor.
- Updated migration tests so Postgres now asserts a dedicated stream exists
  instead of asserting it is absent.
- Added a gated live migration-up test,
  `TestPostgresMigrationUpWithDSN`, which runs only when
  `LIT_LEDGER_TEST_POSTGRES_DSN` points at a disposable Postgres database.
- Updated `PLAN.md`, `CHANGELOG.md`, and ADR 0003 so they no longer describe
  the Postgres stream as absent.

## Review Loop

- Explorer review identified the safe implementation slice: add a
  fresh-install Postgres baseline before the larger repository-query refactor.
- Adversarial review found issues with `digital_files.file_hash` parity,
  timestamp text shape, live migration-up coverage, stale ADR/comment text, and
  overclaiming search/runtime readiness.
- Follow-up fixes:
  - Added `digital_files.file_hash` regex validation and unique non-null parity.
  - Normalized `source_configs` defaults to a SQLite-parseable UTC text shape.
  - Added the gated live Postgres migration-up test.
  - Removed extra boolean-ish checks that tightened beyond the SQLite baseline.
  - Updated ADR/comment/PLAN/progress documentation to distinguish schema
    baseline support from full runtime parity.

## Verification

- `go test ./internal/db -run 'TestRunMigrationsWithDialectPostgresUsesDedicatedStream|TestPostgresSchemaBaselineShape|TestValidateMigrationStreamPostgresRejectsEmptySQLSet|TestMigrationsTableSQLIsDialectAware|TestMigrationRecordSQLIsDialectAware'`
- `go test ./internal/db -run 'TestRunMigrationsWithDialectPostgresUsesDedicatedStream|TestPostgresSchemaBaselineShape'`
- `go test ./internal/db`
- `bash scripts/check-db-portability-policy.sh`
- `bash scripts/check-db-portability-policy.test.sh`
- `npx prettier --write -- PLAN.md CHANGELOG.md docs/adr/0003-database-portability-strategy.md progress/session-029-postgres-schema-baseline.md`

## Remaining Phase 3 Work

- Wire CI or local test infrastructure that supplies
  `LIT_LEDGER_TEST_POSTGRES_DSN` automatically.
- Add the dual-DB repository/service contract harness.
- Refactor repository SQL for dialect-aware placeholders, upserts, JSON,
  timestamps, and search.
- Implement Postgres search query parity for title, author, tags, source, media
  type, and reading status filters.

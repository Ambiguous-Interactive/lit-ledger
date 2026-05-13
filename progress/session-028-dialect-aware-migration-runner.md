# Session 028 - Dialect-Aware Migration Runner

## Scope

Phase 3: Postgres and database portability.

Completed one bounded item: add a dialect-aware migration-runner scaffold and
layout contract without claiming full Postgres schema support.

## Changes

- Added `internal/db.RunMigrationsWithDialect(ctx, sqlDB, dialect)`.
- Preserved `RunMigrations(ctx, sqlDB)` as the existing SQLite compatibility
  wrapper, so current callers keep using the established SQLite migration
  stream.
- Split migration discovery into a per-dialect layout:
  - SQLite uses the existing embedded `internal/db/migrations` stream.
  - Postgres is reserved for `internal/db/migrations/postgres` and currently
    fails clearly before mutating the database because that stream does not yet
    exist. The runner also fails closed if the Postgres stream exists but has
    no SQL files.
- Moved `schema_migrations` metadata DDL behind dialect helpers:
  - SQLite keeps integer Unix-millisecond timestamps and `STRICT`.
  - Postgres metadata SQL uses `BIGINT`, the Postgres `NowExpr`, and no
    SQLite `STRICT` suffix.
- Routed the `schema_migrations` insert through the selected dialect's
  placeholder rewriter so Postgres receives `$1` instead of `?`.
- Added an explicit `-- lit-ledger:migration-transaction none` directive for
  future migrations that cannot run inside a transaction, such as Postgres
  concurrent index creation. Runtime parsing now fails closed on unknown or
  duplicate transaction directives and only permits non-transactional execution
  for the Postgres dialect; policy also requires the directive to be in the
  leading comment block before SQL starts.
- Extended the migration portability policy checker to recurse through dialect
  substreams such as `internal/db/migrations/postgres/*.sql`, while keeping the
  existing baseline exemption limited to top-level SQLite migrations and
  rejecting new migration filenames that reuse the baseline `001`-`026`
  numeric prefix range.
- Tightened the migration portability policy so `portable` migrations reject
  obvious Postgres-only syntax as well as SQLite-only syntax, and added a
  `postgres-only-approved ADR-0003` marker for explicit Postgres-stream
  exceptions with a required `-- SQLite:` rationale.
- Updated the SQLite-only query drift allowlist to reflect that the remaining
  `STRICT` literal in `migrate.go` is dialect-gated rather than shared SQL
  debt.
- Updated `PLAN.md`, `CHANGELOG.md`, ADR 0003, and the migration rules with the
  completed scaffold and the remaining Postgres migration-stream work.

## Validation

- `gofmt -w internal/db/migrate.go internal/db/migrate_test.go internal/db/sqlite_only_query_contract_test.go`
- `go test ./internal/db -run 'TestRunMigrations|TestMigrationNames|TestMigrationsTableSQL|TestMigrationRecordSQL|TestNoNewSQLiteOnlyRepositorySQL'`
- `go test ./internal/db -run 'TestMigrationTransactionModeFor|TestValidateMigrationTransactionMode|TestRunMigrationFromFSWithDialectNonTransactionalDirective'`
- `go test ./internal/db ./internal/db/dialect`
- `bash scripts/check-db-portability-policy.sh`
- `bash scripts/check-db-portability-policy.test.sh`
- `shellcheck -x scripts/check-db-portability-policy.sh scripts/check-db-portability-policy.test.sh`
- `bash scripts/pgx-driver-registration-contract.test.sh`
- `bash scripts/sqlite-driver-registration-contract.test.sh`

## Follow-Up

Remaining Phase 3 work still includes the actual Postgres migration stream for
the existing schema, dual-database migration-up tests, dual-database
repository/service contract tests, Postgres-compatible catalog search, and
repository SQL refactors for placeholders, upserts, time/boolean handling, JSON
aggregation, and SQLite-only search/collation behavior.

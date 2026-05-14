# Session 034 - Config Repository Postgres Contract

## Scope

Continued Phase 3 Postgres/database portability work by expanding the
dual-database repository contract coverage to `ConfigRepository`.

## Completed

- Converted `ConfigRepository` SQL to the dialect placeholder rewriter.
- Replaced SQLite-only `INSERT OR REPLACE` config writes with portable
  `INSERT ... ON CONFLICT(key) DO UPDATE SET value = excluded.value`.
- Added `TestConfigRepositoryContract` on the shared SQLite/Postgres harness.
- Covered missing get, Set insert/update, SetMany insert/update and empty
  no-op behavior, ordered list behavior, delete, and delete-missing behavior.
- Removed the obsolete `app_config` SQLite-only SQL allowlist entry.
- Updated `PLAN.md` to reflect the completed config contract slice and the
  remaining broader repository/service parity work.

## Validation

- Adversarial review finding: the config repository contract was added, but
  the protected `postgres-migrations` CI regex still omitted
  `TestConfigRepositoryContract`.
- Fixed `.github/workflows/ci.yml` and `scripts/workflow-contracts.test.sh` so
  the protected Postgres migration-up repository-contract regex includes
  `TestConfigRepositoryContract`.
- `go test -tags fts5 ./internal/db -run '^(TestConfigRepositoryContract|TestConfigRepositorySetMany|TestTagRepositoryContract|TestCategoryRepositoryContract|TestAuthorRepositoryContract|TestNoNewSQLiteOnlyRepositorySQL)$' -count=1`
- `bash scripts/workflow-contracts.test.sh` passed.

## Notes

- `LIT_LEDGER_TEST_POSTGRES_DSN` must be set to a disposable database named
  `lit_ledger_test` for local live Postgres execution; otherwise the Postgres
  contract subtest skips.

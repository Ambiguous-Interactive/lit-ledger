# Session 030 - Postgres Migration CI

## PLAN Items Advanced

- Phase 3: Postgres and database portability.
- Completed the bounded item "CI-provisioned Postgres migration-up coverage."

## Changes

- Added a dedicated `postgres-migrations` job to `.github/workflows/ci.yml`.
- The job runs on Ubuntu, starts an explicit `postgres:17-alpine` service,
  builds `LIT_LEDGER_TEST_POSTGRES_DSN` from the allocated service port, and
  runs:

  ```bash
  go test -tags fts5 ./internal/db -run '^TestPostgresMigrationUpWithDSN$' -count=1
  ```

- Made `build` depend on `postgres-migrations`, so release artifacts are not
  produced if the live Postgres migration-up check fails.
- Added workflow contract assertions that keep the Postgres migration job,
  explicit image tag, DSN wiring, focused test invocation, and build dependency
  from drifting out of CI.
- Updated `PLAN.md` and `CHANGELOG.md` to remove the stale note that live
  Postgres migration-up coverage still needed CI provisioning.
- Kept the completed scope limited to live Postgres migration-up CI coverage;
  the full dual-DB repository/service contract harness remains Phase 3 work.

## Review Loop

- Explorer review recommended this exact Phase 3 slice instead of starting the
  larger dual-DB repository/search refactor.
- Adversarial review found documentation wording risks around overclaiming the
  Postgres service image pin, dual-DB harness completion, and pending
  verification. This follow-up narrows those claims.
- Final adversarial review found no actionable issues. Residual scope is
  explicit: CI exercises the live Postgres migration-up path, while local runs
  skip it without a DSN, and repository query parity remains future work.

## Verification

- `bash scripts/workflow-contracts.test.sh` - PASS.
- `make lint-workflows` - PASS with the existing yamllint comment-spacing
  warning at `.github/workflows/ci.yml:676` outside this change.
- `bash scripts/check-db-portability-policy.sh` - PASS.
- `bash scripts/check-db-portability-policy.test.sh` - PASS.
- `go test -tags fts5 ./internal/db -run '^TestPostgresMigrationUpWithDSN$' -count=1 -v` -
  local skip-pass without `LIT_LEDGER_TEST_POSTGRES_DSN`; CI now supplies that
  DSN from the `postgres:17-alpine` service so the same test runs its live
  Postgres path there.
- `go test -tags fts5 ./internal/db -count=1` - PASS locally; the live
  Postgres migration-up body is skipped without `LIT_LEDGER_TEST_POSTGRES_DSN`.
- `npm run preflight:all-early` - PASS.
- `npm run preflight:changelog` - PASS.

## Remaining Phase 3 Work

- Add the dual-DB repository/service contract harness.
- Refactor repository SQL for dialect-aware placeholders, upserts, JSON,
  timestamps, and search.
- Implement Postgres search query parity for title, author, tags, source, media
  type, and reading status filters.

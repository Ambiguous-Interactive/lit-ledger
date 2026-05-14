# Session 032 - Tag Repository Postgres Contract

## Scope

Continued Phase 3 Postgres/database portability work by expanding the
dual-database repository contract coverage beyond the initial author slice.

## Completed

- Added a reusable repository contract harness in
  `internal/db/repository_contract_test.go`.
- Moved the existing author repository contract onto the shared harness.
- Converted `TagRepository` SQL to the dialect placeholder rewriter and
  portable `INSERT ... RETURNING id` instead of `LastInsertId`.
- Added `TestTagRepositoryContract` for create, get by ID, get by name, list,
  update, color clearing, delete, and not-found behavior.
- Updated the CI Postgres migration-up job so the live Postgres service runs
  both author and tag repository contracts.
- Updated workflow guardrail expectations for the renamed Postgres repository
  contracts job.
- Updated `PLAN.md` to reflect the completed tag contract slice and the
  remaining broader repository/service parity work.

## Validation

- `go test ./internal/db -run 'Test(RepositoryContractPostgresDSNWithSearchPathGuard|AuthorRepositoryContract|TagRepositoryContract|TagRepository_)'`
- `go test ./internal/db`
- `git diff --check`
- `scripts/workflow-contracts.test.sh`
- `make lint-workflows`
- `npm run preflight:shell-lint`
- `make check-agent-workflow-preflights`
- `make agent-workflow-checks`

## Review

- Explorer sub-agent selected `TagRepository` as the next low-risk Phase 3
  dual-DB slice.
- Adversarial review sub-agent found no issues in the repository contract and
  tag portability changes.

## Notes

- Local Docker is unavailable in this workspace, so live Postgres execution was
  not run locally. CI now covers the new tag contract through the
  `LIT_LEDGER_TEST_POSTGRES_DSN` path against the `postgres:17-alpine` service.

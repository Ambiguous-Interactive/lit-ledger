# Session 055: Rolling Deploy Compatibility Fixtures

## Scope

- Continued Phase 3 database portability work from `PLAN.md`.
- Focused on expanding old-app/new-schema rolling-deploy runtime fixtures.
- Kept the PLAN item partial because this adds representative legacy write
  coverage, not a complete frozen old-binary service-path suite.

## Changes

- Expanded `internal/db/rolling_deploy_compat_contract_test.go` with two new
  dual-DB repository-contract fixtures:
  - legacy `editions` inserts that omit post-migration `source_id`,
    `external_id`, and `created_at`, plus `digital_files` and
    `book_instances` child FK compatibility.
  - legacy `enrichment_jobs` inserts that omit post-migration
    `confidence_floor` and `merge_strategy`, plus `enrichment_job_books`
    child compatibility.
- Updated the protected `postgres-migrations` CI selector in
  `.github/workflows/ci.yml`.
- Updated `scripts/workflow-contracts.test.sh` so the workflow contract mirrors
  the protected CI command exactly.
- Updated `PLAN.md` to describe the expanded compatibility guard and keep the
  remaining broader frozen old-binary/service-path work visible.

## Validation

- `go test -tags fts5 ./internal/db -run '^(TestRollingDeployLegacy(Book|Edition|EnrichmentJob)InsertDefaultsAddedColumns)$' -count=1`
- `bash scripts/workflow-contracts.test.sh`
- `git diff --check`

## Review

- Implementation was completed by a sub-agent with a narrow write scope.
- A separate adversarial review sub-agent found no issues in the changed tests,
  CI selector, or workflow contract mirror.

## Notes

- Local validation covered SQLite. Postgres subtests require
  `LIT_LEDGER_TEST_POSTGRES_DSN`; CI runs these fixtures in the
  `postgres-migrations` job against a live Postgres service.

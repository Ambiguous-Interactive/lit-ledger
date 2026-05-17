# Session 052: Postgres CI Contract Coverage

## Scope

- Continued Phase 3 database portability work from `PLAN.md`.
- Focused on the open broader dual-DB repository contract coverage item.
- Kept the session to one completed PLAN item because the change touches CI
  guardrails.

## Changes

- Expanded `.github/workflows/ci.yml` `postgres-migrations` coverage so the
  live Postgres job runs all current repository-contract slices, not only the
  early Phase 3 subset.
- Updated `scripts/workflow-contracts.test.sh` so the workflow guardrail
  expects the expanded Postgres contract command.
- Added the later repository contract names to the protected regex:
  `TestBackupRepositoryContract`, `TestMetadataRepositoryContract`,
  `TestSyncRepositoryContract`, `TestMegaBackupRepositoryContract`,
  `TestEnrichmentJobsRepositoryContract`, `TestCalibreRepositoryContract`,
  `TestBookRepositoryContract`, and
  `TestBookRepository_ListBookIDsForEnrichmentFilterContract`.
- Updated `PLAN.md` to mark broader dual-DB repository contract CI coverage as
  complete while keeping service-layer parity, search parity, and rolling
  deploy compatibility work open.

## Validation

- `scripts/workflow-contracts.test.sh`
- Expanded CI-equivalent repository selector:
  `go test -tags fts5 ./internal/db -run "$repository_contracts" -count=1`
- Changed Go packages: `go test -tags fts5 ./internal/calibre ./internal/db`
- `npm run preflight:all-early`
- `make check-agent-workflow-preflights`
- `make lint-backend`
- `make agent-workflow-checks`

## Review

- Inventory sub-agent confirmed the expanded regex now has no missing current
  live repository contract tests.
- Adversarial review sub-agent found no issues in the CI regex, workflow
  guardrail, PLAN update, or progress claims.

## Notes

- This change does not add new repository behavior. It closes a CI coverage gap
  so already-authored live Postgres parity contracts are exercised by the
  dedicated Postgres service job.
- While running the full handoff gate, backend lint exposed Calibre gosec
  findings in existing code paths. The session includes narrow lint-only fixes
  that keep repository-owned SQL visible as fixed query templates and document
  the test-only helper subprocess rationale.

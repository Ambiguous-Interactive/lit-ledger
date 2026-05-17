# Session 054: Rolling Deploy Compatibility Guards

## Scope

- Continued Phase 3 database portability work from `PLAN.md`.
- Focused on the old-app/new-schema rolling-deploy compatibility item.
- Kept the item marked as partial because this session adds a strong guard
  slice, not a frozen old-binary compatibility suite across every service
  write path.

## Changes

- Added `internal/db/rolling_deploy_compat_contract_test.go`.
- Added a dual-DB legacy book insert contract that runs through the existing
  repository contract harness:
  - SQLite runs locally.
  - Postgres runs when `LIT_LEDGER_TEST_POSTGRES_DSN` is set.
  - The contract proves an old INSERT shape that omits post-migration `books`
    columns still succeeds after all migrations and defaults `source`,
    `media_type`, and `cover_generation` correctly.
- Added source-level migration compatibility guards:
  - `ADD COLUMN ... NOT NULL` must include a non-NULL default.
  - Obvious destructive or tightening operations are rejected unless explicitly
    allowlisted: `DROP TABLE`, `DROP COLUMN`, `RENAME TABLE`,
    `RENAME COLUMN`, `ALTER COLUMN ... SET NOT NULL`, `DROP CONSTRAINT`, and
    SQLite `CREATE TRIGGER`.
  - The scanner handles optional PostgreSQL `COLUMN` forms, quoted
    identifiers, comments, strings, dollar-quoted bodies, and stale allowlist
    entries.
- Added repository SQL projection guard coverage that rejects wildcard
  projections such as `SELECT *`, `SELECT *, id`, `SELECT b.*`, and quoted
  alias wildcards before migrations can make scan arity/order brittle.
- Added the runtime rolling-deploy contract to the protected
  `postgres-migrations` CI selector and updated the workflow contract fixture.

## Validation

- `go test -tags fts5 ./internal/db -run 'Test(RollingDeployLegacyBookInsertDefaultsAddedColumns|MigrationSourceRollingDeployCompatibilityGuard|DBRepositorySQLAvoidsWildcardSelects|NotNullAddColumnDefaultDetectorSmoke|MigrationDestructiveDetectorSmoke|RollingDeployInlineAllowMarkerIgnoredInStringLiteral|RollingDeployAllowListSnippetIgnoresCommentsAndStrings|WildcardSelectDetectorSmoke)$' -count=1`
- `bash scripts/workflow-contracts.test.sh`

## Review

- First adversarial review found missing Postgres runtime coverage, narrow
  migration guards, regex false negatives, wildcard SELECT detector gaps, and
  overbroad completion claims.
- Revision added dual-DB runtime coverage, CI wiring, tokenized migration
  scanning, stronger wildcard projection detection, and smoke tests.
- Second adversarial review found optional PostgreSQL `COLUMN` forms, quoted
  identifier keyword spoofing, and inline marker bypasses; all were fixed.
- Final adversarial review found `DEFAULT NULL` and raw allowlist snippet
  spoofing; both were fixed. The final review reported no blockers and
  consensus for the scoped guard work.

## Notes

- `PLAN.md` was updated to record this as an initial rolling-deploy
  compatibility guard slice, not full completion.
- Remaining Phase 3 work should add broader frozen old-app/new-schema
  compatibility fixtures across representative service write paths.

# Session 079 - Library Ownership Foundation

Date: 2026-05-31

## PLAN Items Advanced

- Phase 6: `Add library ownership to books and source/import results`

## Completed

- Added library ownership fields to `Book`, `SourceConfig`, `ImportHistory`,
  and `CalibreLibrary`, with repository defaults to `DefaultLibraryID` for
  legacy single-library callers.
- Added SQLite migration `040_library_ownership.sql` and Postgres migration
  `044_library_ownership.sql` to backfill ownership, keep old-binary inserts
  repaired to the default library, and make `books.work_key` uniqueness
  library-aware.
- Rebuilt SQLite `source_configs` during migration so connector labels are
  unique per library instead of globally; Postgres drops the prior global
  constraint and adds the same per-library uniqueness rule.
- Threaded target library IDs through CSV, JSON, LibraryThing TSV/RSS, scheduled
  source sync, Calibre sync ownership, connector configs, and work-key/ISBN/
  title-author dedupe lookups.
- Added library-scoped book repository helpers for search, work-key, ISBN,
  exact title+author, and fuzzy title+author probes.
- Updated source config creation to accept `libraryId`, and updated frontend DTO
  types for the new ownership fields.
- Added repository, migration, scheduler, connector, and API coverage for
  ownership round-trips, default-library repair, per-library uniqueness, and
  non-default library dispatch.
- Updated `PLAN.md` to close the ownership item while leaving membership-aware
  production filters open.

## Sub-Agent Review Loop

- Explorer passes identified Phase 6 ownership as the highest-priority next
  item after the membership foundation.
- First adversarial review found scheduled sync dropping `LibraryID`, source
  config API creation lacking `libraryId`, global search still unfiltered,
  source config label uniqueness still global, and RSS work-key stamping not
  race-aware.
- The main session fixed the scheduled-sync leak, API/client creation shape,
  RSS race path, and per-library source config uniqueness. Global production
  search/list authorization remains under the next PLAN item rather than this
  ownership slice.
- A second adversarial review verified the first fixes and escalated the
  source-config uniqueness gap as a blocker; that blocker was implemented in
  both SQLite and Postgres migrations with contract coverage.
- A third adversarial review found work-key race recovery was still relying on
  SQLite-only unique-constraint classification. The recovery path now delegates
  to the shared database unique-error classifier, with typed Postgres SQLSTATE
  coverage.
- Final adversarial verification found no remaining blockers. Consensus was
  reached that the ownership foundation is ready, with membership-aware
  production filtering tracked as the next PLAN item.

## Verification

- `go test -tags fts5 ./internal/db -run 'Test(Migration040|SourceConfigRepositoryContract|RollingDeploy)' -count=1`
- `go test -tags fts5 ./internal/api -run 'TestSourcesHandler_CreateAndGetConfig' -count=1`
- `go test -tags fts5 ./internal/db ./internal/services ./internal/sources/... ./internal/api -count=1`
- `go test -tags fts5 ./internal/services -run 'TestSourceScheduler|TestImportLibraryThingRSSItems|TestDedupe' -count=1`
- `go test -tags fts5 ./internal/services -run 'TestDedupeWorkKeyUniqueViolationRecognizesPostgresSQLState' -count=1`
- `go test -tags fts5 ./internal/api -run 'Test.*Source|TestSources' -count=1`
- `scripts/check-db-portability-policy.sh`
- `go run ./cmd/generate-postgres-contract-step -check`
- `make lint-plan-checkboxes changelog-check lint-postgres-contract-step-mirror`
- `npm run build` from `web/`
- `git diff --check`

## Notes

- Full membership-aware production filtering and authorization for book lists,
  global search, detail, covers, downloads, imports, recommendations,
  notifications, and operator surfaces remains open in `PLAN.md`.
- The SQLite `source_configs` rebuild is a deliberate uniqueness-key swap: the
  old global inline constraint cannot be dropped in place, so schedules are
  copied aside and restored in the same migration transaction.

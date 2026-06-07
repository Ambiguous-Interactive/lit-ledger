# Session 086 — Enrichment Jobs Library Scope (last `admin_scope: library` group)

## Summary

Completed the **final** Phase 6 `admin_scope: library` route group: bulk metadata
enrichment jobs (`enrichment_jobs`) now carry a `library_id` dimension, and all
six `/api/enrichment/jobs/*` routes move from instance-admin-only into
per-library `library_admin` enforcement (ADR-0002 §D7 dual-layer gate). With this
slice, **every** `admin_scope: library` route group (source configs, imports,
ebook-sync configs/events, and enrichment jobs) is per-library enforced —
`TestLibraryClassifiedRoutesArePartitioned`'s `pendingInstanceEnforcement` bucket
is now empty.

This mirrors the session-085 sync slice but is materially harder because
enrichment jobs **mutate book metadata**: the filter that selects which books a
job will rewrite had to be constrained to the authorized library, and the
global single-active-job invariant forced careful existence-hiding (including a
409-conflict id leak that had to be closed).

## Key design decision

**Every enrichment job belongs to exactly ONE library.** A job that omits
`libraryId` targets the default library (id 1), not the whole instance. The
filter resolution (`ListBookIDsForEnrichmentFilter`) is constrained to that
library on BOTH paths, so a library admin (or an instance admin scoping to a
library) can never enrich books outside the target. For the overwhelmingly
common single-library install this is a no-op; for a multi-library instance
admin it means "one job per library" (documented as an operator note in the
CHANGELOG). This is the cleanest reading of the PLAN brief and keeps the
rolling-deploy `NULL → default-library` mechanism intact.

Invariants preserved:
- The single-active-job partial unique index (`idx_enrichment_jobs_one_active`)
  stays **global** (one active job server-wide — decided 2026-06-06). The
  migrations leave it untouched.
- `EnrichmentJobService.Enqueue`'s `s.repo.GetActiveJob` remains the FIRST repo
  call (AST-pinned by `enrichment_job_single_active_contract_test.go`); the
  added `libraryID` defaulting is a pure computation, so it may precede it.
- The worker (`runOnePending`) keeps calling the global `GetActiveJob` and
  processes the pre-resolved, already-library-scoped `enrichment_job_books`
  set — it needs no library awareness.

## What changed

### Data layer
- **`internal/db/migrations/043_enrichment_library_scope.sql`** (new,
  `sqlite-only-approved`) — nullable `library_id INTEGER REFERENCES
  libraries(id) ON DELETE RESTRICT` + backfill to 1 + index +
  `AFTER INSERT … WHEN NEW.library_id IS NULL` repair trigger (mirrors migration
  040 books ownership).
- **`internal/db/migrations/postgres/047_enrichment_library_scope.sql`** (new,
  `postgres-only-approved`) — `BIGINT … DEFAULT 1` column + backfill + index.
- **`internal/models/enrichment_job.go`** — `LibraryID int64` on `EnrichmentJob`.
- **`internal/db/enrichment_jobs.go`** — `library_id` added to the
  `enrichmentJobColumns` projection (lead position) and `scanEnrichmentJobRows`;
  `CreateJob` defaults `0 → DefaultLibraryID` via `defaultLibraryIDWhenUnset` and
  binds the column. New `GetActiveJobForLibraries` (active job within an id set,
  empty-set → nil) and `ListJobsByLibraryIDs` (paginated, IN-filtered,
  empty-set → empty). The unscoped `GetActiveJob`/`ListJobs` are retained for the
  worker + instance-admin views.
- **`internal/db/books_enrichment_filter.go`** —
  `ListBookIDsForEnrichmentFilter(ctx, filter, libraryID)`: `requirePositiveLibraryID`
  guard; composite path seeds `b.library_id = ?` as the first WHERE condition
  (conditions/args kept in lockstep); explicit-`bookIds` path intersects the
  scanned rows with the library **in Go** (`SELECT b.id, b.library_id … ; if
  rowLibraryID != libraryID { continue }`) so the `int64InClauseArgs` output
  flows UNMODIFIED into `QueryContext` — required by the batch-helper AST
  contract (`TestBatchRepositoryMethodsUseSharedBatchHelper`, which forbids
  reassigning `args`). The result set is caller-id-bounded, not a table scan.

### Service layer
- **`internal/services/enrichment_job_service.go`** — `EnqueueRequest.LibraryID`;
  `Enqueue` resolves+defaults the library (pure, before the GetActiveJob guard),
  scopes `resolveFilter`, and stamps `job.LibraryID`; `Preview(ctx, filter,
  libraryID)` scopes identically; new `GetActiveJobForLibraries` /
  `ListJobsByLibraryIDs` passthroughs; the two repo/book interfaces +
  `resolveFilter` + the book-filter adapter gained the `libraryID` parameter /
  methods.

### Authorization layer
- **`internal/api/enrichment_jobs.go`** — `enqueueRequest.LibraryID`; new
  `authorizeTargetLibrary` (default → `requireLibraryAdmin`, 403) used by
  `Enqueue` + `Preview`; `GetActive`/`List` branch on `principal.InstanceAdmin`
  vs the SQL-filtered library variants; `GetJob`/`CancelJob` fetch then
  `authorizeExistingLibraryResource` (404 existence-hiding) before any
  read-back/mutation; `CancelJob` + `Enqueue` authorize BEFORE the rate-limit
  side effect. New `activeJobIDVisibleTo` closes the **409 leak**: the
  job-in-progress conflict echoes the active job's id only when the caller may
  administer that job's library, else 0.
- **`internal/api/auth_middleware.go`** — the 6 enrichment routes added to
  `libraryAdminScopedRoutes`; comments updated (every `admin_scope: library`
  group is now wired).
- **`docs/permissions/route-classification.yaml`** — enrichment + sync comment
  blocks rewritten to state per-library enforcement.

### Tests + docs
- **`internal/db/enrichment_jobs_contract_test.go`** — on-disk `library_id` probe
  (`assertEnrichmentJobLibraryIDOnDisk`); default-library backfill assertion on
  the happy path; a dedicated library-scope block creating a second library,
  asserting explicit-library round-trip, and exercising
  `GetActiveJobForLibraries` (own/other/empty + the global `GetActiveJob`) and
  `ListJobsByLibraryIDs` (own/default/empty). Runs SQLite locally + CI Postgres.
- **`internal/db/books_enrichment_filter_contract_test.go`** — all calls pass
  `DefaultLibraryID`; new cross-library section proves a second-library book is
  excluded from a default-library filter and is the only match for a
  second-library filter (composite + explicit-id intersection).
- **`internal/db/batch_repository_contract_test.go`** — updated the
  `ListBookIDsForEnrichmentFilter` call for the new signature.
- **`internal/db/rolling_deploy_compat_contract_test.go`** — allowlist entry for
  the new SQLite trigger; **(adversarial-review add)** the legacy-insert contract
  now asserts the omitted `library_id` backfills to 1 AND the `queued` status is
  untouched — pinning the trigger/DEFAULT path on an active-status row (the one
  novel risk: trigger UPDATE vs the global single-active index) on both dialects.
- **`internal/api/library_admin_scope_test.go`** — drained
  `pendingInstanceEnforcement`; new `TestEnrichmentHandler_LibraryAdminPerLibraryEnforcement`
  matrix (preview/enqueue 403 cross-library, GetJob/Cancel 404 existence-hiding,
  List SQL-filter, GetActive hiding, the 409 id-hiding `jobId==0`, and
  instance-admin-sees-all incl. the 409 still showing the id).
- **`internal/services/enrichment_job_service_test.go`** — fakes updated for the
  new interface methods + the `libraryID` filter param.
- **`CHANGELOG.md`** — `[Unreleased] → Added` entry incl. the operator note.

## Sub-agent adversarial review loop

Followed the implement → adversarial-review → fix loop. Three independent
reviewers ran in parallel:
- **Security/authorization** traced all 6 routes end-to-end, the filter
  constraint (both paths), the 409 id-hiding, and the worker; verdict
  **SHIP, authorization-airtight**. Raised one MAJOR but **pre-existing,
  out-of-diff** finding: `/api/activity` exposes the active enrichment job
  cross-library (see follow-ups). One declined nit (scan `library_id` as
  `sql.NullInt64` — fails closed today, matches the sync precedent's plain-int64
  scan).
- **Data-layer/portability** empirically verified (against the real
  modernc SQLite driver) that the repair trigger backfills a `queued` row
  WITHOUT self-tripping the partial unique index; verdict **SHIP**. Raised one
  MINOR test-coverage gap (the rolling-deploy contract didn't assert the new
  column's backfill) → **fixed this session**.
- **Correctness/regression** mutation-tested the four load-bearing handler
  assertions (each fails when the guard is broken) and confirmed the
  single-active contract, worker, preview/enqueue parity, and rate-limit
  ordering; verdict **SHIP, no issues**.

Consensus: the six-route change is at the 110/100 bar. The one actionable
in-scope finding (rolling-deploy backfill assertion) was applied and re-verified.

## Verification (all green; SQLite local, Postgres is CI-only)
- `go build -tags fts5 ./...`, `go vet ./internal/...`, `gofmt`/`goimports` — clean.
- `go test -tags fts5 ./internal/{db,services,api,models}/` — PASS (the only
  failure observed was `TestSourceScheduler_HonorsRateLimited`, a pre-existing
  timing flake unrelated to this change — passes 3× in isolation; no scheduler
  files were touched).
- Targeted: `TestEnrichmentJobsRepositoryContract`,
  `TestBookRepository_ListBookIDsForEnrichmentFilterContract`,
  `TestBatchRepositoryMethodsUseSharedBatchHelper`,
  `TestEnrichmentHandler_LibraryAdminPerLibraryEnforcement`,
  `TestLibraryClassifiedRoutesArePartitioned`,
  `TestRouteAuthenticationMiddlewareLibraryAdminGate`,
  `TestEnqueueChecksGetActiveJobFirst`, the rolling-deploy + sqlite-only +
  duplicate-SQL + pagination contracts — PASS.
- `scripts/check-db-portability-policy.sh`, `make lint-postgres-contract-step-mirror`,
  `make lint-plan-checkboxes` — PASS. `make changelog-check` — satisfied
  (`[Unreleased]` entry present).

## Notes / deferred (tracked in PLAN.md Phase 6 follow-ups)
- **Changes are uncommitted** (standing convention — the user commits).
- **`/api/activity` cross-library exposure** (HIGH): the activity aggregation +
  SSE stream still read the unscoped `GetActiveJob` and are classified
  `authenticated`, so the active enrichment job's id + progress leak
  cross-library — undercutting the existence-hiding this slice shipped for the
  six routes. Pre-existing (predates the enrichment slice; the
  route-classification file already flags the missing service-layer filter).
  Natural next session: thread the principal through `ActivityService.List` +
  `Subscribe`, filter the enrichment entry by `IsLibraryAdminOf(job.LibraryID)`,
  and make the instance-scoped kinds (calibre sync, mega backup, deps)
  instance-admin-only.
- **Enrichment-dialog library-target parity** (rule 61): the web
  `EnrichmentFilterDialog` still omits `libraryId`, so a scoped library_admin of
  a non-default library can't enqueue from the UI (defaults to the default
  library → 403). Not a regression (enrichment was instance-admin-only before).
  Mirror the Sources/EbookSync forms via `library-targets.ts` + add the additive
  `libraryId` to the `EnrichmentJob` TS type.

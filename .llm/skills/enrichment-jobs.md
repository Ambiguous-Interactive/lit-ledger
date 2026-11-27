# Skill: Bulk Metadata Enrichment Jobs

<!-- trigger: enrichment_jobs, enrichment_job_books, EnrichmentJobService, EnrichBookAndApply, ApplyMergedToBook, ErrJobInProgress, GetActiveJob, RepairOrphans, EnrichmentFilter, EnrichmentJobsHandler, EnrichmentFilterDialog, JobProgress, /api/enrichment/jobs, single-active-job, auto-apply | Persistent bulk metadata enrichment with single-active-job invariant, restart-safe orphan repair, and auto-apply of merged metadata to books rows | Feature -->

**Trigger**: When adding, editing, or reviewing the bulk enrichment
pipeline — anything under `internal/db/enrichment_jobs.go`,
`internal/services/enrichment_job_service.go`,
`internal/api/enrichment_jobs.go`, the
`enrichment_jobs` / `enrichment_job_books` migrations, or the matching
TS / React surface (`web/src/pages/EnrichmentJobs.tsx`,
`EnrichmentFilterDialog`, `JobProgress`).

**Audience**: Any contributor adding new filter dimensions, worker
behaviors, or UI affordances to the bulk enrichment subsystem.

---

## The Single Active Job Invariant

At most ONE enrichment job is in flight at any time. Three enforcement
layers:

1. **Service**. `EnrichmentJobService.Enqueue` calls
   `repo.GetActiveJob(ctx)` IMMEDIATELY after request validation; a
   non-nil result short-circuits with `ErrJobInProgress` + existing id.
2. **Repository**. `GetActiveJob` returns the lowest-id active row.
3. **DB**. Migration 024's partial UNIQUE index closes the
   reader→writer race; see "Cross-DB Race Guard".
4. **API**. `EnrichmentJobsHandler.Enqueue` maps `ErrJobInProgress` to
   HTTP 409 with `{ "data": { "jobId": <existing> } }`.

**Contract test**:
[`internal/services/enrichment_job_single_active_contract_test.go`](../../internal/services/enrichment_job_single_active_contract_test.go)
AST-walks `Enqueue` and asserts the FIRST `s.{repo,booksRepo}.*` call
is `s.repo.GetActiveJob`.

## Restart-Safe Orphan Recovery

`Start(ctx)` first attempts `repo.RepairOrphans` with a five-second timeout.
If that attempt fails, the worker retries at its polling interval and takes
jobs only after repair succeeds. `Start` returns the initial error for logging.
Always call `Stop`, which cancels a pending or in-flight repair.
Running jobs become failed, and the repair preserves every recorded outcome
and counter. A pending audit row on a job that started has no recorded outcome.
The catalog write may have committed, so Job Detail shows **outcome unknown**
and the restart diagnostic asks the librarian to inspect those books before
retrying. Pending rows on a terminal job that never started show **not started**.
The worker picks up queued jobs after boot.

`TestEnrichmentRestartAfterUnrecordedApplyServiceDBContract` exercises a catalog
write followed by audit-write loss and a worker restart on SQLite and Postgres.

## Filter Resolution Happens at Enqueue Time

The filter resolves to a stable `[]int64` inside `Enqueue` and is
persisted in `enrichment_job_books`. The worker NEVER re-runs the
filter against the live DB — books added after enqueue are NOT
surprise-included.

Filter fields (mirror `models.EnrichmentFilter`):

- `bookIds` — short-circuits all other fields.
- `mediaType` — `digital` / `physical` / `both` / `unknown`.
- `source` — registry id.
- `authorContains` / `titleContains` — case-insensitive substring.
- `missing` — OR over `cover` / `description` / `pageCount` / `publicationDate`.

## Adding a New Filter Field

Four sites in one PR:

1. **Model** —
   [`internal/models/enrichment_job.go`](../../internal/models/enrichment_job.go):
   add field to `EnrichmentFilter` and update `Validate()` with a
   message that does NOT echo caller-supplied bytes.
2. **SQL filter helper** —
   [`internal/db/books_enrichment_filter.go`](../../internal/db/books_enrichment_filter.go):
   parameterized `WHERE` fragment + bind-arg pair.
3. **Service validation** — registry checks belong in
   `validateFilter` so the model stays free of registry imports.
4. **Frontend** —
   [`web/src/lib/types.ts`](../../web/src/lib/types.ts) +
   [`web/src/components/EnrichmentFilterDialog.tsx`](../../web/src/components/EnrichmentFilterDialog.tsx).
5. **Test** — extend
   [`internal/db/enrichment_jobs_test.go`](../../internal/db/enrichment_jobs_test.go)
   and
   [`web/src/components/__tests__/EnrichmentFilterDialog.test.tsx`](../../web/src/components/__tests__/EnrichmentFilterDialog.test.tsx).

## API Surface

- `POST /api/enrichment/jobs` — Enqueue. 202 success, 409 with the
  existing job id on conflict, 429 on rate-limit.
- `POST /api/enrichment/jobs/preview` — count. NOT rate-limited.
- `GET /api/enrichment/jobs/active` — `{ data: <job-or-null> }`.
  Pagination params rejected.
- `GET /api/enrichment/jobs` — paginated `ListResponse[EnrichmentJob]`.
- `GET /api/enrichment/jobs/:id` —
  `ItemResponse[{ job, books: ListResponse[EnrichmentJobBook] }]`.
- `POST /api/enrichment/jobs/:id/cancel` — 204; observed between books.

Pagination follows CLAUDE.md rule 14 and rule 20
(`rejectPaginationParams` for `/active`).

## Worker Concurrency

Buffered notify channel + 30s poll backstop. Per-job fan-out uses a
size-`workerLimit` semaphore (default 4); each per-book goroutine has
`defer recover()` per CLAUDE.md rule 11 — a panicking book records
`failed` with the panic message, the job continues.

Cancellation is observed BETWEEN books (see
`defaultCancellationCheckInterval`), not inside the per-book provider
call. Post-loop bulk skip handles audit cleanup — see "Cancellation &
Stop Audit Semantics" below.

## Bulk Apply Policy (two-mode model)

The per-book worker calls
`EnrichmentService.EnrichBookAndApply`, which runs `EnrichBook`
(persists per-source `metadata_sources` rows) AND immediately invokes
`EnrichmentService.ApplyMergedToBook` so the books row reflects the
merged metadata when the job completes. Without auto-apply, a
"successful" bulk run leaves the user's library visually unchanged.

Two operator-tunable knobs live on a single `services.BulkApplyPolicy`
struct:

- **Confidence floor** (`policy.Floor`). Reads from the
  `enrichment.bulk.confidence_floor` setting (default `0.85`, mirrors
  the frontend `CANDIDATE_CONFIDENCE_THRESHOLD` constant). The bulk
  worker compares `result.TopConfidence` (set by
  `mergeBestCandidate`) to the floor BEFORE writing the book row;
  below-floor results return `services.ErrBelowConfidenceFloor` and
  the per-book audit row records `Skipped` with a reason prefixed by
  `LowConfidenceSkipReasonPrefix` (`"low-confidence:"`).
- **Merge strategy** (`policy.Strategy`). Reads from the
  `enrichment.bulk.merge_strategy` setting (default `blank-wins`).
  - `blank-wins`: only fill empty fields on the book. Curated values
    are preserved exactly (same as EnrichmentPanel "Keep current").
  - `confident-overwrite`: per field, replace a non-empty book value
    with the enrichment value when the contributing candidate's
    per-field confidence (tracked in
    `result.ContributingByField`) is at or above the floor.

Per-job overrides (`POST /api/enrichment/jobs` request body fields
`confidenceFloor` / `mergeStrategy`) land on the new
`enrichment_jobs.confidence_floor` / `merge_strategy` columns added by
migration 025; the worker resolves the effective policy ONCE per job
(NOT per book) so an operator editing the setting mid-run cannot
flip the policy halfway through.

Cover routing follows the same `services.RouteCoverFields` helper the
API Update handler uses, so a URL-shaped cover lands on
`coverImageUrl` and a path-shaped cover lands on `coverImagePath`
regardless of which entry point produced the write. An apply-step
failure is surfaced as the per-book audit row's error so operators
see "fetch succeeded but apply failed" rather than a misleading
generic enrichment error.

## Cross-DB Race Guard

Migration
[`024_enrichment_jobs_unique_active.sql`](../../internal/db/migrations/024_enrichment_jobs_unique_active.sql)
adds a partial UNIQUE index `idx_enrichment_jobs_one_active` over a
constant expression so AT MOST ONE row with `status IN ('queued',
'running')` can exist regardless of how many goroutines race
CreateJob. The index closes the GetActiveJob (reader pool) → CreateJob
(writer pool) race the in-process guard cannot. The repository surfaces
the violation as `db.ErrDuplicate`; the service maps it to
`ErrJobInProgress` with the existing job's id (same shape as the
in-process path).

## Cancellation & Stop Audit Semantics

Two related rules govern shutdown / cancellation cleanup:

1. **Audit writes outlive worker cancellation**. `processOne` and per-book
   panic recovery derive a bounded audit context from
   `context.WithoutCancel(ctx)`. This preserves activity values and gives
   in-flight outcomes time to persist after Stop cancels the worker.
2. **Bulk skip after wg.Wait**. After all worker goroutines exit,
   `runOnePending` can skip remaining books for a cancelled job when every
   attempted outcome was recorded. Audit write failures leave unrecorded
   outcomes for inspection. The worker retries finalization without replaying
   catalog writes.

Coverage: `TestEnrichmentJobService_StopMidJobMarksAuditRows` in
[`internal/services/enrichment_job_service_test.go`](../../internal/services/enrichment_job_service_test.go)
and `TestEnrichmentJobsRepository_MarkRemainingSkipped` /
`TestEnrichmentJobsRepository_RepairOrphansPreservesUnknownOutcomes` in
[`internal/db/enrichment_jobs_test.go`](../../internal/db/enrichment_jobs_test.go).

## Rate Limiting & Frontend Debounce

- `Enqueue` and `Cancel` share a per-client-IP cooldown (1 hit / 10 s).
  IP extraction honors `cfg.TrustProxyHeaders` /
  `cfg.TrustedProxyCIDRs` via `requestRateLimitIdentifier`, so two
  operators behind the same reverse proxy do not share a cooldown.
- `Preview` is INTENTIONALLY NOT rate-limited (read-only, single SQL
  query). The filter dialog
  ([`web/src/components/EnrichmentFilterDialog.tsx`](../../web/src/components/EnrichmentFilterDialog.tsx))
  debounces the assembled filter via
  [`useDebouncedValue`](../../web/src/hooks/useDebouncedValue.ts)
  (400ms trailing) so the practical request rate is one preview per
  edit burst even with continuous typing.

## Frontend Realtime Refresh

[Enrichment Jobs](../../web/src/pages/EnrichmentJobs.tsx) refreshes its active,
recent, and detail queries through SSE on the `jobs` topic. The detail cache key
uses `["enrichment-jobs", "detail", String(jobID), offset]`. The server sends
the string-ID prefix so progress and status events refresh the visible book page.
Paging selects the job explicitly so it stays visible after it finishes.

[Library](../../web/src/pages/Library.tsx) also subscribes to the `jobs` topic.
Its active-job query polls every two seconds while the job is running as a
fallback. That interval stops when the job leaves the running state.

## CHANGELOG / Migration Notes

Adding the subsystem ships:

- [`023_enrichment_jobs.sql`](../../internal/db/migrations/023_enrichment_jobs.sql)
  — base tables & indexes.
- [`024_enrichment_jobs_unique_active.sql`](../../internal/db/migrations/024_enrichment_jobs_unique_active.sql)
  — partial UNIQUE active-job guard.

Bumping `expectedMigrationCount` in
[`internal/db/migrate_test.go`](../../internal/db/migrate_test.go) is
mandatory whenever a new migration lands under
`internal/db/migrations/`.

## Common Mistakes

| Mistake                                                              | Fix                                                                                                                                 |
| -------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| Adding a repo I/O call before `s.repo.GetActiveJob` in `Enqueue`     | The contract test enforces `GetActiveJob` as the FIRST `s.{repo,booksRepo}.*` call. Move the new call after the guard.              |
| Forgetting to bump `expectedMigrationCount` after adding a migration | Add the filename to the `expectedMigrations` slice and increment the constant.                                                      |
| Using the worker ctx for an audit write that must survive Stop       | Apply the audit timeout to `context.WithoutCancel(ctx)` to retain activity values.                                                  |
| Using a numeric job ID in the Job Detail query key                   | Use a string ID to match the prefix published by the server.                                                                        |
| Rate-limiting `/preview` to "match" Enqueue's cooldown               | Preview is read-only and must stay unlimited so it never collides with the operator's submit click. Debounce on the client instead. |

## Related Skills

- [go-sqlite-operations](./go-sqlite-operations.md) — partial unique
  indexes, ErrDuplicate translation, transaction patterns.
- [comprehensive-testing](./comprehensive-testing.md) — concurrent race
  tests, AST contract tests, terminal-state polling assertions.
- [metadata-enrichment-ux](./metadata-enrichment-ux.md) — companion
  surface for per-book provider-source picking. Bulk enrichment uses
  the merged result from compatible candidates for auto-apply. When ISBN
  lookup returns only unverified candidates, the job records a skip and keeps
  the existing catalog fields and source records. The per-book picker still
  offers the results for manual review. Bulk apply uses defaults because
  a per-field picker UI cannot scale to hundreds of books at once;
  operators who need per-field control should run individual
  enrichments after the bulk pass.

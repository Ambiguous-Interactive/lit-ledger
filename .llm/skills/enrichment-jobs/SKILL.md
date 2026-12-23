---
name: "enrichment-jobs"
description: "Persistent bulk metadata enrichment with single-active-job invariant, restart-safe orphan repair, and auto-apply of merged metadata to books rows"
metadata:
  trigger: "enrichment_jobs, enrichment_job_books, EnrichmentJobService, EnrichBookAndApply, ApplyMergedToBook, ErrJobInProgress, GetActiveJob, RepairOrphans, EnrichmentFilter, EnrichmentJobsHandler, EnrichmentFilterDialog, JobProgress, /api/enrichment/jobs, single-active-job, auto-apply"
  category: "feature"
---

# Skill: Bulk Metadata Enrichment Jobs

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
[`internal/services/enrichment_job_single_active_contract_test.go`](../../../internal/services/enrichment_job_single_active_contract_test.go)
AST-walks `Enqueue` and asserts the FIRST `s.{repo,booksRepo}.*` call
is `s.repo.GetActiveJob`.

## Cross-DB Race Guard

Migration
[`024_enrichment_jobs_unique_active.sql`](../../../internal/db/migrations/024_enrichment_jobs_unique_active.sql)
adds a partial UNIQUE index `idx_enrichment_jobs_one_active` over a
constant expression so AT MOST ONE row with `status IN ('queued',
'running')` can exist regardless of how many goroutines race
CreateJob. The index closes the GetActiveJob (reader pool) → CreateJob
(writer pool) race the in-process guard cannot. The repository surfaces
the violation as `db.ErrDuplicate`; the service maps it to
`ErrJobInProgress` with the existing job's id (same shape as the
in-process path).

## Common Mistakes

| Mistake                                                              | Fix                                                                                                                                 |
| -------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| Adding a repo I/O call before `s.repo.GetActiveJob` in `Enqueue`     | The contract test enforces `GetActiveJob` as the FIRST `s.{repo,booksRepo}.*` call. Move the new call after the guard.              |
| Forgetting to bump `expectedMigrationCount` after adding a migration | Add the filename to the `expectedMigrations` slice and increment the constant.                                                      |
| Using the worker ctx for an audit write that must survive Stop       | Apply the audit timeout to `context.WithoutCancel(ctx)` to retain activity values.                                                  |
| Using a numeric job ID in the Job Detail query key                   | Use a string ID to match the prefix published by the server.                                                                        |
| Rate-limiting `/preview` to "match" Enqueue's cooldown               | Preview is read-only and must stay unlimited so it never collides with the operator's submit click. Debounce on the client instead. |

## Children

| Child                                                          | Covers                                                                                         |
| -------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| [enrichment-jobs-worker](../enrichment-jobs-worker/SKILL.md)   | Restart-safe orphan recovery, worker concurrency, cancellation & stop audit semantics          |
| [enrichment-jobs-filters](../enrichment-jobs-filters/SKILL.md) | Enqueue-time filter resolution and the four-site recipe for adding a filter field              |
| [enrichment-jobs-apply](../enrichment-jobs-apply/SKILL.md)     | Bulk apply two-mode policy: confidence floor, blank-wins vs confident-overwrite, cover routing |
| [enrichment-jobs-api-ui](../enrichment-jobs-api-ui/SKILL.md)   | API surface, rate limiting & frontend debounce, realtime refresh, migration notes              |

---

## Related Skills

- [go-sqlite-operations](../go-sqlite-operations/SKILL.md) — partial unique
  indexes, ErrDuplicate translation, transaction patterns.
- [comprehensive-testing](../comprehensive-testing/SKILL.md) — concurrent race
  tests, AST contract tests, terminal-state polling assertions.
- [metadata-enrichment-ux](../metadata-enrichment-ux/SKILL.md) — companion
  surface for per-book provider-source picking. Bulk enrichment uses
  the merged result from compatible candidates for auto-apply. When ISBN
  lookup returns only unverified candidates, the job records a skip and keeps
  the existing catalog fields and source records. The per-book picker still
  offers the results for manual review. Bulk apply uses defaults because
  a per-field picker UI cannot scale to hundreds of books at once;
  operators who need per-field control should run individual
  enrichments after the bulk pass.

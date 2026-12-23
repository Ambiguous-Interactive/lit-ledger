---
name: "enrichment-jobs-worker"
description: "Bulk enrichment worker semantics: Start-time RepairOrphans with outcome-preserving restart recovery (outcome unknown vs not started), buffered notify + 30s poll with workerLimit semaphore and per-book panic recovery, cancellation observed between books, and audit-write/outcome rules via context.WithoutCancel plus post-wait bulk skip. Use when touching enrichment_job_service.go worker loops, stop/cancel paths, or orphan repair."
metadata:
  trigger: "RepairOrphans, orphan recovery, worker concurrency, workerLimit, defer recover, cancellation between books, WithoutCancel, audit semantics, Stop mid job, MarkRemainingSkipped"
  category: "feature"
---

# Skill: Enrichment Jobs — Worker Lifecycle

Child of [enrichment-jobs](../enrichment-jobs/SKILL.md); the single-active-job
invariant and race guard live in the parent.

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

## Worker Concurrency

Buffered notify channel + 30s poll backstop. Per-job fan-out uses a
size-`workerLimit` semaphore (default 4); each per-book goroutine has
`defer recover()` per CLAUDE.md rule 11 — a panicking book records
`failed` with the panic message, the job continues.

Cancellation is observed BETWEEN books (see
`defaultCancellationCheckInterval`), not inside the per-book provider
call. Post-loop bulk skip handles audit cleanup — see "Cancellation &
Stop Audit Semantics" below.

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
[`internal/services/enrichment_job_service_test.go`](../../../internal/services/enrichment_job_service_test.go)
and `TestEnrichmentJobsRepository_MarkRemainingSkipped` /
`TestEnrichmentJobsRepository_RepairOrphansPreservesUnknownOutcomes` in
[`internal/db/enrichment_jobs_test.go`](../../../internal/db/enrichment_jobs_test.go).

## Related Skills

- [enrichment-jobs](../enrichment-jobs/SKILL.md) — parent skill: single-active-job
  invariant, race guard, common mistakes.
- [enrichment-jobs-apply](../enrichment-jobs-apply/SKILL.md) — the per-book
  apply step this worker invokes.
- [go-concurrency](../go-concurrency/SKILL.md) — goroutine lifecycle and
  cancellation patterns.

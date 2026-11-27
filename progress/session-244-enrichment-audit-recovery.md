# Session 244 · Bulk enrichment audit recovery

[PR #238](https://github.com/Ambiguous-Interactive/lit-ledger/pull/238)
had merged as `37dbb26` when this session began.
[CI Success passed on that main commit](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45923100810/job/140259767114).
The work started from the same commit in a separate worktree.

Dependabot PRs [#203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)
and [#236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) were
open with failed CI. Root, web, and mobile still declare TypeScript 6.0.3
for their tooling. Web uses React and React DOM 19.3.1, and mobile pins
19.3.0. Neither dependency proposal was incorporated.

## Bulk enrichment audit recovery

[Issue #239](https://github.com/Ambiguous-Interactive/lit-ledger/issues/239)
covers a per-book audit write that fails after enrichment has already
determined the book's outcome. Before the fix, a fault injected at that
write left the row pending and the normal job reported Completed.
Cancellation could label the same row Skipped without its review reason.

```bash
go test -tags fts5 ./internal/services -run '^TestEnrichmentJobService_AuditWriteRecovery$' -count=1
go test -tags fts5 ./internal/db -run '^TestEnrichmentJobsRepositoryContract$' -count=1
```

The worker retries the existing pending-only transaction within a fixed
audit write budget. In the transient-error scenario, the skipped row
keeps its edition review reason. In the simulated lost commit response,
the failure reason survives API cancellation and the parent counters
advance once. Both scenarios call enrichment once.

With persistent per-book write failures, the job ends Failed or keeps
its Cancelled status. Its error directs the operator to inspect pending
books for applied metadata before retrying. With the first terminal write
also failing, the next finalization attempt succeeds without rerunning
enrichment. SQLite and PostgreSQL 19 both preserve the recorded outcomes,
parent counters, and original cancellation timestamp across retries.

An outage that lasts through shutdown can prevent the diagnostic from
reaching the database. The audit write deadline bounds shutdown work.
The activity logs carry the job and book IDs for unconfirmed writes.
[Issue #240](https://github.com/Ambiguous-Interactive/lit-ledger/issues/240)
tracks preserving uncertain outcomes during startup repair.

An independent review identified a race between the final status write
and API cancellation. The update now checks the prior state, and the
worker publishes the cancellation if it won the race. A fault in the
cancellation sweep also leaves a diagnostic when the database accepts
it. A separate regression verifies that the worker still publishes
the persisted cancellation when recording that diagnostic fails. When a
completion or diagnostic write commits and its response is lost, the
worker confirms the persisted result and sends the terminal event.
Worker shutdown sweeps pending rows before marking the job cancelled.
If both the sweep and diagnostic writes fail, the running job remains
eligible for startup repair.

Chromium rendered the two observed persistent-write outcomes in the
Enrichment Jobs detail panel using the same frontend build, job fixture,
light theme, and 1,280 × 900 viewport.
[Before](https://github.com/Ambiguous-Interactive/lit-ledger/blob/1c17722bbca6a07dc4564340e1ddddfbfd9d1a26/pr-visual-evidence/enrichment-audit-recovery/before.png)
· [After](https://github.com/Ambiguous-Interactive/lit-ledger/blob/1c17722bbca6a07dc4564340e1ddddfbfd9d1a26/pr-visual-evidence/enrichment-audit-recovery/after.png)

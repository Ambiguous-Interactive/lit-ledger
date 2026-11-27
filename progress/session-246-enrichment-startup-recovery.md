# Session 246 · Enrichment startup recovery

The bulk enrichment service could leave queued jobs idle after a database
error during startup. Work started from `b14ced0` after GitHub confirmed
the main branch's required check passed.
[Issue #242](https://github.com/Ambiguous-Interactive/lit-ledger/issues/242) ·
[Main CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45942201227/job/140320280051)

The two open dependency PRs propose replacing the TypeScript 6.0.3
tooling dependency with TypeScript 7.0.2, which the web and mobile
manifests already use separately through `@typescript/native`. The
root proposal also changes React and React DOM, which web specifies at
19.3.1 and mobile pins at 19.3.0. Both proposals failed their required
check. [PR #203 CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108/job/138164782500) ·
[PR #236 CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206/job/138926110876)

## Observed behavior

The regression injected a repair error at startup, queued a book, and
restored database access. Before the fix, the book stayed queued and
shutdown timed out. With the fix, repair retries while the queue waits,
then the worker completes the job with one enrichment call. Shutdown
cancels repair during the initial attempt or a retry. After an initial
shutdown call times out, later calls wait for the same cleanup within
their own deadlines.

Delayed repair now refreshes open Enrichment Jobs and Activity pages.
The invalidation also fires when an earlier repair committed before
reporting an error. It carries query keys without book or job data.

The orphan recovery SQL remains idempotent because it updates running
jobs only. Repository and service contracts on SQLite and PostgreSQL 19
confirm that outcomes with unrecorded audit writes stay available for
inspection and the catalog write runs once.

## Verification

```bash
go test -race -tags fts5 ./internal/services -run '^TestEnrichmentJobService_(RecoversAfterStartupRepairError|StopDuringStartupRepairRetry|StopDuringInitialRepair|StartupRepairRecoveryInvalidatesJobs|RepeatedStopWaitsForRepairCleanup)$' -count=100
go test -race -tags fts5 ./internal/db ./internal/services -run '^Test(EnrichmentJobsRepositoryContract|EnrichmentRestartAfterUnrecordedApplyServiceDBContract)$' -count=1 -v
```

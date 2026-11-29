# Session 268 · Calibre concurrency test deadline

The Windows backend shard on main at `113a665` failed before the first
sync reached the Calibre reader in the SQLite case with two existing
catalog candidates. The rerun passed on the same revision.
[Issue #283](https://github.com/Ambiguous-Interactive/lit-ledger/issues/283) ·
[Windows failure](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46311196309/job/141497734484) ·
[Main CI Success on retry](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46311196309/job/141501402277)

A temporary 16-second delay after fixture setup reproduced the same failure
locally. With the delay in place, the original case failed in 16.18 seconds
and the updated case passed in 16.82 seconds. Fixture creation now uses
the Go test timeout and the synchronization assertions start with a fresh
15-second deadline. The test still checks the 500 ms cancellation window,
two prior candidates, distinct mappings, and stable retries.

Controlled channel inputs exercise the reader pause, an early sync error,
an early successful exit, and a reader timeout. An early error now reports
the sync stage and retains the underlying error.

```bash
go test -race -tags fts5 ./internal/services \
  -run '^(TestCalibreConcurrentFirstImportServiceDBContract|TestAwaitCalibreSyncPause)$' \
  -shuffle=on -count=3
```

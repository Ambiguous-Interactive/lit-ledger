# Session 257 · Calibre registration changes during sync

[Issue #263](https://github.com/Ambiguous-Interactive/lit-ledger/issues/263)
reported that a sync reading the old Calibre root could write after a
registration edit or removal. The GitHub app confirmed that
[PR #262](https://github.com/Ambiguous-Interactive/lit-ledger/pull/262)
merged and main pointed at `cc6b1e9b7538a10af57b65a1be7aae35d177dc4e`.
Its PR required check passed.
[PR #262 CI Success](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46118910944/job/140900021490)

The local origin uses SSH and could not fetch. The worktree started from
`685261f`, whose changes over `cc9957c` matched the squash commit's changed
files. GitHub listed the same 17 paths. Sixteen patches matched directly
and the GitHub blob hash confirmed the remaining Go file. The GitHub app
omits push-triggered runs in its commit workflow query. Verification of
CI on the latest main commit is pending.

The open root and web TypeScript dependency PRs both had failed CI. Root
and web pin TypeScript 6.0.3 for tooling, while web and mobile also carry
the native TypeScript 7 alias for builds. No dependency proposals were
included.
[Root dependency CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45309986108) ·
[Web dependency CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/45530448206)

## Regression

A Calibre reader pauses after listing the old root. While it is paused,
the administrator changes the path or removes the registration and adds
another. The initial SQLite run wrote an old catalog book and mapping in
both cases. The stale mapping blocked the next sync. In the second
case SQLite assigned the new registration the old numeric ID.

```bash
go test -tags fts5 ./internal/services \
  -run '^TestCalibreSyncRejectsPublicationAfterRegistrationChanges$' -count=1
```

With publication ordered against edits, the old sync stops before writing
the observation. The replacement sync imports its own title into the
registered owner library and serves its EPUB from the new root. SQLite's
row ID allocation explains why a deleted sync cannot safely write back
using its old ID.
[SQLite row ID allocation](https://sqlite.org/autoinc.html)

The existing Calibre API, service, and repository checks passed after
the initial fix. The Calibre repository contract also passed against
SQLite and disposable PostgreSQL 19.

The expanded service contract passed under the race detector against both
SQLite and PostgreSQL. It pauses the old reader during the initial listing,
during an import, and immediately before the final presence snapshot.
The replacement can finish before a removed reader resumes. SQLite reused
the registration and sync-log IDs, and the new run's completed log and
EPUB remained available. Existing curator metadata stayed intact. A
scheduled run whose registration was removed skipped writeback to the old
schedule. An async run still emitted its terminal event when a test fault
prevented the last-sync timestamp from being saved. An edit with the
owner omitted keeps the stored owner. An invalidated snapshot containing
a surviving book leaves only its previous presence row.

Set `LIT_LEDGER_TEST_POSTGRES_DSN` to a disposable test database to
exercise the PostgreSQL cases. The bounded retrospective and cold
handoff found no remaining issue-scope findings after these checks.

```bash
go test -race -tags fts5 ./internal/services \
  -run 'TestCalibreRegistration.*ServiceDBContract|TestCalibreAsyncSyncPublishesCompletion|TestSchedulerDiscardsResultsFromRemovedCalibreRegistration|TestSchedulerRecordsTickAfterCalibrePathChange' \
  -count=1
```

## Follow-up

A temporary SQLite scheduler test returned a successful runner result just
after removing and recreating its registration and schedule. SQLite reused
both IDs, and the scheduler recorded the old result on the replacement
schedule. That write occurs after Calibre sync has returned. The remaining
scheduler lifecycle work also includes retiring timers that belong to
deleted registrations.
[Scheduler follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/264)

## Hosted review

The scheduler test first recorded zero results after repointing an active
registration. The revised scheduler records one failed tick for that
retained schedule and suppresses writeback for a removed registration.
The async regression now verifies the completed status and the sync-log ID
in the event as well as the persisted log.
[Hosted review](https://github.com/Ambiguous-Interactive/lit-ledger/pull/265)

One unchanged LibraryThing test returned a shared HTTP transport error
in the first full race run for this branch. That package passed ten
isolated and fifty shuffled iterations at the same revision.
[LibraryThing test follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/266)

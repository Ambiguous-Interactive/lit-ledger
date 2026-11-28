# Session 258 — Calibre schedule identity

[Issue #264](https://github.com/Ambiguous-Interactive/lit-ledger/issues/264) describes a scheduled sync whose result arrived after its Calibre registration and schedule were removed and recreated. SQLite can reuse the highest deleted row ID. The regression recreated both IDs and used the exact same creation timestamp to verify that timestamps cannot identify the original schedule. [SQLite row ID allocation](https://www.sqlite.org/autoinc.html)

## Before and after

Run this focused regression against SQLite:

```sh
go test -tags fts5 ./internal/services -run '^TestSchedulerTickRejectsReusedCalibreSchedule$' -count=1
```

Before the fix, a stale timer started one sync for the replacement. An old runner that returned success after replacement set the replacement's run time and status to success and emitted a schedules status event with the reused IDs. After the fix, the stale timer starts no sync, the replacement has empty tick fields, and the old result emits no event.

Scheduled jobs now capture a generation assigned when the schedule is created. Schedule edits preserve it. The repository checks the generation in the same statement that writes tick fields. That statement also clamps the observed run time against the row's creation time. Installed schedules obtain a legacy generation from the additive migration, and a newly created schedule obtains a fresh generation even if SQLite reuses both IDs. [PostgreSQL UPDATE](https://www.postgresql.org/docs/current/sql-update.html)

```sh
go test -tags fts5 ./internal/api -run '^TestCalibreRegistrationRemovalRetiresScheduleTimers$' -count=1
go test -tags fts5 ./internal/db -run '^TestCalibreRepositoryContract$' -count=1 -v
```

The API check deletes a registration with sync and backup timers while keeping an unrelated timer. The repository contract passed on SQLite and on the isolated PostgreSQL test database with `LIT_LEDGER_TEST_POSTGRES_DSN` configured. It checks that an edit preserves the generation, a replacement receives a fresh generation, a mismatched generation leaves the tick fields empty, and valid ticks still persist.

The lifecycle review also paused the tick after the SQL update committed and before it published the status event. In the first implementation, all three deletion paths could publish deletion first. A failed schedule listing also left the old timer registered. The revised scheduler publishes the committed status before it lets deletion proceed, retires affected timers without another database read, and installs a fresh timer if a reload finds a replacement with identical settings.

```sh
go test -tags fts5 ./internal/services \
  -run 'TestSchedulerOrdersTickStatusBeforeDeletion|TestCalibreRegistrationRetiresTimersWithoutReload|TestSchedulerReloadReplacesTimerWithIdenticalCadence' -count=1
```

Hosted review found that schedule deletion could finish after the eligibility read and before a backup booked its run. The regression paused that read and observed the deletion event before the backup creation event. The revised admission orders the schedule check, initial run record, and start event with deletion for both sync and backup. A subsequent tick from the deleted schedule produces no event. A separate probe saw disable commit with no running sync log while admission was paused. With the same ordering on schedule edits, disable commits after the running log exists and can finish while the scan remains paused. The disabled schedule starts no further runs. A callback for a disabled backup with invalid configuration used to record a failure. Backup preflight errors now pass through the same eligibility check, so a disabled callback leaves the status empty while an enabled one still records its configuration failure. A failed eligibility read also used to publish a detached failure. The regression verifies that no run is recorded when the check fails and that the same deadline error is still recorded when an eligible runner returns it.

```sh
go test -tags fts5 ./internal/services -run '^(TestSchedulerOrdersRunnerAdmissionBefore(Deletion|Disable)|TestSchedulerSkipsDisabledBackupWithInvalidConfig|TestSchedulerWritesOnlyAfterEligibilityCheckSucceeds)$' -count=5
```

[Hosted review finding](https://github.com/Ambiguous-Interactive/lit-ledger/pull/267#discussion_r4728706037)

Main started green at `aa7e020`. Both open dependency PRs proposed promoting the remaining TypeScript 6 compiler dependency to TypeScript 7. The current manifests also carry TypeScript 7 via the `@typescript/native` alias. Both PR revisions had a failed `CI Success`. [Main CI](https://github.com/Ambiguous-Interactive/lit-ledger/actions/runs/46178403221) · [PR #236](https://github.com/Ambiguous-Interactive/lit-ledger/pull/236) · [PR #203](https://github.com/Ambiguous-Interactive/lit-ledger/pull/203)

The first hosted coverage run hit HTTP 409 during the reviewed EPUB journey. The stage endpoint asked the test to retry. The same shuffle seed with atomic API coverage on the base commit passed locally, and the isolated journey passed 35 iterations. The follow-up tracks the busy lock response and a focused reproduction. [EPUB test follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/268)

A separate probe reproduced an update-only Calibre schedule PUT recreating a deleted row. It paused the handler sequence after lookup, deleted the schedule, then resumed the upsert. This belongs to the API update precondition. [Schedule PUT follow-up](https://github.com/Ambiguous-Interactive/lit-ledger/issues/269)

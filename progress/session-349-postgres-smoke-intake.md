# Session 349 · Extend the Postgres smoke to EPUB intake and serialize concurrent migrate

Focus item **S3b** (#368), landed in PR #425 (merge commit 66e5f54a). The
item's gate: TestServerSmoke covers upload → publish → KOSync progress on
Postgres with zero failing paths, concurrent migrate is serialized, and the
SQLite suite stays green.

## Outcome

`TestServerSmoke` now drives the private EPUB intake end to end on SQLite
and Postgres through the real routes and workers: reserve, stage a built
EPUB, wait for the scan (a stub clamd answers INSTREAM with a clean verdict,
so the real scan worker runs) and validation workers, review the edition
choice, publish the copy onto the family book, and then the invited member
authorizes, saves, and reads back a KOReader position for the published
document. The Postgres subtest also starts two `migrate` children against
one fresh database at once and requires exactly `[0, 43]` — one full apply
and one no-op.

`ApplyMigrationsWithDialect` serializes concurrent migration processes on
Postgres with a session-scoped advisory lock (FNV-1a 64 of
`lit-ledger/schema-migrations`, signed) before any schema statement, and
every migration statement runs on that pinned connection.

## Baseline and measurements

- Advisory lock, baseline with the lock disabled:
  `--- FAIL: TestPostgresMigrationsWaitForTheMigrationAdvisoryLock ...
  ApplyMigrationsWithDialect finished while the migration advisory lock was
  held, want it to block behind the holder (err=<nil>)`. With the lock:
  PASS at 2.02s (local Postgres 15).
- Postgres smoke after the change:
  `concurrent migrate runs serialized: applied [0 43], want [0 43]`,
  `swept 124 GET routes`, `--- PASS: TestServerSmoke/postgres`.
  SQLite smoke passes with the same intake stage.
- CI-mirrored Postgres contract set (52 tests, local): ok in 52s.
- Review fixes each carry a demonstration: the unbounded unlock, the partial
  apply assertion, the idle-session release, the single-connection deadlock
  (`context deadline exceeded` before, 2s pass after), and the parallel
  false-pass (spurious 3.00s pass vs correct 0.01s failure, lock disabled).

## Review findings fixed after the first CI run

1. `TestForbiddenLogPackageCallsContract` failed the first push: the unlock
   logged through package-level slog. The unlock now discards the error
   silently (session teardown releases the lock anyway).
2. bot-auto-commit: the unlock could block indefinitely — now bounded at
   10s under `context.WithTimeout(context.WithoutCancel(ctx), ...)`.
3. bot-auto-commit: the smoke accepted a partial apply — a clean single run
   now measures the expected count first and the concurrent pair must land
   exactly `[0, expected]`.
4. CodeRabbit: an operator-set `idle_session_timeout` could end the idle
   lock session mid-apply and silently release the lock — the lock session
   now runs `SET idle_session_timeout = 0` (Postgres <14 has no such
   timeout, so the discarded error is the fallback). Demonstrated against a
   500 ms server-level timeout: the held lock died at 0.51s without the
   exemption; with it the holder survives the full 2s window.
5. bot-auto-commit: a one-connection writer pool deadlocked behind the
   reserved lock connection — every migration statement now runs on the
   pinned connection through a `migrationExecutor` interface.
6. bot-auto-commit: the parallel lock test could pass spuriously behind a
   sibling holding `migrationMu` — it now runs serially, which Go schedules
   before the parallel tests resume.

All six threads are resolved; CodeRabbit's stale CHANGES_REQUESTED from
head 46e5d16d was dismissed with the recorded rationale tied to head
3c3da168 (all findings fixed, CI Success green on run 49439576663).

## Post-merge checks

- `gh pr view 425 --json state,mergedAt`: MERGED at 2026-12-15T01:42:21Z.
- `git status -sb` on main after `pull --ff-only`: `## main...origin/main`.
- CI on the merge commit 66e5f54a: run in progress at note time; Ruleset
  Drift already passed. Verified before merge on the PR head: every check
  passed including `CI Success` (run 49439576663) and `Postgres Migration-Up
  And Repository Contracts` (3m55s).

## Remaining gap outside this gate

Calibre/source-config sync and the loans flow are still outside the smoke.
Recorded on #368 before closing; a future item can extend `TestServerSmoke`
or the contract suites to them.

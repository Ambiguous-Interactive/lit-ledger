# Session 048 — EnrichmentJobsRepository Postgres Contract Slice

> Phase 3 (Database Portability). Adds the 25th dual-DB repository contract
> slice — `EnrichmentJobsRepository` — plus the missing Postgres branch of
> `IsUniqueConstraintErr` that the slice's single-active-job duplicate
> detection depends on.

## Summary

`EnrichmentJobsRepository` is now portable across SQLite and Postgres. Every
SQL statement (parent + child INSERTs, the prepared bulk child INSERT inside
`CreateJob`, all UPDATEs in `MarkRunning` / `MarkBookProcessed` /
`MarkJobCompleted` / `CancelJob` / `RepairOrphans` / `MarkRemainingSkipped`,
all SELECTs in `GetActiveJob` / `GetJob` / `ListJobs` / `ListJobBooks` /
`ListPendingBookIDs` / `statusOf`) is routed through the dialect placeholder
rewriter, and `CreateJob`'s parent INSERT uses portable
`INSERT ... RETURNING id` instead of `LastInsertId()` (which `lib/pq` does
not support).

In flight, `IsUniqueConstraintErr` was extended to recognize the Postgres
SQLSTATE `23505` (unique_violation) — the helper previously only matched
SQLite's extended code `SQLITE_CONSTRAINT_UNIQUE` (2067), which silently
broke the `idx_enrichment_jobs_one_active` partial-unique-index ErrDuplicate
contract on Postgres. The substring fallback is now gated on the absence of
a typed driver error, so a hostile non-23505 `*pgconn.PgError` whose
`Message` embeds the unique-violation phrase cannot bypass the narrow typed
classifier.

## Files changed

| File                                           | Change                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ---------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `internal/db/enrichment_jobs.go`               | Every SQL statement routed through `Dialect().RewritePlaceholders(...)`; the prepared child INSERT inside `CreateJob` rewrites BEFORE `tx.PrepareContext`; parent INSERT switched from `LastInsertId()` to `INSERT ... RETURNING id` + `QueryRowContext(...).Scan(&jobID)`. All docstrings, error wrapping, validation, and transaction semantics preserved verbatim.                                                                                                                                                |
| `internal/db/errors.go`                        | `IsUniqueConstraintErr` extended to recognize Postgres `pgconn.PgError` SQLSTATE `23505`. Substring fallback is now reached only when neither the SQLite nor Postgres typed branches fire — a typed-driver-error path is authoritative. New constant `postgresUniqueViolationSQLState`. New import `github.com/jackc/pgx/v5/pgconn` (typed-error subpackage, not a driver registration — the existing `TestPgxDriverRegistrationCentralized` contract still passes because it pins only `pgx/v5/stdlib`).            |
| `internal/db/errors_test.go`                   | NEW. `TestIsUniqueConstraintErrPostgresTyped` table-driven coverage across 12 cases: nil, wrapped 23505 (via `errors.As`), three sibling 23-class errors (23503 FK, 23514 CHECK, 23502 NOT NULL) that must NOT classify as unique, an adversarial worst case (typed 23503 whose `Message` embeds the unique-violation phrase — the typed-error-gated fallback prevents misclassification), the Postgres English substring fallback for un-typed drivers, two SQLite English fallback shapes, and two negative cases. |
| `internal/db/enrichment_jobs_contract_test.go` | NEW. `TestEnrichmentJobsRepositoryContract` runs via `runRepositoryContract(t, "enrichment_jobs", ...)` against SQLite locally and the CI-provisioned Postgres service when `LIT_LEDGER_TEST_POSTGRES_DSN` is set.                                                                                                                                                                                                                                                                                                   |
| `PLAN.md`                                      | Twenty-fifth slice entry added; `EnrichmentJobsRepository` moved from the "still SQLite-shaped" list to the "converted slices" list.                                                                                                                                                                                                                                                                                                                                                                                 |

## Behavioral pins added in the contract test

The contract is the third in the harness to exercise a prepared-statement
bulk write (after metadata's `ReplaceSourcesByBookID` and mega backup's
`CreateManifestEntries`). It pins, across both dialects:

- **Missing-row error contract**: `GetJob(missing)` / `MarkRunning(missing)`
  / `MarkJobCompleted(missing, terminal)` / `CancelJob(missing)` all return
  `ErrNotFound`; `GetActiveJob(empty)` returns `(nil, nil)`;
  `MarkJobCompleted(missing, non-terminal)` returns the terminal-rejection
  error (pinning that the terminal gate fires BEFORE the `statusOf` lookup).

- **`CreateJob` validation**: nil job, nil/empty `bookIDs`, `bookIDs`
  containing 0 or negative ids are all rejected before any DB call. A
  follow-up `ListJobs` baseline-delta assertion proves the validation
  aborted BEFORE any partial row leaked.

- **`CreateJob` happy path**: caller-supplied `Status='running'` forced to
  `queued`; counters all zeroed; caller-supplied `CreatedAt` preserved when
  non-zero (pinned to `1_500_000_000_000` ms = 2017-07-14); default-clock
  branch populates `CreatedAt` within 1s of wall clock; `StartedAt` /
  `FinishedAt` / `LastError` forced to nil even when caller pre-set them.

- **Paired raw on-disk NULL probes** shaped as
  `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM enrichment_jobs WHERE id = ?`
  (and the per-child-row equivalent against `enrichment_job_books`) on all
  five nullable parent columns (`started_at`, `finished_at`, `last_error`,
  `confidence_floor`, `merge_strategy`) and both nullable child columns
  (`error`, `processed_at`). The CASE shape returns a portable integer on
  both dialects (SQLite native integer, Postgres boolean → int via CASE)
  so the probe scans cleanly. The Go read path normalizes NULL through
  `sql.NullX` into zero values, so only the raw probe catches a regression
  that wrote `0`/`""` instead of NULL.

- **Nullable round-trip branches**: nil `ConfidenceFloor` + nil
  `MergeStrategy` write SQL NULL on disk; empty-string `MergeStrategy`
  (`&""`) writes SQL NULL on disk per the `*MergeStrategy != ""` guard
  AND round-trips back through `GetJob` as `MergeStrategy == nil` (not
  `&""`). A separate `ConfidenceFloor=0.0` case pins that a `*float64(0)`
  encodes as a non-NULL row and round-trips as `*ConfidenceFloor == 0.0` —
  a regression that switched `CreateJob`'s branch from `!= nil` to `> 0`
  would silently flip 0.0 to NULL and round-trip as `nil`, which only the
  explicit zero case catches.

- **Child-row atomicity**: `CreateJob` with N `bookIDs` produces exactly N
  `enrichment_job_books` rows at `status='pending'` with NULL `error` and
  NULL `processed_at` on disk.

- **Full state-transition matrix** through `MarkRunning` / `MarkJobCompleted`
  / `CancelJob`:
  - `queued → running` stamps `started_at` within 1s of wall clock (raw
    probe + GetJob).
  - `queued → completed via MarkJobCompleted` rejected (must go through
    running first).
  - `queued → failed direct via MarkJobCompleted` AND `queued → cancelled
direct via CancelJob` are both allowed by `legalTransition` — the
    direct-to-terminal paths assert `started_at IS NULL` on disk to pin
    that direct transitions do NOT stamp `started_at`.
  - `running → failed` with non-nil `lastErr` populates `last_error` NOT
    NULL.
  - `running → failed` with empty-string `&""` AND with nil `lastErr` both
    leave `last_error` NULL on disk (pinning the `errVal.Valid = false`
    branch in `MarkJobCompleted` for both pointer shapes).
  - `running → completed` with non-nil `lastErr` confirms the documented
    contract that a completed job CAN carry a wrap-up `last_error` (raw
    NOT NULL probe + GetJob round-trip).
  - `running → cancelled` via `CancelJob`.
  - `completed → running` rejected; `failed → cancelled` rejected;
    `completed → failed` (terminal → terminal) rejected; same-state
    rejected.
  - `MarkRunning` race-loss exercised via `forceEnrichmentJobStatus` raw
    injector that flips a job to `running` out-of-band so `statusOf`
    observes `running` and `legalTransition(running, running)` rejects.

- **`MarkBookProcessed`** validation (invalid status, pending status
  rejected), happy paths for `succeeded` / `failed` / `skipped` with raw
  NULL/NOT-NULL probes on the child `error` column for both the populated
  and empty-string branches, parent counter math (`succeeded` bumps
  `processed_books + succeeded_books`, `failed` bumps `processed_books +
failed_books`, `skipped` bumps ONLY `processed_books` — pinning the
  contract that skipped rows do NOT increment succ/fail), no-op
  short-circuit on missing bookID, no-op short-circuit on missing jobID
  (separately exercised), and no-op short-circuit on already-processed
  row (the `WHERE status='pending'` filter shields the second call).

- **`MarkRemainingSkipped`** single-pending and 3-row bulk paths with
  `processed_at` NOT NULL on disk AND `error` STILL NULL on disk
  (the bulk UPDATE explicitly does not touch `error`), parent
  `processed_books` advanced by the affected count, `succeeded_books` /
  `failed_books` UNCHANGED, idempotent re-run returning 0.

- **`RepairOrphans`** empty-running-set → 0; single `running → failed`
  orphan with all pending children transitioning to `skipped` and parent
  `last_error` set to the documented `'interrupted by process restart'`;
  `queued` and `completed` survivors UNTOUCHED by a sweep with nothing to
  repair; **AND** a child-sweep-scope contract that creates a
  `forceEnrichmentJobStatus`-flipped `failed` job with a far-past
  `finished_at = 1_500_000_000_000` (deliberately distinct from any
  plausible sweep wall-clock timestamp) and one pending child, then runs
  `RepairOrphans` with a fresh `running` orphan in the same DB. The scope
  filter `WHERE status='failed' AND finished_at=?` MUST exclude the
  pre-existing failed job's child — a regression that broadened the scope
  to `WHERE status='failed'` alone would sweep the legitimate prior-failure
  job's children into `skipped`, and this case pins the scope.

- **`GetActiveJob`** lifecycle covering queued → running → terminal with
  correct row surfacing at each stage and `(nil, nil)` once every contract
  row is terminal.

- **`ListJobs`** baseline-delta total + `ORDER BY created_at DESC, id DESC`
  with `forceEnrichmentJobCreatedAt` deterministic far-future timestamps
  pinning the DESC order race-free, two-page pagination, clamp coverage
  (negative limit → 20, negative offset → 0, oversized limit returns at
  most 1000).

- **`ListJobBooks`** ASC ordering via OUT-OF-SORT `[5003, 5001, 5002]`
  insertion order (so natural sort isn't coincidentally exercised),
  two-page pagination, default-50-limit clamp coverage, missing jobID
  returning empty + total=0.

- **`ListPendingBookIDs`** ASC ordering, post-process disappearance,
  missing jobID empty path.

- **Single-active-job partial unique index** (migration 024): a second
  `CreateJob` while a `queued` or `running` contract job is active returns
  `errors.Is(err, ErrDuplicate) == true` on both dialects (depends on the
  newly-added Postgres branch in `IsUniqueConstraintErr`). A follow-up
  `ListJobs` baseline-delta assertion proves the failed insert did NOT
  leak a parent row, and a post-terminal `CreateJob` succeeds (the index
  is partial — multiple terminal rows coexist).

- **Decoy isolation**: a non-contract decoy completed job is registered
  with an explicit per-id `t.Cleanup` IMMEDIATELY after `CreateJob`
  success. Its `Filter.TitleContains` is set to a marker that does NOT
  match the cleanup's `filter_json LIKE '%<marker>%'` filter, so the
  LIKE-based safety net cannot reach it. It is transitioned to terminal
  BEFORE any contract row is inserted so it never trips the partial
  unique index.

## Adversarial review

Three rounds of adversarial review reached consensus before merge:

- **Round 1**: 12 issues raised. 7 accepted and applied inline
  (ConfidenceFloor=0.0 round-trip, MergeStrategy=&"" GetJob round-trip,
  queued→failed direct transition, queued→cancelled direct transition,
  running→completed with non-nil last_error, MarkBookProcessed missing
  jobID no-op, RepairOrphans child-sweep-scope contract). 5 issues deferred
  to a future audit (MarkRunning race-loss `affected=0` branch shielding,
  ListJobs page-test fragility, `IsUniqueConstraintErr` substring fallback
  gating, missing `RewritePlaceholders` drift contract, tautological
  `assertEnrichmentJobBookCount`).

- **Round 2**: 2 new issues found in the fixes, both applied:
  - `IsUniqueConstraintErr` substring fallback could classify a wrapped
    non-23505 `*pgconn.PgError` as unique if its `Message` embedded the
    unique-violation phrase. Fixed by gating the substring fallback on
    the absence of a typed driver error (typed result is authoritative).
    A worst-case adversarial test case was added to pin the gating.
  - A misplaced/duplicated comment above `GetJob(defaultJob)` was
    replaced with a contextually-accurate comment.

- **Round 3**: `CONSENSUS: ready to merge.` returned. The 12-case
  error-classifier table covers the full driver matrix; every nullable
  column on `enrichment_jobs` has paired raw on-disk NULL/NOT-NULL probes
  plus a Go-level round-trip assertion; every state transition is
  exercised; the RepairOrphans scope contract pins a real production
  concern; the decoy isolation pattern faithfully replicates the prior
  slices' gold standard.

## Verification

- `go test -count=1 ./...` — all packages green (db: 15.2s).
- `go vet ./...` — clean.
- `go build ./...` — clean.
- `TestEnrichmentJobsRepositoryContract/sqlite` passes locally;
  `TestEnrichmentJobsRepositoryContract/postgres` will run in CI under
  `LIT_LEDGER_TEST_POSTGRES_DSN`.

## What's left in Phase 3

- `BookRepository` (1209 LOC; carries the catalog FTS5 search debt — needs
  a Postgres FTS strategy lined up first).
- `CalibreRepository` (1578 LOC; carries scalar MAX upserts and JSON
  aggregation debt).
- `books_enrichment_filter.go` (185 LOC; COLLATE NOCASE debt).
- Service-layer dual-DB parity coverage (none yet — repository contracts
  remain the harness's focus).

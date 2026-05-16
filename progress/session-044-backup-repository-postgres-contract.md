# Session 044 - Backup Repository Postgres Contract (Slice 21)

## Scope

Closed the Phase 3 Postgres/database portability gap for
`internal/db/backup.go` by adding the twenty-first dual-database
repository contract slice. After this session the `BackupRepository`
file is dual-DB clean — every SQL statement is routed through the
selected dialect, `Create` returns the auto-assigned id via portable
`INSERT ... RETURNING id`, and `TestBackupRepositoryContract` exercises
the full CRUD lifecycle plus nullable on-disk encoding on both SQLite
locally and the CI-provisioned Postgres service.

## Completed

### Source conversion (`internal/db/backup.go`)

- Routed every SQL statement through
  `r.db.Dialect().RewritePlaceholders(...)`: `Create` INSERT, `Update`
  UPDATE, `GetByID` SELECT, `List` count query, `List` page query, and
  `Delete` DELETE. Each routed statement carries the standard
  `#nosec G701` comment matching the style established in
  `internal/db/import_history.go`.
- Replaced `result.LastInsertId()` in `Create` with portable
  `INSERT ... RETURNING id` via `QueryRowContext(...).Scan(&id)` because
  `lib/pq` does not implement `LastInsertId`.
- Preserved the `Status` validation switch ahead of any DB call, the
  `nullUnixTimePtr` / `nullString` wrapping, the `Reader()` read-only
  transaction wrapping in `List` (Begin → defer Rollback → count → page
  → Commit), and the `ErrNotFound` wrapping on `Update` and `Delete`.

### Contract test (`internal/db/backup_contract_test.go`, new)

`TestBackupRepositoryContract` runs through `runRepositoryContract(t,
backupContractSlug, ...)` so SQLite executes locally and Postgres runs
when `LIT_LEDGER_TEST_POSTGRES_DSN` is set. Coverage:

- `GetByID(-1)` returns `ErrNotFound` and nil record.
- `Create(nil)` rejected with non-nil error and the natural id=0 state.
- `Create` with a disallowed `Status` (`"weird"`) rejected with id=0
  AND a follow-up dialect-routed
  `SELECT COUNT(*) FROM backup_history WHERE filename = ?` probe via
  `assertBackupRowCount` that asserts zero rows leaked — pins a
  regression that moved the validation switch below the INSERT.
- Empty-`Status` auto-correction: `Create` with `Status: ""` returns
  `record.Status == BackupStatusRunning` and `GetByID` round-trips
  `"running"`.
- Non-contract decoy row inserted first so pagination and `MIN(started_at)`
  branches are exercised even when no migration seeds this table.
- Three contract rows with strictly-descending `started_at` derived from
  `minBackupStartedAtMillis(database) - 1, -2, -3` so contract rows
  sort AFTER pre-existing rows under `ORDER BY started_at DESC` (making
  `offset = baselineTotal` land on the contract page) and so DESC
  yields `third > second > first` even after the Update bumps
  `second.StartedAt = secondStartedAt + 1` to keep second between
  third and first.
- `minBackupStartedAtMillis` helper scans into `sql.NullInt64` and
  `t.Fatalf`s when `!Valid` so an empty-table call surfaces a clear
  error rather than an opaque scan failure.
- `assertBackupFields` covers every `BackupRecord` field including
  pointer-nilness + millis-equality on `CompletedAt`.
- Paired raw probes `assertBackupColumnIsNull` /
  `assertBackupColumnIsNotNull` shaped as
  `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM backup_history WHERE id = ?`
  so SQLite (integer) and Postgres (boolean → int via CASE) both
  return a portable integer. The Go read path normalizes NULL into
  the empty string via `sql.NullString.String` and into nil-pointer
  for `*UnixTime`, so a regression to `""` or `0` on disk would still
  pass a Go-level field equality check — only the raw probes catch
  it.
- Both NULL branches exercised on `completed_at`, `error_message`,
  AND `notes`:
  - **IS NULL** after the empty-fields `Create`.
  - **IS NOT NULL** after the happy-path `Update` populates all three.
  - **IS NULL** again after a follow-up `Update` clears all three.
- `Update(missing)` returns `ErrNotFound` wrapped via `errors.Is`.
- Two-page pagination with `total == baselineTotal + 3` on both
  pages and the documented DESC ordering across pages (page 1:
  `third, second`; page 2: `first`).
- Clamp coverage:
  - `List(ctx, -1, -1)` asserts `len(clamped) == baselineTotal + 3`
    (negative limit clamps to 20, negative offset to 0; all four rows
    fit comfortably under the clamp).
  - `List(ctx, 5000, 0)` asserts `len(upperPage) == baselineTotal + 3`
    AND `len(upperPage) <= 1000` so the clamp intent is documented
    even if the table grows beyond the test's four rows.
- `Delete` happy path returns nil; re-fetch returns `ErrNotFound`;
  double-delete returns `ErrNotFound` wrapped via `errors.Is`.

### Cleanup discipline

`cleanBackupContractTables` invokes
`assertRepositoryContractPostgresIsolation` FIRST (before destructive
DELETE) and wipes contract rows by `filename LIKE 'contract.backup.%'`,
matching the gold-standard import-history cleanup pattern. The decoy
row uses a `seed.decoy.backup` filename so it does NOT match the
contract prefix and survives cleanup — pinning baseline-relative
pagination isolation.

## Quality bar

- `gofmt -l internal/db/backup.go internal/db/backup_contract_test.go`
  → empty.
- `go vet ./...` → empty.
- `go test ./internal/db/ -run TestBackupRepositoryContract -count=1 -v`
  → SQLite PASS; Postgres SKIP (no DSN locally).
- `go test ./internal/db/ -count=1` → full package suite PASS.
- `go test ./internal/db/ -run TestNoNewSQLiteOnlyRepositorySQL -count=1`
  → PASS (no allowlist edits needed; `backup_history` SQL is
  fully portable).

## Adversarial review

Two adversarial review rounds were run. The round-1 reviewer surfaced
seven findings (1 IMPORTANT, 6 NIT). All were applied:

1. **IMPORTANT** — added `assertBackupColumnIsNotNull` companion probe
   to pin the populated path (a regression that wrote NULL on a
   populated row would otherwise round-trip indistinguishably through
   `sql.NullString.String`).
2. Upper-clamp test captures the returned page and asserts both
   exact-count and `<= 1000` clamp intent.
3. Lower-clamp test asserts the exact returned count rather than just
   `len <= 20`.
4. Disallowed-status `Create` rejection now backed by a DB-level
   row-count probe (via the new `assertBackupRowCount` helper).
5. `assertBackupColumnIsNull` doc comment cross-references the
   `loans_contract_test.go` IS-NULL→bool alternative and explains
   why the CASE-WHEN shape is preferred here.
6. `minBackupStartedAtMillis` now scans `sql.NullInt64` and fails
   explicitly when `!Valid`; the unreachable `math.MinInt64` branch
   was removed along with the `math` import.
7. Contract-row ordering comment reworded to "first.startedAt <
   second.startedAt < third.startedAt, so DESC order yields third,
   second, first."

The round-2 reviewer verified each fix at the exact file:line, ran
the full tool suite, probed independently for placement and helper
robustness, and approved with zero remaining issues. Consensus
reached.

## Files

- Modified: `internal/db/backup.go`
- New: `internal/db/backup_contract_test.go`
- Updated: `PLAN.md` (Phase 3 implementation list, converted-slices
  paragraph, and harness narrative)

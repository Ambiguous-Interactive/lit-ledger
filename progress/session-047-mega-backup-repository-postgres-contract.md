# Session 047 - Mega Backup Repository Postgres Contract (Slice 24)

## Scope

Closed the Phase 3 Postgres/database portability gap for
`internal/db/mega_backup.go` by adding the twenty-fourth dual-database
repository contract slice. After this session the
`MegaBackupRepository` file is dual-DB clean — every SQL statement
(including the `CreateManifestEntries` prepared-statement bulk
insert) is routed through the selected dialect, both `CreateHistory`
and `CreateManifestEntry` use portable `INSERT ... RETURNING id`,
and `TestMegaBackupRepositoryContract` exercises the lifecycle of
both `mega_backup_history` and `mega_backup_manifest` plus the
`ON DELETE CASCADE` relationship from history to manifest plus the
`GetLatestManifest` `status='completed'` adversarial filter on both
SQLite locally and the CI-provisioned Postgres service.

## Completed

### Source conversion (`internal/db/mega_backup.go`)

- Routed every SQL statement through
  `r.db.Dialect().RewritePlaceholders(...)`:
  - `CreateHistory` INSERT (with portable `RETURNING id`).
  - `UpdateHistory` UPDATE.
  - `GetHistory` SELECT.
  - `ListHistory` count SELECT + page SELECT.
  - `DeleteHistory` DELETE.
  - `CreateManifestEntry` INSERT (with portable `RETURNING id`).
  - `CreateManifestEntries` prepared bulk INSERT — the prepared
    statement's SQL string is rewritten BEFORE `tx.PrepareContext`,
    matching the pattern in `metadata.go::ReplaceSourcesByBookID`.
    The existing `if len(entries) == 0 { return nil }` early-return
    is preserved, so the prepared statement is never created on the
    empty path.
  - `GetManifestEntries` SELECT.
  - `GetLatestManifest` SELECT (the inner
    `WHERE status = 'completed' ORDER BY started_at DESC LIMIT 1`
    lookup; the manifest fan-out reuses `GetManifestEntries`).

  Each routed statement carries the standard `#nosec G701` comment.

- Replaced `result.LastInsertId()` in `CreateHistory` and
  `CreateManifestEntry` with portable `INSERT ... RETURNING id` via
  `QueryRowContext(...).Scan(&id)` because `lib/pq` does not
  implement `LastInsertId`.

- `nullUnixTimePtr(record.CompletedAt)` is preserved in both
  `CreateHistory` and `UpdateHistory` (this was already correct
  in the SQLite-only source).

- The NOT NULL DEFAULT '' columns
  (`verification_status` / `verification_details` / `error_message`
  on `mega_backup_history` and `sha256_hash` on
  `mega_backup_manifest`) are bound as plain strings and NOT
  wrapped in `nullString` because they are not nullable on either
  dialect — wrapping them would round-trip `""` into SQL NULL on
  disk and break the NOT NULL constraint.

### Contract test (`internal/db/mega_backup_contract_test.go`, new)

`TestMegaBackupRepositoryContract` runs through
`runRepositoryContract(t, megaBackupContractSlug, ...)` so SQLite
executes locally and Postgres runs when
`LIT_LEDGER_TEST_POSTGRES_DSN` is set.

**Cleanup discipline:** `cleanMegaBackupContractTables` invokes
`assertRepositoryContractPostgresIsolation` FIRST, then deletes
`mega_backup_history` rows matching
`megaBackupContractSourcePathPrefix + "%"` so `ON DELETE CASCADE`
removes dependent `mega_backup_manifest` rows. Called both before
and after the test body via `t.Cleanup`.

**History lifecycle:**

- `GetHistory(-1)` → `ErrNotFound` via `errors.Is`.
- `GetLatestManifest` on an empty DB → `(nil, nil)` per the
  documented `sql.ErrNoRows` → `(nil, nil)` contract.
- `CreateHistory` round-trips `MetadataDBBackedUp=true` AND
  `=false` exercises both branches of the bool→int64 encoding
  via raw int64 probe `assertMegaBackupMetadataDBBackedUpOnDisk`.
- `CreateHistory` with nil `CompletedAt` writes SQL NULL on disk
  per `nullUnixTimePtr(nil) = nil`, pinned by paired raw probes
  `assertMegaBackupCompletedAtIsNull` /
  `assertMegaBackupCompletedAtIsNotNull` shaped as
  `SELECT CASE WHEN completed_at IS NULL THEN 1 ELSE 0 END FROM mega_backup_history WHERE id = ?`
  — dialect-portable integer return.
- `CreateHistory` with empty `Status` ("") writes `""` on disk via
  raw status probe (the schema's `DEFAULT 'pending'` does NOT
  fire). This contract is now pinned.
- `GetHistory` field-for-field round-trip via
  `assertMegaBackupHistoryFields` covering every column including
  pointer-nilness on `CompletedAt`.
- `ListHistory` baseline-delta total + `ORDER BY started_at DESC`
  across three contract rows whose `started_at` is derived from
  `minMegaBackupStartedAtMillis(database) - 1, -2, -3` so contract
  rows sort AFTER pre-existing rows (matches the backup contract
  test's seed-resilience pattern). The
  `minMegaBackupStartedAtMillis` helper scans into
  `sql.NullInt64` and fails explicitly when `!Valid` so the
  empty-table branch surfaces a clear error rather than an opaque
  scan failure.
- Two-page pagination at `(2, baselineTotal)` and
  `(2, baselineTotal+2)` with pinned per-page IDs in DESC order.
- Clamp coverage on both ends: `(-1, -1)` (negative limit → 20,
  negative offset → 0) asserts `len == min(20, total)`;
  `(5000, 0)` (oversized limit → 1000) asserts `len <= 1000 AND
len == total`.
- `UpdateHistory` three-stage cycle, each followed by a full
  `assertMegaBackupHistoryFields` round-trip so a regression in
  column-binding order on any Update stage would be caught:
  1. Populate every field, flip
     `MetadataDBBackedUp=true→false`, set `CompletedAt` non-nil,
     populate `ErrorMessage` — raw probes pin
     `metadata_db_backed_up=0` and `completed_at IS NOT NULL`.
  2. Clear `CompletedAt` back to nil — raw probe pins
     `completed_at IS NULL`.
  3. Flip `MetadataDBBackedUp=false→true` — raw probe pins
     `metadata_db_backed_up=1` on the Update path (a regression
     that broke the bool→int64 conversion only on the
     Update 0→1 flip-up path would be caught here, distinct from
     the Create-path branches at steps 1-2 of the lifecycle).
- `UpdateHistory(missing-ID)` → `ErrNotFound` via `errors.Is`.
- `DeleteHistory` happy path + double-delete returning
  `ErrNotFound`.

**Manifest lifecycle:**

- `CreateManifestEntry` single-entry happy path with
  `id > 0` and `entry.ID == id`.
- `CreateManifestEntries` empty-slice path: BOTH `nil` and `[]{}`
  inputs return nil error and insert zero rows (verified by
  `GetManifestEntries`).
- `CreateManifestEntries` 3-entry batch inserted in deliberately
  OUT-OF-SORT order (`c.epub`, `a.epub`, `b.pdf`) so the
  `ORDER BY relative_path` ASC contract is actually exercised —
  insertion order ≠ natural sort order.
- Transaction rollback contract: `CreateManifestEntries(ctx, -999,
[2 entries])` triggers an FK violation on the shared
  `backupID = -999` (no such parent history row). The whole
  transaction rolls back; pre-seeded entries under a real parent
  survive unchanged.
- `GetManifestEntries(freshEmptyParentID)` returns empty slice +
  nil error against a freshly-allocated parent that has zero
  manifest children of its own — this pins the
  "valid but empty parent id" branch distinct from the
  "id that never existed" rollback re-probe.
- Cross-backup isolation: manifest entries from backup A do not
  surface in `GetManifestEntries(B)`.
- **Explicit CASCADE sub-test**: creates a fresh `cascade` history
  row + manifest entry, sanity-checks the manifest read, runs
  `DeleteHistory(cascadeID)`, and re-asserts
  `GetManifestEntries(cascadeID)` returns empty — pinning that
  `ON DELETE CASCADE` actually fires for `mega_backup_manifest`
  on both dialects (not just via cleanup).

**`GetLatestManifest` "latest completed" adversarial phase:**

- Creates three `status="completed"` parents (`completed-1`,
  `completed-2`, `completed-3`) with strictly-ascending
  `started_at` so `completed-3` is the newest by the DESC
  ordering.
- Each completed parent gets its own marker manifest entry whose
  `RelativePath` encodes the parent id (so an assertion can
  unambiguously identify which parent's manifest was returned).
- Creates a `status="running"` parent with a `started_at` NEWER
  than `completed-3` — gives it its own marker manifest entry.
- Creates a `status="pending"` parent with a `started_at` EVEN
  NEWER than the running parent — gives it its own marker
  manifest entry.
- Asserts `GetLatestManifest` returns ONLY the marker from
  `completed-3` (NOT the running or pending parent's marker).
  This pins that the WHERE filter is strict equality to
  `'completed'`, not a negative `!= 'failed'` match or a set
  admission like `IN ('completed', 'running')`.

## Quality bar

- `gofmt -l internal/db/mega_backup.go internal/db/mega_backup_contract_test.go`
  → empty.
- `go vet ./...` → empty.
- `go test ./internal/db/ -run TestMegaBackupRepositoryContract -count=1 -v`
  → SQLite PASS; Postgres SKIP (no DSN locally).
- `go test ./internal/db/ -count=1` → full package suite PASS
  (no regression in pre-existing `TestMegaBackupRepository*` tests).
- `go test ./internal/db/ -run TestNoNewSQLiteOnlyRepositorySQL -count=1`
  → PASS (no allowlist edits needed; `mega_backup_history` and
  `mega_backup_manifest` SQL is fully portable).

## Adversarial review

Two adversarial review rounds were run. The round-1 reviewer
surfaced 8 findings (0 CRITICAL, 4 IMPORTANT, 4 NIT). All four
IMPORTANT findings were applied:

1. **IMPORTANT** — Added a third `UpdateHistory` stage that flips
   `MetadataDBBackedUp` false→true (the Update path's 0→1 branch
   was uncovered; a regression in only that direction would have
   silently passed all other assertions).
2. **IMPORTANT** — Replaced the standalone `gotFullCleared.CompletedAt != nil`
   nil-check after the second Update with a full
   `assertMegaBackupHistoryFields(t, gotFullCleared, full)` so the
   second Update's column-binding order is round-tripped end to
   end (the prior assertion only pinned one field).
3. **IMPORTANT** — Replaced the duplicate
   `GetManifestEntries(megaBackupContractMissingBackupID)` block
   with a fresh `freshEmptyParentID` history row that has zero
   manifest children of its own. The "valid but empty parent id"
   contract is now exercised separately from the "id that never
   existed" rollback re-probe.
4. **IMPORTANT** — Added a `pendingNewest` parent with
   `Status: "pending"` and a `started_at` newer than the running
   parent to the `GetLatestManifest` adversarial phase. A
   regression that loosened the WHERE filter from `status='completed'`
   to `status != 'failed'` or a positive set admission would now
   be caught (the prior one-adversarial-row test only covered the
   `'running'` direction).

The four NITs (`==` vs `errors.Is` style match, decoy FilePath
double-prefix cosmetics, defensive `UnixTime.Scan` swallow,
GetLatestManifest helper refactor) were intentionally skipped per
the reviewer's "SKIP_NITS" classification.

The round-2 consensus reviewer ran the full verification suite,
verified each applied fix at the exact file:line, confirmed
`nullUnixTimePtr` wiring, validated the prepared-statement rewrite
order, validated the test ordering and cross-contamination
(GetLatestManifest empty-DB phase runs BEFORE any completed row is
inserted; pagination rows are `failed`; manifest-parent rows are
`running` — none can pollute the GetLatestManifest "latest
completed" lookup until the final phase intentionally creates
completed rows), and confirmed CONSENSUS_REACHED with zero
remaining issues.

## Files

- Modified: `internal/db/mega_backup.go`
- New: `internal/db/mega_backup_contract_test.go`
- Updated: `PLAN.md` (Phase 3 implementation list, converted-slices
  paragraph, and harness narrative)

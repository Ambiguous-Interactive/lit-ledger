# Session 046 - Sync Repository Postgres Contract (Slice 23)

## Scope

Closed the Phase 3 Postgres/database portability gap for
`internal/db/sync.go` by adding the twenty-third dual-database
repository contract slice. After this session the `SyncRepository`
file is dual-DB clean — every SQL statement is routed through the
selected dialect, both `CreateConfig` and `CreateEvent` use portable
`INSERT ... RETURNING id`, the `CompletedAt *UnixTime` write path
flows through `nullUnixTimePtr` on both `CreateEvent` and
`UpdateEvent`, and `TestSyncRepositoryContract` exercises the
lifecycle of both `ebook_sync_configs` and `ebook_sync_events` plus
the `ON DELETE SET NULL` FK relationships from `ebook_sync_configs`
and `books` on both SQLite locally and the CI-provisioned Postgres
service.

## Completed

### Source conversion (`internal/db/sync.go`)

- Routed every SQL statement through
  `r.db.Dialect().RewritePlaceholders(...)`:
  - `CreateConfig` INSERT (with portable `RETURNING id`).
  - `GetConfig` SELECT.
  - `ListConfigs` SELECT.
  - `UpdateConfig` UPDATE.
  - `DeleteConfig` DELETE.
  - `CreateEvent` INSERT (with portable `RETURNING id`).
  - `UpdateEvent` UPDATE.
  - `GetEvent` SELECT.
  - `ListEvents` count + page SELECTs.

  Each routed statement carries the standard `#nosec G701` comment
  matching the `import_history.go` / `metadata.go` style. The
  dynamically-built `whereClause` in `ListEvents` is concatenated
  into both the `countQuery` and `query` strings BEFORE
  `RewritePlaceholders` rewrites the resulting `?` markers into
  Postgres `$1..$N` form.

- Replaced `result.LastInsertId()` in both `CreateConfig` and
  `CreateEvent` with portable `INSERT ... RETURNING id` via
  `QueryRowContext(...).Scan(&id)` because `lib/pq` does not
  implement `LastInsertId`.

- Replaced the raw `evt.CompletedAt` binding (where `CompletedAt`
  is `*UnixTime`) with `nullUnixTimePtr(evt.CompletedAt)` in both
  `CreateEvent` and `UpdateEvent`. `UnixTime.Value()` is defined on
  a value receiver, so a nil `*UnixTime` would panic on
  `Value()` invocation under `lib/pq`'s eager pointer-dereferencing
  value-coercion path. This matches the `backup.go` and
  `mega_backup.go` gold-standard pattern.

### Contract test (`internal/db/sync_contract_test.go`, new)

`TestSyncRepositoryContract` runs through `runRepositoryContract(t,
syncContractSlug, ...)` so SQLite executes locally and Postgres
runs when `LIT_LEDGER_TEST_POSTGRES_DSN` is set.

**Cleanup discipline:** `cleanSyncContractTables` invokes
`assertRepositoryContractPostgresIsolation` FIRST, then deletes
`ebook_sync_events` rows matching
`syncContractEventFileNamePrefix + "%"` (this catches manual events
with NULL `config_id` as well as the renamed decoy whose `file_name`
now lives under the contract prefix), then deletes
`ebook_sync_configs` rows matching
`syncContractConfigNamePrefix + "%"`. The FK on `events → configs`
is `ON DELETE SET NULL`, so children survive parent-delete but were
already wiped above. Called both before and after the test body via
`t.Cleanup`.

**Per-decoy `t.Cleanup` registration:** Both `decoyCfg` and
`decoyEvt` register their per-id `t.Cleanup` IMMEDIATELY after
`CreateConfig` / `CreateEvent` return success. A `t.Fatal` between
that point and the next assertion no longer leaks the decoy in a
non-tempdir DB.

**Config lifecycle:**

- `GetConfig(missing)` / `UpdateConfig(missing)` / `DeleteConfig(missing)`
  return `ErrNotFound` via `errors.Is`.
- `CreateConfig` happy path with all fields populated; `id > 0`,
  `cfg.ID == id`, `CreatedAt`/`UpdatedAt` defaults populated within
  1s of wall clock when zero-valued.
- `CreateConfig` preserve-when-non-zero contract: an explicit
  caller-supplied `CreatedAt`/`UpdatedAt` survives both the
  in-memory struct AND the read-back through `GetConfig` (both
  `gotPreserved.CreatedAt` and `gotPreserved.UpdatedAt` are
  asserted equal to the pinned values, catching a regression where
  Create overwrites timestamps only on the DB write path while the
  in-memory struct stays correct).
- `CreateConfig` writing empty `FolderPath` AND empty `WebhookSecret`
  writes SQL NULL on disk per `nullString("") = nil`, pinned by
  paired raw probes `assertSyncConfigColumnIsNull` /
  `assertSyncConfigColumnIsNotNull` shaped as
  `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM ebook_sync_configs WHERE id = ?`
  — dialect-portable integer return. The Go read path normalizes
  NULL into `""` via `sql.NullString.String`, so a regression that
  wrote `""` instead of NULL would still pass a Go-level equality
  check — only the raw probes catch it. Both NULL and NOT NULL
  branches exercised.
- `CreateConfig` writing `IsActive=true` and `IsActive=false`
  exercises both branches of the bool→int64 encoding. A raw probe
  `assertSyncConfigIsActiveOnDisk` (`SELECT is_active FROM ...`
  scanning int64) pins the on-disk 0/1 encoding.
- `GetConfig` round-trip via `assertSyncConfigFields(got, want)`
  helper covering every column.
- `ListConfigs` baseline-delta total + `ORDER BY id` with
  set-membership isolation against a non-contract decoy that must
  survive every contract operation.
- `UpdateConfig` happy path flipping `IsActive` true→false and
  clearing `FolderPath`/`WebhookSecret` to NULL (raw probes pin
  both branches), then a follow-up Update toggling them BACK to
  populated values (raw probes pin IS NOT NULL on both columns).
- `forceSyncConfigUpdatedAt` deterministic past-`updated_at`
  injector so the post-Update `UpdatedAt.After(preUpdate)`
  assertion cannot silently pass when Create and Update fall in the
  same wall-clock millisecond.
- Explicit `CreatedAt` preservation across Update verified by
  re-fetch (`gotFullCleared.CreatedAt == preUpdate.CreatedAt`).
  A regression that added `created_at = ?` to the UPDATE SET list
  would be caught immediately.

**Event lifecycle:**

- `GetEvent(missing)` / `UpdateEvent(missing)` return `ErrNotFound`.
- `CreateEvent` happy path with explicit `CreatedAt` (preserved)
  AND with zero-valued `CreatedAt` (auto-`models.Now()` within 1s
  of wall clock).
- `CreateEvent` with nil `ConfigID`, nil `BookID`, empty `FilePath`
  / `ErrorMessage`, and nil `CompletedAt` writes SQL NULL on disk
  for every nullable column via paired raw probes — both branches
  exercised across the contract event set.
- `CreateEvent` with empty `Status` ("") writes `""` on disk via
  raw status probe `assertSyncEventStatusOnDisk`. The schema's
  `DEFAULT 'pending'` does NOT fire because Go binds the empty
  string explicitly; this contract is now pinned.
- `ON DELETE SET NULL` pinned for BOTH FK directions: a
  `book_id`-populated event survives its parent book's delete with
  `evt.BookID == nil` after re-fetch; a `config_id`-populated event
  survives its parent config's delete with `evt.ConfigID == nil`
  after re-fetch.
- `UpdateEvent` populate-then-clear cycle: first Update populates
  `BookID`, `ErrorMessage`, `CompletedAt`; second Update clears
  them back to nil. Raw probes pin both directions.
- `ListEvents(configID=0)` baseline-delta total + deterministic
  `forceSyncEventCreatedAt` past-`created_at` injector eliminating
  the same-ms-Create race that would otherwise let DESC ordering
  pass non-deterministically.
- `ListEvents(configID=fullID)` filter correctness with cross-config
  and cross-event isolation against a second contract config + event
  (`evtIso`) plus a non-contract decoy event under a non-contract
  decoy config.
- `ListEvents(missing configID)` returns empty page + total=0.
- Offset+limit clamp coverage: negative limit → 20, negative offset
  → 0, limit > 1000 → 1000. The upper clamp pins `len <= 1000 AND
len == total` so the intent is captured even if the table grows.
- Two-page pagination at `(0, 2, 1)` and `(0, 2, 3)` pins the
  documented `LIMIT ? OFFSET ?` argument order — a regression that
  swapped LIMIT/OFFSET binding order would return wrong rows on the
  second page.

## Quality bar

- `gofmt -l internal/db/sync.go internal/db/sync_contract_test.go`
  → empty.
- `go vet ./...` → empty.
- `go test ./internal/db/ -run TestSyncRepositoryContract -count=1 -v`
  → SQLite PASS; Postgres SKIP (no DSN locally).
- `go test ./internal/db/ -count=1` → full package suite PASS
  (no regression in pre-existing `TestSyncRepository_*` tests).
- `go test ./internal/db/ -run TestNoNewSQLiteOnlyRepositorySQL -count=1`
  → PASS (no allowlist edits needed; `ebook_sync_configs` and
  `ebook_sync_events` SQL is fully portable).

## Adversarial review

Two adversarial review rounds were run. The round-1 reviewer
surfaced 11 findings (0 CRITICAL, 6 IMPORTANT, 5 NIT). Six
IMPORTANT findings and one NIT were applied:

1. **IMPORTANT** — Added real pagination offset coverage with a
   two-page traversal pinning the `LIMIT ? OFFSET ?` binding order
   (a regression that swapped the order would silently pass any
   `offset=0` assertion).
2. **IMPORTANT** — Fixed a stale comment on the clamp assertion
   so the running `baselineEventTotal + N` math reads correctly.
3. **IMPORTANT** — Moved the decoy event's `t.Cleanup` registration
   to fire IMMEDIATELY after `CreateEvent` succeeds AND renamed the
   decoy's `FileName` to use `syncContractEventFileNamePrefix +
"decoy"` so the LIKE-based cleanup safety net scoops it up.
4. **IMPORTANT** — Changed decoy event Status to `"pending"` with
   nil `CompletedAt` so the Status/CompletedAt pair is coherent.
5. **IMPORTANT** — Added explicit `CreatedAt` preservation
   assertion across `UpdateConfig` (a regression that added
   `created_at = ?` to the UPDATE SET list would be caught
   immediately).
6. **IMPORTANT** — Added an `emptyStatusEvt` `CreateEvent` with
   `Status: ""` + raw status probe pinning that `""` writes to
   disk (the schema's `DEFAULT 'pending'` does NOT fire).
7. **IMPORTANT** — Added `gotPreserved.UpdatedAt` assertion to the
   preserve-when-non-zero CreateConfig case so a regression where
   Create overwrites UpdatedAt only on the DB write path is caught.
8. **NIT** — Moved decoy event timestamp to be older than every
   contract row so the DESC subset reads naturally as
   "decoy at the tail" and the comments match the assertion shape.

The cosmetic NITs (`==` vs `errors.Is`, leading newlines in SQL
strings, raw COUNT probe) were intentionally skipped — they don't
materially improve adversarial coverage.

The round-2 consensus reviewer verified each applied fix at the
exact file:line, confirmed `nullUnixTimePtr` wiring in both
`CreateEvent` and `UpdateEvent`, validated the test ordering and
cross-contamination concerns, verified the cleanup discipline
(LIKE-pattern catches the renamed decoy, immediate-after-success
`t.Cleanup` registration), and confirmed CONSENSUS_REACHED with
zero remaining issues.

## Judgment calls

- The two-page pagination uses positional offsets (`1` and `3`)
  derived from the contract row positions within the DESC page
  rather than the gold-standard `baselineEventTotal` offset. This
  is a consequence of the NIT-driven decision to move the decoy to
  the TAIL (older than every contract row); contract rows therefore
  occupy the HEAD of the DESC page. The position-based offsets
  work today because no migration seeds `ebook_sync_events` (the
  baseline is always 1 — the decoy itself). If a future migration
  ever seeds baseline rows with default-NOW timestamps, those would
  sort newer than the contract rows and shift the positions. The
  comment block at the test site documents this assumption
  explicitly so a future maintainer notices.

## Files

- Modified: `internal/db/sync.go`
- New: `internal/db/sync_contract_test.go`
- Updated: `PLAN.md` (Phase 3 implementation list, converted-slices
  paragraph, and harness narrative)

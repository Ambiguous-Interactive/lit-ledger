# Session 041 - Source Config Repository Postgres Contract

## Scope

Continued Phase 3 Postgres/database portability work by expanding the
dual-database repository contract harness to the fifteenth slice:
`SourceConfigRepository`. This slice is the first to convert a real
SQLite-only scalar `MAX(COALESCE(last_run, ''), ?)` clock-skew clamp
into a portable atomic `CASE WHEN existing.last_run IS NULL OR
existing.last_run < ? THEN ? ELSE existing.last_run END`
self-referencing subquery that runs in one statement on both dialects
(SQLite has no `GREATEST`; Postgres has no scalar `MAX(a, b)` —
`GREATEST` requires Postgres-only syntax). Removing the corresponding
allowlist entry tightens the SQLite-only repository SQL freeze by one
more debt item. The slice also resolves the `result.LastInsertId()`
call in `Create` (unsupported by lib/pq) via `INSERT ... RETURNING id`,
and swaps the SQLite-only `UPDATE ... SET updated_at = CURRENT_TIMESTAMP`
form for a Go-formatted `YYYY-MM-DD HH:MM:SS` UTC string parameter so
both the SQLite TEXT-affinity DATETIME column and the Postgres TEXT
column store byte-identical values (also matching the Postgres baseline
027 `DEFAULT (to_char(... 'YYYY-MM-DD HH24:MI:SS'))` column default).

## Completed

- Updated `PLAN.md` to add the fifteenth dual-DB repository contract
  slice under Phase 3 implementation, extended the converted-repository
  list to include `SourceConfigRepository`, noted the removal of the
  `source_configs.go SET last_run = MAX(COALESCE(last_run, ''), ?)`
  SQLite-only allowlist entry now that the repo uses portable
  `CASE WHEN` over a self-referencing subquery, and extended the Tests
  subsection to describe the distinctive exercises (raw-SQL
  `CAST(last_run AS TEXT)` probe pinning the on-disk format,
  `assertSourceConfigScheduleNextRunIsNULL` raw probe pinning the
  unconditional-`next_run`-write contract, deterministic past-
  `created_at`/`updated_at` injector forcing the post-Update
  `UpdatedAt.After(CreatedAt)` assertion off the wall-clock-tie
  silent-regression path, `SetSchedule` upsert preserving `last_run`
  across cron changes, FK CASCADE delete from `source_configs` →
  `source_config_schedules`).
- Converted `SourceConfigRepository` SQL to route through the dialect
  placeholder rewriter for every statement (`Create`'s
  `INSERT ... RETURNING id`, `Get`, `List`, `ListBySource`, `Update`,
  `Delete`, `GetSchedule`, `SetSchedule`'s portable
  `INSERT ... ON CONFLICT(config_id) DO UPDATE SET cron = excluded.cron`,
  `ClearSchedule`, and `UpdateScheduleRun`'s self-referencing subquery
  clamp). `Create` now uses portable `INSERT ... RETURNING id` via
  `QueryRowContext(...).Scan(&id)`. `Update` now binds a Go-formatted
  `YYYY-MM-DD HH:MM:SS` UTC string for `updated_at` instead of relying
  on `CURRENT_TIMESTAMP`, so the Postgres path (which would otherwise
  cast `timestamp with time zone` to TEXT with a timezone suffix) and
  the SQLite path produce byte-identical TEXT.
- Resolved the Postgres-vs-SQLite scalar `MAX` portability bug in
  `UpdateScheduleRun`: replaced the SQLite scalar `SET last_run =
MAX(COALESCE(last_run, ''), ?)` with a portable atomic
  `UPDATE source_config_schedules SET last_run = ( SELECT CASE WHEN
existing.last_run IS NULL OR existing.last_run < ? THEN ? ELSE
existing.last_run END FROM source_config_schedules AS existing WHERE
existing.config_id = ? ), next_run = ? WHERE config_id = ?`. The TEXT
  comparison `existing.last_run < ?` is chronologically equivalent to a
  lexicographic one only because the bound format is fixed-width zero-
  padded `YYYY-MM-DD HH:MM:SS` — any future change to that layout would
  break the invariant. The repository docstring documents the strategy
  side-by-side with the Calibre scheduler's Go-side read-then-write
  clamp (`calibre_schedule_repo.go`), distinguishing the two
  implementations rather than implying they share an implementation.
- Renamed the self-referencing correlation alias from `current` to
  `existing` — `current` is reserved in SQL:1992 / SQL:2003 and is
  uncomfortably adjacent to SQL keywords like `CURRENT_TIMESTAMP`;
  `existing` is reserved in no standard or dialect we touch.
- Documented the `UpdateScheduleRun` precondition in the godoc:
  callers MUST call `SetSchedule` before the first tick; an
  `UpdateScheduleRun` against a missing schedule row silently affects
  zero rows. This matches the prior SQLite-only behavior.
- Removed the
  `internal/db/source_configs.go SET last_run = MAX(COALESCE(last_run, ''), ?)`
  entry from `sqliteOnlyQueryAllowList` now that the construct is gone.
  `TestNoNewSQLiteOnlyRepositorySQL` passes; the `scalar_minmax`
  detector remains calibrated by the two Calibre `last_seen_at = MAX(...)`
  allowlist entries.
- Added `//#nosec G701` comments on every dialect-rewritten call site
  matching the established pattern. The clamp UPDATE also carries an
  inline comment noting that the fixed-width `YYYY-MM-DD HH:MM:SS` UTC
  format is what makes the TEXT comparison a chronological comparison.
- Added `TestSourceConfigRepositoryContract` on the shared SQLite/
  Postgres repository contract harness covering:
  - missing-row paths up front (`Get(0)`, `Get(unknown)`,
    `GetSchedule(unknown)`, `ClearSchedule(unknown)`, `Delete(unknown)`,
    `Update(unknown)` all returning `ErrNotFound`);
  - `Create` validation: nil cfg, empty SourceID, empty Label all
    reject with `cfg.ID == 0` post-error;
  - `Create` happy path with empty-Settings → canonical `"{}"` sentinel
    round-trip and non-empty JSON round-trip, `Enabled=true`/`false`
    both branches, `CreatedAt` / `UpdatedAt` populated within 1s of the
    wall clock and equal on first write;
  - `UNIQUE(source_id, label)` collision returning an error with
    `collider.ID == 0`;
  - non-contract decoy row (`source_id = "seed.decoy.source.configs"`)
    inserted before the `List` assertions so isolation logic stays
    exercised even when no migration seeds `source_configs`;
  - `List` ORDER BY `(source_id ASC, label ASC)` across two source_ids
    with set-membership isolation via `filterSourceConfigsContractRows`
    - an unfiltered `sourceConfigsListContainsSource(all, decoy)` sanity
      check (decoy must be present in the unfiltered list and absent from
      the contract subset — proves the filter is doing real work);
  - `ListBySource` ORDER BY `label ASC` with source-id filter
    correctness;
  - `Update` happy path using a deterministic past-`created_at`/
    `updated_at` injector (`forceSourceConfigTimestamps`) so the
    post-Update `UpdatedAt.After(CreatedAt)` assertion cannot silently
    regress when Create and Update fall in the same wall-clock second
    (formatted seconds-precision timestamps compare equal otherwise);
  - `Update` validation: nil cfg, ID=0;
  - `SetSchedule` insert path with `LastRun == NextRun == nil` on fresh
    row, empty cron rejected, and the upsert preserving `last_run`
    across cron changes (pinning the `ON CONFLICT(config_id) DO UPDATE
SET cron = excluded.cron` contract — re-inserting would clobber
    `last_run` to NULL);
  - `UpdateScheduleRun` round-trip with nil and populated `nextRun`;
  - raw-SQL `CAST(last_run AS TEXT)` probe pinning the on-disk
    `YYYY-MM-DD HH:MM:SS` UTC format so a regression to RFC3339 /
    fractional seconds / timezone-suffixed representation is caught
    immediately. The modernc SQLite driver auto-parses DATETIME affinity
    values into `time.Time` before `Scan` sees them; only the
    affinity-stripping CAST probe makes the actual stored bytes visible
    from Go. On Postgres the column is already TEXT so the CAST is a
    no-op;
  - `UpdateScheduleRun` clock-skew clamp `t=100, t=50→clamp@100,
t=200→advance` sequence pinning the portable `CASE WHEN` subquery;
  - the `assertSourceConfigScheduleNextRunIsNULL` raw probe pinning the
    docstring contract that `next_run` is unconditionally written
    (including NULL on a skewed call with `nextRun=nil`). The probe
    uses `SELECT CASE WHEN next_run IS NULL THEN 'null' ELSE CAST(...)
END` so the result schema has no column affinity — SQLite's DATETIME
    affinity would otherwise route the value through the auto-parser,
    and Postgres TEXT NULL stays NULL through the CASE. The probe runs
    after the skewed `@50, nil` call AND after the forward-progression
    `@200, nil` call. Without this probe, a regression that wrapped
    `next_run` in the same `CASE WHEN` as `last_run` (e.g. "only write
    next_run when last_run advances") would silently pass — the
    repository docstring says `next_run is left unclamped because it
    is an authoritative forward projection`, and this is the only
    assertion of that contract;
  - `ListWithSchedules` set-membership isolation against the decoy with
    one scheduled row and three unscheduled rows; the scheduled config
    id matches the contract row that received the
    `UpdateScheduleRun` calls;
  - `ClearSchedule` happy path then `GetSchedule` returning `ErrNotFound`
    and a second `ClearSchedule` returning `ErrNotFound`;
  - `Delete` happy path then `Get` returning `ErrNotFound` and a
    double-delete returning `ErrNotFound`;
  - FK CASCADE contract: `SetSchedule` on a fresh config, `Delete` the
    parent, `GetSchedule(configID)` returns `ErrNotFound` proving the
    schedule row died with the parent.
- The companion `source_configs_test.go` SQLite-only suite continues to
  pass; the new contract test does NOT replace it (the SQLite suite
  uses the legacy `newTestDBWithMigrations` helper and exercises a
  slightly different code path).

## Multi-agent review loop

Sub-agent sequence (per the agentic retrospective loop convention):

1. **Implementer** (general-purpose) — drafted the SQL conversion plus
   the contract test. Self-reported five potential adversarial concerns
   (self-referencing UPDATE semantics, baseline DEFAULT row format
   drift, `Get(0)` IDENTITY assumption, CAST-AS-TEXT probe portability,
   `Update` validation order brittleness).
2. **Adversarial reviewer** (general-purpose) — verdict: LGTM WITH
   OPTIONAL POLISH. Confirmed every implementer concern as
   addressed-or-non-issue except for one Important test-coverage gap:
   the `next_run` column was unconditionally written but the contract
   never asserted that `next_run` was actually rewritten on the clamp
   branch. Also identified four optional polish items (Unicode curly
   quotes in a comment, misleading "mirrors the Calibre scheduler"
   docstring, the SQL:1992-reserved `current` alias, the undocumented
   `SetSchedule`-before-`UpdateScheduleRun` precondition).
3. **Revision implementer** (general-purpose) — addressed every Round-1
   finding. Added the `assertSourceConfigScheduleNextRunIsNULL` raw
   probe and called it after both `nextRun=nil` writes. Fixed the
   curly quotes by relocating the SQL snippet into an indented
   preformatted block (gofmt rewrites adjacent ASCII single quotes
   inside a backtick code span back to U+201D — the indented form is
   gofmt-safe). Reworded the Calibre comparison to distinguish Go-side
   vs SQL-side strategies. Renamed `current` to `existing` in all four
   occurrences. Documented the `SetSchedule`-first precondition in
   `UpdateScheduleRun`'s godoc.
4. **Second-round adversarial reviewer** (general-purpose) — verdict:
   CONSENSUS REACHED. Verified every Round-1 fix landed where claimed
   (byte-counted U+201D = 0 in both files, confirmed the four `existing`
   occurrences, ran `gofmt -d` with empty output, ran the full
   `./internal/db/` suite). No residual issues; no new issues. Declared
   the work ready to land at 110/100 quality.

## Open Phase 3 follow-ups (not in scope for this slice)

- Convert remaining repository SQL to dialect-aware form (heavy hitters
  are `books.go` at 1209 lines and `calibre.go` at 1578 lines, plus
  `user_content.go`, `enrichment_jobs.go`, `metadata.go`, `sync.go`,
  `backup.go`, `mega_backup.go`, `books_enrichment_filter.go`).
- Replace SQLite FTS5 search assumptions with a Postgres-compatible
  search strategy (Postgres FTS for core search; trigram/fuzzy only
  where dedupe/search quality requires it).
- Add service-layer parity coverage on top of the repository contract
  harness.
- Continue the dual-DB repository contract sweep through the remaining
  repos as their underlying SQL is converted.

## Files Changed

- `internal/db/source_configs.go` — repository conversion (dialect-aware
  placeholders, `INSERT ... RETURNING id`, Go-formatted TEXT timestamps,
  portable `CASE WHEN` clock-skew clamp via self-referencing subquery,
  rewritten docstrings, `existing` correlation alias).
- `internal/db/source_configs_contract_test.go` — new dual-DB contract
  test covering missing-row paths, validation rejection, happy-path
  CRUD, ORDER BY contract, deterministic past-`updated_at` injector,
  `SetSchedule` upsert `last_run` preservation, `UpdateScheduleRun`
  clamp sequence with raw on-disk format probe, `next_run` unconditional-
  write contract via the `assertSourceConfigScheduleNextRunIsNULL` raw
  probe, `ListWithSchedules` set-membership isolation, `ClearSchedule`
  / `Delete` missing-row branches, FK CASCADE.
- `internal/db/sqlite_only_query_contract_test.go` — removed the
  `source_configs.go SET last_run = MAX(COALESCE(last_run, ''), ?)`
  allowlist entry; `TestNoNewSQLiteOnlyRepositorySQL` continues to pass
  with the entry gone and the `scalar_minmax` detector remains
  calibrated by the two Calibre allowlist entries.
- `PLAN.md` — extended the converted-repository list, added the
  fifteenth dual-DB repository contract slice description under Phase 3
  implementation, and extended the Tests subsection with the slice's
  distinctive exercises.

## Verification

- `go build ./...` — passes.
- `go vet ./internal/db/...` — passes.
- `gofmt -l` and `goimports -l` on all changed Go files — clean.
- `go test ./internal/db/ -run 'TestSourceConfigRepository|TestNoNewSQLiteOnlyRepositorySQL' -count=1` — passes (0.16s).
- `go test ./internal/db/ -count=1` — passes (~7.5s).
- `go test ./internal/db/ -run 'TestSourceConfig' -count=1 -race` — passes (~4s).
- Postgres branch of the contract is skipped locally without
  `LIT_LEDGER_TEST_POSTGRES_DSN`; CI exercises it via the
  `postgres-migrations` job.

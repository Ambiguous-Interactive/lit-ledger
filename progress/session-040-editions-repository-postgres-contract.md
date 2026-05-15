# Session 040 - Editions Repository Postgres Contract

## Scope

Continued Phase 3 Postgres/database portability work by expanding the
dual-database repository contract harness to the fourteenth slice:
`EditionsRepository`. This slice is the first to convert a real
SQLite-only upsert (`INSERT OR IGNORE`) into a portable
`INSERT ... ON CONFLICT(...) WHERE ... DO NOTHING RETURNING id`
construct. The conflict target uses the migration 022 partial UNIQUE
index expression `COALESCE(NULLIF(TRIM(format), ''), 'other')` and the
matching `WHERE source_id IS NOT NULL` predicate, byte-identical to the
SQLite migration 022 index and the Postgres baseline 027 index. Removing
the corresponding allowlist entry tightens the SQLite-only repository
SQL freeze by one debt item. The slice also resolves the
`result.LastInsertId()` call in `Create` (unsupported by lib/pq) via
`INSERT ... RETURNING id`.

## Completed

- Updated `PLAN.md` to add the fourteenth dual-DB repository contract
  slice under Phase 3 implementation, extended the converted-repository
  list to include `EditionsRepository`, noted the removal of the
  `editions.go INSERT OR IGNORE` SQLite-only allowlist entry now that
  the repo uses portable `INSERT ... ON CONFLICT DO NOTHING RETURNING id`,
  and extended the Tests subsection to describe the distinctive
  exercises (validation rejection of empty SourceID on both Create and
  Upsert, format canonicalization across `""`/`"   "`/`"other"` resolving
  to the same row, "edition identity is fixed at first write" pin via
  re-asserting prior IsPhysical/ExternalID/CreatedAt after a same-key
  upsert with different values, raw-SQL NULL probes on `external_id`,
  raw-SQL value probes on `is_physical` for both branches of the
  boolean encoding, canonicalized-format duplicate-Create collision,
  Upsert+Delete+Re-upsert path proving a deleted id is not re-used).
- Converted `EditionsRepository` SQL to route through the dialect
  placeholder rewriter for every statement (`Create`'s
  `INSERT ... RETURNING id`, `UpsertByBookSourceFormat`'s
  `INSERT ... ON CONFLICT(...) WHERE ... DO NOTHING RETURNING id` and
  fallback `SELECT id` path, `ListByBookID`'s ordered SELECT, and
  `DeleteByBookAndSource`). `Create` now uses portable
  `INSERT ... RETURNING id` via `QueryRowContext(...).Scan(&id)`.
  `UpsertByBookSourceFormat` switched to portable `ON CONFLICT DO NOTHING`;
  on conflict the `RETURNING id` clause returns no row (Postgres and
  SQLite both behave this way), so the existing fallback `SELECT id`
  path now activates via `errors.Is(err, sql.ErrNoRows)`. Both the
  conflict-target expression and the fallback SELECT's WHERE clause use
  the byte-identical `COALESCE(NULLIF(TRIM(format), ''), 'other')`
  expression that migration 022 and Postgres baseline 027 use for the
  partial UNIQUE index — required for Postgres expression-based index
  inference to find the index.
- Resolved the Postgres NULL-ordering portability bug in `ListByBookID`:
  the previous `ORDER BY created_at ASC, id ASC` worked on SQLite (NULLs
  sort first by default) but flipped on Postgres (NULLs sort last by
  default). The new `ORDER BY created_at ASC NULLS FIRST, id ASC` form
  is standard SQL supported by SQLite ≥ 3.30 and all supported Postgres
  versions. The repository docstring was extended to note the explicit
  `NULLS FIRST` clause is required for dialect parity.
- Removed the `internal/db/editions.go INSERT OR IGNORE INTO editions`
  entry from `sqliteOnlyQueryAllowList` now that the construct is gone.
  `TestNoNewSQLiteOnlyRepositorySQL` passes; the
  `TestSQLiteOnlySQLContractDetectorSmoke` regression keeps the
  `insert_or_conflict` detector calibrated.
- Added `//#nosec G701` comments on every dialect-rewritten call site
  matching the established pattern. Added comments on the two
  `editions`-specific nullable-binding blocks noting that the local
  trim-aware "whitespace-only → NULL" semantics for `ExternalID` are
  deliberate and stricter than the shared `nullString` helper.
- Added `TestEditionsRepositoryContract` on the shared SQLite/Postgres
  repository contract harness covering:
  - validation rejection of empty and whitespace-only `SourceID` on
    both `Create` and `UpsertByBookSourceFormat`, with `id == 0`
    asserted on every error path;
  - `Create` happy path with raw-SQL NULL probes on `external_id`
    pinning both branches of the trim-aware nullable binding (NULL for
    empty/whitespace-only, stored verbatim for non-empty trimmed
    values);
  - raw-SQL value probes on `is_physical` for both branches
    (`assertEditionIsPhysicalIs(t, db, id, 0/1)`) pinning the boolean
    encoding for INTEGER (SQLite) / BIGINT (Postgres);
  - format canonicalization in `Create`: empty and whitespace-only
    `Format` round-trip to `"other"`; round-trip preserves
    case-sensitivity for non-empty trimmed values;
  - duplicate `Create` rejection with two scenarios: same-format
    explicit collision AND canonicalized-format collision (`Format: "   "`
    against an existing `Format: ""` row, both canonicalize to
    `"other"` — pinning that the partial UNIQUE index correctly enforces
    the canonicalized form, not the raw value);
  - `UpsertByBookSourceFormat` idempotency: first call inserts; second
    call with same canonical key returns the SAME id; the stored
    `IsPhysical`/`ExternalID`/`CreatedAt` are NOT updated (verified by
    re-fetching via `ListByBookID` and full-field comparison) — pinning
    the "edition identity is fixed at first write" contract;
  - `UpsertByBookSourceFormat` canonicalization equivalence: `Format=""`,
    `Format="   "`, and `Format="other"` all resolve to the same id;
  - dedicated upsert exercise with raw-SQL `external_id IS NULL` probe:
    first call writes NULL; second call with a different non-empty
    `ExternalID` returns the SAME id; the raw probe confirms the column
    remained NULL — proving the second upsert did NOT issue an UPDATE
    (the Go-field comparison alone would not catch a regression that
    wrote a non-empty string and then read it back through the existing
    sql.NullString → "" coercion for the original first-write empty
    value);
  - `ListByBookID` ordering: three editions inserted with deterministic
    `CreatedAt` plus one NULL-`created_at` row inserted via raw SQL
    (the repo always stamps `CreatedAt` so a NULL row cannot be
    produced via the repo path). The NULL row must sort FIRST under
    `NULLS FIRST` — this assertion is the test that catches the
    Postgres NULL-ordering bug fixed in this session; a regression that
    drops `NULLS FIRST` would fail on Postgres only;
  - `DeleteByBookAndSource` deletes only matching rows; surviving rows
    on the same book under other sources are re-verified via
    `ListByBookID`; missing-source pair returns 0 rows with nil error;
  - Upsert+Delete+Re-upsert exercise: after deleting the calibre row,
    a re-Upsert with the same `(book, source)` key creates a NEW row
    with a different id (not the deleted id). The exercise is
    documented as load-bearing on test ordering: it runs AFTER several
    later inserts so `calibreID` is no longer the highest rowid; SQLite
    without AUTOINCREMENT would otherwise re-use a just-freed
    `max(rowid)+1` on the next insert and the assertion would fail;
  - decoy isolation: a non-contract decoy book + decoy edition created
    outside the contract source prefix survives every contract
    `Delete`, is not present in any contract `ListByBookID`, and is
    explicitly cleaned up by the helper (the docstring claims to clean
    the tables — and now actually does).
- Updated the protected Postgres migration-up / repository-contract CI
  regex in `scripts/workflow-contracts.test.sh` (all 42 fixture
  occurrences) and in `.github/workflows/ci.yml` (single occurrence at
  the contract-test regex) so live Postgres CI runs
  `TestEditionsRepositoryContract` alongside the existing thirteen
  contracts.
- Updated `CHANGELOG.md` to call out the new dual-DB contract slice and
  the removal of the corresponding `INSERT OR IGNORE` SQLite-only
  allowlist entry, the swap from `LastInsertId` to `RETURNING id` on
  `EditionsRepository.Create` (lib/pq does not support `LastInsertId`),
  the portable `ON CONFLICT DO NOTHING` construct (Postgres expression-
  index inference and SQLite partial-index recognition both work
  against the migration 022 / Postgres baseline 027 unique index), the
  `NULLS FIRST` portability fix, and the distinctive rigor checks
  (validation rejection of empty/whitespace-only SourceID, canonicalized-
  format duplicate-Create collision, "edition identity is fixed at first
  write" pin, raw-SQL `is_physical` value probes, raw-SQL `external_id
IS NULL` probes after upsert, Upsert+Delete+Re-upsert path).

## Adversarial review loop

First adversarial reviewer pass found ~13 actionable items across five
severities (one Critical, four Major, six Minor, two Nit). All were
applied this iteration with one consolidation (M2 was folded into C1
because the docstring drift was downstream of the SQL bug):

- **C1 (Critical)**: `ListByBookID` ORDER BY changed from
  `ORDER BY created_at ASC, id ASC` to
  `ORDER BY created_at ASC NULLS FIRST, id ASC`. The original form was
  silently broken on Postgres (NULLs sort last) and the contract test's
  "NULL created_at sorts first" assertion would have failed on the
  Postgres CI run. The new form is portable across SQLite ≥ 3.30 and
  every supported Postgres.
- **M2**: Docstring updated to mention `NULLS FIRST` and dialect
  portability (bundled with the C1 fix).
- **M3**: Extended `assertEditionFieldsByID` to also compare
  `SourceID`, `BookID`, and `CreatedAt` (nil-first check then
  `Time.UnixMilli()` equality). All three call sites pre-populate the
  new expected values.
- **M4**: Added `assertEditionIsPhysicalIs(t, db, id, want int64)`
  raw-SQL probe; called after the false (→ 0) and true (→ 1) Create
  branches to pin the boolean encoding for INTEGER (SQLite) / BIGINT
  (Postgres) columns. Probe scan target is `int64`, which works for
  both dialects.
- **M5**: Added second duplicate-Create assertion targeting the
  canonicalized-format collision: `Format: "   "` against an existing
  `Format: ""` row, both canonicalize to `"other"`. The assertion
  verifies both `err != nil` and `id == 0`. The original same-format
  assertion was also extended to verify `id == 0`.
- **Mi5**: Added a dedicated upsert exercise with raw-SQL
  `external_id IS NULL` probes to pin "second upsert does not mutate
  the column on the NULL branch". The exercise was added rather than
  retrofitted because the existing first upsert uses a non-empty
  `ExternalID`.
- **Mi6**: Added Upsert+Delete+Re-upsert exercise; after deleting the
  calibre row, the same `(book, source, canonical-format)` key
  re-Upserts to a NEW id, proving the deleted id is not re-used.
- **Mi1, Mi2, Mi3, Mi4**: Style/convention fixes — `ExternalID`
  trim-aware nullable-binding comment, `findEditionByID` parameter
  order (ctx now follows t directly), cleanup DELETE consolidation,
  whitespace-only ExternalID NULL→empty round-trip read-back.

Second adversarial reviewer pass verified all first-pass fixes landed
correctly and surfaced one low-severity lock-in concern:

- **Lock-in (Minor)**: Added a load-bearing comment on the
  Upsert+Delete+Re-upsert exercise documenting that the
  `recreatedID != calibreID` assertion depends on test ordering. The
  exercise runs AFTER several later inserts (canonical-format
  collisions, upsert NULL probes, NULL `created_at` row, decoy), so
  `calibreID` is no longer the highest rowid. SQLite without
  AUTOINCREMENT would otherwise re-use a just-freed `max(rowid)+1` on
  the next insert and the assertion would fail. Postgres IDENTITY
  columns never re-use ids. Reordering this block earlier would break
  the SQLite path.

Judgment calls in this session:

- For **C1**, `NULLS FIRST` was preferred over flipping the production
  SQL to write a sentinel non-NULL `created_at` value at insert time.
  The latter would require a migration to backfill legacy NULL rows;
  the former requires zero schema changes and is standard SQL.
- For **M3**, the helper signature was extended (rather than introducing
  a struct-comparison helper) because only three call sites exist and
  the existing shape (caller passes id-to-find + expected scalars) is
  preserved.
- For **M5**, the second duplicate-Create assertion targets the existing
  emptyFmt row (which Create on the same `(book, source)` key with
  `Format: ""` already populated). This pins the canonicalization-driven
  collision rather than a new-key insertion that would succeed.
- For **Mi5**, a NEW upsert exercise was added rather than rewriting the
  existing one. The existing first-call upsert uses a non-empty
  `ExternalID`, so retrofitting a NULL probe would require flipping the
  existing assertion's polarity. Adding a dedicated exercise preserves
  the existing coverage and pins the NULL-branch behavior cleanly.
- For **Mi6**, the recreated edition uses a deterministic
  `CreatedAt=1_700_000_001_500` to keep the assertion's ordering
  prediction stable.

## Verification

Re-run after the adversarial review fixes were applied:

- `gofmt -l internal/db/editions.go internal/db/editions_contract_test.go internal/db/sqlite_only_query_contract_test.go`
  — clean (no files reported).
- `goimports -l internal/db/editions.go internal/db/editions_contract_test.go`
  — clean.
- `go vet ./internal/db/...` — clean.
- `go build ./...` — clean.
- `go test -tags fts5 ./internal/db/ -run TestEditionsRepositoryContract -count=3 -v`
  — SQLite path PASS on every iteration; Postgres path SKIP locally
  without `LIT_LEDGER_TEST_POSTGRES_DSN`.
- `go test -tags fts5 ./internal/db/ -run TestNoNewSQLiteOnlyRepositorySQL -count=1`
  — PASS. Allowlist entry removal does not leave any straggling
  `INSERT OR IGNORE` literal in production code.
- `go test -tags fts5 ./internal/db/ -count=1` — `ok` in ~9s. Full
  `internal/db` suite passes, including the `editions_write_contract_test.go`
  repo-walk AST contract (the new dialect-rewritten string literals
  still match `INSERT INTO editions\b` for the allowed file).
- `bash scripts/workflow-contracts.test.sh` — `PASS: workflow contracts`;
  all 42 fixture occurrences of the contract-test regex match
  `.github/workflows/ci.yml` and include
  `TestEditionsRepositoryContract`.

## Out of scope / deferred

- Remaining unconverted repositories (`books`, `source_configs`,
  `calibre`, `enrichment_jobs`, `user_content`, `mega_backup`, `sync`,
  `metadata`, `backup`, `books_enrichment_filter`) — Phase 3 work
  continues to track these against the per-slice plan;
  `internal/db/sqlite_only_query_contract_test.go` freezes their known
  SQLite-only debt.
- Postgres FTS5 → tsvector / trgm parity for catalog search — a larger
  search-strategy migration is still open.
- Service-layer contract harness (repositories now have dual-DB
  coverage through fourteen slices; the service layer that composes
  them does not yet).
- The remaining `COLLATE NOCASE`, `MAX(...)`-as-`GREATEST`, and
  `json_group_array` SQLite-only allowlist entries belong to
  `books.go`, `books_enrichment_filter.go`, `calibre.go`, and
  `source_configs.go`; the `editions.go` entry was the only one cleared
  this session.

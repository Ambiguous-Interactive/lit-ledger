# Session 045 - Metadata Repository Postgres Contract (Slice 22)

## Scope

Closed the Phase 3 Postgres/database portability gap for
`internal/db/metadata.go` by adding the twenty-second dual-database
repository contract slice. After this session the `MetadataRepository`
file is dual-DB clean — every SQL statement (including the
`ReplaceSourcesByBookID` prepared-statement loop) is routed through
the selected dialect, both `CreateSource` and `CreateIdentifier` use
portable `INSERT ... RETURNING id`, and
`TestMetadataRepositoryContract` exercises the lifecycle of both
`metadata_sources` and `identifiers` plus the `ON DELETE CASCADE`
relationship from `books` on both SQLite locally and the CI-provisioned
Postgres service.

## Completed

### Source conversion (`internal/db/metadata.go`)

- Routed every SQL statement through
  `r.db.Dialect().RewritePlaceholders(...)`:
  - `CreateSource` INSERT (with portable `RETURNING id`).
  - `GetSourcesByBookID` SELECT.
  - `DeleteSourcesByBookID` DELETE.
  - `ReplaceSourcesByBookID` inner DELETE AND the prepared INSERT
    SQL string — the prepared statement's SQL is rewritten BEFORE
    `tx.PrepareContext`, so this is the harness's first contract
    that exercises dialect-aware prepared statements.
  - `GetIdentifiersByBookID` SELECT.
  - `CreateIdentifier` INSERT (with portable `RETURNING id`).
  - `GetIdentifierByTypeAndValue` SELECT.

  Each routed statement carries the standard `#nosec G701` comment
  matching the `import_history.go` style.

- Replaced `result.LastInsertId()` in both `CreateSource` and
  `CreateIdentifier` with portable `INSERT ... RETURNING id` via
  `QueryRowContext(...).Scan(&id)` because `lib/pq` does not implement
  `LastInsertId`.

- Gated `tx.PrepareContext`, the loop body, and `defer stmt.Close()`
  in `ReplaceSourcesByBookID` behind `if len(sources) > 0`. The inner
  DELETE and the outer `tx.Commit()` still run unconditionally so the
  empty-slice path correctly wipes all of the book's rows without
  preparing an unused statement.

- Preserved the `nullString` wrapping on `ExternalID` and `RawData` in
  both the single Create and the Replace prepared loop, and all error
  wrapping.

### Contract test (`internal/db/metadata_contract_test.go`, new)

`TestMetadataRepositoryContract` runs through `runRepositoryContract(t,
metadataContractSlug, ...)` so SQLite executes locally and Postgres
runs when `LIT_LEDGER_TEST_POSTGRES_DSN` is set.

**Cleanup discipline:** `cleanMetadataContractTables` invokes
`assertRepositoryContractPostgresIsolation` FIRST, then deletes
`books` rows matching `metadataContractBookTitlePrefix = "Contract
Metadata Book "` so `ON DELETE CASCADE` removes dependent
`metadata_sources` and `identifiers` rows. Called both before and after
the test body via `t.Cleanup`.

`createMetadataContractBook(t, database, suffix)` helper inserts a book
with the contract-prefixed title and returns the new id via the same
cross-dialect `INSERT INTO books ... RETURNING id` shape used in
`createEmbeddingBook`.

**`MetadataSource` lifecycle:**

- `GetSourcesByBookID(missingBookID = -1)` returns empty slice + nil
  error.
- `CreateSource` happy path with populated `ExternalID` / `RawData`
  plus paired raw probes (`assertMetadataSourceExternalIDIsNULL` /
  `...NotNULL` and `assertMetadataSourceRawDataIsNULL` / `...NotNULL`)
  shaped as
  `SELECT CASE WHEN <col> IS NULL THEN 1 ELSE 0 END FROM metadata_sources WHERE id = ?`
  — dialect-portable integer return.
- `CreateSource` with empty `ExternalID` AND empty `RawData` writing
  SQL NULL on disk per `nullString("") = nil`, pinned by both IS NULL
  probes. The Go read path normalizes NULL into `""` via
  `sql.NullString.String`, so a regression that wrote `""` instead of
  NULL would still pass a Go-level equality check — only the raw probes
  catch it. Includes `nullable.ID == nullableID` assertion after the
  `RETURNING id` scan.
- `GetSourcesByBookID(alpha)` returns sources ordered by `id` ASC with
  strictly-ascending ids.
- Cross-book isolation: a source created on book `beta` does NOT leak
  into `GetSourcesByBookID(alpha)`.
- Duplicate `Source` allowed on the same `book_id` with different
  `ExternalID`s (no UNIQUE constraint on `metadata_sources`).
- `ReplaceSourcesByBookID` happy path replacing 3 alpha sources with
  3 new entries — one of which has empty `ExternalID` AND empty
  `RawData` so the prepared-loop `nullString` wiring is pinned by raw
  NULL probes on disk. `assertMetadataSourceFields` is called on
  EVERY replacement row (not just `Source`), pinning `ExternalID`,
  `RawData`, and `FetchedAt`. Beta's row untouched.
- Empty-slice `ReplaceSourcesByBookID(alpha, [])` deletes all of
  alpha's sources; re-fetch returns empty + nil error; beta still
  intact.
- **Empty-prior + non-empty-new Replace** path exercised (insert-only
  path): replace a known-empty alpha with a 2-row slice, assert
  field-equality on every row, then collapse alpha back to empty
  before the rollback test. Pins a regression that conditionally
  skipped the inner DELETE on empty-prior or skipped the prepared
  insert block on empty-new.
- `ReplaceSourcesByBookID` transaction-rollback contract with a
  seeded `isbndb` row in alpha plus a 2-element slice containing a
  valid `google` entry and a CHECK-violating `not_in_check` entry.
  Expects non-nil error; re-fetches alpha and asserts
  `len == 1 && Source == "isbndb" && ExternalID == "seed"` survives
  (proves both the inner DELETE and the valid INSERT rolled back).
  Then re-fetches beta and asserts
  `len == 1 && Source == "manual" && ExternalID == "beta-ext"`
  survives — pinning the cross-book contract on the failure path so
  a regression that DELETE'd from a wider scope and rolled back would
  still be caught.
- `DeleteSourcesByBookID(alpha)` happy path pre-seeds alpha with
  `>= 2` rows and asserts the pre-condition count (pins that Delete
  actually wiped multiple rows, not zero), then asserts re-fetch is
  empty.
- `DeleteSourcesByBookID(missingBookID = -1)` returns nil error per
  the documented no-`ErrNotFound` behavior.

**`Identifier` lifecycle:**

- `GetIdentifierByTypeAndValue("isbn13",
metadataContractMissingIdentifierValue)` returns `nil, ErrNotFound`.
- `GetIdentifiersByBookID(missingBookID = -1)` returns empty slice +
  nil error.
- `CreateIdentifier` happy path with `ident.ID == returnedID` pinned
  for all four call sites (`identAlpha`, `identBeta`,
  `identBetaSameValue`, `identAlphaSameValue`).
- `CreateIdentifier` rejecting a duplicate `(book_id, type, value)`
  UNIQUE collision with `collider.ID == 0` pinning the "Create is not
  an upsert" contract.
- Same `value` accepted on a different `book_id` proving the UNIQUE
  is composite, not `(type, value)`.
- `GetIdentifierByTypeAndValue` deterministic per-book lookup driven
  by distinct values across alpha and beta.
- `GetIdentifiersByBookID(alpha)` ordered by id ASC with full field
  round-trip via `assertIdentifierFields`.

**CASCADE sub-test:**

- Creates a fresh `cascade` book with one `MetadataSource` and one
  `Identifier`.
- Sanity-checks both child reads return populated rows.
- Runs a dialect-routed `DELETE FROM books WHERE id = ?` via the
  test's own `database.Writer().ExecContext` with
  `RewritePlaceholders` and a `#nosec G701` annotation.
- Re-asserts both `GetSourcesByBookID(cascadeID)` and
  `GetIdentifiersByBookID(cascadeID)` return empty slices, pinning
  that `ON DELETE CASCADE` actually fires for both child tables on
  both dialects (not just in cleanup).

## Quality bar

- `gofmt -l internal/db/metadata.go internal/db/metadata_contract_test.go`
  → empty.
- `go vet ./...` → empty.
- `go test ./internal/db/ -run TestMetadataRepositoryContract -count=1 -v`
  → SQLite PASS; Postgres SKIP (no DSN locally).
- `go test ./internal/db/ -count=1` → full package suite PASS
  (no regression in pre-existing `TestMetadataRepository_*` tests).
- `go test ./internal/db/ -run TestNoNewSQLiteOnlyRepositorySQL -count=1`
  → PASS (no allowlist edits needed; `metadata_sources` and
  `identifiers` SQL is fully portable).

## Adversarial review

Two adversarial review rounds were run. The round-1 reviewer surfaced
12 findings (2 IMPORTANT, 10 NIT). Ten were applied:

1. **IMPORTANT** — Replace happy path now includes an empty-fields
   entry and calls `assertMetadataSourceFields` on every row plus
   paired raw NULL probes — pins the prepared-loop `nullString`
   wiring (the highest-risk separate-SQL-string conversion in this
   slice).
2. **IMPORTANT** — Empty-prior + non-empty-new Replace path added
   between the empty-replace test and the rollback test, with state
   reset to empty before the rollback test begins.
3. Added `nullable.ID == nullableID` assertion after `CreateSource`
   on the empty-fields row.
4. Captured returned ids for `identBeta`, `identBetaSameValue`, and
   `identAlphaSameValue`; `ident.ID == returnedID` and `> 0` asserted
   for each.
5. Dropped the no-op `wantNullable` mutation.
6. Beta re-fetched after the rollback failure asserting
   `Source == "manual" && ExternalID == "beta-ext"` — pins the
   cross-book contract on the failure path.
7. Added `metadataContractMissingIdentifierValue = "contract-missing-value"`
   const, replacing the ad-hoc literal.
8. Pre-seeded an extra source before `DeleteSourcesByBookID(alpha)`
   and asserted `len >= 2` pre-condition.
9. **Production** — gated `tx.PrepareContext`, the loop body, and
   `defer stmt.Close()` behind `if len(sources) > 0` in
   `ReplaceSourcesByBookID`.
10. Added explicit CASCADE sub-test creating a fresh book with both
    child rows, running `DELETE FROM books WHERE id = ?`, and asserting
    both child reads return empty.

Findings 10 (`err == sql.ErrNoRows` style) and 12 (cosmetic comment
grammar) were intentionally skipped — finding 10 matches the
gold-standard project style in `internal/db/import_history.go:92` and
finding 12 was below the cost of an incidental edit.

The round-2 reviewer verified each applied fix at the exact file:line,
verified `if len(sources) > 0` correctness (DELETE still
unconditional, Commit still unconditional, defer never invokes on a
nil stmt), confirmed the prepared-loop `nullString` flow, ran the full
tool suite, probed test ordering / cross-contamination, and approved
with zero remaining issues. Consensus reached.

## Files

- Modified: `internal/db/metadata.go`
- New: `internal/db/metadata_contract_test.go`
- Updated: `PLAN.md` (Phase 3 implementation list, converted-slices
  paragraph, and harness narrative)

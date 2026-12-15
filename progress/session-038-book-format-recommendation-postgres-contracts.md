# Session 038 - Book Format and Recommendation Postgres Contracts

## Scope

Continued Phase 3 Postgres/database portability work by expanding the
dual-database repository contract harness to the eleventh and twelfth
slices: `BookFormatRepository` and `RecommendationRepository`.
`RecommendationRepository` previously relied on `result.LastInsertId()`,
which is unsupported by the Postgres driver path; converting it required
swapping to portable `INSERT ... RETURNING id`. `BookFormatRepository`'s
`Replace` method is the first slice in the harness to drive a multi-statement
transaction (DELETE followed by a prepared bulk INSERT), so this session
validates that prepared statements work through the dialect placeholder
rewriter when the SQL template is rewritten before `tx.PrepareContext`.

## Completed

- Updated `PLAN.md` to mention the eleventh and twelfth dual-DB repository
  contract slices, extended the converted-repository list to include
  `BookFormatRepository` and `RecommendationRepository`, extended the
  reusable harness coverage note (book format + recommendation), and
  extended the Tests subsection at the bottom to describe the new
  contracts' distinctive exercises (transaction-rollback on duplicate
  format input, atomic-swap regression check, baseline-delta isolation,
  documented zero-rows-affected behavior).
- Converted `BookFormatRepository` SQL to route through the dialect
  placeholder rewriter for every statement (`Replace`'s DELETE inside the
  transaction, `Replace`'s prepared bulk INSERT template fed to
  `tx.PrepareContext`, `ListByBook`, and `GetByBookAndFormat`). The
  rewrite happens on the SQL **template** before `tx.PrepareContext` so
  the prepared statement still works on Postgres. Added `//#nosec G701`
  comments on the rewritten call sites matching the established pattern.
- Converted `RecommendationRepository` SQL to route through the dialect
  placeholder rewriter for every statement (Create, GetByID, ListByBookID,
  ListRecent, Dismiss, DeleteByBookID, DeleteByBookIDAndSource). The
  dynamic `ListByBookID` calls `RewritePlaceholders` after the
  `includeDismissed` branch finishes appending `AND dismissed = 0` and the
  `ORDER BY ... LIMIT 100` suffix, so the single `?` (book_id) is
  rewritten exactly once. The dynamic `ListRecent` calls
  `RewritePlaceholders` on both `countQuery` and `listQuery` AFTER all
  concatenation, so each path gets independent `$N` numbering. `Create`
  now uses portable `INSERT ... RETURNING id` via
  `QueryRowContext(...).Scan(&id)`.
- Added `TestBookFormatRepositoryContract` on the shared SQLite/Postgres
  repository harness covering:
  - `ListByBook(missing)` returns an empty slice + nil error;
  - `GetByBookAndFormat(missing, "epub")` returns `ErrNotFound`;
  - `Replace` with three out-of-order formats (pdf, cbz, epub) verifies
    the alphabetical `ORDER BY format ASC` contract is enforced by the
    repository, not by the caller;
  - the "0 means size unknown" sentinel + empty `RelativePath` round-trip
    survive field-by-field assertion;
  - `GetByBookAndFormat` round-trips matching rows; a missing-format
    lookup on an existing book returns `ErrNotFound` (distinct from the
    missing-book lookup);
  - `Replace` with a duplicate-format input errors AND leaves the prior
    state in place (transaction rollback contract verified by re-fetch);
  - `Replace` with a different set atomically swaps old → new, with an
    explicit assertion that new format IDs differ from the prior format
    IDs (so old rows must be deleted, not updated in place);
  - a non-contract decoy book + decoy format survives every `Replace` on
    the contract book (FK/set-membership isolation by book_id);
  - `Replace` with an empty `[]BookFormat` deletes all rows for a book
    and commits cleanly; the decoy still survives.
- Added `TestRecommendationRepositoryContract` on the shared harness
  covering:
  - `GetByID(missing)` returns `ErrNotFound`;
  - create three recommendations on two books (alphaLLM, alphaManual on
    bookAlpha; betaLLM on bookBeta) with varied `Confidence`, `Author`,
    `Reason`, `Source`, `GeneratedAt`, and `Dismissed`. `alphaManual` has
    empty `Author` and `Reason` so the `nullString` write +
    `sql.NullString` scan round-trip is exercised (a regression to NULL
    → "" or "" → " " would fail);
  - `GetByID` on each returns the populated row with all fields
    round-tripped;
  - `ListByBookID(bookAlpha, false)` returns only non-dismissed alpha
    rows ordered by confidence DESC;
  - `Dismiss(alphaLLM)` flips `dismissed`; `ListByBookID(bookAlpha, false)`
    no longer returns the dismissed row; `ListByBookID(bookAlpha, true)`
    still surfaces it (confidence-DESC order retained);
  - `Dismiss(missing)` returns `ErrNotFound`;
  - non-contract decoy book + decoy recommendation
    (`Source="seed.decoy.recommendation"`) drives `ListRecent`
    set-membership isolation; the pre-insert baseline total is captured
    so the contract delta is deterministic across reseeds;
  - `ListRecent(100, 0, "")` returns all non-dismissed contract rows +
    the decoy; the dismissed `alphaLLM` is excluded;
  - `ListRecent(100, 0, contract-manual-source)` returns only matching
    rows with the right IDs/fields;
  - `ListRecent(100, 0, "missing")` returns total=0 and an empty page;
  - `ListRecent(0, -1, "")` clamps to limit=20 / offset=0 (verified by
    counts);
  - `DeleteByBookIDAndSource(bookAlpha, llm)` removes only the llm rows
    on alpha (including the dismissed alphaLLM); alphaManual and betaLLM
    survive;
  - `DeleteByBookID(bookBeta)` removes the remaining beta row;
  - `DeleteByBookID(missing)` and `DeleteByBookIDAndSource(missing,
"missing")` return nil errors — the production methods don't return
    `ErrNotFound`, they just affect 0 rows (documented behavior).
- Updated the protected Postgres migration-up / repository-contract CI
  regex in `scripts/workflow-contracts.test.sh` (across all 42 fixtures)
  and in `.github/workflows/ci.yml` (single occurrence at line 412) so
  live Postgres CI runs `TestBookFormatRepositoryContract` and
  `TestRecommendationRepositoryContract` alongside the existing ten
  contracts.
- Updated `CHANGELOG.md` to call out the new dual-DB contract slices, the
  reason for swapping `LastInsertId` to `RETURNING id` on
  `RecommendationRepository.Create` (lib/pq does not support
  `LastInsertId`), and the distinctive rigor checks the new tests add
  (transaction-rollback on duplicate input, atomic-swap regression
  check, baseline-delta isolation).

## Adversarial review loop

One adversarial reviewer pass ran against the new code. The reviewer
surfaced seven tightening items spanning two categories:

Raw-SQL NULL probes (the contract distinguishes "0 stored verbatim" from
"NULL via nullString", but the read path resolves NULL into the Go
zero value via `sql.Null*` — so a regression that wrote NULL would still
pass a Go-level field comparison):

- Fix 1 (Major): `SizeBytes = 0` round-trip — added the
  `assertBookFormatSizeBytesNotNull` raw-SQL probe and called it on the
  cbz contract row, locking the production "0 is stored verbatim, not
  NULL" contract.
- Fix 2 (Major): empty `RelativePath` round-trip — added two raw-SQL
  probes (`assertBookFormatRelativePathIsNull` and
  `assertBookFormatRelativePathNotNull`) and called them on the cbz row
  (NULL branch via empty `RelativePath`) and the pdf row (non-NULL branch
  via stored relative path), pinning both branches of `nullString`.

Test-rigor tightenings:

- Fix 3 (Minor): `ListRecent(0, -1, "")` default clamp — replaced the
  loose `len(listedDefault) <= 20` upper bound with an exact
  `len(listedDefault) == baselineTotal + 2` page-length assertion, plus a
  cross-check that the default-clamped page equals the explicit
  `ListRecent(100, 0, "")` page-length, locking the equivalence under the
  contract.
- Fix 4 (Minor): `assertBookFormatFields` unconditional ID and
  `CreatedAt` checks — every persisted row now must have `got.ID > 0`
  and `!got.CreatedAt.Time.IsZero()` regardless of whether the caller
  populated `want.ID` / `want.CreatedAt`. The equality checks remain
  conditional on the caller having captured the DB-assigned values. Test
  call sites now capture IDs and `CreatedAt` from `ListByBook` into the
  `want` slice before the field-by-field assertion runs, so equality and
  presence both fire in a single shot.
- Fix 5 (Minor): stale `boolToInt` comment — updated the comment to
  describe the dual-dialect behavior (INTEGER in SQLite, BIGINT in
  Postgres; both accept the shared 0/1 idiom), matching the contract.
- Fix 6 (Minor): direct `GetByID` re-fetch after `Dismiss` — added a
  `repo.GetByID(ctx, alphaLLM.ID)` round-trip immediately after the
  `Dismiss(alphaLLM.ID)` call, asserting `Dismissed == true` plus the
  full field round-trip. This isolates the Dismiss → DB write from the
  `ListByBookID` query path; the existing `ListByBookID(..., true/false)`
  assertions remain as complementary checks.
- Fix 7 (Minor): cleanup helpers delete the decoy book — both
  `cleanBookFormatContractTables` and `cleanRecommendationContractTables`
  now delete the literal decoy title (`Seed Decoy Book Format Book` /
  `Seed Decoy Recommendation Book`) in addition to the contract-prefix
  matches. The decoy-title literal is captured as a const so the cleanup
  query and the seeder agree. Functionally this matters less than the
  contract-prefix delete (the harness disposes the whole DB at end of
  test), but the helper docstring claimed to clean the tables, so it
  should actually do so.

No reviewer items were deferred; all seven fixes were applied as
specified. One judgment call was made on Fix 4: the reviewer offered
two alternative shapes (capture IDs into `want` literals, or split into
a separate `assertBookFormatPersistedShape` helper). The first was
chosen because it keeps a single equality-and-presence assertion path,
which is what every other contract test in the harness uses; the second
shape would have split the contract surface across two helper functions
unnecessarily.

A third adversarial reviewer pass then ran after the first pass's
tightening landed. The reviewer surfaced one Minor item and three Nit
items, all applied this iteration with none deferred:

- Fix A (Minor): converted `err == sql.ErrNoRows` to
  `errors.Is(err, sql.ErrNoRows)` in
  `RecommendationRepository.GetByID` so the comparison matches the
  post-Session-038 style already established in `book_formats.go:133`
  and in `enrichment_jobs.go` / `source_configs.go`. Added the
  `"errors"` import.
- Fix B (Nit): added raw-SQL `author` and `reason` IS NULL / NOT NULL
  probes (`assertRecommendationAuthorIsNull`,
  `assertRecommendationAuthorNotNull`,
  `assertRecommendationReasonIsNull`,
  `assertRecommendationReasonNotNull`) mirroring the
  `assertBookFormatRelativePathIsNull` / `NotNull` shape — same nosec
  comment, same dialect-rewritten "SELECT col IS NULL FROM table WHERE
  id = ?" body, same `t.Helper()` form. Each helper takes
  `(t, database, id)`. Probes fire on `alphaManual` (IS NULL branch,
  written with `Author=""` / `Reason=""`) and on `alphaLLM` / `betaLLM`
  (NOT NULL branch, written with populated strings) immediately after
  the Create loop and again after the GetByID round-trip, pinning both
  branches of `nullString` on both columns from both write-path and
  read-path observation windows.
- Fix C (Nit): broadened the `boolToInt` docstring to name every
  shared boolean-shaped INTEGER/BIGINT column it serves
  (`recommendations.dismissed`, `notifications.is_read`,
  `user_content.contains_spoilers`) instead of singling out
  `dismissed`. The helper is shared across three repositories so
  naming only one was misleading.
- Fix D (Nit): eliminated the tautological ID/CreatedAt equality on
  list results in `book_formats_contract_test.go`. The list-result
  assertion now runs in presence-only mode (`want.ID == 0` and
  `want.CreatedAt` zero, so the equality branches of
  `assertBookFormatFields` are skipped while the unconditional
  `got.ID > 0` / `!got.CreatedAt.Time.IsZero()` checks still fire).
  Equality mode is then exercised against an _independent_
  `GetByBookAndFormat` read per row, with `want.ID = initialIDs[i]` /
  `want.CreatedAt = initialCreatedAt[i]` captured from a prior list
  read. Applied to all three places that previously had the tautology:
  the initial Replace block, the rolled-back-dup-Replace re-check, the
  updated-Replace block, and the decoy survival assertion. The
  `assertBookFormatFields` docstring now describes the two modes so a
  future reader understands why the helper conditionally fires the
  equality branch.

Judgment calls in this third pass:

- Fix D offered two shapes. Shape 2 (a single helper with conditional
  equality flags, which the first reviewer pass already adopted via
  the implicit `want.ID != 0` / `!want.CreatedAt.Time.IsZero()`
  conditionals) was kept and the call sites were rewired to leave
  `want.ID == 0` on list assertions and to populate `want.ID =
initialIDs[i]` only on independent GetByBookAndFormat assertions.
  This preserves the single-helper surface the rest of the suite uses
  while making the equality branches non-tautological at every call
  site. A docstring above `assertBookFormatFields` now documents the
  two modes explicitly so the conditional-shape design does not
  surprise a future reader.
- Fix B was wired to fire probes both immediately after the Create
  loop (pins the write-path NULL behavior) and again after the
  GetByID round-trip (pins that the read-path scan did not mutate the
  underlying column — defense in depth against a hypothetical future
  read-path that rewrites on scan).

## Verification

Re-run after the adversarial review fixes were applied:

- `gofmt -l internal/db/` — clean (no files reported).
- `go vet ./internal/db/...` — clean.
- `go build ./...` — clean.
- `go test -tags fts5 ./internal/db/ -run TestBookFormatRepositoryContract -count=1`
  — `ok github.com/Ambiguous-Interactive/lit-ledger/internal/db 0.035s`. SQLite path
  passes (Postgres path skipped locally without
  `LIT_LEDGER_TEST_POSTGRES_DSN`).
- `go test -tags fts5 ./internal/db/ -run TestRecommendationRepositoryContract -count=1`
  — `ok github.com/Ambiguous-Interactive/lit-ledger/internal/db 0.035s`. SQLite path
  passes; Postgres path skipped locally.
- `go test -tags fts5 ./internal/db/ -run TestNoNewSQLiteOnlyRepositorySQL -count=1`
  — `ok github.com/Ambiguous-Interactive/lit-ledger/internal/db 0.021s`. No new
  SQLite-only allowlist entries needed.
- `go test -tags fts5 ./internal/db/ -count=1` —
  `ok github.com/Ambiguous-Interactive/lit-ledger/internal/db 7.122s`. Full
  `internal/db` suite passes.
- `bash scripts/workflow-contracts.test.sh` — `PASS: workflow contracts`;
  all 42 fixture occurrences of the contract-test regex match
  `.github/workflows/ci.yml`.

## Out of scope / deferred

- Remaining unconverted repositories (`books`, `editions`, `loans`,
  `source_configs`, `calibre`, `enrichment_jobs`, `user_content`,
  `mega_backup`, `sync`, `metadata`, `backup`, `books_enrichment_filter`)
  — Phase 3 work continues to track these against the per-slice plan;
  `internal/db/sqlite_only_query_contract_test.go` freezes their known
  SQLite-only debt.
- Postgres FTS5 → tsvector / trgm parity for catalog search — a larger
  search-strategy migration is still open.
- Service-layer contract harness (repositories now have dual-DB coverage
  through twelve slices; the service layer that composes them does not
  yet).
- A future cleanup of the `boolToInt` helper (currently lives in
  `recommendations.go`) — intentionally left in place this session to
  avoid an unrelated refactor.

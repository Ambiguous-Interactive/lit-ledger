# Session 039 - Loan Repository Postgres Contract

## Scope

Continued Phase 3 Postgres/database portability work by expanding the
dual-database repository contract harness to the thirteenth slice:
`LoanRepository`. `LoanRepository` previously relied on
`result.LastInsertId()`, which is unsupported by the Postgres driver
path; converting it required swapping to portable
`INSERT ... RETURNING id`. The loans surface introduces the first slice
with a read-only snapshot transaction (`ListActive` reads count + page
under `sql.TxOptions{ReadOnly: true}`), a three-way `Return` sentinel
contract (`ErrAlreadyReturned` vs `ErrNotFound` vs success), and two
nullable timestamp columns (`expected_return_date`, `actual_return_date`)
routed through the shared `nullUnixTime` helper.

## Completed

- Updated `PLAN.md` to add the thirteenth dual-DB repository contract
  slice under Phase 3 implementation, extended the converted-repository
  list to include `LoanRepository`, extended the reusable harness
  coverage note, and extended the Tests subsection to describe the new
  contract's distinctive exercises (read-only snapshot transaction
  preserved across rewrites, three-way `Return` sentinel contract,
  active-only listing with baseline-delta isolation, and the
  no-overwrite-on-already-returned re-fetch).
- Converted `LoanRepository` SQL to route through the dialect placeholder
  rewriter for every statement (`Create`, `GetByID`, `ListByContact`,
  `ListActive`'s count + page queries inside the read-only TX, `Return`'s
  UPDATE + EXISTS probe). `Create` now uses portable
  `INSERT ... RETURNING id` via `QueryRowContext(...).Scan(&id)`.
  `GetByID` uses `errors.Is(err, sql.ErrNoRows)` instead of `==`. Added
  the `errors` import. Added `//#nosec G701` comments on the rewritten
  call sites matching the established pattern. Extended the
  `ListByContact` docstring to mention `ORDER BY date_out DESC` and
  clarified the `Return` existence-probe comment to mention dialect
  routing.
- Added `TestLoanRepositoryContract` on the shared SQLite/Postgres
  repository contract harness covering:
  - `GetByID(missing) → ErrNotFound`;
  - five-loan create across two contract contacts × two contract
    book_instances with mixed nullable timestamps and one empty `Notes`
    field (exercising the `nullString` write branch + `sql.NullString`
    scan round-trip);
  - raw-SQL probes pin write-side NULL behavior for
    `expected_return_date`, `actual_return_date`, and `notes`. Both
    branches (IS NULL and NOT NULL) are probed both after the Create
    loop and after a read-path GetByID round-trip — a regression that
    rewrote on scan would be caught even though the production read
    path never writes;
  - full-field `assertLoanFields` round-trip including `*models.UnixTime`
    pointer fields compared via nil-first then UnixMilli equality, with
    no timezone drift (all UnixTime values constructed via
    `models.FromUnixMilli` which forces UTC);
  - `ListByContact(contractContact)` returns only that contact's loans
    in `date_out DESC` order;
  - decoy contact + decoy loan validates set-membership isolation: the
    decoy is never in a contract-contact list and the contract loans are
    never in the decoy-contact list;
  - `ListByContact(-1)` (non-existent contact ID) returns `len == 0` and
    `err == nil`, pinning the empty-slice contract;
  - `ListActive` baseline-delta accounting: baseline captured before
    contract inserts; total goes from `baselineTotal` to `baselineTotal+3`
    after three active contract loans and one returned contract loan are
    inserted; `date_out DESC` ordering verified for the contract slice;
  - `ListActive` offset arithmetic uses the documented harness invariant
    (fresh DB per slice, decoy is the sole pre-contract active loan, decoy
    `date_out=1_700_000_001_000` sorts above every contract date_out under
    DESC); the assumption is explicitly commented so a future migration
    that seeds an active loan triggers a re-write rather than a silent
    test pass;
  - `ListActive(-1, -1)` clamp: limit ≤ 0 → 20, offset < 0 → 0; total =
    baseline+3; contract count = 3; page length cross-checked against the
    earlier `ListActive(100, 0)` page to lock equivalence under the
    contract (with a comment documenting that the cross-check assumes
    baseline+3 < 20);
  - `ListActive(2000, 0)` clamp: limit > 1000 → 1000; page length
    asserted to equal totalMax (no truncation under the 1000-cap since
    total << 1000), pinning that the clamp actually fires;
  - `Return(activeLoan, returnDate)` success: GetByID round-trips the
    new `actual_return_date`; `ListActive` total drops by 1 after Return;
    raw-SQL probes confirm `expected_return_date` / `notes` were
    untouched and `actual_return_date` is now NOT NULL — pinning the
    "Return UPDATE only touches actual_return_date" contract;
  - `Return(alreadyReturnedLoan, returnDate)` returns `ErrAlreadyReturned`
    via the EXISTS probe; the persisted `actual_return_date` is
    re-fetched via `GetByID` and asserted unchanged (1_700_000_000_700 for
    alphaOne, 1_700_000_000_600 for betaReturned). This pins the
    `WHERE ... AND actual_return_date IS NULL` no-overwrite guarantee
    against a regression that drops the predicate;
  - `Return(missingLoan, returnDate)` returns `ErrNotFound` via the
    EXISTS probe;
  - cleanup deletes contract loans, contract book_instances, contract
    editions, contract books, contract contacts, AND the decoy
    contact/instance/edition/book/loan in FK-aware order (loans first
    because of `ON DELETE RESTRICT` on `loans.contact_id → contacts.id`).
- Updated the protected Postgres migration-up / repository-contract CI
  regex in `scripts/workflow-contracts.test.sh` (all 42 fixture
  occurrences) and in `.github/workflows/ci.yml` (single occurrence at
  the contract-test regex) so live Postgres CI runs
  `TestLoanRepositoryContract` alongside the existing twelve contracts.
- Updated `CHANGELOG.md` to call out the new dual-DB contract slice, the
  reason for swapping `LastInsertId` to `RETURNING id` on
  `LoanRepository.Create` (lib/pq does not support `LastInsertId`),
  dialect-aware `LIMIT`/`OFFSET` placeholder rewriting on the paginated
  `ListActive` count + page queries inside the read-only TX, and the
  distinctive rigor checks (raw-SQL NULL probes for both branches of
  `nullUnixTime`/`nullString`, baseline-delta isolation across
  `ListActive`, three-way `Return` sentinel contract distinguishing
  `ErrAlreadyReturned` vs `ErrNotFound`).

## Adversarial review loop

First adversarial reviewer pass found 10 actionable items across five
severities (zero Critical, three Major, four Minor, three Nit). All ten
were applied this iteration:

- **M1**: After each `Return(...) → ErrAlreadyReturned` call, the test
  now calls `GetByID` and asserts the persisted `actual_return_date`
  equals its original value. This pins the
  `WHERE ... AND actual_return_date IS NULL` no-overwrite guarantee
  against a regression that drops the predicate.
- **M2**: Added `repo.ListByContact(ctx, -1)` probe to pin the
  empty-slice contract for a non-existent contact ID (returns
  `len == 0`, `err == nil`).
- **M3**: Added a comment block above the `ListActive(100, baselineTotal+1)`
  arithmetic explaining the harness invariants the offset depends on
  (fresh DB per slice, decoy is the sole pre-contract active loan,
  decoy `date_out` sorts above every contract date_out under DESC) and
  prescribing the rewrite path if a future migration seeds an active
  loan.
- **m1**: After the successful `Return(alphaOne, ...)`, added three raw-SQL
  probes (`assertLoanExpectedReturnNotNull`, `assertLoanNotesNotNull`,
  `assertLoanActualReturnNotNull`) to pin "Return UPDATE only touches
  actual_return_date".
- **m2**: Removed unreachable `wantPageTwoLen` defensive branch; the
  static invariant `baselineTotal ≥ 1` (the decoy is always inserted
  before contract rows) is now expressed as a direct
  `if len(pageTwo) != 2` assertion plus a comment.
- **m3**: After `ListActive(2000, 0)`, added filtering for contract rows
  with `len(contractRowsInClampedMax) == 3` and the proof-of-non-
  truncation `len(clampedMax) == totalMax` to pin the 1000-cap clamp
  actually fires.
- **m4**: Added the `len(clampedDefault) != len(listed)` cross-check
  between `ListActive(-1, -1)` and the earlier `ListActive(100, 0)` page
  to lock default-clamp equivalence; the brittleness when total exceeds
  20 is documented.
- **n1**: Changed `1` Go-int literals to `int64(1)` for bool-shaped
  BIGINT columns (`is_physical`, `is_active`) to match the convention
  established by `editions_contract_test.go`.
- **n3**: Clarified the existence-probe comment in `loans.go` to
  describe portability and dialect rewriter routing.
- **n5**: Extended the `ListByContact` docstring to mention
  `ORDER BY date_out DESC` (newest loans first).

Second adversarial reviewer pass verified all ten first-pass fixes
landed correctly and surfaced two low-severity lock-in concerns:

- **Lock-in (Nit)**: Added a load-bearing comment on the
  `ListActive(-1, -1)` cross-check explaining that the
  `len(clampedDefault) != len(listed)` equivalence assumes `baseline+3 < 20`;
  a future test that grows the active-loan set past the default clamp
  needs to rewrite the cross-check.

Judgment calls in this session:

- For **M1**, the GetByID re-check was placed immediately after its
  corresponding `Return(...) → ErrAlreadyReturned` assertion (one block
  per loan) rather than batching at the end. A failure now pinpoints
  which loan's `actual_return_date` got overwritten.
- For **M2**, the empty-result probe was placed inline with sibling
  `ListByContact` blocks (immediately after the decoy `ListByContact`)
  rather than appended later. Cohesion over chronological ordering.
- For **m1**, the existing raw-SQL helpers were re-used (rather than
  re-asserting via `GetByID`) to match the pre-Return probe pattern.

## Verification

Re-run after the adversarial review fixes were applied:

- `gofmt -l internal/db/loans.go internal/db/loans_contract_test.go` —
  clean (no files reported).
- `goimports -l internal/db/loans.go internal/db/loans_contract_test.go`
  — clean.
- `go vet ./internal/db/...` — clean.
- `go build ./...` — clean.
- `go test -tags fts5 ./internal/db/ -run TestLoanRepositoryContract -count=3 -v`
  — SQLite path PASS on every iteration; Postgres path SKIP locally
  without `LIT_LEDGER_TEST_POSTGRES_DSN`.
- `go test -tags fts5 ./internal/db/ -run TestNoNewSQLiteOnlyRepositorySQL -count=1`
  — PASS. No new SQLite-only allowlist entries needed.
- `go test -tags fts5 ./internal/db/ -count=1` — `ok` in ~9s. Full
  `internal/db` suite passes.
- `bash scripts/workflow-contracts.test.sh` — `PASS: workflow contracts`;
  all 42 fixture occurrences of the contract-test regex match
  `.github/workflows/ci.yml` and include
  `TestLoanRepositoryContract`.

## Out of scope / deferred

- Remaining unconverted repositories (`books`, `source_configs`,
  `calibre`, `enrichment_jobs`, `user_content`, `mega_backup`, `sync`,
  `metadata`, `backup`, `books_enrichment_filter`) — Phase 3 work
  continues to track these against the per-slice plan;
  `internal/db/sqlite_only_query_contract_test.go` freezes their known
  SQLite-only debt.
- Postgres FTS5 → tsvector / trgm parity for catalog search — a larger
  search-strategy migration is still open.
- Service-layer contract harness (repositories now have dual-DB coverage
  through thirteen slices; the service layer that composes them does
  not yet).

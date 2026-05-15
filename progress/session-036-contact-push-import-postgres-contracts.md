# Session 036 - Contact, Push Subscription, and Import History Postgres Contracts

## Scope

Continued Phase 3 Postgres/database portability work by expanding the dual-database
repository contract harness to three more slices: `ContactRepository`,
`PushSubscriptionRepository`, and `ImportHistoryRepository`.

## Completed

- Updated `PLAN.md` to mention the sixth, seventh, and eighth dual-DB repository
  contract slices for `ContactRepository`, `PushSubscriptionRepository`, and
  `ImportHistoryRepository`.
- Updated the converted-repository list to include `ContactRepository`,
  `PushSubscriptionRepository`, and `ImportHistoryRepository`.
- Updated the initial dual-DB repository contract coverage notes (both in the
  implementation section and the Tests section) to mention the three new
  contract tests.
- Converted `ContactRepository`, `PushSubscriptionRepository`, and
  `ImportHistoryRepository` SQL to route through the dialect placeholder
  rewriter and to use portable `INSERT ... RETURNING id` instead of
  `result.LastInsertId()`.
- Added `TestContactRepositoryContract` on the shared SQLite/Postgres
  repository harness covering missing gets, create with all nullable fields
  populated, create with only Name, pagination across contract rows after a
  non-contract decoy, update including clearing a nullable field, missing-row
  update, delete, and delete-missing behavior.
- Added `TestPushSubscriptionRepositoryContract` covering missing endpoint
  lookup, create with and without UserAgent, list set-membership isolation
  against a non-contract decoy, delete by ID, delete-by-endpoint, and the
  delete-missing behavior. The test asserts set-membership rather than ORDER BY
  order because `Create` stamps `CreatedAt` via `models.Now()` and back-to-back
  inserts can land on the same millisecond.
- Added `TestImportHistoryRepositoryContract` covering missing gets, create
  with mixed nullable fields and record counts, deterministic
  `ORDER BY imported_at DESC` pagination after a non-contract decoy, update of
  status/errors/record_count, missing-row update, delete, and delete-missing
  behavior.
- Updated the protected Postgres migration-up/repository-contract CI regex and
  the 42 workflow contract fixtures so live Postgres CI runs the three new
  contracts (`TestContactRepositoryContract`,
  `TestPushSubscriptionRepositoryContract`,
  `TestImportHistoryRepositoryContract`).
- Updated `CHANGELOG.md` for the user-visible portability and CI coverage
  change and fixed the previous double-`and` typo in the CI regex
  enumeration.
- Preserved the broader open Phase 3 repository/service parity, search parity,
  and rolling deploy compatibility items.

## Validation

- `go build -tags fts5 ./...` passed.
- `go test -tags fts5 ./internal/db -run
'^(TestContactRepositoryContract|TestPushSubscriptionRepositoryContract|TestImportHistoryRepositoryContract|TestNoNewSQLiteOnlyRepositorySQL|TestAuthorRepositoryContract|TestTagRepositoryContract|TestCategoryRepositoryContract|TestConfigRepositoryContract|TestEmbeddingRepositoryContract)$' -count=1`
  passed locally; the Postgres subtests skip unless
  `LIT_LEDGER_TEST_POSTGRES_DSN` is set.
- `bash scripts/check-db-portability-policy.sh` passed.
- `bash scripts/workflow-contracts.test.sh` passed.

## Notes

- Live Postgres execution of the repository contract harness requires
  `LIT_LEDGER_TEST_POSTGRES_DSN` to point at a disposable database named
  `lit_ledger_test`; otherwise the Postgres subtests skip.
- The Loan table FK uses `ON DELETE RESTRICT` against `contacts(id)`, so the
  contact contract test deliberately does not create any loan rows referencing
  the contracts under test; cleanup only deletes contract contacts.
- `PushSubscription.Create` stamps `CreatedAt = models.Now()` before insert, so
  the contract test cannot pre-set the timestamp; the List assertion verifies
  set-membership of endpoints rather than ORDER BY ordering to avoid relying on
  same-millisecond tie-break behavior.

## Review Follow-up

- Import history contract now exercises the cleared-to-empty nullable
  round-trip by updating `third` to clear `Filename` and `Errors` to `""` and
  changing `Status` to `"superseded"`, then re-reading via `GetByID` and
  asserting structurally.
- Import history second-page pagination assertion now requires exactly
  `[third, decoy]` (length 2, ids in order) by capturing the decoy id, so any
  bug that drops or duplicates a row would fail rather than slip through.
- Push subscription contract now asserts post-delete survival of `gamma` via
  both `List` (filtered to contract rows) and `GetByEndpoint`, and confirms the
  alpha-by-id delete removed the row by asserting `GetByEndpoint(alpha)`
  returns `ErrNotFound`.
- All validations still pass (`gofmt`, `go vet`, the contract test suite with
  `-race`, the portability policy script, and the workflow contracts script).

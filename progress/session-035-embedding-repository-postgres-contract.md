# Session 035 - Embedding Repository Postgres Contract

## Scope

Continued Phase 3 Postgres/database portability work by expanding
dual-database repository contract coverage to `EmbeddingRepository`.

## Completed

- Updated `PLAN.md` to mention the fifth dual-DB repository contract slice for
  `EmbeddingRepository`.
- Updated the converted-repository list to include `EmbeddingRepository`.
- Updated the initial dual-DB repository contract coverage list to include
  `TestEmbeddingRepositoryContract`.
- Converted `EmbeddingRepository` SQL to route through the dialect placeholder
  rewriter.
- Added `TestEmbeddingRepositoryContract` on the shared SQLite/Postgres
  repository harness.
- Covered insert/update upsert behavior, get by book/model, model-scoped list
  isolation with a non-contract decoy row, count by model, delete, and
  missing-row behavior.
- Updated the protected Postgres migration-up/repository-contract CI regex and
  workflow contract fixtures so live Postgres CI runs the new embedding
  contract.
- Updated `CHANGELOG.md` for the user-visible portability and CI coverage
  change.
- Preserved the broader open Phase 3 repository/service parity, search parity,
  and rolling deploy compatibility items.

## Validation

- `go test -tags fts5 ./internal/db -run '^(TestEmbeddingRepositoryContract|TestNoNewSQLiteOnlyRepositorySQL)$' -count=1`
  passed locally; the Postgres subtest skips unless
  `LIT_LEDGER_TEST_POSTGRES_DSN` is set.
- `npx prettier --write -- progress/session-035-embedding-repository-postgres-contract.md`
  completed.

## Notes

- Live Postgres execution of the repository contract harness requires
  `LIT_LEDGER_TEST_POSTGRES_DSN` to point at a disposable database named
  `lit_ledger_test`; otherwise the Postgres subtest skips.

# Session 026 - Phase 3 Database Dialect Abstraction

**Date**: 2026-05-12
**Scope**: PLAN.md Phase 3 — database portability — "dialect layer" sub-item
plus the documentation-flavored "expand/contract migration rules" sub-item.

## Summary

Built the foundational database dialect abstraction that future Postgres work
will depend on. `internal/db/dialect/` now defines a `Dialect` interface with
SQLite and Postgres implementations covering placeholder syntax, identifier
quoting, time/boolean literals, and SQL feature flags. The `internal/db`
connection layer now has `NewDBWithDialect` (a dialect-aware constructor) and
imports the pgx driver under the same centralization contract that protects
the SQLite driver. Existing `NewDB(dbPath, readers)` is a thin SQLite-only
wrapper, so every existing call site keeps working unchanged.

This session deliberately did NOT:

- Port migrations 001–026 to Postgres (deferred — large task, requires live
  Postgres for verification).
- Refactor any repository SQL to consume the dialect helpers (deferred — also
  large, audited but unchanged).
- Replace FTS5 with Postgres full-text search (deferred — large; see ADR 0003).
- Add a dual-dialect repository contract test harness (deferred).

The work was validated with three rounds of adversarial review by independent
sub-agents. Round 1 flagged 13 issues across HIGH/MEDIUM/LOW severities;
round 2 confirmed all fixes landed with 5 LOW-severity nits remaining; the
final polish round addressed every nit. Final reviewers reported no
remaining issues.

## Added

- `internal/db/dialect/dialect.go` — `Dialect` interface, exported
  `NameSQLite`/`NamePostgres` constants, mutex-guarded `Register`/`Get`/
  `MustGet` registry, typed `ErrUnknownDialect`/`ErrAlreadyRegistered`.
- `internal/db/dialect/sqlite.go` — `NewSQLite()` returns the SQLite dialect
  (driverName `"sqlite"`, `?` placeholder, `unixepoch() * 1000` for now,
  `1`/`0` for booleans, FTS5 supported, STRICT supported).
- `internal/db/dialect/postgres.go` — `NewPostgres()` returns the Postgres
  dialect (driverName `"pgx"`, `$N` placeholder, `EXTRACT(EPOCH FROM NOW())`
  for now, `TRUE`/`FALSE` for booleans). Placeholder rewriter correctly
  handles standard single-quoted strings, double-quoted identifiers, line
  and block comments, Postgres `E'…'` backslash-escaped strings (with
  token-boundary detection so `ABCe'…'` is NOT treated as an E-string), and
  `$tag$…$tag$` dollar-quoted blocks including the empty-tag `$$…$$` form
  and underscore-prefixed tags.
- `internal/db/dialect/dialect_test.go` — 7-tier coverage including
  placeholder rewriter table tests, registry concurrency test (32 register
  goroutines + 8 concurrent getters under `-race`), dialect name constant
  alignment, property-based rewriter check via `pgregory.net/rapid`, and
  documented regression tests for backtick identifiers, E-string edge cases
  (empty, glued after identifier, after closing single quote), and
  underscore-prefixed dollar tags.
- `internal/db/db_postgres_test.go` — error-path tests for `NewDBWithDialect`
  on the Postgres branch: empty DSN, unresolvable host (verifies bounded
  timeout), unknown-dialect typed error, nil-dialect guard. No live Postgres
  required.
- `scripts/pgx-driver-registration-contract.test.sh` — shell-level
  centralization contract for `github.com/jackc/pgx/v5/stdlib`, mirroring
  the long-standing SQLite contract.
- `docs/db-portability/migration-rules.md` — concise expand/contract
  migration playbook with renaming/splitting/NOT-NULL examples.

## Changed

- `internal/db/db.go` — added pgx blank import, `NewDBWithDialect(d, dsn,
readers)` entry point, `openSQLite`/`openPostgres` helpers, `Dialect()`
  accessor with documented non-nil guarantee for constructor paths, bounded
  `postgresOpenTimeout` (5 s) on the Postgres open path. `NewDB` is now a
  thin wrapper that preserves the previous behavior bit-for-bit.
- `internal/api/driver_registration_contract_test.go` — renamed from
  `sqlite_driver_registration_contract_test.go`; now hosts both
  `TestSQLiteDriverRegistrationCentralized` and
  `TestPgxDriverRegistrationCentralized` (shared `assertDriverImportCentralized`
  helper). AST-based, uses `testutil.WalkGoSourceFiles` + `go/parser` per
  rules 17/23.
- `scripts/sqlite-driver-registration-contract.test.sh` — exclusion pathspec
  generalized so the renamed Go contract file remains excluded from the
  scan.
- `scripts/hook-change-categories.sh` — updated stale path from
  `internal/db/sqlite_driver_registration_contract_test.go` to the new
  `internal/api/driver_registration_contract_test.go`; added the new pgx
  shell contract script to the dispatcher.
- `scripts/hook-preflight-contracts.test.sh`, `scripts/makefile.test.sh` —
  added pgx script to executable-stub and required-script assertions.
- `.githooks/pre-commit` — step 3i now runs both the sqlite and pgx shell
  contract scripts.
- `Makefile` — added `test-pgx-driver-registration-contract` target,
  wired into `check-runtime-contracts-early` and `test-scripts`.
- `docs/adr/0003-database-portability-strategy.md` — new "Dialect
  Abstraction (Implemented)" section with feature-by-feature notes, an
  explicit `RewritePlaceholders` support/non-support matrix, and a dated
  2026-05-12 status-log entry. Cross-references the new migration-rules doc.
- `PLAN.md` — Phase 3 implementation checklist updated: dialect layer,
  Postgres connection scaffold, and expand/contract rules marked done;
  remaining sub-items (repository refactor, Postgres migrations, FTS,
  contract harness) reframed as deferred follow-ups.
- `go.mod` / `go.sum` — added `github.com/jackc/pgx/v5 v5.9.2` and its
  transitive deps via `go mod tidy`.

## Deferred (intentional)

- Repository SQL still uses `?` placeholders, SQLite `ON CONFLICT`, FTS5
  `MATCH`, `COLLATE NOCASE`, `unixepoch()`, and `json_group_array()`. None
  are yet routed through the new dialect helpers; ADR 0003 lists this as
  the next step.
- No Postgres migration stream exists yet; the `internal/db/migrate.go`
  runner is still single-tree and SQLite-shaped (uses `STRICT` for
  `schema_migrations`).
- No live Postgres integration test (no testcontainers, no container in
  CI). `openPostgres` is exercised only via error-path unit tests today.
- `openPostgres` writer pool size is a hard-coded constant (8); a future
  config knob is a small follow-up.

## Verification

All commands run from `/workspaces/lit-ledger`:

- `gofmt -l internal/db/dialect/ internal/db/db.go internal/db/db_postgres_test.go internal/api/driver_registration_contract_test.go` → clean
- `LC_ALL=C grep -nP '[^\x00-\x7F]' internal/db/dialect/*.go internal/db/db.go internal/db/db_postgres_test.go` → no matches
- `go vet ./...` → clean
- `go test -race -count=1 ./internal/db/dialect/...` → PASS (1.0 s)
- `go test -race -count=1 ./internal/db/...` → PASS (~162 s)
- `go test -race -count=1 ./internal/api/...` → PASS (~147 s)
- `bash scripts/sqlite-driver-registration-contract.test.sh` → PASS
- `bash scripts/pgx-driver-registration-contract.test.sh` → PASS
- `bash scripts/check-db-portability-policy.sh` → PASS
- `shellcheck -x` on every modified shell file → clean
- `npx prettier --check` on the ADR markdown → clean
- `grep -rn 'sqlite_driver_registration_contract_test' .` (excluding
  `node_modules`, `.git`, `.claude/worktrees`) → no matches

## Review Loop

Three rounds with independent sub-agents:

1. **Implementation** (general-purpose) — delivered initial dialect package +
   db.go integration + tests + docs.
2. **Adversarial review #1** — found 13 issues. Two HIGH-severity bugs in
   the placeholder rewriter (E-strings with backslash escapes, dollar-quoted
   strings), several MEDIUM-severity contract gaps (shell-level pgx contract
   missing, stale path in hook dispatcher, no concurrency test for the
   registry), and assorted LOW-severity nits (unverified comments, missing
   timeout on `openPostgres`, drift-prone literal strings).
3. **Fix round** — implemented all 13 fixes including a state-machine
   rewrite of the placeholder scanner.
4. **Adversarial review #2** — confirmed all 13 fixes landed; flagged 5
   LOW-severity polish items (smart-quote characters that `gofmt` had
   normalized from `''`, four missing edge-case regression tests, and a
   stale filename hint on the renamed contract test file).
5. **Polish round** — replaced all non-ASCII characters in modified Go
   files, added the four pinned regression tests, renamed
   `sqlite_driver_registration_contract_test.go` to
   `driver_registration_contract_test.go` since it now hosts both the
   sqlite and pgx contracts, and swept every caller/reference.

Final consensus: no remaining issues.

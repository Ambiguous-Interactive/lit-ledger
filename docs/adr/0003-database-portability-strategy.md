# 0003 - Database portability strategy

- Status: Accepted (foundation; Postgres schema baseline added)
- Date: 2026-05-12
- Deciders: lit-ledger maintainers
- Related plan: [PLAN.md Phase 3](../../PLAN.md) "Postgres And Database
  Portability"
- Related guardrail: `scripts/check-db-portability-policy.sh`

## Context and Problem Statement

Lit Ledger is currently a SQLite application. The production roadmap names
Postgres on AWS as the production database, while allowing SQLite to remain
supported for local and single-node installs when parity is explicitly tested.

The existing schema and repositories contain SQLite-specific behavior:

- Migrations use SQLite `STRICT` tables, FTS5 virtual tables and triggers,
  `AUTOINCREMENT`, SQLite JSON aggregation, `unixepoch()`, and modernc SQLite
  DSN pragmas.
- Runtime SQL uses `?` placeholders, SQLite `ON CONFLICT` forms,
  `RETURNING` where modernc supports it, `COLLATE NOCASE`, and FTS5 `MATCH`.
- The migration runner embeds one SQLite migration stream under
  `internal/db/migrations`.

Full Postgres runtime parity is intentionally out of scope for this foundation
step. The first Postgres schema baseline now exists, while the remaining risk
is policy drift: new schema or repository work could keep adding SQLite-only
assumptions without declaring whether the change is portable, SQLite-only by
exception, or waiting for a dual-dialect implementation.

## Decision Drivers

- Postgres is the future production database, but the repository must not
  accept a pretend Postgres surface before it can be tested.
- SQLite remains useful for local development and self-hosted single-node
  deployments.
- Database portability needs a small executable contract now, before the
  schema grows through identity, memberships, uploads, and assets.
- The strategy must preserve the existing working SQLite system while making
  future drift visible.

## Decision

Adopt a staged portability strategy:

1. **Keep SQLite as the only implemented dialect for the current schema.**
   Migrations through `026_book_cover_generation.sql` are the accepted
   SQLite baseline.
2. **Introduce an explicit migration portability marker for every migration
   after the baseline.** New migrations must include one of:
   - `-- lit-ledger:db-portability portable`
   - `-- lit-ledger:db-portability sqlite-only-approved ADR-0003`
   - `-- lit-ledger:db-portability postgres-only-approved ADR-0003`
3. **Reject unsupported claims automatically.** A migration marked
   `portable` must not use obvious SQLite-only syntax such as `STRICT`,
   FTS5 virtual tables or `MATCH`, `AUTOINCREMENT`, SQLite pragmas,
   SQLite `INSERT OR` conflict algorithms, `REPLACE INTO`, `unixepoch()`,
   SQLite JSON aggregate helpers, `last_insert_rowid()`, `changes()`,
   `COLLATE NOCASE`, or SQLite catalog tables. It also must not use
   obvious Postgres-only syntax such as `BIGSERIAL`, `JSONB`, `::` casts,
   extension/type DDL, GIN/GIST/BRIN/HASH indexes, `ILIKE`, Postgres array
   declarations, `now()`, or `CREATE INDEX CONCURRENTLY`.
4. **Use separate SQL by dialect when syntax meaningfully diverges.** Postgres
   migrations live under the explicit dialect migration layout rather than
   making the SQLite migration stream contain conditional SQL. Repository
   parity still needs a dual-DB test harness before runtime support is claimed.
5. **Keep repository code behind `database/sql` for now, but isolate dialect
   choices at boundaries.** Future query work that needs dialect-specific
   placeholders, search, upserts, JSON, or time handling should use a small
   dialect adapter or separate repository SQL functions. Do not scatter
   driver checks throughout services.
6. **Do not add Postgres production support until it has a contract test
   harness.** The minimum future gate is repository/service tests against
   SQLite and a Postgres service/container in CI for shared behavior.

## Dialect Abstraction (Implemented)

The dialect boundary is now executable:

- Package `internal/db/dialect` declares a `Dialect` interface with
  per-back-end behavior for driver name, placeholder syntax,
  placeholder rewriting (`?` → `$N`), identifier quoting, current-time
  expression, boolean literal, and `STRICT` / FTS5 / upsert support.
  SQLite and Postgres implementations live next to the interface
  (`sqlite.go`, `postgres.go`) and are constructed explicitly via
  `dialect.NewSQLite()` / `dialect.NewPostgres()`. No `init()` runs;
  registry-by-name lookup is opt-in via `dialect.Register`.
- `internal/db` exposes `NewDBWithDialect(dialect, dsn, readers)` as the
  new entry point. `NewDB(dbPath, readers)` is now a SQLite-specific
  wrapper that delegates to `NewDBWithDialect`. The SQLite path
  preserves bit-for-bit the previous parent-directory guard, URI/DSN
  builder, single-writer / multi-reader pool layout, and ping checks.
- `(*db.DB).Dialect()` returns the dialect the DB was opened with.
- `pgx` (`github.com/jackc/pgx/v5/stdlib`) is now a registered
  `database/sql` driver, imported once in `internal/db/db.go`. The
  driver-registration contract test (`internal/api/driver_registration_contract_test.go`)
  enforces single-file centralization for both `modernc.org/sqlite`
  and `pgx/v5/stdlib`.
- A Postgres fresh-install migration baseline now exists at
  `internal/db/migrations/postgres/027_postgres_schema_baseline.sql`,
  covering the schema shape through SQLite migration
  `026_book_cover_generation.sql`. Repository SQL is NOT yet refactored.
  It continues to use `?` placeholders, SQLite-shaped
  `ON CONFLICT`, FTS5 `MATCH`, `COLLATE NOCASE`, `json_group_array`,
  and `unixepoch()`. Routing those through the dialect's helpers is
  deferred to the Phase 3 repository-portability work.
- The migration runner now has a dialect-aware entry point:
  `RunMigrationsWithDialect(ctx, sqlDB, dialect)`. The existing
  `RunMigrations` function remains the SQLite compatibility wrapper.
  The runner selects a per-dialect migration stream, emits
  `schema_migrations` DDL through dialect helpers, and records applied
  migrations with dialect-rewritten placeholders. The Postgres stream is
  dedicated to fresh Postgres installs and does not reuse the SQLite migration
  baseline. If that directory exists but contains no SQL files, the runner
  still fails closed instead of treating an empty stream as success.
- Migrations run inside one transaction by default. A migration that must run
  outside a transaction, such as a future Postgres `CREATE INDEX CONCURRENTLY`
  migration, must declare:

  ```sql
  -- lit-ledger:migration-transaction none
  ```

  The directive must appear in the leading comment block before any SQL. Use it
  sparingly because migration execution and migration recording are no longer
  atomic for that file. The policy checker allows this directive only in the
  Postgres migration stream and rejects malformed, duplicate, or late
  directives.

- `RewritePlaceholders` support matrix (Postgres dialect):
  - Supported: standard single-quoted strings with `''` doubling,
    Postgres `E'…'` backslash-escaped strings, dollar-quoted strings
    (`$$…$$` and `$tag$…$tag$`), double-quoted identifiers with `""`
    doubling, line comments (`-- … \n`), block comments (`/* … */`).
  - NOT recognized: backtick-quoted identifiers, square-bracket
    identifiers. Input MUST be standard SQL.
  - Out of scope: nested block comments — not a SQL feature; the
    first `*/` ends a block comment.

## Expand/Contract Migration Rules

See `docs/db-portability/migration-rules.md` for the concrete rule set
that future schema changes must follow.

## Baseline Boundary

The portability guardrail treats this file as the Phase 3 source of truth.
`026_book_cover_generation.sql` is the exact filename boundary and the last
grandfathered SQLite-only migration. The grandfathered set is an explicit
allowlist of the existing migration filenames `001` through
`026_book_cover_generation.sql`; any other migration filename must declare a
portability marker and use a numeric prefix greater than `026`, even when it
sorts before or equal to the baseline filename.

Changing that boundary requires updating this ADR and
`scripts/check-db-portability-policy.sh` in the same change. The intent is not
to block SQLite-only migrations forever; it is to force an explicit exception
while Postgres support is still being built.

Repository SQL is guarded separately by
`internal/db/sqlite_only_query_contract_test.go`. The test scans production Go
string literals under `internal/db` for obvious SQLite-only constructs such as
FTS5 `MATCH`, SQLite JSON aggregates, `unixepoch()`, scalar `MAX` / `MIN` as a
`GREATEST` / `LEAST` equivalent, `COLLATE NOCASE`, SQLite `INSERT OR`
conflict algorithms, `PRAGMA`, `STRICT`, and SQLite catalog functions. Existing
occurrences are a narrow allowlist with reasons and expected detector-match
counts; an allowlisted string literal can still fail if it gains a second
SQLite-only construct that is not explicitly allowlisted. Adding a new
occurrence requires either a dialect-aware implementation or an explicit Phase 3
debt entry in that test.

## Migration Marker Policy

Use this marker when a migration avoids dialect-specific syntax and can be
translated into both dialect streams without changing semantics:

```sql
-- lit-ledger:db-portability portable
```

Use this marker only when a migration knowingly depends on SQLite behavior and
the Postgres equivalent is deferred:

```sql
-- lit-ledger:db-portability sqlite-only-approved ADR-0003
-- Postgres: explain the deferred equivalent or why the migration is SQLite-only.
```

Use this marker only under a dialect-specific Postgres migration stream when a
migration knowingly depends on Postgres behavior and the SQLite equivalent is
deferred or unnecessary:

```sql
-- lit-ledger:db-portability postgres-only-approved ADR-0003
-- SQLite: explain the deferred equivalent or why the migration is Postgres-only.
```

SQLite-only approvals should be rare after identity, library membership, and
asset/upload schema work begins. Those Phase 4-8 migrations should bias toward
portable table shapes: integer or UUID identifiers chosen deliberately,
explicit boolean encoding, integer Unix-millisecond timestamps or
well-documented timestamptz conversion, deterministic ordering, and
database-enforced constraints that have a Postgres equivalent.

## Query Policy

New repository queries should avoid hidden SQLite dependencies unless the file
or function documents the exception. In particular:

- Do not introduce new FTS5-only search paths without a Postgres search note.
- Do not rely on SQLite type affinity, truthiness, or unique-null behavior
  without a test that names the assumption.
- Do not rely on SQLite-only functions (`unixepoch`, `json_group_array`,
  `last_insert_rowid`, `changes`) in new shared repository code.
- Keep placeholder conversion at a dialect boundary. Do not manually mix `?`
  and `$1` placeholders in service code.
- Prefer explicit `ORDER BY` clauses on paginated queries so SQLite and
  Postgres return stable result sets.

## Consequences

### Positive

- The current SQLite app remains untouched while future schema changes become
  self-describing.
- A cheap guardrail catches the most common "marked portable but actually
  SQLite-only" mistakes before review.
- Future Postgres work has a clear boundary: add dialect migrations and a
  dual-database contract harness instead of rewriting history.

### Negative

- The guardrail is lexical and intentionally conservative. It catches obvious
  drift, not every semantic portability bug.
- Some legitimate SQLite-only migrations will need a short exception comment
  until their corresponding Postgres stream behavior is implemented.
- Existing repository SQL remains SQLite-shaped; this ADR does not deliver
  Postgres runtime support by itself.

## Follow-up Work

- Add a repository/service test harness that runs against SQLite and Postgres
  in CI.
- Replace SQLite FTS5 catalog search with a Postgres-compatible strategy:
  Postgres full-text search for core catalog search, with trigram matching
  only where search quality requires it.
- Audit existing repository SQL for placeholders, upserts, time/boolean
  encoding, JSON aggregation, unique-null behavior, and transaction isolation.

## Status Log

- 2026-05-12: Dialect abstraction implemented. `internal/db/dialect`
  package added, `NewDBWithDialect` introduced, pgx driver registered,
  expand/contract migration rules codified in
  `docs/db-portability/migration-rules.md`. Repository SQL refactor and
  Postgres migration stream remain deferred.
- 2026-05-12: Dialect abstraction hardened after adversarial review.
  Postgres `RewritePlaceholders` now recognizes `E'…'` backslash-
  escaped strings and `$tag$…$tag$` dollar-quoted strings; documented
  non-support for backtick and square-bracket identifiers; canonical
  `NameSQLite`/`NamePostgres` constants exposed; Postgres
  `NewDBWithDialect` open now uses a bounded 5s timeout; dialect
  registry concurrency contract test added; pgx driver-registration
  shell contract added alongside the Go AST contract.
- 2026-05-13: Added a repository-query SQLite-only SQL drift contract in
  `internal/db/sqlite_only_query_contract_test.go`. The guardrail does not make
  existing repositories portable; it freezes the known SQLite-only debt and
  prevents new hidden SQLite-specific query constructs from entering shared
  repository code without an explicit reason.
- 2026-05-13: Hardened the repository-query drift contract after adversarial
  review. Allowlist exemptions now apply to exact detector matches inside the
  approved snippet rather than exempting whole string literals, `INSERT OR`
  detection covers all SQLite conflict algorithms, and English phrases such as
  "source and target match" no longer trip the FTS5 detector.
- 2026-05-13: Added `RunMigrationsWithDialect` as a dialect-aware migration
  runner scaffold. SQLite keeps the existing embedded migration stream via
  `RunMigrations`; Postgres now has an explicit `migrations/postgres` layout
  boundary. The runner fails closed on an empty Postgres SQL stream and
  supports an explicit non-transactional migration directive for future
  Postgres operations that cannot run inside `BEGIN`/`COMMIT`.
- 2026-05-13: Added `027_postgres_schema_baseline.sql` as the first real
  Postgres migration stream. It creates the fresh-install Postgres schema
  through the current SQLite migration 026 baseline, seed categories, and
  Postgres equivalents for current views/triggers. Live migration-up coverage
  is available behind `LIT_LEDGER_TEST_POSTGRES_DSN`; repository query parity
  and CI-provisioned dual-DB tests remain open Phase 3 work.
- 2026-05-13: Added CI-provisioned live Postgres migration-up coverage for the
  dedicated migration stream. The workflow starts an explicit
  `postgres:17-alpine` service and runs `TestPostgresMigrationUpWithDSN`
  before build artifacts. This validates migration-up against a live Postgres
  database, not the full dual-DB repository/service contract harness.

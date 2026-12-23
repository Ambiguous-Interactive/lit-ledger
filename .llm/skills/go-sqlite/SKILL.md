---
name: "go-sqlite"
description: "SQLite driver selection, connection pooling, PRAGMAs, and best practices for Go"
metadata:
  trigger: "sqlite, database, sql, db, storage, persistence, WAL"
  category: "feature"
---

# Skill: Go SQLite

**Trigger**: When writing or reviewing Go code that uses SQLite.

---

## When to Use

- Setting up a new SQLite database connection in Go
- Configuring PRAGMAs, connection pools, or transactions
- Choosing a SQLite driver for Go
- Reviewing connection setup or driver registration

## When NOT to Use

- Schema design, timestamps, indexing, backups → see [go-sqlite-operations](../go-sqlite-operations/SKILL.md)
- PostgreSQL, MySQL, or other non-SQLite databases
- Pure SQL without Go interaction

---

## Children

| Child                                              | Covers                                                                           |
| -------------------------------------------------- | -------------------------------------------------------------------------------- |
| [go-sqlite-pragmas](../go-sqlite-pragmas/SKILL.md) | Driver selection matrix, connection PRAGMA set, IMMEDIATE transactions           |
| [go-sqlite-pooling](../go-sqlite-pooling/SKILL.md) | Split read/write pool pattern, `ConnectHook` PRAGMAs, shutdown `PRAGMA optimize` |

---

## Driver Registration Contract (Critical)

**Only `internal/db/db.go` may import `modernc.org/sqlite`** — any import
form (blank, named, or default) triggers driver registration via `init()`.
Enforced by pre-commit Step 3i (`scripts/sqlite-driver-registration-contract.test.sh`) and the Go contract test `TestSQLiteDriverRegistrationCentralized`.

The same centralization applies to the Postgres driver: **only
`internal/db/db.go` may import `github.com/jackc/pgx/v5/stdlib`**. Enforced by
pre-commit Step 3i1 (`scripts/pgx-driver-registration-contract.test.sh`) and the Go
contract test `TestPgxDriverRegistrationCentralized` in
`internal/api/driver_registration_contract_test.go`.

Tests should import `internal/db` and call `db.NewDB()` (or use test helpers
like `setupTestServer()`). Never import the SQLite driver directly.

---

## lit-ledger Invariants

- Production `sql.Open` MUST route through `db.BuildFileURI` (normalizes spaces / `?` / `#` / Windows drives / pre-formed `file:` URIs).
- Read-only / VACUUM opens MUST `os.Stat` first — `modernc.org/sqlite` silently creates a 0-byte file even in `mode=ro`. Use `db.OpenReadOnly`.
- Migrations that change a partial UNIQUE index expression: one transaction, DROP old → dedup via `ROW_NUMBER()` → UPDATE backfill → CREATE new. See `022_editions_canonical_format.sql`.
- Never write literal `''` in Go doc comments — `gofmt` rewrites it to `"`; put SQL in an indented code block.

---

## Related Skills

- [go-sqlite-operations](../go-sqlite-operations/SKILL.md) — schema, types, indexing, backups, anti-patterns
- [go-error-handling](../go-error-handling/SKILL.md) — wrapping database errors
- [go-concurrency](../go-concurrency/SKILL.md) — goroutine-safe database access
- [go-testing-patterns](../go-testing-patterns/SKILL.md) — database test isolation
- [security-review](../security-review/SKILL.md) — SQL injection prevention

---
name: "library-data-model"
description: "Library schema, table relationships, and data conventions"
metadata:
  trigger: "library data model, domain model, book schema, database tables, relationships"
  category: "feature"
---

# Skill: Library Data Model

**Trigger**: When modifying, extending, or querying the library data model.

---

## When to Use

- Adding new tables or columns to the schema
- Writing queries that join across domain entities
- Building API endpoints that return related data
- Understanding the Book -> Edition -> Instance/DigitalFile hierarchy

## When NOT to Use

- SQLite driver/connection setup (use [go-sqlite](../go-sqlite/SKILL.md))
- General Go patterns unrelated to the domain model

---

## Conventions

- **STRICT tables**: Every `CREATE TABLE` uses `STRICT` (enforces column types)
- **Integer IDs**: All primary keys are `INTEGER PRIMARY KEY` (auto-increment)
- **Default library fallback**: read-side authorization uses
  `AuthPrincipal.LibraryRole`/`IsLibraryAdminOf`, `BookRepository` scans
  normalize stored zero IDs through `models.NormalizeLibraryIDForRead`,
  `NotificationRepository` normalizes nullable scoped library IDs on read,
  book-scoped filters use `libraryFilterSQL`, and membership-scoped SQL filters
  use `libraryIDsIncludingLegacyDefault` so legacy `library_id=0` rows are
  treated as `models.DefaultLibraryID`
- **Timestamps**: `INTEGER` storing Unix milliseconds via `models.UnixTime` (Scanner/Valuer)
- **ISBNs are optional**: Books do NOT have an ISBN column. Use the `identifiers` table with `type` = `isbn10` or `isbn13` and a `value`
- **Nullable strings**: Go uses `sql.NullString` for scanning; helper `nullString()` for writing
- **ON DELETE CASCADE**: Join tables and child entities cascade-delete with the parent
- **Foreign keys**: Enforced per-connection via `PRAGMA foreign_keys = ON`
- **Migrations**: Sequential `NNN_name.sql` files in `internal/db/migrations/`

## Children

| Child                                                                        | Covers                                                                                    |
| ---------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| [library-data-model-core-tables](../library-data-model-core-tables/SKILL.md) | 001 schema tables, the Edition -> Instance/DigitalFile hierarchy, lending, FTS5           |
| [library-data-model-migrations](../library-data-model-migrations/SKILL.md)   | Additional tables from migrations 002-011 (backup, Calibre, embeddings, sync, push, etc.) |

---

## Repository Patterns

Each domain area has a `*Repository` struct in `internal/db/`:

```go
type BookRepository struct { db *DB }
func NewBookRepository(db *DB) *BookRepository
```

- **Reads** use `db.Reader()` (multi-connection pool)
- **Writes** use `db.Writer()` (single-connection pool)
- **Set-style joins**: Delete-all-then-insert in a transaction (e.g., `SetBookAuthors`, `SetBookTags`)
- **Pagination**: call `normalizePagination` / `normalizeUnboundedPagination`; use `LIMIT ? OFFSET ?` with a unique `ORDER BY` tie-breaker plus a separate `SELECT COUNT(*)` query for totals
- **Filtering**: Dynamic query building with `strings.Builder` and conditional JOINs
- **ErrNotFound**: Returned when `sql.ErrNoRows` or `RowsAffected() == 0`

---

## Related Skills

- [library-data-model-core-tables](../library-data-model-core-tables/SKILL.md) —
  the table reference this skill's conventions govern.
- [library-data-model-migrations](../library-data-model-migrations/SKILL.md) —
  the later-migration table reference.
- [go-sqlite](../go-sqlite/SKILL.md) -- driver, PRAGMAs, connection pooling
- [go-sqlite-operations](../go-sqlite-operations/SKILL.md) -- schema, types, indexing, backups
- [go-error-handling](../go-error-handling/SKILL.md) -- wrapping database errors
- [go-testing-patterns](../go-testing-patterns/SKILL.md) -- database test isolation
- [source-connector-contract](../source-connector-contract/SKILL.md) -- invariant 9a:
  edition writes go through `EditionsRepository.UpsertByBookSourceFormat`;
  raw `INSERT/UPDATE editions` is forbidden (migration 021 dedup contract)

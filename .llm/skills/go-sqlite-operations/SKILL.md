---
name: "go-sqlite-operations"
description: "SQLite schema design, types, indexing, backups, and anti-patterns"
metadata:
  trigger: "sqlite-schema, sqlite-operations, sqlite-types, sqlite-index, sqlite-backup"
  category: "feature"
---

# Skill: Go SQLite Operations

**Trigger**: When writing or reviewing SQLite schema, types, indexing, backups, or data operations in Go.

---

## When to Use

- Designing or modifying SQLite table schemas
- Choosing timestamp storage strategies
- Adding or reviewing indexes
- Writing parameterized queries or security-sensitive SQL
- Setting up backups, VACUUM, or ANALYZE
- Reviewing code for common SQLite anti-patterns

## When NOT to Use

- Driver selection, connection pooling, or PRAGMA configuration → see [go-sqlite](../go-sqlite/SKILL.md)
- PostgreSQL, MySQL, or other non-SQLite databases
- Pure SQL without Go interaction

---

## STRICT Tables

Always use `CREATE TABLE ... STRICT` (SQLite 3.37+):

```sql
CREATE TABLE books (
    id    INTEGER PRIMARY KEY,
    title TEXT    NOT NULL,
    isbn  TEXT    NOT NULL UNIQUE
) STRICT;
```

SQLite is weakly typed by default. `STRICT` enforces column types at insert/update.

---

## Timestamps

SQLite has no native TIMESTAMP type.

| Strategy            | Storage   | Pros                              | Cons                      |
| ------------------- | --------- | --------------------------------- | ------------------------- |
| `INTEGER` (Unix ms) | 8 bytes   | Fast sort/compare; index-friendly | Not human-readable in CLI |
| `TEXT` (RFC 3339)   | ~25 bytes | Readable                          | Slower comparisons        |

**Prefer INTEGER (Unix milliseconds)**. Implement `database/sql` `Scanner`/`Valuer`:

```go
type UnixTime struct{ time.Time }

func (t *UnixTime) Scan(v any) error {
	if v == nil {
		t.Time = time.Time{}
		return nil
	}
	if ms, ok := v.(int64); ok {
		t.Time = time.UnixMilli(ms)
		return nil
	}
	return fmt.Errorf("unsupported scan type for UnixTime: %T", v)
}

func (t UnixTime) Value() (driver.Value, error) {
	return t.Time.UnixMilli(), nil
}
```

---

## Indexing Rules

- Index every column in `WHERE`, `JOIN`, `ORDER BY`
- Use `EXPLAIN QUERY PLAN` to verify index usage
- Avoid `SELECT *` on large tables — list columns explicitly
- `COUNT(*)` is slow (no index stats); use trigger-maintained counters for hot paths

---

## Security

- **Always** use parameterized queries — never string concatenation
- `_query_only=true` in read DSN enforces read-only at the SQLite level
- Consider SQLCipher for encryption at rest
- Validate untrusted input before it reaches any query

```go
// CORRECT
rows, err := db.readDB.QueryContext(ctx, "SELECT title FROM books WHERE id = ?", id)
if err != nil {
	return fmt.Errorf("querying book: %w", err)
}
defer rows.Close()

// WRONG — SQL injection risk
rows, err := db.readDB.QueryContext(ctx, "SELECT title FROM books WHERE id = "+id)
```

---

## Backups, Sharding & Testing

- Use [Litestream](https://litestream.io/) for WAL replication; never run SQLite on NFS/CIFS.
- `VACUUM` after bulk imports (2× disk); `ANALYZE` for stats; `PRAGMA wal_checkpoint(PASSIVE)` from a dedicated goroutine.
- Shard write-heavy tables into separate `.db` files if WAL contention bottlenecks.
- Tests: always `go test -race ./...`; exercise SQLITE_BUSY with concurrent writers; use `:memory:` or `t.TempDir()`.

---

## Anti-Patterns

| Anti-Pattern                           | Why It's Bad                                       | Fix                                                                  |
| -------------------------------------- | -------------------------------------------------- | -------------------------------------------------------------------- |
| Duplicate driver import                | Init-order bugs, contract violations               | Import `internal/db`; single registration                            |
| `shared_cache` mode                    | Legacy, discouraged, causes locking issues         | Remove; use separate connections                                     |
| Multiple processes writing             | Corruption risk, locking nightmares                | Single-process writer                                                |
| DEFERRED write transactions            | SQLITE_BUSY ignores busy_timeout                   | `_txlock=immediate`                                                  |
| `COUNT(*) OVER()` for paginated totals | Returns wrong `total` when `OFFSET` yields no rows | Use separate `SELECT COUNT(*)` query (same filters, no limit/offset) |
| Ignoring SQLITE_BUSY                   | Data loss / silent failures                        | Retry with backoff or use IMMEDIATE                                  |
| Timestamps as TEXT                     | Slow comparisons, larger storage                   | `INTEGER` Unix ms                                                    |
| Missing `foreign_keys = ON`            | Constraints silently unenforced                    | Set per-connection PRAGMA                                            |
| Default cache_size (~2 MB)             | Excessive I/O on server workloads                  | `cache_size = -32768` (32 MB)                                        |
| `SELECT *` on large tables             | Wasted bandwidth, defeats covering index           | List columns explicitly                                              |

---

## Related Skills

- [go-sqlite](../go-sqlite/SKILL.md) — driver selection, connection pooling, PRAGMAs, transactions
- [go-error-handling](../go-error-handling/SKILL.md) — wrapping database errors
- [go-concurrency](../go-concurrency/SKILL.md) — goroutine-safe database access
- [go-testing-patterns](../go-testing-patterns/SKILL.md) — database test isolation
- [security-review](../security-review/SKILL.md) — SQL injection prevention

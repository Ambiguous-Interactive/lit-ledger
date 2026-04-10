# Skill: Go SQLite

<!-- trigger: sqlite, database, sql, db, storage, persistence, WAL | SQLite driver selection, connection pooling, PRAGMAs, and best practices for Go | Feature -->

**Trigger**: When writing or reviewing Go code that uses SQLite.

---

## When to Use

- Setting up a new SQLite database connection in Go
- Configuring PRAGMAs, connection pools, or transactions
- Writing queries, migrations, or schema definitions
- Reviewing SQLite-related code for correctness or performance

## When NOT to Use

- PostgreSQL, MySQL, or other non-SQLite databases
- Pure SQL without Go interaction

---

## Driver Selection

| Driver                          | CGO | Best For               | Notes                              |
| ------------------------------- | --- | ---------------------- | ---------------------------------- |
| `github.com/mattn/go-sqlite3`   | Yes | Production, extensions | Most tested; broadest feature set  |
| `modernc.org/sqlite`            | No  | Cross-compilation      | Pure Go; slower builds             |
| `github.com/ncruces/go-sqlite3` | No  | Context cancellation   | Wasm-based; IMMEDIATE txns default |

**Default**: Use `mattn/go-sqlite3` unless CGO is unavailable. Register via blank
import: `import _ "github.com/mattn/go-sqlite3"`. Use `ncruces` when proper
`context.Context` cancellation is required. Use `modernc` for pure-Go cross-compilation.

---

## Connection PRAGMAs

Use mattn underscore-prefixed DSN params where supported. Use a `ConnectHook`
for PRAGMAs not available as DSN params (`temp_store`, `mmap_size`) so they apply to **every** connection:

```sql
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;
PRAGMA cache_size = -32768;        -- 32 MB
PRAGMA foreign_keys = ON;
PRAGMA temp_store = MEMORY;
PRAGMA mmap_size = 268435456;      -- 256 MB
```

| PRAGMA                  | Why                                                           |
| ----------------------- | ------------------------------------------------------------- |
| `journal_mode = WAL`    | Non-negotiable for concurrent reads + writes                  |
| `synchronous = NORMAL`  | Safe with WAL; much faster than FULL                          |
| `busy_timeout = 5000`   | Prevents immediate SQLITE_BUSY (5 s API / 10-15 s background) |
| `cache_size = -32768`   | 32 MB page cache; default ~2 MB is too small for servers      |
| `foreign_keys = ON`     | **Disabled by default** — must enable per-connection          |
| `temp_store = MEMORY`   | Faster sorts and GROUP BY                                     |
| `mmap_size = 268435456` | 256 MB mmap for read-heavy workloads                          |

Tune `mmap_size` to expected DB size; reduce for constrained environments (containers, 32-bit systems).

Run `PRAGMA optimize` **periodically** (e.g., on graceful shutdown), not on
connection open (it has no query statistics to act on yet).

---

## Connection Pool Pattern (Critical)

Separate read and write pools to eliminate SQLITE_BUSY:

```go
import (
	"database/sql"
	"errors"
	"fmt"
	"runtime"

	"github.com/mattn/go-sqlite3"
)

// Register a custom driver with ConnectHook for PRAGMAs not available
// as DSN params. This ensures temp_store and mmap_size apply to
// EVERY connection the pool creates (including lazily-opened ones).
// init() is acceptable here: driver registration must happen before any Open() call and runs exactly once
func init() {
	sql.Register("sqlite3_bp", &sqlite3.SQLiteDriver{
		ConnectHook: func(conn *sqlite3.SQLiteConn) error {
			for _, p := range []string{
				"PRAGMA temp_store = MEMORY",
				"PRAGMA mmap_size = 268435456",
			} {
				if _, err := conn.Exec(p, nil); err != nil {
					return err
				}
			}
			return nil
		},
	})
}

type DB struct {
	writeDB *sql.DB // exactly 1 connection
	readDB  *sql.DB // N connections
}

func Open(path string) (*DB, error) {
	// DSN params apply supported PRAGMAs per-connection automatically.
	writeDSN := path + "?_txlock=immediate&_journal_mode=WAL&_busy_timeout=5000" +
		"&_cache_size=-32768&_foreign_keys=1&_synchronous=NORMAL"
	// Writer sets WAL; readers inherit it — no _journal_mode here.
	readDSN := path + "?_query_only=true&_busy_timeout=5000" +
		"&_cache_size=-32768&_foreign_keys=1&_synchronous=NORMAL"

	writeDB, err := sql.Open("sqlite3_bp", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("opening write db: %w", err)
	}
	writeDB.SetMaxOpenConns(1)

	readDB, err := sql.Open("sqlite3_bp", readDSN)
	if err != nil {
		writeDB.Close()
		return nil, fmt.Errorf("opening read db: %w", err)
	}
	n := max(4, runtime.NumCPU()) // Requires Go 1.21+
	readDB.SetMaxOpenConns(n)
	readDB.SetMaxIdleConns(n)

	return &DB{writeDB: writeDB, readDB: readDB}, nil
}

func (db *DB) Close() error {
	db.writeDB.Exec("PRAGMA optimize")
	return errors.Join(db.writeDB.Close(), db.readDB.Close())
}
```

**Key rules**:

- Write pool: `SetMaxOpenConns(1)` — SQLite allows only one writer
- Read pool: `SetMaxOpenConns` + `SetMaxIdleConns` (requires Go 1.21+ for `max`)
- Use `_txlock=immediate` on the write DSN (mattn driver)
- Use `ConnectHook` for PRAGMAs not available as DSN params
- Paths with spaces need URL encoding in the DSN

---

## IMMEDIATE Transactions

DEFERRED transactions (the default) upgrade to write mid-flight and cause
SQLITE_BUSY **without respecting busy_timeout**.

```go
// With _txlock=immediate in writeDSN, all transactions are IMMEDIATE:
tx, err := db.writeDB.BeginTx(ctx, nil)
```

For `ncruces/go-sqlite3`, IMMEDIATE is the default — no extra config needed.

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

## Backups & Operations

- Use [Litestream](https://litestream.io/) for streaming WAL replication to S3
- **Never** use SQLite on networked filesystems (NFS, CIFS)
- Run `VACUUM` after bulk imports (requires up to 2× DB disk space) and `ANALYZE` for stats
- Run `PRAGMA wal_checkpoint(PASSIVE)` periodically from a dedicated goroutine

---

## Sharding & Testing

- **Sharding**: Split write-heavy tables into separate `.db` files when WAL contention becomes a bottleneck
- **Testing**: Always `go test -race ./...`; test SQLITE_BUSY with concurrent writers; use `:memory:` or `t.TempDir()`

---

## Anti-Patterns

| Anti-Pattern                | Why It's Bad                               | Fix                                 |
| --------------------------- | ------------------------------------------ | ----------------------------------- |
| `shared_cache` mode         | Legacy, discouraged, causes locking issues | Remove; use separate connections    |
| Multiple processes writing  | Corruption risk, locking nightmares        | Single-process writer               |
| DEFERRED write transactions | SQLITE_BUSY ignores busy_timeout           | `_txlock=immediate`                 |
| `COUNT(*) OVER()` for paginated totals | Returns wrong `total` when `OFFSET` yields no rows | Use separate `SELECT COUNT(*)` query (same filters, no limit/offset) |
| Ignoring SQLITE_BUSY        | Data loss / silent failures                | Retry with backoff or use IMMEDIATE |
| Timestamps as TEXT          | Slow comparisons, larger storage           | `INTEGER` Unix ms                   |
| Missing `foreign_keys = ON` | Constraints silently unenforced            | Set per-connection PRAGMA           |
| Default cache_size (~2 MB)  | Excessive I/O on server workloads          | `cache_size = -32768` (32 MB)       |
| `SELECT *` on large tables  | Wasted bandwidth, defeats covering index   | List columns explicitly             |

---

## Related Skills

- [go-error-handling](./go-error-handling.md) — wrapping database errors
- [go-concurrency](./go-concurrency.md) — goroutine-safe database access
- [go-testing-patterns](./go-testing-patterns.md) — database test isolation
- [security-review](./security-review.md) — SQL injection prevention

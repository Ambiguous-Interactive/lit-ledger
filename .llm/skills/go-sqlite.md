# Skill: Go SQLite

<!-- trigger: sqlite, database, sql, db, storage, persistence, WAL | SQLite driver selection, connection pooling, PRAGMAs, and best practices for Go | Feature -->

**Trigger**: When writing or reviewing Go code that uses SQLite.

---

## When to Use

- Setting up a new SQLite database connection in Go
- Configuring PRAGMAs, connection pools, or transactions
- Choosing a SQLite driver for Go
- Reviewing connection setup or driver registration

## When NOT to Use

- Schema design, timestamps, indexing, backups → see [go-sqlite-operations](./go-sqlite-operations.md)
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

- [go-sqlite-operations](./go-sqlite-operations.md) — schema, types, indexing, backups, anti-patterns
- [go-error-handling](./go-error-handling.md) — wrapping database errors
- [go-concurrency](./go-concurrency.md) — goroutine-safe database access
- [go-testing-patterns](./go-testing-patterns.md) — database test isolation
- [security-review](./security-review.md) — SQL injection prevention

---
name: "go-sqlite-pooling"
description: "Split read/write connection pool pattern for SQLite in Go — single-connection write pool, N-connection read pool, ConnectHook PRAGMAs on every connection, and PRAGMA optimize on graceful shutdown"
metadata:
  trigger: "connection pool, SetMaxOpenConns, SetMaxIdleConns, ConnectHook, read pool, write pool, sqlite busy, database/sql, pool pattern"
  category: "feature"
---

# Skill: Go SQLite Pooling

Parent skill: [go-sqlite](../go-sqlite/SKILL.md)

**Trigger**: Setting up or reviewing SQLite connection pooling in Go.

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

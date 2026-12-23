---
name: "go-sqlite-pragmas"
description: "Choose the right SQLite driver for Go (mattn, ncruces, modernc) and configure the connection PRAGMA set — WAL, busy_timeout, foreign_keys, cache — plus IMMEDIATE transactions to avoid SQLITE_BUSY"
metadata:
  trigger: "sqlite driver, mattn go-sqlite3, modernc sqlite, ncruces, PRAGMA, journal_mode, WAL, synchronous, busy_timeout, foreign_keys, temp_store, mmap_size, txlock immediate, SQLITE_BUSY"
  category: "feature"
---

# Skill: Go SQLite Pragmas

Parent skill: [go-sqlite](../go-sqlite/SKILL.md)

**Trigger**: Choosing a SQLite driver or configuring connection PRAGMAs and
transaction locking for Go code.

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

## IMMEDIATE Transactions

DEFERRED transactions (the default) upgrade to write mid-flight and cause
SQLITE_BUSY **without respecting busy_timeout**.

```go
// With _txlock=immediate in writeDSN, all transactions are IMMEDIATE:
tx, err := db.writeDB.BeginTx(ctx, nil)
```

For `ncruces/go-sqlite3`, IMMEDIATE is the default — no extra config needed.

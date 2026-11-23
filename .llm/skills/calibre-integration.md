# Skill: Calibre Integration

<!-- trigger: calibre, calibredb, metadata.db, ebook sync, library sync | Calibre library integration patterns for reading, writing, and syncing | Feature -->

**Trigger**: When working on Calibre integration features.

---

## Related: Dependency Auto-Host

Calibre is now one of the auto-hosted dependencies managed by the
supervisor sidecar. See [dependency-autohost.md](./dependency-autohost.md)
for the dep-manager contract that the Calibre adapter at
`internal/deps/calibre/manager.go` honors. Specifically:

- The Calibre adapter uses ModeAuto (Docker) by default; ModeExternal
  shells out to the local `calibredb` binary (the legacy path).
- The `dep.calibre.*` settings keys (registered in
  `internal/settings/calibre.go`) are the single source of truth for
  Calibre's runtime configuration; do NOT add new env-var-only knobs.
- The shell-out at `internal/calibre/writer.go` is still the only place
  that invokes `calibredb` directly. Other code MUST NOT shell out to
  `calibredb` from outside `internal/calibre/` or
  `internal/deps/calibre/`.

---

## When to Use

- Reading book metadata from a Calibre library
- Writing or modifying books in a Calibre library
- Implementing or modifying the sync pipeline between Calibre and lit-ledger
- Adding new fields to the Calibre-to-domain mapping
- Working with the filesystem watcher for live sync

## When NOT to Use

- General ebook sync (folder-watch, webhooks) that does not involve Calibre
- Pure lit-ledger database operations with no Calibre interaction

---

## Enablement (opt-in toggle)

Calibre integration is **OFF by default**. The toggle is persisted in
`app_config` under the `calibre_enabled` key and governs all Calibre UI and
behavior:

- The setup wizard has an explicit "Enable Calibre integration" toggle.
  Operators who don't use Calibre see **zero Calibre inputs** and can skip the
  step without leaving stale state.
- The Settings page exposes a matching master toggle. Disabling it hides
  existing libraries in the UI but **does NOT delete** `calibre_libraries`
  rows; flipping the toggle back on restores them intact.
- Programmatic checks should read `GET /api/config/calibre_enabled` and
  treat missing, empty, or non-`"true"` values as **false**. Do not assume
  the key exists — first-boot installs have no row until the wizard writes one.
- Backend features that touch Calibre (sync, watcher, import) should short-circuit
  when `calibre_enabled` is false to avoid spurious errors when `metadata.db`
  is absent.

---

## Architecture Overview

The Calibre integration follows a strict **read via SQLite / write via CLI** split:

```
Calibre metadata.db
    |                     ^
    | (read-only SQLite)  | (calibredb CLI)
    v                     |
  Reader              Writer
    \                   /
     \                 /
      Mapper (domain conversion)
           |
    CalibreSyncService
           |
    CalibreRepository (lit-ledger DB)
```

### Key packages

| Package             | Responsibility                           |
| ------------------- | ---------------------------------------- |
| `internal/calibre`  | Reader, Writer, Mapper, Watcher          |
| `internal/services` | `CalibreSyncService` (orchestrates sync) |
| `internal/db`       | `CalibreRepository` (lit-ledger tables)  |
| `internal/api`      | `CalibreHandler` (REST endpoints)        |
| `internal/models`   | Domain types for Calibre tables          |

---

## Read Strategy: Direct SQLite

`calibre.Reader` opens Calibre's `metadata.db` in **read-only mode** for speed:

```go
dsn := dbPath + "?mode=ro&_query_only=true&_busy_timeout=5000&_foreign_keys=ON"
```

Key conventions:

- Pool limited to 4 connections (read-only, low concurrency needed)
- All timestamp parsing uses `parseTimeField` with multiple fallback layouts
- `scanBook` expects a fixed column set -- update it when adding new fields
- Use `sql.NullString` / `sql.NullInt64` / `sql.NullFloat64` for nullable columns

Available reader methods: `ListBooks`, `GetBook`, `GetBookAuthors`, `GetBookTags`,
`GetBookSeries`, `GetBookFormats`, `GetBookIdentifiers`, `GetBookPublisher`,
`CountBooks`, `GetLastModified`.

---

## Write Strategy: calibredb CLI

**Never write to `metadata.db` directly.** Calibre's internal format is complex
and direct writes risk corruption.

`calibre.Writer` shells out to the `calibredb` CLI:

```go
w := calibre.NewWriter("/path/to/calibre/library")
id, err := w.Add(ctx, "/tmp/book.epub")
err = w.SetMetadata(ctx, id, "title", "New Title")
```

Safety rules enforced by Writer:

- Field names are validated against a whitelist (`validFields` map)
- File paths are validated to exist before invoking CLI commands
- Library path is validated as an existing directory
- Book IDs must be positive integers

Valid metadata fields: `title`, `authors`, `tags`, `series`, `series_index`,
`publisher`, `rating`, `comments`, `isbn`, `languages`, `pubdate`, `identifiers`.

---

## Mapper: Calibre to Domain Conversion

`calibre.MapBook` converts `CalibreBook` to `models.Book`. Key behaviors:

- `CreatedAt` / `UpdatedAt` are set to **now** (import time), not Calibre timestamps
- Cover path is derived from `CalibreBook.Path` + `"cover.jpg"` (with path traversal guard)
- Publication date is normalized to `"YYYY-MM-DD"` format

`calibre.MapIdentifiers` deduplicates identifiers and classifies ISBNs:

- Standalone ISBN from the books table is included
- Calibre `amazon` type maps to `asin`
- Calibre `google` type maps to `google`
- Unknown types map to `custom`

---

## Sync Model

### Database tables (migration 004)

| Table                   | Purpose                                                                    |
| ----------------------- | -------------------------------------------------------------------------- |
| `calibre_libraries`     | Registered Calibre library paths and sync state                            |
| `calibre_sync_log`      | Per-sync counts, title conflicts, and errors                               |
| `calibre_book_mappings` | Links source and catalog IDs and stores the source UUID and title baseline |

All tables use `STRICT` mode. Timestamps are `INTEGER` (Unix milliseconds).

### Sync flow (`CalibreSyncService.doSync`)

1. Open `metadata.db` via `calibre.Reader`
2. List all Calibre books
3. For each book, check `calibre_book_mappings` for an existing mapping
4. For a mapped book, compare the source and catalog titles with the baseline.
   Refresh a source-only change on a verified UUID and write the title and
   baseline in one transaction. Keep local edits. Legacy mappings can establish
   a baseline when the titles agree.
5. Record divergent titles for review. A changed source UUID also prevents
   presence or version attribution to the mapped catalog book.
6. Import unmapped books via `importBook` and increment `BooksAdded`.

### Import flow (`importBook`)

1. `calibre.MapBook` converts to domain `Book`
2. Insert book via `BookRepository.Create`
3. Fetch and find-or-create authors via `AuthorRepository`
4. Link authors to book via `BookRepository.SetBookAuthors`
5. Create `CalibreBookMapping` to track the relationship

### Concurrency

- Share one `CalibreSyncService` between the API and scheduler so its per-library
  lock prevents overlapping scans in the server process.
- `SyncAsync` starts sync in a background goroutine, returns immediately with status "running"
- `Sync` runs synchronously (used in tests and by the watcher)

---

## Filesystem Watcher

`calibre.Watcher` uses `fsnotify` to monitor a Calibre library directory:

- Watches for Write/Create/Rename events on `metadata.db` only
- Debounces rapid events before firing the callback
- If a queued-event drain reaches its cap, treat the queue state as
  inconclusive and extend debounce; do not fire until a drain proves settled
- Call `Start()` to begin watching in a background goroutine
- Call `Stop()` to shut down (safe to call multiple times via `sync.Once`)

---

## API Routes

All routes are under `/api/calibre/libraries`:

| Method | Path                                      | Handler        |
| ------ | ----------------------------------------- | -------------- |
| GET    | `/api/calibre/libraries`                  | ListLibraries  |
| POST   | `/api/calibre/libraries`                  | CreateLibrary  |
| GET    | `/api/calibre/libraries/:id`              | GetLibrary     |
| PUT    | `/api/calibre/libraries/:id`              | UpdateLibrary  |
| DELETE | `/api/calibre/libraries/:id`              | DeleteLibrary  |
| POST   | `/api/calibre/libraries/:id/sync`         | TriggerSync    |
| GET    | `/api/calibre/libraries/:id/sync/history` | GetSyncHistory |

`CreateLibrary` validates that the path exists, is a directory, and contains `metadata.db`.

---

## Common Pitfalls

| Pitfall                              | Why                                               |
| ------------------------------------ | ------------------------------------------------- |
| Writing to `metadata.db` directly    | Corrupts Calibre's internal state                 |
| Forgetting `sql.Null*` types         | Calibre columns are heavily nullable              |
| Hardcoding timestamp formats         | Calibre produces multiple ISO variants            |
| Not checking `calibre_book_mappings` | Leads to duplicate imports on re-sync             |
| Skipping `validateLibraryPath`       | Path must exist, be a directory, have metadata.db |

---

## Related Skills

- [go-sqlite](./go-sqlite.md) -- SQLite connection patterns and PRAGMAs
- [go-error-handling](./go-error-handling.md) -- wrapping errors from Calibre operations
- [go-concurrency](./go-concurrency.md) -- sync mutex patterns used in CalibreSyncService
- [go-testing-patterns](./go-testing-patterns.md) -- testing Calibre reader with temp databases
- [media-source-coverage](./media-source-coverage.md) -- Calibre-synced books must surface via the sources registry, badges, filters, and Dashboard stats; this skill pins that invariant
- [source-connector-contract](./source-connector-contract.md) -- invariant 9a:
  the Calibre sync path writes editions exclusively via
  `EditionsRepository.UpsertByBookSourceFormat` (migration 021 dedup contract)

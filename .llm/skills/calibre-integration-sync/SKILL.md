---
name: "calibre-integration-sync"
description: "Calibre sync pipeline, watcher, and API routes: migration 004 STRICT tables, doSync mapping/title-baseline/divergence flow, importBook author-linking steps, shared CalibreSyncService with per-library lock and SyncAsync, fsnotify watcher with debounced drain-cap semantics, and the /api/calibre/libraries route table with CreateLibrary validation. Use when changing the sync service, watcher, or Calibre REST endpoints."
metadata:
  trigger: "CalibreSyncService, doSync, importBook, calibre_sync_log, calibre_book_mappings, SyncAsync, fsnotify watcher, debounce, /api/calibre/libraries, TriggerSync, GetSyncHistory"
  category: "feature"
---

# Skill: Calibre Integration — Sync, Watcher & API

Child of [calibre-integration](../calibre-integration/SKILL.md); the architecture overview
and enablement toggle live in the parent.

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

## Filesystem Watcher

`calibre.Watcher` uses `fsnotify` to monitor a Calibre library directory:

- Watches for Write/Create/Rename events on `metadata.db` only
- Debounces rapid events before firing the callback
- If a queued-event drain reaches its cap, treat the queue state as
  inconclusive and extend debounce; do not fire until a drain proves settled
- Call `Start()` to begin watching in a background goroutine
- Call `Stop()` to shut down (safe to call multiple times via `sync.Once`)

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

## Related Skills

- [calibre-integration](../calibre-integration/SKILL.md) — parent skill: architecture,
  enablement toggle, pitfalls.
- [calibre-integration-read-write](../calibre-integration-read-write/SKILL.md) —
  the Reader/Writer/Mapper primitives this pipeline uses.
- [calibre-multi-library](../calibre-multi-library/SKILL.md) — the
  multi-library identity/presence layer above this sync model.
- [go-concurrency](../go-concurrency/SKILL.md) — sync mutex patterns used in
  CalibreSyncService.

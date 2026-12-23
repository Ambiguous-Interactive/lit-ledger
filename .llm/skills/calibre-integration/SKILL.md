---
name: "calibre-integration"
description: "Calibre library integration patterns for reading, writing, and syncing"
metadata:
  trigger: "calibre, calibredb, metadata.db, ebook sync, library sync"
  category: "feature"
---

# Skill: Calibre Integration

**Trigger**: When working on Calibre integration features.

---

## Related: Dependency Auto-Host

Calibre is now one of the auto-hosted dependencies managed by the
supervisor sidecar. See [dependency-autohost](../dependency-autohost/SKILL.md)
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

```text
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

The read/write/mapper contracts live in
[calibre-integration-read-write](../calibre-integration-read-write/SKILL.md);
the sync flow, watcher, and API routes live in
[calibre-integration-sync](../calibre-integration-sync/SKILL.md).

## Children

| Child                                                                        | Covers                                                                                        |
| ---------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| [calibre-integration-read-write](../calibre-integration-read-write/SKILL.md) | Read-only SQLite reader conventions, calibredb CLI writer safety rules, mapper behaviors      |
| [calibre-integration-sync](../calibre-integration-sync/SKILL.md)             | Migration 004 tables, doSync/importBook flows, sync concurrency, fsnotify watcher, API routes |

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

- [go-sqlite](../go-sqlite/SKILL.md) -- SQLite connection patterns and PRAGMAs
- [go-error-handling](../go-error-handling/SKILL.md) -- wrapping errors from Calibre operations
- [go-concurrency](../go-concurrency/SKILL.md) -- sync mutex patterns used in CalibreSyncService
- [go-testing-patterns](../go-testing-patterns/SKILL.md) -- testing Calibre reader with temp databases
- [media-source-coverage](../media-source-coverage/SKILL.md) -- Calibre-synced books must surface via the sources registry, badges, filters, and Dashboard stats; this skill pins that invariant
- [source-connector-contract](../source-connector-contract/SKILL.md) -- invariant 9a:
  the Calibre sync path writes editions exclusively via
  `EditionsRepository.UpsertByBookSourceFormat` (migration 021 dedup contract)

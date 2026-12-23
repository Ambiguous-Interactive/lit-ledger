---
name: "calibre-integration-read-write"
description: "Calibre read/write conventions: metadata.db opened read-only via SQLite DSN with 4-connection pool and multi-layout timestamp parsing, all writes through the calibredb CLI (never direct metadata.db writes) with field whitelist and path validation, and the MapBook/MapIdentifiers domain conversion rules (import timestamps, cover path guard, ISBN classification). Use when changing internal/calibre reader, writer, or mapper code."
metadata:
  trigger: "calibre reader, metadata.db read-only, sql.Null, parseTimeField, calibredb CLI, validFields whitelist, validateLibraryPath, MapBook, MapIdentifiers, asin, cover.jpg"
  category: "feature"
---

# Skill: Calibre Integration — Read/Write/Mapper

Child of [calibre-integration](SKILL.md); the architecture overview,
enablement toggle, and common pitfalls live in the parent.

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

## Related Skills

- [calibre-integration](SKILL.md) — parent skill: architecture,
  enablement toggle, pitfalls.
- [calibre-integration-sync](../calibre-integration-sync/SKILL.md) — the sync
  pipeline that consumes the Reader and Writer.
- [go-sqlite](../go-sqlite/SKILL.md) — SQLite connection patterns and PRAGMAs.

---
name: "library-data-model-core-tables"
description: "Core library schema from migration 001: books/authors/publishers/series/categories/tags tables, join tables, the typed identifiers table, the Edition -> BookInstance -> DigitalFile hierarchy with migration 021/022 dedupe and work_key rules, lending/loans, metadata and config tables, and the books_fts FTS5 setup with trigger sync and MATCH query pattern. Use when writing queries against or extending the core library tables."
metadata:
  trigger: "core tables, 001_initial_schema, books table, book_authors, identifiers table, editions hierarchy, BookInstance, DigitalFile, editions_unique_bst, work_key, loans, custom_metadata, books_fts, FTS5, sanitizeFTSQuery"
  category: "feature"
---

# Skill: Library Data Model — Core Tables

Child of [library-data-model](SKILL.md); the schema conventions,
repository patterns, and later migrations live in the parent and in
[library-data-model-migrations](../library-data-model-migrations/SKILL.md).

## Core Tables (001_initial_schema)

### Book and Related Entities

| Table        | Purpose                          | Key Columns                               |
| ------------ | -------------------------------- | ----------------------------------------- |
| `books`      | Central catalog entry (a "work") | title, subtitle, description, language    |
| `authors`    | People who contribute to books   | name, sort_name, external_ids (JSON)      |
| `publishers` | Publishing entities              | name (UNIQUE)                             |
| `series`     | Named sequences of related books | name, description                         |
| `categories` | Hierarchical classification      | name, parent_id (self-ref), slug (UNIQUE) |
| `tags`       | User-defined labels              | name (UNIQUE), color                      |
| `contacts`   | People for lending               | name, email, phone                        |

### Join Tables (Many-to-Many)

| Table             | Links                | Extra Columns                                       |
| ----------------- | -------------------- | --------------------------------------------------- |
| `book_authors`    | books <-> authors    | `role` CHECK (author/editor/illustrator/translator) |
| `book_publishers` | books <-> publishers | --                                                  |
| `book_categories` | books <-> categories | --                                                  |
| `book_tags`       | books <-> tags       | --                                                  |
| `book_series`     | books <-> series     | `position` (REAL, for ordering)                     |

PK for join tables is the composite of both FKs (plus `role` for book_authors).

### Identifiers

`identifiers` stores typed external IDs for books:

```sql
type CHECK: isbn10, isbn13, lccn, oclc, openlibrary, google, asin, librarything, custom
UNIQUE(book_id, type, value)
```

A book can have multiple identifiers of the same type (e.g., two ISBN-13s for different printings).

### Edition -> BookInstance -> DigitalFile Hierarchy

```text
Book (work)
  └── Edition (format/printing: hardcover, paperback, epub, pdf, mobi, cbz, cbr, djvu, azw3, audiobook, other)
        ├── BookInstance (physical copy: condition, location, acquisition info)
        └── DigitalFile (file on disk: file_path, file_size, file_hash, calibre_id)
```

- `editions.is_physical` distinguishes physical vs. digital formats
- `editions.isbn` is optional (edition-level ISBN, separate from the identifiers table)
- `book_instances.is_active` soft-deletes copies
- `digital_files.calibre_id` links to Calibre for sync
- PR-4 (migration 021) added `editions.source_id`, `editions.external_id`,
  `editions.created_at`, and a partial UNIQUE index on
  `(book_id, source_id, COALESCE(format,''))` so the same work arriving
  from two sources folds onto one Book row with two Editions. Migration
  022 tightened the canonicalization expression to
  `COALESCE(NULLIF(TRIM(format), ''), 'other')` so NULL / empty /
  whitespace-only format values all collapse onto the `'other'`
  sentinel — the same canonical key
  `EditionsRepository.UpsertByBookSourceFormat` writes at runtime. The
  canonicalization contract is: empty, whitespace-only, and NULL
  `format` inputs all resolve to the string `'other'` on both write
  and index lookup.
- The dedupe path keys on `books.work_key` (nullable, indexed). The key
  prefers a normalized ISBN-13 (ISBN-10 lifted via 978 prefix), else a
  NFKD-decomposed + punctuation-stripped + whitespace-collapsed
  `title|author` pair. See `internal/services/workkey.go`.
- `BookRepository.RecomputeMediaTypeFromEditions` classifies existing
  editions in the transaction that updates the book, so connector sync
  can account for an EPUB published concurrently. Initial creation uses
  `DeriveMediaType(formats, source)` before any edition row lands.

### Lending

```sql
loans: book_instance_id -> contact_id
  type CHECK: lend, give, borrow
  date_out (required), expected_return_date, actual_return_date (nullable)
```

`contact_id` uses `ON DELETE RESTRICT` (cannot delete a contact with active loans).

### Metadata and Configuration

| Table              | Purpose                                                                 |
| ------------------ | ----------------------------------------------------------------------- |
| `custom_metadata`  | User-defined key/value pairs per book (typed: text/number/date/boolean) |
| `metadata_sources` | Tracks where enriched metadata came from (openlibrary, google, etc.)    |
| `app_config`       | Key/value application settings                                          |
| `import_history`   | Records of data import operations                                       |

## Full-Text Search (FTS5)

`books_fts` is a content-sync FTS5 table mirroring `books`:

```sql
CREATE VIRTUAL TABLE books_fts USING fts5(
    title, subtitle, description,
    content='books', content_rowid='id'
);
```

Three triggers (`books_ai`, `books_ad`, `books_au`) keep FTS in sync on INSERT/DELETE/UPDATE. Query via:

```sql
SELECT b.id, b.title, b.subtitle, b.description, b.page_count, b.language,
       b.publication_date, b.cover_image_path, b.summary, b.rating,
       b.cover_image_url, b.publisher_id, b.series_id, b.series_position,
       b.source, b.media_type, b.created_at, b.updated_at, b.cover_generation
FROM books_fts fts
JOIN books b ON b.id = fts.rowid
WHERE books_fts MATCH ? ORDER BY rank, b.id ASC
```

Always sanitize user input for FTS5 MATCH (see `sanitizeFTSQuery` in `internal/db/books.go`). Repository SQL must enumerate projections; avoid `SELECT *` / `b.*` so added columns cannot change scan arity or order during rolling deploys.

## Related Skills

- [library-data-model](SKILL.md) — parent skill: conventions and
  repository patterns.
- [library-data-model-migrations](../library-data-model-migrations/SKILL.md) —
  tables added by migrations 002-011.
- [source-connector-contract](../source-connector-contract/SKILL.md) —
  invariant 9a: edition writes go through
  `EditionsRepository.UpsertByBookSourceFormat`.

# Skill: Library Data Model

<!-- trigger: library data model, domain model, book schema, database tables, relationships | Library schema, table relationships, and data conventions | Feature -->

**Trigger**: When modifying, extending, or querying the library data model.

---

## When to Use

- Adding new tables or columns to the schema
- Writing queries that join across domain entities
- Building API endpoints that return related data
- Understanding the Book -> Edition -> Instance/DigitalFile hierarchy

## When NOT to Use

- SQLite driver/connection setup (use [go-sqlite](./go-sqlite.md))
- General Go patterns unrelated to the domain model

---

## Conventions

- **STRICT tables**: Every `CREATE TABLE` uses `STRICT` (enforces column types)
- **Integer IDs**: All primary keys are `INTEGER PRIMARY KEY` (auto-increment)
- **Default library fallback**: read-side authorization uses
  `AuthPrincipal.LibraryRole`/`IsLibraryAdminOf`, `BookRepository` scans
  normalize stored zero IDs through `models.NormalizeLibraryIDForRead`,
  `NotificationRepository` normalizes nullable scoped library IDs on read,
  book-scoped filters use `libraryFilterSQL`, and membership-scoped SQL filters
  use `libraryIDsIncludingLegacyDefault` so legacy `library_id=0` rows are
  treated as `models.DefaultLibraryID`
- **Timestamps**: `INTEGER` storing Unix milliseconds via `models.UnixTime` (Scanner/Valuer)
- **ISBNs are optional**: Books do NOT have an ISBN column. Use the `identifiers` table with `type` = `isbn10` or `isbn13` and a `value`
- **Nullable strings**: Go uses `sql.NullString` for scanning; helper `nullString()` for writing
- **ON DELETE CASCADE**: Join tables and child entities cascade-delete with the parent
- **Foreign keys**: Enforced per-connection via `PRAGMA foreign_keys = ON`
- **Migrations**: Sequential `NNN_name.sql` files in `internal/db/migrations/`

---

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

```
type CHECK: isbn10, isbn13, lccn, oclc, openlibrary, google, asin, librarything, custom
UNIQUE(book_id, type, value)
```

A book can have multiple identifiers of the same type (e.g., two ISBN-13s for different printings).

### Edition -> BookInstance -> DigitalFile Hierarchy

```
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

```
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

---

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

---

## Additional Tables (Migrations 002-011)

### 002: Seed Categories

Eight system-seeded top-level categories: Book, Comic, Graphic Novel, Zine, Manga, Art Book, Magazine, Audiobook. Users add sub-categories via `parent_id`.

### 003: Backup History

`backup_history` tracks DB backup operations (filename, size, status, timing).

### 004: Calibre Integration

| Table                   | Purpose                                      |
| ----------------------- | -------------------------------------------- |
| `calibre_libraries`     | Configured Calibre library paths             |
| `calibre_sync_log`      | Per-sync run stats (added/updated/skipped)   |
| `calibre_book_mappings` | Maps calibre_book_id <-> book_id per library |

### 005: LLM Embeddings

| Table             | Purpose                                                     |
| ----------------- | ----------------------------------------------------------- |
| `book_embeddings` | Vector embeddings stored as BLOB, keyed by (book_id, model) |
| `recommendations` | LLM-generated book recommendations with confidence scores   |

### 006: Ebook Sync

| Table                | Purpose                                               |
| -------------------- | ----------------------------------------------------- |
| `ebook_sync_configs` | Folder-watch or webhook ingestion configs             |
| `ebook_sync_events`  | Individual file ingestion events with status tracking |

### 007: Mega Library Backup

| Table                  | Purpose                                        |
| ---------------------- | ---------------------------------------------- |
| `mega_backup_history`  | Full library backup runs with file/byte counts |
| `mega_backup_manifest` | Per-file manifest entries with SHA-256 hashes  |

### 008-011: Notifications and Push

| Table                      | Purpose                                            |
| -------------------------- | -------------------------------------------------- |
| `notifications`            | In-app notifications (type, category, read status) |
| `user_ratings`             | 1-5 star ratings per book (UNIQUE book_id)         |
| `user_reviews`             | Written reviews with spoiler flag                  |
| `reading_status`           | want_to_read / reading / read / abandoned          |
| `personal_recommendations` | User-to-contact book recommendations               |
| `recommendation_cache`     | Cached external recommendation results             |
| `push_subscriptions`       | Web Push (VAPID) browser subscriptions             |
| `device_registrations`     | Mobile push via AWS SNS (android/ios)              |

---

## Repository Patterns

Each domain area has a `*Repository` struct in `internal/db/`:

```go
type BookRepository struct { db *DB }
func NewBookRepository(db *DB) *BookRepository
```

- **Reads** use `db.Reader()` (multi-connection pool)
- **Writes** use `db.Writer()` (single-connection pool)
- **Set-style joins**: Delete-all-then-insert in a transaction (e.g., `SetBookAuthors`, `SetBookTags`)
- **Pagination**: call `normalizePagination` / `normalizeUnboundedPagination`; use `LIMIT ? OFFSET ?` with a unique `ORDER BY` tie-breaker plus a separate `SELECT COUNT(*)` query for totals
- **Filtering**: Dynamic query building with `strings.Builder` and conditional JOINs
- **ErrNotFound**: Returned when `sql.ErrNoRows` or `RowsAffected() == 0`

---

## Related Skills

- [go-sqlite](./go-sqlite.md) -- driver, PRAGMAs, connection pooling
- [go-sqlite-operations](./go-sqlite-operations.md) -- schema, types, indexing, backups
- [go-error-handling](./go-error-handling.md) -- wrapping database errors
- [go-testing-patterns](./go-testing-patterns.md) -- database test isolation
- [source-connector-contract](./source-connector-contract.md) -- invariant 9a:
  edition writes go through `EditionsRepository.UpsertByBookSourceFormat`;
  raw `INSERT/UPDATE editions` is forbidden (migration 021 dedup contract)

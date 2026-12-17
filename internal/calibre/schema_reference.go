package calibre

// CanonicalCalibreSchema is a faithful reproduction of the subset of
// Calibre's real `metadata.db` schema that the reader (`reader.go`)
// queries today. The constant body below is the source of truth for the
// exact table list — do not re-enumerate table names in this doc comment
// (they drift when the reader grows new queries).
//
// Synced from kovidgoyal/calibre@d992305e8ed892606604f210443b25cb0582cc08
// (resources/metadata_sqlite.sql); last re-sync 2026-04-14 (Wave-3 Calibre
// importer expansion). Re-sync on Calibre major version bumps or whenever
// the reader grows a new query — update this line with the new upstream
// commit SHA and date, but do not enumerate table names (git blame
// preserves the per-line history).
//
// Source of truth:
//
//	https://github.com/kovidgoyal/calibre/blob/master/resources/metadata_sqlite.sql
//
// Why this exists: the Calibre reader was previously shipped with queries that
// referenced `b.isbn` AND `b.lccn` -- neither column exists on Calibre's real
// `books` table. ISBN / LCCN values live in the `identifiers` table (type =
// 'isbn' / 'lccn'). The bugs escaped unit tests because those tests used a
// hand-rolled minimal schema that happened to include whichever phantom
// columns the query referenced. Tests built against CanonicalCalibreSchema
// would have failed the bug-introducing commit.
//
// Fidelity notes:
//   - Only tables the reader queries are reproduced. Upstream tables that
//     the reader has never touched (feeds, custom columns, preferences,
//     and similar bookkeeping schemas) are intentionally omitted; if the
//     reader grows a query against any of them, add the table here in the
//     same commit.
//   - Triggers, views, and virtual tables (e.g. FTS) from upstream are not
//     replicated -- the reader does not depend on them.
//   - Default values and UNIQUE constraints are preserved verbatim so any
//     "extra column" / "extra table" drift test runs against the real-world
//     shape.
//   - If this constant is edited, the diff MUST cite the upstream commit
//     SHA / date in the comment update above.
const CanonicalCalibreSchema = `
CREATE TABLE books (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    title     TEXT NOT NULL DEFAULT 'Unknown' COLLATE NOCASE,
    sort      TEXT COLLATE NOCASE,
    timestamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    pubdate   TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    series_index REAL NOT NULL DEFAULT 1.0,
    author_sort TEXT COLLATE NOCASE,
    path TEXT NOT NULL DEFAULT '',
    uuid TEXT,
    has_cover BOOL DEFAULT 0,
    last_modified TIMESTAMP NOT NULL DEFAULT '2000-01-01 00:00:00+00:00');
CREATE TABLE authors (
    id    INTEGER PRIMARY KEY,
    name  TEXT NOT NULL COLLATE NOCASE,
    sort  TEXT COLLATE NOCASE,
    link  TEXT NOT NULL DEFAULT '',
    UNIQUE(name));
CREATE TABLE books_authors_link (
    id     INTEGER PRIMARY KEY,
    book   INTEGER NOT NULL,
    author INTEGER NOT NULL,
    UNIQUE(book, author));
CREATE TABLE identifiers (
    id     INTEGER PRIMARY KEY,
    book   INTEGER NOT NULL,
    type   TEXT NOT NULL DEFAULT 'isbn' COLLATE NOCASE,
    val    TEXT NOT NULL COLLATE NOCASE,
    UNIQUE(book, type));
CREATE TABLE data (
    id                INTEGER PRIMARY KEY,
    book              INTEGER NOT NULL,
    format            TEXT NOT NULL COLLATE NOCASE,
    uncompressed_size INTEGER NOT NULL,
    name              TEXT NOT NULL,
    UNIQUE(book, format));
CREATE TABLE comments (
    id   INTEGER PRIMARY KEY,
    book INTEGER NOT NULL,
    text TEXT NOT NULL COLLATE NOCASE,
    UNIQUE(book));
CREATE TABLE languages (
    id        INTEGER PRIMARY KEY,
    lang_code TEXT NOT NULL COLLATE NOCASE,
    UNIQUE(lang_code));
CREATE TABLE books_languages_link (
    id         INTEGER PRIMARY KEY,
    book       INTEGER NOT NULL,
    lang_code  INTEGER NOT NULL,
    item_order INTEGER NOT NULL DEFAULT 0,
    UNIQUE(book, lang_code));
CREATE TABLE ratings (
    id     INTEGER PRIMARY KEY,
    rating INTEGER CHECK(rating > -1 AND rating < 11),
    UNIQUE(rating));
CREATE TABLE books_ratings_link (
    id     INTEGER PRIMARY KEY,
    book   INTEGER NOT NULL,
    rating INTEGER NOT NULL,
    UNIQUE(book, rating));
CREATE TABLE publishers (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL COLLATE NOCASE,
    sort TEXT COLLATE NOCASE,
    UNIQUE(name));
CREATE TABLE books_publishers_link (
    id        INTEGER PRIMARY KEY,
    book      INTEGER NOT NULL,
    publisher INTEGER NOT NULL,
    UNIQUE(book));
CREATE TABLE series (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL COLLATE NOCASE,
    sort TEXT COLLATE NOCASE,
    UNIQUE(name));
CREATE TABLE books_series_link (
    id     INTEGER PRIMARY KEY,
    book   INTEGER NOT NULL,
    series INTEGER NOT NULL,
    UNIQUE(book));
CREATE TABLE tags (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL COLLATE NOCASE,
    UNIQUE (name));
CREATE TABLE books_tags_link (
    id   INTEGER PRIMARY KEY,
    book INTEGER NOT NULL,
    tag  INTEGER NOT NULL,
    UNIQUE(book, tag));
`

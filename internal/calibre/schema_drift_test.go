package calibre

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	dbpkg "github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

// openCanonicalDB creates a temp sqlite file, runs the canonical Calibre
// schema against it, and returns an opened Reader. Separate helper so
// the happy-path and negative-drift tests don't duplicate the boilerplate.
func openCanonicalDB(t *testing.T, extraSchema string) *Reader {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "metadata.db")

	raw, err := sql.Open(dbpkg.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening raw sqlite db: %v", err)
	}
	if _, err := raw.Exec(CanonicalCalibreSchema); err != nil {
		_ = raw.Close()
		t.Fatalf("applying canonical schema: %v", err)
	}
	if extraSchema != "" {
		if _, err := raw.Exec(extraSchema); err != nil {
			_ = raw.Close()
			t.Fatalf("applying extra schema: %v", err)
		}
	}
	// A single book so LEFT JOIN on comments has a row to attach to
	// (comments with UNIQUE(book) would reject duplicates anyway).
	if _, err := raw.Exec(
		`INSERT INTO books (id, title, sort, uuid) VALUES (1, 'Canonical Probe', 'Canonical Probe', 'source-book-uuid');`,
	); err != nil {
		_ = raw.Close()
		t.Fatalf("inserting canonical book row: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("closing raw sqlite db: %v", err)
	}

	reader, err := NewReader(dbPath)
	if err != nil {
		t.Fatalf("NewReader(canonical): %v", err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	return reader
}

// TestSchemaDrift_ListBooks_AgainstCanonicalCalibreSchema exercises the
// reader against an upstream-faithful Calibre schema (see
// schema_reference.go). This is the test that would have caught the
// `b.isbn` regression — the canonical schema has `isbn` on `books` so
// querying it happens to work there, but the test asserts no SQL error
// and exercises every scanned column. The sibling negative-drift test
// proves the reader tolerates extra columns / extra tables too.
//
// If this test ever fails with "no such column", the reader has started
// referencing a column that is NOT present in Calibre's actual schema —
// roll back the read change, or land a matching Calibre upgrade doc.
func TestSchemaDrift_ListBooks_AgainstCanonicalCalibreSchema(t *testing.T) {
	t.Parallel()
	reader := openCanonicalDB(t, "")
	ctx := context.Background()
	books, err := reader.ListBooks(ctx)
	if err != nil {
		t.Fatalf("ListBooks against canonical schema: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("ListBooks returned %d rows, want 1", len(books))
	}
	if books[0].ID != 1 {
		t.Errorf("books[0].ID = %d, want 1", books[0].ID)
	}
	if books[0].Title != "Canonical Probe" {
		t.Errorf("books[0].Title = %q, want %q", books[0].Title, "Canonical Probe")
	}
	if books[0].UUID != "source-book-uuid" {
		t.Errorf("books[0].UUID = %q, want source UUID", books[0].UUID)
	}
	book, err := reader.GetBook(ctx, 1)
	if err != nil || book.UUID != books[0].UUID {
		t.Fatalf("GetBook UUID = %+v, err=%v", book, err)
	}
}

func TestSchemaDrift_RejectsUnreadableBooksSchema(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "metadata.db")
	raw, err := sql.Open(dbpkg.DriverName(), path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.ExecContext(t.Context(), `CREATE VIEW books AS SELECT * FROM books`)
	closeErr := raw.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("preparing unreadable books schema, create=%v close=%v", err, closeErr)
	}
	reader, err := NewReader(path)
	if err == nil {
		_ = reader.Close()
		t.Fatal("NewReader succeeded with an unreadable books schema")
	}
	if !strings.Contains(err.Error(), "checking calibre book UUID column") {
		t.Fatalf("NewReader error = %v, want the schema probe error", err)
	}
}

func TestSchemaDrift_BookQueriesReportMissingColumns(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "metadata.db")
	raw, err := sql.Open(dbpkg.DriverName(), path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.ExecContext(t.Context(), `CREATE TABLE books (uuid TEXT)`)
	closeErr := raw.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("preparing incomplete books schema, create=%v close=%v", err, closeErr)
	}
	reader, err := NewReader(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	if _, err := reader.ListBooks(t.Context()); err == nil {
		t.Error("ListBooks succeeded against an incomplete schema")
	}
	if _, err := reader.GetBook(t.Context(), 1); err == nil {
		t.Error("GetBook succeeded against an incomplete schema")
	}
}

// TestSchemaDrift_ToleratesPhantomExtraColumn is the primary negative half
// of the guardrail: we ALTER TABLE books to add a new column mimicking a
// future Calibre release ("books.future_field_from_calibre_8") and confirm
// ListBooks still runs clean. This actually proves scanBook's fixed-count
// Scan survives a Calibre-side column addition — the reader must select
// specific columns (not SELECT b.*) so new upstream columns do not break
// the destination-slice arity.
//
// A regression here would typically look like "expected 11 destination
// arguments in Scan, not 12" the moment anyone "simplifies" the query to
// SELECT b.*, c.text.
func TestSchemaDrift_ToleratesPhantomExtraColumn(t *testing.T) {
	t.Parallel()
	const phantomColumn = `
ALTER TABLE books ADD COLUMN future_field_from_calibre_8 TEXT DEFAULT '';
`
	reader := openCanonicalDB(t, phantomColumn)
	ctx := context.Background()
	books, err := reader.ListBooks(ctx)
	if err != nil {
		t.Fatalf("ListBooks against canonical+phantom-column schema: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("ListBooks returned %d rows, want 1 (phantom columns must not perturb the main read)", len(books))
	}
}

// TestSchemaDrift_ToleratesPhantomExtraSchema keeps the table-level variant
// too so the assertion covers both "new table in the same db" and "new
// column on books". The column test (above) is the primary guardrail; this
// test additionally proves a sibling new table does not confuse the reader.
func TestSchemaDrift_ToleratesPhantomExtraSchema(t *testing.T) {
	t.Parallel()
	const phantom = `
CREATE TABLE zzz_phantom (
    id INTEGER PRIMARY KEY,
    whatever TEXT,
    added_by_future_calibre TEXT
);
`
	reader := openCanonicalDB(t, phantom)
	ctx := context.Background()
	books, err := reader.ListBooks(ctx)
	if err != nil {
		t.Fatalf("ListBooks against canonical+phantom schema: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("ListBooks returned %d rows, want 1 (phantom tables must not perturb the main read)", len(books))
	}
}

// TestSchemaDrift_GetBookIdentifiers_AgainstCanonicalCalibreSchema
// exercises the identifiers path against the real schema shape. If the
// reader's identifier query drifts (e.g. selecting `identifier` instead
// of `val`, the actual upstream column), the test fails.
func TestSchemaDrift_GetBookIdentifiers_AgainstCanonicalCalibreSchema(t *testing.T) {
	t.Parallel()
	reader := openCanonicalDB(t, "INSERT INTO identifiers (id, book, type, val) VALUES (1, 1, 'isbn', '9780134190440');")
	ctx := context.Background()
	ids, err := reader.GetBookIdentifiers(ctx, 1)
	if err != nil {
		t.Fatalf("GetBookIdentifiers against canonical schema: %v", err)
	}
	if len(ids) != 1 || ids[0].Type != "isbn" || ids[0].Value != "9780134190440" {
		t.Fatalf("unexpected identifiers: %+v", ids)
	}
}

// TestSchemaDrift_GetBookLanguage_AgainstCanonicalCalibreSchema seeds a
// languages row + books_languages_link row against the canonical schema
// and asserts GetBookLanguage returns the lang_code. If the reader grows a
// reference to a column that isn't on languages / books_languages_link,
// the test fails immediately — this is the guardrail that the Wave-3
// review called out as missing.
func TestSchemaDrift_GetBookLanguage_AgainstCanonicalCalibreSchema(t *testing.T) {
	t.Parallel()
	reader := openCanonicalDB(t, `
		INSERT INTO languages (id, lang_code) VALUES (1, 'eng');
		INSERT INTO books_languages_link (id, book, lang_code, item_order) VALUES (1, 1, 1, 0);
	`)
	ctx := context.Background()
	lang, err := reader.GetBookLanguage(ctx, 1)
	if err != nil {
		t.Fatalf("GetBookLanguage against canonical schema: %v", err)
	}
	if lang != "eng" {
		t.Fatalf("GetBookLanguage = %q, want %q", lang, "eng")
	}
}

// TestSchemaDrift_GetBookRating_AgainstCanonicalCalibreSchema exercises
// the ratings join against the real upstream schema (rating INTEGER
// CHECK(rating > -1 AND rating < 11)). 8/10 should surface as 4.0 on the
// 0.0–5.0 scale.
func TestSchemaDrift_GetBookRating_AgainstCanonicalCalibreSchema(t *testing.T) {
	t.Parallel()
	reader := openCanonicalDB(t, `
		INSERT INTO ratings (id, rating) VALUES (1, 8);
		INSERT INTO books_ratings_link (id, book, rating) VALUES (1, 1, 1);
	`)
	ctx := context.Background()
	got, err := reader.GetBookRating(ctx, 1)
	if err != nil {
		t.Fatalf("GetBookRating against canonical schema: %v", err)
	}
	if got == nil {
		t.Fatalf("GetBookRating = nil, want 4.0")
	}
	if got != nil && *got != 4.0 {
		t.Fatalf("GetBookRating = %v, want 4.0", *got)
	}
}

// TestSchemaDrift_GetBookPublisher_AgainstCanonicalCalibreSchema confirms
// the publisher join reads publishers.name via books_publishers_link.
func TestSchemaDrift_GetBookPublisher_AgainstCanonicalCalibreSchema(t *testing.T) {
	t.Parallel()
	reader := openCanonicalDB(t, `
		INSERT INTO publishers (id, name, sort) VALUES (1, 'Penguin Classics', 'Penguin Classics');
		INSERT INTO books_publishers_link (id, book, publisher) VALUES (1, 1, 1);
	`)
	ctx := context.Background()
	got, err := reader.GetBookPublisher(ctx, 1)
	if err != nil {
		t.Fatalf("GetBookPublisher against canonical schema: %v", err)
	}
	if got != "Penguin Classics" {
		t.Fatalf("GetBookPublisher = %q, want %q", got, "Penguin Classics")
	}
}

// TestSchemaDrift_GetBookSeries_AgainstCanonicalCalibreSchema joins
// series / books_series_link / books (for series_index) against the
// canonical schema. Catches any drift on series.name / series.sort or
// books.series_index.
func TestSchemaDrift_GetBookSeries_AgainstCanonicalCalibreSchema(t *testing.T) {
	t.Parallel()
	// Note: openCanonicalDB inserts book id=1 AFTER the extraSchema fires,
	// so we can't UPDATE books here; we settle for asserting Name, which
	// is sufficient to catch a drift on series.name / series.sort / the
	// join through books_series_link. The SeriesIndex read (books.series_index)
	// defaults to 1.0 via CanonicalCalibreSchema, matching the inserted
	// probe row.
	reader := openCanonicalDB(t, `
		INSERT INTO series (id, name, sort) VALUES (1, 'Foundation', 'Foundation');
		INSERT INTO books_series_link (id, book, series) VALUES (1, 1, 1);
	`)
	ctx := context.Background()
	got, err := reader.GetBookSeries(ctx, 1)
	if err != nil {
		t.Fatalf("GetBookSeries against canonical schema: %v", err)
	}
	if got == nil {
		t.Fatalf("GetBookSeries = nil, want Foundation")
	}
	if got != nil && got.Name != "Foundation" {
		t.Errorf("series Name = %q, want %q", got.Name, "Foundation")
	}
	if got != nil && got.SeriesIndex != 1.0 {
		t.Errorf("series Index = %v, want 1.0 (canonical default)", got.SeriesIndex)
	}
}

// TestSchemaDrift_GetBookTags_AgainstCanonicalCalibreSchema joins tags /
// books_tags_link against the canonical schema. The reader orders by
// tags.name, so the asserted list is deterministic.
func TestSchemaDrift_GetBookTags_AgainstCanonicalCalibreSchema(t *testing.T) {
	t.Parallel()
	reader := openCanonicalDB(t, `
		INSERT INTO tags (id, name) VALUES (1, 'classic'), (2, 'fiction');
		INSERT INTO books_tags_link (id, book, tag) VALUES (1, 1, 1), (2, 1, 2);
	`)
	ctx := context.Background()
	got, err := reader.GetBookTags(ctx, 1)
	if err != nil {
		t.Fatalf("GetBookTags against canonical schema: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("GetBookTags returned %d tags, want 2: %v", len(got), got)
	}
	// tags.name is ORDER BY t.name ASC (see reader.GetBookTags): classic, fiction.
	if got[0] != "classic" || got[1] != "fiction" {
		t.Errorf("tags = %v, want [classic fiction]", got)
	}
}

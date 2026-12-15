package db_test

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// newFormatsTestDB opens a fresh DB with migrations applied.
func newFormatsTestDB(t *testing.T) *db.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book-formats.db")
	database, err := db.NewDB(path, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	return database
}

// seedBookForFormats inserts a minimal books row and returns its id.
func seedBookForFormats(t *testing.T, database *db.DB) int64 {
	t.Helper()
	result, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO books (title, source, created_at, updated_at)
		 VALUES ('Test Book', 'manual', 1000, 1000)`,
	)
	if err != nil {
		t.Fatalf("insert books: %v", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}
	return id
}

func TestBookFormatRepository_ReplaceAndList(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	// First Replace with two formats.
	if err := repo.Replace(ctx, bookID, []models.BookFormat{
		{BookID: bookID, Format: "pdf", RelativePath: "Author/Book/Book.pdf", SizeBytes: 2048},
		{BookID: bookID, Format: "epub", RelativePath: "Author/Book/Book.epub", SizeBytes: 1024},
	}); err != nil {
		t.Fatalf("Replace initial: %v", err)
	}

	got, err := repo.ListByBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListByBook initial: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d formats, want 2", len(got))
	}
	// Order asserted: alphabetical ascending.
	if got[0].Format != "epub" || got[1].Format != "pdf" {
		t.Errorf("order = [%s,%s], want [epub,pdf]", got[0].Format, got[1].Format)
	}
	if got[0].SizeBytes != 1024 {
		t.Errorf("epub SizeBytes = %d, want 1024", got[0].SizeBytes)
	}
	if got[1].RelativePath != "Author/Book/Book.pdf" {
		t.Errorf("pdf RelativePath = %q, want %q", got[1].RelativePath, "Author/Book/Book.pdf")
	}

	// Second Replace drops previous rows.
	if err := repo.Replace(ctx, bookID, []models.BookFormat{
		{BookID: bookID, Format: "mobi", RelativePath: "Author/Book/Book.mobi", SizeBytes: 512},
	}); err != nil {
		t.Fatalf("Replace second: %v", err)
	}
	got, err = repo.ListByBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListByBook after Replace: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d formats after Replace, want 1", len(got))
	}
	if got[0].Format != "mobi" {
		t.Errorf("format = %q, want mobi", got[0].Format)
	}
}

func TestBookFormatRepository_ReplaceEmptyClearsAll(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	if err := repo.Replace(ctx, bookID, []models.BookFormat{
		{BookID: bookID, Format: "epub", RelativePath: "x/y.epub"},
	}); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if err := repo.Replace(ctx, bookID, nil); err != nil {
		t.Fatalf("Replace with nil: %v", err)
	}
	got, err := repo.ListByBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListByBook: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("ListByBook returned %d, want 0", len(got))
	}
}

func TestBookFormatRepository_CascadeOnBookDelete(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	if err := repo.Replace(ctx, bookID, []models.BookFormat{
		{BookID: bookID, Format: "epub", RelativePath: "a/b.epub", SizeBytes: 10},
		{BookID: bookID, Format: "pdf", RelativePath: "a/b.pdf", SizeBytes: 20},
	}); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	if _, err := database.Writer().ExecContext(ctx,
		`DELETE FROM books WHERE id = ?`, bookID,
	); err != nil {
		t.Fatalf("delete book: %v", err)
	}

	got, err := repo.ListByBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListByBook after delete: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("ListByBook returned %d, want 0 after cascade delete", len(got))
	}
}

// TestBookFormatRepository_SizeBytesRoundTrip pins the documented
// "0 means size unknown or zero" contract. Regression guard: a prior
// implementation translated SizeBytes==0 to SQL NULL on write and then
// read NULL back into 0, so the round-trip silently collapsed the two
// meanings into one (the write-side NULL was dead code). The write side
// now stores the int64 verbatim; the read side still tolerates legacy
// NULL rows via sql.NullInt64 (see the companion NULL-tolerance test
// below). Callers and the web UI treat 0 uniformly as "no size to show".
func TestBookFormatRepository_SizeBytesRoundTrip(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	cases := []struct {
		name string
		size int64
	}{
		{name: "zero_means_unknown_or_empty", size: 0},
		{name: "one_byte", size: 1},
		{name: "common_epub_size", size: 1_048_576},
		// SQLite's INTEGER is a signed 64-bit type; the driver round-
		// trips math.MaxInt64 exactly, so this pins the high-bit end of
		// the domain. A regression that accidentally scanned through
		// uint64 or truncated to int32 would surface here.
		{name: "max_int64_boundary", size: math.MaxInt64},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if err := repo.Replace(ctx, bookID, []models.BookFormat{
				{BookID: bookID, Format: "epub", RelativePath: "x.epub", SizeBytes: tc.size},
			}); err != nil {
				t.Fatalf("Replace: %v", err)
			}
			listed, err := repo.ListByBook(ctx, bookID)
			if err != nil {
				t.Fatalf("ListByBook: %v", err)
			}
			if len(listed) != 1 {
				t.Fatalf("ListByBook len = %d, want 1", len(listed))
			}
			if listed[0].SizeBytes != tc.size {
				t.Errorf("ListByBook SizeBytes = %d, want %d", listed[0].SizeBytes, tc.size)
			}
			got, err := repo.GetByBookAndFormat(ctx, bookID, "epub")
			if err != nil {
				t.Fatalf("GetByBookAndFormat: %v", err)
			}
			if got.SizeBytes != tc.size {
				t.Errorf("GetByBookAndFormat SizeBytes = %d, want %d", got.SizeBytes, tc.size)
			}
		})
	}
}

// TestBookFormatRepository_LegacyNullSizeBytesScansAsZero proves the read
// side still handles rows written by the prior "0 -> NULL" implementation:
// any pre-existing row whose size_bytes column is SQL NULL must surface as
// SizeBytes == 0, matching the current-write contract. Without this, a
// deploy that switches the write path would orphan every legacy row's
// size into an unhandled nil-pointer scan.
func TestBookFormatRepository_LegacyNullSizeBytesScansAsZero(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO book_formats (book_id, format, relative_path, size_bytes)
		 VALUES (?, 'epub', 'legacy/null.epub', NULL)`,
		bookID,
	); err != nil {
		t.Fatalf("insert legacy NULL row: %v", err)
	}

	listed, err := repo.ListByBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListByBook: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("ListByBook len = %d, want 1", len(listed))
	}
	if listed[0].SizeBytes != 0 {
		t.Errorf("legacy NULL size_bytes scanned as %d, want 0", listed[0].SizeBytes)
	}

	got, err := repo.GetByBookAndFormat(ctx, bookID, "epub")
	if err != nil {
		t.Fatalf("GetByBookAndFormat: %v", err)
	}
	if got.SizeBytes != 0 {
		t.Errorf("GetByBookAndFormat SizeBytes = %d, want 0", got.SizeBytes)
	}
}

func TestBookFormatRepository_GetByBookAndFormat(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	if err := repo.Replace(ctx, bookID, []models.BookFormat{
		{BookID: bookID, Format: "epub", RelativePath: "root/a.epub", SizeBytes: 123},
	}); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	found, err := repo.GetByBookAndFormat(ctx, bookID, "epub")
	if err != nil {
		t.Fatalf("GetByBookAndFormat: %v", err)
	}
	if found.RelativePath != "root/a.epub" {
		t.Errorf("RelativePath = %q, want %q", found.RelativePath, "root/a.epub")
	}

	if _, err := repo.GetByBookAndFormat(ctx, bookID, "pdf"); err == nil {
		t.Error("GetByBookAndFormat(pdf) expected ErrNotFound, got nil")
	}
}

// TestBookFormatRepository_GetByBookAndFormatReturnsErrNotFound pins the
// stronger contract for the missing-row case: the returned error must be
// errors.Is(err, db.ErrNotFound) so callers can branch on the sentinel
// instead of matching on an error substring. Without this, the existing
// "err != nil" assertion in TestBookFormatRepository_GetByBookAndFormat
// tolerates any error type — a future refactor that wrapped sql.ErrNoRows
// without translating it to db.ErrNotFound would silently break every
// download endpoint's 404 path.
func TestBookFormatRepository_GetByBookAndFormatReturnsErrNotFound(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	_, err := repo.GetByBookAndFormat(ctx, bookID, "missing-format")
	if err == nil {
		t.Fatal("GetByBookAndFormat expected error for missing row, got nil")
	}
	if !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("errors.Is(err, db.ErrNotFound) = false; err = %v", err)
	}
}

// TestBookFormatRepository_ReplaceIsAtomicOnInsertFailure proves the
// documented transactional guarantee: when a mid-tx insert fails, the
// original rows survive because the delete+insert run inside a single
// transaction that rolls back as a unit. Without the rollback, the
// DELETE would commit piecemeal and the next ListByBook would return
// zero formats — a strictly-worse outcome than the API error itself,
// because the caller's retry would see an empty format set.
//
// We exercise the failure branch by submitting a slice with a duplicated
// (book_id, format) pair. The second INSERT trips the UNIQUE index on
// book_formats and returns an error; the defer-rollback must then
// restore the pre-Replace state.
func TestBookFormatRepository_ReplaceIsAtomicOnInsertFailure(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	original := []models.BookFormat{
		{BookID: bookID, Format: "epub", RelativePath: "Author/Book/Book.epub", SizeBytes: 1024},
		{BookID: bookID, Format: "pdf", RelativePath: "Author/Book/Book.pdf", SizeBytes: 2048},
	}
	if err := repo.Replace(ctx, bookID, original); err != nil {
		t.Fatalf("seeding initial formats: %v", err)
	}

	// Second Replace carries a duplicated (book_id, format) pair. The
	// second INSERT against the uniqueness index must fail the tx.
	poisoned := []models.BookFormat{
		{BookID: bookID, Format: "mobi", RelativePath: "x/a.mobi", SizeBytes: 10},
		{BookID: bookID, Format: "mobi", RelativePath: "x/b.mobi", SizeBytes: 20},
	}
	err := repo.Replace(ctx, bookID, poisoned)
	if err == nil {
		t.Fatal("Replace with duplicate (book_id, format) pair returned nil err; want UNIQUE violation")
	}
	// Pin the failure mode: the error must be a SQLite UNIQUE-constraint
	// violation. A future schema change that accidentally removed the
	// (book_id, format) UNIQUE index would still leave the rollback
	// guarantee intact (the tx would rollback for some OTHER reason or
	// succeed silently), but the atomic-rollback test would pass against
	// a schema that no longer enforces the invariant the test was built
	// to probe. Asserting on db.IsUniqueConstraintErr surfaces a schema
	// regression as a specific failure rather than silent test-skip.
	if !db.IsUniqueConstraintErr(err) {
		t.Fatalf("Replace err = %v, want db.IsUniqueConstraintErr(err) == true (UNIQUE index on (book_id, format) must still enforce the invariant this test probes)", err)
	}

	// The pre-Replace rows must still be there.
	got, err := repo.ListByBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListByBook after failed Replace: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListByBook returned %d, want 2 (original rows must survive failed Replace)", len(got))
	}
	// Alphabetical order -> epub, pdf.
	if got[0].Format != "epub" || got[1].Format != "pdf" {
		t.Errorf("ListByBook after rollback = [%s, %s], want [epub, pdf]",
			got[0].Format, got[1].Format)
	}
	if got[0].RelativePath != "Author/Book/Book.epub" || got[1].RelativePath != "Author/Book/Book.pdf" {
		t.Errorf("ListByBook rel paths after rollback = [%q, %q], want originals",
			got[0].RelativePath, got[1].RelativePath)
	}
}

// TestBookFormatRepository_ListByBookAlphabeticalRegardlessOfInsertOrder
// widens the existing ordering coverage: insert five formats in a
// deliberately non-alphabetical order, then insert the same set in a
// different non-alphabetical order, and verify ListByBook returns the
// same alphabetically sorted slice both times. This pins the documented
// deterministic-alphabetical-order guarantee against any future refactor
// that removes the ORDER BY or relies on insertion order.
//
// Named "AlphabeticalRegardlessOfInsertOrder" (not "StableOrdering"):
// "stable sort" is a term of art meaning "preserves relative order of
// equal keys," which is not what this test verifies — the test verifies
// that the returned slice is alphabetically sorted by Format regardless
// of how the rows were inserted.
func TestBookFormatRepository_ListByBookAlphabeticalRegardlessOfInsertOrder(t *testing.T) {
	t.Parallel()

	database := newFormatsTestDB(t)
	repo := db.NewBookFormatRepository(database)
	ctx := context.Background()
	bookID := seedBookForFormats(t, database)

	want := []string{"azw3", "cbz", "epub", "mobi", "pdf"}

	runs := [][]string{
		{"pdf", "azw3", "mobi", "cbz", "epub"},
		{"epub", "pdf", "cbz", "mobi", "azw3"},
	}
	for runIdx, order := range runs {
		formats := make([]models.BookFormat, 0, len(order))
		for _, f := range order {
			formats = append(formats, models.BookFormat{
				BookID:       bookID,
				Format:       f,
				RelativePath: "x/" + f,
				SizeBytes:    int64(len(f)),
			})
		}
		if err := repo.Replace(ctx, bookID, formats); err != nil {
			t.Fatalf("run %d: Replace: %v", runIdx, err)
		}
		got, err := repo.ListByBook(ctx, bookID)
		if err != nil {
			t.Fatalf("run %d: ListByBook: %v", runIdx, err)
		}
		if len(got) != len(want) {
			t.Fatalf("run %d: ListByBook len = %d, want %d", runIdx, len(got), len(want))
		}
		for i, f := range want {
			if got[i].Format != f {
				t.Errorf("run %d: ListByBook[%d].Format = %q, want %q", runIdx, i, got[i].Format, f)
			}
		}
	}
}

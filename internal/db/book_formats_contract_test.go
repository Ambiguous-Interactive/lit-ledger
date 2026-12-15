package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	bookFormatContractSlug         = "book_format"
	bookFormatContractTitlePrefix  = "Contract Book Format "
	bookFormatContractTitlePattern = bookFormatContractTitlePrefix + "%"
	bookFormatContractDecoyTitle   = "Seed Decoy Book Format Book"
)

func TestBookFormatRepositoryContract(t *testing.T) {
	runRepositoryContract(t, bookFormatContractSlug, func(t *testing.T, database *DB) {
		cleanBookFormatContractTables(t, database)
		t.Cleanup(func() {
			cleanBookFormatContractTables(t, database)
		})
		runBookFormatRepositoryContract(t, database)
	})
}

func cleanBookFormatContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, bookFormatContractSlug, "")

	ctx := context.Background()
	// Delete book_formats rows first to keep cleanup order-safe even though the
	// FK declares ON DELETE CASCADE; explicit deletion is what the harness
	// pattern wants so a future migration that drops the cascade does not turn
	// cleanup into a silent leak.
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM book_formats
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{bookFormatContractTitlePattern, bookFormatContractDecoyTitle},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ?",
			args:  []any{bookFormatContractTitlePattern},
		},
		{
			// The decoy book uses a literal title that does not match the
			// contract title prefix; clean it explicitly so this helper
			// actually empties the tables it touched, matching its docstring.
			query: "DELETE FROM books WHERE title = ?",
			args:  []any{bookFormatContractDecoyTitle},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract title pattern is still bound as a parameter
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning book_format contract table with %q: %v", query, err)
		}
	}
}

func runBookFormatRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewBookFormatRepository(database)

	t.Run("merge keeps overlapping formats", func(t *testing.T) {
		bookID := createBookFormatContractBook(t, database, bookFormatContractTitlePrefix+"Merge")
		original := models.BookFormat{Format: "epub", RelativePath: "first/book.epub", SizeBytes: 10}
		if err := repo.Replace(ctx, bookID, []models.BookFormat{original}); err != nil {
			t.Fatal(err)
		}
		tracked, err := repo.GetByBookAndFormat(ctx, bookID, original.Format)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Merge(ctx, bookID, []models.BookFormat{
			{Format: "epub", RelativePath: "overlap/book.epub", SizeBytes: 20},
			{Format: "pdf", RelativePath: "overlap/book.pdf", SizeBytes: 30},
		}); err != nil {
			t.Fatal(err)
		}
		listed, err := repo.ListByBook(ctx, bookID)
		if err != nil || len(listed) != 2 {
			t.Fatalf("managed formats = %+v, err=%v", listed, err)
		}
		assertBookFormatFields(t, &listed[0], tracked)
		assertBookFormatFields(t, &listed[1], &models.BookFormat{
			BookID: bookID, Format: "pdf", RelativePath: "overlap/book.pdf", SizeBytes: 30,
		})
	})

	// missing book lookups: ListByBook returns an empty slice + nil error,
	// GetByBookAndFormat returns ErrNotFound.
	missingList, err := repo.ListByBook(ctx, -1)
	if err != nil {
		t.Fatalf("ListByBook(missing) returned error: %v", err)
	}
	if len(missingList) != 0 {
		t.Fatalf("ListByBook(missing) len = %d, want 0", len(missingList))
	}
	if _, err := repo.GetByBookAndFormat(ctx, -1, "epub"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookAndFormat(missing) error = %v, want ErrNotFound", err)
	}

	bookAlphaID := createBookFormatContractBook(t, database, bookFormatContractTitlePrefix+"Alpha")
	bookBetaID := createBookFormatContractBook(t, database, bookFormatContractTitlePrefix+"Beta")

	// non-contract decoy book + decoy format keeps the ListByBook isolation
	// logic exercised even when no migration seeds this table. The decoy must
	// survive a Replace on bookAlphaID.
	decoyBookID := createBookFormatDecoyBook(t, database)
	decoyFormat := models.BookFormat{
		Format:       "epub",
		RelativePath: "seed/decoy.epub",
		SizeBytes:    1234,
	}
	if err := repo.Replace(ctx, decoyBookID, []models.BookFormat{decoyFormat}); err != nil {
		t.Fatalf("Replace(decoy) returned error: %v", err)
	}

	// Initial Replace with three formats on bookAlphaID. Use deliberately
	// out-of-order inputs (cbz, epub, pdf) to make sure the alphabetical
	// ORDER BY format ASC contract is enforced by the repository, not by the
	// caller.
	initialAlpha := []models.BookFormat{
		{Format: "pdf", RelativePath: "alpha/library/alpha.pdf", SizeBytes: 4096},
		{Format: "cbz", RelativePath: "", SizeBytes: 0},
		{Format: "epub", RelativePath: "alpha/library/alpha.epub", SizeBytes: 8192},
	}
	if err := repo.Replace(ctx, bookAlphaID, initialAlpha); err != nil {
		t.Fatalf("Replace(initial alpha) returned error: %v", err)
	}

	listedAlpha, err := repo.ListByBook(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBook(alpha after initial Replace) returned error: %v", err)
	}
	if len(listedAlpha) != 3 {
		t.Fatalf("ListByBook(alpha) len = %d, want 3", len(listedAlpha))
	}
	// wantInitialOrdered intentionally leaves ID and CreatedAt at the Go
	// zero values for the list-result assertion below. assertBookFormatFields
	// runs in "presence-only mode" when want.ID == 0 / want.CreatedAt is
	// zero: it still enforces got.ID > 0 and !got.CreatedAt.IsZero(), but
	// skips the equality branches. That keeps the list-result assertion
	// non-tautological (we cannot meaningfully assert got.ID == listed.ID
	// when both sides come from the same row).
	wantInitialOrdered := []models.BookFormat{
		{BookID: bookAlphaID, Format: "cbz", RelativePath: "", SizeBytes: 0},
		{BookID: bookAlphaID, Format: "epub", RelativePath: "alpha/library/alpha.epub", SizeBytes: 8192},
		{BookID: bookAlphaID, Format: "pdf", RelativePath: "alpha/library/alpha.pdf", SizeBytes: 4096},
	}
	for i, want := range wantInitialOrdered {
		assertBookFormatFields(t, &listedAlpha[i], &want)
	}

	// Capture the DB-assigned IDs and CreatedAt from the list read into
	// independent local slices. The subsequent GetByBookAndFormat round-
	// trips (a separate SQL read) assert equality against these captured
	// values, which makes the ID/CreatedAt equality check non-tautological:
	// it would catch a regression where the get-by-format query path
	// returned a different row's ID/CreatedAt than the list query path.
	initialIDs := make([]int64, len(listedAlpha))
	initialCreatedAt := make([]models.UnixTime, len(listedAlpha))
	initialIDsByFormat := map[string]int64{}
	for i, bf := range listedAlpha {
		initialIDs[i] = bf.ID
		initialCreatedAt[i] = bf.CreatedAt
		initialIDsByFormat[bf.Format] = bf.ID
	}

	// Raw-SQL probes pin the write-side NULL behavior that the read path
	// would otherwise hide:
	//   - cbz row was written with SizeBytes=0; size_bytes must be stored
	//     verbatim (NOT NULL). The read path scans NULL into 0 via
	//     sql.NullInt64, so a regression that wrote NULL would still
	//     round-trip as 0 in the field comparison above. The raw probe is
	//     the only way to catch it.
	//   - cbz row was written with RelativePath=""; nullString writes NULL
	//     for empty strings, so the column must be NULL.
	//   - pdf row was written with RelativePath="alpha/library/alpha.pdf";
	//     nullString writes the literal value, so the column must be
	//     non-NULL. Pinning both branches of nullString locks the contract.
	assertBookFormatSizeBytesNotNull(t, database, bookAlphaID, "cbz")
	assertBookFormatRelativePathIsNull(t, database, bookAlphaID, "cbz")
	assertBookFormatRelativePathNotNull(t, database, bookAlphaID, "pdf")

	// GetByBookAndFormat round-trips the matching row (including the "0 means
	// size unknown" sentinel and empty RelativePath round-trip). The want
	// slice now carries ID/CreatedAt captured from the prior independent
	// list read, so assertBookFormatFields runs in "equality mode" against
	// values that did NOT come from the same SQL read as got — a regression
	// that returned a wrong ID/CreatedAt from this query path would be
	// caught.
	for i, want := range wantInitialOrdered {
		got, err := repo.GetByBookAndFormat(ctx, bookAlphaID, want.Format)
		if err != nil {
			t.Fatalf("GetByBookAndFormat(alpha, %q) returned error: %v", want.Format, err)
		}
		want.ID = initialIDs[i]
		want.CreatedAt = initialCreatedAt[i]
		assertBookFormatFields(t, got, &want)
	}

	// GetByBookAndFormat with a missing format on an existing book returns
	// ErrNotFound — distinct from the missing-book lookup above.
	if _, err := repo.GetByBookAndFormat(ctx, bookAlphaID, "mobi"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookAndFormat(alpha, missing-format) error = %v, want ErrNotFound", err)
	}

	// Replace with a duplicate (same format twice in the input slice) must
	// error because the (book_id, format) uniqueness index rejects the second
	// insert AND the transaction rolls back, leaving the prior state intact.
	dupReplace := []models.BookFormat{
		{Format: "epub", RelativePath: "alpha/library/dup-epub-1.epub", SizeBytes: 1},
		{Format: "epub", RelativePath: "alpha/library/dup-epub-2.epub", SizeBytes: 2},
	}
	if err := repo.Replace(ctx, bookAlphaID, dupReplace); err == nil {
		t.Fatalf("Replace(alpha, dup formats) returned nil error, want uniqueness conflict")
	}
	listedAfterDup, err := repo.ListByBook(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBook(alpha after failed dup Replace) returned error: %v", err)
	}
	if len(listedAfterDup) != 3 {
		t.Fatalf("ListByBook(alpha after failed dup Replace) len = %d, want 3 (prior state)", len(listedAfterDup))
	}
	// The rolled-back transaction must leave the prior rows untouched, so
	// the listed-after-failed-dup row IDs and CreatedAt must equal the
	// initial values captured above. Pass them in as want.ID /
	// want.CreatedAt so assertBookFormatFields runs in equality mode —
	// this is non-tautological because initialIDs/initialCreatedAt were
	// captured from a SQL read before the failed Replace, and
	// listedAfterDup comes from a separate SQL read after it.
	for i, want := range wantInitialOrdered {
		want.ID = initialIDs[i]
		want.CreatedAt = initialCreatedAt[i]
		assertBookFormatFields(t, &listedAfterDup[i], &want)
	}

	// Replace on the same book with a different set (two formats) atomically
	// swaps old → new: old rows are gone, new rows are there, IDs differ.
	updatedAlpha := []models.BookFormat{
		{Format: "epub", RelativePath: "alpha/library/v2.epub", SizeBytes: 0},
		{Format: "mobi", RelativePath: "", SizeBytes: 16384},
	}
	if err := repo.Replace(ctx, bookAlphaID, updatedAlpha); err != nil {
		t.Fatalf("Replace(updated alpha) returned error: %v", err)
	}

	listedAlpha, err = repo.ListByBook(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBook(alpha after updated Replace) returned error: %v", err)
	}
	if len(listedAlpha) != 2 {
		t.Fatalf("ListByBook(alpha after updated Replace) len = %d, want 2", len(listedAlpha))
	}
	// wantUpdatedOrdered intentionally leaves ID and CreatedAt at the Go
	// zero values so the list-result assertion runs in presence-only mode
	// (non-tautological — see the initial Replace block above for the same
	// pattern and rationale).
	wantUpdatedOrdered := []models.BookFormat{
		{BookID: bookAlphaID, Format: "epub", RelativePath: "alpha/library/v2.epub", SizeBytes: 0},
		{BookID: bookAlphaID, Format: "mobi", RelativePath: "", SizeBytes: 16384},
	}
	for i, want := range wantUpdatedOrdered {
		assertBookFormatFields(t, &listedAlpha[i], &want)
	}

	// Capture the post-update IDs and CreatedAt from this list read into
	// independent local slices for the subsequent independent
	// GetByBookAndFormat round-trips below.
	updatedIDs := make([]int64, len(listedAlpha))
	updatedCreatedAt := make([]models.UnixTime, len(listedAlpha))
	for i, bf := range listedAlpha {
		updatedIDs[i] = bf.ID
		updatedCreatedAt[i] = bf.CreatedAt
	}

	// Independent GetByBookAndFormat read per row asserts ID / CreatedAt
	// equality against values captured from the list read above. Because
	// got and want come from separate SQL reads, the equality branch of
	// assertBookFormatFields is non-tautological here.
	for i, want := range wantUpdatedOrdered {
		got, err := repo.GetByBookAndFormat(ctx, bookAlphaID, want.Format)
		if err != nil {
			t.Fatalf("GetByBookAndFormat(alpha, %q) after updated Replace returned error: %v", want.Format, err)
		}
		want.ID = updatedIDs[i]
		want.CreatedAt = updatedCreatedAt[i]
		assertBookFormatFields(t, got, &want)
	}
	for _, bf := range listedAlpha {
		if oldID, ok := initialIDsByFormat[bf.Format]; ok && bf.ID == oldID {
			t.Fatalf("Replace(updated alpha) reused ID %d for format %q — old rows must be deleted, not updated in place", bf.ID, bf.Format)
		}
	}

	// pdf and cbz were in the initial set but not in the updated set; both
	// must now return ErrNotFound via GetByBookAndFormat.
	for _, gone := range []string{"pdf", "cbz"} {
		if _, err := repo.GetByBookAndFormat(ctx, bookAlphaID, gone); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByBookAndFormat(alpha, %q) after updated Replace error = %v, want ErrNotFound", gone, err)
		}
	}

	// The decoy book's formats must survive bookAlphaID's Replace — set
	// isolation is bound by book_id.
	listedDecoy, err := repo.ListByBook(ctx, decoyBookID)
	if err != nil {
		t.Fatalf("ListByBook(decoy after alpha Replace) returned error: %v", err)
	}
	if len(listedDecoy) != 1 {
		t.Fatalf("ListByBook(decoy) len = %d, want 1 (decoy must survive alpha Replace)", len(listedDecoy))
	}
	// Presence-only assertion on the list read (ID/CreatedAt left zero so
	// the equality branches of assertBookFormatFields are skipped — see the
	// initial Replace block above for the rationale).
	wantDecoy := models.BookFormat{
		BookID:       decoyBookID,
		Format:       decoyFormat.Format,
		RelativePath: decoyFormat.RelativePath,
		SizeBytes:    decoyFormat.SizeBytes,
	}
	assertBookFormatFields(t, &listedDecoy[0], &wantDecoy)

	// Capture the decoy's ID/CreatedAt from the list read and assert
	// equality against an independent GetByBookAndFormat round-trip, making
	// the ID/CreatedAt equality check non-tautological.
	decoyID := listedDecoy[0].ID
	decoyCreatedAt := listedDecoy[0].CreatedAt
	gotDecoy, err := repo.GetByBookAndFormat(ctx, decoyBookID, decoyFormat.Format)
	if err != nil {
		t.Fatalf("GetByBookAndFormat(decoy, %q) returned error: %v", decoyFormat.Format, err)
	}
	wantDecoy.ID = decoyID
	wantDecoy.CreatedAt = decoyCreatedAt
	assertBookFormatFields(t, gotDecoy, &wantDecoy)

	// bookBetaID never received a Replace call; ListByBook(beta) must still
	// return an empty slice without error.
	listedBeta, err := repo.ListByBook(ctx, bookBetaID)
	if err != nil {
		t.Fatalf("ListByBook(beta untouched) returned error: %v", err)
	}
	if len(listedBeta) != 0 {
		t.Fatalf("ListByBook(beta untouched) len = %d, want 0", len(listedBeta))
	}

	// Replace with an empty []BookFormat deletes all formats for the book
	// and commits cleanly. ListByBook returns an empty slice afterwards.
	if err := repo.Replace(ctx, bookAlphaID, nil); err != nil {
		t.Fatalf("Replace(alpha, empty) returned error: %v", err)
	}
	listedAlpha, err = repo.ListByBook(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBook(alpha after empty Replace) returned error: %v", err)
	}
	if len(listedAlpha) != 0 {
		t.Fatalf("ListByBook(alpha after empty Replace) len = %d, want 0", len(listedAlpha))
	}
	// The decoy must still survive the empty Replace on alpha.
	listedDecoy, err = repo.ListByBook(ctx, decoyBookID)
	if err != nil {
		t.Fatalf("ListByBook(decoy after alpha empty Replace) returned error: %v", err)
	}
	if len(listedDecoy) != 1 {
		t.Fatalf("ListByBook(decoy after alpha empty Replace) len = %d, want 1", len(listedDecoy))
	}
}

func createBookFormatContractBook(t *testing.T, database *DB, title string) int64 {
	t.Helper()

	return createBookFormatBook(t, database, title)
}

func createBookFormatDecoyBook(t *testing.T, database *DB) int64 {
	t.Helper()

	return createBookFormatBook(t, database, bookFormatContractDecoyTitle)
}

func createBookFormatBook(t *testing.T, database *DB, title string) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		title,
		"manual",
		models.MediaTypeUnknown,
		int64(1_700_000_000_000),
		int64(1_700_000_000_000),
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating book_format contract book %q: %v", title, err)
	}
	return id
}

// assertBookFormatFields has two modes selected by the want sentinel:
//   - presence-only mode: want.ID == 0 and want.CreatedAt zero. The helper
//     still enforces got.ID > 0 and !got.CreatedAt.Time.IsZero() but skips
//     ID and CreatedAt equality. Use on list-result rows where the
//     captured-from-listed equality would be tautological (got and want
//     would come from the same SQL read).
//   - equality mode: want.ID != 0 and/or want.CreatedAt non-zero. The
//     helper additionally enforces got.ID == want.ID and CreatedAt
//     equality. Use on a row read by a *different* SQL query (e.g.
//     GetByBookAndFormat) than the read that produced the captured
//     want.ID / want.CreatedAt — otherwise the equality is tautological.
func assertBookFormatFields(t *testing.T, got, want *models.BookFormat) {
	t.Helper()

	if got == nil {
		t.Fatal("book format = nil, want non-nil")
	}
	// Every persisted row must have a positive ID assigned by the DB; this
	// existence check fires unconditionally so a regression that returned a
	// zero ID would be caught even when the caller doesn't know the ID in
	// advance. When want.ID is non-zero (caller captured it from a prior
	// ListByBook), assert equality on top of existence.
	if got.ID <= 0 {
		t.Fatalf("book format.ID = %d, want > 0 (DB-assigned positive ID required)", got.ID)
	}
	if want.ID != 0 && got.ID != want.ID {
		t.Fatalf("book format.ID = %d, want %d", got.ID, want.ID)
	}
	if got.BookID != want.BookID {
		t.Fatalf("book format.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.Format != want.Format {
		t.Fatalf("book format.Format = %q, want %q", got.Format, want.Format)
	}
	if got.RelativePath != want.RelativePath {
		t.Fatalf("book format.RelativePath = %q, want %q", got.RelativePath, want.RelativePath)
	}
	if got.SizeBytes != want.SizeBytes {
		t.Fatalf("book format.SizeBytes = %d, want %d", got.SizeBytes, want.SizeBytes)
	}
	// CreatedAt is stamped by the schema's DB default; this presence check
	// fires unconditionally so a regression that failed to populate the
	// column would be caught. When want.CreatedAt is non-zero the test also
	// asserts equality on top of presence.
	if got.CreatedAt.Time.IsZero() {
		t.Fatalf("book format.CreatedAt is zero, want DB-default populated value")
	}
	if !want.CreatedAt.Time.IsZero() && got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("book format.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
}

// assertBookFormatSizeBytesNotNull probes the raw size_bytes column and
// fails if it is stored as NULL. The production contract is "0 is stored
// verbatim, not NULL" — a regression that wrote NULL for zero would round-
// trip as 0 via sql.NullInt64 on the read path, so a Go-level field check
// alone cannot catch it.
func assertBookFormatSizeBytesNotNull(t *testing.T, database *DB, bookID int64, format string) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT size_bytes IS NULL FROM book_formats WHERE book_id = ? AND format = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; book and format are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, bookID, format).Scan(&isNull); err != nil {
		t.Fatalf("assertBookFormatSizeBytesNotNull(%d, %q) returned error: %v", bookID, format, err)
	}
	if isNull {
		t.Fatalf("book_formats.size_bytes for book %d format %q is NULL, want stored 0 verbatim", bookID, format)
	}
}

// assertBookFormatRelativePathIsNull probes the raw relative_path column
// and fails if it is non-NULL. The nullString write helper converts an
// empty string to SQL NULL, so a contract row written with RelativePath=""
// must store NULL in the column.
func assertBookFormatRelativePathIsNull(t *testing.T, database *DB, bookID int64, format string) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT relative_path IS NULL FROM book_formats WHERE book_id = ? AND format = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; book and format are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, bookID, format).Scan(&isNull); err != nil {
		t.Fatalf("assertBookFormatRelativePathIsNull(%d, %q) returned error: %v", bookID, format, err)
	}
	if !isNull {
		t.Fatalf("book_formats.relative_path for book %d format %q is non-NULL, want NULL (nullString writes NULL for empty)", bookID, format)
	}
}

// assertBookFormatRelativePathNotNull probes the raw relative_path column
// and fails if it is NULL. Complements assertBookFormatRelativePathIsNull
// so both branches of the nullString write are pinned by the contract.
func assertBookFormatRelativePathNotNull(t *testing.T, database *DB, bookID int64, format string) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT relative_path IS NULL FROM book_formats WHERE book_id = ? AND format = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; book and format are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, bookID, format).Scan(&isNull); err != nil {
		t.Fatalf("assertBookFormatRelativePathNotNull(%d, %q) returned error: %v", bookID, format, err)
	}
	if isNull {
		t.Fatalf("book_formats.relative_path for book %d format %q is NULL, want non-NULL stored value", bookID, format)
	}
}

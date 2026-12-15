package services_test

import (
	"context"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// These tests pin the idempotency contract that keeps migration 021 from
// re-breaking: a re-sync of an unchanged Calibre library MUST write zero new
// editions and zero new NULL-source edition rows. Before the dedup fix, each
// re-sync inserted a fresh `(book_id, NULL, format)` editions row via the
// retired InsertDigitalFileForCalibreFormat helper, producing the N >= 2
// NULL-source duplicates that made the migration's stamp pass trip
// editions_unique_bst. These tests reproduce the idempotency contract at the
// service layer so a future regression surfaces here before it reaches
// migrations.
//
// The first Sync call enters importBook via the ErrNotFound branch; the
// second Sync call on an unchanged library short-circuits at the mapping
// lookup (GetBookMappingByCalibreID finds the row from the first sync and
// bumps BooksSkipped without re-invoking importBook). To actually exercise
// the upsert re-entry path — which is the contract the original reviewers
// flagged as unverified — these tests DELETE the calibre_book_mappings row
// between Sync calls. That forces the second (and third) Sync to fall back
// into importBook, which must hit UpsertByBookSourceFormat against the
// surviving (book_id, source_id='calibre', format) row and return the
// existing id rather than inserting a duplicate.

// TestImportBookTwiceYieldsOneEditionPerFormat drives Sync three times on
// the same library (deleting the calibre_book_mappings row between passes
// to force importBook to re-run) and asserts exactly one editions row per
// (book_id, format) survives, every row carries source_id='calibre', no
// NULL-source rows exist, and the book_formats / digital_files sets have
// not accumulated duplicates either.
func TestImportBookTwiceYieldsOneEditionPerFormat(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{
			id:      1,
			title:   "Idempotent Book",
			relPath: "Author/Idempotent (1)",
			formats: []seedFormat{
				{format: "epub", name: "Idempotent - Author", content: "epub-bytes"},
				{format: "pdf", name: "Idempotent - Author", content: "pdf-bytes"},
				// Exercise the whitelisted audiobook path AND the
				// "other" catch-all (txt folds to "other" per
				// mapEditionFormat). Mixing both proves the upsert
				// key space is stable across the CHECK whitelist.
				{format: "audiobook", name: "Idempotent - Author", content: "m4b-bytes"},
				{format: "txt", name: "Idempotent - Author", content: "txt-bytes"},
			},
		},
	})

	const calibreBookID int64 = 1
	const formatCount = 4

	lib, err := svc.AddLibrary(ctx, "Idem Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}

	writer := database.Writer()

	// Helper: delete the mapping row so the next Sync re-enters importBook
	// rather than short-circuiting at BooksSkipped++. This is the only way
	// to exercise the UpsertByBookSourceFormat lookup branch across a Sync
	// boundary.
	deleteMapping := func(pass string) {
		if _, err := writer.ExecContext(ctx,
			`DELETE FROM calibre_book_mappings WHERE calibre_book_id = ?`, calibreBookID,
		); err != nil {
			t.Fatalf("deleting mapping before %s sync: %v", pass, err)
		}
	}

	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first Sync: %v", err)
	}
	deleteMapping("second")
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	// Third pass — proves the idempotency contract is not a coincidence
	// that happens to fire only on the second call.
	deleteMapping("third")
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("third Sync: %v", err)
	}

	var bookID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT id FROM books WHERE title = ?`, "Idempotent Book",
	).Scan(&bookID); err != nil {
		t.Fatalf("select book: %v", err)
	}

	// Exactly one edition per (book, format).
	var editionCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ?`, bookID,
	).Scan(&editionCount); err != nil {
		t.Fatalf("count editions: %v", err)
	}
	if editionCount != formatCount {
		t.Errorf("editions for book = %d, want %d (one per format)", editionCount, formatCount)
	}

	// No NULL-source rows may linger.
	var nullCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ? AND source_id IS NULL`, bookID,
	).Scan(&nullCount); err != nil {
		t.Fatalf("count null editions: %v", err)
	}
	if nullCount != 0 {
		t.Errorf("NULL-source editions = %d, want 0", nullCount)
	}

	// Every surviving row carries source_id='calibre'.
	var calibreCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ? AND source_id = 'calibre'`, bookID,
	).Scan(&calibreCount); err != nil {
		t.Fatalf("count calibre editions: %v", err)
	}
	if calibreCount != formatCount {
		t.Errorf("calibre-stamped editions = %d, want %d", calibreCount, formatCount)
	}

	// And each edition has exactly one digital_files row attached — re-sync
	// must not double-write digital_files either.
	var dfCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM digital_files df JOIN editions e ON e.id = df.edition_id WHERE e.book_id = ?`,
		bookID,
	).Scan(&dfCount); err != nil {
		t.Fatalf("count digital_files: %v", err)
	}
	if dfCount != formatCount {
		// NOTE: if this fails with dfCount > formatCount, the digital_files
		// write is not idempotent against re-syncs — fix the sync service.
		t.Errorf("digital_files for book = %d, want %d (one per format)", dfCount, formatCount)
	}

	// book_formats must not have accumulated duplicates across the three
	// syncs either. The Replace() call wipes the set per book each sync,
	// so the expected steady-state is exactly one row per format.
	var bfCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM book_formats WHERE book_id = ?`, bookID,
	).Scan(&bfCount); err != nil {
		t.Fatalf("count book_formats: %v", err)
	}
	if bfCount != formatCount {
		t.Errorf("book_formats for book = %d, want %d (one per format)", bfCount, formatCount)
	}
}

// TestImportBookSecondPassUpdatesNotInserts captures edition ids after the
// first sync and asserts they are unchanged after a second and third sync,
// proving the UpsertByBookSourceFormat path is hitting its lookup branch
// rather than silently re-inserting. The calibre_book_mappings row is
// deleted between passes to force the sync back into importBook (otherwise
// doSync short-circuits at BooksSkipped++ and never calls the upsert path).
func TestImportBookSecondPassUpdatesNotInserts(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{
			id:      1,
			title:   "Stable IDs",
			relPath: "Author/Stable (1)",
			formats: []seedFormat{
				{format: "epub", name: "Stable - Author", content: "epub-bytes"},
			},
		},
	})

	lib, err := svc.AddLibrary(ctx, "Stable Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	writer := database.Writer()
	var firstEditionID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT e.id FROM editions e
		   JOIN books b ON b.id = e.book_id
		  WHERE b.title = ?`, "Stable IDs",
	).Scan(&firstEditionID); err != nil {
		t.Fatalf("select first edition id: %v", err)
	}

	// Force re-entry into importBook for the second sync so the upsert
	// path actually runs.
	if _, err := writer.ExecContext(ctx,
		`DELETE FROM calibre_book_mappings WHERE calibre_book_id = 1`,
	); err != nil {
		t.Fatalf("delete mapping before second sync: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("second Sync: %v", err)
	}

	var secondEditionID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT e.id FROM editions e
		   JOIN books b ON b.id = e.book_id
		  WHERE b.title = ?`, "Stable IDs",
	).Scan(&secondEditionID); err != nil {
		t.Fatalf("select second edition id: %v", err)
	}
	if firstEditionID != secondEditionID {
		t.Errorf("edition id changed across syncs: first=%d second=%d (upsert should be a no-op on match)",
			firstEditionID, secondEditionID)
	}

	// Third pass — same contract.
	if _, err := writer.ExecContext(ctx,
		`DELETE FROM calibre_book_mappings WHERE calibre_book_id = 1`,
	); err != nil {
		t.Fatalf("delete mapping before third sync: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("third Sync: %v", err)
	}
	var thirdEditionID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT e.id FROM editions e
		   JOIN books b ON b.id = e.book_id
		  WHERE b.title = ?`, "Stable IDs",
	).Scan(&thirdEditionID); err != nil {
		t.Fatalf("select third edition id: %v", err)
	}
	if firstEditionID != thirdEditionID {
		t.Errorf("edition id changed across 3rd sync: first=%d third=%d",
			firstEditionID, thirdEditionID)
	}

	// Cross-check: exactly one edition row exists for the book.
	var count int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions e JOIN books b ON b.id = e.book_id WHERE b.title = ?`,
		"Stable IDs",
	).Scan(&count); err != nil {
		t.Fatalf("count editions: %v", err)
	}
	if count != 1 {
		t.Errorf("editions count = %d, want 1", count)
	}
}

// TestImportBookCollapsesFormatsToOther seeds a Calibre book with two
// formats (txt and rtf) that BOTH fold to edition.format='other' via
// mapEditionFormat. The upsert path is keyed by (book_id, source_id,
// COALESCE(format,”)), so both formats must collapse onto a single
// edition row — but the digital_files write needs BOTH files to land,
// each attached to that shared edition. Without the per-Calibre-format
// key in editionIDByFormat, one of the two digital_files writes would
// be dropped or would collide on a duplicate (edition_id, format).
func TestImportBookCollapsesFormatsToOther(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)
	svc := newSyncService(t, database)
	ctx := context.Background()

	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{
			id:      1,
			title:   "Other Collision",
			relPath: "Author/Other (1)",
			formats: []seedFormat{
				{format: "txt", name: "Other - Author", content: "txt-bytes"},
				{format: "rtf", name: "Other - Author", content: "rtf-bytes"},
			},
		},
	})

	lib, err := svc.AddLibrary(ctx, "Other Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	writer := database.Writer()
	var bookID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT id FROM books WHERE title = ?`, "Other Collision",
	).Scan(&bookID); err != nil {
		t.Fatalf("select book: %v", err)
	}

	// Exactly one "other" edition survives the upsert collapse.
	var editionCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ? AND format = 'other' AND source_id = 'calibre'`,
		bookID,
	).Scan(&editionCount); err != nil {
		t.Fatalf("count other editions: %v", err)
	}
	if editionCount != 1 {
		t.Errorf("'other' editions for book = %d, want 1 (txt+rtf must collapse)", editionCount)
	}

	// Both digital_files rows land and attach to that single edition.
	var dfCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM digital_files df
		   JOIN editions e ON e.id = df.edition_id
		  WHERE e.book_id = ? AND e.format = 'other'`,
		bookID,
	).Scan(&dfCount); err != nil {
		t.Fatalf("count digital_files: %v", err)
	}
	if dfCount != 2 {
		t.Errorf("digital_files on 'other' edition = %d, want 2 (one per Calibre format)", dfCount)
	}
}

// TestImportBookCatchAllEditionStillWritesDigitalFiles exercises the
// catch-all branch in importBook where preBookFormats is empty but
// formatHashes is non-empty. Before the MAJOR-5 fix, the catch-all edition
// was created with an id that never made it into editionIDByFormat, so
// writeDigitalFilesForFormats skipped every file. The fix populates the
// map with an entry per hashed format all pointing at the single 'other'
// edition. We force preBookFormats to stay empty by constructing the sync
// service without a bookFormatRepo — buildBookFormatRows is then skipped
// entirely and the catch-all branch fires.
func TestImportBookCatchAllEditionStillWritesDigitalFiles(t *testing.T) {
	t.Parallel()

	database := setupTestDB(t)

	// Hand-build a sync service WITHOUT bookFormatRepo so preBookFormats
	// is nil. Everything else mirrors newSyncService exactly.
	calibreRepo := db.NewCalibreRepository(database)
	bookRepo := db.NewBookRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	tagRepo := db.NewTagRepository(database)
	editionsRepo := db.NewEditionsRepository(database)
	svc := services.NewCalibreSyncService(
		calibreRepo, bookRepo, authorRepo, tagRepo, nil /* no bookFormatRepo */, calibre.NewHasher(),
	).WithEditions(editionsRepo)

	ctx := context.Background()
	dir := t.TempDir()
	createTestCalibreDBWithFormats(t, dir, []seedBookWithFormats{
		{
			id:      1,
			title:   "Catch All Book",
			relPath: "Author/CatchAll (1)",
			formats: []seedFormat{
				{format: "epub", name: "CatchAll - Author", content: "epub-bytes"},
				{format: "pdf", name: "CatchAll - Author", content: "pdf-bytes"},
			},
		},
	})

	lib, err := svc.AddLibrary(ctx, "Catch Library", dir)
	if err != nil {
		t.Fatalf("AddLibrary: %v", err)
	}
	if _, err := svc.Sync(ctx, lib.ID); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	writer := database.Writer()
	var bookID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT id FROM books WHERE title = ?`, "Catch All Book",
	).Scan(&bookID); err != nil {
		t.Fatalf("select book: %v", err)
	}

	// Exactly one 'other' edition for this book (catch-all path).
	var editionCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ? AND source_id = 'calibre'`, bookID,
	).Scan(&editionCount); err != nil {
		t.Fatalf("count editions: %v", err)
	}
	if editionCount != 1 {
		t.Errorf("catch-all editions for book = %d, want 1", editionCount)
	}

	var editionFormat string
	if err := writer.QueryRowContext(ctx,
		`SELECT format FROM editions WHERE book_id = ? AND source_id = 'calibre'`, bookID,
	).Scan(&editionFormat); err != nil {
		t.Fatalf("select edition format: %v", err)
	}
	if editionFormat != "other" {
		t.Errorf("catch-all edition format = %q, want 'other'", editionFormat)
	}

	// Both digital_files rows landed, both attached to the catch-all edition.
	var dfCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM digital_files df
		   JOIN editions e ON e.id = df.edition_id
		  WHERE e.book_id = ?`,
		bookID,
	).Scan(&dfCount); err != nil {
		t.Fatalf("count digital_files: %v", err)
	}
	if dfCount != 2 {
		t.Errorf("digital_files on catch-all edition = %d, want 2 (epub + pdf both attached)", dfCount)
	}
}

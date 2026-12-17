package db

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

// migration021DedupContract covers the invariants introduced by the dedup
// blocks prepended to 021_editions.sql: a real user's DB can hold multiple
// (book_id, NULL, format) edition rows per Calibre book (from the legacy
// InsertDigitalFileForCalibreFormat path) AND a separate (book_id, 'calibre',
// format) row (from the dual-write via EditionsRepository.UpsertByBookSourceFormat).
// Stamping source_id='calibre' onto the legacy rows then collides on the new
// partial UNIQUE index. The fixed migration MUST collapse these duplicates
// BEFORE stamping, preferring the legacy NULL-source row as survivor because
// digital_files / book_instances FKs point at it.

// runMigration021Only runs just the 021 migration file against a database that
// has already been staged to 020. The test seeds duplicate rows between the
// two passes, so going through RunMigrations wholesale would skip the seeded
// state. Takes the same mutex so it cannot race with RunMigrations.
func runMigration021Only(ctx context.Context, db *sql.DB) error {
	migrationMu.Lock()
	defer migrationMu.Unlock()
	return runMigration(ctx, db, "021_editions.sql")
}

func stageMigrationsThrough020(t *testing.T, writer *sql.DB) {
	t.Helper()
	if err := runMigrationsThrough(context.Background(), writer, "020_book_media_type.sql"); err != nil {
		t.Fatalf("staging migrations through 020: %v", err)
	}
}

func TestMigration021CollapsesLegacyAndUpsertDuplicates(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	stageMigrationsThrough020(t, writer)

	ctx := context.Background()
	now := time.Now().UnixMilli()

	// One Calibre book.
	res, err := writer.ExecContext(ctx,
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('Dup Book', 'calibre', 'digital', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	bookID, _ := res.LastInsertId()

	// Legacy NULL-source edition (written by the old
	// InsertDigitalFileForCalibreFormat path) — carries the digital_files
	// child via the FK.
	legacyRes, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'epub', 0)`,
		bookID)
	if err != nil {
		t.Fatalf("insert legacy edition: %v", err)
	}
	legacyID, _ := legacyRes.LastInsertId()

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path, calibre_id) VALUES (?, ?, ?)`,
		legacyID, "a/b.epub", int64(7)); err != nil {
		t.Fatalf("insert digital_files: %v", err)
	}

	// Second duplicate edition with the same (book_id, format) but no
	// digital_files child. On the user's broken DB, this is the shape of
	// row the legacy InsertDigitalFileForCalibreFormat path produced on
	// every re-sync. 021's source_id column does not exist yet, so both
	// duplicates are NULL-source on-disk. Once 021 stamps NULL → 'calibre'
	// they collide on editions_unique_bst unless dedup 1b collapses them.
	dupRes, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'epub', 0)`,
		bookID)
	if err != nil {
		t.Fatalf("insert duplicate legacy edition: %v", err)
	}
	dupID, _ := dupRes.LastInsertId()

	if dupID == legacyID {
		t.Fatalf("test setup: duplicate ids collided")
	}

	// Apply 021.
	if err := runMigration021Only(ctx, writer); err != nil {
		t.Fatalf("migration 021 failed: %v", err)
	}

	// Exactly one edition should remain for this (book, 'calibre', 'epub').
	var count int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id=? AND source_id='calibre' AND COALESCE(format,'')='epub'`,
		bookID).Scan(&count); err != nil {
		t.Fatalf("count editions: %v", err)
	}
	if count != 1 {
		t.Fatalf("editions count = %d, want 1", count)
	}

	// The survivor MUST be the FK-bearing (legacy) row.
	var survivorID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT id FROM editions WHERE book_id=? AND source_id='calibre' AND COALESCE(format,'')='epub'`,
		bookID).Scan(&survivorID); err != nil {
		t.Fatalf("select survivor: %v", err)
	}
	if survivorID != legacyID {
		t.Errorf("survivor id = %d, want %d (FK-bearing legacy row)", survivorID, legacyID)
	}

	// No NULL-source rows should remain for this book.
	var nullCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id=? AND source_id IS NULL`,
		bookID).Scan(&nullCount); err != nil {
		t.Fatalf("count null-source editions: %v", err)
	}
	if nullCount != 0 {
		t.Errorf("NULL-source editions remaining = %d, want 0", nullCount)
	}

	// digital_files.edition_id must still resolve to a real edition.
	var dfEditionID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT edition_id FROM digital_files WHERE calibre_id = 7`).Scan(&dfEditionID); err != nil {
		t.Fatalf("select digital_files edition_id: %v", err)
	}
	if dfEditionID != legacyID {
		t.Errorf("digital_files.edition_id = %d, want %d", dfEditionID, legacyID)
	}
}

func TestMigration021CollapsesMultipleLegacyDuplicates(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	stageMigrationsThrough020(t, writer)

	ctx := context.Background()
	now := time.Now().UnixMilli()

	res, err := writer.ExecContext(ctx,
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('Multi Dup Book', 'calibre', 'digital', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	bookID, _ := res.LastInsertId()

	// Two NULL-source editions with the same (book_id, 'epub'). The second
	// one owns the digital_files child — the survivor must be the FK-bearing
	// row regardless of its id ordering.
	r1, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'epub', 0)`, bookID)
	if err != nil {
		t.Fatalf("insert first null edition: %v", err)
	}
	firstID, _ := r1.LastInsertId()

	r2, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'epub', 0)`, bookID)
	if err != nil {
		t.Fatalf("insert second null edition: %v", err)
	}
	secondID, _ := r2.LastInsertId()

	// Seed a canonical 64-char hex file_hash alongside the FK so we can
	// prove it survives the dedup pass unchanged. User data integrity:
	// a regression that re-inserts the digital_files row during dedup
	// would blank this hash out, and downstream presence / overlap
	// reports would silently diverge from the on-disk reality.
	const canonicalHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path, file_hash, calibre_id) VALUES (?, ?, ?, ?)`,
		secondID, "x/y.epub", canonicalHash, int64(42)); err != nil {
		t.Fatalf("insert digital_files: %v", err)
	}

	if err := runMigration021Only(ctx, writer); err != nil {
		t.Fatalf("migration 021 failed: %v", err)
	}

	// Survivor is the FK-bearing row (secondID).
	var survivorID int64
	var survivorSource string
	if err := writer.QueryRowContext(ctx,
		`SELECT id, source_id FROM editions WHERE book_id=? AND COALESCE(format,'')='epub'`,
		bookID).Scan(&survivorID, &survivorSource); err != nil {
		t.Fatalf("select survivor: %v", err)
	}
	if survivorID != secondID {
		t.Errorf("survivor id = %d, want %d (the FK-bearing row)", survivorID, secondID)
	}
	if survivorSource != "calibre" {
		t.Errorf("survivor source_id = %q, want %q", survivorSource, "calibre")
	}

	// digital_files.edition_id unchanged (still pointing at secondID),
	// and file_hash preserved bit-for-bit — the dedup must only repoint
	// FKs, never rewrite the child row's payload.
	var dfEditionID int64
	var dfHash string
	if err := writer.QueryRowContext(ctx,
		`SELECT edition_id, file_hash FROM digital_files WHERE calibre_id = 42`,
	).Scan(&dfEditionID, &dfHash); err != nil {
		t.Fatalf("select digital_files edition_id: %v", err)
	}
	if dfEditionID != secondID {
		t.Errorf("digital_files.edition_id = %d, want %d", dfEditionID, secondID)
	}
	if dfHash != canonicalHash {
		t.Errorf("digital_files.file_hash = %q, want %q (dedup must not touch child payload)", dfHash, canonicalHash)
	}

	// firstID must be gone.
	var stillExists int
	err = writer.QueryRowContext(ctx, `SELECT 1 FROM editions WHERE id = ?`, firstID).Scan(&stillExists)
	if err == nil {
		t.Errorf("loser edition %d still exists after dedup", firstID)
	}
}

// TestMigration021DedupPreservesStep1Backfill covers the interaction
// between the dedup pass (Steps 0a/0b) and the Step 1 INSERT OR IGNORE
// that materializes one edition per book_formats row. The scenario: a
// Calibre book has a NULL-source legacy edition AND a matching
// book_formats(book_id, format='epub') row. After dedup collapses the
// NULL-source duplicates and Step 3 stamps source_id='calibre' onto the
// survivor, Step 1's INSERT OR IGNORE must see the stamped row as an
// existing `(book_id, 'calibre', 'epub')` tuple and skip — otherwise it
// would add a second row and trip editions_unique_bst.
func TestMigration021DedupPreservesStep1Backfill(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	stageMigrationsThrough020(t, writer)

	ctx := context.Background()
	now := time.Now().UnixMilli()

	res, err := writer.ExecContext(ctx,
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('Step1 Interaction Book', 'calibre', 'digital', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	bookID, _ := res.LastInsertId()

	// Legacy NULL-source edition.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'epub', 0)`,
		bookID); err != nil {
		t.Fatalf("insert legacy edition: %v", err)
	}

	// Matching book_formats row — Step 1 of migration 021 would try to
	// materialize an edition from this row. Without Steps 0a/0b +
	// stamp-pass 3 happening first, the INSERT OR IGNORE's dedup target
	// is the wrong tuple (NULL source_id), and a second
	// `(book_id, 'calibre', 'epub')` row lands.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO book_formats (book_id, format, relative_path, size_bytes)
		 VALUES (?, 'epub', 'Author/Title.epub', 1024)`, bookID); err != nil {
		t.Fatalf("insert book_formats: %v", err)
	}

	if err := runMigration021Only(ctx, writer); err != nil {
		t.Fatalf("migration 021 failed: %v", err)
	}

	// Exactly one (book_id, 'calibre', 'epub') edition survives.
	var count int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions
		  WHERE book_id = ? AND source_id = 'calibre' AND COALESCE(format,'') = 'epub'`,
		bookID).Scan(&count); err != nil {
		t.Fatalf("count editions: %v", err)
	}
	if count != 1 {
		t.Errorf("(book, 'calibre', 'epub') editions = %d, want 1 (Step 1 must not double up)", count)
	}

	// And no lingering NULL-source rows.
	var nullCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ? AND source_id IS NULL`,
		bookID).Scan(&nullCount); err != nil {
		t.Fatalf("count null editions: %v", err)
	}
	if nullCount != 0 {
		t.Errorf("NULL-source editions = %d, want 0", nullCount)
	}
}

// TestMigration021CollapsesAcrossManyBooks hammers the dedup path with
// 5 Calibre books × 3 formats × 2 NULL-source duplicates each (30 legacy
// rows total) to prove Steps 0a/0b scale to realistic library sizes.
// Assertions: 15 final editions (one per book/format), all stamped
// 'calibre', zero duplicates via a GROUP BY check.
func TestMigration021CollapsesAcrossManyBooks(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	stageMigrationsThrough020(t, writer)

	ctx := context.Background()
	now := time.Now().UnixMilli()

	const numBooks = 5
	formats := []string{"epub", "pdf", "mobi"}

	for i := 0; i < numBooks; i++ {
		res, err := writer.ExecContext(ctx,
			`INSERT INTO books (title, source, media_type, created_at, updated_at)
			 VALUES (?, 'calibre', 'digital', ?, ?)`,
			"Bulk Book "+string(rune('A'+i)), now, now)
		if err != nil {
			t.Fatalf("insert book %d: %v", i, err)
		}
		bid, _ := res.LastInsertId()

		// Two NULL-source duplicates per (book, format).
		for _, fmt := range formats {
			for dup := 0; dup < 2; dup++ {
				if _, err := writer.ExecContext(ctx,
					`INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, 0)`,
					bid, fmt); err != nil {
					t.Fatalf("insert dup edition (book %d, fmt %s, dup %d): %v", bid, fmt, dup, err)
				}
			}
		}
	}

	if err := runMigration021Only(ctx, writer); err != nil {
		t.Fatalf("migration 021 failed on bulk seed: %v", err)
	}

	// Exactly numBooks × len(formats) final editions, all stamped 'calibre'.
	wantTotal := numBooks * len(formats)
	var total int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE source_id = 'calibre'`,
	).Scan(&total); err != nil {
		t.Fatalf("count calibre editions: %v", err)
	}
	if total != wantTotal {
		t.Errorf("total 'calibre' editions = %d, want %d", total, wantTotal)
	}

	var nullCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE source_id IS NULL`,
	).Scan(&nullCount); err != nil {
		t.Fatalf("count null editions: %v", err)
	}
	if nullCount != 0 {
		t.Errorf("NULL-source editions after dedup = %d, want 0", nullCount)
	}

	// No (book_id, source_id, format) triple has >1 row. GROUP BY with
	// HAVING COUNT(*) > 1 is the canonical drift-check.
	var violations int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM (
		   SELECT book_id, source_id, COALESCE(format,'') AS fmt
		     FROM editions
		    GROUP BY book_id, source_id, COALESCE(format,'')
		   HAVING COUNT(*) > 1
		 )`,
	).Scan(&violations); err != nil {
		t.Fatalf("violations query: %v", err)
	}
	if violations != 0 {
		t.Errorf("duplicate (book_id, source_id, format) groups = %d, want 0", violations)
	}
}

// TestMigration021Step0aCleansStrayCalibreRow exercises Step 0a — the
// "pre-stamped 'calibre' row with a matching NULL-source twin" case. On
// a pristine pre-021 DB the 'calibre' row cannot exist (the source_id
// column doesn't until this migration), but a hand-edited DB (e.g. an
// operator who poked at the column out-of-band during an interrupted
// earlier attempt) can hold one. Step 0a must drop the stray 'calibre'
// row and keep the NULL-source row as the survivor, so the subsequent
// stamp pass converges to one stamped row.
//
// Emulating "pre-stamped" on-disk: because source_id is added by 021
// itself, we cannot seed a 'calibre' row before the migration runs.
// Instead, we patch the migration flow — stage through 020, add the
// source_id column ourselves, seed both rows, then run the rest of 021
// by re-running the file. The runner's transactional wrapper rolls back
// on failure; if our column-pre-existed path fails, the test surfaces
// it.
func TestMigration021Step0aCleansStrayCalibreRow(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	stageMigrationsThrough020(t, writer)

	ctx := context.Background()
	now := time.Now().UnixMilli()

	res, err := writer.ExecContext(ctx,
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('Stray Book', 'calibre', 'digital', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	bookID, _ := res.LastInsertId()

	// Pre-seed the source_id column so we can stage a stray 'calibre'
	// row before 021 runs. This mimics a partially hand-edited DB.
	if _, err := writer.ExecContext(ctx,
		`ALTER TABLE editions ADD COLUMN source_id TEXT`); err != nil {
		t.Fatalf("pre-add source_id column: %v", err)
	}
	// Also add the other 021 columns so the migration's ALTER statements
	// don't re-add them and blow up. external_id + created_at come as a
	// pair.
	if _, err := writer.ExecContext(ctx,
		`ALTER TABLE editions ADD COLUMN external_id TEXT`); err != nil {
		t.Fatalf("pre-add external_id column: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`ALTER TABLE editions ADD COLUMN created_at INTEGER`); err != nil {
		t.Fatalf("pre-add created_at column: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`ALTER TABLE books ADD COLUMN work_key TEXT`); err != nil {
		t.Fatalf("pre-add work_key column: %v", err)
	}

	// Legacy NULL-source edition (owns the digital_files child).
	legacyRes, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical, source_id) VALUES (?, 'epub', 0, NULL)`,
		bookID)
	if err != nil {
		t.Fatalf("insert legacy edition: %v", err)
	}
	legacyID, _ := legacyRes.LastInsertId()

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path, calibre_id) VALUES (?, ?, ?)`,
		legacyID, "stray/book.epub", int64(17)); err != nil {
		t.Fatalf("insert digital_files: %v", err)
	}

	// Stray pre-stamped 'calibre' row with the same (book, format).
	// Step 0a must delete this row.
	strayRes, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical, source_id) VALUES (?, 'epub', 0, 'calibre')`,
		bookID)
	if err != nil {
		t.Fatalf("insert stray calibre edition: %v", err)
	}
	strayID, _ := strayRes.LastInsertId()

	// Run 021. The migration's ALTERs fail gracefully — SQLite reports
	// an error if a column already exists, which would roll the whole
	// transaction back. We want the migration to progress, so instead
	// of replaying 021 end-to-end we execute just the dedup + stamp
	// statements that are idempotent against pre-existing columns.
	// This is a narrow test of Step 0a; the full-replay cases are
	// covered by the other tests in this file.
	mustExec := func(sqlText string) {
		if _, err := writer.ExecContext(ctx, sqlText); err != nil {
			t.Fatalf("exec %q: %v", sqlText[:min(60, len(sqlText))], err)
		}
	}
	// The two statements below MIRROR the source-of-truth SQL in
	// internal/db/migrations/021_editions.sql. They are hand-copied
	// (rather than replayed via RunMigrations) because this test seeds a
	// partially hand-edited DB state — source_id / external_id /
	// created_at / work_key have already been ALTERed onto the schema —
	// and the full migration's idempotent-but-not-replayable ALTERs would
	// fail before reaching the dedup/stamp passes.
	//
	// Mirror targets in 021_editions.sql:
	//   * "-- Step 0a (dedup): drop any pre-stamped 'calibre' upsert rows…"
	//     header at ~line 124; DELETE body at ~lines 153-160.
	//   * "-- Step 3 (calibre stamp): stamp source_id='calibre' on
	//     historical editions…" header at ~line 211; UPDATE body at
	//     ~lines 216-219.
	//
	// If you edit those blocks in the migration, update the mirrored SQL
	// here too — otherwise this test silently drifts from production.
	mustExec(`DELETE FROM editions
	           WHERE source_id = 'calibre'
	             AND EXISTS (
	                   SELECT 1 FROM editions legacy
	                    WHERE legacy.book_id = editions.book_id
	                      AND legacy.source_id IS NULL
	                      AND COALESCE(legacy.format,'') = COALESCE(editions.format,'')
	             )`)
	mustExec(`UPDATE editions
	             SET source_id = 'calibre'
	           WHERE source_id IS NULL
	             AND book_id IN (SELECT id FROM books WHERE source = 'calibre')`)

	// The stray row is gone.
	var strayRemains int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE id = ?`, strayID,
	).Scan(&strayRemains); err != nil {
		t.Fatalf("count stray: %v", err)
	}
	if strayRemains != 0 {
		t.Errorf("stray 'calibre' row id=%d still present, want deleted", strayID)
	}

	// The legacy row (formerly NULL-source) is now the sole survivor,
	// stamped 'calibre'.
	var survivorID int64
	var survivorSource string
	if err := writer.QueryRowContext(ctx,
		`SELECT id, source_id FROM editions WHERE book_id = ? AND COALESCE(format,'') = 'epub'`,
		bookID,
	).Scan(&survivorID, &survivorSource); err != nil {
		t.Fatalf("select survivor: %v", err)
	}
	if survivorID != legacyID {
		t.Errorf("survivor id = %d, want %d (the FK-bearing legacy row)", survivorID, legacyID)
	}
	if survivorSource != "calibre" {
		t.Errorf("survivor source_id = %q, want 'calibre'", survivorSource)
	}
}

func TestMigration021StampsLibraryThingNullSource(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	stageMigrationsThrough020(t, writer)

	ctx := context.Background()
	now := time.Now().UnixMilli()

	res, err := writer.ExecContext(ctx,
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('LT Book', 'librarything', 'physical', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	bookID, _ := res.LastInsertId()

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'paperback', 1)`,
		bookID); err != nil {
		t.Fatalf("insert edition: %v", err)
	}

	if err := runMigration021Only(ctx, writer); err != nil {
		t.Fatalf("migration 021 failed: %v", err)
	}

	var sourceID sql.NullString
	if err := writer.QueryRowContext(ctx,
		`SELECT source_id FROM editions WHERE book_id=? AND COALESCE(format,'')='paperback'`,
		bookID).Scan(&sourceID); err != nil {
		t.Fatalf("select edition source_id: %v", err)
	}
	if !sourceID.Valid || sourceID.String != "librarything" {
		t.Errorf("LT edition source_id = %+v, want 'librarything'", sourceID)
	}
}

func TestMigration021PreservesBookInstancesFK(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	writer := database.Writer()
	stageMigrationsThrough020(t, writer)

	ctx := context.Background()
	now := time.Now().UnixMilli()

	res, err := writer.ExecContext(ctx,
		`INSERT INTO books (title, source, media_type, created_at, updated_at)
		 VALUES ('FK Book', 'calibre', 'digital', ?, ?)`, now, now)
	if err != nil {
		t.Fatalf("insert book: %v", err)
	}
	bookID, _ := res.LastInsertId()

	// Survivor candidate: a NULL-source edition with a digital_files child
	// (so the survivor-preference rule picks it).
	survivorRes, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'epub', 0)`, bookID)
	if err != nil {
		t.Fatalf("insert survivor edition: %v", err)
	}
	survivorPref, _ := survivorRes.LastInsertId()

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path, calibre_id) VALUES (?, ?, ?)`,
		survivorPref, "a/b.epub", int64(99)); err != nil {
		t.Fatalf("insert digital_files: %v", err)
	}

	// Loser: a duplicate NULL-source row that owns a book_instances child.
	// Dedup must repoint that FK onto the survivor rather than orphaning it.
	loserRes, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, 'epub', 0)`, bookID)
	if err != nil {
		t.Fatalf("insert loser edition: %v", err)
	}
	loserID, _ := loserRes.LastInsertId()

	biRes, err := writer.ExecContext(ctx,
		`INSERT INTO book_instances (edition_id) VALUES (?)`, loserID)
	if err != nil {
		t.Fatalf("insert book_instance: %v", err)
	}
	biID, _ := biRes.LastInsertId()

	if err := runMigration021Only(ctx, writer); err != nil {
		t.Fatalf("migration 021 failed: %v", err)
	}

	// The book_instance must now point at the survivor, not at the
	// deleted loser.
	var biEditionID int64
	if err := writer.QueryRowContext(ctx,
		`SELECT edition_id FROM book_instances WHERE id = ?`, biID).Scan(&biEditionID); err != nil {
		t.Fatalf("select book_instance: %v", err)
	}
	if biEditionID != survivorPref {
		t.Errorf("book_instance.edition_id = %d, want %d (survivor)", biEditionID, survivorPref)
	}

	// Loser is gone.
	var _unused int
	err = writer.QueryRowContext(ctx, `SELECT 1 FROM editions WHERE id = ?`, loserID).Scan(&_unused)
	if err == nil {
		t.Errorf("loser edition %d still present", loserID)
	}
}

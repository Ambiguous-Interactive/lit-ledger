package db

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// seedEditionBook creates a book row for edition tests. Returns the id.
func seedEditionBook(t *testing.T, database *DB, title, source string) int64 {
	t.Helper()
	repo := NewBookRepository(database)
	id, err := repo.Create(context.Background(), &models.Book{
		Title:  title,
		Source: source,
	})
	if err != nil {
		t.Fatalf("seed book: %v", err)
	}
	return id
}

func TestEditionsRepository_CreateAndList(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	if err := RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	bookID := seedEditionBook(t, database, "Test Work", "calibre")
	repo := NewEditionsRepository(database)

	e1 := &models.Edition{
		BookID:     bookID,
		SourceID:   "calibre",
		IsPhysical: false,
		Format:     "epub",
	}
	id1, err := repo.Create(context.Background(), e1)
	if err != nil {
		t.Fatalf("create edition: %v", err)
	}
	if id1 <= 0 {
		t.Fatalf("edition id = %d, want > 0", id1)
	}

	e2 := &models.Edition{
		BookID:     bookID,
		SourceID:   "librarything",
		IsPhysical: true,
		Format:     "paperback",
	}
	if _, err := repo.Create(context.Background(), e2); err != nil {
		t.Fatalf("create edition 2: %v", err)
	}

	list, err := repo.ListByBookID(context.Background(), bookID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list len = %d, want 2", len(list))
	}

	sawCalibre, sawLT := false, false
	for _, e := range list {
		switch e.SourceID {
		case "calibre":
			sawCalibre = true
			if e.IsPhysical {
				t.Errorf("calibre edition marked physical")
			}
			if e.Format != "epub" {
				t.Errorf("calibre format = %q, want epub", e.Format)
			}
		case "librarything":
			sawLT = true
			if !e.IsPhysical {
				t.Errorf("librarything edition not physical")
			}
			if e.Format != "paperback" {
				t.Errorf("librarything format = %q, want paperback", e.Format)
			}
		}
	}
	if !sawCalibre || !sawLT {
		t.Errorf("expected both calibre and librarything editions, got calibre=%v lt=%v", sawCalibre, sawLT)
	}
}

func TestEditionsRepository_UpsertIdempotent(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	if err := RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	bookID := seedEditionBook(t, database, "Upsert Work", "calibre")
	repo := NewEditionsRepository(database)

	e := &models.Edition{BookID: bookID, SourceID: "calibre", Format: "epub"}
	id1, err := repo.UpsertByBookSourceFormat(context.Background(), e)
	if err != nil {
		t.Fatalf("upsert 1: %v", err)
	}

	// Second upsert with same tuple must return the existing id.
	e2 := &models.Edition{BookID: bookID, SourceID: "calibre", Format: "epub"}
	id2, err := repo.UpsertByBookSourceFormat(context.Background(), e2)
	if err != nil {
		t.Fatalf("upsert 2: %v", err)
	}
	if id1 != id2 {
		t.Fatalf("upsert returned different ids: id1=%d id2=%d", id1, id2)
	}

	list, err := repo.ListByBookID(context.Background(), bookID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 edition after idempotent upsert, got %d", len(list))
	}

	// A different format for the same source yields a new row.
	e3 := &models.Edition{BookID: bookID, SourceID: "calibre", Format: "pdf"}
	id3, err := repo.UpsertByBookSourceFormat(context.Background(), e3)
	if err != nil {
		t.Fatalf("upsert 3: %v", err)
	}
	if id3 == id1 {
		t.Errorf("expected new edition id for different format, got %d", id3)
	}
}

// TestEditionsRepositoryUpsertIsIdempotentAtRepoLayer verifies the direct
// contract of UpsertByBookSourceFormat at the repository layer: calling it
// twice with identical (book_id, source_id, format) MUST return the same
// id both times and leave the editions table with exactly one matching
// row. This is a tighter assertion than the Go-level ListByBookID check in
// TestEditionsRepository_UpsertIdempotent above — it drives a raw
// SELECT COUNT(*) against the partial UNIQUE index editions_unique_bst so
// a future regression that turns the upsert into a blind INSERT is caught
// even if the List helper grows smarter filtering.
func TestEditionsRepositoryUpsertIsIdempotentAtRepoLayer(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	bookID := seedEditionBook(t, database, "Repo Layer Upsert", "calibre")
	repo := NewEditionsRepository(database)

	first := &models.Edition{BookID: bookID, SourceID: "calibre", Format: "epub"}
	id1, err := repo.UpsertByBookSourceFormat(ctx, first)
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if id1 <= 0 {
		t.Fatalf("first upsert returned id = %d, want > 0", id1)
	}

	second := &models.Edition{BookID: bookID, SourceID: "calibre", Format: "epub"}
	id2, err := repo.UpsertByBookSourceFormat(ctx, second)
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if id1 != id2 {
		t.Fatalf("idempotent upsert returned different ids: first=%d second=%d", id1, id2)
	}

	// Explicit COUNT(*) against the actual row set — the load-bearing
	// assertion. If the upsert ever regresses into a blind INSERT path
	// (e.g. a future refactor drops the SELECT-first lookup), this
	// COUNT climbs past 1 and the test fires.
	var count int
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions
		  WHERE book_id = ? AND source_id = ? AND COALESCE(format,'') = ?`,
		bookID, "calibre", "epub",
	).Scan(&count); err != nil {
		t.Fatalf("count editions: %v", err)
	}
	if count != 1 {
		t.Fatalf("rows for (book_id, 'calibre', 'epub') = %d, want 1", count)
	}

	// And a third call in the same breath — catches a regression where
	// only the second call happens to hit the lookup branch.
	third := &models.Edition{BookID: bookID, SourceID: "calibre", Format: "epub"}
	id3, err := repo.UpsertByBookSourceFormat(ctx, third)
	if err != nil {
		t.Fatalf("third upsert: %v", err)
	}
	if id3 != id1 {
		t.Fatalf("third upsert id = %d, want %d", id3, id1)
	}
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions
		  WHERE book_id = ? AND source_id = ? AND COALESCE(format,'') = ?`,
		bookID, "calibre", "epub",
	).Scan(&count); err != nil {
		t.Fatalf("count editions after 3rd upsert: %v", err)
	}
	if count != 1 {
		t.Fatalf("rows after 3 upserts = %d, want 1", count)
	}
}

// TestEditionsRepositoryUpsertRejectsEmptySourceID pins the pre-flight
// validation that UpsertByBookSourceFormat rejects any Edition whose
// SourceID is empty or whitespace-only. An empty source_id would land
// outside the partial UNIQUE index editions_unique_bst (which filters
// `source_id IS NOT NULL`) and silently defeat the idempotency contract
// the repo exists to uphold.
func TestEditionsRepositoryUpsertRejectsEmptySourceID(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	bookID := seedEditionBook(t, database, "Missing Source Work", "calibre")
	repo := NewEditionsRepository(database)

	tests := []struct {
		name     string
		sourceID string
	}{
		{name: "empty string", sourceID: ""},
		{name: "whitespace only", sourceID: "   "},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := &models.Edition{BookID: bookID, SourceID: tc.sourceID, Format: "epub"}
			id, err := repo.UpsertByBookSourceFormat(ctx, e)
			if err == nil {
				t.Fatalf("UpsertByBookSourceFormat(sourceID=%q) returned id=%d, nil err; want validation error", tc.sourceID, id)
			}
			if id != 0 {
				t.Errorf("UpsertByBookSourceFormat(sourceID=%q) returned id=%d on error; want 0", tc.sourceID, id)
			}
			if !strings.Contains(err.Error(), "source_id must not be empty") {
				t.Fatalf("UpsertByBookSourceFormat(sourceID=%q) err = %q, want substring %q", tc.sourceID, err.Error(), "source_id must not be empty")
			}
		})
	}
}

// TestEditionsRepositoryCreateRejectsEmptySourceID mirrors the upsert
// contract at the Create entry point. Create used to be a loophole: a
// caller could bypass the UNIQUE-index idempotency discipline by writing
// directly through Create with an empty source_id (which landed the row
// outside the partial UNIQUE index editions_unique_bst). Both paths now
// reject empty / whitespace-only source_id symmetrically.
func TestEditionsRepositoryCreateRejectsEmptySourceID(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	bookID := seedEditionBook(t, database, "Create Guard", "calibre")
	repo := NewEditionsRepository(database)

	tests := []struct {
		name     string
		sourceID string
	}{
		{name: "empty string", sourceID: ""},
		{name: "whitespace only", sourceID: "   "},
		{name: "tab only", sourceID: "\t"},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			e := &models.Edition{BookID: bookID, SourceID: tc.sourceID, Format: "epub"}
			id, err := repo.Create(ctx, e)
			if err == nil {
				t.Fatalf("Create(sourceID=%q) returned id=%d, nil err; want validation error", tc.sourceID, id)
			}
			if id != 0 {
				t.Errorf("Create(sourceID=%q) returned id=%d on error; want 0", tc.sourceID, id)
			}
			if !strings.Contains(err.Error(), "source_id must not be empty") {
				t.Fatalf("Create(sourceID=%q) err = %q, want substring %q", tc.sourceID, err.Error(), "source_id must not be empty")
			}
		})
	}
}

// TestUpsertByBookSourceFormatIsPhysicalImmutable pins the
// immutable-at-first-write contract for is_physical on the upsert path.
// The first upsert stamps is_physical=true; a second upsert with
// is_physical=false for the same tuple MUST return the same edition id
// and leave the stored value untouched. Silently flipping bits would be
// a behavior change; callers that genuinely need to change is_physical
// must issue a targeted UPDATE.
func TestUpsertByBookSourceFormatIsPhysicalImmutable(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	bookID := seedEditionBook(t, database, "IsPhysical Immutable", "librarything")
	repo := NewEditionsRepository(database)

	first := &models.Edition{
		BookID:     bookID,
		SourceID:   "librarything",
		IsPhysical: true,
		Format:     "paperback",
	}
	id1, err := repo.UpsertByBookSourceFormat(ctx, first)
	if err != nil {
		t.Fatalf("first upsert: %v", err)
	}

	second := &models.Edition{
		BookID:     bookID,
		SourceID:   "librarything",
		IsPhysical: false, // intentional mismatch
		Format:     "paperback",
	}
	id2, err := repo.UpsertByBookSourceFormat(ctx, second)
	if err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if id1 != id2 {
		t.Fatalf("upsert returned different ids (%d vs %d); expected stable id", id1, id2)
	}

	var stored int64
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT is_physical FROM editions WHERE id = ?`, id1).Scan(&stored); err != nil {
		t.Fatalf("scan stored is_physical: %v", err)
	}
	if stored != 1 {
		t.Fatalf("stored is_physical = %d, want 1 (immutable at first write)", stored)
	}
}

// Migration 022 executes three ordered steps in a single transaction:
//   1. DROP the old partial UNIQUE index editions_unique_bst so the
//      dedup DELETE and backfill UPDATE that follow cannot trip it.
//   2. DEDUP rows that would collide under the new canonical
//      expression COALESCE(NULLIF(TRIM(format),''), 'other'), keeping
//      the row with a non-NULL external_id first, then the oldest
//      created_at, then the smallest id as a deterministic tiebreaker.
//   3. UPDATE NULL/empty/whitespace formats to 'other'.
//   4. CREATE the new partial UNIQUE index with the canonical
//      expression so subsequent writes cannot reintroduce duplicates.
//
// The tests below (TestMigration022BackfillsEmptyFormats,
// TestMigration022DedupCollisions,
// TestMigration022UniqueIndexCollapsesCanonicalFormats) collectively pin
// that sequence. TestMigration022DedupCollisions is the load-bearing
// end-to-end test that a production-shaped collision (a legacy NULL
// edition plus a freshly-inserted 'other' edition for the same
// (book_id, source_id) tuple) survives the migration with exactly one
// row and the correct external_id preserved.

// TestMigration022BackfillsEmptyFormats asserts migration 022's behavior
// on a simulated pre-022 state: rows with empty or whitespace-only format
// values are normalized to 'other' so the partial UNIQUE index keyed on
// the canonical expression cannot double-count them against new
// "other"-canonicalized upserts.
//
// Note: the editions table's format column has been NOT NULL CHECK-listed
// since migration 001, so we cannot seed a literal NULL-format row here.
// Real-world NULL rows existed only during the brief pre-021 window when
// the CHECK constraint was relaxed on some dev branches; migration 022's
// `format IS NULL` clause is a defensive safety net for those edge DBs.
// The whitespace-only case is the representative backfill exercise we
// can reproduce here.
func TestMigration022BackfillsEmptyFormats(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	bookID := seedEditionBook(t, database, "Migration 022", "calibre")

	// Temporarily drop the CHECK-listed format column's discipline by
	// disabling CHECK enforcement via PRAGMA ignore_check_constraints
	// for this test's scope. This is a testing-only affordance; the
	// production path is exercised by TestUpsertLocatesLegacyNullFormatRow.
	if _, err := database.Writer().ExecContext(ctx, `PRAGMA ignore_check_constraints = 1`); err != nil {
		t.Fatalf("disable CHECK: %v", err)
	}
	t.Cleanup(func() {
		_, _ = database.Writer().ExecContext(ctx, `PRAGMA ignore_check_constraints = 0`)
	})

	_, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, ?, 0, '   ', NULL, ?),
		        (?, ?, 0, '', NULL, ?)`,
		bookID, "legacy-ws", 0,
		bookID, "legacy-empty", 0,
	)
	if err != nil {
		t.Fatalf("seeding legacy rows: %v", err)
	}

	// Simulate migration 022 step 1 (backfill). The UPDATE is idempotent
	// on already-canonicalized rows.
	if _, err := database.Writer().ExecContext(ctx,
		`UPDATE editions SET format = 'other' WHERE format IS NULL OR TRIM(format) = ''`); err != nil {
		t.Fatalf("backfill exec: %v", err)
	}

	rows, err := database.Reader().QueryContext(ctx,
		`SELECT format FROM editions WHERE book_id = ? ORDER BY id`, bookID)
	if err != nil {
		t.Fatalf("query editions: %v", err)
	}
	defer rows.Close()

	var formats []string
	for rows.Next() {
		var f sql.NullString
		if err := rows.Scan(&f); err != nil {
			t.Fatalf("scan format: %v", err)
		}
		formats = append(formats, f.String)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows err: %v", err)
	}
	if len(formats) < 2 {
		t.Fatalf("expected at least 2 seeded rows, got %d", len(formats))
	}
	for _, f := range formats {
		if f != "other" {
			t.Errorf("format = %q, want %q after backfill", f, "other")
		}
	}
}

// TestMigration022UniqueIndexCollapsesCanonicalFormats pins the new
// partial UNIQUE index contract from migration 022: two rows sharing
// (book_id, source_id) where one carries a whitespace-only format and
// the other 'other' MUST NOT coexist — the canonical expression
//
//	COALESCE(NULLIF(TRIM(format), ''), 'other')
//
// collapses both to 'other'. Before migration 022 the old expression
//
//	COALESCE(format, '')
//
// would key whitespace-only formats as themselves, distinct from 'other'.
//
// We use PRAGMA ignore_check_constraints to bypass the format CHECK list
// so we can seed a whitespace-only value. The UNIQUE index is enforced
// independently of CHECK and therefore still fires.
func TestMigration022UniqueIndexCollapsesCanonicalFormats(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	if _, err := database.Writer().ExecContext(ctx, `PRAGMA ignore_check_constraints = 1`); err != nil {
		t.Fatalf("disable CHECK: %v", err)
	}
	t.Cleanup(func() {
		_, _ = database.Writer().ExecContext(ctx, `PRAGMA ignore_check_constraints = 0`)
	})

	bookID := seedEditionBook(t, database, "Canonical Collapse", "calibre")

	// First write: whitespace-only format.
	_, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, 'calibre', 0, '   ', NULL, ?)`,
		bookID, 0,
	)
	if err != nil {
		t.Fatalf("insert whitespace-format: %v", err)
	}

	// Second write: format='other' for the SAME (book_id, source_id).
	// Under the new canonical expression the two rows collide on the
	// UNIQUE index and the second insert is rejected.
	_, err = database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, 'calibre', 0, 'other', NULL, ?)`,
		bookID, 0,
	)
	if err == nil {
		t.Fatal("expected UNIQUE constraint violation collapsing whitespace-only and 'other' format; got nil err")
	}
	if !strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
		t.Fatalf("expected UNIQUE constraint error, got: %v", err)
	}
}

// TestMigration022DedupCollisions is the load-bearing end-to-end test
// for the migration's critical ordering. It reproduces the production-
// shaped state that would have tripped a UNIQUE-constraint violation if
// the migration did the backfill UPDATE while the old index was still
// live:
//
//   - Row A: (book_id=1, source_id='calibre', format='   ' (whitespace),
//     created_at=100, external_id='A')
//   - Row B: (book_id=1, source_id='calibre', format='other',
//     created_at=200, external_id='B')
//
// Under the NEW canonical expression both rows collapse onto the same
// key: whitespace TRIMs to the empty string, NULLIF maps the empty
// string to NULL, and COALESCE fills NULL with 'other'. Under the OLD
// expression Row A's key is '   ' and Row B's is 'other', so they
// coexist. The migration must:
//  1. drop the old index first,
//  2. dedup collisions (keep the row with a non-NULL external_id,
//     then oldest created_at, then smallest id — here Row A wins on
//     oldest-created-at),
//  3. backfill empty / whitespace → 'other',
//  4. recreate the canonical-expression UNIQUE index.
//
// After the migration runs a single row remains, it carries
// external_id='A' (the winner), and the new partial UNIQUE index with
// the canonical expression is live (asserted by issuing a write that
// would collide under the new expression).
//
// NOTE: the editions table's `format` column is STRICT NOT NULL in the
// shipped schema, so a literal-NULL legacy row cannot be synthesized
// against it. Migration 022's `format IS NULL` clause is a defensive
// safety net for edge DBs that existed briefly on dev branches before
// the NOT NULL landed. The whitespace-only case drives the same Step 2
// dedup + Step 3 backfill code path that a NULL row would, so the
// ordering contract is still exercised end-to-end.
func TestMigration022DedupCollisions(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("initial RunMigrations: %v", err)
	}

	// Guard against future-migration drift: if a later migration alters or drops
	// editions_unique_bst, the un-apply logic below would leave the DB in an
	// inconsistent state. Require the post-022 index to be present so this test
	// fails loudly when that invariant changes.
	var ddl string
	if err := database.Reader().QueryRow(
		"SELECT sql FROM sqlite_master WHERE type='index' AND name='editions_unique_bst'",
	).Scan(&ddl); err != nil {
		t.Fatalf("editions_unique_bst missing: %v (did a later migration rename or drop it?)", err)
	}
	if !strings.Contains(ddl, "NULLIF(TRIM(format)") {
		t.Fatalf("editions_unique_bst DDL %q does not match post-022 expression; did a later migration change the index?", ddl)
	}

	// Un-apply migration 022 so we can re-run it against a seeded
	// collision state. Dropping the 022 row from schema_migrations
	// makes the next RunMigrations re-execute the file.
	//
	// We also replace the current canonical-expression index with the
	// pre-022 expression so the seeded rows (NULL format + 'other'
	// format for the same book_id/source_id) DO NOT collide under the
	// pre-022 index but WOULD collide under the post-022 index. This
	// is the exact production shape the fix must survive.
	if _, err := database.Writer().ExecContext(ctx,
		`DELETE FROM schema_migrations WHERE name = '022_editions_canonical_format.sql'`); err != nil {
		t.Fatalf("unapplying 022 schema_migrations row: %v", err)
	}
	if _, err := database.Writer().ExecContext(ctx,
		`DROP INDEX IF EXISTS editions_unique_bst`); err != nil {
		t.Fatalf("dropping canonical index: %v", err)
	}
	if _, err := database.Writer().ExecContext(ctx,
		`CREATE UNIQUE INDEX editions_unique_bst
		    ON editions(book_id, source_id, COALESCE(format, ''))
		    WHERE source_id IS NOT NULL`); err != nil {
		t.Fatalf("recreating legacy index: %v", err)
	}

	// Ignore the CHECK constraint on format so we can seed a NULL row.
	// Migration 022 explicitly defends against NULL formats.
	if _, err := database.Writer().ExecContext(ctx,
		`PRAGMA ignore_check_constraints = 1`); err != nil {
		t.Fatalf("disable CHECK: %v", err)
	}
	t.Cleanup(func() {
		_, _ = database.Writer().ExecContext(ctx, `PRAGMA ignore_check_constraints = 0`)
	})

	bookID := seedEditionBook(t, database, "Collision Work", "calibre")

	// Row A: whitespace-only format, oldest created_at, has external_id 'A'.
	// Row B: 'other' format, newer created_at, has external_id 'B'.
	// Under the NEW canonical expression both collapse to
	// (bookID, 'calibre', 'other'). Under the OLD expression Row A's
	// index key is '   ' and Row B's is 'other' — so they coexist.
	resA, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, 'calibre', 0, '   ', 'A', 100)`,
		bookID)
	if err != nil {
		t.Fatalf("seeding Row A (whitespace format): %v", err)
	}
	idA, err := resA.LastInsertId()
	if err != nil {
		t.Fatalf("Row A LastInsertId: %v", err)
	}

	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, 'calibre', 0, 'other', 'B', 200)`,
		bookID); err != nil {
		t.Fatalf("seeding Row B ('other' format): %v", err)
	}

	// Sanity: both rows are alive under the old index.
	var preCount int
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ? AND source_id = 'calibre'`,
		bookID).Scan(&preCount); err != nil {
		t.Fatalf("pre-migration count: %v", err)
	}
	if preCount != 2 {
		t.Fatalf("pre-migration count = %d, want 2 (both seeded rows alive under legacy index)", preCount)
	}

	// Re-run migrations. 022 is the only unapplied file; it must
	// (1) drop the legacy index, (2) dedup the collision keeping the
	// winner, (3) backfill NULL → 'other', (4) create the canonical
	// index. If the migration tried to do the UPDATE before the
	// dedup (or left the old index live during the UPDATE), step (3)
	// would raise a UNIQUE constraint violation and this call would
	// return an error.
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("re-running migrations after collision seed: %v", err)
	}

	// Exactly one row remains for this (book_id, source_id).
	var postCount int
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ? AND source_id = 'calibre'`,
		bookID).Scan(&postCount); err != nil {
		t.Fatalf("post-migration count: %v", err)
	}
	if postCount != 1 {
		t.Fatalf("post-migration count = %d, want 1", postCount)
	}

	// The surviving row is Row A: it has a non-NULL external_id AND
	// the oldest created_at, so both the external-id-preference and
	// the created_at tiebreakers point at it. Format must now be
	// 'other' (backfilled from NULL).
	var survivorID int64
	var survivorExternal sql.NullString
	var survivorFormat sql.NullString
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT id, external_id, format FROM editions
		  WHERE book_id = ? AND source_id = 'calibre'`,
		bookID).Scan(&survivorID, &survivorExternal, &survivorFormat); err != nil {
		t.Fatalf("scanning survivor: %v", err)
	}
	if survivorID != idA {
		t.Fatalf("survivor id = %d, want %d (Row A, oldest created_at)", survivorID, idA)
	}
	if !survivorExternal.Valid || survivorExternal.String != "A" {
		t.Errorf("survivor external_id = %v, want 'A'", survivorExternal)
	}
	if !survivorFormat.Valid || survivorFormat.String != "other" {
		t.Errorf("survivor format = %v, want 'other' (NULL-format row was backfilled)", survivorFormat)
	}

	// The new canonical-expression UNIQUE index is live: a fresh
	// attempt to insert another 'other' row for the same
	// (book_id, source_id) must fail. This doubles as a regression
	// guard that the index was recreated at the end of the migration.
	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, 'calibre', 0, 'other', 'C', 300)`,
		bookID); err == nil {
		t.Fatal("expected UNIQUE constraint violation on second 'other' insert; got nil err")
	} else if !strings.Contains(strings.ToUpper(err.Error()), "UNIQUE") {
		t.Fatalf("expected UNIQUE constraint error, got: %v", err)
	}

	// Assert the partial UNIQUE index exists with the canonical
	// expression. sqlite_master's `sql` column carries the original
	// CREATE statement, so we can look for the canonical expression
	// substring (newline- and whitespace-tolerant).
	var idxSQL sql.NullString
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type='index' AND name='editions_unique_bst'`,
	).Scan(&idxSQL); err != nil {
		t.Fatalf("fetching index sql: %v", err)
	}
	if !idxSQL.Valid {
		t.Fatal("editions_unique_bst index is missing after migration 022")
	}
	if !strings.Contains(idxSQL.String, "NULLIF(TRIM(format)") {
		t.Errorf("editions_unique_bst SQL does not use canonical expression: %q", idxSQL.String)
	}
}

// TestUpsertLocatesLegacyRowAfterCanonicalBackfill asserts the fallback
// SELECT expression in UpsertByBookSourceFormat matches migration 022's
// index canonicalization. A pre-022-shaped row (format='  ') survives
// the backfill as 'other'; a new upsert with empty input format must
// resolve onto the stored (now-'other') row rather than attempting to
// create a duplicate.
func TestUpsertLocatesLegacyRowAfterCanonicalBackfill(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	ctx := context.Background()
	if err := RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	if _, err := database.Writer().ExecContext(ctx, `PRAGMA ignore_check_constraints = 1`); err != nil {
		t.Fatalf("disable CHECK: %v", err)
	}
	t.Cleanup(func() {
		_, _ = database.Writer().ExecContext(ctx, `PRAGMA ignore_check_constraints = 0`)
	})

	bookID := seedEditionBook(t, database, "Legacy resolve", "calibre")

	// Seed a legacy whitespace-format row. Then apply the 022 backfill.
	res, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, is_physical, format, external_id, created_at)
		 VALUES (?, 'calibre', 0, '   ', NULL, ?)`,
		bookID, 0,
	)
	if err != nil {
		t.Fatalf("seeding legacy row: %v", err)
	}
	if _, err := database.Writer().ExecContext(ctx,
		`UPDATE editions SET format = 'other' WHERE format IS NULL OR TRIM(format) = ''`); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	seedID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}

	repo := NewEditionsRepository(database)
	// Upsert with EMPTY format. Canonicalization maps it to 'other',
	// which matches the backfilled row.
	got, err := repo.UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID:   bookID,
		SourceID: "calibre",
		Format:   "",
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if got != seedID {
		t.Fatalf("upsert returned id=%d, want the seeded id=%d (should resolve, not duplicate)", got, seedID)
	}

	var count int
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ? AND source_id = 'calibre'`, bookID,
	).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("editions count = %d, want 1", count)
	}
}

func TestEditionsRepository_DeleteByBookAndSource(t *testing.T) {
	t.Parallel()

	database := newTestDB(t)
	if err := RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("migrations: %v", err)
	}

	bookID := seedEditionBook(t, database, "Delete Work", "calibre")
	repo := NewEditionsRepository(database)

	for _, format := range []string{"epub", "pdf", "mobi"} {
		if _, err := repo.Create(context.Background(), &models.Edition{
			BookID: bookID, SourceID: "calibre", Format: format,
		}); err != nil {
			t.Fatalf("create %q: %v", format, err)
		}
	}
	if _, err := repo.Create(context.Background(), &models.Edition{
		BookID: bookID, SourceID: "librarything", IsPhysical: true, Format: "paperback",
	}); err != nil {
		t.Fatalf("create librarything: %v", err)
	}

	n, err := repo.DeleteByBookAndSource(context.Background(), bookID, "calibre")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n != 3 {
		t.Errorf("deleted = %d, want 3", n)
	}

	list, err := repo.ListByBookID(context.Background(), bookID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 remaining edition, got %d", len(list))
	}
	if list[0].SourceID != "librarything" {
		t.Errorf("remaining edition source = %q, want librarything", list[0].SourceID)
	}
}

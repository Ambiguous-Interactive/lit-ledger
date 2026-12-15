package db

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// seedOverlapSyncLogAt inserts a sync_log with an explicit started_at so
// tests can stamp presence rows with any observed_at without tripping the
// calibre_book_presence.observed_at >= calibre_sync_log.started_at trigger.
func seedOverlapSyncLogAt(
	t *testing.T, ctx context.Context, repo *CalibreRepository,
	libraryID int64, status string, startedAtMs int64,
) int64 {
	t.Helper()
	started := models.FromUnixMilli(startedAtMs)
	log := &models.CalibreSyncLog{
		LibraryID: libraryID,
		Status:    status,
		StartedAt: started,
	}
	if status == "completed" || status == "failed" {
		log.CompletedAt = &started
	}
	id, err := repo.CreateSyncLog(ctx, log)
	if err != nil {
		t.Fatalf("seed sync_log (%s) at %d: %v", status, startedAtMs, err)
	}
	return id
}

// seedOverlapBook inserts a minimal books row so presence.book_id FK resolves.
// Returns the inserted id.
func seedOverlapBook(t *testing.T, ctx context.Context, database *DB, id int64, title string) int64 {
	t.Helper()
	now := int64(1_700_000_000_000)
	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		id, title, now, now,
	); err != nil {
		t.Fatalf("seed book %d: %v", id, err)
	}
	return id
}

// seedOverlapPresence writes a presence row with an optional hash and explicit
// observed_at (so tests can order deterministically without relying on wall
// clock).
func seedOverlapPresence(
	t *testing.T, ctx context.Context, repo *CalibreRepository,
	syncLogID, libraryID, calibreBookID, bookID int64,
	hash *string, observedAtMs int64,
) {
	t.Helper()
	var bID *int64
	if bookID != 0 {
		id := bookID
		bID = &id
	}
	p := &models.CalibreBookPresence{
		SyncLogID:     syncLogID,
		LibraryID:     libraryID,
		CalibreBookID: calibreBookID,
		BookID:        bID,
		FileHash:      hash,
		ObservedAt:    models.FromUnixMilli(observedAtMs),
	}
	if err := repo.CreateBookPresence(ctx, p); err != nil {
		t.Fatalf("seed presence lib=%d cal=%d: %v", libraryID, calibreBookID, err)
	}
}

// TestListOverlapEmpty verifies the VIEW returns zero rows when there is no
// presence data whatsoever.
func TestListOverlapEmpty(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	got, err := repo.ListOverlap(ctx)
	if err != nil {
		t.Fatalf("ListOverlap: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("overlap len = %d, want 0", len(got))
	}
}

// TestListOverlapReturnsMultiLibraryBooks seeds two libraries sharing one book
// and verifies a single overlap row is emitted with both library IDs.
func TestListOverlapReturnsMultiLibraryBooks(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "overlap-multi-a")
	libB := seedPresenceTestLibrary(t, ctx, repo, "overlap-multi-b")
	syncA := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	syncB := seedOverlapSyncLogAt(t, ctx, repo, libB, "completed", 1_700_000_000_000)

	bookID := seedOverlapBook(t, ctx, database, 1, "Shared")
	seedOverlapPresence(t, ctx, repo, syncA, libA, 10, bookID, nil, 1_700_000_001_000)
	seedOverlapPresence(t, ctx, repo, syncB, libB, 20, bookID, nil, 1_700_000_002_000)

	got, err := repo.ListOverlap(ctx)
	if err != nil {
		t.Fatalf("ListOverlap: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("overlap rows = %d, want 1", len(got))
	}
	if got[0].BookID != bookID {
		t.Errorf("book_id = %d, want %d", got[0].BookID, bookID)
	}
	if got[0].LibraryCount != 2 {
		t.Errorf("library_count = %d, want 2", got[0].LibraryCount)
	}
	wantIDs := []int64{libA, libB}
	sortInt64s(wantIDs)
	if !reflect.DeepEqual(got[0].LibraryIDs, wantIDs) {
		t.Errorf("library_ids = %v, want %v", got[0].LibraryIDs, wantIDs)
	}
}

// TestListOverlapRespectsCompletedStatus inserts a running sync_log with a
// presence row pointing at a DIFFERENT book in libA; the view must still
// reflect only the previously-completed sync's snapshot.
func TestListOverlapRespectsCompletedStatus(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "overlap-completed-a")
	libB := seedPresenceTestLibrary(t, ctx, repo, "overlap-completed-b")

	syncA := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	syncB := seedOverlapSyncLogAt(t, ctx, repo, libB, "completed", 1_700_000_000_000)

	shared := seedOverlapBook(t, ctx, database, 1, "Shared")
	seedOverlapPresence(t, ctx, repo, syncA, libA, 10, shared, nil, 1_700_000_001_000)
	seedOverlapPresence(t, ctx, repo, syncB, libB, 20, shared, nil, 1_700_000_002_000)

	// Now start a running sync on libA that observes a DIFFERENT book (not
	// in libB). If the view (incorrectly) treated running syncs as the
	// latest, the overlap for `shared` would disappear.
	running := seedOverlapSyncLogAt(t, ctx, repo, libA, "running", 1_700_000_005_000)
	other := seedOverlapBook(t, ctx, database, 2, "Only libA, running sync")
	seedOverlapPresence(t, ctx, repo, running, libA, 11, other, nil, 1_700_000_010_000)

	got, err := repo.ListOverlap(ctx)
	if err != nil {
		t.Fatalf("ListOverlap: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("overlap rows = %d, want 1 (running sync must not shadow completed)", len(got))
	}
	if got[0].BookID != shared {
		t.Errorf("book_id = %d, want %d", got[0].BookID, shared)
	}
}

// TestListPresenceForBookEmpty returns an empty slice (not nil) when no
// presence rows exist for the book.
func TestListPresenceForBookEmpty(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	got, err := repo.ListPresenceForBook(ctx, 999)
	if err != nil {
		t.Fatalf("ListPresenceForBook: %v", err)
	}
	if got == nil {
		t.Fatal("ListPresenceForBook returned nil, want empty slice")
	}
	if len(got) != 0 {
		t.Errorf("len = %d, want 0", len(got))
	}
}

// TestListPresenceForBookOrderedByObservedAt seeds three presence rows out of
// order and verifies the query orders them ascending on observed_at.
func TestListPresenceForBookOrderedByObservedAt(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "presence-order-a")
	// Each sync_log creates a unique sync_log_id; three completed syncs
	// with deliberately-increasing started_at values.
	s1 := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	s2 := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	s3 := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	bookID := seedOverlapBook(t, ctx, database, 1, "Ordered")

	// Insert out of chronological order to prove the ORDER BY runs.
	seedOverlapPresence(t, ctx, repo, s3, libA, 1, bookID, nil, 1_700_000_003_000)
	seedOverlapPresence(t, ctx, repo, s1, libA, 2, bookID, nil, 1_700_000_001_000)
	seedOverlapPresence(t, ctx, repo, s2, libA, 3, bookID, nil, 1_700_000_002_000)

	got, err := repo.ListPresenceForBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListPresenceForBook: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	for i := 1; i < len(got); i++ {
		prev := got[i-1].ObservedAt.Time.UnixMilli()
		cur := got[i].ObservedAt.Time.UnixMilli()
		if cur < prev {
			t.Errorf("observed_at not monotonic at i=%d: prev=%d cur=%d", i, prev, cur)
		}
	}
}

// TestListTombstonesForBookEmpty returns an empty slice when no tombstones
// match the book_id.
func TestListTombstonesForBookEmpty(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	got, err := repo.ListTombstonesForBook(ctx, 999)
	if err != nil {
		t.Fatalf("ListTombstonesForBook: %v", err)
	}
	if got == nil {
		t.Fatal("returned nil, want empty slice")
	}
	if len(got) != 0 {
		t.Errorf("len = %d, want 0", len(got))
	}
}

// TestListTombstonesForBookOrderedByLastSeenAt inserts tombstones for the
// same logical book across two libraries and verifies ASC ordering.
func TestListTombstonesForBookOrderedByLastSeenAt(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "tombstone-order-a")
	libB := seedPresenceTestLibrary(t, ctx, repo, "tombstone-order-b")
	bookID := seedOverlapBook(t, ctx, database, 1, "Gone")

	// Two tombstones; B was last_seen earlier than A so A should come second.
	early := models.FromUnixMilli(1_700_000_001_000)
	mid := models.FromUnixMilli(1_700_000_002_000)
	late := models.FromUnixMilli(1_700_000_003_000)

	id := bookID
	if err := repo.UpsertTombstone(ctx, &models.CalibreBookTombstone{
		LibraryID: libA, CalibreBookID: 10, BookID: &id,
		FirstSeenAt: early, LastSeenAt: late, RemovedAt: &late,
	}); err != nil {
		t.Fatalf("upsert A: %v", err)
	}
	if err := repo.UpsertTombstone(ctx, &models.CalibreBookTombstone{
		LibraryID: libB, CalibreBookID: 20, BookID: &id,
		FirstSeenAt: early, LastSeenAt: mid, RemovedAt: &mid,
	}); err != nil {
		t.Fatalf("upsert B: %v", err)
	}

	got, err := repo.ListTombstonesForBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListTombstonesForBook: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].LibraryID != libB {
		t.Errorf("first tombstone library = %d, want %d (B, earlier last_seen_at)", got[0].LibraryID, libB)
	}
	if got[1].LibraryID != libA {
		t.Errorf("second tombstone library = %d, want %d (A, later last_seen_at)", got[1].LibraryID, libA)
	}
}

// TestListVersionsForBookSingleHash seeds one hash across two libraries and
// verifies a single version row is emitted with both libraries present.
func TestListVersionsForBookSingleHash(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "version-single-a")
	libB := seedPresenceTestLibrary(t, ctx, repo, "version-single-b")
	sA := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	sB := seedOverlapSyncLogAt(t, ctx, repo, libB, "completed", 1_700_000_000_000)
	bookID := seedOverlapBook(t, ctx, database, 1, "Single hash")

	h := strings.Repeat("a", 64)
	seedOverlapPresence(t, ctx, repo, sA, libA, 1, bookID, &h, 1_700_000_001_000)
	seedOverlapPresence(t, ctx, repo, sB, libB, 2, bookID, &h, 1_700_000_002_000)

	got, err := repo.ListVersionsForBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListVersionsForBook: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("versions len = %d, want 1", len(got))
	}
	if got[0].Hash != h {
		t.Errorf("hash = %q, want %q", got[0].Hash, h)
	}
	wantIDs := []int64{libA, libB}
	sortInt64s(wantIDs)
	if !reflect.DeepEqual(got[0].LibraryIDs, wantIDs) {
		t.Errorf("library_ids = %v, want %v", got[0].LibraryIDs, wantIDs)
	}
	if got[0].FirstSeenAt.Time.UnixMilli() != 1_700_000_001_000 {
		t.Errorf("first_seen_at = %d, want 1_700_000_001_000", got[0].FirstSeenAt.Time.UnixMilli())
	}
	if got[0].LastSeenAt.Time.UnixMilli() != 1_700_000_002_000 {
		t.Errorf("last_seen_at = %d, want 1_700_000_002_000", got[0].LastSeenAt.Time.UnixMilli())
	}
}

// TestListVersionsForBookMultipleHashesSameBook simulates a re-download of
// a book's file (producing a second distinct hash) and verifies the two
// hashes form two version groups.
func TestListVersionsForBookMultipleHashesSameBook(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "version-multi")
	s1 := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	s2 := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	bookID := seedOverlapBook(t, ctx, database, 1, "Two versions")

	hOld := strings.Repeat("a", 64)
	hNew := strings.Repeat("b", 64)
	seedOverlapPresence(t, ctx, repo, s1, libA, 1, bookID, &hOld, 1_700_000_001_000)
	seedOverlapPresence(t, ctx, repo, s2, libA, 2, bookID, &hNew, 1_700_000_002_000)

	got, err := repo.ListVersionsForBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListVersionsForBook: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("versions len = %d, want 2", len(got))
	}
	// Ordered by first_seen_at ASC => hOld first.
	if got[0].Hash != hOld {
		t.Errorf("first version hash = %q, want %q", got[0].Hash, hOld)
	}
	if got[1].Hash != hNew {
		t.Errorf("second version hash = %q, want %q", got[1].Hash, hNew)
	}
}

// TestListVersionsForBookIgnoresNullHash asserts presence rows without a
// file_hash are excluded from the grouping.
func TestListVersionsForBookIgnoresNullHash(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "version-null")
	s1 := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	bookID := seedOverlapBook(t, ctx, database, 1, "Null hash")

	h := strings.Repeat("c", 64)
	seedOverlapPresence(t, ctx, repo, s1, libA, 1, bookID, &h, 1_700_000_001_000)
	seedOverlapPresence(t, ctx, repo, s1, libA, 2, bookID, nil, 1_700_000_002_000)

	got, err := repo.ListVersionsForBook(ctx, bookID)
	if err != nil {
		t.Fatalf("ListVersionsForBook: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("versions len = %d, want 1 (null-hash row must be ignored)", len(got))
	}
	if got[0].Hash != h {
		t.Errorf("hash = %q, want %q", got[0].Hash, h)
	}
	// Pin single-library array handling: the JSON aggregation path must
	// yield a 1-element LibraryIDs slice here (not zero, not the full set).
	if len(got[0].LibraryIDs) != 1 {
		t.Errorf("library_ids len = %d, want 1", len(got[0].LibraryIDs))
	}
}

// TestListPresenceForBookIgnoresOrphanedPresence seeds a presence row, then
// deletes the underlying books row. The ON DELETE SET NULL cascade on
// calibre_book_presence.book_id must preserve the row but null out its
// book_id, so ListPresenceForBook (which filters on book_id = ?) must return
// an empty slice for the original ID. We verify via a raw SELECT that the
// row is still present -- just detached from its logical book.
func TestListPresenceForBookIgnoresOrphanedPresence(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "orphan-presence")
	sA := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	bookID := seedOverlapBook(t, ctx, database, 1, "About to be orphaned")
	seedOverlapPresence(t, ctx, repo, sA, libA, 10, bookID, nil, 1_700_000_001_000)

	// Sanity: the presence row is visible before we delete the book.
	pre, err := repo.ListPresenceForBook(ctx, bookID)
	if err != nil {
		t.Fatalf("pre-delete list: %v", err)
	}
	if len(pre) != 1 {
		t.Fatalf("pre-delete len = %d, want 1", len(pre))
	}

	// Detach: delete the books row; SET NULL cascade nulls book_id.
	if _, err := database.Writer().ExecContext(ctx,
		`DELETE FROM books WHERE id = ?`, bookID,
	); err != nil {
		t.Fatalf("delete book: %v", err)
	}

	got, err := repo.ListPresenceForBook(ctx, bookID)
	if err != nil {
		t.Fatalf("post-delete list: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("post-delete len = %d, want 0 (SET NULL must detach)", len(got))
	}

	// Verify the row still exists, book_id is NULL, and all other columns
	// survived the cascade. This guards against an accidental ON DELETE
	// CASCADE migration that would delete rather than detach.
	var total int
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM calibre_book_presence WHERE library_id = ? AND calibre_book_id = ?`,
		libA, 10,
	).Scan(&total); err != nil {
		t.Fatalf("raw count: %v", err)
	}
	if total != 1 {
		t.Errorf("raw row count = %d, want 1 (presence must survive SET NULL)", total)
	}
	var bookIDCol interface{}
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT book_id FROM calibre_book_presence WHERE library_id = ? AND calibre_book_id = ?`,
		libA, 10,
	).Scan(&bookIDCol); err != nil {
		t.Fatalf("raw book_id: %v", err)
	}
	if bookIDCol != nil {
		t.Errorf("raw book_id = %v, want nil after SET NULL cascade", bookIDCol)
	}
}

// TestListOverlapExcludesNullBookID seeds a presence row with book_id=NULL
// explicitly and asserts the calibre_book_overlap VIEW ignores it. The VIEW
// is defined to group by book_id, so NULL rows must be filtered out rather
// than collapsed into a phantom "NULL" group.
func TestListOverlapExcludesNullBookID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libA := seedPresenceTestLibrary(t, ctx, repo, "null-book-a")
	libB := seedPresenceTestLibrary(t, ctx, repo, "null-book-b")
	sA := seedOverlapSyncLogAt(t, ctx, repo, libA, "completed", 1_700_000_000_000)
	sB := seedOverlapSyncLogAt(t, ctx, repo, libB, "completed", 1_700_000_000_000)

	// Seed two presence rows with book_id=NULL across the two libraries.
	// Passing bookID=0 to seedOverlapPresence yields a nil *int64, which
	// CreateBookPresence writes as SQL NULL.
	seedOverlapPresence(t, ctx, repo, sA, libA, 10, 0, nil, 1_700_000_001_000)
	seedOverlapPresence(t, ctx, repo, sB, libB, 20, 0, nil, 1_700_000_002_000)

	got, err := repo.ListOverlap(ctx)
	if err != nil {
		t.Fatalf("ListOverlap: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("overlap len = %d, want 0 (NULL book_id must not overlap)", len(got))
	}
}

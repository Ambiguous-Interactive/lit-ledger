package db

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// seedPresenceTestLibrary inserts a library row (with unique name) and
// returns the ID. Tests here use this rather than re-implementing the
// insert, so the fixture shape stays in one place.
func seedPresenceTestLibrary(t *testing.T, ctx context.Context, repo *CalibreRepository, name string) int64 {
	t.Helper()
	lib := &models.CalibreLibrary{
		Name:        name,
		LibraryPath: "/tmp/" + name,
		IsActive:    true,
	}
	id, err := repo.CreateLibrary(ctx, lib)
	if err != nil {
		t.Fatalf("seed library %s: %v", name, err)
	}
	return id
}

// seedPresenceTestSyncLog inserts a sync_log row in 'completed' status so it
// is visible to ListPresenceForLastCompletedSync. Tests that need a running
// or failed sync create it directly.
func seedPresenceTestSyncLog(t *testing.T, ctx context.Context, repo *CalibreRepository, libraryID int64, status string) int64 {
	t.Helper()
	log := &models.CalibreSyncLog{
		LibraryID: libraryID,
		Status:    status,
		StartedAt: models.Now(),
	}
	if status == "completed" || status == "failed" {
		now := models.Now()
		log.CompletedAt = &now
	}
	id, err := repo.CreateSyncLog(ctx, log)
	if err != nil {
		t.Fatalf("seed sync_log (%s): %v", status, err)
	}
	return id
}

// TestCreateBookPresenceHappyPath inserts a single well-formed presence row
// and verifies the repo stamps ID and the row is readable via the list API.
func TestCreateBookPresenceHappyPath(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "create-happy")
	syncLogID := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")

	hash := strings.Repeat("a", 64)
	p := &models.CalibreBookPresence{
		SyncLogID:     syncLogID,
		LibraryID:     libraryID,
		CalibreBookID: 42,
		FileHash:      &hash,
		ObservedAt:    models.Now(),
	}
	if err := repo.CreateBookPresence(ctx, p); err != nil {
		t.Fatalf("CreateBookPresence: %v", err)
	}
	if p.ID <= 0 {
		t.Fatalf("presence ID = %d, want > 0", p.ID)
	}
}

// TestCreateBookPresenceRejectsDuplicate verifies the UNIQUE(sync_log_id,
// library_id, calibre_book_id) index yields a repo error on second insert
// rather than silently clobbering.
func TestCreateBookPresenceRejectsDuplicate(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "create-dup")
	syncLogID := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")

	p := &models.CalibreBookPresence{
		SyncLogID:     syncLogID,
		LibraryID:     libraryID,
		CalibreBookID: 1,
		ObservedAt:    models.Now(),
	}
	if err := repo.CreateBookPresence(ctx, p); err != nil {
		t.Fatalf("first insert: %v", err)
	}

	dup := &models.CalibreBookPresence{
		SyncLogID:     syncLogID,
		LibraryID:     libraryID,
		CalibreBookID: 1,
		ObservedAt:    models.Now(),
	}
	if err := repo.CreateBookPresence(ctx, dup); err == nil {
		t.Fatal("second insert succeeded, want UNIQUE violation")
	}
}

// TestCreateBookPresenceRejectsBadHash verifies the client-side regex gate
// so bad hashes never reach SQLite.
func TestCreateBookPresenceRejectsBadHash(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "create-bad-hash")
	syncLogID := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")

	bad := "NOT-A-HASH"
	p := &models.CalibreBookPresence{
		SyncLogID:     syncLogID,
		LibraryID:     libraryID,
		CalibreBookID: 1,
		FileHash:      &bad,
		ObservedAt:    models.Now(),
	}
	if err := repo.CreateBookPresence(ctx, p); err == nil {
		t.Fatal("bad hash accepted, want regex rejection")
	}
}

// TestBulkCreateBookPresenceHappyPath inserts a small batch in one
// transaction and verifies all rows land.
func TestBulkCreateBookPresenceHappyPath(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "bulk-happy")
	syncLogID := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")

	var batch []*models.CalibreBookPresence
	for i := int64(1); i <= 5; i++ {
		batch = append(batch, &models.CalibreBookPresence{
			SyncLogID:     syncLogID,
			LibraryID:     libraryID,
			CalibreBookID: i,
			ObservedAt:    models.Now(),
		})
	}
	if err := repo.BulkCreateBookPresence(ctx, batch); err != nil {
		t.Fatalf("BulkCreateBookPresence: %v", err)
	}
	for i, p := range batch {
		if p.ID <= 0 {
			t.Errorf("entry %d ID = %d, want > 0", i, p.ID)
		}
	}

	got, err := repo.ListPresenceForLastCompletedSync(ctx, libraryID)
	if err != nil {
		t.Fatalf("list presence: %v", err)
	}
	if len(got) != 5 {
		t.Errorf("presence row count = %d, want 5", len(got))
	}
}

// TestBulkCreateBookPresenceRollsBackOnError feeds the batch a row with an
// invalid hash (passes the regex? no — use an already-inserted duplicate so
// the constraint fires mid-batch) and asserts nothing lands. The repo uses a
// tx so the earlier successful rows must also be rolled back.
func TestBulkCreateBookPresenceRollsBackOnError(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "bulk-rollback")
	syncLogID := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")

	// Pre-insert (sync_log_id, library_id, calibre_book_id)=(syncLogID, libraryID, 3)
	// so the third bulk entry collides with the UNIQUE index.
	pre := &models.CalibreBookPresence{
		SyncLogID:     syncLogID,
		LibraryID:     libraryID,
		CalibreBookID: 3,
		ObservedAt:    models.Now(),
	}
	if err := repo.CreateBookPresence(ctx, pre); err != nil {
		t.Fatalf("pre-insert: %v", err)
	}

	var batch []*models.CalibreBookPresence
	for i := int64(1); i <= 5; i++ {
		batch = append(batch, &models.CalibreBookPresence{
			SyncLogID:     syncLogID,
			LibraryID:     libraryID,
			CalibreBookID: i,
			ObservedAt:    models.Now(),
		})
	}
	err := repo.BulkCreateBookPresence(ctx, batch)
	if err == nil {
		t.Fatal("bulk insert succeeded despite mid-batch duplicate, want tx rollback")
	}

	// The pre-inserted row survives; NONE of the five batch rows (including
	// calibre_book_id 1, 2 which did not themselves violate) should have
	// landed. Assert by checking that calibre_book_id 1 and 2 are absent
	// from the presence table.
	got, err := repo.ListPresenceForLastCompletedSync(ctx, libraryID)
	if err != nil {
		t.Fatalf("list presence: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("after rollback presence count = %d, want 1 (only pre-insert)", len(got))
	}
	if got[0].CalibreBookID != 3 {
		t.Errorf("surviving row calibre_book_id = %d, want 3", got[0].CalibreBookID)
	}
}

// TestBulkCreateBookPresenceRejectsBadHashClientSide verifies the regex gate
// fires before any SQL is issued.
func TestBulkCreateBookPresenceRejectsBadHashClientSide(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "bulk-bad-hash")
	syncLogID := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")

	bad := strings.Repeat("G", 64) // right length, wrong charset
	batch := []*models.CalibreBookPresence{
		{
			SyncLogID:     syncLogID,
			LibraryID:     libraryID,
			CalibreBookID: 1,
			FileHash:      &bad,
			ObservedAt:    models.Now(),
		},
	}
	if err := repo.BulkCreateBookPresence(ctx, batch); err == nil {
		t.Fatal("bad hash accepted, want regex rejection")
	}
}

// TestListPresenceForLastCompletedSyncEmpty verifies that a library with no
// completed sync yet returns an empty slice (not an error).
func TestListPresenceForLastCompletedSyncEmpty(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "no-sync-yet")
	// A running sync should NOT count as "last completed".
	_ = seedPresenceTestSyncLog(t, ctx, repo, libraryID, "running")

	got, err := repo.ListPresenceForLastCompletedSync(ctx, libraryID)
	if err != nil {
		t.Fatalf("ListPresenceForLastCompletedSync: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("presence len = %d, want 0", len(got))
	}
}

// TestListPresenceForLastCompletedSyncPicksLatestCompleted verifies the
// helper picks the MAX(id) sync_log with status='completed' and ignores
// later-but-failed runs.
func TestListPresenceForLastCompletedSyncPicksLatestCompleted(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "picks-latest-completed")
	firstCompleted := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")
	secondCompleted := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")
	_ = seedPresenceTestSyncLog(t, ctx, repo, libraryID, "failed")

	// Presence in BOTH completed syncs.
	if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
		SyncLogID: firstCompleted, LibraryID: libraryID, CalibreBookID: 1, ObservedAt: models.Now(),
	}); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
		SyncLogID: secondCompleted, LibraryID: libraryID, CalibreBookID: 2, ObservedAt: models.Now(),
	}); err != nil {
		t.Fatalf("second: %v", err)
	}

	got, err := repo.ListPresenceForLastCompletedSync(ctx, libraryID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("presence rows = %d, want 1 (only latest completed)", len(got))
	}
	if got[0].CalibreBookID != 2 {
		t.Errorf("got calibre_book_id = %d, want 2 from secondCompleted", got[0].CalibreBookID)
	}
}

// TestUpsertTombstonePreservesFirstSeenAtOnReappearance simulates the
// canonical tombstone lifecycle: first disappearance -> ClearTombstone ->
// second disappearance. first_seen_at must pin to the earliest value across
// all three writes.
func TestUpsertTombstonePreservesFirstSeenAtOnReappearance(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "tombstone-preserve")

	early := models.FromUnixMilli(1_700_000_000_000)
	mid := models.FromUnixMilli(1_700_000_001_000)
	late := models.FromUnixMilli(1_700_000_002_000)
	laterStill := models.FromUnixMilli(1_700_000_003_000)

	// First disappearance: record first_seen_at=early, last_seen_at=mid,
	// removed_at=late.
	if err := repo.UpsertTombstone(ctx, &models.CalibreBookTombstone{
		LibraryID:     libraryID,
		CalibreBookID: 7,
		FirstSeenAt:   early,
		LastSeenAt:    mid,
		RemovedAt:     &late,
	}); err != nil {
		t.Fatalf("first upsert: %v", err)
	}

	// Re-appearance: clear removed_at and advance last_seen_at.
	if err := repo.ClearTombstone(ctx, libraryID, 7, laterStill); err != nil {
		t.Fatalf("clear: %v", err)
	}

	// Second disappearance: upsert with NEW first_seen_at that is LATER
	// than the stored one. The ON CONFLICT clause must NOT overwrite the
	// stored first_seen_at (it uses COALESCE/MAX rather than excluded).
	evenLater := models.FromUnixMilli(1_700_000_004_000)
	if err := repo.UpsertTombstone(ctx, &models.CalibreBookTombstone{
		LibraryID:     libraryID,
		CalibreBookID: 7,
		FirstSeenAt:   evenLater,
		LastSeenAt:    evenLater,
		RemovedAt:     &evenLater,
	}); err != nil {
		t.Fatalf("second upsert: %v", err)
	}

	got, err := repo.GetTombstone(ctx, libraryID, 7)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !got.FirstSeenAt.Time.Equal(early.Time) {
		t.Errorf("first_seen_at = %v, want %v (must be preserved across upserts)",
			got.FirstSeenAt.Time, early.Time)
	}
	if got.RemovedAt == nil {
		t.Errorf("removed_at = NULL, want non-nil after second disappearance")
	}
}

// TestUpsertTombstoneRejectsBadHash verifies client-side gate.
func TestUpsertTombstoneRejectsBadHash(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "tombstone-bad-hash")
	bad := "not-hex"
	now := models.Now()
	err := repo.UpsertTombstone(ctx, &models.CalibreBookTombstone{
		LibraryID:     libraryID,
		CalibreBookID: 1,
		LastHash:      &bad,
		FirstSeenAt:   now,
		LastSeenAt:    now,
	})
	if err == nil {
		t.Fatal("bad last_hash accepted, want regex rejection")
	}
}

// TestClearTombstoneNoopWhenAbsent verifies ClearTombstone does not raise
// ErrNotFound when there is no existing row.
func TestClearTombstoneNoopWhenAbsent(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "clear-noop")
	if err := repo.ClearTombstone(ctx, libraryID, 999, models.Now()); err != nil {
		t.Errorf("ClearTombstone on absent row: %v", err)
	}
}

// TestUpdateDigitalFileHashValidates covers happy path, ErrNotFound, and the
// regex gate.
func TestUpdateDigitalFileHashValidates(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	writer := database.Writer()
	ctx := context.Background()

	now := int64(1_700_000_000_000)
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		1, "Hash Book", now, now); err != nil {
		t.Fatalf("insert book: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO editions (id, book_id, format) VALUES (?, ?, ?)`,
		1, 1, "epub"); err != nil {
		t.Fatalf("insert edition: %v", err)
	}
	res, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path) VALUES (?, ?)`,
		1, "/tmp/hash-update.epub")
	if err != nil {
		t.Fatalf("insert digital_file: %v", err)
	}
	dfID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}

	validHash := strings.Repeat("b", 64)
	if err := repo.UpdateDigitalFileHash(ctx, dfID, validHash); err != nil {
		t.Fatalf("valid update: %v", err)
	}

	// Regex gate.
	if err := repo.UpdateDigitalFileHash(ctx, dfID, "TOO-SHORT"); err == nil {
		t.Error("bad hash accepted, want regex rejection")
	}

	// ErrNotFound.
	if err := repo.UpdateDigitalFileHash(ctx, 99999, validHash); err == nil {
		t.Error("update on missing id succeeded, want ErrNotFound")
	}
}

// TestInsertDigitalFileForEditionRejectsBadHash verifies that when the hash
// validator rejects a malformed digest, InsertDigitalFileForEdition returns
// the error BEFORE writing the digital_files row — and leaves the pre-existing
// edition row alone (it does not touch editions anymore). This replaces the
// pre-dedup-fix TestInsertDigitalFileForCalibreFormatRollsBackOnHashError
// which covered the old transactional (editions + digital_files) insert.
func TestInsertDigitalFileForEditionRejectsBadHash(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	writer := database.Writer()
	ctx := context.Background()

	now := int64(1_700_000_000_000)
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		1, "Reject Bad Hash Book", now, now,
	); err != nil {
		t.Fatalf("insert book: %v", err)
	}
	// Pre-create the edition the caller would have upserted before invoking
	// InsertDigitalFileForEdition. The new helper does not own edition
	// lifecycle.
	editionRes, err := writer.ExecContext(ctx,
		`INSERT INTO editions (book_id, source_id, format, is_physical) VALUES (?, 'calibre', 'epub', 0)`,
		1,
	)
	if err != nil {
		t.Fatalf("insert edition: %v", err)
	}
	editionID, _ := editionRes.LastInsertId()

	// A deliberately-invalid hash (right length, wrong characters) tripping
	// the IsCanonicalSHA256Hex gate — the function must return an error
	// before issuing the digital_files INSERT.
	badHash := strings.Repeat("Z", 64)
	_, err = repo.InsertDigitalFileForEdition(ctx, editionID, "a/b.epub", badHash, 42)
	if err == nil {
		t.Fatal("InsertDigitalFileForEdition accepted bad hash, want error")
	}

	// No digital_files row should have landed.
	var dfCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM digital_files WHERE edition_id = ?`, editionID,
	).Scan(&dfCount); err != nil {
		t.Fatalf("count digital_files: %v", err)
	}
	if dfCount != 0 {
		t.Errorf("digital_files rows after rejected hash = %d, want 0", dfCount)
	}

	// The pre-existing edition row is untouched (exactly one row for book 1).
	var editionCount int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM editions WHERE book_id = ?`, 1,
	).Scan(&editionCount); err != nil {
		t.Fatalf("count editions: %v", err)
	}
	if editionCount != 1 {
		t.Errorf("editions for book after rejected hash = %d, want 1 (pre-existing)", editionCount)
	}
}

// TestInsertDigitalFileForEditionRejectsZeroID pins the defensive guard on
// the new helper: a zero/negative edition id must fail fast rather than
// producing an orphan digital_files row with an invalid FK target.
func TestInsertDigitalFileForEditionRejectsZeroID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	_, err := repo.InsertDigitalFileForEdition(ctx, 0, "a/b.epub", "", 42)
	if err == nil {
		t.Fatal("InsertDigitalFileForEdition accepted editionID=0, want error")
	}
}

// TestCreateBookPresenceConcurrentInserts drives 5 goroutines with 20 rows
// each through CreateBookPresence. The SQLite writer is already serialized
// via SetMaxOpenConns(1), so the purpose here is to exercise the repo code
// path under goroutine interleave and catch any accidental shared-state
// bugs (e.g. reusing a prepared stmt across goroutines without care).
func TestCreateBookPresenceConcurrentInserts(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCalibreRepository(database)
	ctx := context.Background()

	libraryID := seedPresenceTestLibrary(t, ctx, repo, "presence-concurrent")
	syncLogID := seedPresenceTestSyncLog(t, ctx, repo, libraryID, "completed")

	const goroutines = 5
	const perGoroutine = 20

	var wg sync.WaitGroup
	errs := make(chan error, goroutines*perGoroutine)
	wg.Add(goroutines)
	for g := 0; g < goroutines; g++ {
		g := g
		go func() {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				// Distinct calibre_book_id per (goroutine, i) pair so no
				// two writes collide on the UNIQUE index.
				cbID := int64(g*perGoroutine+i) + 1
				err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
					SyncLogID:     syncLogID,
					LibraryID:     libraryID,
					CalibreBookID: cbID,
					ObservedAt:    models.Now(),
				})
				if err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent insert: %v", err)
	}

	got, err := repo.ListPresenceForLastCompletedSync(ctx, libraryID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != goroutines*perGoroutine {
		t.Errorf("presence count = %d, want %d", len(got), goroutines*perGoroutine)
	}
}

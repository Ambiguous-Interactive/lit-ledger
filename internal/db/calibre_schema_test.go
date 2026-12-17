package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
)

const (
	validSHA256  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	validSHA256B = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	validSHA256C = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// seedCalibreParents inserts a library and a sync-log row and returns their
// primary keys. Tests that need a presence row or schedule attached to a
// valid parent call this helper rather than re-inserting their own.
func seedCalibreParents(t *testing.T, ctx context.Context, writer *sql.DB) (libraryID, syncLogID int64) {
	t.Helper()

	now := int64(1_700_000_000_000)
	res, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_libraries (name, library_path, created_at, updated_at)
		 VALUES (?, ?, ?, ?)`,
		"Schema Test", "/tmp/calibre-schema-test", now, now)
	if err != nil {
		t.Fatalf("insert library: %v", err)
	}
	libraryID, err = res.LastInsertId()
	if err != nil {
		t.Fatalf("library LastInsertId: %v", err)
	}

	res, err = writer.ExecContext(ctx,
		`INSERT INTO calibre_sync_log (library_id, status, started_at)
		 VALUES (?, ?, ?)`,
		libraryID, "completed", now)
	if err != nil {
		t.Fatalf("insert sync_log: %v", err)
	}
	syncLogID, err = res.LastInsertId()
	if err != nil {
		t.Fatalf("sync_log LastInsertId: %v", err)
	}
	return libraryID, syncLogID
}

// seedLibrary inserts a single library row with a unique name/path per call.
func seedLibrary(t *testing.T, ctx context.Context, writer *sql.DB, name string) int64 {
	t.Helper()
	now := int64(1_700_000_000_000)
	res, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_libraries (name, library_path, created_at, updated_at)
		 VALUES (?, ?, ?, ?)`,
		name, "/tmp/"+name, now, now)
	if err != nil {
		t.Fatalf("insert library %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("library %s LastInsertId: %v", name, err)
	}
	return id
}

// seedSyncLog inserts a sync-log row for the given library.
func seedSyncLog(t *testing.T, ctx context.Context, writer *sql.DB, libraryID int64) int64 {
	t.Helper()
	now := int64(1_700_000_000_000)
	res, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_sync_log (library_id, status, started_at)
		 VALUES (?, ?, ?)`,
		libraryID, "completed", now)
	if err != nil {
		t.Fatalf("insert sync_log: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("sync_log LastInsertId: %v", err)
	}
	return id
}

// TestFileHashIndexAcceptsValidHash verifies a 64-character lowercase hex
// file_hash passes the BEFORE INSERT trigger added by migration 013.
func TestFileHashIndexAcceptsValidHash(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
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

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path, file_hash) VALUES (?, ?, ?)`,
		1, "/tmp/a.epub", validSHA256); err != nil {
		t.Errorf("insert valid hash: %v", err)
	}
}

// TestFileHashIndexRejectsInvalidHash verifies the trigger rejects malformed
// file_hash values and that the partial UNIQUE index rejects duplicates.
func TestFileHashIndexRejectsInvalidHash(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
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

	tests := []struct {
		name string
		hash string
	}{
		{name: "too short", hash: "abc123"},
		{name: "too long", hash: strings.Repeat("a", 65)},
		{name: "non-hex chars", hash: strings.Repeat("g", 64)},
		{name: "uppercase hex", hash: strings.Repeat("A", 64)},
		{name: "mixed garbage", hash: "0123456789ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef"},
	}

	// R2-7: subtests run sequentially on purpose. They share the single
	// parent DB handle from TestFileHashIndexRejectsInvalidHash (SQLite
	// writer is serialized via SetMaxOpenConns(1) anyway) and distinguish
	// themselves only by tc.name in the file_path, so the test body does
	// not call t.Parallel() inside the loop.
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			_, err := writer.ExecContext(ctx,
				`INSERT INTO digital_files (edition_id, file_path, file_hash) VALUES (?, ?, ?)`,
				1, "/tmp/"+tc.name+".epub", tc.hash)
			if err == nil {
				t.Fatalf("insert with hash %q succeeded, want trigger ABORT", tc.hash)
			}
			if !strings.Contains(err.Error(), "file_hash must be 64") {
				t.Errorf("error %q does not mention canonical format", err.Error())
			}
		})
	}

	// Insert a valid hash then verify the UNIQUE partial index rejects a dup.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path, file_hash) VALUES (?, ?, ?)`,
		1, "/tmp/first.epub", validSHA256); err != nil {
		t.Fatalf("insert first valid hash: %v", err)
	}
	_, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path, file_hash) VALUES (?, ?, ?)`,
		1, "/tmp/second.epub", validSHA256)
	if err == nil {
		t.Error("duplicate file_hash insert succeeded, want UNIQUE constraint violation")
	}

	// Confirm NULL hashes remain allowed (partial index WHERE file_hash IS NOT NULL).
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path) VALUES (?, ?)`,
		1, "/tmp/null-a.epub"); err != nil {
		t.Errorf("null hash insert 1: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (edition_id, file_path) VALUES (?, ?)`,
		1, "/tmp/null-b.epub"); err != nil {
		t.Errorf("null hash insert 2: %v", err)
	}
}

// TestFileHashTriggerOnUpdate exercises the BEFORE UPDATE trigger: valid
// hashes are accepted, invalid hashes are rejected, and an unchanged hash
// bypasses re-validation entirely.
func TestFileHashTriggerOnUpdate(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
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
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO digital_files (id, edition_id, file_path, file_hash) VALUES (?, ?, ?, ?)`,
		1, 1, "/tmp/a.epub", validSHA256); err != nil {
		t.Fatalf("insert initial: %v", err)
	}

	// Valid update: replace with another canonical hash.
	if _, err := writer.ExecContext(ctx,
		`UPDATE digital_files SET file_hash = ? WHERE id = ?`,
		validSHA256B, 1); err != nil {
		t.Errorf("update to valid hash failed: %v", err)
	}

	// Invalid update: malformed hash rejected.
	_, err := writer.ExecContext(ctx,
		`UPDATE digital_files SET file_hash = ? WHERE id = ?`,
		"not-a-hash", 1)
	if err == nil {
		t.Fatal("update to invalid hash succeeded, want ABORT")
	}
	if !strings.Contains(err.Error(), "file_hash must be 64") {
		t.Errorf("error %q does not mention canonical format", err.Error())
	}

	// Unchanged hash: the trigger's NEW.file_hash IS NOT OLD.file_hash guard
	// means this update is a no-op with respect to validation, so even an
	// otherwise-redundant rewrite of the same value passes.
	if _, err := writer.ExecContext(ctx,
		`UPDATE digital_files SET file_hash = ? WHERE id = ?`,
		validSHA256B, 1); err != nil {
		t.Errorf("update to same hash failed: %v", err)
	}

	// Clearing to NULL is allowed.
	if _, err := writer.ExecContext(ctx,
		`UPDATE digital_files SET file_hash = NULL WHERE id = ?`, 1); err != nil {
		t.Errorf("update to NULL failed: %v", err)
	}
}

// FuzzFileHashTrigger feeds arbitrary byte strings through the INSERT trigger
// and asserts accept/reject matches the canonical rule: exactly 64 bytes, all
// in [0-9a-f] (lowercase).
func FuzzFileHashTrigger(f *testing.F) {
	seeds := []string{
		"",
		"abc",
		validSHA256,
		strings.Repeat("a", 64),
		strings.Repeat("A", 64),
		strings.Repeat("g", 64),
		strings.Repeat("0", 63),
		strings.Repeat("0", 65),
		"0123456789ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		// Canonical oracle: accept exactly when len == 64 and every byte is
		// in [0-9a-f] (lowercase hex).
		wantAccept := len(raw) == 64
		if wantAccept {
			for i := 0; i < len(raw); i++ {
				c := raw[i]
				if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
					wantAccept = false
					break
				}
			}
		}

		database := newTestDBWithMigrations(t)
		writer := database.Writer()
		ctx := context.Background()
		now := int64(1_700_000_000_000)
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			1, "Fuzz Book", now, now); err != nil {
			t.Fatalf("insert book: %v", err)
		}
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO editions (id, book_id, format) VALUES (?, ?, ?)`,
			1, 1, "epub"); err != nil {
			t.Fatalf("insert edition: %v", err)
		}

		_, err := writer.ExecContext(ctx,
			`INSERT INTO digital_files (edition_id, file_path, file_hash) VALUES (?, ?, ?)`,
			1, fmt.Sprintf("/tmp/fuzz-%d.epub", len(raw)), raw)
		if wantAccept && err != nil {
			t.Fatalf("input %q was rejected but oracle says accept: %v", raw, err)
		}
		if !wantAccept && err == nil {
			t.Fatalf("input %q was accepted but oracle says reject", raw)
		}
	})
}

// TestCalibreBookPresenceAcceptsValidRow verifies a presence row with a valid
// hash and a matching library/sync_log/book parent set is accepted.
func TestCalibreBookPresenceAcceptsValidRow(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	now := int64(1_700_000_000_000)
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		1, "Presence Book", now, now); err != nil {
		t.Fatalf("insert book: %v", err)
	}
	libraryID, syncLogID := seedCalibreParents(t, ctx, writer)

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_presence
		   (sync_log_id, library_id, calibre_book_id, book_id, file_hash, observed_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		syncLogID, libraryID, 42, 1, validSHA256, now); err != nil {
		t.Errorf("insert presence row: %v", err)
	}
}

// TestCalibreBookPresenceRejectsBadHash verifies the file_hash CHECK on the
// presence table rejects a malformed hash identically to digital_files.
func TestCalibreBookPresenceRejectsBadHash(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, syncLogID := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)
	_, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_presence
		   (sync_log_id, library_id, calibre_book_id, file_hash, observed_at)
		 VALUES (?, ?, ?, ?, ?)`,
		syncLogID, libraryID, 1, "BADHASH", now)
	if err == nil {
		t.Fatal("bad hash accepted, want CHECK violation")
	}
}

// TestCalibreBookPresenceAppendOnly verifies the no-UPDATE trigger blocks
// in-place mutation of an append-only presence row.
func TestCalibreBookPresenceAppendOnly(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, syncLogID := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)
	res, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_presence
		   (sync_log_id, library_id, calibre_book_id, observed_at)
		 VALUES (?, ?, ?, ?)`,
		syncLogID, libraryID, 1, now)
	if err != nil {
		t.Fatalf("insert presence: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}

	if _, err := writer.ExecContext(ctx,
		`UPDATE calibre_book_presence SET observed_at = ? WHERE id = ?`,
		now+1, id); err == nil {
		t.Fatal("UPDATE on presence succeeded, want ABORT from no-update trigger")
	}
}

// TestPresenceIndexUsedByLookup runs EXPLAIN QUERY PLAN for the scheduler's
// hot-path presence lookup and asserts the composite index is picked.
func TestPresenceIndexUsedByLookup(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)

	rows, err := writer.QueryContext(ctx,
		`EXPLAIN QUERY PLAN
		 SELECT id FROM calibre_book_presence
		  WHERE library_id = ? AND calibre_book_id = ?`,
		libraryID, 1)
	if err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	defer rows.Close()

	var plan strings.Builder
	for rows.Next() {
		var selectID, order, from int
		var detail string
		if err := rows.Scan(&selectID, &order, &from, &detail); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		plan.WriteString(detail)
		plan.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	got := plan.String()
	if !strings.Contains(got, "idx_calibre_book_presence_library_calibre_id") {
		t.Errorf("plan does not use the composite index:\n%s", got)
	}
}

// TestTwoLibrariesCanHoldSameCalibreBookID verifies that presence and
// tombstone rows are not globally unique on calibre_book_id; two libraries
// can each hold book 42.
func TestTwoLibrariesCanHoldSameCalibreBookID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libA := seedLibrary(t, ctx, writer, "libA-42")
	libB := seedLibrary(t, ctx, writer, "libB-42")
	syncA := seedSyncLog(t, ctx, writer, libA)
	syncB := seedSyncLog(t, ctx, writer, libB)
	now := int64(1_700_000_000_000)

	for _, row := range []struct {
		lib  int64
		sync int64
	}{{libA, syncA}, {libB, syncB}} {
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO calibre_book_presence
			   (sync_log_id, library_id, calibre_book_id, observed_at)
			 VALUES (?, ?, ?, ?)`,
			row.sync, row.lib, 42, now); err != nil {
			t.Fatalf("presence lib %d: %v", row.lib, err)
		}
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO calibre_book_tombstones
			   (library_id, calibre_book_id, first_seen_at, last_seen_at, removed_at)
			 VALUES (?, ?, ?, ?, ?)`,
			row.lib, 42, now, now, now); err != nil {
			t.Fatalf("tombstone lib %d: %v", row.lib, err)
		}
	}
}

// TestTombstoneReappearanceUpsert verifies that ON CONFLICT DO UPDATE on the
// (library_id, calibre_book_id) unique key updates the timestamps and last
// hash while first_seen_at is preserved and removed_at clears to NULL on
// re-appearance.
func TestTombstoneReappearanceUpsert(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_tombstones
		   (library_id, calibre_book_id, last_hash, first_seen_at, last_seen_at, removed_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		libraryID, 7, validSHA256, 100, 200, 300); err != nil {
		t.Fatalf("initial tombstone: %v", err)
	}

	// Simulate re-appearance: upsert with later last_seen_at and NULL
	// removed_at. first_seen_at stays pinned to the earliest observation.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_tombstones
		   (library_id, calibre_book_id, last_hash, first_seen_at, last_seen_at, removed_at)
		 VALUES (?, ?, ?, ?, ?, NULL)
		 ON CONFLICT(library_id, calibre_book_id) DO UPDATE SET
		     last_hash    = excluded.last_hash,
		     last_seen_at = excluded.last_seen_at,
		     removed_at   = NULL`,
		libraryID, 7, validSHA256B, 500, 600); err != nil {
		t.Fatalf("upsert tombstone: %v", err)
	}

	var firstSeen, lastSeen int64
	var removed sql.NullInt64
	var lastHash string
	if err := writer.QueryRowContext(ctx,
		`SELECT first_seen_at, last_seen_at, removed_at, last_hash
		   FROM calibre_book_tombstones WHERE library_id = ? AND calibre_book_id = ?`,
		libraryID, 7).Scan(&firstSeen, &lastSeen, &removed, &lastHash); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if firstSeen != 100 {
		t.Errorf("first_seen_at = %d, want 100 (monotonic)", firstSeen)
	}
	if lastSeen != 600 {
		t.Errorf("last_seen_at = %d, want 600", lastSeen)
	}
	if removed.Valid {
		t.Errorf("removed_at = %d, want NULL on re-appearance", removed.Int64)
	}
	if lastHash != validSHA256B {
		t.Errorf("last_hash = %q, want %q", lastHash, validSHA256B)
	}
}

// TestTombstoneFirstSeenMonotonicTrigger verifies the BEFORE UPDATE trigger
// blocks any attempt to move first_seen_at forward in time.
func TestTombstoneFirstSeenMonotonicTrigger(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_tombstones
		   (library_id, calibre_book_id, first_seen_at, last_seen_at, removed_at)
		 VALUES (?, ?, ?, ?, ?)`,
		libraryID, 99, 100, 200, 300); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`UPDATE calibre_book_tombstones
		    SET first_seen_at = ?
		  WHERE library_id = ? AND calibre_book_id = ?`,
		150, libraryID, 99); err == nil {
		t.Fatal("moving first_seen_at forward succeeded, want ABORT")
	}
}

// TestCalibreBookPresenceBookDeleteSetsNull verifies ON DELETE SET NULL
// semantics on presence.book_id and tombstone.book_id when a book row is
// removed.
func TestCalibreBookPresenceBookDeleteSetsNull(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	now := int64(1_700_000_000_000)
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		1, "Doomed", now, now); err != nil {
		t.Fatalf("insert book: %v", err)
	}
	libraryID, syncLogID := seedCalibreParents(t, ctx, writer)

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_presence
		   (sync_log_id, library_id, calibre_book_id, book_id, observed_at)
		 VALUES (?, ?, ?, ?, ?)`,
		syncLogID, libraryID, 1, 1, now); err != nil {
		t.Fatalf("insert presence: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_tombstones
		   (library_id, calibre_book_id, book_id, first_seen_at, last_seen_at, removed_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		libraryID, 1, 1, now, now, now); err != nil {
		t.Fatalf("insert tombstone: %v", err)
	}

	if _, err := writer.ExecContext(ctx,
		`DELETE FROM books WHERE id = ?`, 1); err != nil {
		t.Fatalf("delete book: %v", err)
	}

	var presenceBook, tombstoneBook sql.NullInt64
	if err := writer.QueryRowContext(ctx,
		`SELECT book_id FROM calibre_book_presence WHERE library_id = ? AND calibre_book_id = ?`,
		libraryID, 1).Scan(&presenceBook); err != nil {
		t.Fatalf("scan presence: %v", err)
	}
	if presenceBook.Valid {
		t.Errorf("presence.book_id = %d, want NULL after book delete", presenceBook.Int64)
	}
	if err := writer.QueryRowContext(ctx,
		`SELECT book_id FROM calibre_book_tombstones WHERE library_id = ? AND calibre_book_id = ?`,
		libraryID, 1).Scan(&tombstoneBook); err != nil {
		t.Fatalf("scan tombstone: %v", err)
	}
	if tombstoneBook.Valid {
		t.Errorf("tombstone.book_id = %d, want NULL after book delete", tombstoneBook.Int64)
	}
}

// TestCalibreBookTombstoneCheckConstraints verifies the invariants
// last_seen_at >= first_seen_at and (removed_at IS NULL OR removed_at >=
// last_seen_at). removed_at NULL is now the schema default to allow
// re-appearance upserts.
func TestCalibreBookTombstoneCheckConstraints(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)

	tests := []struct {
		name        string
		firstSeenAt int64
		lastSeenAt  int64
		removedAt   sql.NullInt64
		wantErr     bool
	}{
		{name: "valid ordered", firstSeenAt: 100, lastSeenAt: 200, removedAt: sql.NullInt64{Int64: 300, Valid: true}, wantErr: false},
		{name: "valid null removed", firstSeenAt: 100, lastSeenAt: 200, removedAt: sql.NullInt64{}, wantErr: false},
		{name: "removed before last_seen", firstSeenAt: 100, lastSeenAt: 200, removedAt: sql.NullInt64{Int64: 150, Valid: true}, wantErr: true},
		{name: "last_seen before first_seen", firstSeenAt: 200, lastSeenAt: 100, removedAt: sql.NullInt64{Int64: 300, Valid: true}, wantErr: true},
		{name: "zero first_seen", firstSeenAt: 0, lastSeenAt: 100, removedAt: sql.NullInt64{}, wantErr: true},
		{name: "negative removed_at", firstSeenAt: 100, lastSeenAt: 200, removedAt: sql.NullInt64{Int64: -1, Valid: true}, wantErr: true},
	}

	// R2-7: subtests run sequentially on purpose. Each case writes to a
	// distinct calibre_book_id (1000+i) under the same shared library, so
	// keys are disjoint and writes do not contend, but the underlying
	// SQLite writer is serialized via SetMaxOpenConns(1) regardless -- a
	// t.Parallel() call would not actually parallelize the DB work and
	// would only add scheduler noise.
	for i, tc := range tests {
		tc := tc
		i := i
		t.Run(tc.name, func(t *testing.T) {
			_, err := writer.ExecContext(ctx,
				`INSERT INTO calibre_book_tombstones
				   (library_id, calibre_book_id, first_seen_at, last_seen_at, removed_at)
				 VALUES (?, ?, ?, ?, ?)`,
				libraryID, int64(1000+i), tc.firstSeenAt, tc.lastSeenAt, tc.removedAt)
			if tc.wantErr && err == nil {
				t.Fatalf("insert succeeded; want CHECK violation")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("insert failed: %v", err)
			}
		})
	}
}

// TestCalibreScheduleCheckConstraints verifies that a schedule must declare
// exactly one of cron / interval_seconds, that interval_seconds < 60 is
// rejected, and that the kind CHECK accepts only 'sync' or 'backup'.
// Each case uses a fresh database so independent CHECK violations cannot
// mask each other via UNIQUE residue.
func TestCalibreScheduleCheckConstraints(t *testing.T) {
	t.Parallel()

	type row struct {
		kind     string
		cron     sql.NullString
		interval sql.NullInt64
	}

	tests := []struct {
		name    string
		row     row
		wantErr bool
	}{
		{
			name:    "interval only valid",
			row:     row{kind: "sync", interval: sql.NullInt64{Int64: 60, Valid: true}},
			wantErr: false,
		},
		{
			name:    "cron only valid",
			row:     row{kind: "backup", cron: sql.NullString{String: "*/5 * * * *", Valid: true}},
			wantErr: false,
		},
		{
			name:    "both null rejected",
			row:     row{kind: "sync"},
			wantErr: true,
		},
		{
			name:    "both set rejected",
			row:     row{kind: "sync", cron: sql.NullString{String: "* * * * *", Valid: true}, interval: sql.NullInt64{Int64: 60, Valid: true}},
			wantErr: true,
		},
		{
			name:    "empty cron rejected",
			row:     row{kind: "sync", cron: sql.NullString{String: "", Valid: true}},
			wantErr: true,
		},
		{
			name:    "interval below minimum rejected",
			row:     row{kind: "sync", interval: sql.NullInt64{Int64: 30, Valid: true}},
			wantErr: true,
		},
		{
			name:    "interval exactly minimum accepted",
			row:     row{kind: "backup", interval: sql.NullInt64{Int64: 60, Valid: true}},
			wantErr: false,
		},
		{
			name:    "unknown kind rejected",
			row:     row{kind: "analyze", interval: sql.NullInt64{Int64: 60, Valid: true}},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			database := newTestDBWithMigrations(t)
			writer := database.Writer()
			ctx := context.Background()

			libraryID, _ := seedCalibreParents(t, ctx, writer)
			now := int64(1_700_000_000_000)

			_, err := writer.ExecContext(ctx,
				`INSERT INTO calibre_schedules
				   (library_id, kind, cron, interval_seconds, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				libraryID, tc.row.kind, tc.row.cron, tc.row.interval, now, now)
			if tc.wantErr && err == nil {
				t.Fatalf("insert %+v succeeded; want CHECK violation", tc.row)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("insert %+v failed: %v", tc.row, err)
			}
		})
	}
}

// TestCalibreScheduleStatusCheck verifies last_status accepts the four known
// states and rejects anything else.
func TestCalibreScheduleStatusCheck(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)
	res, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_schedules
		   (library_id, kind, interval_seconds, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		libraryID, "sync", 60, now, now)
	if err != nil {
		t.Fatalf("seed schedule: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}

	for _, status := range []string{"success", "failure", "skipped", "running"} {
		if _, err := writer.ExecContext(ctx,
			`UPDATE calibre_schedules SET last_status = ? WHERE id = ?`,
			status, id); err != nil {
			t.Errorf("status %q rejected: %v", status, err)
		}
	}
	if _, err := writer.ExecContext(ctx,
		`UPDATE calibre_schedules SET last_status = ? WHERE id = ?`,
		"banana", id); err == nil {
		t.Error("bogus status accepted, want CHECK violation")
	}
}

// TestCalibreScheduleEnabledCheck verifies enabled is constrained to 0 or 1.
func TestCalibreScheduleEnabledCheck(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)

	_, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_schedules
		   (library_id, kind, interval_seconds, enabled, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		libraryID, "sync", 60, 2, now, now)
	if err == nil {
		t.Error("enabled = 2 accepted, want CHECK violation")
	}
}

// TestCalibreScheduleNextRunMonotonic verifies next_run_at cannot move
// backward across an UPDATE (but can be cleared to NULL).
func TestCalibreScheduleNextRunMonotonic(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)

	res, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_schedules
		   (library_id, kind, interval_seconds, next_run_at, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		libraryID, "sync", 60, now+10_000, now, now)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}

	// Forward is fine.
	if _, err := writer.ExecContext(ctx,
		`UPDATE calibre_schedules SET next_run_at = ? WHERE id = ?`,
		now+20_000, id); err != nil {
		t.Errorf("forward update rejected: %v", err)
	}
	// Backward is blocked.
	if _, err := writer.ExecContext(ctx,
		`UPDATE calibre_schedules SET next_run_at = ? WHERE id = ?`,
		now+1_000, id); err == nil {
		t.Error("backward next_run_at update succeeded, want ABORT")
	}
	// Clearing to NULL is allowed.
	if _, err := writer.ExecContext(ctx,
		`UPDATE calibre_schedules SET next_run_at = NULL WHERE id = ?`,
		id); err != nil {
		t.Errorf("clearing next_run_at rejected: %v", err)
	}
}

// TestCalibreScheduleUniqueLibraryKind verifies the UNIQUE(library_id, kind)
// constraint enforces one schedule per (library, kind) pair.
func TestCalibreScheduleUniqueLibraryKind(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_schedules
		   (library_id, kind, interval_seconds, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		libraryID, "sync", 60, now, now); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	_, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_schedules
		   (library_id, kind, interval_seconds, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		libraryID, "sync", 120, now, now)
	if err == nil {
		t.Error("duplicate (library_id, kind) insert succeeded, want UNIQUE violation")
	}
}

// TestCalibreCascadeOnLibraryDelete verifies ON DELETE CASCADE removes
// dependent calibre_schedules and calibre_book_presence rows when the parent
// library is deleted.
func TestCalibreCascadeOnLibraryDelete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, syncLogID := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)

	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_schedules
		   (library_id, kind, interval_seconds, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?)`,
		libraryID, "sync", 60, now, now); err != nil {
		t.Fatalf("insert schedule: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_presence
		   (sync_log_id, library_id, calibre_book_id, observed_at)
		 VALUES (?, ?, ?, ?)`,
		syncLogID, libraryID, 1, now); err != nil {
		t.Fatalf("insert presence: %v", err)
	}
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_tombstones
		   (library_id, calibre_book_id, first_seen_at, last_seen_at, removed_at)
		 VALUES (?, ?, ?, ?, ?)`,
		libraryID, 2, now, now, now); err != nil {
		t.Fatalf("insert tombstone: %v", err)
	}

	if _, err := writer.ExecContext(ctx,
		`DELETE FROM calibre_libraries WHERE id = ?`, libraryID); err != nil {
		t.Fatalf("delete library: %v", err)
	}

	tables := []string{
		"calibre_schedules",
		"calibre_book_presence",
		"calibre_book_tombstones",
	}
	for _, tbl := range tables {
		var count int
		if err := writer.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM "+tbl+" WHERE library_id = ?", libraryID).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
		if count != 0 {
			t.Errorf("after library delete, %s has %d rows for library %d, want 0",
				tbl, count, libraryID)
		}
	}
}

// TestCalibreBookOverlap exercises the rebased view. The view reads
// calibre_book_presence and, for each (library_id, calibre_book_id), uses
// only the latest sync's observation. It should surface books present in >=
// 2 libraries on their latest syncs and hide books that have rotated out.
func TestCalibreBookOverlap(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	now := int64(1_700_000_000_000)

	// Three books: Shared (in A and B), LoneA (only in A), Evicted (present
	// in B's old sync but absent from B's latest, so should not overlap).
	books := []struct {
		id    int64
		title string
	}{
		{id: 1, title: "Shared"},
		{id: 2, title: "LoneA"},
		{id: 3, title: "Evicted"},
	}
	for _, b := range books {
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			b.id, b.title, now, now); err != nil {
			t.Fatalf("insert book %d: %v", b.id, err)
		}
	}

	libA := seedLibrary(t, ctx, writer, "overlap-A")
	libB := seedLibrary(t, ctx, writer, "overlap-B")

	// A has a single sync with Shared + LoneA + Evicted.
	aSync := seedSyncLog(t, ctx, writer, libA)
	// B has two syncs. Old sync: Evicted + Shared. Latest: only Shared.
	bSyncOld := seedSyncLog(t, ctx, writer, libB)
	bSyncNew := seedSyncLog(t, ctx, writer, libB)

	type pres struct {
		sync    int64
		lib     int64
		calibre int64
		book    int64
	}
	rows := []pres{
		{aSync, libA, 10, 1},
		{aSync, libA, 20, 2},
		{aSync, libA, 30, 3},
		{bSyncOld, libB, 11, 1},
		{bSyncOld, libB, 31, 3},
		{bSyncNew, libB, 11, 1},
	}
	for _, r := range rows {
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO calibre_book_presence
			   (sync_log_id, library_id, calibre_book_id, book_id, observed_at)
			 VALUES (?, ?, ?, ?, ?)`,
			r.sync, r.lib, r.calibre, r.book, now); err != nil {
			t.Fatalf("insert presence %+v: %v", r, err)
		}
	}

	got, err := queryOverlap(ctx, writer)
	if err != nil {
		t.Fatalf("query overlap: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("overlap row count = %d, want 1 (Shared); rows = %+v", len(got), got)
	}
	if got[0].bookID != 1 {
		t.Errorf("overlap book_id = %d, want 1 (Shared)", got[0].bookID)
	}
	if got[0].libraryCount != 2 {
		t.Errorf("overlap library_count = %d, want 2", got[0].libraryCount)
	}
	if !strings.HasPrefix(got[0].libraryIDs, "[") || !strings.HasSuffix(got[0].libraryIDs, "]") {
		t.Errorf("library_ids is not JSON array: %q", got[0].libraryIDs)
	}
}

type overlapRow struct {
	bookID       int64
	libraryIDs   string
	libraryCount int
}

func queryOverlap(ctx context.Context, writer *sql.DB) ([]overlapRow, error) {
	rows, err := writer.QueryContext(ctx,
		`SELECT book_id, library_ids, library_count FROM calibre_book_overlap ORDER BY book_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []overlapRow
	for rows.Next() {
		var r overlapRow
		if err := rows.Scan(&r.bookID, &r.libraryIDs, &r.libraryCount); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// seedSyncLogWithStatus inserts a sync_log row with an explicit status so
// tests can exercise the view's "completed only" filter without dragging
// in the full sync service. completed_at is set only for terminal states
// so the row shape mirrors production writes.
func seedSyncLogWithStatus(t *testing.T, ctx context.Context, writer *sql.DB, libraryID int64, status string) int64 {
	t.Helper()
	now := int64(1_700_000_000_000)
	res, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_sync_log (library_id, status, started_at, completed_at)
		 VALUES (?, ?, ?, ?)`,
		libraryID, status, now,
		func() sql.NullInt64 {
			if status == "completed" || status == "failed" {
				return sql.NullInt64{Int64: now, Valid: true}
			}
			return sql.NullInt64{}
		}())
	if err != nil {
		t.Fatalf("insert sync_log status=%q: %v", status, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("sync_log LastInsertId: %v", err)
	}
	return id
}

// TestCalibreBookOverlapIgnoresUncompletedSync verifies the view's R2-1
// invariant: a failed (or otherwise non-completed) sync with a higher id
// than the last completed sync must NOT become the authoritative "latest"
// snapshot for overlap purposes. If it did, a crashed run that observed
// zero rows for library B could silently evict a book from the overlap
// view.
func TestCalibreBookOverlapIgnoresUncompletedSync(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	now := int64(1_700_000_000_000)
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO books (id, title, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		1, "Shared X", now, now); err != nil {
		t.Fatalf("insert book: %v", err)
	}
	libA := seedLibrary(t, ctx, writer, "overlap-status-A")
	libB := seedLibrary(t, ctx, writer, "overlap-status-B")

	// Good completed sync on each library observes book X under some
	// calibre_book_id -- both libraries map to the same books.id = 1.
	aOK := seedSyncLogWithStatus(t, ctx, writer, libA, "completed")
	bOK := seedSyncLogWithStatus(t, ctx, writer, libB, "completed")
	for _, r := range []struct {
		sync, lib, calibre int64
	}{
		{aOK, libA, 10},
		{bOK, libB, 20},
	} {
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO calibre_book_presence
			   (sync_log_id, library_id, calibre_book_id, book_id, observed_at)
			 VALUES (?, ?, ?, ?, ?)`,
			r.sync, r.lib, r.calibre, 1, now); err != nil {
			t.Fatalf("seed presence: %v", err)
		}
	}

	// A later FAILED sync on library B that observed NOTHING (i.e. no
	// presence rows). If the view used plain MAX(sync_log_id) it would pick
	// bFail for library B and drop X from overlap because there are no
	// presence rows under bFail. The completed-only filter must ignore
	// bFail entirely and keep bOK as library B's latest snapshot.
	_ = seedSyncLogWithStatus(t, ctx, writer, libB, "failed")

	got, err := queryOverlap(ctx, writer)
	if err != nil {
		t.Fatalf("query overlap: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("overlap row count = %d, want 1; rows = %+v", len(got), got)
	}
	if got[0].bookID != 1 {
		t.Errorf("overlap book_id = %d, want 1", got[0].bookID)
	}
	if got[0].libraryCount != 2 {
		t.Errorf("overlap library_count = %d, want 2 (failed sync must not shadow completed)", got[0].libraryCount)
	}
}

// TestCalibreBookIDPositiveCheck verifies the CHECK (calibre_book_id > 0)
// added by R2-3 on both presence and tombstone tables. Calibre book IDs
// are strictly positive integers in the upstream schema, so the DB must
// reject 0 and negatives rather than silently recording a poison row.
func TestCalibreBookIDPositiveCheck(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, syncLogID := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)

	for _, bad := range []int64{0, -1} {
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO calibre_book_presence
			   (sync_log_id, library_id, calibre_book_id, observed_at)
			 VALUES (?, ?, ?, ?)`,
			syncLogID, libraryID, bad, now); err == nil {
			t.Errorf("presence calibre_book_id=%d accepted, want CHECK violation", bad)
		}
		if _, err := writer.ExecContext(ctx,
			`INSERT INTO calibre_book_tombstones
			   (library_id, calibre_book_id, first_seen_at, last_seen_at)
			 VALUES (?, ?, ?, ?)`,
			libraryID, bad, now, now); err == nil {
			t.Errorf("tombstone calibre_book_id=%d accepted, want CHECK violation", bad)
		}
	}
}

// TestCalibreBookPresenceObservedAtMonotonic verifies the R2-8 BEFORE
// INSERT trigger: a presence row whose observed_at precedes the parent
// sync_log.started_at is rejected. A row inside the sync's time window
// must still be accepted.
func TestCalibreBookPresenceObservedAtMonotonic(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID := seedLibrary(t, ctx, writer, "observed-at-monotonic")
	started := int64(1_700_000_000_000)
	res, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_sync_log (library_id, status, started_at)
		 VALUES (?, ?, ?)`,
		libraryID, "running", started)
	if err != nil {
		t.Fatalf("insert sync_log: %v", err)
	}
	syncLogID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("sync_log LastInsertId: %v", err)
	}

	// observed_at == started_at is accepted (the boundary).
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_presence
		   (sync_log_id, library_id, calibre_book_id, observed_at)
		 VALUES (?, ?, ?, ?)`,
		syncLogID, libraryID, 1, started); err != nil {
		t.Errorf("observed_at == started_at rejected: %v", err)
	}

	// observed_at > started_at is accepted.
	if _, err := writer.ExecContext(ctx,
		`INSERT INTO calibre_book_presence
		   (sync_log_id, library_id, calibre_book_id, observed_at)
		 VALUES (?, ?, ?, ?)`,
		syncLogID, libraryID, 2, started+5_000); err != nil {
		t.Errorf("observed_at > started_at rejected: %v", err)
	}

	// observed_at < started_at must be rejected by the trigger.
	_, err = writer.ExecContext(ctx,
		`INSERT INTO calibre_book_presence
		   (sync_log_id, library_id, calibre_book_id, observed_at)
		 VALUES (?, ?, ?, ?)`,
		syncLogID, libraryID, 3, started-1)
	if err == nil {
		t.Fatal("observed_at < started_at accepted, want ABORT from monotonic trigger")
	}
	if !strings.Contains(err.Error(), "observed_at") {
		t.Errorf("error %q does not mention observed_at", err.Error())
	}
}

// TestCalibreBookPresenceConcurrentInserts (R2-6) exercises the logical
// concurrency path for append-only presence inserts. 20 goroutines each
// insert a distinct (library_id, sync_log_id, calibre_book_id) triple;
// the unique index and append-only trigger must allow all 20 to land.
// Note: the SQLite writer is serialized via SetMaxOpenConns(1) in this
// repo, so "concurrent" here means goroutine-interleaved work submitted
// through one logical writer -- still the right shape to catch deadlocks
// or accidental serialization mistakes in the schema.
func TestCalibreBookPresenceConcurrentInserts(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, syncLogID := seedCalibreParents(t, ctx, writer)
	now := int64(1_700_000_000_000)

	const n = 20
	errs := make(chan error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		i := i
		go func() {
			defer wg.Done()
			_, err := writer.ExecContext(ctx,
				`INSERT INTO calibre_book_presence
				   (sync_log_id, library_id, calibre_book_id, observed_at)
				 VALUES (?, ?, ?, ?)`,
				syncLogID, libraryID, int64(i+1), now)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("concurrent presence insert: %v", err)
		}
	}

	var count int
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM calibre_book_presence WHERE library_id = ?`,
		libraryID).Scan(&count); err != nil {
		t.Fatalf("count presence: %v", err)
	}
	if count != n {
		t.Errorf("presence row count = %d, want %d", count, n)
	}
}

// TestTombstoneUpsertConcurrency (R2-6) exercises the upsert path on the
// tombstone UNIQUE(library_id, calibre_book_id) key. 10 goroutines
// upsert the SAME logical tombstone with different timestamps; only one
// row must exist at the end and first_seen_at must be the minimum of all
// contributing writers, matching the re-appearance invariant.
func TestTombstoneUpsertConcurrency(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	writer := database.Writer()
	ctx := context.Background()

	libraryID, _ := seedCalibreParents(t, ctx, writer)

	const n = 10
	// Produce a distinct timestamp for each goroutine with a known minimum.
	// Interleave values so the "first to land" is not necessarily the
	// minimum; the upsert's MIN() is what must enforce monotonicity.
	timestamps := make([]int64, n)
	for i := 0; i < n; i++ {
		timestamps[i] = int64(1_700_000_000_000 + int64((i*7)%n)*1000)
	}
	minFirstSeen := timestamps[0]
	for _, ts := range timestamps {
		if ts < minFirstSeen {
			minFirstSeen = ts
		}
	}

	errs := make(chan error, n)
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		ts := timestamps[i]
		go func() {
			defer wg.Done()
			// On conflict, advance last_seen_at to the larger of the two
			// and shrink first_seen_at to the smaller. This mirrors what
			// the production tombstone repo will do; the test pins the
			// invariant at the DB layer.
			_, err := writer.ExecContext(ctx,
				`INSERT INTO calibre_book_tombstones
				   (library_id, calibre_book_id, first_seen_at, last_seen_at)
				 VALUES (?, ?, ?, ?)
				 ON CONFLICT(library_id, calibre_book_id) DO UPDATE SET
				     first_seen_at = MIN(excluded.first_seen_at, calibre_book_tombstones.first_seen_at),
				     last_seen_at  = MAX(excluded.last_seen_at,  calibre_book_tombstones.last_seen_at)`,
				libraryID, 777, ts, ts)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("concurrent tombstone upsert: %v", err)
		}
	}

	var count int
	var firstSeen int64
	if err := writer.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(MIN(first_seen_at), 0)
		   FROM calibre_book_tombstones WHERE library_id = ? AND calibre_book_id = ?`,
		libraryID, 777).Scan(&count, &firstSeen); err != nil {
		t.Fatalf("scan tombstone: %v", err)
	}
	if count != 1 {
		t.Errorf("tombstone row count = %d, want 1", count)
	}
	if firstSeen != minFirstSeen {
		t.Errorf("first_seen_at = %d, want %d (min across upserts)", firstSeen, minFirstSeen)
	}
}

package db

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	readingProgressContractSlug             = "reading_progress"
	readingProgressContractBookTitlePrefix  = "Contract Reading Progress Book "
	readingProgressContractBookTitlePattern = readingProgressContractBookTitlePrefix + "%"
	readingProgressContractDecoyBookTitle   = "Seed Decoy Reading Progress Book"

	// Per-user contract display names under the shared user-content prefix so
	// cleanup can wipe them with a LIKE pattern after the child rows.
	readingProgressContractUserDisplayNamePrefix = userContentContractUserDisplayNamePrefix + "Progress "
	readingProgressContractUserADisplayName      = readingProgressContractUserDisplayNamePrefix + "A"
	readingProgressContractUserBDisplayName      = readingProgressContractUserDisplayNamePrefix + "B"

	readingProgressContractAssetID  = "0123456789abcdef0123456789abcdef0123"
	readingProgressContractLocator  = "/body/Chapter[2]/p.14"
	readingProgressContractDevice   = "contract-reader"
	readingProgressContractDeviceID = "contract-device-1"
)

// TestReadingProgressRepositoryContract exercises ReadingProgressRepository
// against both SQLite (locally) and the CI-provisioned Postgres service via
// the shared repository contract harness. The contract pins the per-user
// upsert (last-write-wins on (user_id, book_id)), the NULL on-disk shape of
// the optional asset_id / locator columns, the percentage CHECK bounds and
// the 36-character asset_id CHECK, cross-user isolation, DELETE, and the
// KOReader-precedent side-write: the first progress row for a book records a
// work-level "reading" status, and an existing status is never overwritten.
func TestReadingProgressRepositoryContract(t *testing.T) {
	runRepositoryContract(t, readingProgressContractSlug, func(t *testing.T, database *DB) {
		cleanReadingProgressContractTables(t, database)
		t.Cleanup(func() {
			cleanReadingProgressContractTables(t, database)
		})
		runReadingProgressRepositoryContract(t, database)
	})
}

// cleanReadingProgressContractTables wipes reading_progress rows for
// contract-prefixed books and users, then the books rows, then the seeded
// contract users — in FK order (child content first, then books, then
// users). The side-written reading_status rows are wiped through the same
// book/user LIKE patterns before the books themselves.
func cleanReadingProgressContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, readingProgressContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM reading_status
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)
				   OR user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{readingProgressContractBookTitlePattern, readingProgressContractDecoyBookTitle, readingProgressContractUserDisplayNamePrefix + "%"},
		},
		{
			query: `DELETE FROM reading_progress
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{readingProgressContractBookTitlePattern, readingProgressContractDecoyBookTitle},
		},
		{
			query: `DELETE FROM reading_progress
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{readingProgressContractUserDisplayNamePrefix + "%"},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{readingProgressContractBookTitlePattern, readingProgressContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{readingProgressContractUserDisplayNamePrefix + "%"},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning reading progress contract tables with %q: %v", query, err)
		}
	}
}

func runReadingProgressRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewReadingProgressRepository(database)
	statusRepo := NewReadingStatusRepository(database)

	userA := createUserContentContractUser(t, database, readingProgressContractUserADisplayName)
	userB := createUserContentContractUser(t, database, readingProgressContractUserBDisplayName)

	// --- userID guard: a non-positive principal must fail fast before the DB. ---
	if _, err := repo.GetByBookID(ctx, 0, 1); err == nil {
		t.Fatalf("GetByBookID(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.Upsert(ctx, 0, &models.ReadingProgress{BookID: 1, Percentage: 0.5, Device: "x", DeviceID: "x"}); err == nil {
		t.Fatalf("Upsert(userID=0) returned nil error, want positive-userID guard failure")
	}
	if err := repo.Delete(ctx, 0, 1); err == nil {
		t.Fatalf("Delete(userID=0) returned nil error, want positive-userID guard failure")
	}

	// --- Missing-row paths up front. ---
	if got, err := repo.GetByBookID(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(missing) error = %v, want ErrNotFound (got progress=%+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}

	// --- First upsert with the full client-neutral payload. ---
	bookMainID := createUserContentContractBook(t, database, readingProgressContractBookTitlePrefix+"Main")
	seed := &models.ReadingProgress{
		BookID:     bookMainID,
		AssetID:    strPtr(readingProgressContractAssetID),
		Locator:    strPtr(readingProgressContractLocator),
		Percentage: 0.42,
		Device:     readingProgressContractDevice,
		DeviceID:   readingProgressContractDeviceID,
	}
	storedRow, err := repo.Upsert(ctx, userA, seed)
	if err != nil {
		t.Fatalf("Upsert(seed) returned error: %v", err)
	}
	if storedRow.Percentage != 0.42 || storedRow.BookID != bookMainID || storedRow.Device != readingProgressContractDevice {
		t.Fatalf("Upsert(seed) returned row %+v, want the stored seed row read inside the write transaction", storedRow)
	}
	got, err := repo.GetByBookID(ctx, userA, bookMainID)
	if err != nil {
		t.Fatalf("GetByBookID(seed) returned error: %v", err)
	}
	if got.Percentage != 0.42 {
		t.Fatalf("seed percentage = %v, want 0.42", got.Percentage)
	}
	if got.AssetID == nil || *got.AssetID != readingProgressContractAssetID {
		t.Fatalf("seed assetId = %v, want %q", got.AssetID, readingProgressContractAssetID)
	}
	if got.Locator == nil || *got.Locator != readingProgressContractLocator {
		t.Fatalf("seed locator = %v, want %q", got.Locator, readingProgressContractLocator)
	}
	if got.Device != readingProgressContractDevice || got.DeviceID != readingProgressContractDeviceID {
		t.Fatalf("seed device = %q/%q, want %q/%q", got.Device, got.DeviceID, readingProgressContractDevice, readingProgressContractDeviceID)
	}
	if seed.UpdatedAt.Time.UnixMilli() != got.UpdatedAt.Time.UnixMilli() {
		t.Fatalf("seed updatedAt = %v, want the write-time stamp %v", got.UpdatedAt, seed.UpdatedAt)
	}

	// --- The first progress row side-writes the work-level "reading" status. ---
	sideStatus, err := statusRepo.GetByBookID(ctx, userA, bookMainID)
	if err != nil {
		t.Fatalf("GetByBookID(reading status after progress seed) returned error: %v", err)
	}
	if sideStatus.Status != "reading" {
		t.Fatalf("side-written reading status = %q, want reading", sideStatus.Status)
	}
	if sideStatus.StartedAt == nil {
		t.Fatalf("side-written reading status StartedAt = nil, want auto-set")
	}

	// --- Second upsert is last-write-wins on every field; omitted optional
	// fields clear (NULL on disk), and an existing status is preserved. ---
	if _, err := repo.Upsert(ctx, userA, &models.ReadingProgress{BookID: bookMainID, Percentage: 0.9, Device: "second", DeviceID: "second-1"}); err != nil {
		t.Fatalf("Upsert(second) returned error: %v", err)
	}
	updated, err := repo.GetByBookID(ctx, userA, bookMainID)
	if err != nil {
		t.Fatalf("GetByBookID(second) returned error: %v", err)
	}
	if updated.Percentage != 0.9 {
		t.Fatalf("updated percentage = %v, want 0.9 (last write wins)", updated.Percentage)
	}
	if updated.AssetID != nil || updated.Locator != nil {
		t.Fatalf("updated asset/locator = %v/%v, want NULL after the omitting write", updated.AssetID, updated.Locator)
	}
	if updated.Device != "second" || updated.DeviceID != "second-1" {
		t.Fatalf("updated device = %q/%q, want second/second-1", updated.Device, updated.DeviceID)
	}
	if updated.UpdatedAt.Time.UnixMilli() < seed.UpdatedAt.Time.UnixMilli() {
		t.Fatalf("updated updatedAt %v predates the seed write %v", updated.UpdatedAt, seed.UpdatedAt)
	}
	// The omitting write cleared the optional columns: the on-disk values
	// are SQL NULL, not empty strings.
	assertReadingProgressColumnIsNULL(t, database, userA, bookMainID, "asset_id")
	assertReadingProgressColumnIsNULL(t, database, userA, bookMainID, "locator")
	preserved, err := statusRepo.GetByBookID(ctx, userA, bookMainID)
	if err != nil {
		t.Fatalf("GetByBookID(reading status after second write) returned error: %v", err)
	}
	if preserved.Status != "reading" || preserved.StartedAt.Time.UnixMilli() != sideStatus.StartedAt.Time.UnixMilli() {
		t.Fatalf("second write moved the reading status: %+v, want preserved %+v", preserved, sideStatus)
	}

	// --- An explicit prior status is never overwritten by progress. ---
	bookPriorID := createUserContentContractBook(t, database, readingProgressContractBookTitlePrefix+"PriorStatus")
	if err := statusRepo.Upsert(ctx, userA, &models.ReadingStatus{BookID: bookPriorID, Status: "read"}); err != nil {
		t.Fatalf("seeding prior read status: %v", err)
	}
	priorStatus, err := statusRepo.GetByBookID(ctx, userA, bookPriorID)
	if err != nil {
		t.Fatalf("reading prior status: %v", err)
	}
	if _, err := repo.Upsert(ctx, userA, &models.ReadingProgress{BookID: bookPriorID, Percentage: 0.1, Device: "p", DeviceID: "p"}); err != nil {
		t.Fatalf("Upsert(prior-status book) returned error: %v", err)
	}
	afterPrior, err := statusRepo.GetByBookID(ctx, userA, bookPriorID)
	if err != nil {
		t.Fatalf("reading status after progress on prior-status book: %v", err)
	}
	if afterPrior.Status != "read" || afterPrior.FinishedAt == nil || afterPrior.FinishedAt.Time.UnixMilli() != priorStatus.FinishedAt.Time.UnixMilli() {
		t.Fatalf("progress write clobbered the recorded status: %+v, want preserved %+v", afterPrior, priorStatus)
	}

	// --- Cross-user isolation on the same book. ---
	if _, err := repo.Upsert(ctx, userB, &models.ReadingProgress{BookID: bookMainID, Percentage: 0.05, Device: "b", DeviceID: "b-1"}); err != nil {
		t.Fatalf("Upsert(userB same book) returned error: %v", err)
	}
	gotA, err := repo.GetByBookID(ctx, userA, bookMainID)
	if err != nil {
		t.Fatalf("GetByBookID(userA after userB write) returned error: %v", err)
	}
	if gotA.Percentage != 0.9 {
		t.Fatalf("userA percentage after userB write = %v, want 0.9 (per-user rows)", gotA.Percentage)
	}
	gotB, err := repo.GetByBookID(ctx, userB, bookMainID)
	if err != nil {
		t.Fatalf("GetByBookID(userB) returned error: %v", err)
	}
	if gotB.Percentage != 0.05 || gotB.Device != "b" {
		t.Fatalf("userB progress = %+v, want the 0.05/b row", gotB)
	}
	if gotA.ID == gotB.ID {
		t.Fatalf("userA and userB share reading_progress row id %d for the same book; want distinct per-user rows", gotA.ID)
	}
	if err := repo.Delete(ctx, userA, bookMainID); err != nil {
		t.Fatalf("Delete(userA) returned error: %v", err)
	}
	if got, err := repo.GetByBookID(ctx, userA, bookMainID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(userA after delete) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if _, err := repo.GetByBookID(ctx, userB, bookMainID); err != nil {
		t.Fatalf("GetByBookID(userB after userA delete) returned error: %v, want userB row intact", err)
	}

	// --- Decoy: userB-only book is invisible to userA. ---
	decoyBookID := createUserContentContractBook(t, database, readingProgressContractDecoyBookTitle)
	if _, err := repo.Upsert(ctx, userB, &models.ReadingProgress{BookID: decoyBookID, Percentage: 0.5, Device: "d", DeviceID: "d"}); err != nil {
		t.Fatalf("Upsert(userB decoy) returned error: %v", err)
	}
	if got, err := repo.GetByBookID(ctx, userA, decoyBookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(userA, userB-only book) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, decoyBookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(userA, userB-only book) error = %v, want ErrNotFound", err)
	}

	// --- CHECK constraints: percentage bounds and asset id shape. ---
	bookInvalidID := createUserContentContractBook(t, database, readingProgressContractBookTitlePrefix+"Invalid")
	if _, err := repo.Upsert(ctx, userA, &models.ReadingProgress{BookID: bookInvalidID, Percentage: 1.5, Device: "x", DeviceID: "x"}); err == nil {
		t.Fatalf("Upsert(percentage 1.5) returned nil error, want CHECK constraint failure")
	}
	if _, err := repo.Upsert(ctx, userA, &models.ReadingProgress{BookID: bookInvalidID, Percentage: -0.1, Device: "x", DeviceID: "x"}); err == nil {
		t.Fatalf("Upsert(percentage -0.1) returned nil error, want CHECK constraint failure")
	}
	badAsset := readingProgressContractAssetID[:35]
	if _, err := repo.Upsert(ctx, userA, &models.ReadingProgress{BookID: bookInvalidID, Percentage: 0.5, AssetID: &badAsset, Device: "x", DeviceID: "x"}); err == nil {
		t.Fatalf("Upsert(35-char assetId) returned nil error, want CHECK constraint failure")
	}
}

// assertReadingProgressColumnIsNULL pins the on-disk NULL-ness of an
// optional reading_progress column via a raw probe. The Go read path
// resolves SQL NULL into a nil *string, which is also what the Go scanner
// would do for an on-disk "" value, so only the raw probe distinguishes
// them. The CASE expression normalizes Postgres's boolean IS NULL into a
// portable 0/1 scan target.
func assertReadingProgressColumnIsNULL(t *testing.T, database *DB, userID, bookID int64, column string) {
	t.Helper()

	if column != "asset_id" && column != "locator" {
		t.Fatalf("assertReadingProgressColumnIsNULL: unsupported column %q", column)
	}
	query := database.Dialect().RewritePlaceholders(fmt.Sprintf(
		`SELECT CASE WHEN %s IS NULL THEN 1 ELSE 0 END
		   FROM reading_progress WHERE user_id = ? AND book_id = ?`, column))
	var got int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; user id and book id are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, userID, bookID).Scan(&got); err != nil {
		t.Fatalf("assertReadingProgressColumnIsNULL(user=%d, book=%d, column=%s) returned error: %v", userID, bookID, column, err)
	}
	if got != 1 {
		t.Fatalf("reading_progress.%s for user %d book %d is non-NULL, want NULL", column, userID, bookID)
	}
}

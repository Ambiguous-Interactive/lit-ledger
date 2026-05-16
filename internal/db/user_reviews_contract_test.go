package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	userReviewContractSlug             = "user_reviews"
	userReviewContractBookTitlePrefix  = "Contract User Review Book "
	userReviewContractBookTitlePattern = userReviewContractBookTitlePrefix + "%"
	userReviewContractDecoyBookTitle   = "Seed Decoy User Review Book"

	// Deterministic-past millis used by the timestamp injector to pin
	// ORDER BY created_at DESC contract assertions. Three distinct values
	// guarantee an unambiguous strictly-ascending sort key across the
	// three forced contract rows (alpha < beta < gamma) regardless of
	// wall-clock resolution. The base value is a "deterministic past"
	// stamp, matching the pattern from forceSourceConfigTimestamps.
	userReviewForcedAlphaMillis = int64(1_500_000_000_001)
	userReviewForcedBetaMillis  = int64(1_500_000_000_002)
	userReviewForcedGammaMillis = int64(1_500_000_000_003)
)

// TestUserReviewRepositoryContract exercises UserReviewRepository against
// both SQLite (locally) and the CI-provisioned Postgres service via the
// shared repository contract harness. The slice pins the documented
// behaviors of the dual-DB conversion that replaced result.LastInsertId
// with `INSERT ... RETURNING id`, routed every CRUD placeholder through
// the dialect placeholder rewriter, and the boolToInt → integer column →
// scan-back-to-bool pipeline for `contains_spoilers`.
func TestUserReviewRepositoryContract(t *testing.T) {
	runRepositoryContract(t, userReviewContractSlug, func(t *testing.T, database *DB) {
		cleanUserReviewContractTables(t, database)
		t.Cleanup(func() {
			cleanUserReviewContractTables(t, database)
		})
		runUserReviewRepositoryContract(t, database)
	})
}

// cleanUserReviewContractTables wipes reviews rows for contract-prefixed and
// decoy books, then the books rows themselves. `user_reviews.book_id`
// FK-cascades from `books`, but the harness convention (mirrored from
// source_configs_contract_test.go) is to wipe the dependent table first so a
// future migration that drops the cascade does not silently leak.
func cleanUserReviewContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, userReviewContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM user_reviews
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{userReviewContractBookTitlePattern, userReviewContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{userReviewContractBookTitlePattern, userReviewContractDecoyBookTitle},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning user review contract table with %q: %v", query, err)
		}
	}
}

func runUserReviewRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewUserReviewRepository(database)

	// --- Missing-row paths up front. ---
	if got, err := repo.GetByBookID(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(missing) error = %v, want ErrNotFound (got review=%+v)", err, got)
	}
	if err := repo.Delete(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, &models.UserReview{BookID: 9_999_999, ReviewText: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	// --- Non-contract decoy keeps List set-membership isolation honest. ---
	decoyBookID := createUserContentContractBook(t, database, userReviewContractDecoyBookTitle)
	decoy := &models.UserReview{BookID: decoyBookID, ReviewText: "decoy review"}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	// Capture pre-contract baseline so the contract delta is deterministic.
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	if err != nil {
		t.Fatalf("List(baseline) returned error: %v", err)
	}

	bookAlphaID := createUserContentContractBook(t, database, userReviewContractBookTitlePrefix+"Alpha")
	bookBetaID := createUserContentContractBook(t, database, userReviewContractBookTitlePrefix+"Beta")
	bookGammaID := createUserContentContractBook(t, database, userReviewContractBookTitlePrefix+"Gamma")

	// --- Create happy path with ContainsSpoilers=true: ID > 0, model
	// populated, CreatedAt == UpdatedAt on first write, both within 1s of
	// wall clock.
	beforeCreate := time.Now().UTC()
	alpha := &models.UserReview{
		BookID:           bookAlphaID,
		ReviewText:       "alpha review with spoilers",
		ContainsSpoilers: true,
	}
	idAlpha, err := repo.Create(ctx, alpha)
	if err != nil {
		t.Fatalf("Create(alpha) returned error: %v", err)
	}
	if idAlpha <= 0 {
		t.Fatalf("Create(alpha) id = %d, want > 0", idAlpha)
	}
	if alpha.ID != idAlpha {
		t.Fatalf("Create(alpha) review.ID = %d, want %d", alpha.ID, idAlpha)
	}
	afterCreate := time.Now().UTC()
	if !alpha.CreatedAt.Time.Equal(alpha.UpdatedAt.Time) {
		t.Fatalf("Create(alpha) CreatedAt %v != UpdatedAt %v on first write", alpha.CreatedAt.Time, alpha.UpdatedAt.Time)
	}
	if delta := alpha.CreatedAt.Time.Sub(beforeCreate); delta < -time.Second {
		t.Fatalf("Create(alpha) CreatedAt %v is more than 1s before wall clock %v", alpha.CreatedAt.Time, beforeCreate)
	}
	if delta := afterCreate.Sub(alpha.CreatedAt.Time); delta < -time.Second {
		t.Fatalf("Create(alpha) CreatedAt %v is more than 1s after wall clock %v", alpha.CreatedAt.Time, afterCreate)
	}

	// Raw probe pins the on-disk 0/1 encoding of contains_spoilers. A
	// regression to text-shaped 'true'/'false' would be caught immediately.
	assertUserReviewContainsSpoilersOnDisk(t, database, alpha.ID, int64(1))

	// Round-trip ContainsSpoilers=true through GetByBookID.
	gotAlpha, err := repo.GetByBookID(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(alpha) returned error: %v", err)
	}
	assertUserReviewFields(t, gotAlpha, alpha)
	if !gotAlpha.ContainsSpoilers {
		t.Fatalf("GetByBookID(alpha) ContainsSpoilers = false, want true")
	}

	// --- Create with ContainsSpoilers=false round-trips the 0 byte and the
	// false bool symmetrically.
	beta := &models.UserReview{
		BookID:           bookBetaID,
		ReviewText:       "beta review, no spoilers",
		ContainsSpoilers: false,
	}
	if _, err := repo.Create(ctx, beta); err != nil {
		t.Fatalf("Create(beta) returned error: %v", err)
	}
	assertUserReviewContainsSpoilersOnDisk(t, database, beta.ID, int64(0))
	gotBeta, err := repo.GetByBookID(ctx, bookBetaID)
	if err != nil {
		t.Fatalf("GetByBookID(beta) returned error: %v", err)
	}
	if gotBeta.ContainsSpoilers {
		t.Fatalf("GetByBookID(beta) ContainsSpoilers = true, want false")
	}
	assertUserReviewFields(t, gotBeta, beta)

	// --- Long review text (>= 4 KiB) round-trips intact. The 27-byte
	// "lorem ipsum dolor sit amet " phrase repeated 100 times produces
	// 2700 bytes, which sits below the 4096-byte target so the explicit
	// pad branch below is exercised. (A larger multiplier would skip the
	// pad branch entirely.)
	bookLongID := createUserContentContractBook(t, database, userReviewContractBookTitlePrefix+"Long")
	longText := strings.Repeat("lorem ipsum dolor sit amet ", 100)
	if len(longText) < 4096 {
		// pad with explicit filler so the assertion below is meaningful.
		longText += strings.Repeat("x", 4096-len(longText))
	}
	if len(longText) < 4096 {
		t.Fatalf("long review fixture len = %d, want >= 4096", len(longText))
	}
	longReview := &models.UserReview{BookID: bookLongID, ReviewText: longText}
	if _, err := repo.Create(ctx, longReview); err != nil {
		t.Fatalf("Create(long) returned error: %v", err)
	}
	gotLong, err := repo.GetByBookID(ctx, bookLongID)
	if err != nil {
		t.Fatalf("GetByBookID(long) returned error: %v", err)
	}
	if gotLong.ReviewText != longText {
		t.Fatalf("Long review text round-trip mismatch: got len=%d, want len=%d", len(gotLong.ReviewText), len(longText))
	}

	// --- Empty review text round-trips (schema allows the empty string for
	// `review_text TEXT NOT NULL` on both dialects). ---
	bookEmptyID := createUserContentContractBook(t, database, userReviewContractBookTitlePrefix+"Empty")
	emptyReview := &models.UserReview{BookID: bookEmptyID, ReviewText: ""}
	if _, err := repo.Create(ctx, emptyReview); err != nil {
		t.Fatalf("Create(empty) returned error: %v", err)
	}
	gotEmpty, err := repo.GetByBookID(ctx, bookEmptyID)
	if err != nil {
		t.Fatalf("GetByBookID(empty) returned error: %v", err)
	}
	if gotEmpty.ReviewText != "" {
		t.Fatalf("Empty review text round-trip mismatch: got %q, want %q", gotEmpty.ReviewText, "")
	}

	// --- Create rejects duplicate book_id (UNIQUE). ---
	collider := &models.UserReview{BookID: bookAlphaID, ReviewText: "second alpha"}
	if _, err := repo.Create(ctx, collider); err == nil {
		t.Fatalf("Create(collider) returned nil error, want UNIQUE constraint failure")
	}
	if collider.ID != 0 {
		t.Fatalf("Create(collider) populated ID=%d after error; want 0", collider.ID)
	}

	// --- Update happy path: force deterministic past created_at/updated_at,
	// flip ContainsSpoilers from true → false on alpha, and verify
	// updated_at advances past created_at. Raw probe pins the new on-disk
	// 0 byte.
	forceUserReviewTimestamps(t, database, bookAlphaID, userReviewForcedAlphaMillis, userReviewForcedAlphaMillis)
	// Sync the in-memory model to the forced on-disk created_at so the
	// post-Update field-for-field assert via assertUserReviewFields (which
	// compares CreatedAt/UpdatedAt by UnixMilli) lines up. Update will set
	// UpdatedAt = models.Now() on the caller's struct, matching the
	// on-disk updated_at after the UPDATE statement.
	alpha.CreatedAt = models.FromUnixMilli(userReviewForcedAlphaMillis)
	alpha.ReviewText = "alpha review, spoilers removed"
	alpha.ContainsSpoilers = false
	if err := repo.Update(ctx, alpha); err != nil {
		t.Fatalf("Update(alpha) returned error: %v", err)
	}
	gotAlphaAfter, err := repo.GetByBookID(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(alpha after update) returned error: %v", err)
	}
	if !gotAlphaAfter.UpdatedAt.Time.After(gotAlphaAfter.CreatedAt.Time) {
		t.Fatalf("Update did not advance UpdatedAt: CreatedAt=%v UpdatedAt=%v", gotAlphaAfter.CreatedAt.Time, gotAlphaAfter.UpdatedAt.Time)
	}
	// Full field-for-field round-trip vs the in-memory model that was sent
	// to Update.
	assertUserReviewFields(t, gotAlphaAfter, alpha)
	assertUserReviewContainsSpoilersOnDisk(t, database, alpha.ID, int64(0))

	// --- List baseline-delta total + ORDER BY created_at DESC with the
	// deterministic past injector.
	gamma := &models.UserReview{BookID: bookGammaID, ReviewText: "gamma review"}
	if _, err := repo.Create(ctx, gamma); err != nil {
		t.Fatalf("Create(gamma) returned error: %v", err)
	}
	forceUserReviewTimestamps(t, database, bookAlphaID, userReviewForcedAlphaMillis, userReviewForcedAlphaMillis)
	forceUserReviewTimestamps(t, database, bookBetaID, userReviewForcedBetaMillis, userReviewForcedBetaMillis)
	forceUserReviewTimestamps(t, database, bookGammaID, userReviewForcedGammaMillis, userReviewForcedGammaMillis)

	listed, total, err := repo.List(ctx, 20, 0)
	if err != nil {
		t.Fatalf("List(20, 0) returned error: %v", err)
	}
	// total = decoy + alpha + beta + long + empty + gamma. Five contract rows.
	if total != baselineTotal+5 {
		t.Fatalf("List(20, 0) total = %d, want %d (baseline=%d + 5 contract rows)", total, baselineTotal+5, baselineTotal)
	}
	contractBookIDs := map[int64]bool{
		bookAlphaID: true,
		bookBetaID:  true,
		bookGammaID: true,
		bookLongID:  true,
		bookEmptyID: true,
	}
	contractRows := filterUserReviewContractRows(listed, contractBookIDs)
	if len(contractRows) != 5 {
		t.Fatalf("List(20, 0) contract rows len = %d, want 5", len(contractRows))
	}
	// The 3 forced rows have the most predictable order. Filter to just
	// those three and assert their ORDER BY contract.
	forcedOrder := filterUserReviewContractRows(listed, map[int64]bool{
		bookAlphaID: true,
		bookBetaID:  true,
		bookGammaID: true,
	})
	if len(forcedOrder) != 3 {
		t.Fatalf("List(20, 0) forced-row contract rows len = %d, want 3", len(forcedOrder))
	}
	if forcedOrder[0].BookID != bookGammaID || forcedOrder[1].BookID != bookBetaID || forcedOrder[2].BookID != bookAlphaID {
		t.Fatalf("List(20, 0) ORDER BY created_at DESC violated; got forced bookIDs [%d, %d, %d], want [%d, %d, %d]",
			forcedOrder[0].BookID, forcedOrder[1].BookID, forcedOrder[2].BookID,
			bookGammaID, bookBetaID, bookAlphaID)
	}
	if !userReviewListContainsBookID(listed, decoyBookID) {
		t.Fatalf("List(20, 0) did not include decoy book_id %d; isolation filter would be a no-op", decoyBookID)
	}

	// --- List clamp coverage. ---
	if _, totalNegLimit, err := repo.List(ctx, -1, 0); err != nil {
		t.Fatalf("List(-1, 0) returned error: %v", err)
	} else if totalNegLimit != baselineTotal+5 {
		t.Fatalf("List(-1, 0) total = %d, want %d", totalNegLimit, baselineTotal+5)
	}
	if got, _, err := repo.List(ctx, 2000, 0); err != nil {
		t.Fatalf("List(2000, 0) returned error: %v", err)
	} else if len(got) > 1000 {
		t.Fatalf("List(2000, 0) len = %d, want <= 1000 (limit clamp)", len(got))
	}
	if got, _, err := repo.List(ctx, 20, -5); err != nil {
		t.Fatalf("List(20, -5) returned error: %v", err)
	} else if len(got) == 0 {
		t.Fatalf("List(20, -5) len = 0, want > 0 (negative offset must clamp to 0)")
	}

	// --- Delete happy path + Delete(missing) → ErrNotFound. ---
	if err := repo.Delete(ctx, bookGammaID); err != nil {
		t.Fatalf("Delete(gamma) returned error: %v", err)
	}
	if got, err := repo.GetByBookID(ctx, bookGammaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(gamma after delete) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, bookGammaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(gamma) second call = %v, want ErrNotFound", err)
	}
}

// forceUserReviewTimestamps rewrites the user_reviews created_at /
// updated_at for a given book_id row via raw SQL. Matches the
// deterministic past-`created_at` injector pattern from
// forceSourceConfigTimestamps so update-advances-updated_at assertions
// can use exact `.After` comparisons regardless of wall-clock resolution.
func forceUserReviewTimestamps(t *testing.T, database *DB, bookID, createdAt, updatedAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE user_reviews SET created_at = ?, updated_at = ? WHERE book_id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamps and book id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, createdAt, updatedAt, bookID)
	if err != nil {
		t.Fatalf("forceUserReviewTimestamps(book=%d, created_at=%d, updated_at=%d): %v", bookID, createdAt, updatedAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceUserReviewTimestamps RowsAffected(book=%d, created_at=%d, updated_at=%d): %v", bookID, createdAt, updatedAt, err)
	}
	if affected != 1 {
		t.Fatalf("forceUserReviewTimestamps(book=%d, created_at=%d, updated_at=%d) affected = %d, want 1", bookID, createdAt, updatedAt, affected)
	}
}

// assertUserReviewContainsSpoilersOnDisk pins the on-disk integer encoding
// of contains_spoilers via a raw SELECT into an int64 scan target. A
// regression to a text encoding ('true'/'false') would be caught
// immediately because the int64 scan would fail (or surface a non-0/1
// value if the column was widened). The Go read path normalizes 0/1 into
// a bool via `!= 0`, so only the raw probe makes the actual stored byte
// visible from Go.
func assertUserReviewContainsSpoilersOnDisk(t *testing.T, database *DB, id, want int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`SELECT contains_spoilers FROM user_reviews WHERE id = ?`)
	var got int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&got); err != nil {
		t.Fatalf("assertUserReviewContainsSpoilersOnDisk(%d) returned error: %v", id, err)
	}
	if got != want {
		t.Fatalf("user_reviews.contains_spoilers for id %d = %d, want %d (on-disk 0/1 encoding pin)", id, got, want)
	}
}

func filterUserReviewContractRows(all []models.UserReview, contractBookIDs map[int64]bool) []models.UserReview {
	var out []models.UserReview
	for _, r := range all {
		if contractBookIDs[r.BookID] {
			out = append(out, r)
		}
	}
	return out
}

func userReviewListContainsBookID(all []models.UserReview, bookID int64) bool {
	for _, r := range all {
		if r.BookID == bookID {
			return true
		}
	}
	return false
}

func assertUserReviewFields(t *testing.T, got, want *models.UserReview) {
	t.Helper()

	if got == nil {
		t.Fatal("review = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("review.ID = %d, want %d", got.ID, want.ID)
	}
	if got.BookID != want.BookID {
		t.Fatalf("review.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.ReviewText != want.ReviewText {
		t.Fatalf("review.ReviewText = %q, want %q", got.ReviewText, want.ReviewText)
	}
	if got.ContainsSpoilers != want.ContainsSpoilers {
		t.Fatalf("review.ContainsSpoilers = %t, want %t", got.ContainsSpoilers, want.ContainsSpoilers)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("review.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
	if got.UpdatedAt.Time.UnixMilli() != want.UpdatedAt.Time.UnixMilli() {
		t.Fatalf("review.UpdatedAt = %d, want %d", got.UpdatedAt.Time.UnixMilli(), want.UpdatedAt.Time.UnixMilli())
	}
}

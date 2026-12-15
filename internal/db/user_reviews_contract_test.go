package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	userReviewContractSlug             = "user_reviews"
	userReviewContractBookTitlePrefix  = "Contract User Review Book "
	userReviewContractBookTitlePattern = userReviewContractBookTitlePrefix + "%"
	userReviewContractDecoyBookTitle   = "Seed Decoy User Review Book"

	// Per-user (Phase 5) contract user display names. Both share the
	// userContentContractUserDisplayNamePrefix so cleanUserReviewContractTables
	// can wipe them via a `display_name LIKE` pattern after the child rows.
	userReviewContractUserDisplayNamePrefix  = userContentContractUserDisplayNamePrefix + "Review "
	userReviewContractUserDisplayNamePattern = userReviewContractUserDisplayNamePrefix + "%"
	userReviewContractUserADisplayName       = userReviewContractUserDisplayNamePrefix + "A"
	userReviewContractUserBDisplayName       = userReviewContractUserDisplayNamePrefix + "B"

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
// decoy books, then the books rows, then the seeded contract users — in FK
// order (child content first, then books, then users). `user_reviews.book_id`
// FK-cascades from `books` and `user_reviews.user_id` FK-cascades from `users`,
// but the harness convention (mirrored from source_configs_contract_test.go) is
// to wipe the dependent table first so a future migration that drops the
// cascade does not silently leak.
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
			query: `DELETE FROM user_reviews
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{userReviewContractUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{userReviewContractBookTitlePattern, userReviewContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{userReviewContractUserDisplayNamePattern},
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

	// Per-user (Phase 5) seed: a primary user (userA) the CRUD/order/clamp
	// assertions are scoped to, and a second user (userB) that owns the decoy
	// and a same-book cross-user row to prove isolation.
	userA := createUserContentContractUser(t, database, userReviewContractUserADisplayName)
	userB := createUserContentContractUser(t, database, userReviewContractUserBDisplayName)

	// --- userID guard: a non-positive principal must fail fast before the DB. ---
	if _, err := repo.GetByBookID(ctx, 0, 1); err == nil {
		t.Fatalf("GetByBookID(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.Create(ctx, 0, &models.UserReview{BookID: 1, ReviewText: "x"}); err == nil {
		t.Fatalf("Create(userID=0) returned nil error, want positive-userID guard failure")
	}

	// --- Missing-row paths up front, scoped to userA. ---
	if got, err := repo.GetByBookID(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(missing) error = %v, want ErrNotFound (got review=%+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, userA, &models.UserReview{BookID: 9_999_999, ReviewText: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	// --- Non-contract decoy belongs to userB so List(userA) excluding it
	// proves per-user isolation, not just set membership. ---
	decoyBookID := createUserContentContractBook(t, database, userReviewContractDecoyBookTitle)
	decoy := &models.UserReview{BookID: decoyBookID, ReviewText: "decoy review"}
	if _, err := repo.Create(ctx, userB, decoy); err != nil {
		t.Fatalf("Create(userB decoy) returned error: %v", err)
	}

	// userA's List baseline must be 0 (fresh contract user, per-user scoped).
	_, baselineTotal, err := repo.List(ctx, userA, 1, 0)
	if err != nil {
		t.Fatalf("List(userA baseline) returned error: %v", err)
	}
	if baselineTotal != 0 {
		t.Fatalf("List(userA baseline) total = %d, want 0 (fresh per-user scope must not see userB's decoy)", baselineTotal)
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
	idAlpha, err := repo.Create(ctx, userA, alpha)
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
	gotAlpha, err := repo.GetByBookID(ctx, userA, bookAlphaID)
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
	if _, err := repo.Create(ctx, userA, beta); err != nil {
		t.Fatalf("Create(beta) returned error: %v", err)
	}
	assertUserReviewContainsSpoilersOnDisk(t, database, beta.ID, int64(0))
	gotBeta, err := repo.GetByBookID(ctx, userA, bookBetaID)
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
	if _, err := repo.Create(ctx, userA, longReview); err != nil {
		t.Fatalf("Create(long) returned error: %v", err)
	}
	gotLong, err := repo.GetByBookID(ctx, userA, bookLongID)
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
	if _, err := repo.Create(ctx, userA, emptyReview); err != nil {
		t.Fatalf("Create(empty) returned error: %v", err)
	}
	gotEmpty, err := repo.GetByBookID(ctx, userA, bookEmptyID)
	if err != nil {
		t.Fatalf("GetByBookID(empty) returned error: %v", err)
	}
	if gotEmpty.ReviewText != "" {
		t.Fatalf("Empty review text round-trip mismatch: got %q, want %q", gotEmpty.ReviewText, "")
	}

	// --- Composite uniqueness: the SAME user creating a second row for the
	// same book fails on UNIQUE(user_id, book_id); `ID` stays zero. ---
	collider := &models.UserReview{BookID: bookAlphaID, ReviewText: "second alpha"}
	if _, err := repo.Create(ctx, userA, collider); err == nil {
		t.Fatalf("Create(userA collider) returned nil error, want UNIQUE(user_id, book_id) failure")
	}
	if collider.ID != 0 {
		t.Fatalf("Create(userA collider) populated ID=%d after error; want 0", collider.ID)
	}

	// --- Cross-user isolation headline: a DIFFERENT user creating a row for
	// the SAME book SUCCEEDS, and each user reads their own value back. ---
	bSharedAlpha := &models.UserReview{BookID: bookAlphaID, ReviewText: "userB take on alpha", ContainsSpoilers: true}
	if _, err := repo.Create(ctx, userB, bSharedAlpha); err != nil {
		t.Fatalf("Create(userB same book as userA) returned error: %v, want success (composite uniqueness must allow a second owner)", err)
	}
	gotAForShared, err := repo.GetByBookID(ctx, userA, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(userA shared book) returned error: %v", err)
	}
	if gotAForShared.ReviewText != "alpha review with spoilers" {
		t.Fatalf("GetByBookID(userA shared book) text = %q, want userA's own value", gotAForShared.ReviewText)
	}
	gotBForShared, err := repo.GetByBookID(ctx, userB, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(userB shared book) returned error: %v", err)
	}
	if gotBForShared.ReviewText != "userB take on alpha" {
		t.Fatalf("GetByBookID(userB shared book) text = %q, want userB's own value", gotBForShared.ReviewText)
	}
	if gotAForShared.ID == gotBForShared.ID {
		t.Fatalf("userA and userB share review row id %d for the same book; want distinct per-user rows", gotAForShared.ID)
	}

	// --- Update happy path: force deterministic past created_at/updated_at,
	// flip ContainsSpoilers from true → false on alpha, and verify
	// updated_at advances past created_at. Raw probe pins the new on-disk
	// 0 byte.
	forceUserReviewTimestamps(t, database, userA, bookAlphaID, userReviewForcedAlphaMillis, userReviewForcedAlphaMillis)
	// Sync the in-memory model to the forced on-disk created_at so the
	// post-Update field-for-field assert via assertUserReviewFields (which
	// compares CreatedAt/UpdatedAt by UnixMilli) lines up. Update will set
	// UpdatedAt = models.Now() on the caller's struct, matching the
	// on-disk updated_at after the UPDATE statement.
	alpha.CreatedAt = models.FromUnixMilli(userReviewForcedAlphaMillis)
	alpha.ReviewText = "alpha review, spoilers removed"
	alpha.ContainsSpoilers = false
	if err := repo.Update(ctx, userA, alpha); err != nil {
		t.Fatalf("Update(alpha) returned error: %v", err)
	}
	gotAlphaAfter, err := repo.GetByBookID(ctx, userA, bookAlphaID)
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
	// Update on userA must not touch userB's row for the same book.
	gotBForShared, err = repo.GetByBookID(ctx, userB, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(userB shared book after userA update) returned error: %v", err)
	}
	if gotBForShared.ReviewText != "userB take on alpha" || !gotBForShared.ContainsSpoilers {
		t.Fatalf("Update(userA) leaked into userB row: %+v", gotBForShared)
	}

	// --- List(userA) per-user total + ORDER BY created_at DESC with the
	// deterministic past injector. userA owns alpha, beta, long, empty,
	// gamma — five rows.
	gamma := &models.UserReview{BookID: bookGammaID, ReviewText: "gamma review"}
	if _, err := repo.Create(ctx, userA, gamma); err != nil {
		t.Fatalf("Create(gamma) returned error: %v", err)
	}
	forceUserReviewTimestamps(t, database, userA, bookAlphaID, userReviewForcedAlphaMillis, userReviewForcedAlphaMillis)
	forceUserReviewTimestamps(t, database, userA, bookBetaID, userReviewForcedBetaMillis, userReviewForcedBetaMillis)
	forceUserReviewTimestamps(t, database, userA, bookGammaID, userReviewForcedGammaMillis, userReviewForcedGammaMillis)

	listed, total, err := repo.List(ctx, userA, 20, 0)
	if err != nil {
		t.Fatalf("List(userA, 20, 0) returned error: %v", err)
	}
	// userA owns exactly five rows: alpha + beta + long + empty + gamma.
	if total != baselineTotal+5 {
		t.Fatalf("List(userA, 20, 0) total = %d, want %d (baseline=%d + 5 contract rows)", total, baselineTotal+5, baselineTotal)
	}
	if len(listed) != 5 {
		t.Fatalf("List(userA, 20, 0) len = %d, want 5 (per-user scope)", len(listed))
	}
	// Per-user isolation: userA's list must NOT contain userB's decoy book.
	if userReviewListContainsBookID(listed, decoyBookID) {
		t.Fatalf("List(userA, 20, 0) leaked userB decoy book_id %d into userA's results", decoyBookID)
	}
	// The 3 forced rows have the most predictable order. Filter to just
	// those three and assert their ORDER BY contract.
	forcedOrder := filterUserReviewContractRows(listed, map[int64]bool{
		bookAlphaID: true,
		bookBetaID:  true,
		bookGammaID: true,
	})
	if len(forcedOrder) != 3 {
		t.Fatalf("List(userA, 20, 0) forced-row contract rows len = %d, want 3", len(forcedOrder))
	}
	if forcedOrder[0].BookID != bookGammaID || forcedOrder[1].BookID != bookBetaID || forcedOrder[2].BookID != bookAlphaID {
		t.Fatalf("List(userA, 20, 0) ORDER BY created_at DESC violated; got forced bookIDs [%d, %d, %d], want [%d, %d, %d]",
			forcedOrder[0].BookID, forcedOrder[1].BookID, forcedOrder[2].BookID,
			bookGammaID, bookBetaID, bookAlphaID)
	}

	// Symmetric isolation: userB's list contains its decoy + its shared-alpha
	// row, and excludes userA's beta/gamma rows.
	listedB, totalB, err := repo.List(ctx, userB, 20, 0)
	if err != nil {
		t.Fatalf("List(userB, 20, 0) returned error: %v", err)
	}
	if totalB != 2 {
		t.Fatalf("List(userB, 20, 0) total = %d, want 2 (decoy + shared alpha)", totalB)
	}
	if !userReviewListContainsBookID(listedB, decoyBookID) {
		t.Fatalf("List(userB, 20, 0) missing userB's own decoy book_id %d", decoyBookID)
	}
	if userReviewListContainsBookID(listedB, bookBetaID) || userReviewListContainsBookID(listedB, bookGammaID) {
		t.Fatalf("List(userB, 20, 0) leaked userA's beta/gamma rows: %+v", listedB)
	}

	// --- List clamp coverage scoped to userA. ---
	if _, totalNegLimit, err := repo.List(ctx, userA, -1, 0); err != nil {
		t.Fatalf("List(userA, -1, 0) returned error: %v", err)
	} else if totalNegLimit != baselineTotal+5 {
		t.Fatalf("List(userA, -1, 0) total = %d, want %d", totalNegLimit, baselineTotal+5)
	}
	if got, _, err := repo.List(ctx, userA, 2000, 0); err != nil {
		t.Fatalf("List(userA, 2000, 0) returned error: %v", err)
	} else if len(got) > 1000 {
		t.Fatalf("List(userA, 2000, 0) len = %d, want <= 1000 (limit clamp)", len(got))
	}
	if got, _, err := repo.List(ctx, userA, 20, -5); err != nil {
		t.Fatalf("List(userA, 20, -5) returned error: %v", err)
	} else if len(got) == 0 {
		t.Fatalf("List(userA, 20, -5) len = 0, want > 0 (negative offset must clamp to 0)")
	}

	// --- Cross-user negative paths: userA cannot see/delete a book only
	// reviewed by userB (the decoy book). ---
	if got, err := repo.GetByBookID(ctx, userA, decoyBookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(userA, userB-only book) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, decoyBookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(userA, userB-only book) error = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetByBookID(ctx, userB, decoyBookID); err != nil {
		t.Fatalf("GetByBookID(userB decoy after userA failed delete) returned error: %v, want intact row", err)
	}

	// --- Delete(userA, sharedBook) leaves userB's row for that book intact. ---
	if err := repo.Delete(ctx, userA, bookAlphaID); err != nil {
		t.Fatalf("Delete(userA, shared alpha) returned error: %v", err)
	}
	if got, err := repo.GetByBookID(ctx, userA, bookAlphaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(userA shared alpha after delete) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if gotBStillThere, err := repo.GetByBookID(ctx, userB, bookAlphaID); err != nil {
		t.Fatalf("GetByBookID(userB shared alpha after userA delete) returned error: %v, want userB row intact", err)
	} else if gotBStillThere.ReviewText != "userB take on alpha" {
		t.Fatalf("Delete(userA shared) corrupted userB row: text = %q, want userB's value", gotBStillThere.ReviewText)
	}

	// --- Delete happy path + Delete(missing) → ErrNotFound. ---
	if err := repo.Delete(ctx, userA, bookGammaID); err != nil {
		t.Fatalf("Delete(gamma) returned error: %v", err)
	}
	if got, err := repo.GetByBookID(ctx, userA, bookGammaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(gamma after delete) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, bookGammaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(gamma) second call = %v, want ErrNotFound", err)
	}
}

// forceUserReviewTimestamps rewrites the user_reviews created_at /
// updated_at for a given (user_id, book_id) row via raw SQL. Matches the
// deterministic past-`created_at` injector pattern from
// forceSourceConfigTimestamps so update-advances-updated_at assertions
// can use exact `.After` comparisons regardless of wall-clock resolution.
// Scoping by user_id (Phase 5) is required because a book may now carry one
// row per user, so a book_id-only UPDATE could hit more than one row.
func forceUserReviewTimestamps(t *testing.T, database *DB, userID, bookID, createdAt, updatedAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE user_reviews SET created_at = ?, updated_at = ? WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamps, user id, and book id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, createdAt, updatedAt, userID, bookID)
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

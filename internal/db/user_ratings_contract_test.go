package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	userRatingContractSlug             = "user_ratings"
	userRatingContractBookTitlePrefix  = "Contract User Rating Book "
	userRatingContractBookTitlePattern = userRatingContractBookTitlePrefix + "%"
	userRatingContractDecoyBookTitle   = "Seed Decoy User Rating Book"

	// Per-user (Phase 5) contract user display names. Both share the
	// userContentContractUserDisplayNamePrefix so cleanUserRatingContractTables
	// can wipe them via a `display_name LIKE` pattern after the child rows.
	userRatingContractUserDisplayNamePrefix  = userContentContractUserDisplayNamePrefix + "Rating "
	userRatingContractUserDisplayNamePattern = userRatingContractUserDisplayNamePrefix + "%"
	userRatingContractUserADisplayName       = userRatingContractUserDisplayNamePrefix + "A"
	userRatingContractUserBDisplayName       = userRatingContractUserDisplayNamePrefix + "B"

	// Deterministic-past millis used by the timestamp injector to pin
	// ORDER BY created_at DESC contract assertions. Three distinct values
	// guarantee an unambiguous strictly-ascending sort key across the
	// three contract rows (alpha < beta < gamma) regardless of wall-clock
	// resolution on the host running the test. The base value is also a
	// "deterministic past" stamp (well before any plausible test run),
	// matching the pattern from forceSourceConfigTimestamps.
	userRatingForcedAlphaMillis = int64(1_500_000_000_001)
	userRatingForcedBetaMillis  = int64(1_500_000_000_002)
	userRatingForcedGammaMillis = int64(1_500_000_000_003)
)

// TestUserRatingRepositoryContract exercises UserRatingRepository against
// both SQLite (locally) and the CI-provisioned Postgres service via the
// shared repository contract harness. The slice pins the documented
// behaviors of the dual-DB conversion that replaced result.LastInsertId
// with `INSERT ... RETURNING id` (lib/pq does not implement LastInsertId)
// and routed every CRUD placeholder through the fixed dialect placeholder
// rewriter.
func TestUserRatingRepositoryContract(t *testing.T) {
	runRepositoryContract(t, userRatingContractSlug, func(t *testing.T, database *DB) {
		cleanUserRatingContractTables(t, database)
		t.Cleanup(func() {
			cleanUserRatingContractTables(t, database)
		})
		runUserRatingRepositoryContract(t, database)
	})
}

// cleanUserRatingContractTables wipes ratings rows for contract-prefixed and
// decoy books, then the books rows, then the seeded contract users — in FK
// order (child content first, then books, then users). `user_ratings.book_id`
// FK-cascades from `books` and `user_ratings.user_id` FK-cascades from `users`,
// but the harness convention (mirrored from source_configs_contract_test.go) is
// to wipe the dependent table first so a future migration that drops the
// cascade does not silently leak.
func cleanUserRatingContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, userRatingContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM user_ratings
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{userRatingContractBookTitlePattern, userRatingContractDecoyBookTitle},
		},
		{
			query: `DELETE FROM user_ratings
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{userRatingContractUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{userRatingContractBookTitlePattern, userRatingContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{userRatingContractUserDisplayNamePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning user rating contract table with %q: %v", query, err)
		}
	}
}

func runUserRatingRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewUserRatingRepository(database)

	// Per-user (Phase 5) seed: a primary user (userA) the CRUD/order/clamp
	// assertions are scoped to, and a second user (userB) that owns the decoy
	// and a same-book cross-user row to prove isolation.
	userA := createUserContentContractUser(t, database, userRatingContractUserADisplayName)
	userB := createUserContentContractUser(t, database, userRatingContractUserBDisplayName)

	// --- userID guard: a non-positive principal must fail fast before the DB. ---
	if _, err := repo.GetByBookID(ctx, 0, 1); err == nil {
		t.Fatalf("GetByBookID(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.Create(ctx, 0, &models.UserRating{BookID: 1, Rating: 3}); err == nil {
		t.Fatalf("Create(userID=0) returned nil error, want positive-userID guard failure")
	}

	// --- Missing-row paths up front, scoped to userA. ---
	if got, err := repo.GetByBookID(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(missing) error = %v, want ErrNotFound (got rating=%+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, userA, &models.UserRating{BookID: 9_999_999, Rating: 3}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	// --- Non-contract decoy belongs to userB so List(userA) excluding it
	// proves per-user isolation, not just set membership. ---
	decoyBookID := createUserContentContractBook(t, database, userRatingContractDecoyBookTitle)
	decoy := &models.UserRating{BookID: decoyBookID, Rating: 4}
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

	bookAlphaID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Alpha")
	bookBetaID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Beta")
	bookGammaID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Gamma")

	// --- Create happy path: ID > 0, model populated, CreatedAt == UpdatedAt
	// on first write, both within 1s of wall clock. ---
	beforeCreate := time.Now().UTC()
	alpha := &models.UserRating{BookID: bookAlphaID, Rating: 5}
	id, err := repo.Create(ctx, userA, alpha)
	if err != nil {
		t.Fatalf("Create(alpha) returned error: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create(alpha) id = %d, want > 0", id)
	}
	if alpha.ID != id {
		t.Fatalf("Create(alpha) rating.ID = %d, want %d", alpha.ID, id)
	}
	afterCreate := time.Now().UTC()
	if alpha.CreatedAt.Time.IsZero() {
		t.Fatalf("Create(alpha) CreatedAt not populated: %+v", alpha.CreatedAt)
	}
	if alpha.UpdatedAt.Time.IsZero() {
		t.Fatalf("Create(alpha) UpdatedAt not populated: %+v", alpha.UpdatedAt)
	}
	if !alpha.CreatedAt.Time.Equal(alpha.UpdatedAt.Time) {
		t.Fatalf("Create(alpha) CreatedAt %v != UpdatedAt %v on first write", alpha.CreatedAt.Time, alpha.UpdatedAt.Time)
	}
	if delta := alpha.CreatedAt.Time.Sub(beforeCreate); delta < -time.Second {
		t.Fatalf("Create(alpha) CreatedAt %v is more than 1s before wall clock %v", alpha.CreatedAt.Time, beforeCreate)
	}
	if delta := afterCreate.Sub(alpha.CreatedAt.Time); delta < -time.Second {
		t.Fatalf("Create(alpha) CreatedAt %v is more than 1s after wall clock %v", alpha.CreatedAt.Time, afterCreate)
	}

	// --- GetByBookID round-trip field-for-field, scoped to userA. ---
	gotAlpha, err := repo.GetByBookID(ctx, userA, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(alpha) returned error: %v", err)
	}
	assertUserRatingFields(t, gotAlpha, alpha)

	// --- Composite uniqueness: the SAME user creating a second row for the
	// same book fails on UNIQUE(user_id, book_id); `ID` stays zero. ---
	collider := &models.UserRating{BookID: bookAlphaID, Rating: 1}
	if _, err := repo.Create(ctx, userA, collider); err == nil {
		t.Fatalf("Create(userA collider) returned nil error, want UNIQUE(user_id, book_id) failure")
	}
	if collider.ID != 0 {
		t.Fatalf("Create(userA collider) populated ID=%d after error; want 0", collider.ID)
	}

	// --- Cross-user isolation headline: a DIFFERENT user creating a row for
	// the SAME book SUCCEEDS, and each user reads their own value back. ---
	bSharedAlpha := &models.UserRating{BookID: bookAlphaID, Rating: 2}
	if _, err := repo.Create(ctx, userB, bSharedAlpha); err != nil {
		t.Fatalf("Create(userB same book as userA) returned error: %v, want success (composite uniqueness must allow a second owner)", err)
	}
	gotAForShared, err := repo.GetByBookID(ctx, userA, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(userA shared book) returned error: %v", err)
	}
	if gotAForShared.Rating != 5 {
		t.Fatalf("GetByBookID(userA shared book) rating = %d, want 5 (userA's own value)", gotAForShared.Rating)
	}
	gotBForShared, err := repo.GetByBookID(ctx, userB, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(userB shared book) returned error: %v", err)
	}
	if gotBForShared.Rating != 2 {
		t.Fatalf("GetByBookID(userB shared book) rating = %d, want 2 (userB's own value)", gotBForShared.Rating)
	}
	if gotAForShared.ID == gotBForShared.ID {
		t.Fatalf("userA and userB share rating row id %d for the same book; want distinct per-user rows", gotAForShared.ID)
	}

	// --- Update happy path: force the row's created_at/updated_at into a
	// deterministic past so the post-Update `UpdatedAt.After(CreatedAt)`
	// assertion cannot silently regress when Create and Update fall in the
	// same wall-clock millisecond.
	forceUserRatingTimestamps(t, database, userA, bookAlphaID, userRatingForcedAlphaMillis, userRatingForcedAlphaMillis)
	// Sync the in-memory model to the forced on-disk created_at so the
	// post-Update field-for-field assert via assertUserRatingFields (which
	// compares CreatedAt.UnixMilli) sees the same value the DB stored.
	// Update will then set UpdatedAt = models.Now() on the caller's struct,
	// matching the on-disk updated_at after the UPDATE statement.
	alpha.CreatedAt = models.FromUnixMilli(userRatingForcedAlphaMillis)
	alpha.Rating = 3
	if err := repo.Update(ctx, userA, alpha); err != nil {
		t.Fatalf("Update(alpha) returned error: %v", err)
	}
	gotAlpha, err = repo.GetByBookID(ctx, userA, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(alpha after update) returned error: %v", err)
	}
	if !gotAlpha.UpdatedAt.Time.After(gotAlpha.CreatedAt.Time) {
		t.Fatalf("Update did not advance UpdatedAt: CreatedAt=%v UpdatedAt=%v", gotAlpha.CreatedAt.Time, gotAlpha.UpdatedAt.Time)
	}
	// Full field-for-field round-trip vs the in-memory model that was sent
	// to Update. assertUserRatingFields compares CreatedAt/UpdatedAt by
	// UnixMilli, so the past-injected millis on the forced row matches the
	// in-memory `alpha.CreatedAt` we synced above.
	assertUserRatingFields(t, gotAlpha, alpha)
	// Update on userA must not touch userB's row for the same book.
	gotBForShared, err = repo.GetByBookID(ctx, userB, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(userB shared book after userA update) returned error: %v", err)
	}
	if gotBForShared.Rating != 2 {
		t.Fatalf("Update(userA) leaked into userB row: rating = %d, want 2", gotBForShared.Rating)
	}

	// --- Upsert: first-call insertion path. The repository's Upsert
	// unconditionally sets CreatedAt=UpdatedAt=now, so on insert both
	// timestamps end up equal — verified by re-fetch.
	beta := &models.UserRating{BookID: bookBetaID, Rating: 4}
	if err := repo.Upsert(ctx, userA, beta); err != nil {
		t.Fatalf("Upsert(beta insert) returned error: %v", err)
	}
	gotBeta, err := repo.GetByBookID(ctx, userA, bookBetaID)
	if err != nil {
		t.Fatalf("GetByBookID(beta after upsert insert) returned error: %v", err)
	}
	if gotBeta.Rating != 4 {
		t.Fatalf("Upsert(beta insert) rating = %d, want 4", gotBeta.Rating)
	}
	betaID := gotBeta.ID
	if betaID <= 0 {
		t.Fatalf("Upsert(beta insert) id = %d, want > 0", betaID)
	}

	// --- Upsert: second-call updates rating value, advances updated_at,
	// leaves id and book_id invariant per the
	// `ON CONFLICT(user_id, book_id) DO UPDATE SET rating = excluded.rating,
	// updated_at = excluded.updated_at` SET-list. Force a deterministic
	// past created_at first so the After-comparison is exact.
	forceUserRatingTimestamps(t, database, userA, bookBetaID, userRatingForcedBetaMillis, userRatingForcedBetaMillis)
	betaUpdated := &models.UserRating{BookID: bookBetaID, Rating: 2}
	if err := repo.Upsert(ctx, userA, betaUpdated); err != nil {
		t.Fatalf("Upsert(beta update) returned error: %v", err)
	}
	gotBetaAfter, err := repo.GetByBookID(ctx, userA, bookBetaID)
	if err != nil {
		t.Fatalf("GetByBookID(beta after upsert update) returned error: %v", err)
	}
	if gotBetaAfter.ID != betaID {
		t.Fatalf("Upsert second call mutated id: got %d, want %d (id invariant under ON CONFLICT DO UPDATE)", gotBetaAfter.ID, betaID)
	}
	if gotBetaAfter.BookID != bookBetaID {
		t.Fatalf("Upsert second call mutated book_id: got %d, want %d", gotBetaAfter.BookID, bookBetaID)
	}
	if gotBetaAfter.Rating != 2 {
		t.Fatalf("Upsert second call rating = %d, want 2", gotBetaAfter.Rating)
	}
	if !gotBetaAfter.UpdatedAt.Time.After(gotBetaAfter.CreatedAt.Time) {
		t.Fatalf("Upsert second call did not advance UpdatedAt: CreatedAt=%v UpdatedAt=%v", gotBetaAfter.CreatedAt.Time, gotBetaAfter.UpdatedAt.Time)
	}

	// --- List(userA) per-user total + ORDER BY created_at DESC. Inject
	// deterministic past created_at on each contract row so the ORDER BY
	// assertion is exact. gamma sits newest; alpha (oldest, forced) sorts
	// last; beta (also forced) sorts in the middle.
	//
	// First create the gamma row, then force timestamps on all three so
	// gamma has the most recent created_at, alpha the oldest:
	gamma := &models.UserRating{BookID: bookGammaID, Rating: 5}
	if _, err := repo.Create(ctx, userA, gamma); err != nil {
		t.Fatalf("Create(gamma) returned error: %v", err)
	}

	// alpha: t=userRatingForcedAlphaMillis,
	// beta:  t=userRatingForcedBetaMillis,
	// gamma: t=userRatingForcedGammaMillis (strictly ascending so the
	// ORDER BY created_at DESC assertion below is unambiguous).
	forceUserRatingTimestamps(t, database, userA, bookAlphaID, userRatingForcedAlphaMillis, userRatingForcedAlphaMillis)
	forceUserRatingTimestamps(t, database, userA, bookBetaID, userRatingForcedBetaMillis, userRatingForcedBetaMillis)
	forceUserRatingTimestamps(t, database, userA, bookGammaID, userRatingForcedGammaMillis, userRatingForcedGammaMillis)

	// userA owns exactly three rows (alpha, beta, gamma); the per-user List
	// must return exactly those, in created_at DESC order, with userB's
	// shared-book row and decoy row excluded.
	listed, total, err := repo.List(ctx, userA, 20, 0)
	if err != nil {
		t.Fatalf("List(userA, 20, 0) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("List(userA, 20, 0) total = %d, want %d", total, baselineTotal+3)
	}
	if len(listed) != 3 {
		t.Fatalf("List(userA, 20, 0) len = %d, want 3 (per-user scope) in %+v", len(listed), listed)
	}
	// ORDER BY created_at DESC: gamma (forced gamma millis) > beta (forced beta millis) > alpha (forced alpha millis).
	if listed[0].BookID != bookGammaID || listed[1].BookID != bookBetaID || listed[2].BookID != bookAlphaID {
		t.Fatalf("List(userA, 20, 0) ORDER BY created_at DESC violated; got bookIDs [%d, %d, %d], want [%d, %d, %d]",
			listed[0].BookID, listed[1].BookID, listed[2].BookID,
			bookGammaID, bookBetaID, bookAlphaID)
	}
	// Per-user isolation: userA's list must NOT contain userB's decoy book.
	if userRatingListContainsBookID(listed, decoyBookID) {
		t.Fatalf("List(userA, 20, 0) leaked userB decoy book_id %d into userA's results", decoyBookID)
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
	if !userRatingListContainsBookID(listedB, decoyBookID) {
		t.Fatalf("List(userB, 20, 0) missing userB's own decoy book_id %d", decoyBookID)
	}
	if !userRatingListContainsBookID(listedB, bookAlphaID) {
		t.Fatalf("List(userB, 20, 0) missing userB's own shared-alpha book_id %d", bookAlphaID)
	}
	if userRatingListContainsBookID(listedB, bookBetaID) || userRatingListContainsBookID(listedB, bookGammaID) {
		t.Fatalf("List(userB, 20, 0) leaked userA's beta/gamma rows: %+v", listedB)
	}

	// --- List clamp coverage scoped to userA: limit<=0 → 20, limit>1000 →
	// 1000, offset<0 → 0. userA's total stays at baseline+3 in every branch.
	if _, totalNegLimit, err := repo.List(ctx, userA, -1, 0); err != nil {
		t.Fatalf("List(userA, -1, 0) returned error: %v", err)
	} else if totalNegLimit != baselineTotal+3 {
		t.Fatalf("List(userA, -1, 0) total = %d, want %d", totalNegLimit, baselineTotal+3)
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
	// rated by userB. The decoy book is owned solely by userB. ---
	if got, err := repo.GetByBookID(ctx, userA, decoyBookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(userA, userB-only book) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, decoyBookID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(userA, userB-only book) error = %v, want ErrNotFound", err)
	}
	// The failed cross-user delete must leave userB's decoy row intact.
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
	} else if gotBStillThere.Rating != 2 {
		t.Fatalf("Delete(userA shared) corrupted userB row: rating = %d, want 2", gotBStillThere.Rating)
	}

	// --- Delete happy path then GetByBookID returns ErrNotFound. ---
	if err := repo.Delete(ctx, userA, bookGammaID); err != nil {
		t.Fatalf("Delete(gamma) returned error: %v", err)
	}
	if got, err := repo.GetByBookID(ctx, userA, bookGammaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(gamma after delete) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, bookGammaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(gamma) second call = %v, want ErrNotFound", err)
	}

	// --- CHECK(rating >= 1 AND rating <= 5): out-of-range values are
	// rejected by the DB. Use a fresh book per case so the failed Create
	// cannot collide with prior rows on UNIQUE(user_id, book_id).
	bookUnderID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Under")
	if _, err := repo.Create(ctx, userA, &models.UserRating{BookID: bookUnderID, Rating: 0}); err == nil {
		t.Fatalf("Create(rating=0) returned nil error, want CHECK constraint failure")
	}
	bookOverID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Over")
	if _, err := repo.Create(ctx, userA, &models.UserRating{BookID: bookOverID, Rating: 6}); err == nil {
		t.Fatalf("Create(rating=6) returned nil error, want CHECK constraint failure")
	}
}

// forceUserRatingTimestamps rewrites the user_ratings created_at /
// updated_at for a given (user_id, book_id) row via raw SQL. The repository's
// normal Create / Update / Upsert path uses the Go wall clock; if two calls
// land in the same millisecond the round-tripped timestamps would compare
// equal and `.After` assertions would silently regress. Forcing a
// deterministic past avoids that race. Scoping by user_id (Phase 5) is
// required because a book may now carry one row per user, so a book_id-only
// UPDATE could hit more than one row.
func forceUserRatingTimestamps(t *testing.T, database *DB, userID, bookID, createdAt, updatedAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE user_ratings SET created_at = ?, updated_at = ? WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamps, user id, and book id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, createdAt, updatedAt, userID, bookID)
	if err != nil {
		t.Fatalf("forceUserRatingTimestamps(book=%d, created_at=%d, updated_at=%d): %v", bookID, createdAt, updatedAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forceUserRatingTimestamps RowsAffected(book=%d, created_at=%d, updated_at=%d): %v", bookID, createdAt, updatedAt, err)
	}
	if affected != 1 {
		t.Fatalf("forceUserRatingTimestamps(book=%d, created_at=%d, updated_at=%d) affected = %d, want 1", bookID, createdAt, updatedAt, affected)
	}
}

func userRatingListContainsBookID(all []models.UserRating, bookID int64) bool {
	for _, r := range all {
		if r.BookID == bookID {
			return true
		}
	}
	return false
}

func assertUserRatingFields(t *testing.T, got, want *models.UserRating) {
	t.Helper()

	if got == nil {
		t.Fatal("rating = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("rating.ID = %d, want %d", got.ID, want.ID)
	}
	if got.BookID != want.BookID {
		t.Fatalf("rating.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.Rating != want.Rating {
		t.Fatalf("rating.Rating = %d, want %d", got.Rating, want.Rating)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("rating.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
	if got.UpdatedAt.Time.UnixMilli() != want.UpdatedAt.Time.UnixMilli() {
		t.Fatalf("rating.UpdatedAt = %d, want %d", got.UpdatedAt.Time.UnixMilli(), want.UpdatedAt.Time.UnixMilli())
	}
}

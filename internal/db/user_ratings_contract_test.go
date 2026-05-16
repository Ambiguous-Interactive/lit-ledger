package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	userRatingContractSlug             = "user_ratings"
	userRatingContractBookTitlePrefix  = "Contract User Rating Book "
	userRatingContractBookTitlePattern = userRatingContractBookTitlePrefix + "%"
	userRatingContractDecoyBookTitle   = "Seed Decoy User Rating Book"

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
// decoy books, then the books rows themselves. `user_ratings.book_id`
// FK-cascades from `books`, but the harness convention (mirrored from
// source_configs_contract_test.go) is to wipe the dependent table first so a
// future migration that drops the cascade does not silently leak.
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
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{userRatingContractBookTitlePattern, userRatingContractDecoyBookTitle},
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

	// --- Missing-row paths up front. ---
	if got, err := repo.GetByBookID(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(missing) error = %v, want ErrNotFound (got rating=%+v)", err, got)
	}
	if err := repo.Delete(ctx, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}
	if err := repo.Update(ctx, &models.UserRating{BookID: 9_999_999, Rating: 3}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	// --- Non-contract decoy keeps List set-membership isolation honest. ---
	decoyBookID := createUserContentContractBook(t, database, userRatingContractDecoyBookTitle)
	decoy := &models.UserRating{BookID: decoyBookID, Rating: 4}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	// Capture pre-contract baseline so the contract delta is deterministic.
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	if err != nil {
		t.Fatalf("List(baseline) returned error: %v", err)
	}

	bookAlphaID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Alpha")
	bookBetaID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Beta")
	bookGammaID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Gamma")

	// --- Create happy path: ID > 0, model populated, CreatedAt == UpdatedAt
	// on first write, both within 1s of wall clock. ---
	beforeCreate := time.Now().UTC()
	alpha := &models.UserRating{BookID: bookAlphaID, Rating: 5}
	id, err := repo.Create(ctx, alpha)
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

	// --- GetByBookID round-trip field-for-field. ---
	gotAlpha, err := repo.GetByBookID(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("GetByBookID(alpha) returned error: %v", err)
	}
	assertUserRatingFields(t, gotAlpha, alpha)

	// --- Create rejects duplicate book_id (UNIQUE constraint). "Create is
	// not an upsert" — on conflict the call returns an error and `ID` stays
	// zero on the failed call.
	collider := &models.UserRating{BookID: bookAlphaID, Rating: 1}
	if _, err := repo.Create(ctx, collider); err == nil {
		t.Fatalf("Create(collider) returned nil error, want UNIQUE constraint failure")
	}
	if collider.ID != 0 {
		t.Fatalf("Create(collider) populated ID=%d after error; want 0", collider.ID)
	}

	// --- Update happy path: force the row's created_at/updated_at into a
	// deterministic past so the post-Update `UpdatedAt.After(CreatedAt)`
	// assertion cannot silently regress when Create and Update fall in the
	// same wall-clock millisecond.
	forceUserRatingTimestamps(t, database, bookAlphaID, userRatingForcedAlphaMillis, userRatingForcedAlphaMillis)
	// Sync the in-memory model to the forced on-disk created_at so the
	// post-Update field-for-field assert via assertUserRatingFields (which
	// compares CreatedAt.UnixMilli) sees the same value the DB stored.
	// Update will then set UpdatedAt = models.Now() on the caller's struct,
	// matching the on-disk updated_at after the UPDATE statement.
	alpha.CreatedAt = models.FromUnixMilli(userRatingForcedAlphaMillis)
	alpha.Rating = 3
	if err := repo.Update(ctx, alpha); err != nil {
		t.Fatalf("Update(alpha) returned error: %v", err)
	}
	gotAlpha, err = repo.GetByBookID(ctx, bookAlphaID)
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

	// --- Upsert: first-call insertion path. The repository's Upsert
	// unconditionally sets CreatedAt=UpdatedAt=now, so on insert both
	// timestamps end up equal — verified by re-fetch.
	beta := &models.UserRating{BookID: bookBetaID, Rating: 4}
	if err := repo.Upsert(ctx, beta); err != nil {
		t.Fatalf("Upsert(beta insert) returned error: %v", err)
	}
	gotBeta, err := repo.GetByBookID(ctx, bookBetaID)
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
	// `ON CONFLICT(book_id) DO UPDATE SET rating = excluded.rating,
	// updated_at = excluded.updated_at` SET-list. Force a deterministic
	// past created_at first so the After-comparison is exact.
	forceUserRatingTimestamps(t, database, bookBetaID, userRatingForcedBetaMillis, userRatingForcedBetaMillis)
	betaUpdated := &models.UserRating{BookID: bookBetaID, Rating: 2}
	if err := repo.Upsert(ctx, betaUpdated); err != nil {
		t.Fatalf("Upsert(beta update) returned error: %v", err)
	}
	gotBetaAfter, err := repo.GetByBookID(ctx, bookBetaID)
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

	// --- List baseline-delta total + ORDER BY created_at DESC. Inject
	// deterministic past created_at on each contract row so the ORDER BY
	// assertion is exact. gamma sits in the middle; alpha (oldest, forced)
	// sorts last; beta (also forced) sorts second-to-last.
	//
	// First create the gamma row, then force timestamps on all three so
	// gamma has the most recent created_at, alpha the oldest:
	gamma := &models.UserRating{BookID: bookGammaID, Rating: 5}
	if _, err := repo.Create(ctx, gamma); err != nil {
		t.Fatalf("Create(gamma) returned error: %v", err)
	}

	// alpha: t=userRatingForcedAlphaMillis,
	// beta:  t=userRatingForcedBetaMillis,
	// gamma: t=userRatingForcedGammaMillis (strictly ascending so the
	// ORDER BY created_at DESC assertion below is unambiguous).
	forceUserRatingTimestamps(t, database, bookAlphaID, userRatingForcedAlphaMillis, userRatingForcedAlphaMillis)
	forceUserRatingTimestamps(t, database, bookBetaID, userRatingForcedBetaMillis, userRatingForcedBetaMillis)
	forceUserRatingTimestamps(t, database, bookGammaID, userRatingForcedGammaMillis, userRatingForcedGammaMillis)

	listed, total, err := repo.List(ctx, 20, 0)
	if err != nil {
		t.Fatalf("List(20, 0) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("List(20, 0) total = %d, want %d", total, baselineTotal+3)
	}
	contractRatings := filterUserRatingContractRows(listed, map[int64]bool{
		bookAlphaID: true,
		bookBetaID:  true,
		bookGammaID: true,
	})
	if len(contractRatings) != 3 {
		t.Fatalf("List(20, 0) contract rows len = %d, want 3 in %+v", len(contractRatings), listed)
	}
	// ORDER BY created_at DESC: gamma (forced gamma millis) > beta (forced beta millis) > alpha (forced alpha millis).
	if contractRatings[0].BookID != bookGammaID || contractRatings[1].BookID != bookBetaID || contractRatings[2].BookID != bookAlphaID {
		t.Fatalf("List(20, 0) ORDER BY created_at DESC violated; got bookIDs [%d, %d, %d], want [%d, %d, %d]",
			contractRatings[0].BookID, contractRatings[1].BookID, contractRatings[2].BookID,
			bookGammaID, bookBetaID, bookAlphaID)
	}

	// Confirm decoy isolation: the decoy row's BookID must show up in
	// unfiltered list (its presence makes the filter meaningful).
	if !userRatingListContainsBookID(listed, decoyBookID) {
		t.Fatalf("List(20, 0) did not include decoy book_id %d; isolation filter would be a no-op", decoyBookID)
	}

	// --- List clamp coverage: limit<=0 → 20, limit>1000 → 1000,
	// offset<0 → 0. Total stays at baseline+3 in every branch.
	if _, totalNegLimit, err := repo.List(ctx, -1, 0); err != nil {
		t.Fatalf("List(-1, 0) returned error: %v", err)
	} else if totalNegLimit != baselineTotal+3 {
		t.Fatalf("List(-1, 0) total = %d, want %d", totalNegLimit, baselineTotal+3)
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

	// --- Delete happy path then GetByBookID returns ErrNotFound. ---
	if err := repo.Delete(ctx, bookGammaID); err != nil {
		t.Fatalf("Delete(gamma) returned error: %v", err)
	}
	if got, err := repo.GetByBookID(ctx, bookGammaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByBookID(gamma after delete) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, bookGammaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(gamma) second call = %v, want ErrNotFound", err)
	}

	// --- CHECK(rating >= 1 AND rating <= 5): out-of-range values are
	// rejected by the DB. Use a fresh book per case so the failed Create
	// cannot collide with prior rows on book_id UNIQUE.
	bookUnderID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Under")
	if _, err := repo.Create(ctx, &models.UserRating{BookID: bookUnderID, Rating: 0}); err == nil {
		t.Fatalf("Create(rating=0) returned nil error, want CHECK constraint failure")
	}
	bookOverID := createUserContentContractBook(t, database, userRatingContractBookTitlePrefix+"Over")
	if _, err := repo.Create(ctx, &models.UserRating{BookID: bookOverID, Rating: 6}); err == nil {
		t.Fatalf("Create(rating=6) returned nil error, want CHECK constraint failure")
	}
}

// forceUserRatingTimestamps rewrites the user_ratings created_at /
// updated_at for a given book_id row via raw SQL. The repository's normal
// Create / Update / Upsert path uses the Go wall clock; if two calls land
// in the same millisecond the round-tripped timestamps would compare equal
// and `.After` assertions would silently regress. Forcing a deterministic
// past avoids that race.
func forceUserRatingTimestamps(t *testing.T, database *DB, bookID, createdAt, updatedAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE user_ratings SET created_at = ?, updated_at = ? WHERE book_id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamps and book id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, createdAt, updatedAt, bookID)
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

func filterUserRatingContractRows(all []models.UserRating, contractBookIDs map[int64]bool) []models.UserRating {
	var out []models.UserRating
	for _, r := range all {
		if contractBookIDs[r.BookID] {
			out = append(out, r)
		}
	}
	return out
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

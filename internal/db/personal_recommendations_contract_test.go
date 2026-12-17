package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	personalRecommendationContractSlug               = "personal_recommendation"
	personalRecommendationContractBookTitlePrefix    = "Contract Personal Recommendation Book "
	personalRecommendationContractBookTitlePattern   = personalRecommendationContractBookTitlePrefix + "%"
	personalRecommendationContractContactNamePrefix  = "Contract Personal Recommendation Contact "
	personalRecommendationContractContactNamePattern = personalRecommendationContractContactNamePrefix + "%"
	personalRecommendationContractDecoyBookTitle     = "Seed Decoy Personal Recommendation Book"
	personalRecommendationContractDecoyContactName   = "Seed Decoy Personal Recommendation Contact"

	// Per-user (Phase 5) contract user display names. Both share the
	// userContentContractUserDisplayNamePrefix so
	// cleanPersonalRecommendationContractTables can wipe them via a
	// `display_name LIKE` pattern after the child rows.
	personalRecommendationContractUserDisplayNamePrefix  = userContentContractUserDisplayNamePrefix + "Personal Recommendation "
	personalRecommendationContractUserDisplayNamePattern = personalRecommendationContractUserDisplayNamePrefix + "%"
	personalRecommendationContractUserADisplayName       = personalRecommendationContractUserDisplayNamePrefix + "A"
	personalRecommendationContractUserBDisplayName       = personalRecommendationContractUserDisplayNamePrefix + "B"

	// Deterministic-past millis used by the timestamp injector to pin
	// ORDER BY created_at DESC contract assertions. Distinct values
	// guarantee an unambiguous strictly-ascending sort key across the
	// forced contract rows regardless of wall-clock resolution. The base
	// value is a "deterministic past" stamp, matching the pattern from
	// forceUserRatingTimestamps.
	personalRecommendationForcedAlphaOneMillis = int64(1_700_000_000_001)
	personalRecommendationForcedAlphaTwoMillis = int64(1_700_000_000_002)
	personalRecommendationForcedBetaMillis     = int64(1_700_000_000_003)
	personalRecommendationForcedGammaMillis    = int64(1_700_000_000_004)
)

// TestPersonalRecommendationRepositoryContract exercises
// PersonalRecommendationRepository against both SQLite (locally) and the
// CI-provisioned Postgres service via the shared repository contract harness.
// The slice pins the documented behaviors of the dual-DB conversion that
// replaced result.LastInsertId with `INSERT ... RETURNING id` (lib/pq does
// not implement LastInsertId) and routed every CRUD placeholder through the
// fixed dialect placeholder rewriter, plus the Phase 5 per-user scoping that
// made personal_recommendations carry a `user_id` column and the composite
// `UNIQUE(user_id, book_id, contact_id)`.
func TestPersonalRecommendationRepositoryContract(t *testing.T) {
	runRepositoryContract(t, personalRecommendationContractSlug, func(t *testing.T, database *DB) {
		cleanPersonalRecommendationContractTables(t, database)
		t.Cleanup(func() {
			cleanPersonalRecommendationContractTables(t, database)
		})
		runPersonalRecommendationRepositoryContract(t, database)
	})
}

// cleanPersonalRecommendationContractTables wipes personal_recommendations
// rows that reference contract-prefixed contacts OR contract-prefixed books
// (covers the decoy recommendation rooted at a contract-titled-only side) AND
// rows owned by the seeded contract users, then the contract contacts, then
// the contract books, then the seeded contract users — in FK order (child
// content first, then parents). The personal_recommendations FK declares
// ON DELETE CASCADE on every side, but the harness convention is to wipe the
// dependent table first so a future migration that drops the cascade does not
// silently leak.
// contacts and books are mutually independent parents of personal_recommendations, so the relative order between those two DELETEs is irrelevant.
func cleanPersonalRecommendationContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, personalRecommendationContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM personal_recommendations
				WHERE contact_id IN (SELECT id FROM contacts WHERE name LIKE ? OR name = ?)
				OR book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{
				personalRecommendationContractContactNamePattern,
				personalRecommendationContractDecoyContactName,
				personalRecommendationContractBookTitlePattern,
				personalRecommendationContractDecoyBookTitle,
			},
		},
		{
			query: `DELETE FROM personal_recommendations
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{personalRecommendationContractUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM contacts WHERE name LIKE ? OR name = ?",
			args:  []any{personalRecommendationContractContactNamePattern, personalRecommendationContractDecoyContactName},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{personalRecommendationContractBookTitlePattern, personalRecommendationContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{personalRecommendationContractUserDisplayNamePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning personal recommendation contract table with %q: %v", query, err)
		}
	}
}

func runPersonalRecommendationRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewPersonalRecommendationRepository(database)
	contactRepo := NewContactRepository(database)

	// Per-user (Phase 5) seed: a primary user (userA) the CRUD/order
	// assertions are scoped to, and a second user (userB) that owns the decoy
	// and a same-(book,contact) cross-user row to prove isolation.
	userA := createUserContentContractUser(t, database, personalRecommendationContractUserADisplayName)
	userB := createUserContentContractUser(t, database, personalRecommendationContractUserBDisplayName)

	// --- userID guard: a non-positive principal must fail fast before the DB
	// on EVERY method. ---
	if _, err := repo.Create(ctx, 0, &models.PersonalRecommendation{BookID: 1, ContactID: 1}); err == nil {
		t.Fatalf("Create(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.GetByID(ctx, 0, 1); err == nil {
		t.Fatalf("GetByID(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.ListByBookID(ctx, 0, 1); err == nil {
		t.Fatalf("ListByBookID(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.ListByContactID(ctx, 0, 1); err == nil {
		t.Fatalf("ListByContactID(userID=0) returned nil error, want positive-userID guard failure")
	}
	if err := repo.Delete(ctx, 0, 1); err == nil {
		t.Fatalf("Delete(userID=0) returned nil error, want positive-userID guard failure")
	}

	// --- Missing-row paths up front, scoped to userA. ---
	if got, err := repo.GetByID(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(missing) error = %v, want ErrNotFound (got rec=%+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, 9_999_999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrNotFound", err)
	}

	// --- Non-contract decoy belongs to userB so List(userA) excluding it
	// proves per-user isolation, not just set membership. ---
	decoyBookID := createUserContentContractBook(t, database, personalRecommendationContractDecoyBookTitle)
	decoyContact := &models.Contact{Name: personalRecommendationContractDecoyContactName}
	if _, err := contactRepo.Create(ctx, decoyContact); err != nil {
		t.Fatalf("Create(decoy contact) returned error: %v", err)
	}
	decoy := &models.PersonalRecommendation{
		BookID:    decoyBookID,
		ContactID: decoyContact.ID,
		Note:      "seed decoy note",
	}
	if _, err := repo.Create(ctx, userB, decoy); err != nil {
		t.Fatalf("Create(userB decoy) returned error: %v", err)
	}

	// userA's view of the decoy's book/contact must be empty (per-user scoped).
	if list, err := repo.ListByBookID(ctx, userA, decoyBookID); err != nil {
		t.Fatalf("ListByBookID(userA decoy book) returned error: %v", err)
	} else if len(list) != 0 {
		t.Fatalf("ListByBookID(userA decoy book) len = %d, want 0 (fresh per-user scope must not see userB's decoy)", len(list))
	}
	if list, err := repo.ListByContactID(ctx, userA, decoyContact.ID); err != nil {
		t.Fatalf("ListByContactID(userA decoy contact) returned error: %v", err)
	} else if len(list) != 0 {
		t.Fatalf("ListByContactID(userA decoy contact) len = %d, want 0 (fresh per-user scope must not see userB's decoy)", len(list))
	}

	// --- Contract books + contacts. ---
	bookAlphaID := createUserContentContractBook(t, database, personalRecommendationContractBookTitlePrefix+"Alpha")
	bookBetaID := createUserContentContractBook(t, database, personalRecommendationContractBookTitlePrefix+"Beta")
	bookGammaID := createUserContentContractBook(t, database, personalRecommendationContractBookTitlePrefix+"Gamma")

	contactOne := &models.Contact{Name: personalRecommendationContractContactNamePrefix + "One"}
	if _, err := contactRepo.Create(ctx, contactOne); err != nil {
		t.Fatalf("Create(contactOne) returned error: %v", err)
	}
	contactTwo := &models.Contact{Name: personalRecommendationContractContactNamePrefix + "Two"}
	if _, err := contactRepo.Create(ctx, contactTwo); err != nil {
		t.Fatalf("Create(contactTwo) returned error: %v", err)
	}

	// --- Create happy path: Note non-empty, owned by userA.
	beforeCreate := time.Now().UTC()
	alphaOne := &models.PersonalRecommendation{
		BookID:    bookAlphaID,
		ContactID: contactOne.ID,
		Note:      "Strongly recommend the alpha book to contact one.",
	}
	id, err := repo.Create(ctx, userA, alphaOne)
	if err != nil {
		t.Fatalf("Create(alphaOne) returned error: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create(alphaOne) id = %d, want > 0", id)
	}
	if alphaOne.ID != id {
		t.Fatalf("Create(alphaOne) rec.ID = %d, want %d", alphaOne.ID, id)
	}
	afterCreate := time.Now().UTC()
	if alphaOne.CreatedAt.Time.IsZero() {
		t.Fatalf("Create(alphaOne) CreatedAt not populated: %+v", alphaOne.CreatedAt)
	}
	if delta := alphaOne.CreatedAt.Time.Sub(beforeCreate); delta < -time.Second {
		t.Fatalf("Create(alphaOne) CreatedAt %v is more than 1s before wall clock %v", alphaOne.CreatedAt.Time, beforeCreate)
	}
	if delta := afterCreate.Sub(alphaOne.CreatedAt.Time); delta < -time.Second {
		t.Fatalf("Create(alphaOne) CreatedAt %v is more than 1s after wall clock %v", alphaOne.CreatedAt.Time, afterCreate)
	}

	// --- Create with Note="" (empty → nullString → NULL on disk). ---
	alphaTwo := &models.PersonalRecommendation{
		BookID:    bookAlphaID,
		ContactID: contactTwo.ID,
		Note:      "",
	}
	if _, err := repo.Create(ctx, userA, alphaTwo); err != nil {
		t.Fatalf("Create(alphaTwo) returned error: %v", err)
	}
	if alphaTwo.ID <= 0 {
		t.Fatalf("Create(alphaTwo) id = %d, want > 0", alphaTwo.ID)
	}

	// --- Beta row on contact one, used to verify ListByContactID(contactOne)
	// returns multiple rows ordered DESC.
	beta := &models.PersonalRecommendation{
		BookID:    bookBetaID,
		ContactID: contactOne.ID,
		Note:      "Recommend the beta book to contact one.",
	}
	if _, err := repo.Create(ctx, userA, beta); err != nil {
		t.Fatalf("Create(beta) returned error: %v", err)
	}

	// --- Gamma row on contact two (not in list-by-contact-one set), used as
	// negative-isolation evidence for ListByContactID(contactOne).
	gamma := &models.PersonalRecommendation{
		BookID:    bookGammaID,
		ContactID: contactTwo.ID,
		Note:      "",
	}
	if _, err := repo.Create(ctx, userA, gamma); err != nil {
		t.Fatalf("Create(gamma) returned error: %v", err)
	}

	// --- Composite uniqueness: the SAME user creating a second row for the
	// same (book, contact) pair fails on UNIQUE(user_id, book_id, contact_id);
	// `ID` stays zero on the failed call. ---
	collider := &models.PersonalRecommendation{
		BookID:    bookAlphaID,
		ContactID: contactOne.ID,
		Note:      "collider note",
	}
	if _, err := repo.Create(ctx, userA, collider); err == nil {
		t.Fatalf("Create(userA collider) returned nil error, want UNIQUE(user_id, book_id, contact_id) failure")
	}
	if collider.ID != 0 {
		t.Fatalf("Create(userA collider) populated ID=%d after error; want 0", collider.ID)
	}

	// --- Cross-user isolation headline: a DIFFERENT user creating a row for
	// the SAME (book, contact) pair SUCCEEDS, and each user reads only their
	// own row back. ---
	bSharedAlphaOne := &models.PersonalRecommendation{
		BookID:    bookAlphaID,
		ContactID: contactOne.ID,
		Note:      "userB recommends alpha to contact one.",
	}
	if _, err := repo.Create(ctx, userB, bSharedAlphaOne); err != nil {
		t.Fatalf("Create(userB same book+contact as userA) returned error: %v, want success (composite uniqueness must allow a second owner)", err)
	}
	if bSharedAlphaOne.ID == alphaOne.ID {
		t.Fatalf("userA and userB share recommendation row id %d for the same (book, contact); want distinct per-user rows", bSharedAlphaOne.ID)
	}

	// --- Raw-SQL probes pin the write-side NULL behavior that the read path
	// would otherwise hide: nullString writes NULL for empty strings and the
	// stored value for non-empty strings, but the scan path resolves NULL
	// into "" via sql.NullString, so a regression that flipped either branch
	// of nullString would still pass a Go-level field comparison. Pin both
	// branches on contract rows.
	assertPersonalRecommendationNoteIsNull(t, database, alphaTwo.ID)
	assertPersonalRecommendationNoteIsNull(t, database, gamma.ID)
	assertPersonalRecommendationNoteNotNull(t, database, alphaOne.ID)
	assertPersonalRecommendationNoteNotNull(t, database, beta.ID)

	// --- GetByID round-trip field-for-field, scoped to userA. ---
	for _, want := range []*models.PersonalRecommendation{alphaOne, alphaTwo, beta, gamma} {
		got, err := repo.GetByID(ctx, userA, want.ID)
		if err != nil {
			t.Fatalf("GetByID(%d) returned error: %v", want.ID, err)
		}
		assertPersonalRecommendationFields(t, got, want)
	}

	// --- Cross-user GetByID returns ErrNotFound (userA cannot see userB's
	// row even though it shares the same book+contact), and the victim row
	// survives (userB can still read it). ---
	if got, err := repo.GetByID(ctx, userA, bSharedAlphaOne.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(userA, userB row) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if got, err := repo.GetByID(ctx, userB, alphaOne.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(userB, userA row) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if got, err := repo.GetByID(ctx, userB, bSharedAlphaOne.ID); err != nil {
		t.Fatalf("GetByID(userB own row) returned error: %v", err)
	} else {
		assertPersonalRecommendationFields(t, got, bSharedAlphaOne)
	}

	// --- ListByBookID(book=Alpha): ORDER BY created_at DESC.
	// Force deterministic past created_at on each row so the ORDER BY
	// assertion is exact. alphaOne (oldest) < alphaTwo (newest) so DESC
	// puts alphaTwo first.
	forcePersonalRecommendationCreatedAt(t, database, alphaOne.ID, personalRecommendationForcedAlphaOneMillis)
	forcePersonalRecommendationCreatedAt(t, database, alphaTwo.ID, personalRecommendationForcedAlphaTwoMillis)
	forcePersonalRecommendationCreatedAt(t, database, beta.ID, personalRecommendationForcedBetaMillis)
	forcePersonalRecommendationCreatedAt(t, database, gamma.ID, personalRecommendationForcedGammaMillis)

	// Sync in-memory CreatedAt to the forced on-disk values so the
	// field-for-field assert via assertPersonalRecommendationFields (which
	// compares CreatedAt.UnixMilli) sees the same value the DB stored.
	alphaOne.CreatedAt = models.FromUnixMilli(personalRecommendationForcedAlphaOneMillis)
	alphaTwo.CreatedAt = models.FromUnixMilli(personalRecommendationForcedAlphaTwoMillis)
	beta.CreatedAt = models.FromUnixMilli(personalRecommendationForcedBetaMillis)
	gamma.CreatedAt = models.FromUnixMilli(personalRecommendationForcedGammaMillis)

	// Re-fetch alphaOne via GetByID so the read path is pinned against the
	// forced on-disk created_at (not merely the in-memory sync above).
	if got, err := repo.GetByID(ctx, userA, alphaOne.ID); err != nil {
		t.Fatalf("GetByID(alphaOne after forced CreatedAt) returned error: %v", err)
	} else {
		assertPersonalRecommendationFields(t, got, alphaOne)
	}

	alphaList, err := repo.ListByBookID(ctx, userA, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBookID(alpha) returned error: %v", err)
	}
	if len(alphaList) != 2 {
		t.Fatalf("ListByBookID(alpha) len = %d, want 2 in %+v (userB's same-book row must be excluded)", len(alphaList), alphaList)
	}
	// ORDER BY created_at DESC: alphaTwo > alphaOne.
	assertPersonalRecommendationFields(t, &alphaList[0], alphaTwo)
	assertPersonalRecommendationFields(t, &alphaList[1], alphaOne)

	// --- Per-user list isolation: userB's ListByBookID(alpha) returns ONLY
	// userB's own row, never userA's two rows for the same book. ---
	bAlphaList, err := repo.ListByBookID(ctx, userB, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBookID(userB alpha) returned error: %v", err)
	}
	if len(bAlphaList) != 1 {
		t.Fatalf("ListByBookID(userB alpha) len = %d, want 1 (only userB's own row) in %+v", len(bAlphaList), bAlphaList)
	}
	if bAlphaList[0].ID != bSharedAlphaOne.ID {
		t.Fatalf("ListByBookID(userB alpha)[0].ID = %d, want %d (userB's own row)", bAlphaList[0].ID, bSharedAlphaOne.ID)
	}

	// --- ListByContactID(contact=One): ORDER BY created_at DESC, returns
	// userA's alphaOne + beta (beta forced newer). userB's same-contact row
	// must be excluded.
	contactOneList, err := repo.ListByContactID(ctx, userA, contactOne.ID)
	if err != nil {
		t.Fatalf("ListByContactID(contactOne) returned error: %v", err)
	}
	if len(contactOneList) != 2 {
		t.Fatalf("ListByContactID(contactOne) len = %d, want 2 in %+v (userB's same-contact row must be excluded)", len(contactOneList), contactOneList)
	}
	// ORDER BY created_at DESC: beta (personalRecommendationForcedBetaMillis) > alphaOne (personalRecommendationForcedAlphaOneMillis).
	assertPersonalRecommendationFields(t, &contactOneList[0], beta)
	assertPersonalRecommendationFields(t, &contactOneList[1], alphaOne)

	// userB's ListByContactID(contactOne) returns ONLY userB's own row.
	bContactOneList, err := repo.ListByContactID(ctx, userB, contactOne.ID)
	if err != nil {
		t.Fatalf("ListByContactID(userB contactOne) returned error: %v", err)
	}
	if len(bContactOneList) != 1 {
		t.Fatalf("ListByContactID(userB contactOne) len = %d, want 1 (only userB's own row) in %+v", len(bContactOneList), bContactOneList)
	}
	if bContactOneList[0].ID != bSharedAlphaOne.ID {
		t.Fatalf("ListByContactID(userB contactOne)[0].ID = %d, want %d (userB's own row)", bContactOneList[0].ID, bSharedAlphaOne.ID)
	}

	// --- Re-probe NULL branches after the read-path round-trip to pin that
	// GetByID/List's sql.NullString scan didn't mutate the underlying
	// column.
	assertPersonalRecommendationNoteIsNull(t, database, alphaTwo.ID)
	assertPersonalRecommendationNoteNotNull(t, database, alphaOne.ID)

	// --- ListByBookID(missing book) returns empty slice, nil error. ---
	missingBookList, err := repo.ListByBookID(ctx, userA, 9_999_999)
	if err != nil {
		t.Fatalf("ListByBookID(missing) returned error: %v", err)
	}
	if len(missingBookList) != 0 {
		t.Fatalf("ListByBookID(missing) len = %d, want 0 in %+v", len(missingBookList), missingBookList)
	}

	// --- ListByContactID(missing contact) returns empty slice, nil error.
	missingContactList, err := repo.ListByContactID(ctx, userA, 9_999_999)
	if err != nil {
		t.Fatalf("ListByContactID(missing) returned error: %v", err)
	}
	if len(missingContactList) != 0 {
		t.Fatalf("ListByContactID(missing) len = %d, want 0 in %+v", len(missingContactList), missingContactList)
	}

	// --- ListByBookID(bookBetaID) singleton: pins that ListByBookID's WHERE
	// targets book_id (not contact_id or similar). Beta is the only row on
	// the Beta book.
	betaList, err := repo.ListByBookID(ctx, userA, bookBetaID)
	if err != nil {
		t.Fatalf("ListByBookID(beta) returned error: %v", err)
	}
	if len(betaList) != 1 {
		t.Fatalf("ListByBookID(beta) len = %d, want 1 in %+v", len(betaList), betaList)
	}
	assertPersonalRecommendationFields(t, &betaList[0], beta)

	// --- Cross-user Delete returns ErrNotFound and the victim row survives.
	// userA tries to delete userB's shared-alpha row → ErrNotFound; the row
	// must still be readable by userB afterward. ---
	if err := repo.Delete(ctx, userA, bSharedAlphaOne.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(userA, userB row) error = %v, want ErrNotFound", err)
	}
	if got, err := repo.GetByID(ctx, userB, bSharedAlphaOne.ID); err != nil {
		t.Fatalf("GetByID(userB own row after cross-user delete) returned error: %v (victim row must survive)", err)
	} else {
		assertPersonalRecommendationFields(t, got, bSharedAlphaOne)
	}

	// --- Delete happy path then GetByID returns ErrNotFound. ---
	if err := repo.Delete(ctx, userA, gamma.ID); err != nil {
		t.Fatalf("Delete(gamma) returned error: %v", err)
	}
	if got, err := repo.GetByID(ctx, userA, gamma.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(gamma after delete) error = %v, want ErrNotFound (got %+v)", err, got)
	}
	if err := repo.Delete(ctx, userA, gamma.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(gamma) second call = %v, want ErrNotFound", err)
	}

	// --- M2: positive survivor assertions after Delete(gamma). The contract
	// rows alphaOne, alphaTwo, beta must remain intact and re-fetchable.
	for _, want := range []*models.PersonalRecommendation{alphaOne, alphaTwo, beta} {
		got, err := repo.GetByID(ctx, userA, want.ID)
		if err != nil {
			t.Fatalf("GetByID(%d after Delete(gamma)) returned error: %v", want.ID, err)
		}
		assertPersonalRecommendationFields(t, got, want)
	}
	// Re-list ListByBookID(bookAlphaID) and assert len==2 ordered DESC by
	// forced created_at: alphaTwo (larger forced millis) before alphaOne.
	alphaListAfterGamma, err := repo.ListByBookID(ctx, userA, bookAlphaID)
	if err != nil {
		t.Fatalf("ListByBookID(alpha after Delete(gamma)) returned error: %v", err)
	}
	if len(alphaListAfterGamma) != 2 {
		t.Fatalf("ListByBookID(alpha after Delete(gamma)) len = %d, want 2 in %+v", len(alphaListAfterGamma), alphaListAfterGamma)
	}
	assertPersonalRecommendationFields(t, &alphaListAfterGamma[0], alphaTwo)
	assertPersonalRecommendationFields(t, &alphaListAfterGamma[1], alphaOne)

	// --- M1: decoy survives every contract Delete. The decoy is a
	// non-contract row owned by userB, seeded near the top of this function;
	// after the contract deletes complete it must still be present and
	// unchanged (and only userB can see it).
	decoyList, err := repo.ListByContactID(ctx, userB, decoyContact.ID)
	if err != nil {
		t.Fatalf("ListByContactID(userB, decoyContact after contract complete) returned error: %v", err)
	}
	if len(decoyList) != 1 {
		t.Fatalf("decoyList len = %d, want 1 (decoy must survive every contract Delete)", len(decoyList))
	}
	if decoyList[0].ID != decoy.ID {
		t.Fatalf("decoyList[0].ID = %d, want %d (decoy mutated by contract)", decoyList[0].ID, decoy.ID)
	}
	// Re-fetch via GetByID to round-trip via the other read path too.
	gotDecoy, err := repo.GetByID(ctx, userB, decoy.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, decoy after contract complete) returned error: %v", err)
	}
	assertPersonalRecommendationFields(t, gotDecoy, decoy)
}

// forcePersonalRecommendationCreatedAt rewrites the personal_recommendations
// created_at for a given id via raw SQL. The repository's Create path uses
// the Go wall clock; if two calls land in the same millisecond the
// round-tripped timestamps would compare equal and ORDER BY contract
// assertions would silently regress. Forcing a deterministic past avoids
// that race.
func forcePersonalRecommendationCreatedAt(t *testing.T, database *DB, id, createdAt int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`UPDATE personal_recommendations SET created_at = ? WHERE id = ?`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; timestamp and id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, createdAt, id)
	if err != nil {
		t.Fatalf("forcePersonalRecommendationCreatedAt(id=%d, created_at=%d): %v", id, createdAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("forcePersonalRecommendationCreatedAt RowsAffected(id=%d, created_at=%d): %v", id, createdAt, err)
	}
	if affected != 1 {
		t.Fatalf("forcePersonalRecommendationCreatedAt(id=%d, created_at=%d) affected = %d, want 1", id, createdAt, affected)
	}
}

// assertPersonalRecommendationNoteIsNull probes the raw note column and
// fails if it is non-NULL. The nullString write helper converts an empty
// string to SQL NULL, so a contract row written with Note="" must store
// NULL in the column. A regression that wrote the empty string verbatim
// would still round-trip as "" via sql.NullString on the read path, so
// only the raw probe catches it.
func assertPersonalRecommendationNoteIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT note IS NULL FROM personal_recommendations WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertPersonalRecommendationNoteIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("personal_recommendations.note for id %d is non-NULL, want NULL (nullString writes NULL for empty)", id)
	}
}

// assertPersonalRecommendationNoteNotNull probes the raw note column and
// fails if it is NULL. Complements assertPersonalRecommendationNoteIsNull
// so both branches of the nullString write are pinned by the contract.
func assertPersonalRecommendationNoteNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT note IS NULL FROM personal_recommendations WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertPersonalRecommendationNoteNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("personal_recommendations.note for id %d is NULL, want non-NULL stored value", id)
	}
}

func assertPersonalRecommendationFields(t *testing.T, got, want *models.PersonalRecommendation) {
	t.Helper()

	if got == nil {
		t.Fatal("personal recommendation = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("personal recommendation.ID = %d, want %d", got.ID, want.ID)
	}
	if got.BookID != want.BookID {
		t.Fatalf("personal recommendation.BookID = %d, want %d", got.BookID, want.BookID)
	}
	if got.ContactID != want.ContactID {
		t.Fatalf("personal recommendation.ContactID = %d, want %d", got.ContactID, want.ContactID)
	}
	if got.Note != want.Note {
		t.Fatalf("personal recommendation.Note = %q, want %q", got.Note, want.Note)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("personal recommendation.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
}

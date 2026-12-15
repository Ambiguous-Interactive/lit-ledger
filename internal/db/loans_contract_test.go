package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	loanContractSlug             = "loan"
	loanContractBookTitlePrefix  = "Contract Loan Book "
	loanContractBookTitlePattern = loanContractBookTitlePrefix + "%"
	loanContractContactPrefix    = "Contract Loan Contact "
	loanContractContactPattern   = loanContractContactPrefix + "%"
	loanContractNotesPrefix      = "contract.loan."
	loanContractNotesPattern     = loanContractNotesPrefix + "%"
	loanContractDecoyBookTitle   = "Seed Decoy Loan Book"
	loanContractDecoyContactName = "Seed Decoy Loan Contact"
	loanContractDecoyNotes       = "seed.decoy.loan"
)

// TestLoanRepositoryContract runs the LoanRepository dual-DB contract against
// SQLite locally and Postgres in CI (when LIT_LEDGER_TEST_POSTGRES_DSN is set).
func TestLoanRepositoryContract(t *testing.T) {
	runRepositoryContract(t, loanContractSlug, func(t *testing.T, database *DB) {
		cleanLoanContractTables(t, database)
		t.Cleanup(func() {
			cleanLoanContractTables(t, database)
		})
		runLoanRepositoryContract(t, database)
	})
}

// cleanLoanContractTables deletes every contract-prefixed loan row plus the
// supporting decoy fixtures in the FK-safe order:
// loans → book_instances → editions → books → contacts. Loans declare
// `ON DELETE CASCADE` on book_instance_id but `ON DELETE RESTRICT` on
// contact_id, so contacts cannot be deleted until their loans are gone; the
// explicit ordering keeps the cleanup deterministic and surfaces any future
// migration that drops the cascade.
func cleanLoanContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, loanContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			// Delete loans matching contract notes prefix, contract contact
			// names, or the decoy notes / decoy contact name. Loans with NULL
			// notes attached to contract contacts/books are also targeted by
			// the contact_id + book_instance_id IN clauses.
			query: `DELETE FROM loans
				WHERE notes LIKE ?
				OR notes = ?
				OR contact_id IN (SELECT id FROM contacts WHERE name LIKE ? OR name = ?)
				OR book_instance_id IN (
					SELECT bi.id FROM book_instances bi
					INNER JOIN editions e ON e.id = bi.edition_id
					INNER JOIN books b ON b.id = e.book_id
					WHERE b.title LIKE ? OR b.title = ?
				)`,
			args: []any{
				loanContractNotesPattern,
				loanContractDecoyNotes,
				loanContractContactPattern,
				loanContractDecoyContactName,
				loanContractBookTitlePattern,
				loanContractDecoyBookTitle,
			},
		},
		{
			query: `DELETE FROM book_instances
				WHERE edition_id IN (
					SELECT e.id FROM editions e
					INNER JOIN books b ON b.id = e.book_id
					WHERE b.title LIKE ? OR b.title = ?
				)`,
			args: []any{loanContractBookTitlePattern, loanContractDecoyBookTitle},
		},
		{
			query: `DELETE FROM editions
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{loanContractBookTitlePattern, loanContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ?",
			args:  []any{loanContractBookTitlePattern},
		},
		{
			query: "DELETE FROM books WHERE title = ?",
			args:  []any{loanContractDecoyBookTitle},
		},
		{
			query: "DELETE FROM contacts WHERE name LIKE ?",
			args:  []any{loanContractContactPattern},
		},
		{
			query: "DELETE FROM contacts WHERE name = ?",
			args:  []any{loanContractDecoyContactName},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning loan contract table with %q: %v", query, err)
		}
	}
}

func runLoanRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewLoanRepository(database)

	assertLoanNotFound(t, repo, -1)

	// Decoy fixtures keep the ListByContact / ListActive set-membership
	// isolation logic exercised even when no migration seeds these tables.
	// Names and titles deliberately diverge from the contract prefix so the
	// LIKE-based cleanup and the contract filters cannot accidentally fold
	// them in.
	decoyContactID := createLoanContractContact(t, database, loanContractDecoyContactName)
	decoyInstanceID := createLoanContractBookInstance(t, database, loanContractDecoyBookTitle)
	// Decoy's DateOut is set ABOVE every contract DateOut so the decoy sits
	// at the top of the `ORDER BY date_out DESC` page, making the
	// `ListActive(100, baselineTotal+1)` offset arithmetic deterministic:
	// offset baselineTotal skips the decoy, and offset baselineTotal+1 skips
	// the decoy plus the first contract row (alphaOne).
	decoyLoan := &models.Loan{
		BookInstanceID: decoyInstanceID,
		ContactID:      decoyContactID,
		Type:           "lend",
		DateOut:        models.FromUnixMilli(1_700_000_001_000),
		Notes:          loanContractDecoyNotes,
		CreatedAt:      models.FromUnixMilli(1_700_000_001_000),
	}
	if _, err := repo.Create(ctx, decoyLoan); err != nil {
		t.Fatalf("Create(decoy loan) returned error: %v", err)
	}

	// Capture the pre-contract baseline so the contract delta is deterministic
	// across reseeds. The decoy active loan is part of baselineTotal.
	_, baselineTotal, err := repo.ListActive(ctx, 1, 0)
	if err != nil {
		t.Fatalf("ListActive(baseline) returned error: %v", err)
	}

	// Seed two contract contacts and two contract book_instances. Each loan
	// row picks one of each so ListByContact set-membership has something to
	// resolve against and the active loans share the same instance namespace.
	contactAlphaID := createLoanContractContact(t, database, loanContractContactPrefix+"Alpha")
	contactBetaID := createLoanContractContact(t, database, loanContractContactPrefix+"Beta")
	instanceAlphaID := createLoanContractBookInstance(t, database, loanContractBookTitlePrefix+"Alpha")
	instanceBetaID := createLoanContractBookInstance(t, database, loanContractBookTitlePrefix+"Beta")

	// alphaOne: alpha contact + alpha instance, ExpectedReturnDate set,
	// ActualReturnDate nil, Notes non-empty. Latest DateOut so it sorts
	// first under ORDER BY date_out DESC.
	alphaOne := &models.Loan{
		BookInstanceID:     instanceAlphaID,
		ContactID:          contactAlphaID,
		Type:               "lend",
		DateOut:            models.FromUnixMilli(1_700_000_000_400),
		ExpectedReturnDate: ptrUnixTime(1_700_000_000_900),
		Notes:              loanContractNotesPrefix + "alpha-one",
		CreatedAt:          models.FromUnixMilli(1_700_000_000_400),
	}
	// alphaTwo: alpha contact + beta instance, ExpectedReturnDate nil,
	// ActualReturnDate nil, Notes empty (to exercise the nullString → NULL
	// branch). DateOut sits between alphaOne and betaOne.
	alphaTwo := &models.Loan{
		BookInstanceID: instanceBetaID,
		ContactID:      contactAlphaID,
		Type:           "borrow",
		DateOut:        models.FromUnixMilli(1_700_000_000_300),
		Notes:          "",
		CreatedAt:      models.FromUnixMilli(1_700_000_000_300),
	}
	// betaOne: beta contact + alpha instance, ExpectedReturnDate set,
	// ActualReturnDate nil, Notes non-empty. Earliest DateOut.
	betaOne := &models.Loan{
		BookInstanceID:     instanceAlphaID,
		ContactID:          contactBetaID,
		Type:               "give",
		DateOut:            models.FromUnixMilli(1_700_000_000_200),
		ExpectedReturnDate: ptrUnixTime(1_700_000_000_950),
		Notes:              loanContractNotesPrefix + "beta-one",
		CreatedAt:          models.FromUnixMilli(1_700_000_000_200),
	}
	// betaReturned: beta contact + beta instance, already returned (so
	// ListActive excludes it). ActualReturnDate populated; Notes non-empty.
	betaReturned := &models.Loan{
		BookInstanceID:     instanceBetaID,
		ContactID:          contactBetaID,
		Type:               "lend",
		DateOut:            models.FromUnixMilli(1_700_000_000_100),
		ExpectedReturnDate: ptrUnixTime(1_700_000_000_500),
		ActualReturnDate:   ptrUnixTime(1_700_000_000_600),
		Notes:              loanContractNotesPrefix + "beta-returned",
		CreatedAt:          models.FromUnixMilli(1_700_000_000_100),
	}
	for _, loan := range []*models.Loan{alphaOne, alphaTwo, betaOne, betaReturned} {
		id, err := repo.Create(ctx, loan)
		if err != nil {
			t.Fatalf("Create(%q) returned error: %v", loan.Notes, err)
		}
		if id <= 0 {
			t.Fatalf("Create(%q) id = %d, want > 0", loan.Notes, id)
		}
		if loan.ID != id {
			t.Fatalf("Create(%q) loan.ID = %d, want %d", loan.Notes, loan.ID, id)
		}
	}

	// Raw-SQL NULL probes pin the write-side behavior of nullUnixTime and
	// nullString: the read path resolves NULL into zero values via
	// sql.NullInt64 / sql.NullString, so a regression to NULL → 0 (or "")
	// would still pass a Go-level field comparison. Pinning both branches on
	// each nullable column locks the contract.
	//
	// alphaOne   → expected_return_date NOT NULL, actual_return_date NULL,
	//              notes NOT NULL
	// alphaTwo   → expected_return_date NULL,     actual_return_date NULL,
	//              notes NULL (empty string)
	// betaReturned → actual_return_date NOT NULL
	assertLoanExpectedReturnNotNull(t, database, alphaOne.ID)
	assertLoanExpectedReturnIsNull(t, database, alphaTwo.ID)
	assertLoanActualReturnIsNull(t, database, alphaOne.ID)
	assertLoanActualReturnNotNull(t, database, betaReturned.ID)
	assertLoanNotesNotNull(t, database, alphaOne.ID)
	assertLoanNotesIsNull(t, database, alphaTwo.ID)

	// GetByID on each loan round-trips every field. Use a dedicated helper
	// that compares UnixMilli on the embedded *models.UnixTime fields so a
	// regression that lost time precision via a wrong type assertion is
	// caught.
	for _, want := range []*models.Loan{alphaOne, alphaTwo, betaOne, betaReturned} {
		got, err := repo.GetByID(ctx, want.ID)
		if err != nil {
			t.Fatalf("GetByID(%d) returned error: %v", want.ID, err)
		}
		assertLoanFields(t, got, want)
	}

	// Re-probe after the GetByID round-trip to pin that the read path did
	// not mutate the underlying columns. Production reads never write, but a
	// regression that flipped a sql.NullString scan into a wrong write would
	// be caught here.
	assertLoanExpectedReturnNotNull(t, database, alphaOne.ID)
	assertLoanExpectedReturnIsNull(t, database, alphaTwo.ID)
	assertLoanActualReturnIsNull(t, database, alphaOne.ID)
	assertLoanActualReturnNotNull(t, database, betaReturned.ID)
	assertLoanNotesNotNull(t, database, alphaOne.ID)
	assertLoanNotesIsNull(t, database, alphaTwo.ID)

	// ListByContact(alpha) returns only alpha's loans in date_out DESC order.
	alphaLoans, err := repo.ListByContact(ctx, contactAlphaID)
	if err != nil {
		t.Fatalf("ListByContact(alpha) returned error: %v", err)
	}
	if len(alphaLoans) != 2 {
		t.Fatalf("ListByContact(alpha) len = %d, want 2", len(alphaLoans))
	}
	// ORDER BY date_out DESC: alphaOne (400) before alphaTwo (300).
	assertLoanFields(t, &alphaLoans[0], alphaOne)
	assertLoanFields(t, &alphaLoans[1], alphaTwo)
	for _, loan := range alphaLoans {
		if loan.ContactID != contactAlphaID {
			t.Fatalf("ListByContact(alpha) returned non-alpha contact %d (want %d) in %+v",
				loan.ContactID, contactAlphaID, loan)
		}
		if loan.ID == decoyLoan.ID {
			t.Fatalf("ListByContact(alpha) leaked decoy loan id %d", decoyLoan.ID)
		}
	}

	// ListByContact(beta) returns only beta's loans (active + returned) in
	// date_out DESC order. betaReturned (100) sorts after betaOne (200).
	betaLoans, err := repo.ListByContact(ctx, contactBetaID)
	if err != nil {
		t.Fatalf("ListByContact(beta) returned error: %v", err)
	}
	if len(betaLoans) != 2 {
		t.Fatalf("ListByContact(beta) len = %d, want 2", len(betaLoans))
	}
	assertLoanFields(t, &betaLoans[0], betaOne)
	assertLoanFields(t, &betaLoans[1], betaReturned)

	// ListByContact(decoy) returns only the decoy loan and never sees any
	// contract loan — the contract loans must not pollute the decoy contact.
	decoyContactLoans, err := repo.ListByContact(ctx, decoyContactID)
	if err != nil {
		t.Fatalf("ListByContact(decoy) returned error: %v", err)
	}
	if len(decoyContactLoans) != 1 || decoyContactLoans[0].ID != decoyLoan.ID {
		t.Fatalf("ListByContact(decoy) = %+v, want only decoy loan id %d", decoyContactLoans, decoyLoan.ID)
	}
	for _, loan := range decoyContactLoans {
		if loan.ContactID == contactAlphaID || loan.ContactID == contactBetaID {
			t.Fatalf("ListByContact(decoy) leaked contract contact id %d in %+v", loan.ContactID, loan)
		}
	}

	// ListByContact for a non-existent contact ID returns an empty slice and
	// no error. Pins the empty-result contract so the read path does not
	// regress to nil-vs-empty differences or spurious errors on no-match.
	missingContactLoans, err := repo.ListByContact(ctx, -1)
	if err != nil {
		t.Fatalf("ListByContact(-1) returned error: %v", err)
	}
	if len(missingContactLoans) != 0 {
		t.Fatalf("ListByContact(-1) len = %d, want 0", len(missingContactLoans))
	}

	// Identify contract rows by ID so the filter is robust against rows
	// whose Notes column legitimately stores the empty string (alphaTwo).
	contractIDs := map[int64]bool{
		alphaOne.ID:     true,
		alphaTwo.ID:     true,
		betaOne.ID:      true,
		betaReturned.ID: true,
	}

	// ListActive(100, 0) returns all active rows = baselineTotal (decoy) + 3
	// contract actives (alphaOne, alphaTwo, betaOne); betaReturned is
	// excluded because its actual_return_date is non-NULL.
	listed, total, err := repo.ListActive(ctx, 100, 0)
	if err != nil {
		t.Fatalf("ListActive(100, 0) returned error: %v", err)
	}
	if total != baselineTotal+3 {
		t.Fatalf("ListActive(100, 0) total = %d, want %d", total, baselineTotal+3)
	}
	contractActive := filterLoanContractRowsByID(listed, contractIDs)
	if len(contractActive) != 3 {
		t.Fatalf("ListActive(100, 0) contract loans len = %d, want 3 in %+v", len(contractActive), listed)
	}
	for _, loan := range contractActive {
		if loan.ActualReturnDate != nil {
			t.Fatalf("ListActive(100, 0) returned already-returned loan %+v", loan)
		}
		if loan.ID == betaReturned.ID {
			t.Fatalf("ListActive(100, 0) leaked already-returned betaReturned id %d", betaReturned.ID)
		}
	}
	// Confirm ordering is date_out DESC for the contract loans: alphaOne
	// (400) > alphaTwo (300) > betaOne (200).
	assertLoanFields(t, &contractActive[0], alphaOne)
	assertLoanFields(t, &contractActive[1], alphaTwo)
	assertLoanFields(t, &contractActive[2], betaOne)

	// ListActive(2, 0) clamps the page to 2 rows but keeps the total at
	// baselineTotal+3. The 2 rows here come from the top of the
	// date_out DESC sort, which may include the decoy if its DateOut sits
	// between the contract DateOuts; we only assert min(2, baselineTotal+3).
	pageTwo, totalTwo, err := repo.ListActive(ctx, 2, 0)
	if err != nil {
		t.Fatalf("ListActive(2, 0) returned error: %v", err)
	}
	if totalTwo != baselineTotal+3 {
		t.Fatalf("ListActive(2, 0) total = %d, want %d", totalTwo, baselineTotal+3)
	}
	// baselineTotal >= 1 is statically known here: the test ALWAYS inserts a
	// decoy active loan before any contract row, so baselineTotal+3 >= 4 > 2
	// and the page must be exactly 2 rows.
	if len(pageTwo) != 2 {
		t.Fatalf("ListActive(2, 0) len = %d, want 2", len(pageTwo))
	}

	// ListActive(100, baselineTotal+1) skips the decoy (the leading
	// baselineTotal rows) plus one contract row. The next 2 contract rows
	// are alphaTwo (date_out 300) and betaOne (date_out 200).
	//
	// The offset arithmetic relies on the harness invariant that the DB
	// starts empty per slice and the decoy is the sole pre-contract active
	// loan, AND the decoy's date_out (1_700_000_001_000) sorts above every
	// contract date_out under date_out DESC. A future migration that seeded
	// an active loan would invalidate this; if that happens, rewrite to
	// filter `pageAfter` to contract rows and assert order against the
	// contract slice instead.
	pageAfter, totalAfter, err := repo.ListActive(ctx, 100, baselineTotal+1)
	if err != nil {
		t.Fatalf("ListActive(100, baselineTotal+1) returned error: %v", err)
	}
	if totalAfter != baselineTotal+3 {
		t.Fatalf("ListActive(100, baselineTotal+1) total = %d, want %d", totalAfter, baselineTotal+3)
	}
	contractAfter := filterLoanContractRowsByID(pageAfter, contractIDs)
	if len(contractAfter) != 2 {
		t.Fatalf("ListActive(100, baselineTotal+1) contract loans len = %d, want 2 in %+v", len(contractAfter), pageAfter)
	}
	assertLoanFields(t, &contractAfter[0], alphaTwo)
	assertLoanFields(t, &contractAfter[1], betaOne)

	// ListActive(-1, -1) clamps limit ≤ 0 → 20 and offset < 0 → 0. The total
	// is unchanged and the page still surfaces every contract active row.
	//
	// The page-length cross-check below (len(clampedDefault) != len(listed))
	// is only valid because baselineTotal+3 is well below the default clamp
	// of 20. If a future test grows the active-loan set past 20 rows, the
	// default-clamped page will truncate while the explicit ListActive(100, 0)
	// page above does not, and this cross-check will need to be rewritten.
	clampedDefault, totalDefault, err := repo.ListActive(ctx, -1, -1)
	if err != nil {
		t.Fatalf("ListActive(-1, -1) returned error: %v", err)
	}
	if totalDefault != baselineTotal+3 {
		t.Fatalf("ListActive(-1, -1) total = %d, want %d", totalDefault, baselineTotal+3)
	}
	contractDefault := filterLoanContractRowsByID(clampedDefault, contractIDs)
	if len(contractDefault) != 3 {
		t.Fatalf("ListActive(-1, -1) contract loans len = %d, want 3 in %+v", len(contractDefault), clampedDefault)
	}
	if len(clampedDefault) != len(listed) {
		t.Fatalf("ListActive(-1, -1) len = %d, want %d (ListActive(100, 0) equivalent under contract)", len(clampedDefault), len(listed))
	}

	// ListActive(2000, 0) clamps limit > 1000 → 1000. The page length must
	// be ≤ 1000 (and in practice equals total, which is well below 1000).
	clampedMax, totalMax, err := repo.ListActive(ctx, 2000, 0)
	if err != nil {
		t.Fatalf("ListActive(2000, 0) returned error: %v", err)
	}
	if totalMax != baselineTotal+3 {
		t.Fatalf("ListActive(2000, 0) total = %d, want %d", totalMax, baselineTotal+3)
	}
	if len(clampedMax) > 1000 {
		t.Fatalf("ListActive(2000, 0) len = %d, want <= 1000 (limit clamp)", len(clampedMax))
	}
	// Total is way below the 1000-cap so the page is the full active set,
	// proving the clamp does not truncate when total < clamp.
	contractRowsInClampedMax := filterLoanContractRowsByID(clampedMax, contractIDs)
	if len(contractRowsInClampedMax) != 3 {
		t.Fatalf("ListActive(2000, 0) contract loans len = %d, want 3 in %+v", len(contractRowsInClampedMax), clampedMax)
	}
	if len(clampedMax) != totalMax {
		t.Fatalf("ListActive(2000, 0) len = %d, want %d (page is full set; no truncation under 1000-cap because total << 1000)", len(clampedMax), totalMax)
	}

	// Return(alphaOne) succeeds and sets actual_return_date. Total active
	// drops by 1; GetByID exposes the populated ActualReturnDate.
	returnDate := models.FromUnixMilli(1_700_000_000_700)
	if err := repo.Return(ctx, alphaOne.ID, returnDate); err != nil {
		t.Fatalf("Return(alphaOne) returned error: %v", err)
	}
	alphaOne.ActualReturnDate = ptrUnixTime(1_700_000_000_700)

	// Pin "Return UPDATE only touches actual_return_date": expected_return_date
	// and notes (both populated before Return) remain populated, and the
	// previously-NULL actual_return_date is now populated.
	assertLoanExpectedReturnNotNull(t, database, alphaOne.ID)
	assertLoanNotesNotNull(t, database, alphaOne.ID)
	assertLoanActualReturnNotNull(t, database, alphaOne.ID)

	_, totalAfterReturn, err := repo.ListActive(ctx, 100, 0)
	if err != nil {
		t.Fatalf("ListActive after Return returned error: %v", err)
	}
	if totalAfterReturn != baselineTotal+2 {
		t.Fatalf("ListActive after Return total = %d, want %d", totalAfterReturn, baselineTotal+2)
	}

	gotReturned, err := repo.GetByID(ctx, alphaOne.ID)
	if err != nil {
		t.Fatalf("GetByID(alphaOne after Return) returned error: %v", err)
	}
	if gotReturned.ActualReturnDate == nil {
		t.Fatalf("GetByID(alphaOne after Return).ActualReturnDate = nil, want non-nil")
	}
	if gotReturned.ActualReturnDate.Time.UnixMilli() != returnDate.Time.UnixMilli() {
		t.Fatalf("GetByID(alphaOne after Return).ActualReturnDate = %d, want %d",
			gotReturned.ActualReturnDate.Time.UnixMilli(), returnDate.Time.UnixMilli())
	}
	assertLoanFields(t, gotReturned, alphaOne)

	// Return(alphaOne) a second time fails with ErrAlreadyReturned because
	// the WHERE clause `actual_return_date IS NULL` matches 0 rows and the
	// existence probe finds the row.
	if err := repo.Return(ctx, alphaOne.ID, models.FromUnixMilli(1_700_000_000_800)); !errors.Is(err, ErrAlreadyReturned) {
		t.Fatalf("Return(alphaOne already returned) error = %v, want ErrAlreadyReturned", err)
	}
	// Pin the WHERE ... AND actual_return_date IS NULL guarantee: the
	// already-returned row's actual_return_date must NOT have been overwritten
	// by the second Return attempt. The originally-persisted value
	// (1_700_000_000_700, set by the first successful Return above) must
	// remain.
	gotAlphaAfterAlreadyReturned, err := repo.GetByID(ctx, alphaOne.ID)
	if err != nil {
		t.Fatalf("GetByID(alphaOne after already-returned Return) returned error: %v", err)
	}
	if gotAlphaAfterAlreadyReturned.ActualReturnDate == nil {
		t.Fatalf("GetByID(alphaOne after already-returned Return).ActualReturnDate = nil, want non-nil")
	}
	if gotAlphaAfterAlreadyReturned.ActualReturnDate.Time.UnixMilli() != int64(1_700_000_000_700) {
		t.Fatalf("GetByID(alphaOne after already-returned Return).ActualReturnDate = %d, want %d (unchanged by failed Return)",
			gotAlphaAfterAlreadyReturned.ActualReturnDate.Time.UnixMilli(), int64(1_700_000_000_700))
	}

	// Return(betaReturned) — created with a populated ActualReturnDate —
	// also fails with ErrAlreadyReturned. This distinguishes the
	// already-returned branch from the not-found branch even on a row that
	// the test never returned through repo.Return.
	if err := repo.Return(ctx, betaReturned.ID, models.FromUnixMilli(1_700_000_000_800)); !errors.Is(err, ErrAlreadyReturned) {
		t.Fatalf("Return(betaReturned) error = %v, want ErrAlreadyReturned", err)
	}
	// Same pin for betaReturned: the seeded actual_return_date
	// (1_700_000_000_600) must remain after the failed Return.
	gotBetaAfterAlreadyReturned, err := repo.GetByID(ctx, betaReturned.ID)
	if err != nil {
		t.Fatalf("GetByID(betaReturned after already-returned Return) returned error: %v", err)
	}
	if gotBetaAfterAlreadyReturned.ActualReturnDate == nil {
		t.Fatalf("GetByID(betaReturned after already-returned Return).ActualReturnDate = nil, want non-nil")
	}
	if gotBetaAfterAlreadyReturned.ActualReturnDate.Time.UnixMilli() != int64(1_700_000_000_600) {
		t.Fatalf("GetByID(betaReturned after already-returned Return).ActualReturnDate = %d, want %d (unchanged by failed Return)",
			gotBetaAfterAlreadyReturned.ActualReturnDate.Time.UnixMilli(), int64(1_700_000_000_600))
	}

	// Return(missing) fails with ErrNotFound wrapped with the ID so callers
	// can distinguish it from ErrAlreadyReturned at the sentinel level.
	if err := repo.Return(ctx, -1, returnDate); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Return(-1) error = %v, want ErrNotFound", err)
	}
}

// createLoanContractContact inserts a contact with the given name via raw SQL
// routed through the dialect placeholder rewriter so the test seeds work on
// both SQLite and Postgres.
func createLoanContractContact(t *testing.T, database *DB, name string) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO contacts (name, created_at)
		VALUES (?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; contact fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		name,
		int64(1_700_000_000_000),
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating loan contract contact %q: %v", name, err)
	}
	return id
}

// createLoanContractBookInstance inserts the full book → edition → instance
// chain that a loan row depends on, returning the book_instance id. Editions
// require a `format` value from the CHECK constraint list; `paperback` is
// chosen so the seed represents a physical instance suitable for lending.
func createLoanContractBookInstance(t *testing.T, database *DB, bookTitle string) int64 {
	t.Helper()

	ctx := context.Background()

	// Insert the book row first; book_instances → editions → books FK chain
	// means the book must exist before the edition.
	bookQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)
	var bookID int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	if err := database.Writer().QueryRowContext(
		ctx,
		bookQuery,
		bookTitle,
		"manual",
		models.MediaTypePhysical,
		int64(1_700_000_000_000),
		int64(1_700_000_000_000),
	).Scan(&bookID); err != nil {
		t.Fatalf("creating loan contract book %q: %v", bookTitle, err)
	}

	// Insert the edition row. `format` MUST be one of the CHECK list:
	// hardcover, paperback, epub, pdf, mobi, cbz, cbr, djvu, azw3,
	// audiobook, other. Pick `paperback` to represent a lendable physical
	// edition.
	editionQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO editions (book_id, format, is_physical)
		VALUES (?, ?, ?)
		RETURNING id`)
	var editionID int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; edition fields are still bound as parameters
	if err := database.Writer().QueryRowContext(
		ctx,
		editionQuery,
		bookID,
		"paperback",
		int64(1),
	).Scan(&editionID); err != nil {
		t.Fatalf("creating loan contract edition for book %q: %v", bookTitle, err)
	}

	// Insert the book_instance. is_active defaults to 1 but we set it
	// explicitly so the seed is deterministic across schema revisions.
	instanceQuery := database.Dialect().RewritePlaceholders(`
		INSERT INTO book_instances (edition_id, is_active)
		VALUES (?, ?)
		RETURNING id`)
	var instanceID int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; instance fields are still bound as parameters
	if err := database.Writer().QueryRowContext(
		ctx,
		instanceQuery,
		editionID,
		int64(1),
	).Scan(&instanceID); err != nil {
		t.Fatalf("creating loan contract book_instance for book %q: %v", bookTitle, err)
	}
	return instanceID
}

// filterLoanContractRowsByID returns only the loan rows whose IDs are in the
// given contract-id set. ID-based filtering is more robust than
// Notes-prefix filtering because one of the contract loans intentionally
// stores Notes="" to exercise the nullString write branch.
func filterLoanContractRowsByID(loans []models.Loan, contractIDs map[int64]bool) []models.Loan {
	var contract []models.Loan
	for _, l := range loans {
		if contractIDs[l.ID] {
			contract = append(contract, l)
		}
	}
	return contract
}

// ptrUnixTime constructs a *models.UnixTime from a Unix-millisecond value.
// Useful as a one-liner for nullable timestamp pointers in seed data.
func ptrUnixTime(ms int64) *models.UnixTime {
	t := models.FromUnixMilli(ms)
	return &t
}

// assertLoanFields performs a field-by-field equality check between two
// loans, including UnixMilli equality on the embedded UnixTime fields and
// nil-vs-populated checks on the optional pointer fields. It fails the test
// on the first mismatch with a descriptive message.
func assertLoanFields(t *testing.T, got, want *models.Loan) {
	t.Helper()

	if got == nil {
		t.Fatal("loan = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("loan.ID = %d, want %d", got.ID, want.ID)
	}
	if got.BookInstanceID != want.BookInstanceID {
		t.Fatalf("loan.BookInstanceID = %d, want %d", got.BookInstanceID, want.BookInstanceID)
	}
	if got.ContactID != want.ContactID {
		t.Fatalf("loan.ContactID = %d, want %d", got.ContactID, want.ContactID)
	}
	if got.Type != want.Type {
		t.Fatalf("loan.Type = %q, want %q", got.Type, want.Type)
	}
	if got.DateOut.Time.UnixMilli() != want.DateOut.Time.UnixMilli() {
		t.Fatalf("loan.DateOut = %d, want %d", got.DateOut.Time.UnixMilli(), want.DateOut.Time.UnixMilli())
	}
	switch {
	case got.ExpectedReturnDate == nil && want.ExpectedReturnDate != nil:
		t.Fatalf("loan.ExpectedReturnDate = nil, want non-nil (%d)", want.ExpectedReturnDate.Time.UnixMilli())
	case got.ExpectedReturnDate != nil && want.ExpectedReturnDate == nil:
		t.Fatalf("loan.ExpectedReturnDate = %d, want nil", got.ExpectedReturnDate.Time.UnixMilli())
	case got.ExpectedReturnDate != nil && want.ExpectedReturnDate != nil:
		if got.ExpectedReturnDate.Time.UnixMilli() != want.ExpectedReturnDate.Time.UnixMilli() {
			t.Fatalf("loan.ExpectedReturnDate = %d, want %d",
				got.ExpectedReturnDate.Time.UnixMilli(), want.ExpectedReturnDate.Time.UnixMilli())
		}
	}
	switch {
	case got.ActualReturnDate == nil && want.ActualReturnDate != nil:
		t.Fatalf("loan.ActualReturnDate = nil, want non-nil (%d)", want.ActualReturnDate.Time.UnixMilli())
	case got.ActualReturnDate != nil && want.ActualReturnDate == nil:
		t.Fatalf("loan.ActualReturnDate = %d, want nil", got.ActualReturnDate.Time.UnixMilli())
	case got.ActualReturnDate != nil && want.ActualReturnDate != nil:
		if got.ActualReturnDate.Time.UnixMilli() != want.ActualReturnDate.Time.UnixMilli() {
			t.Fatalf("loan.ActualReturnDate = %d, want %d",
				got.ActualReturnDate.Time.UnixMilli(), want.ActualReturnDate.Time.UnixMilli())
		}
	}
	if got.Notes != want.Notes {
		t.Fatalf("loan.Notes = %q, want %q", got.Notes, want.Notes)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("loan.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
}

// assertLoanNotFound asserts that GetByID returns ErrNotFound and nil for
// the given id. Used to pin the missing-row branch of the read path.
func assertLoanNotFound(t *testing.T, repo *LoanRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) loan = %+v, want nil", id, got)
	}
}

// assertLoanExpectedReturnIsNull probes the raw expected_return_date column
// and fails if it is non-NULL. The nullUnixTime write helper converts a nil
// or zero-time pointer to SQL NULL, so a contract row written with
// ExpectedReturnDate == nil must store NULL in the column. A regression that
// wrote 0 (or any other sentinel) would still round-trip as nil via
// sql.NullInt64 on the read path, so only the raw probe catches it.
func assertLoanExpectedReturnIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT expected_return_date IS NULL FROM loans WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertLoanExpectedReturnIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("loans.expected_return_date for id %d is non-NULL, want NULL (nullUnixTime writes NULL for nil/zero)", id)
	}
}

// assertLoanExpectedReturnNotNull probes the raw expected_return_date column
// and fails if it is NULL. Complements assertLoanExpectedReturnIsNull so both
// branches of the nullUnixTime write are pinned by the contract.
func assertLoanExpectedReturnNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT expected_return_date IS NULL FROM loans WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertLoanExpectedReturnNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("loans.expected_return_date for id %d is NULL, want non-NULL stored value", id)
	}
}

// assertLoanActualReturnIsNull probes the raw actual_return_date column and
// fails if it is non-NULL. The nullUnixTime helper writes NULL for nil
// pointers and zero times; the read path resolves NULL into nil via
// sql.NullInt64, so only this raw probe pins the unreturned-loan branch.
func assertLoanActualReturnIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT actual_return_date IS NULL FROM loans WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertLoanActualReturnIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("loans.actual_return_date for id %d is non-NULL, want NULL (nullUnixTime writes NULL for nil/zero)", id)
	}
}

// assertLoanActualReturnNotNull probes the raw actual_return_date column and
// fails if it is NULL. Complements assertLoanActualReturnIsNull so both
// branches of the nullUnixTime write — and the Return UPDATE — are pinned.
func assertLoanActualReturnNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT actual_return_date IS NULL FROM loans WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertLoanActualReturnNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("loans.actual_return_date for id %d is NULL, want non-NULL stored value", id)
	}
}

// assertLoanNotesIsNull probes the raw notes column and fails if it is
// non-NULL. The nullString helper converts an empty string to SQL NULL, so a
// contract row written with Notes="" must store NULL in the column. A
// regression that wrote the empty string verbatim would still round-trip as
// "" via sql.NullString on the read path, so only the raw probe catches it.
func assertLoanNotesIsNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT notes IS NULL FROM loans WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertLoanNotesIsNull(%d) returned error: %v", id, err)
	}
	if !isNull {
		t.Fatalf("loans.notes for id %d is non-NULL, want NULL (nullString writes NULL for empty)", id)
	}
}

// assertLoanNotesNotNull probes the raw notes column and fails if it is
// NULL. Complements assertLoanNotesIsNull so both branches of the nullString
// write are pinned by the contract.
func assertLoanNotesNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT notes IS NULL FROM loans WHERE id = ?")
	var isNull bool
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("assertLoanNotesNotNull(%d) returned error: %v", id, err)
	}
	if isNull {
		t.Fatalf("loans.notes for id %d is NULL, want non-NULL stored value", id)
	}
}

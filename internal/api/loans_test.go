package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// TestListActiveLoansPagination pins the Wave-3C contract on
// `GET /api/loans`: the handler MUST accept `?limit=` and `?offset=` via
// parsePagination, return SQL-paginated results, and surface the full
// active-loan total in `meta.total` (not the page size). The dashboard's
// Active Loans count card and Recent Loans strip both depend on these
// semantics — see Dashboard.tsx, which calls getLoans({limit:1}) and
// getLoans({limit:5}).
//
// Each subtest seeds a fresh server so the active-loan set is isolated
// per case (parallel-safe) and asserts:
//
//   - the response is 200,
//   - meta.limit / meta.offset echo the request,
//   - meta.total reflects every active loan in the database (not the
//     returned page size),
//   - len(data) matches the expected window.
func TestListActiveLoansPagination(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		seedActive int
		query      string
		wantStatus int
		wantLen    int
		wantTotal  int
		wantLimit  int
		wantOffset int
	}{
		{
			name:       "empty db with limit=1 returns empty data and total=0",
			seedActive: 0,
			query:      "?limit=1",
			wantStatus: http.StatusOK,
			wantLen:    0,
			wantTotal:  0,
			wantLimit:  1,
			wantOffset: 0,
		},
		{
			name:       "single active loan with limit=1 returns one row and total=1",
			seedActive: 1,
			query:      "?limit=1",
			wantStatus: http.StatusOK,
			wantLen:    1,
			wantTotal:  1,
			wantLimit:  1,
			wantOffset: 0,
		},
		{
			name:       "five active loans with limit=2 offset=1 returns mid-window slice",
			seedActive: 5,
			query:      "?limit=2&offset=1",
			wantStatus: http.StatusOK,
			wantLen:    2,
			wantTotal:  5,
			wantLimit:  2,
			wantOffset: 1,
		},
		{
			name:       "five active loans with limit=5 returns full set",
			seedActive: 5,
			query:      "?limit=5",
			wantStatus: http.StatusOK,
			wantLen:    5,
			wantTotal:  5,
			wantLimit:  5,
			wantOffset: 0,
		},
		{
			name:       "no params falls back to defaults and returns full set",
			seedActive: 3,
			query:      "",
			wantStatus: http.StatusOK,
			wantLen:    3,
			wantTotal:  3,
			// DefaultLimit = 20 (see internal/api/response.go).
			wantLimit:  20,
			wantOffset: 0,
		},
		{
			name:       "offset past end returns empty page but total unchanged",
			seedActive: 2,
			query:      "?limit=10&offset=10",
			wantStatus: http.StatusOK,
			wantLen:    0,
			wantTotal:  2,
			wantLimit:  10,
			wantOffset: 10,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			e, database := setupTestServer(t)
			ctx := context.Background()

			if tt.seedActive > 0 {
				seedActiveLoans(t, ctx, database, tt.seedActive)
			}

			rec := doRequest(t, e, http.MethodGet, "/api/loans"+tt.query, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d. body=%s",
					rec.Code, tt.wantStatus, rec.Body.String())
			}

			var resp struct {
				Data []struct {
					ID int64 `json:"id"`
				} `json:"data"`
				Meta struct {
					Total  int `json:"total"`
					Limit  int `json:"limit"`
					Offset int `json:"offset"`
				} `json:"meta"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode body: %v body=%s", err, rec.Body.String())
			}
			if len(resp.Data) != tt.wantLen {
				t.Errorf("len(data) = %d, want %d. body=%s",
					len(resp.Data), tt.wantLen, rec.Body.String())
			}
			if resp.Meta.Total != tt.wantTotal {
				t.Errorf("meta.total = %d, want %d", resp.Meta.Total, tt.wantTotal)
			}
			if resp.Meta.Limit != tt.wantLimit {
				t.Errorf("meta.limit = %d, want %d", resp.Meta.Limit, tt.wantLimit)
			}
			if resp.Meta.Offset != tt.wantOffset {
				t.Errorf("meta.offset = %d, want %d", resp.Meta.Offset, tt.wantOffset)
			}

			// data must always be a JSON array, never null — pin this
			// at the bytes level so the array-vs-null contract is
			// independent of the typed unmarshalling above.
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
				t.Fatalf("decode raw: %v", err)
			}
			if got := strings.TrimSpace(string(raw["data"])); got == "null" {
				t.Fatalf("data = null, want JSON array. body=%s", rec.Body.String())
			}
		})
	}
}

// TestListActiveLoansReturnedAreExcludedFromPagination pins the
// "active only" filter survives the move to a paginated query: a row whose
// actual_return_date is set MUST NOT appear in the page or contribute to
// meta.total, even when the page window would otherwise include it.
func TestListActiveLoansReturnedAreExcludedFromPagination(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	// Seed 2 active loans + 1 returned loan.
	seedActiveLoans(t, ctx, database, 2)
	seedReturnedLoan(t, ctx, database)

	rec := doRequest(t, e, http.MethodGet, "/api/loans?limit=10", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []json.RawMessage `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode body: %v", err)
	}

	if len(resp.Data) != 2 {
		t.Errorf("len(data) = %d, want 2 (returned loan must be excluded)", len(resp.Data))
	}
	if resp.Meta.Total != 2 {
		t.Errorf("meta.total = %d, want 2 (returned loan must not contribute to total)", resp.Meta.Total)
	}
}

func TestListBookLoansReturnsOnlyLoansForBook(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()
	loanRepo := db.NewLoanRepository(database)
	contactRepo := db.NewContactRepository(database)

	contactID, err := contactRepo.Create(ctx, &models.Contact{Name: fmt.Sprintf("Book Loan Contact %d", time.Now().UnixNano())})
	if err != nil {
		t.Fatalf("create contact: %v", err)
	}
	bookID, instanceID := createBookInstanceForLoanTestWithBookID(t, ctx, database)
	_, decoyInstanceID := createBookInstanceForLoanTestWithBookID(t, ctx, database)

	targetLoan := &models.Loan{
		BookInstanceID: instanceID,
		ContactID:      contactID,
		Type:           "lend",
		DateOut:        models.UnixTime{Time: time.Now().UTC()},
	}
	targetLoanID, err := loanRepo.Create(ctx, targetLoan)
	if err != nil {
		t.Fatalf("create target loan: %v", err)
	}
	returnedLoan := &models.Loan{
		BookInstanceID: instanceID,
		ContactID:      contactID,
		Type:           "lend",
		DateOut:        models.UnixTime{Time: time.Now().Add(-time.Hour).UTC()},
	}
	returnedLoanID, err := loanRepo.Create(ctx, returnedLoan)
	if err != nil {
		t.Fatalf("create returned target loan: %v", err)
	}
	if err := loanRepo.Return(ctx, returnedLoanID, models.UnixTime{Time: time.Now().UTC()}); err != nil {
		t.Fatalf("return target loan: %v", err)
	}
	if _, err := loanRepo.Create(ctx, &models.Loan{
		BookInstanceID: decoyInstanceID,
		ContactID:      contactID,
		Type:           "lend",
		DateOut:        models.UnixTime{Time: time.Now().Add(time.Hour).UTC()},
	}); err != nil {
		t.Fatalf("create decoy loan: %v", err)
	}

	rec := doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/loans", bookID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data []struct {
			ID        int64 `json:"id"`
			ContactID int64 `json:"contactId"`
		} `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode body: %v body=%s", err, rec.Body.String())
	}
	if resp.Meta.Total != 2 || len(resp.Data) != 2 {
		t.Fatalf("book loan count = len %d total %d, want 2. body=%s", len(resp.Data), resp.Meta.Total, rec.Body.String())
	}
	got := map[int64]bool{}
	for _, loan := range resp.Data {
		got[loan.ID] = true
		if loan.ContactID != contactID {
			t.Fatalf("loan contactId = %d, want %d", loan.ContactID, contactID)
		}
	}
	if !got[targetLoanID] || !got[returnedLoanID] {
		t.Fatalf("response loan ids = %+v, want target ids %d and %d", got, targetLoanID, returnedLoanID)
	}
}

func TestLoanSurfacesAreMembershipScoped(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	libraryA := seedBookAuthzLibrary(t, database, "Loan Authz A")
	libraryB := seedBookAuthzLibrary(t, database, "Loan Authz B")
	reader := seedBookAuthzPrincipal(t, database, "loan-authz-reader@example.test")
	contributor := seedBookAuthzPrincipal(t, database, "loan-authz-contributor@example.test")
	seedBookAuthzMembership(t, database, libraryA.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryA.ID, contributor.UserID, models.InvitationRoleContributor)

	contactID, err := db.NewContactRepository(database).Create(ctx, &models.Contact{Name: "Loan Authz Contact"})
	if err != nil {
		t.Fatalf("create contact: %v", err)
	}
	bookA, instanceA := createBookInstanceForLoanTestInLibrary(t, ctx, database, libraryA.ID)
	bookB, instanceB := createBookInstanceForLoanTestInLibrary(t, ctx, database, libraryB.ID)

	loanRepo := db.NewLoanRepository(database)
	loanAID, err := loanRepo.Create(ctx, &models.Loan{
		BookInstanceID: instanceA,
		ContactID:      contactID,
		Type:           "lend",
		DateOut:        models.UnixTime{Time: time.Now().UTC()},
	})
	if err != nil {
		t.Fatalf("create visible loan: %v", err)
	}
	loanBID, err := loanRepo.Create(ctx, &models.Loan{
		BookInstanceID: instanceB,
		ContactID:      contactID,
		Type:           "lend",
		DateOut:        models.UnixTime{Time: time.Now().Add(time.Minute).UTC()},
	})
	if err != nil {
		t.Fatalf("create hidden loan: %v", err)
	}

	assertLoanAuthzInstanceList(t, e, "/api/loans?limit=10", bearer(reader.Token), []int64{instanceA})
	assertLoanAuthzInstanceList(t, e, fmt.Sprintf("/api/contacts/%d/loans", contactID), bearer(reader.Token), []int64{instanceA})
	assertLoanAuthzInstanceList(t, e, fmt.Sprintf("/api/books/%d/loans", bookA), bearer(reader.Token), []int64{instanceA})

	rec := doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/loans/%d", loanAID), "", bearer(reader.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("reader visible loan detail status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/loans/%d", loanBID), "", bearer(reader.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("reader hidden loan detail status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	createBody := fmt.Sprintf(`{"bookInstanceId":%d,"contactId":%d,"type":"lend"}`, instanceA, contactID)
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/loans", createBody, bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader create loan status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/loans", createBody, bearer(contributor.Token))
	if rec.Code != http.StatusCreated {
		t.Fatalf("contributor create loan status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	createHiddenBody := fmt.Sprintf(`{"bookInstanceId":%d,"contactId":%d,"type":"lend"}`, instanceB, contactID)
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/loans", createHiddenBody, bearer(contributor.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("contributor hidden create loan status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodPost, fmt.Sprintf("/api/loans/%d/return", loanAID), "", bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader return loan status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPost, fmt.Sprintf("/api/loans/%d/return", loanBID), "", bearer(contributor.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("contributor hidden return loan status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPost, fmt.Sprintf("/api/loans/%d/return", loanAID), "", bearer(contributor.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("contributor return loan status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	// Default test admin is an instance admin and retains global loan visibility.
	assertLoanAuthzInstanceList(t, e, fmt.Sprintf("/api/books/%d/loans", bookB), nil, []int64{instanceB})
}

// seedActiveLoans inserts n active loans with monotonically increasing
// date_out values so the handler's ORDER BY date_out DESC produces a
// deterministic page order. Returns the resulting loan IDs in seed order
// (oldest first).
func seedActiveLoans(t *testing.T, ctx context.Context, database *db.DB, n int) []int64 {
	t.Helper()
	repo := db.NewLoanRepository(database)
	contactRepo := db.NewContactRepository(database)

	contactID, err := contactRepo.Create(ctx, &models.Contact{Name: fmt.Sprintf("Pagination Contact %d", time.Now().UnixNano())})
	if err != nil {
		t.Fatalf("create contact: %v", err)
	}

	base := time.Now().UTC()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		instanceID := createBookInstanceForLoanTest(t, ctx, database)
		loan := &models.Loan{
			BookInstanceID: instanceID,
			ContactID:      contactID,
			Type:           "lend",
			DateOut:        models.UnixTime{Time: base.Add(time.Duration(i) * time.Minute)},
		}
		id, err := repo.Create(ctx, loan)
		if err != nil {
			t.Fatalf("create active loan %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	return ids
}

// seedReturnedLoan inserts one loan and immediately marks it returned so it
// is filtered out of the active-loan list.
func seedReturnedLoan(t *testing.T, ctx context.Context, database *db.DB) int64 {
	t.Helper()
	repo := db.NewLoanRepository(database)
	contactRepo := db.NewContactRepository(database)

	contactID, err := contactRepo.Create(ctx, &models.Contact{Name: fmt.Sprintf("Returned Contact %d", time.Now().UnixNano())})
	if err != nil {
		t.Fatalf("create contact: %v", err)
	}

	instanceID := createBookInstanceForLoanTest(t, ctx, database)
	loan := &models.Loan{
		BookInstanceID: instanceID,
		ContactID:      contactID,
		Type:           "lend",
	}
	id, err := repo.Create(ctx, loan)
	if err != nil {
		t.Fatalf("create returned loan: %v", err)
	}
	if err := repo.Return(ctx, id, models.UnixTime{Time: time.Now().UTC()}); err != nil {
		t.Fatalf("mark loan returned: %v", err)
	}
	return id
}

// createBookInstanceForLoanTest mirrors the db package's
// createTestBookInstanceForLoan helper, scoped here because the latter
// lives in the `db` test package and is unexported.
func createBookInstanceForLoanTest(t *testing.T, ctx context.Context, database *db.DB) int64 {
	t.Helper()
	_, instanceID := createBookInstanceForLoanTestWithBookID(t, ctx, database)
	return instanceID
}

func createBookInstanceForLoanTestWithBookID(t *testing.T, ctx context.Context, database *db.DB) (int64, int64) {
	t.Helper()

	bookRepo := db.NewBookRepository(database)
	bookID, err := bookRepo.Create(ctx, &models.Book{Title: fmt.Sprintf("Loan Test Book %d", time.Now().UnixNano())})
	if err != nil {
		t.Fatalf("create book: %v", err)
	}

	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, ?)`,
		bookID, "hardcover", 1); err != nil {
		t.Fatalf("create edition: %v", err)
	}
	var editionID int64
	if err := database.Writer().QueryRowContext(ctx, `SELECT last_insert_rowid()`).Scan(&editionID); err != nil {
		t.Fatalf("get edition id: %v", err)
	}

	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO book_instances (edition_id, is_active) VALUES (?, ?)`,
		editionID, 1); err != nil {
		t.Fatalf("create book instance: %v", err)
	}
	var instanceID int64
	if err := database.Writer().QueryRowContext(ctx, `SELECT last_insert_rowid()`).Scan(&instanceID); err != nil {
		t.Fatalf("get instance id: %v", err)
	}
	return bookID, instanceID
}

func createBookInstanceForLoanTestInLibrary(t *testing.T, ctx context.Context, database *db.DB, libraryID int64) (int64, int64) {
	t.Helper()

	bookRepo := db.NewBookRepository(database)
	bookID, err := bookRepo.Create(ctx, &models.Book{
		LibraryID: libraryID,
		Title:     fmt.Sprintf("Loan Authz Book %d", time.Now().UnixNano()),
	})
	if err != nil {
		t.Fatalf("create authz book: %v", err)
	}

	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO editions (book_id, format, is_physical) VALUES (?, ?, ?)`,
		bookID, "hardcover", 1); err != nil {
		t.Fatalf("create authz edition: %v", err)
	}
	var editionID int64
	if err := database.Writer().QueryRowContext(ctx, `SELECT last_insert_rowid()`).Scan(&editionID); err != nil {
		t.Fatalf("get authz edition id: %v", err)
	}

	if _, err := database.Writer().ExecContext(ctx,
		`INSERT INTO book_instances (edition_id, is_active) VALUES (?, ?)`,
		editionID, 1); err != nil {
		t.Fatalf("create authz book instance: %v", err)
	}
	var instanceID int64
	if err := database.Writer().QueryRowContext(ctx, `SELECT last_insert_rowid()`).Scan(&instanceID); err != nil {
		t.Fatalf("get authz instance id: %v", err)
	}
	return bookID, instanceID
}

func assertLoanAuthzInstanceList(t *testing.T, e *echo.Echo, path string, headers map[string]string, want []int64) {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			BookInstanceID int64 `json:"bookInstanceId"`
		} `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode %s: %v body=%s", path, err, rec.Body.String())
	}
	if resp.Meta.Total != len(want) {
		t.Fatalf("GET %s total = %d, want %d; body=%s", path, resp.Meta.Total, len(want), rec.Body.String())
	}
	got := make([]int64, 0, len(resp.Data))
	for _, row := range resp.Data {
		got = append(got, row.BookInstanceID)
	}
	if len(got) != len(want) {
		t.Fatalf("GET %s bookInstanceIds = %v, want %v", path, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("GET %s bookInstanceIds = %v, want %v", path, got, want)
		}
	}
}

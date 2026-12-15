package api_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

// TestPersonalRecommendationsAreUserScoped proves the Phase 5 per-user personal
// recommendation behavior end-to-end: a recommendation is owned by the caller;
// the per-book and per-contact list routes return only the caller's own
// recommendations; another user cannot read or delete the caller's
// recommendation (cross-user → 404) while the victim row survives; the owner
// can; two users can each recommend the SAME book to the SAME contact; and
// unauthenticated calls are rejected with 401.
func TestPersonalRecommendationsAreUserScoped(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)

	bookID := seedPersonalRecScopeBook(t, database)
	libraryID := mustBookAuthzBookLibraryID(t, database, bookID)
	second := seedBookAuthzPrincipal(t, database, "personal-rec-scope-second@example.test")
	seedBookAuthzMembership(t, database, libraryID, second.UserID, models.InvitationRoleReader)
	contactID := seedPersonalRecScopeContact(t, database)
	bookPath := "/api/books/" + strconv.FormatInt(bookID, 10)
	contactPath := "/api/contacts/" + strconv.FormatInt(contactID, 10)

	// Default admin (auto-injected bearer) recommends the book to the contact.
	adminRecID := createPersonalRec(t, e, nil, bookID, contactID, "admin note")

	// Second user recommends the SAME book to the SAME contact: the composite
	// UNIQUE(user_id, book_id, contact_id) must allow a second owner.
	secondRecID := createPersonalRec(t, e, bearer(second.Token), bookID, contactID, "second user note")
	if secondRecID == adminRecID {
		t.Fatalf("second user recommendation id = %d equals admin's; want distinct per-user rows", secondRecID)
	}

	// Per-book list isolation: each user sees only their own recommendation.
	if ids := listPersonalRecIDs(t, e, nil, bookPath+"/personal-recommendations"); !containsOnlyID(ids, adminRecID) {
		t.Fatalf("admin per-book recommendations = %v, want only %d", ids, adminRecID)
	}
	if ids := listPersonalRecIDs(t, e, bearer(second.Token), bookPath+"/personal-recommendations"); !containsOnlyID(ids, secondRecID) {
		t.Fatalf("second user per-book recommendations = %v, want only %d", ids, secondRecID)
	}

	// Per-contact list isolation: each user sees only their own recommendation.
	if ids := listPersonalRecIDs(t, e, nil, contactPath+"/personal-recommendations"); !containsOnlyID(ids, adminRecID) {
		t.Fatalf("admin per-contact recommendations = %v, want only %d", ids, adminRecID)
	}
	if ids := listPersonalRecIDs(t, e, bearer(second.Token), contactPath+"/personal-recommendations"); !containsOnlyID(ids, secondRecID) {
		t.Fatalf("second user per-contact recommendations = %v, want only %d", ids, secondRecID)
	}

	// GetByID owner success path.
	rec := doRequest(t, e, http.MethodGet, "/api/personal-recommendations/"+strconv.FormatInt(adminRecID, 10), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin GetByID(own) status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	// Cross-user GetByID → 404 (second user cannot read admin's recommendation).
	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/personal-recommendations/"+strconv.FormatInt(adminRecID, 10), "", bearer(second.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user GetByID status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	// Cross-user Delete → 404, and the admin's row must survive.
	rec = doRequestWithHeaders(t, e, http.MethodDelete, "/api/personal-recommendations/"+strconv.FormatInt(adminRecID, 10), "", bearer(second.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-user delete status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequest(t, e, http.MethodGet, "/api/personal-recommendations/"+strconv.FormatInt(adminRecID, 10), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin GetByID(own) after cross-user delete status = %d, want 200 (victim row must survive). body=%s", rec.Code, rec.Body.String())
	}

	// The owner CAN delete its own recommendation.
	rec = doRequest(t, e, http.MethodDelete, "/api/personal-recommendations/"+strconv.FormatInt(adminRecID, 10), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("owner delete status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	if ids := listPersonalRecIDs(t, e, nil, bookPath+"/personal-recommendations"); len(ids) != 0 {
		t.Fatalf("admin per-book recommendations after owner delete = %v, want empty", ids)
	}
	// Second user's recommendation is unaffected by admin's delete.
	if ids := listPersonalRecIDs(t, e, bearer(second.Token), bookPath+"/personal-recommendations"); !containsOnlyID(ids, secondRecID) {
		t.Fatalf("second user per-book recommendations after admin owner delete = %v, want only %d", ids, secondRecID)
	}

	// Unauthenticated → 401 on all five routes.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, bookPath + "/recommend", `{"contactId":` + strconv.FormatInt(contactID, 10) + `,"note":"x"}`},
		{http.MethodGet, "/api/personal-recommendations/" + strconv.FormatInt(secondRecID, 10), ""},
		{http.MethodGet, bookPath + "/personal-recommendations", ""},
		{http.MethodGet, contactPath + "/personal-recommendations", ""},
		{http.MethodDelete, "/api/personal-recommendations/" + strconv.FormatInt(secondRecID, 10), ""},
	} {
		rec = doRequestWithHeaders(t, e, tc.method, tc.path, tc.body, bearer("definitely-not-a-valid-token"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s %s status = %d, want 401. body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// --- helpers -----------------------------------------------------------------

func createPersonalRec(t *testing.T, e *echo.Echo, headers map[string]string, bookID, contactID int64, note string) int64 {
	t.Helper()
	body := `{"contactId":` + strconv.FormatInt(contactID, 10) + `,"note":"` + note + `"}`
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/books/"+strconv.FormatInt(bookID, 10)+"/recommend", body, headers)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create personal recommendation status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.ID <= 0 {
		t.Fatalf("create personal recommendation returned id = %d, want > 0", resp.Data.ID)
	}
	return resp.Data.ID
}

func listPersonalRecIDs(t *testing.T, e *echo.Echo, headers map[string]string, path string) []int64 {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("list personal recommendations %q status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	out := make([]int64, 0, len(resp.Data))
	for _, d := range resp.Data {
		out = append(out, d.ID)
	}
	return out
}

func containsOnlyID(ids []int64, want int64) bool {
	return len(ids) == 1 && ids[0] == want
}

func seedPersonalRecScopeBook(t *testing.T, database *db.DB) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	if err := database.Writer().QueryRowContext(context.Background(), query,
		"Personal Recommendation Scope Book", "manual", models.MediaTypeUnknown,
		int64(1_700_000_000_000), int64(1_700_000_000_000),
	).Scan(&id); err != nil {
		t.Fatalf("seeding personal recommendation scope book: %v", err)
	}
	return id
}

func seedPersonalRecScopeContact(t *testing.T, database *db.DB) int64 {
	t.Helper()
	id, err := db.NewContactRepository(database).Create(context.Background(), &models.Contact{
		Name: "Personal Recommendation Scope Contact",
	})
	if err != nil {
		t.Fatalf("seeding personal recommendation scope contact: %v", err)
	}
	return id
}

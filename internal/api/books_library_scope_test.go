package api_test

// The libraryId catalog scope on GET /api/books and GET /api/search
// (Focus item M2, #372). A scoped request names one library: active members
// and instance admins browse it, and a revoked or missing membership answers
// 403 so a client holding a stale library selection learns that its access
// ended instead of silently seeing an empty shelf.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

type libraryScopeListWire struct {
	Data []struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"data"`
	Meta struct {
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	} `json:"meta"`
}

type libraryScopeErrorWire struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func scopedListIDs(t *testing.T, e *echo.Echo, headers map[string]string, path string) libraryScopeListWire {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
	}
	var parsed libraryScopeListWire
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("%s body is not a list response: %v. body=%s", path, err, rec.Body.String())
	}
	return parsed
}

func wantScopedListIDs(t *testing.T, e *echo.Echo, headers map[string]string, path string, want []int64) {
	t.Helper()
	parsed := scopedListIDs(t, e, headers, path)
	got := make([]int64, 0, len(parsed.Data))
	for _, book := range parsed.Data {
		got = append(got, book.ID)
	}
	if len(got) != len(want) {
		t.Fatalf("%s book ids = %v, want %v (meta.total=%d)", path, got, want, parsed.Meta.Total)
	}
	for i, id := range want {
		if got[i] != id {
			t.Fatalf("%s book ids = %v, want %v", path, got, want)
		}
	}
}

func assertScopedStatus(t *testing.T, e *echo.Echo, headers map[string]string, path string, wantStatus int) {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if rec.Code != wantStatus {
		t.Fatalf("%s status = %d, want %d. body=%s", path, rec.Code, wantStatus, rec.Body.String())
	}
	if wantStatus != http.StatusForbidden {
		return
	}
	var parsed libraryScopeErrorWire
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("%s body is not an error response: %v. body=%s", path, err, rec.Body.String())
	}
	if parsed.Error.Code != http.StatusForbidden || parsed.Error.Message != "forbidden" {
		t.Fatalf("%s error = %+v, want code 403 with the forbidden-message contract", path, parsed.Error)
	}
}

func TestLibraryScopedCatalogRequiresActiveMembership(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)

	libraryA := seedBookAuthzLibrary(t, database, "Scoped Catalog A")
	libraryB := seedBookAuthzLibrary(t, database, "Scoped Catalog B")
	member := seedBookAuthzPrincipal(t, database, "scoped-catalog-member@example.test")
	revoked := seedBookAuthzPrincipal(t, database, "scoped-catalog-revoked@example.test")
	seedBookAuthzMembership(t, database, libraryA.ID, member.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryA.ID, revoked.UserID, models.InvitationRoleRevoked)

	bookA := seedBookAuthzBook(t, database, models.Book{
		LibraryID: libraryA.ID,
		Title:     "Scoped Alpha Needle",
		Source:    "manual",
		MediaType: models.MediaTypeDigital,
	})
	seedBookAuthzBook(t, database, models.Book{
		LibraryID: libraryB.ID,
		Title:     "Scoped Beta Needle",
		Source:    "manual",
		MediaType: models.MediaTypeDigital,
	})

	scopedPath := fmt.Sprintf("/api/books?libraryId=%d", libraryA.ID)

	// The named library's scope answers per principal role; the request is
	// independent, so every case runs even when one fails.
	tests := []struct {
		name               string
		headers            map[string]string
		want               []int64
		wantErr            int
		scopedPathOverride string
	}{
		{name: "active member sees only the named library", headers: bearer(member.Token), want: []int64{bookA}},
		{name: "revoked membership answers 403", headers: bearer(revoked.Token), wantErr: http.StatusForbidden},
		{name: "non-member answers 403", headers: bearer(seedBookAuthzPrincipal(t, database, "scoped-catalog-stranger@example.test").Token), wantErr: http.StatusForbidden},
		{name: "instance admin keeps global visibility, scoped", headers: nil, want: []int64{bookA}},
		{name: "unscoped list keeps the union behavior", headers: bearer(member.Token), want: []int64{bookA}, scopedPathOverride: "/api/books"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.scopedPathOverride
			if path == "" {
				path = scopedPath
			}
			if tc.wantErr != 0 {
				assertScopedStatus(t, e, tc.headers, path, tc.wantErr)
				return
			}
			wantScopedListIDs(t, e, tc.headers, path, tc.want)
		})
	}
}

func TestLibraryScopedSearchRequiresActiveMembership(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)

	libraryA := seedBookAuthzLibrary(t, database, "Scoped Search A")
	libraryB := seedBookAuthzLibrary(t, database, "Scoped Search B")
	member := seedBookAuthzPrincipal(t, database, "scoped-search-member@example.test")
	revoked := seedBookAuthzPrincipal(t, database, "scoped-search-revoked@example.test")
	seedBookAuthzMembership(t, database, libraryA.ID, member.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryA.ID, revoked.UserID, models.InvitationRoleRevoked)

	bookA := seedBookAuthzBook(t, database, models.Book{
		LibraryID: libraryA.ID,
		Title:     "Scoped Search Alpha Needle",
		Source:    "manual",
		MediaType: models.MediaTypeDigital,
	})
	seedBookAuthzBook(t, database, models.Book{
		LibraryID: libraryB.ID,
		Title:     "Scoped Search Beta Needle",
		Source:    "manual",
		MediaType: models.MediaTypeDigital,
	})

	scopedPath := fmt.Sprintf("/api/search?q=Needle&libraryId=%d", libraryA.ID)

	tests := []struct {
		name    string
		headers map[string]string
		want    []int64
		wantErr int
	}{
		{name: "active member searches only the named library", headers: bearer(member.Token), want: []int64{bookA}},
		{name: "revoked membership answers 403", headers: bearer(revoked.Token), wantErr: http.StatusForbidden},
		{name: "instance admin searches the named library", headers: nil, want: []int64{bookA}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantErr != 0 {
				assertScopedStatus(t, e, tc.headers, scopedPath, tc.wantErr)
				return
			}
			wantScopedListIDs(t, e, tc.headers, scopedPath, tc.want)
		})
	}
}

func TestLibraryScopedCatalogIncludesLegacyDefaultLibraryRows(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)

	member := seedBookAuthzPrincipal(t, database, "scoped-legacy-member@example.test")
	seedBookAuthzMembership(t, database, models.DefaultLibraryID, member.UserID, models.InvitationRoleReader)
	book := seedBookAuthzBook(t, database, models.Book{
		Title:     "Legacy Zero Needle",
		Source:    "manual",
		MediaType: models.MediaTypeDigital,
	})

	// Migration 040 gave books.library_id its foreign key and writes
	// normalize to the default library, so a book row carrying the legacy
	// zero id survives only in pre-040 databases and test doubles. Reproduce
	// that shape inside the schema's rules: the sentinel library row with
	// id 0, then the book row that points at it. This is the shape
	// libraryFilterSQL and the visibility normalization defend against, and
	// the scoped predicate must match their treatment of it.
	ctx := t.Context()
	seedLibrary := database.Dialect().RewritePlaceholders(
		"INSERT INTO libraries (id, name, created_at, updated_at) VALUES (0, 'Legacy Sentinel', ?, ?)",
	)
	now := models.Now().Time.UnixMilli()
	if _, err := database.Writer().ExecContext(ctx, seedLibrary, now, now); err != nil {
		t.Fatalf("seeding the legacy sentinel library: %v", err)
	}
	rewrite := database.Dialect().RewritePlaceholders(
		"UPDATE books SET library_id = 0 WHERE id = ?",
	)
	if _, err := database.Writer().ExecContext(ctx, rewrite, book); err != nil {
		t.Fatalf("rewriting book %d to the legacy library: %v", book, err)
	}

	t.Run("default-library scope includes legacy zero rows", func(t *testing.T) {
		wantScopedListIDs(t, e, bearer(member.Token), "/api/books?libraryId=1", []int64{book})
	})
	t.Run("default-library search includes legacy zero rows", func(t *testing.T) {
		wantScopedListIDs(t, e, bearer(member.Token), "/api/search?q=Legacy&libraryId=1", []int64{book})
	})
	t.Run("instance admin sees the legacy row in the default-library scope", func(t *testing.T) {
		wantScopedListIDs(t, e, nil, "/api/books?libraryId=1", []int64{book})
	})
	t.Run("another library's scope excludes the legacy row", func(t *testing.T) {
		other := seedBookAuthzLibrary(t, database, "Scoped Legacy B")
		wantScopedListIDs(t, e, nil, fmt.Sprintf("/api/books?libraryId=%d", other.ID), nil)
	})
}

func TestLibraryScopedCatalogRejectsInvalidLibraryID(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	for _, tc := range []struct {
		name, value string
	}{
		{"not a number", "libraryId=abc"},
		{"zero", "libraryId=0"},
		{"negative", "libraryId=-3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, path := range []string{"/api/books", "/api/search?q=needle"} {
				separator := "?"
				if strings.Contains(path, "?") {
					separator = "&"
				}
				rec := doRequest(t, e, http.MethodGet, path+separator+tc.value, "")
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("%s%s%s status = %d, want 400. body=%s", path, separator, tc.value, rec.Code, rec.Body.String())
				}
			}
		})
	}
}

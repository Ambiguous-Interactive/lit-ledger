package api_test

// The book detail payload's coverImagePath admin/reader split (#2). The
// field names the server's Calibre library layout, so it is operator-facing:
// the list DTO never carries it, and the GET/PUT /api/books/{id} detail
// payload strips it for callers who may not administer the book's library.
// Instance admins and the book's library admins keep receiving it for the
// BookForm admin edit pre-fill.

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const coverPathScopeNeedle = "Smith/Author/Cover Scope Book/cover.jpg"

// TestBookDetailCoverImagePathVisibilityByRole pins the payload split:
// members see the book but not its filesystem path, admins of the book's
// library (and instance admins) see both, and callers outside the book's
// library keep the existing 404-invisible rule.
func TestBookDetailCoverImagePathVisibilityByRole(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)

	libraryA := seedBookAuthzLibrary(t, database, "Cover Path Scope A")
	libraryB := seedBookAuthzLibrary(t, database, "Cover Path Scope B")
	reader := seedBookAuthzPrincipal(t, database, "cover-path-reader@example.test")
	libAdmin := seedBookAuthzPrincipal(t, database, "cover-path-libadmin@example.test")
	otherAdmin := seedBookAuthzPrincipal(t, database, "cover-path-otheradmin@example.test")

	seedBookAuthzMembership(t, database, libraryA.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryA.ID, libAdmin.UserID, models.InvitationRoleLibraryAdmin)
	seedBookAuthzMembership(t, database, libraryB.ID, otherAdmin.UserID, models.InvitationRoleLibraryAdmin)

	book := seedBookAuthzBook(t, database, models.Book{
		LibraryID:      libraryA.ID,
		Title:          "Cover Scope Book",
		CoverImagePath: coverPathScopeNeedle,
		Source:         "manual",
	})

	tests := []struct {
		name          string
		headers       map[string]string
		wantStatus    int
		wantCoverPath bool
		// wantCoverValue is asserted only when wantCoverPath is true.
		wantCoverValue string
	}{
		{
			name:       "plain reader of the book's library omits the key",
			headers:    bearer(reader.Token),
			wantStatus: http.StatusOK,
		},
		{
			name:           "library admin of the book's library sees the path",
			headers:        bearer(libAdmin.Token),
			wantStatus:     http.StatusOK,
			wantCoverPath:  true,
			wantCoverValue: coverPathScopeNeedle,
		},
		{
			name:           "instance admin sees the path",
			headers:        nil,
			wantStatus:     http.StatusOK,
			wantCoverPath:  true,
			wantCoverValue: coverPathScopeNeedle,
		},
		{
			name:       "library admin of a different library cannot see the book at all",
			headers:    bearer(otherAdmin.Token),
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", book), "", tc.headers)
			if rec.Code != tc.wantStatus {
				t.Fatalf("GET /api/books/%d status = %d, want %d. body=%s", book, rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantStatus != http.StatusOK {
				return
			}
			// Decode into a raw map so the assertion is key ABSENCE on the
			// wire, not just a zero value after a typed decode.
			var raw map[string]any
			parseJSON(t, rec.Body, &raw)
			data, ok := raw["data"].(map[string]any)
			if !ok {
				t.Fatalf("data not a map: %T", raw["data"])
			}
			value, present := data["coverImagePath"]
			if present != tc.wantCoverPath {
				t.Fatalf("coverImagePath present = %v (value %v), want present = %v. body=%s",
					present, value, tc.wantCoverPath, rec.Body.String())
			}
			if tc.wantCoverPath && value != tc.wantCoverValue {
				t.Fatalf("coverImagePath = %v, want %q", value, tc.wantCoverValue)
			}
		})
	}
}

// TestBookDetailCoverPathStripDoesNotAffectContributorWrites proves the
// strip is read-side only. A contributor's PUT still accepts coverImagePath,
// and a PUT body that omits the key — exactly what the web BookForm sends
// when the field is not shown — preserves the stored column instead of
// clearing it. The PUT response is a detail payload, so the key must be
// absent there for the non-admin contributor too.
func TestBookDetailCoverPathStripDoesNotAffectContributorWrites(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	library := seedBookAuthzLibrary(t, database, "Cover Path Scope Writes")
	contributor := seedBookAuthzPrincipal(t, database, "cover-path-contributor@example.test")
	seedBookAuthzMembership(t, database, library.ID, contributor.UserID, models.InvitationRoleContributor)

	book := seedBookAuthzBook(t, database, models.Book{
		LibraryID:      library.ID,
		Title:          "Contributor Cover Book",
		CoverImagePath: coverPathScopeNeedle,
		Source:         "manual",
	})

	// Title-only PUT with no coverImagePath key (the BookForm body when the
	// pre-fill is absent): succeeds and must not clear the stored column.
	rec := doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d", book), `{"title":"Retitled"}`, bearer(contributor.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("contributor PUT status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	stored, err := db.NewBookRepository(database).GetByID(t.Context(), book)
	if err != nil {
		t.Fatalf("fetching stored book: %v", err)
	}
	if stored.CoverImagePath != coverPathScopeNeedle {
		t.Fatalf("stored coverImagePath = %q, want preserved %q", stored.CoverImagePath, coverPathScopeNeedle)
	}

	var raw map[string]any
	parseJSON(t, rec.Body, &raw)
	data, ok := raw["data"].(map[string]any)
	if !ok {
		t.Fatalf("PUT data not a map: %T", raw["data"])
	}
	if value, present := data["coverImagePath"]; present {
		t.Fatalf("contributor PUT response carries coverImagePath = %v, want the key absent", value)
	}

	// The contributor can still set a new path explicitly.
	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d", book), `{"coverImagePath":"New/Path/cover.jpg"}`, bearer(contributor.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("contributor cover PUT status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	stored, err = db.NewBookRepository(database).GetByID(t.Context(), book)
	if err != nil {
		t.Fatalf("fetching stored book after cover PUT: %v", err)
	}
	if stored.CoverImagePath != "New/Path/cover.jpg" {
		t.Fatalf("stored coverImagePath = %q, want New/Path/cover.jpg", stored.CoverImagePath)
	}
}

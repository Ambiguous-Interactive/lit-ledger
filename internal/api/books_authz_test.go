package api_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

type bookAuthzPrincipal struct {
	UserID int64
	Token  string
}

type bookAuthzIDRow struct {
	ID int64 `json:"id"`
}

func TestBooksReadSurfacesAreMembershipScoped(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	libraryA := seedBookAuthzLibrary(t, database, "Books Authz A")
	libraryB := seedBookAuthzLibrary(t, database, "Books Authz B")
	alice := seedBookAuthzPrincipal(t, database, "books-authz-alice@example.test")
	bob := seedBookAuthzPrincipal(t, database, "books-authz-bob@example.test")
	revoked := seedBookAuthzPrincipal(t, database, "books-authz-revoked@example.test")
	noMember := seedBookAuthzPrincipal(t, database, "books-authz-nomember@example.test")

	seedBookAuthzMembership(t, database, libraryA.ID, alice.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryB.ID, bob.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryA.ID, revoked.UserID, models.InvitationRoleRevoked)

	bookA := seedBookAuthzBook(t, database, models.Book{
		LibraryID:   libraryA.ID,
		Title:       "Alpha VisibilityNeedle",
		Description: "visible only to library A readers",
		Source:      "manual",
		MediaType:   models.MediaTypeDigital,
	})
	bookB := seedBookAuthzBook(t, database, models.Book{
		LibraryID:   libraryB.ID,
		Title:       "Beta VisibilityNeedle",
		Description: "visible only to library B readers",
		Source:      "librarything",
		MediaType:   models.MediaTypePhysical,
	})

	assertBookAuthzListIDs(t, e, bearer(alice.Token), []int64{bookA})
	assertBookAuthzListIDs(t, e, bearer(bob.Token), []int64{bookB})
	assertBookAuthzListIDs(t, e, bearer(revoked.Token), nil)
	assertBookAuthzListIDs(t, e, bearer(noMember.Token), nil)
	assertBookAuthzListIDs(t, e, nil, []int64{bookA, bookB})

	assertBookAuthzSearchIDs(t, e, bearer(alice.Token), []int64{bookA})
	assertBookAuthzSearchIDs(t, e, bearer(bob.Token), []int64{bookB})
	assertBookAuthzSearchIDs(t, e, bearer(revoked.Token), nil)

	rec := doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", bookB), "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("alice detail for library B status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", bookB), "", bearer(bob.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("bob detail for library B status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d", bookA), "", bearer(revoked.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("revoked detail for library A status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	assertBookAuthzSourceCounts(t, e, bearer(alice.Token), map[string]int{
		"manual":       1,
		"librarything": 0,
	}, 1)
	assertBookAuthzMediaCounts(t, e, bearer(alice.Token), map[string]int{
		models.MediaTypeDigital:  1,
		models.MediaTypePhysical: 0,
	}, 1)

	if got := mustBookAuthzLibraryCount(t, ctx, database, libraryA.ID); got != 1 {
		t.Fatalf("library A book rows = %d, want 1", got)
	}
}

func TestBookMetadataUpdatePreservesMediaType(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	id := seedBookAuthzBook(t, database, models.Book{Title: "Original", MediaType: models.MediaTypeBoth})
	// Reject even a no-op assignment. A metadata save that includes this
	// column can replace classifications changed after the handler's read.
	if _, err := database.Writer().ExecContext(t.Context(), `
		CREATE TRIGGER reject_media_type_edit BEFORE UPDATE OF media_type ON books
		BEGIN SELECT RAISE(ABORT, 'metadata update rewrites media_type'); END`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, body, title string
	}{
		{"metadata only", `{"title":"Retitled"}`, "Retitled"},
		{"cover and metadata", `{"coverImageUrl":"https://example.test/cover.jpg","title":"New cover"}`, "New cover"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d", id), tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("metadata update returned %d, want 200: %s", rec.Code, rec.Body)
			}
			book, err := db.NewBookRepository(database).GetByID(t.Context(), id)
			if err != nil || book.Title != tc.title || book.MediaType != models.MediaTypeBoth {
				t.Fatalf("updated book = %+v, error = %v, want title %q and mixed media", book, err, tc.title)
			}
		})
	}
}

func TestBookMediaReadSurfacesRequireLibraryMembership(t *testing.T) {
	t.Parallel()

	e, libraryRoot, database := setupCoverTestServer(t)
	libraryA := seedBookAuthzLibrary(t, database, "Books Media Authz A")
	libraryB := seedBookAuthzLibrary(t, database, "Books Media Authz B")
	alice := seedBookAuthzPrincipal(t, database, "books-media-authz-alice@example.test")
	seedBookAuthzMembership(t, database, libraryA.ID, alice.UserID, models.InvitationRoleReader)

	coverA := filepath.Join("Author A", "Book A", "cover.jpg")
	coverB := filepath.Join("Author B", "Book B", "cover.jpg")
	formatA := filepath.Join("Author A", "Book A", "book.epub")
	formatB := filepath.Join("Author B", "Book B", "book.epub")
	writeBookAuthzFile(t, libraryRoot, coverA, []byte{0xff, 0xd8, 0xff, 0xe0})
	writeBookAuthzFile(t, libraryRoot, coverB, []byte{0xff, 0xd8, 0xff, 0xe1})
	writeBookAuthzFile(t, libraryRoot, formatA, []byte("accessible epub"))
	writeBookAuthzFile(t, libraryRoot, formatB, []byte("hidden epub"))

	bookA := seedBookAuthzBook(t, database, models.Book{
		LibraryID:      libraryA.ID,
		Title:          "Accessible Media Book",
		CoverImagePath: coverA,
		Source:         "manual",
		MediaType:      models.MediaTypeDigital,
	})
	bookB := seedBookAuthzBook(t, database, models.Book{
		LibraryID:      libraryB.ID,
		Title:          "Hidden Media Book",
		CoverImagePath: coverB,
		Source:         "manual",
		MediaType:      models.MediaTypeDigital,
	})
	seedBookFormats(t, database, bookA, []models.BookFormat{{BookID: bookA, Format: "epub", RelativePath: formatA, SizeBytes: 15}})
	seedBookFormats(t, database, bookB, []models.BookFormat{{BookID: bookB, Format: "epub", RelativePath: formatB, SizeBytes: 11}})

	rec := doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/cover", bookA), "", "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("accessible cover status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/cover", bookB), "", "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden cover status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats", bookA), "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("accessible formats status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats", bookB), "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden formats status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookA), "", "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("accessible download status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "accessible epub" {
		t.Fatalf("accessible download body = %q, want file payload", rec.Body.String())
	}
	rec = doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/formats/epub/download", bookB), "", "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden download status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	// Default test admin is an instance admin and therefore keeps global
	// read visibility for the local-first admin workflow.
	rec = doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/cover", bookB), "", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("instance admin hidden-library cover status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
}

func TestBookMutationSurfacesRequireEditableMembership(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	libraryA := seedBookAuthzLibrary(t, database, "Books Mutation Authz A")
	libraryB := seedBookAuthzLibrary(t, database, "Books Mutation Authz B")
	reader := seedBookAuthzPrincipal(t, database, "books-mutation-reader@example.test")
	contributor := seedBookAuthzPrincipal(t, database, "books-mutation-contributor@example.test")

	seedBookAuthzMembership(t, database, libraryA.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, libraryA.ID, contributor.UserID, models.InvitationRoleContributor)

	bookA := seedBookAuthzBook(t, database, models.Book{
		LibraryID: libraryA.ID,
		Title:     "Editable Membership Book",
		Source:    "manual",
	})
	bookB := seedBookAuthzBook(t, database, models.Book{
		LibraryID: libraryB.ID,
		Title:     "Hidden Mutation Book",
		Source:    "manual",
	})

	createBody := fmt.Sprintf(`{"title":"Reader Cannot Create","libraryId":%d}`, libraryA.ID)
	rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/books", createBody, bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader create status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	createBody = fmt.Sprintf(`{"title":"Contributor Can Create","libraryId":%d}`, libraryA.ID)
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/books", createBody, bearer(contributor.Token))
	if rec.Code != http.StatusCreated {
		t.Fatalf("contributor create status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &createResp)
	createdID := createResp.Data.ID

	createBody = fmt.Sprintf(`{"title":"Contributor Cannot Cross Create","libraryId":%d}`, libraryB.ID)
	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/books", createBody, bearer(contributor.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("contributor cross-library create status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/books", `{"title":"Contributor Needs Library"}`, bearer(contributor.Token))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("contributor create without library status = %d, want 400. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodPost, "/api/books", `{"title":"Instance Admin Legacy Create"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("instance admin create without library status = %d, want 201. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d", bookA), `{"title":"Reader Cannot Update"}`, bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader update status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d", bookB), `{"title":"Contributor Cannot See B"}`, bearer(contributor.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("contributor hidden update status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d", bookA), `{"title":"Contributor Updated"}`, bearer(contributor.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("contributor update status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	updated, err := db.NewBookRepository(database).GetByID(ctx, bookA)
	if err != nil {
		t.Fatalf("fetching updated book %d: %v", bookA, err)
	}
	if updated.Title != "Contributor Updated" {
		t.Fatalf("updated title = %q, want Contributor Updated", updated.Title)
	}

	relationshipsBody := `{"authorIds":[],"categoryIds":[],"tagIds":[]}`
	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d/relationships", bookA), relationshipsBody, bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader relationships status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d/relationships", bookA), relationshipsBody, bearer(contributor.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("contributor relationships status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/books/%d", bookA), "", bearer(reader.Token))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("reader delete status = %d, want 403. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/books/%d", bookB), "", bearer(contributor.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("contributor hidden delete status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/books/%d", createdID), "", bearer(contributor.Token))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("contributor delete status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
}

func TestUserContentSurfacesRequireVisibleBooks(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	libraryA := seedBookAuthzLibrary(t, database, "User Content Authz A")
	libraryB := seedBookAuthzLibrary(t, database, "User Content Authz B")
	alice := seedBookAuthzPrincipal(t, database, "user-content-authz-alice@example.test")
	seedBookAuthzMembership(t, database, libraryA.ID, alice.UserID, models.InvitationRoleReader)

	bookA := seedBookAuthzBook(t, database, models.Book{LibraryID: libraryA.ID, Title: "Visible User Content", Source: "manual"})
	bookB := seedBookAuthzBook(t, database, models.Book{LibraryID: libraryB.ID, Title: "Hidden User Content", Source: "manual"})

	ratingRepo := db.NewUserRatingRepository(database)
	if err := ratingRepo.Upsert(ctx, alice.UserID, &models.UserRating{BookID: bookA, Rating: 5}); err != nil {
		t.Fatalf("upserting visible rating: %v", err)
	}
	if err := ratingRepo.Upsert(ctx, alice.UserID, &models.UserRating{BookID: bookB, Rating: 1}); err != nil {
		t.Fatalf("upserting hidden rating: %v", err)
	}
	reviewRepo := db.NewUserReviewRepository(database)
	if _, err := reviewRepo.Create(ctx, alice.UserID, &models.UserReview{BookID: bookA, ReviewText: "visible"}); err != nil {
		t.Fatalf("creating visible review: %v", err)
	}
	if _, err := reviewRepo.Create(ctx, alice.UserID, &models.UserReview{BookID: bookB, ReviewText: "hidden"}); err != nil {
		t.Fatalf("creating hidden review: %v", err)
	}
	statusRepo := db.NewReadingStatusRepository(database)
	if err := statusRepo.Upsert(ctx, alice.UserID, &models.ReadingStatus{BookID: bookA, Status: "reading"}); err != nil {
		t.Fatalf("upserting visible reading status: %v", err)
	}
	if err := statusRepo.Upsert(ctx, alice.UserID, &models.ReadingStatus{BookID: bookB, Status: "read"}); err != nil {
		t.Fatalf("upserting hidden reading status: %v", err)
	}
	contactID := seedBookAuthzContact(t, database, "User Content Contact")
	personalRecRepo := db.NewPersonalRecommendationRepository(database)
	visiblePersonal := &models.PersonalRecommendation{BookID: bookA, ContactID: contactID, Note: "visible"}
	if _, err := personalRecRepo.Create(ctx, alice.UserID, visiblePersonal); err != nil {
		t.Fatalf("creating visible personal recommendation: %v", err)
	}
	hiddenPersonal := &models.PersonalRecommendation{BookID: bookB, ContactID: contactID, Note: "hidden"}
	if _, err := personalRecRepo.Create(ctx, alice.UserID, hiddenPersonal); err != nil {
		t.Fatalf("creating hidden personal recommendation: %v", err)
	}

	rec := doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/rating", bookA), "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("visible rating status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/rating", bookB), "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden rating status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d/rating", bookB), `{"rating":4}`, bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden rating write status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	assertBookAuthzBookIDList(t, e, "/api/ratings", bearer(alice.Token), []int64{bookA})
	assertBookAuthzBookIDList(t, e, "/api/reviews", bearer(alice.Token), []int64{bookA})
	assertBookAuthzBookIDList(t, e, "/api/reading-status", bearer(alice.Token), []int64{bookA})
	assertBookAuthzBookIDList(t, e, "/api/reading-status?status=reading", bearer(alice.Token), []int64{bookA})
	assertBookAuthzBookIDList(t, e, fmt.Sprintf("/api/contacts/%d/personal-recommendations", contactID), bearer(alice.Token), []int64{bookA})

	progressRepo := db.NewReadingProgressRepository(database)
	if _, err := progressRepo.Upsert(ctx, alice.UserID, &models.ReadingProgress{BookID: bookA, Percentage: 0.25, Device: "visible", DeviceID: "visible-1"}); err != nil {
		t.Fatalf("upserting visible reading progress: %v", err)
	}
	if _, err := progressRepo.Upsert(ctx, alice.UserID, &models.ReadingProgress{BookID: bookB, Percentage: 0.75, Device: "hidden", DeviceID: "hidden-1"}); err != nil {
		t.Fatalf("upserting hidden reading progress: %v", err)
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/progress", bookA), "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("visible progress status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/progress", bookB), "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden progress status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d/progress", bookB), `{"percentage":0.5}`, bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden progress write status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, "/api/reading-status/counts", "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("reading status counts status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var counts map[string]int
	parseJSON(t, rec.Body, &counts)
	if counts["reading"] != 1 || counts["read"] != 0 {
		t.Fatalf("reading status counts = %v, want only visible reading count", counts)
	}

	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/personal-recommendations/%d", visiblePersonal.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("visible personal recommendation status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodGet, fmt.Sprintf("/api/personal-recommendations/%d", hiddenPersonal.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden personal recommendation status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPost, fmt.Sprintf("/api/books/%d/recommend", bookB), fmt.Sprintf(`{"contactId":%d,"note":"hidden"}`, contactID), bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden personal recommendation create status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodDelete, fmt.Sprintf("/api/personal-recommendations/%d", hiddenPersonal.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden personal recommendation delete status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
}

func TestRecentRecommendationsRequireVisibleBooks(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	ctx := context.Background()

	libraryA := seedBookAuthzLibrary(t, database, "Recent Recommendation Authz A")
	libraryB := seedBookAuthzLibrary(t, database, "Recent Recommendation Authz B")
	alice := seedBookAuthzPrincipal(t, database, "recent-recommendation-authz-alice@example.test")
	seedBookAuthzMembership(t, database, libraryA.ID, alice.UserID, models.InvitationRoleReader)

	bookA := seedBookAuthzBook(t, database, models.Book{LibraryID: libraryA.ID, Title: "Visible Recommendation Source", Source: "manual"})
	bookB := seedBookAuthzBook(t, database, models.Book{LibraryID: libraryB.ID, Title: "Hidden Recommendation Source", Source: "manual"})

	recRepo := db.NewRecommendationRepository(database)
	visible := &models.Recommendation{
		BookID:      bookA,
		Title:       "Visible Recent Recommendation",
		Confidence:  0.9,
		Source:      "manual",
		GeneratedAt: models.Now(),
	}
	if _, err := recRepo.Create(ctx, visible); err != nil {
		t.Fatalf("creating visible recommendation: %v", err)
	}
	hidden := &models.Recommendation{
		BookID:      bookB,
		Title:       "Hidden Recent Recommendation",
		Confidence:  0.8,
		Source:      "manual",
		GeneratedAt: models.Now(),
	}
	if _, err := recRepo.Create(ctx, hidden); err != nil {
		t.Fatalf("creating hidden recommendation: %v", err)
	}

	assertBookAuthzBookIDList(t, e, "/api/recommendations", bearer(alice.Token), []int64{bookA})

	rec := doRequestWithHeaders(t, e, http.MethodPost, fmt.Sprintf("/api/recommendations/%d/dismiss", hidden.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("hidden recommendation dismiss status = %d, want 404. body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequestWithHeaders(t, e, http.MethodPost, fmt.Sprintf("/api/recommendations/%d/dismiss", visible.ID), "", bearer(alice.Token))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("visible recommendation dismiss status = %d, want 204. body=%s", rec.Code, rec.Body.String())
	}
	assertBookAuthzBookIDList(t, e, "/api/recommendations", bearer(alice.Token), nil)
}

func seedBookAuthzPrincipal(t *testing.T, database *db.DB, email string) bookAuthzPrincipal {
	t.Helper()

	ctx := context.Background()
	now := models.Now()
	user := &models.User{
		DisplayName: "Books Authz " + email,
		Email:       email,
		Status:      models.UserStatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	userID, err := db.NewUserRepository(database).Create(ctx, user)
	if err != nil {
		t.Fatalf("creating authz user %q: %v", email, err)
	}
	token := "books-authz-session-token-" + email
	tokenHash, err := models.HashSessionToken(token)
	if err != nil {
		t.Fatalf("HashSessionToken(%q): %v", email, err)
	}
	if _, err := db.NewSessionRepository(database).Create(ctx, &models.Session{
		TokenHash: tokenHash,
		UserID:    userID,
		ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatalf("creating authz session %q: %v", email, err)
	}
	return bookAuthzPrincipal{UserID: userID, Token: token}
}

func seedBookAuthzLibrary(t *testing.T, database *db.DB, name string) *models.Library {
	t.Helper()
	library := &models.Library{Name: name}
	if _, err := db.NewLibraryRepository(database).Create(context.Background(), library); err != nil {
		t.Fatalf("creating library %q: %v", name, err)
	}
	return library
}

func seedBookAuthzMembership(t *testing.T, database *db.DB, libraryID, userID int64, role string) {
	t.Helper()
	if err := db.NewLibraryMembershipRepository(database).Upsert(context.Background(), &models.LibraryMembership{
		LibraryID: libraryID,
		UserID:    userID,
		Role:      role,
	}); err != nil {
		t.Fatalf("upserting membership library=%d user=%d role=%q: %v", libraryID, userID, role, err)
	}
}

func seedBookAuthzContact(t *testing.T, database *db.DB, name string) int64 {
	t.Helper()
	contact := &models.Contact{Name: name}
	id, err := db.NewContactRepository(database).Create(context.Background(), contact)
	if err != nil {
		t.Fatalf("creating contact %q: %v", name, err)
	}
	return id
}

func seedBookAuthzBook(t *testing.T, database *db.DB, book models.Book) int64 {
	t.Helper()
	id, err := db.NewBookRepository(database).Create(context.Background(), &book)
	if err != nil {
		t.Fatalf("creating book %q: %v", book.Title, err)
	}
	return id
}

func mustBookAuthzBookLibraryID(t *testing.T, database *db.DB, bookID int64) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT library_id FROM books WHERE id = ?")
	var libraryID int64
	if err := database.Reader().QueryRowContext(context.Background(), query, bookID).Scan(&libraryID); err != nil {
		t.Fatalf("reading library_id for book %d: %v", bookID, err)
	}
	if libraryID <= 0 {
		t.Fatalf("book %d library_id = %d, want positive", bookID, libraryID)
	}
	return libraryID
}

func assertBookAuthzListIDs(t *testing.T, e *echo.Echo, headers map[string]string, want []int64) {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/books?sort=title", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/books status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []bookAuthzIDRow `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Meta.Total != len(want) {
		t.Fatalf("GET /api/books total = %d, want %d; body=%s", resp.Meta.Total, len(want), rec.Body.String())
	}
	assertBookAuthzIDs(t, "GET /api/books", extractBookAuthzIDs(resp.Data), want)
}

func assertBookAuthzSearchIDs(t *testing.T, e *echo.Echo, headers map[string]string, want []int64) {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/search?q=VisibilityNeedle", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/search status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []bookAuthzIDRow `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	assertBookAuthzIDs(t, "GET /api/search", extractBookAuthzIDs(resp.Data), want)
}

func extractBookAuthzIDs(rows []bookAuthzIDRow) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

func assertBookAuthzIDs(t *testing.T, label string, got, want []int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s ids = %v, want %v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s ids = %v, want %v", label, got, want)
		}
	}
}

func assertBookAuthzBookIDList(t *testing.T, e *echo.Echo, path string, headers map[string]string, want []int64) {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, path, "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200. body=%s", path, rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			BookID int64 `json:"bookId"`
		} `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Meta.Total != len(want) {
		t.Fatalf("GET %s total = %d, want %d; body=%s", path, resp.Meta.Total, len(want), rec.Body.String())
	}
	got := make([]int64, 0, len(resp.Data))
	for _, row := range resp.Data {
		got = append(got, row.BookID)
	}
	assertBookAuthzIDs(t, "GET "+path, got, want)
}

func assertBookAuthzSourceCounts(t *testing.T, e *echo.Echo, headers map[string]string, want map[string]int, wantTotal int) {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/books/source-counts", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("source counts status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			Source string `json:"source"`
			Count  int    `json:"count"`
		} `json:"data"`
		TotalBooks int `json:"totalBooks"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.TotalBooks != wantTotal {
		t.Fatalf("source counts totalBooks = %d, want %d; body=%s", resp.TotalBooks, wantTotal, rec.Body.String())
	}
	got := map[string]int{}
	for _, row := range resp.Data {
		got[row.Source] = row.Count
	}
	for source, count := range want {
		if got[source] != count {
			t.Fatalf("source count[%q] = %d, want %d; all=%v", source, got[source], count, got)
		}
	}
}

func assertBookAuthzMediaCounts(t *testing.T, e *echo.Echo, headers map[string]string, want map[string]int, wantTotal int) {
	t.Helper()
	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/books/media-type-counts", "", headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("media counts status = %d, want 200. body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Digital    int `json:"digital"`
		Physical   int `json:"physical"`
		Both       int `json:"both"`
		Unknown    int `json:"unknown"`
		TotalBooks int `json:"totalBooks"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.TotalBooks != wantTotal {
		t.Fatalf("media counts totalBooks = %d, want %d; body=%s", resp.TotalBooks, wantTotal, rec.Body.String())
	}
	got := map[string]int{
		models.MediaTypeDigital:  resp.Digital,
		models.MediaTypePhysical: resp.Physical,
		models.MediaTypeBoth:     resp.Both,
		models.MediaTypeUnknown:  resp.Unknown,
	}
	for mediaType, count := range want {
		if got[mediaType] != count {
			t.Fatalf("media count[%q] = %d, want %d; all=%v", mediaType, got[mediaType], count, got)
		}
	}
}

func mustBookAuthzLibraryCount(t *testing.T, ctx context.Context, database *db.DB, libraryID int64) int {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT COUNT(*) FROM books WHERE library_id = ?")
	var got int
	if err := database.Reader().QueryRowContext(ctx, query, libraryID).Scan(&got); err != nil {
		t.Fatalf("counting books for library %d: %v", libraryID, err)
	}
	return got
}

func writeBookAuthzFile(t *testing.T, root, rel string, contents []byte) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, contents, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

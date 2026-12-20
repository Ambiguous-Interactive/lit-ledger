package api_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

func TestLocalUploadEditionReviewRecordsPrivateChoice(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: filepath.Join(dir, "media")},
	})
	library := seedBookAuthzLibrary(t, database, "Review library")
	otherLibrary := seedBookAuthzLibrary(t, database, "Other library")
	uploader := seedBookAuthzPrincipal(t, database, "review-uploader@example.test")
	peer := seedBookAuthzPrincipal(t, database, "review-peer@example.test")
	reader := seedBookAuthzPrincipal(t, database, "review-reader@example.test")
	seedBookAuthzMembership(t, database, library.ID, uploader.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, otherLibrary.ID, uploader.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, peer.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)
	bookID := seedBookAuthzBook(t, database, models.Book{Title: "Reviewed Book", Source: "manual", LibraryID: library.ID})
	unrelatedBookID := seedBookAuthzBook(t, database, models.Book{Title: "Unrelated Book", Source: "manual", LibraryID: library.ID})
	otherBookID := seedBookAuthzBook(t, database, models.Book{Title: "Other Library Book", Source: "manual", LibraryID: otherLibrary.ID})
	editions := db.NewEditionsRepository(database)
	createEdition := func(bookID int64, format string, physical bool) int64 {
		t.Helper()
		id, err := editions.Create(t.Context(), &models.Edition{BookID: bookID, Format: format, IsPhysical: physical, SourceID: "manual"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ebookID := createEdition(bookID, "epub", false)
	printID := createEdition(bookID, "paperback", true)
	unrelatedEditionID := createEdition(unrelatedBookID, "epub", false)
	otherEditionID := createEdition(otherBookID, "epub", false)

	const id = "1067dd2e-40d4-40a5-8f3f-c695a60c4931"
	scope := fmt.Sprintf("?libraryId=%d&uploadId=%s", library.ID, id)
	session := "/api/upload-sessions" + scope
	review := "/api/upload-session-review" + scope
	body := privateIntakeEPUB(t)
	reserve := fmt.Sprintf(`{"fileName":"Test.epub","sizeBytes":%d,"sha256":"%x"}`, len(body), sha256.Sum256([]byte(body)))
	existing := fmt.Sprintf(`{"bookId":%d,"editionId":%d}`, bookID, ebookID)
	request := func(method, url, payload, token string, want int) string {
		t.Helper()
		rec := doRequestWithHeaders(t, e, method, url, payload, bearer(token))
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, url, rec.Code, want, rec.Body)
		}
		return rec.Body.String()
	}
	request(http.MethodPut, session, reserve, uploader.Token, http.StatusOK)
	request(http.MethodPut, review, existing, uploader.Token, http.StatusConflict)
	headers := bearer(uploader.Token)
	headers["Content-Type"] = "application/octet-stream"
	if rec := doRequestWithHeaders(t, e, http.MethodPut, "/api/upload-session-content"+scope, body, headers); rec.Code != http.StatusOK {
		t.Fatalf("staging returned %d: %s", rec.Code, rec.Body)
	}
	repo := db.NewUploadSessionRepository(database)
	staged, err := repo.Get(t.Context(), db.UploadOwner{LibraryID: library.ID, UserID: uploader.UserID}, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishValidation(t.Context(), staged.StorageKey, models.UploadEPUBMetadata{Title: "Test Book"}, "", false); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, review, existing, uploader.Token, http.StatusConflict)
	if _, err := repo.StartScan(t.Context(), staged.StorageKey, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishScan(t.Context(), staged.StorageKey, models.UploadScanClean, false); err != nil {
		t.Fatal(err)
	}

	request(http.MethodPut, review, existing, "", http.StatusUnauthorized)
	request(http.MethodPut, review, existing, reader.Token, http.StatusNotFound)
	request(http.MethodPut, review, existing, peer.Token, http.StatusNotFound)
	detail := request(http.MethodGet, fmt.Sprintf("/api/books/%d", bookID), "", uploader.Token, http.StatusOK)
	if !strings.Contains(detail, `"format":"epub"`) || !strings.Contains(detail, `"format":"paperback"`) {
		t.Fatalf("book detail did not show the editions for comparison: %s", detail)
	}
	for _, choice := range []string{
		fmt.Sprintf(`{"bookId":%d,"editionId":%d}`, bookID, printID),
		fmt.Sprintf(`{"bookId":%d,"editionId":%d}`, bookID, unrelatedEditionID),
		fmt.Sprintf(`{"bookId":%d,"editionId":%d}`, otherBookID, otherEditionID),
	} {
		request(http.MethodPut, review, choice, uploader.Token, http.StatusNotFound)
	}
	request(http.MethodPut, review, fmt.Sprintf(`{"bookId":%d,"editionId":%d,"newEdition":true}`, bookID, ebookID), uploader.Token, http.StatusBadRequest)
	if got := request(http.MethodPut, review, existing, uploader.Token, http.StatusOK); !strings.Contains(got, `"editionReview":`+existing) {
		t.Fatalf("saved edition not returned: %s", got)
	}
	distinct := fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, bookID)
	request(http.MethodPut, review, distinct, uploader.Token, http.StatusOK)
	if got := request(http.MethodGet, session, "", uploader.Token, http.StatusOK); !strings.Contains(got, `"editionReview":`+distinct) {
		t.Fatalf("distinct edition choice was not saved: %s", got)
	}
	if got := request(http.MethodGet, "/api/profile/export", "", uploader.Token, http.StatusOK); !strings.Contains(got, `"editionReview":`+distinct) {
		t.Fatalf("the owner's export omitted the edition choice: %s", got)
	}
	if got := request(http.MethodGet, "/api/profile/export", "", peer.Token, http.StatusOK); strings.Contains(got, "editionReview") {
		t.Fatalf("the peer's export exposed another uploader's choice: %s", got)
	}
	if rows, err := editions.ListByBookID(t.Context(), bookID); err != nil || len(rows) != 2 {
		t.Fatalf("a private choice changed the catalog: %v, %v", rows, err)
	}
	deletedBook := fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, unrelatedBookID)
	request(http.MethodPut, review, deletedBook, uploader.Token, http.StatusOK)
	if err := db.NewBookRepository(database).Delete(t.Context(), unrelatedBookID); err != nil {
		t.Fatal(err)
	}
	if got := request(http.MethodGet, session, "", uploader.Token, http.StatusOK); strings.Contains(got, "editionReview") {
		t.Fatalf("a deleted book remained selected: %s", got)
	}
	request(http.MethodPut, review, deletedBook, uploader.Token, http.StatusNotFound)
	request(http.MethodPut, review, distinct, uploader.Token, http.StatusOK)
	request(http.MethodDelete, session, "", uploader.Token, http.StatusNoContent)
	if got := request(http.MethodGet, session, "", uploader.Token, http.StatusOK); strings.Contains(got, "editionReview") {
		t.Fatalf("discard kept the edition choice: %s", got)
	}
}

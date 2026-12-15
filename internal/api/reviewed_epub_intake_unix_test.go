//go:build unix

package api_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestReviewedEPUBIntakeJourney verifies one continuous catalog journey
// through the real upload routes, local store, validator, and scan worker.
func TestReviewedEPUBIntakeJourney(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	socket := testutil.TempUnixSocketPath(t, "clamd.sock")
	// Supply controlled daemon verdicts over INSTREAM, after checking each
	// file received by the real scan worker.
	listener := testutil.MustListenUnixSocket(t, socket).(*net.UnixListener)
	t.Cleanup(func() { _ = listener.Close() })
	cfg := &config.Config{
		DBPath: filepath.Join(dir, "intake.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: filepath.Join(dir, "media"), ClamdSocket: socket},
	}
	_, database := setupTestServerWithoutDefaultAuth(t, cfg)
	first := seedBookAuthzLibrary(t, database, "First reading library")
	second := seedBookAuthzLibrary(t, database, "Second reading library")
	contributor := seedBookAuthzPrincipal(t, database, "journey-contributor@example.test")
	otherContributor := seedBookAuthzPrincipal(t, database, "journey-other-contributor@example.test")
	reader := seedBookAuthzPrincipal(t, database, "journey-reader@example.test")
	otherReader := seedBookAuthzPrincipal(t, database, "journey-other-reader@example.test")
	librarian := seedBookAuthzPrincipal(t, database, "journey-librarian@example.test")
	seedBookAuthzMembership(t, database, first.ID, contributor.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, first.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, first.ID, librarian.UserID, models.InvitationRoleLibraryAdmin)
	seedBookAuthzMembership(t, database, second.ID, otherContributor.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, second.ID, otherReader.UserID, models.InvitationRoleReader)

	firstBook := seedBookAuthzBook(t, database, models.Book{Title: "Test Book", Source: "manual", LibraryID: first.ID})
	secondBook := seedBookAuthzBook(t, database, models.Book{Title: "Test Book", Source: "manual", LibraryID: second.ID})
	editions := db.NewEditionsRepository(database)
	paperback, err := editions.Create(t.Context(), &models.Edition{BookID: firstBook, Format: "paperback", IsPhysical: true, SourceID: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	existing, err := editions.Create(t.Context(), &models.Edition{BookID: firstBook, Format: "epub", SourceID: "fixture.epub"})
	if err != nil {
		t.Fatal(err)
	}
	var printCopy int64
	if err := database.Writer().QueryRowContext(t.Context(), "INSERT INTO book_instances (edition_id, is_active) VALUES (?, 1) RETURNING id", paperback).Scan(&printCopy); err != nil {
		t.Fatal(err)
	}
	contact, err := db.NewContactRepository(database).Create(t.Context(), &models.Contact{Name: "Print borrower"})
	if err != nil {
		t.Fatal(err)
	}
	loanID, err := db.NewLoanRepository(database).Create(t.Context(), &models.Loan{BookInstanceID: printCopy, ContactID: contact, Type: "lend"})
	if err != nil {
		t.Fatal(err)
	}

	e, _ := startUploadScanTestServer(t, database, cfg)
	request := func(method, url, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := doRequestRaw(t, e, method, url, body, "", bearer(token))
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, url, rec.Code, want, rec.Body)
		}
		return rec
	}
	bookPath := func(id int64) string { return fmt.Sprintf("/api/books/%d", id) }
	listPath := func(id int64) string { return fmt.Sprintf("/api/book-epub-assets?bookId=%d", id) }
	expectAssets := func(bookID int64, token string, ids ...string) {
		t.Helper()
		var list api.ListResponse[models.LibraryEPUBAsset]
		parseJSON(t, request(http.MethodGet, listPath(bookID), "", token, http.StatusOK).Body, &list)
		got := make([]string, 0, len(list.Data))
		for _, asset := range list.Data {
			got = append(got, asset.ID)
		}
		slices.Sort(got)
		slices.Sort(ids)
		if !slices.Equal(got, ids) || list.Meta.Total != len(ids) {
			t.Fatalf("book %d lists %v with total %d, want %v", bookID, got, list.Meta.Total, ids)
		}
	}
	expectLoan := func() {
		t.Helper()
		var list api.ListResponse[models.Loan]
		parseJSON(t, request(http.MethodGet, bookPath(firstBook)+"/loans", "", reader.Token, http.StatusOK).Body, &list)
		if len(list.Data) != 1 || list.Data[0].ID != loanID || list.Data[0].BookInstanceID != printCopy || list.Data[0].ContactID != contact ||
			list.Data[0].ActualReturnDate != nil {
			t.Fatalf("active paperback loan changed: %+v", list.Data)
		}
	}
	expectCatalog := func(libraryID, bookID int64, token string, editionIDs ...int64) {
		t.Helper()
		var works api.ListResponse[models.Book]
		parseJSON(t, request(http.MethodGet, "/api/books", "", token, http.StatusOK).Body, &works)
		if len(works.Data) != 1 || works.Meta.Total != 1 || works.Data[0].ID != bookID {
			t.Fatalf("expected one visible work %d, got %+v", bookID, works)
		}
		var book api.ItemResponse[struct {
			models.Book
			Editions []models.Edition `json:"editions"`
		}]
		parseJSON(t, request(http.MethodGet, bookPath(bookID), "", token, http.StatusOK).Body, &book)
		if book.Data.ID != bookID || book.Data.LibraryID != libraryID {
			t.Fatalf("expected book %d in library %d, got %d in %d", bookID, libraryID, book.Data.ID, book.Data.LibraryID)
		}
		got := make([]int64, 0, len(book.Data.Editions))
		for _, edition := range book.Data.Editions {
			got = append(got, edition.ID)
		}
		slices.Sort(got)
		slices.Sort(editionIDs)
		if !slices.Equal(got, editionIDs) {
			t.Fatalf("book %d has editions %v, want %v", bookID, got, editionIDs)
		}
	}

	type privateCatalog struct {
		editionIDs []int64
		assetIDs   []string
	}
	stagePublish := func(libraryID, bookID int64, ownerToken, readerToken, id, content, choice string, interrupt bool, expected privateCatalog) models.LibraryEPUBAsset {
		t.Helper()
		expectPrivate := func() {
			t.Helper()
			expectCatalog(libraryID, bookID, readerToken, expected.editionIDs...)
			expectAssets(bookID, readerToken, expected.assetIDs...)
		}
		expectPrivate()
		scope := fmt.Sprintf("?libraryId=%d&uploadId=%s", libraryID, id)
		statusURL, contentURL := "/api/upload-sessions"+scope, "/api/upload-session-content"+scope
		reviewURL, publishURL := "/api/upload-session-review"+scope, "/api/upload-session-publication"+scope
		reservation := fmt.Sprintf(`{"fileName":"Test Book.epub","sizeBytes":%d,"sha256":"%x"}`, len(content), sha256.Sum256([]byte(content)))
		request(http.MethodPut, statusURL, reservation, ownerToken, http.StatusOK)
		if interrupt {
			rec := retryBusyUpload(func() *httptest.ResponseRecorder {
				partial := io.MultiReader(strings.NewReader(content[:10]), iotest.ErrReader(io.ErrUnexpectedEOF))
				req := httptest.NewRequest(http.MethodPut, contentURL, partial)
				req.ContentLength = int64(len(content))
				req.Header.Set("Authorization", "Bearer "+ownerToken)
				req.Header.Set("Content-Type", "application/octet-stream")
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, req)
				return rec
			})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("interrupted upload returned %d: %s", rec.Code, rec.Body)
			}
			var session api.ItemResponse[models.UploadSession]
			parseJSON(t, request(http.MethodGet, statusURL, "", ownerToken, http.StatusOK).Body, &session)
			if session.Data.ID != id || session.Data.Status != models.UploadUploading {
				t.Fatalf("interrupted upload lost its reservation: %+v", session.Data)
			}
			expectPrivate()
		}
		binaryHeaders := bearer(ownerToken)
		binaryHeaders["Content-Type"] = "application/octet-stream"
		stage := func() *httptest.ResponseRecorder {
			return doRequestWithHeaders(t, e, http.MethodPut, contentURL, content, binaryHeaders)
		}
		if interrupt {
			// A cleanup pass can hold the lock when a client replays the
			// interrupted transfer. Hold it through the first attempt.
			var key string
			if err := database.Reader().QueryRowContext(t.Context(),
				"SELECT storage_key FROM upload_sessions WHERE library_id = ? AND id = ?", libraryID, id).Scan(&key); err != nil {
				t.Fatal(err)
			}
			store, err := storage.NewLocalProvider(cfg.Storage.LocalRoot)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = store.Close() }()
			var release func() error
			for deadline := time.Now().Add(uploadScanTestTimeout); ; {
				release, err = store.TryLockUploadStage(t.Context(), key)
				if err == nil {
					break
				}
				if !errors.Is(err, storage.ErrUploadStageBusy) || !time.Now().Before(deadline) {
					t.Fatalf("holding the upload stage for the contention check: %v", err)
				}
				time.Sleep(10 * time.Millisecond)
			}
			defer func() { _ = release() }()
			requestContent := stage
			observedBusy := false
			stage = func() *httptest.ResponseRecorder {
				rec := requestContent()
				if observedBusy {
					return rec
				}
				if !isBusyUploadResponse(rec) {
					t.Fatalf("staging with a held lock returned %d: %s", rec.Code, rec.Body)
				}
				if err := release(); err != nil {
					t.Fatal(err)
				}
				observedBusy = true
				return rec
			}
		}
		if rec := retryBusyUpload(stage); rec.Code != http.StatusOK {
			t.Fatalf("staging EPUB returned %d: %s", rec.Code, rec.Body)
		}
		conn := receiveClamdEPUB(t, listener, content)
		request(http.MethodGet, statusURL, "", readerToken, http.StatusNotFound)
		rejected := request(http.MethodPut, reviewURL, choice, ownerToken, http.StatusConflict)
		if !strings.Contains(rejected.Body.String(), db.ErrUploadReviewNotReady.Error()) {
			t.Fatalf("review during the scan returned an unexpected conflict: %s", rejected.Body)
		}
		expectPrivate()
		replyClamdEPUB(t, conn, "stream: OK")
		for deadline := time.Now().Add(uploadScanTestTimeout); ; {
			var session api.ItemResponse[models.UploadSession]
			parseJSON(t, request(http.MethodGet, statusURL, "", ownerToken, http.StatusOK).Body, &session)
			if session.Data.ScanStatus == models.UploadScanClean {
				if got := session.Data.EPUBMetadata; got == nil || got.Title != "Test Book" || got.Creator != "Test Author" {
					t.Fatalf("validation did not read the uploaded EPUB metadata: %+v", got)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for a clean scan of %s: status=%s scan=%s validation=%s", id, session.Data.Status, session.Data.ScanStatus, session.Data.ValidationError)
			}
			time.Sleep(10 * time.Millisecond)
		}
		expectPrivate()
		request(http.MethodPut, reviewURL, choice, ownerToken, http.StatusOK)
		expectPrivate()
		// The scan verdict can commit before the worker releases its stage lock.
		rec := retryBusyUpload(func() *httptest.ResponseRecorder {
			return doRequestWithHeaders(t, e, http.MethodPost, publishURL, choice, bearer(ownerToken))
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("publishing EPUB returned %d: %s", rec.Code, rec.Body)
		}
		var published api.ItemResponse[models.LibraryEPUBAsset]
		parseJSON(t, rec.Body, &published)
		if published.Data.LibraryID != libraryID || published.Data.ID == "" || published.Data.PublishedAt == nil {
			t.Fatalf("unexpected published copy: %+v", published.Data)
		}
		return published.Data
	}

	const sharedUploadID = "ee647692-9af8-42c4-be81-a575c117c59d"
	sameEPUB := privateIntakeEPUB(t)
	original := stagePublish(first.ID, firstBook, contributor.Token, reader.Token, sharedUploadID, sameEPUB,
		fmt.Sprintf(`{"bookId":%d,"editionId":%d}`, firstBook, existing), true,
		privateCatalog{editionIDs: []int64{paperback, existing}})
	if original.EditionID != existing {
		t.Fatalf("review selected edition %d but publication attached to %d", existing, original.EditionID)
	}
	shared := stagePublish(second.ID, secondBook, otherContributor.Token, otherReader.Token, sharedUploadID, sameEPUB,
		fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, secondBook), false, privateCatalog{})
	expanded := privateIntakeEPUBEdition(t, "71d4083f-9a4d-410a-9200-99b63d88d9de", "Expanded chapter")
	if expanded == sameEPUB {
		t.Fatal("expanded EPUB fixture has the same bytes as the original")
	}
	distinct := stagePublish(first.ID, firstBook, librarian.Token, reader.Token, "f33ea902-ea41-46f0-b915-6ef0acb845bf", expanded,
		fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, firstBook), false,
		privateCatalog{editionIDs: []int64{paperback, existing}, assetIDs: []string{original.ID}})
	if original.ID == shared.ID || original.ID == distinct.ID || shared.ID == distinct.ID ||
		distinct.EditionID == existing || distinct.EditionID == paperback {
		t.Fatalf("publication did not create independent copies and editions: %+v, %+v, %+v", original, shared, distinct)
	}
	expectAssets(firstBook, reader.Token, original.ID, distinct.ID)
	expectAssets(secondBook, otherReader.Token, shared.ID)
	expectCatalog(first.ID, firstBook, reader.Token, paperback, existing, distinct.EditionID)
	expectCatalog(second.ID, secondBook, otherReader.Token, shared.EditionID)
	expectLoan()

	downloadURL := func(asset models.LibraryEPUBAsset) string {
		return "/api/book-epub-asset-download?assetId=" + asset.ID
	}
	expectDownload := func(asset models.LibraryEPUBAsset, token, bytes string) {
		t.Helper()
		if rec := request(http.MethodGet, downloadURL(asset), "", token, http.StatusOK); rec.Body.String() != bytes {
			t.Fatalf("copy %s returned different bytes", asset.ID)
		}
	}
	request(http.MethodGet, listPath(firstBook), "", otherReader.Token, http.StatusNotFound)
	request(http.MethodGet, listPath(secondBook), "", reader.Token, http.StatusNotFound)
	request(http.MethodGet, downloadURL(shared), "", reader.Token, http.StatusNotFound)
	request(http.MethodGet, downloadURL(original), "", otherReader.Token, http.StatusNotFound)
	expectDownload(original, reader.Token, sameEPUB)
	expectDownload(shared, otherReader.Token, sameEPUB)
	expectDownload(distinct, reader.Token, expanded)
	request(http.MethodDelete, "/api/book-epub-assets?assetId="+original.ID, "", librarian.Token, http.StatusNoContent)
	request(http.MethodGet, downloadURL(original), "", reader.Token, http.StatusNotFound)
	expectAssets(firstBook, reader.Token, distinct.ID)
	expectAssets(secondBook, otherReader.Token, shared.ID)
	expectDownload(shared, otherReader.Token, sameEPUB)
	expectDownload(distinct, reader.Token, expanded)
	expectCatalog(first.ID, firstBook, reader.Token, paperback, existing, distinct.EditionID)
	expectLoan()
}

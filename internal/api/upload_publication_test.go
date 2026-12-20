package api_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/google/uuid"
	"github.com/labstack/echo/v5"
)

func TestLocalReviewedEPUBPublication(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root := filepath.Join(dir, "media")
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, events, cancel := bus.Subscribe([]string{eventbus.TopicBooks}, 4)
	t.Cleanup(cancel)
	e, database := setupTestServerWithoutDefaultAuthWithBus(t, &config.Config{
		DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: root},
	}, bus)
	library := seedBookAuthzLibrary(t, database, "Publishing library")
	uploader := seedBookAuthzPrincipal(t, database, "publish-uploader@example.test")
	legacyUploader := seedBookAuthzPrincipal(t, database, "publish-legacy-uploader@example.test")
	reader := seedBookAuthzPrincipal(t, database, "publish-reader@example.test")
	outsider := seedBookAuthzPrincipal(t, database, "publish-outsider@example.test")
	otherLibrary := seedBookAuthzLibrary(t, database, "Other publishing library")
	seedBookAuthzMembership(t, database, library.ID, uploader.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, legacyUploader.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, otherLibrary.ID, outsider.UserID, models.InvitationRoleReader)
	bookID := seedBookAuthzBook(t, database, models.Book{Title: "Publishing / Café\u202e", Source: "manual", LibraryID: library.ID})
	editions := db.NewEditionsRepository(database)
	printEditionID, err := editions.Create(t.Context(), &models.Edition{BookID: bookID, Format: "paperback", IsPhysical: true, SourceID: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	var printInstanceID int64
	if err := database.Writer().QueryRowContext(t.Context(), "INSERT INTO book_instances (edition_id, is_active) VALUES (?, 1) RETURNING id", printEditionID).Scan(&printInstanceID); err != nil {
		t.Fatal(err)
	}
	contactID, err := db.NewContactRepository(database).Create(t.Context(), &models.Contact{Name: "Print borrower"})
	if err != nil {
		t.Fatal(err)
	}
	loans := db.NewLoanRepository(database)
	loanID, err := loans.Create(t.Context(), &models.Loan{BookInstanceID: printInstanceID, ContactID: contactID, Type: "lend"})
	if err != nil {
		t.Fatal(err)
	}
	existingEditionID, err := editions.Create(t.Context(), &models.Edition{BookID: bookID, Format: "epub", SourceID: "fixture.epub"})
	if err != nil {
		t.Fatal(err)
	}
	repo := db.NewUploadSessionRepository(database)
	content := privateIntakeEPUB(t)
	request := func(method, url, payload, token string, want int) string {
		t.Helper()
		rec := doRequestWithHeaders(t, e, method, url, payload, bearer(token))
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, url, rec.Code, want, rec.Body)
		}
		return rec.Body.String()
	}
	list := fmt.Sprintf("/api/book-epub-assets?bookId=%d", bookID)
	request(http.MethodGet, list, "", outsider.Token, http.StatusNotFound)
	for _, param := range []string{"limit", "offset"} {
		t.Run(param, func(t *testing.T) {
			rec := doRequestWithHeaders(t, e, http.MethodGet, list+"&"+param+"=5", "", bearer(reader.Token))
			assertPaginationRejectResponse(t, rec, param)
		})
	}
	if got := request(http.MethodGet, list, "", reader.Token, http.StatusOK); !strings.Contains(got, `"data":[]`) {
		t.Fatalf("the book should have no uploaded EPUBs yet: %s", got)
	}
	stageReady := func(libraryID int64, id string, userID int64, token string) (string, string) {
		t.Helper()
		owner := db.UploadOwner{LibraryID: libraryID, UserID: userID}
		scope := fmt.Sprintf("?libraryId=%d&uploadId=%s", libraryID, id)
		reserve := fmt.Sprintf(`{"fileName":"Test.epub","sizeBytes":%d,"sha256":"%x"}`, len(content), sha256.Sum256([]byte(content)))
		request(http.MethodPut, "/api/upload-sessions"+scope, reserve, token, http.StatusOK)
		request(http.MethodPut, "/api/upload-session-publication"+scope, "", token, http.StatusConflict)
		headers := bearer(token)
		headers["Content-Type"] = "application/octet-stream"
		if rec := doRequestWithHeaders(t, e, http.MethodPut, "/api/upload-session-content"+scope, content, headers); rec.Code != http.StatusOK {
			t.Fatalf("staging returned %d: %s", rec.Code, rec.Body)
		}
		staged, err := repo.Get(t.Context(), owner, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishValidation(t.Context(), staged.StorageKey, models.UploadEPUBMetadata{Title: "Test Book"}, "", false); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.StartScan(t.Context(), staged.StorageKey, false); err != nil {
			t.Fatal(err)
		}
		if err := repo.FinishScan(t.Context(), staged.StorageKey, models.UploadScanClean, false); err != nil {
			t.Fatal(err)
		}
		return scope, staged.StorageKey
	}
	const uploadID = "b9f8ac83-ade4-4138-a641-dfe84b89ea8c"
	scope, stageKey := stageReady(library.ID, uploadID, uploader.UserID, uploader.Token)
	publish := "/api/upload-session-publication" + scope
	distinctChoice := fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, bookID)
	existingChoice := fmt.Sprintf(`{"bookId":%d,"editionId":%d}`, bookID, existingEditionID)
	request(http.MethodPut, publish, "", uploader.Token, http.StatusConflict)
	request(http.MethodPut, "/api/upload-session-review"+scope, distinctChoice, uploader.Token, http.StatusOK)
	request(http.MethodPost, publish, "", uploader.Token, http.StatusBadRequest)
	request(http.MethodPost, publish, distinctChoice, reader.Token, http.StatusNotFound)
	request(http.MethodPost, publish, distinctChoice, "", http.StatusUnauthorized)
	if got := request(http.MethodPost, publish, existingChoice, uploader.Token, http.StatusConflict); !strings.Contains(got, "edition choice changed") {
		t.Fatalf("a stale confirmation should require a fresh edition choice: %s", got)
	}
	request(http.MethodPut, publish, "", reader.Token, http.StatusNotFound)
	request(http.MethodPut, publish, "", "", http.StatusUnauthorized)
	if got := request(http.MethodGet, list, "", reader.Token, http.StatusOK); !strings.Contains(got, `"data":[]`) {
		t.Fatalf("a private review became visible before publication: %s", got)
	}
	const candidateID = "b9f8ac83-ade4-4138-a641-dfe84b89ea9c"
	owner := db.UploadOwner{LibraryID: library.ID, UserID: uploader.UserID}
	candidate, err := repo.PrepareEPUBPublication(t.Context(), owner, uploadID, candidateID, "local", nil)
	if err != nil {
		t.Fatal(err)
	}
	assetPath := filepath.Join(root, candidate.Asset.StorageKey)
	if err := os.WriteFile(assetPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	download := "/api/book-epub-asset-download?assetId=" + candidateID
	request(http.MethodGet, download, "", reader.Token, http.StatusNotFound)
	assertNoBooksEvent := func() {
		t.Helper()
		select {
		case event := <-events:
			t.Fatalf("publication emitted an unexpected books event: %+v", event)
		default:
		}
	}
	assertNoBooksEvent()
	if _, err := database.Writer().ExecContext(t.Context(), `
		CREATE TRIGGER fail_publication_audit BEFORE INSERT ON audit_events
		WHEN NEW.event_type = 'upload.published'
		BEGIN SELECT RAISE(ABORT, 'test publication audit failure'); END`); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, publish, distinctChoice, uploader.Token, http.StatusBadRequest)
	var bound int
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM koreader_documents WHERE asset_id = ?", candidateID).Scan(&bound); err != nil || bound != 0 {
		t.Fatalf("failed publication left %d aliases for the candidate: %v", bound, err)
	}
	if _, err := database.Writer().ExecContext(t.Context(), "DROP TRIGGER fail_publication_audit"); err != nil {
		t.Fatal(err)
	}
	first := request(http.MethodPost, publish, distinctChoice, uploader.Token, http.StatusOK)
	var published api.ItemResponse[models.LibraryEPUBAsset]
	parseJSON(t, bytes.NewBufferString(first), &published)
	if published.Data.ID != candidateID {
		t.Fatalf("published attachment ID = %q, want existing candidate %q", published.Data.ID, candidateID)
	}
	expectedAlias := koReaderFixtureDigest(content)
	var publishedAlias string
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT document FROM koreader_documents WHERE asset_id = ?", candidateID).Scan(&publishedAlias); err != nil || publishedAlias != expectedAlias {
		t.Fatalf("publication did not bind the sampled alias before acquisition: got %q, want %q, error %v", publishedAlias, expectedAlias, err)
	}
	assertPublishedEPUBDownload(t, e, download, content, reader.Token, outsider.Token)
	auditEvents, _, err := db.NewAuditEventRepository(database).List(t.Context(), db.AuditEventListFilter{
		EventType: models.AuditEventBookFormatDownloaded, LibraryID: library.ID,
	})
	if err != nil || len(auditEvents) != 3 {
		t.Errorf("recorded %d download audits, want 3 successful file responses: %v", len(auditEvents), err)
	}
	for _, event := range auditEvents {
		if event.ActorUserID == nil || *event.ActorUserID != reader.UserID ||
			event.TargetID != fmt.Sprintf("%d:epub", bookID) || event.Metadata["assetId"] != candidateID {
			t.Fatalf("download audit had incorrect scope: %+v", event)
		}
	}
	ctx := t.Context()
	t.Run("audit unavailable", func(t *testing.T) {
		if _, err := database.Writer().ExecContext(t.Context(), `
			CREATE TRIGGER fail_download_audit BEFORE INSERT ON audit_events
			WHEN NEW.event_type = 'book_format_downloaded'
			BEGIN SELECT RAISE(ABORT, 'test download audit failure'); END`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := database.Writer().ExecContext(ctx, "DROP TRIGGER fail_download_audit"); err != nil {
				t.Error(err)
			}
		})
		headers := bearer(reader.Token)
		headers["Range"] = "bytes=3-10"
		rec := doRequestRaw(t, e, http.MethodGet, download, "", "", headers)
		var result api.ErrorResponse
		parseJSON(t, rec.Body, &result)
		if rec.Code != http.StatusInternalServerError || result.Error.Code != http.StatusInternalServerError {
			t.Fatalf("failed audit returned status %d with body %+v", rec.Code, result)
		}
		for _, name := range []string{"Accept-Ranges", "Content-Disposition", "Content-Length", "Content-Range", "ETag"} {
			if rec.Header().Get(name) != "" {
				t.Errorf("failed audit exposed %s: %v", name, rec.Header())
			}
		}
		if rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("failed audit disabled the download cache policy: %v", rec.Header())
		}
	})
	t.Run("storage unavailable", func(t *testing.T) {
		if err := os.Remove(assetPath); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.WriteFile(assetPath, []byte(content), 0o600); err != nil {
				t.Error(err)
			}
		})
		assertUnavailable := func() {
			t.Helper()
			headers := bearer(reader.Token)
			headers["Range"] = "bytes=0-3"
			rec := doRequestRaw(t, e, http.MethodGet, download, "", "", headers)
			if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Range") != "" ||
				rec.Header().Get("Content-Disposition") != "" ||
				strings.Contains(rec.Body.String(), candidate.Asset.StorageKey) || strings.Contains(rec.Body.String(), assetPath) {
				t.Fatalf("unavailable file returned status %d, headers %v, and body %s", rec.Code, rec.Header(), rec.Body)
			}
		}
		assertUnavailable()
		if err := os.WriteFile(assetPath, []byte("other"), 0o600); err != nil {
			t.Fatal(err)
		}
		assertUnavailable()
	})
	t.Run("catalog key outside asset namespace", func(t *testing.T) {
		const update = "UPDATE storage_assets SET storage_key = ? WHERE id = ?"
		if _, err := database.Writer().ExecContext(t.Context(), update, stageKey, candidateID); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := database.Writer().ExecContext(ctx, update, candidate.Asset.StorageKey, candidateID); err != nil {
				t.Error(err)
			}
		})
		body := request(http.MethodGet, download, "", reader.Token, http.StatusInternalServerError)
		if strings.Contains(body, stageKey) {
			t.Fatalf("error exposed the private storage key: %s", body)
		}
	})
	select {
	case event := <-events:
		if event.Action != eventbus.ActionUpdated || event.Resource != nil || len(event.Payload) != 0 ||
			len(event.Invalidate) != 1 || !slices.Equal(event.Invalidate[0], []string{"books"}) {
			t.Fatalf("expected a catalog refresh without private attachment details, got %+v", event)
		}
	default:
		t.Fatal("publication did not emit a books refresh")
	}
	if got := request(http.MethodPut, publish, "", uploader.Token, http.StatusOK); got != first {
		t.Fatalf("publication retry created a different attachment: %s vs %s", first, got)
	}
	if got := request(http.MethodPost, publish, existingChoice, uploader.Token, http.StatusConflict); !strings.Contains(got, "already published") {
		t.Fatalf("a confirmation after publication should report completion without confirming a target: %s", got)
	}
	assertNoBooksEvent()
	if got := request(http.MethodGet, "/api/upload-sessions"+scope, "", uploader.Token, http.StatusOK); !strings.Contains(got, `"status":"published"`) {
		t.Fatalf("published session did not report completion: %s", got)
	}
	request(http.MethodDelete, "/api/upload-sessions"+scope, "", uploader.Token, http.StatusConflict)
	if rows, err := editions.ListByBookID(t.Context(), bookID); err != nil || len(rows) != 3 {
		t.Fatalf("expected one new edition alongside the original editions: %v, %v", rows, err)
	}
	if got := request(http.MethodGet, fmt.Sprintf("/api/books/%d", bookID), "", reader.Token, http.StatusOK); !strings.Contains(got, `"mediaType":"both"`) {
		t.Fatalf("the book did not retain its physical availability classification: %s", got)
	}
	if got := request(http.MethodGet, list, "", reader.Token, http.StatusOK); !strings.Contains(got, `"format":"epub"`) ||
		strings.Contains(got, stageKey) || strings.Contains(got, "storageKey") || strings.Contains(got, "uploaderUserId") {
		t.Fatalf("reader received incorrect or private attachment details: %s", got)
	}
	store, err := storage.NewLocalProvider(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cleaner := services.NewLocalUploadService(repo, store)
	if _, err := cleaner.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(stageKey))); !os.IsNotExist(err) {
		t.Fatalf("private stage still exists after cleanup: %v", err)
	}
	if got := request(http.MethodPut, publish, "", uploader.Token, http.StatusOK); got != first {
		t.Fatalf("stage cleanup changed publication: %s vs %s", first, got)
	}
	if _, err := database.Writer().ExecContext(t.Context(), "UPDATE library_memberships SET role = 'revoked', revoked_at = ? WHERE library_id = ? AND user_id = ?",
		models.Now(), library.ID, reader.UserID); err != nil {
		t.Fatal(err)
	}
	request(http.MethodGet, download, "", reader.Token, http.StatusNotFound)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)

	secondScope, secondStageKey := stageReady(library.ID, "b9f8ac83-ade4-4138-a641-dfe84b89ea8d", legacyUploader.UserID, legacyUploader.Token)
	secondPublish := "/api/upload-session-publication" + secondScope
	request(http.MethodPut, "/api/upload-session-review"+secondScope,
		fmt.Sprintf(`{"bookId":%d,"editionId":%d}`, bookID, existingEditionID), legacyUploader.Token, http.StatusOK)
	secondStagePath := filepath.Join(root, filepath.FromSlash(secondStageKey))
	if err := os.WriteFile(secondStagePath, []byte(strings.Repeat("x", len(content))), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := request(http.MethodPut, secondPublish, "", legacyUploader.Token, http.StatusConflict); !strings.Contains(got, "same upload ID") {
		t.Fatalf("a changed staged file should be repairable: %s", got)
	}
	assertNoBooksEvent()
	if _, err := cleaner.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	headers := bearer(legacyUploader.Token)
	headers["Content-Type"] = "application/octet-stream"
	if rec := doRequestWithHeaders(t, e, http.MethodPut, "/api/upload-session-content"+secondScope, content, headers); rec.Code != http.StatusOK {
		t.Fatalf("replacing staged bytes returned %d: %s", rec.Code, rec.Body)
	}
	second := request(http.MethodPut, secondPublish, "", legacyUploader.Token, http.StatusOK)
	if !strings.Contains(second, fmt.Sprintf(`"editionId":%d`, existingEditionID)) {
		t.Fatalf("publication did not use the selected edition: %s", second)
	}
	if rows, err := editions.ListByBookID(t.Context(), bookID); err != nil || len(rows) != 3 {
		t.Fatalf("publishing to an existing edition created another edition: %v, %v", rows, err)
	}

	erased, err := db.NewUserRepository(database).PurgeAndTombstoneAccountGuardingLastActiveAdmin(t.Context(), uploader.UserID, models.Now())
	if err != nil || !erased.Erased {
		t.Fatalf("erasing uploader: %+v, %v", erased, err)
	}
	if _, err := cleaner.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	// An earlier binary can tombstone the account without clearing its EPUB attribution.
	if _, err := database.Writer().ExecContext(t.Context(), "UPDATE users SET status = 'deleted' WHERE id = ?", legacyUploader.UserID); err != nil {
		t.Fatal(err)
	}
	withoutStore := services.NewLocalUploadService(repo, nil)
	downloadID := uuid.MustParse(candidateID)
	if file, _, err := withoutStore.OpenPublishedEPUB(t.Context(), nil, downloadID); file != nil || !errors.Is(err, services.ErrUnauthenticated) {
		t.Fatalf("download without a principal returned a file or wrong error: %v", err)
	}
	principal := &services.AuthPrincipal{User: services.UserView{ID: reader.UserID}}
	if file, _, err := withoutStore.OpenPublishedEPUB(t.Context(), principal, downloadID); file != nil || !errors.Is(err, services.ErrUploadUnavailable) {
		t.Fatalf("download with local storage disabled returned a file or wrong error: %v", err)
	}
	if removed, err := withoutStore.Cleanup(t.Context()); err != nil || removed != 0 {
		t.Fatalf("cleaning erased attribution without local storage: count=%d, error=%v", removed, err)
	}
	var scrubbed int
	if err := database.Reader().QueryRowContext(t.Context(), `
		SELECT COUNT(*) FROM storage_assets WHERE library_id = ? AND published_at IS NOT NULL
			AND uploader_user_id IS NULL AND original_filename = '' AND source_upload_key IS NULL
	`, library.ID).Scan(&scrubbed); err != nil || scrubbed != 2 {
		t.Fatalf("clearing published attachment attribution: count=%d, error=%v", scrubbed, err)
	}
	var results api.ListResponse[models.LibraryEPUBAsset]
	parseJSON(t, bytes.NewBufferString(request(http.MethodGet, list, "", reader.Token, http.StatusOK)), &results)
	if len(results.Data) != 2 {
		t.Fatalf("account erasure removed library attachments: %+v", results.Data)
	}
	if want := (api.ListMetadata{Total: 2, Limit: 2, Offset: 0}); results.Meta != want {
		t.Fatalf("published attachment list metadata = %+v, want %+v", results.Meta, want)
	}
	for _, asset := range results.Data {
		path := filepath.Join(root, "library-asset-"+asset.ID+".epub")
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != content {
			t.Fatalf("library attachment bytes were lost: %s, %v", asset.ID, err)
		}
		downloadResult := doRequestRaw(t, e, http.MethodGet, "/api/book-epub-asset-download?assetId="+asset.ID, "", "", bearer(reader.Token))
		if downloadResult.Code != http.StatusOK || downloadResult.Body.String() != content {
			t.Fatalf("download after erasure returned status %d or different EPUB bytes", downloadResult.Code)
		}
	}
	deletedAssetIndex := slices.IndexFunc(results.Data, func(asset models.LibraryEPUBAsset) bool {
		return asset.EditionID == existingEditionID
	})
	if deletedAssetIndex < 0 {
		t.Fatal("missing attachment for the existing edition")
	}
	deletedEditionAsset := results.Data[deletedAssetIndex]
	if _, err := editions.DeleteByBookAndSource(t.Context(), bookID, "fixture.epub"); err != nil {
		t.Fatal(err)
	}
	parseJSON(t, bytes.NewBufferString(request(http.MethodGet, list, "", reader.Token, http.StatusOK)), &results)
	if len(results.Data) != 1 || results.Data[0].EditionID == existingEditionID {
		t.Fatalf("deleting one edition did not remove only its attachment: %+v", results.Data)
	}
	request(http.MethodGet, "/api/book-epub-asset-download?assetId="+deletedEditionAsset.ID, "", reader.Token, http.StatusNotFound)
	if removed, err := cleaner.Cleanup(t.Context()); err != nil || removed != 1 {
		t.Fatalf("cleaning orphaned attachment: count=%d, error=%v", removed, err)
	}

	librarian := seedBookAuthzPrincipal(t, database, "publish-librarian@example.test")
	seedBookAuthzMembership(t, database, library.ID, librarian.UserID, models.InvitationRoleLibraryAdmin)
	seedBookAuthzMembership(t, database, otherLibrary.ID, outsider.UserID, models.InvitationRoleLibraryAdmin)
	otherBookID := seedBookAuthzBook(t, database, models.Book{Title: "Other library copy", Source: "manual", LibraryID: otherLibrary.ID})
	otherScope, _ := stageReady(otherLibrary.ID, uploadID, outsider.UserID, outsider.Token)
	otherChoice := fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, otherBookID)
	request(http.MethodPut, "/api/upload-session-review"+otherScope, otherChoice, outsider.Token, http.StatusOK)
	var otherCopy api.ItemResponse[models.LibraryEPUBAsset]
	parseJSON(t, bytes.NewBufferString(request(http.MethodPost, "/api/upload-session-publication"+otherScope, otherChoice, outsider.Token, http.StatusOK)), &otherCopy)
	otherDownload := "/api/book-epub-asset-download?assetId=" + otherCopy.Data.ID
	request(http.MethodGet, otherDownload, "", reader.Token, http.StatusNotFound)

	remove := "/api/book-epub-assets?assetId=" + candidateID
	request(http.MethodDelete, remove, "", outsider.Token, http.StatusNotFound)
	request(http.MethodDelete, remove, "", reader.Token, http.StatusNotFound)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleContributor)
	request(http.MethodDelete, remove, "", reader.Token, http.StatusNotFound)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)
	downloadResult := doRequestRaw(t, e, http.MethodGet, download, "", "", bearer(reader.Token))
	if downloadResult.Code != http.StatusOK || downloadResult.Body.String() != content {
		t.Fatal("an unauthorized removal affected the attachment")
	}
	request(http.MethodDelete, remove, "", librarian.Token, http.StatusNoContent)
	request(http.MethodDelete, remove, "", librarian.Token, http.StatusNotFound)
	request(http.MethodDelete, remove, "", "", http.StatusUnauthorized)
	request(http.MethodDelete, "/api/book-epub-assets?assetId=invalid", "", librarian.Token, http.StatusBadRequest)
	request(http.MethodDelete, "/api/book-epub-assets?assetId="+otherCopy.Data.ID, "", librarian.Token, http.StatusNotFound)
	request(http.MethodGet, download, "", reader.Token, http.StatusNotFound)
	parseJSON(t, bytes.NewBufferString(request(http.MethodGet, list, "", reader.Token, http.StatusOK)), &results)
	if len(results.Data) != 0 {
		t.Fatalf("removed attachment remains visible: %+v", results.Data)
	}
	if rows, err := editions.ListByBookID(t.Context(), bookID); err != nil || len(rows) != 2 {
		t.Fatalf("removing a copy changed the catalog editions: %v, %v", rows, err)
	}
	if loan, err := loans.GetByID(t.Context(), loanID); err != nil || loan.BookInstanceID != printInstanceID ||
		loan.ContactID != contactID || loan.ActualReturnDate != nil {
		t.Fatalf("removing a copy changed the active print loan: %+v, %v", loan, err)
	}
	var removals int
	if err := database.Reader().QueryRowContext(t.Context(), `
		SELECT COUNT(*) FROM audit_events
		WHERE event_type = ? AND library_id = ? AND actor_user_id = ? AND target_id = ?
	`, models.AuditEventEPUBAssetRemoved, library.ID, librarian.UserID, candidateID).Scan(&removals); err != nil || removals != 1 {
		t.Fatalf("recording the removal once: count=%d, error=%v", removals, err)
	}
	copyPath := filepath.Join(root, "library-asset-"+candidateID+".epub")
	if _, err := os.Stat(copyPath); err != nil {
		t.Fatalf("removed attachment was not left for cleanup: %v", err)
	}
	if _, err := cleaner.Cleanup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(copyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed attachment was not cleaned up: %v", err)
	}
	otherResult := doRequestRaw(t, e, http.MethodGet, otherDownload, "", "", bearer(outsider.Token))
	if otherResult.Code != http.StatusOK || otherResult.Body.String() != content {
		t.Fatal("removing the first library's copy changed the second library's bytes")
	}
}

func assertPublishedEPUBDownload(t *testing.T, e *echo.Echo, path, content, readerToken, outsiderToken string) {
	t.Helper()
	full := doRequestRaw(t, e, http.MethodGet, path, "", "", bearer(readerToken))
	h := full.Header()
	disposition, params, err := mime.ParseMediaType(h.Get("Content-Disposition"))
	if full.Code != http.StatusOK || full.Body.String() != content || h.Get("Content-Type") != "application/epub+zip" ||
		h.Get("Cache-Control") != "private, no-store" || h.Get("X-Content-Type-Options") != "nosniff" ||
		h.Get("Accept-Ranges") != "bytes" || h.Get("ETag") == "" ||
		err != nil || disposition != "attachment" || params["filename"] != "Publishing _ Café.epub" {
		t.Fatalf("full EPUB download returned status %d, %d bytes, headers %v, disposition error %v", full.Code, full.Body.Len(), h, err)
	}
	for _, tc := range []struct {
		name         string
		token        string
		conditional  map[string]string
		status       int
		body         string
		contentRange string
	}{
		{"resume", readerToken, map[string]string{"Range": "bytes=3-10", "If-Range": h.Get("ETag")}, http.StatusPartialContent, content[3:11], fmt.Sprintf("bytes 3-10/%d", len(content))},
		{"stale validator", readerToken, map[string]string{"Range": "bytes=3-10", "If-Range": `"other"`}, http.StatusOK, content, ""},
		{"out of bounds", readerToken, map[string]string{"Range": "bytes=99999-"}, http.StatusRequestedRangeNotSatisfiable, "", fmt.Sprintf("bytes */%d", len(content))},
		{"not modified", readerToken, map[string]string{"If-None-Match": h.Get("ETag")}, http.StatusNotModified, "", ""},
		{"failed precondition", readerToken, map[string]string{"If-Match": `"other"`}, http.StatusPreconditionFailed, "", ""},
		{"other library", outsiderToken, map[string]string{"Range": "bytes=3-10", "If-Range": h.Get("ETag")}, http.StatusNotFound, "", ""},
		{"unauthenticated", "", map[string]string{"Range": "bytes=3-10", "If-Range": h.Get("ETag")}, http.StatusUnauthorized, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := bearer(tc.token)
			for name, value := range tc.conditional {
				headers[name] = value
			}
			rec := doRequestRaw(t, e, http.MethodGet, path, "", "", headers)
			if rec.Code != tc.status || rec.Header().Get("Content-Range") != tc.contentRange ||
				tc.body != "" && rec.Body.String() != tc.body {
				t.Fatalf("returned status %d, %d bytes, headers %v", rec.Code, rec.Body.Len(), rec.Header())
			}
			if tc.status >= 400 && (rec.Header().Get("Content-Disposition") != "" || rec.Header().Get("ETag") != "") {
				t.Fatalf("failed request received attachment headers: %v", rec.Header())
			}
			if tc.status == http.StatusNotModified && (rec.Body.Len() != 0 ||
				rec.Header().Get("ETag") != h.Get("ETag") || rec.Header().Get("Content-Disposition") != "") {
				t.Fatalf("not-modified response returned %d bytes and headers %v", rec.Body.Len(), rec.Header())
			}
			if tc.status != http.StatusUnauthorized && rec.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("download response did not disable caching: %v", rec.Header())
			}
		})
	}
}

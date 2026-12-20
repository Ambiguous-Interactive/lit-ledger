package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
	"github.com/labstack/echo/v5"
)

func TestLocalUploadSessionChecksEPUBAfterServerStart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfg := &config.Config{
		DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: filepath.Join(dir, "private-media")},
	}
	e, database := setupTestServerWithoutDefaultAuth(t, cfg)
	library := seedBookAuthzLibrary(t, database, "EPUB validation")
	uploader := seedBookAuthzPrincipal(t, database, "epub-uploader@example.test")
	peer := seedBookAuthzPrincipal(t, database, "epub-peer@example.test")
	seedBookAuthzMembership(t, database, library.ID, uploader.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, peer.UserID, models.InvitationRoleContributor)
	stage := func(id, content string) string {
		t.Helper()
		scope := fmt.Sprintf("?libraryId=%d&uploadId=%s", library.ID, id)
		session := "/api/upload-sessions" + scope
		reservation := fmt.Sprintf(`{"fileName":"Upload.epub","sizeBytes":%d,"sha256":"%x"}`, len(content), sha256.Sum256([]byte(content)))
		headers := bearer(uploader.Token)
		rec := doRequestWithHeaders(t, e, http.MethodPut, session, reservation, headers)
		if rec.Code != http.StatusOK {
			t.Fatalf("reserve: HTTP %d, %s", rec.Code, rec.Body.String())
		}
		headers["Content-Type"] = "application/octet-stream"
		rec = doRequestWithHeaders(t, e, http.MethodPut, "/api/upload-session-content"+scope, content, headers)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"uploaded"`) {
			t.Fatalf("stage: HTTP %d, %s", rec.Code, rec.Body.String())
		}
		return session
	}
	valid := stage("a09aa09a-81a1-4ba2-82a2-0123456789ab", privateIntakeEPUB(t))
	invalid := stage("a09aa09a-81a1-4ba2-82a2-0123456789ac", "This is a text file.")
	const changedID = "a09aa09a-81a1-4ba2-82a2-0123456789ad"
	content := privateIntakeEPUB(t)
	changed := stage(changedID, content)
	changedPath := filepath.Join(cfg.Storage.LocalRoot, "intake", fmt.Sprint(library.ID), fmt.Sprint(uploader.UserID), changedID, "ebook")
	if err := os.WriteFile(changedPath, []byte(strings.Repeat("x", len(content))), 0o600); err != nil {
		t.Fatal(err)
	}

	restarted := echo.New()
	restarted.HTTPErrorHandler = api.ErrorHandler
	workers := api.RegisterRoutes(restarted, database, cfg, nil, nil, nil, nil)
	t.Cleanup(workers.StopBackground)
	if err := workers.IdentityCleanup.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := workers.IdentityCleanup.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	expect := func(url, marker string) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); ; {
			rec := doRequestWithHeaders(t, restarted, http.MethodGet, url, "", bearer(uploader.Token))
			if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), marker) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %s: HTTP %d, %s", marker, rec.Code, rec.Body.String())
			}
			time.Sleep(10 * time.Millisecond)
		}
		rec := doRequestWithHeaders(t, restarted, http.MethodGet, url, "", bearer(peer.Token))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("peer could see private validation: HTTP %d, %s", rec.Code, rec.Body.String())
		}
	}
	expect(valid, `"epubMetadata":{"title":"Test Book","creator":"Test Author"}`)
	expect(invalid, `"validationError":"invalid_epub"`)
	expect(changed, `"validationError":"content_mismatch"`)

	e = restarted
	live := stage("a09aa09a-81a1-4ba2-82a2-0123456789ae", content)
	expect(live, `"epubMetadata":{"title":"Test Book","creator":"Test Author"}`)
	stage(changedID, content)
	expect(changed, `"epubMetadata":{"title":"Test Book","creator":"Test Author"}`)
	repaired := doRequestWithHeaders(t, restarted, http.MethodGet, changed, "", bearer(uploader.Token))
	if strings.Contains(repaired.Body.String(), "validationError") {
		t.Fatalf("repaired session retained prior validation error: %s", repaired.Body.String())
	}
}

func TestLocalUploadSessionStagesAndRetriesWithoutPublishing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	mediaRoot := filepath.Join(dir, "private-media")
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath:  filepath.Join(dir, "test.db"),
		DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: mediaRoot},
	})
	library := seedBookAuthzLibrary(t, database, "Upload intake")
	otherLibrary := seedBookAuthzLibrary(t, database, "Other intake")
	contributor := seedBookAuthzPrincipal(t, database, "intake-contributor@example.test")
	reader := seedBookAuthzPrincipal(t, database, "intake-reader@example.test")
	otherContributor := seedBookAuthzPrincipal(t, database, "intake-other@example.test")
	seedBookAuthzMembership(t, database, library.ID, contributor.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)
	seedBookAuthzMembership(t, database, library.ID, otherContributor.UserID, models.InvitationRoleContributor)

	const uploadID = "a09aa09a-81a1-4ba2-82a2-0123456789ab"
	content := privateIntakeEPUB(t)
	query := fmt.Sprintf("?libraryId=%d&uploadId=%s", library.ID, uploadID)
	session := "/api/upload-sessions" + query
	contentURL := "/api/upload-session-content" + query
	reservation := fmt.Sprintf(`{"fileName":"A Test Book.epub","sizeBytes":%d,"sha256":"%x"}`, len(content), sha256.Sum256([]byte(content)))
	assertStatus := func(method, url, body, token string, status int, contentType string) {
		t.Helper()
		headers := bearer(token)
		if contentType != "" {
			headers["Content-Type"] = contentType
		}
		rec := doRequestWithHeaders(t, e, method, url, body, headers)
		if rec.Code != status {
			t.Fatalf("%s %s status = %d, want %d. body=%s", method, url, rec.Code, status, rec.Body.String())
		}
	}
	assertStatus(http.MethodPut, session, reservation, reader.Token, http.StatusForbidden, "")
	assertStatus(http.MethodPut, session, reservation, "", http.StatusUnauthorized, "")
	badBody := doRequestWithHeaders(t, e, http.MethodPut, session, "{", bearer(contributor.Token))
	if badBody.Code != http.StatusBadRequest ||
		!strings.Contains(badBody.Body.String(), `"message":"a valid JSON reservation is required"`) {
		t.Fatalf("malformed reservation: %d, body=%s", badBody.Code, badBody.Body.String())
	}
	otherSession := fmt.Sprintf("/api/upload-sessions?libraryId=%d&uploadId=%s", otherLibrary.ID, uploadID)
	assertStatus(http.MethodPut, otherSession, reservation, contributor.Token, http.StatusForbidden, "")
	assertStatus(http.MethodPut, session, reservation, contributor.Token, http.StatusOK, "")
	assertStatus(http.MethodPut, session, reservation, contributor.Token, http.StatusOK, "")
	assertStatus(http.MethodPut, session, strings.Replace(reservation, "A Test", "B Test", 1), contributor.Token, http.StatusConflict, "")
	assertStatus(http.MethodPut, contentURL, content[:10], contributor.Token, http.StatusBadRequest, "application/octet-stream")
	assertStatus(http.MethodPut, contentURL, content, contributor.Token, http.StatusUnsupportedMediaType, "")
	assertStatus(http.MethodPut, contentURL, content, otherContributor.Token, http.StatusNotFound, "application/octet-stream")

	interrupted := io.MultiReader(strings.NewReader(content[:10]), iotest.ErrReader(io.ErrUnexpectedEOF))
	req := httptest.NewRequest(http.MethodPut, contentURL, interrupted)
	req.ContentLength = int64(len(content))
	req.Header.Set("Authorization", "Bearer "+contributor.Token)
	req.Header.Set("Content-Type", "application/octet-stream")
	interruptedResponse := httptest.NewRecorder()
	e.ServeHTTP(interruptedResponse, req)
	if interruptedResponse.Code != http.StatusBadRequest {
		t.Fatalf("interrupted stream = %d, body=%s", interruptedResponse.Code, interruptedResponse.Body.String())
	}
	assertStagedFiles(t, mediaRoot, "")

	rec := doRequestWithHeaders(t, e, http.MethodGet, session, "", bearer(contributor.Token))
	var response struct {
		Data struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &response)
	if rec.Code != http.StatusOK || response.Data.Status != "uploading" || response.Data.ID != uploadID {
		t.Fatalf("interrupted transfer status = %d, data = %+v", rec.Code, response.Data)
	}

	assertStatus(http.MethodPut, contentURL, strings.Repeat("x", len(content)), contributor.Token, http.StatusBadRequest, "application/octet-stream")
	assertStagedFiles(t, mediaRoot, "")
	assertStatus(http.MethodPut, contentURL, content, contributor.Token, http.StatusOK, "application/octet-stream")
	assertStatus(http.MethodPut, contentURL, content, contributor.Token, http.StatusOK, "application/octet-stream")
	assertStatus(http.MethodPut, contentURL, strings.Repeat("x", len(content)), contributor.Token, http.StatusBadRequest, "application/octet-stream")
	assertStagedFiles(t, mediaRoot, content)
	assertStatus(http.MethodGet, session, "", reader.Token, http.StatusNotFound, "")
	assertStatus(http.MethodGet, session, "", otherContributor.Token, http.StatusNotFound, "")
	assertStatus(http.MethodGet, otherSession, "", contributor.Token, http.StatusNotFound, "")
	assertStatus(http.MethodDelete, session, "", otherContributor.Token, http.StatusNotFound, "")
	rec = doRequestWithHeaders(t, e, http.MethodGet, session, "", bearer(contributor.Token))
	if strings.Contains(rec.Body.String(), "storageKey") || strings.Contains(rec.Body.String(), "private-media") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("upload status should report private metadata only, with no caching")
	}
	parseJSON(t, rec.Body, &response)
	if rec.Code != http.StatusOK || response.Data.Status != "uploaded" {
		t.Fatalf("completed transfer status = %d, data = %+v", rec.Code, response.Data)
	}
	var books int
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT count(*) FROM books WHERE library_id = ?", library.ID).Scan(&books); err != nil || books != 0 {
		t.Fatalf("unreviewed content must not create books: books=%d, error=%v", books, err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(t.Context(), &models.LibraryMembership{
		LibraryID: library.ID, UserID: contributor.UserID, Role: models.InvitationRoleRevoked,
	}); err != nil {
		t.Fatal(err)
	}
	assertStatus(http.MethodGet, session, "", contributor.Token, http.StatusNotFound, "")
	assertStatus(http.MethodDelete, session, "", contributor.Token, http.StatusNotFound, "")
	seedBookAuthzMembership(t, database, library.ID, contributor.UserID, models.InvitationRoleContributor)
	assertStatus(http.MethodDelete, session, "", contributor.Token, http.StatusNoContent, "")
	assertStatus(http.MethodDelete, session, "", contributor.Token, http.StatusNoContent, "")
	assertStatus(http.MethodPut, contentURL, content, contributor.Token, http.StatusConflict, "application/octet-stream")
	assertStagedFiles(t, mediaRoot, "")
	var auditCount int
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT count(*) FROM audit_events WHERE target_type = 'upload_session' AND target_id = ?", uploadID).Scan(&auditCount); err != nil || auditCount != 3 {
		t.Fatalf("upload lifecycle audit count = %d, want 3, error=%v", auditCount, err)
	}
}

func assertStagedFiles(t *testing.T, root, want string) {
	t.Helper()
	staged := os.DirFS(filepath.Join(root, "intake"))
	var files []string
	err := fs.WalkDir(staged, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) && want == "" {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if want == "" {
		if len(files) != 0 {
			t.Fatalf("found %d staged files after interruption or discard", len(files))
		}
		return
	}
	if len(files) != 1 {
		t.Fatalf("found %d staged files after retry, want 1", len(files))
	}
	data, err := fs.ReadFile(staged, files[0])
	if err != nil || string(data) != want {
		t.Fatalf("staged file differs from the retry body: length=%d, error=%v", len(data), err)
	}
}

func privateIntakeEPUB(t *testing.T) string {
	t.Helper()
	return privateIntakeEPUBEdition(t, "162623d8-005d-4de9-a477-08f288b11ebf", "Test")
}

func privateIntakeEPUBEdition(t *testing.T, editionID, chapter string) string {
	t.Helper()
	var epub bytes.Buffer
	writer := zip.NewWriter(&epub)
	add := func(name, body string, method uint16) {
		t.Helper()
		entry, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, body); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip", zip.Store)
	add("META-INF/container.xml", `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:other="urn:example:additional-metadata" version="1.0"><rootfiles><other:rootfile full-path="alternate.opf"/><rootfile full-path="./Test%20Book.opf" media-type="application/oebps-package+xml" other:full-path="alternate.opf"/></rootfiles></container>`, zip.Deflate)
	add("Test Book.opf", fmt.Sprintf(`<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="id" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">urn:uuid:%s</dc:identifier><dc:title>Test Book</dc:title><dc:creator>Test Author</dc:creator><dc:language>en</dc:language><meta property="dcterms:modified">2024-01-01T00:00:00Z</meta></metadata><manifest><item id="content" href="book.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest><spine><itemref idref="content"/></spine></package>`, editionID), zip.Deflate)
	add("book.xhtml", fmt.Sprintf(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="en" xml:lang="en"><head><title>Test Book</title></head><body><nav epub:type="toc"><ol><li><a href="#test">Test</a></li></ol></nav><h1 id="test">%s</h1></body></html>`, chapter), zip.Deflate)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return epub.String()
}

func TestLocalUploadSessionRecoversAfterStagingAuditFailure(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfg := &config.Config{
		DBPath: filepath.Join(dir, "staging.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: filepath.Join(dir, "media")},
	}
	e, database := setupTestServerWithoutDefaultAuth(t, cfg)
	owner := seedBookAuthzPrincipal(t, database, "staging-recovery@example.test")
	seedBookAuthzMembership(t, database, models.DefaultLibraryID, owner.UserID, models.InvitationRoleContributor)
	const content = "recover this private upload"
	const query = "?libraryId=1&uploadId=10101010-1010-4010-8010-101010101010"
	reservation := fmt.Sprintf(`{"fileName":"Retry.epub","sizeBytes":%d,"sha256":"%x"}`, len(content), sha256.Sum256([]byte(content)))
	sessionURL := "/api/upload-sessions" + query
	contentURL := "/api/upload-session-content" + query
	headers := bearer(owner.Token)
	if rec := doRequestWithHeaders(t, e, http.MethodPut, sessionURL, reservation, headers); rec.Code != http.StatusOK {
		t.Fatalf("reserve: %d, body=%s", rec.Code, rec.Body.String())
	}
	if _, err := database.Writer().ExecContext(t.Context(), `
		CREATE TRIGGER fail_stage_audit BEFORE INSERT ON audit_events
		WHEN NEW.event_type = 'upload.staged'
		BEGIN SELECT RAISE(ABORT, 'test stage audit failure'); END`); err != nil {
		t.Fatal(err)
	}
	binaryHeaders := bearer(owner.Token)
	binaryHeaders["Content-Type"] = "application/octet-stream"
	if rec := doRequestWithHeaders(t, e, http.MethodPut, contentURL, content, binaryHeaders); rec.Code < 400 {
		t.Fatalf("staging should report the transaction failure: %d", rec.Code)
	}
	assertStagedFiles(t, cfg.Storage.LocalRoot, content)
	if rec := doRequestWithHeaders(t, e, http.MethodGet, sessionURL, "", headers); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"uploading"`) {
		t.Fatalf("failed transaction should leave the reservation retryable: %d, body=%s", rec.Code, rec.Body.String())
	}
	if _, err := database.Writer().ExecContext(t.Context(), "DROP TRIGGER fail_stage_audit"); err != nil {
		t.Fatal(err)
	}
	var storageKey string
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT storage_key FROM upload_sessions").Scan(&storageKey); err != nil {
		t.Fatal(err)
	}
	scratch := filepath.Join(cfg.Storage.LocalRoot, filepath.Dir(filepath.FromSlash(storageKey)), ".upload-0123456789abcdef")
	if err := os.WriteFile(scratch, []byte("interrupted process"), 0o600); err != nil {
		t.Fatal(err)
	}

	restarted, _ := setupTestServerWithoutDefaultAuth(t, cfg)
	if rec := doRequestWithHeaders(t, restarted, http.MethodPut, contentURL, content, binaryHeaders); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"uploaded"`) {
		t.Fatalf("retry after restart did not finish staging: %d, body=%s", rec.Code, rec.Body.String())
	}
	assertStagedFiles(t, cfg.Storage.LocalRoot, content)
	objectPath := filepath.Join(cfg.Storage.LocalRoot, filepath.FromSlash(storageKey))
	if err := os.Remove(objectPath); err != nil {
		t.Fatal(err)
	}
	if rec := doRequestWithHeaders(t, restarted, http.MethodPut, contentURL, content, binaryHeaders); rec.Code != http.StatusOK {
		t.Fatalf("replaying a completed transfer did not restore the missing object: %d", rec.Code)
	}
	assertStagedFiles(t, cfg.Storage.LocalRoot, content)

	corrupted := strings.Repeat("x", len(content))
	if err := os.WriteFile(objectPath, []byte(corrupted), 0o600); err != nil {
		t.Fatal(err)
	}
	if rec := doRequestWithHeaders(t, restarted, http.MethodPut, contentURL, content, binaryHeaders); rec.Code != http.StatusOK {
		t.Fatalf("replaying a completed transfer did not restore corrupt bytes: %d, body=%s", rec.Code, rec.Body.String())
	}
	assertStagedFiles(t, cfg.Storage.LocalRoot, content)

	if err := os.WriteFile(scratch, []byte("interrupted replay"), 0o600); err != nil {
		t.Fatal(err)
	}
	provider, err := storage.NewLocalProvider(cfg.Storage.LocalRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	cleaner := services.NewLocalUploadService(db.NewUploadSessionRepository(database), provider)
	if count, err := cleaner.Cleanup(t.Context()); err != nil || count != 0 {
		t.Fatalf("scratch cleanup released %d reservations, error=%v", count, err)
	}
	assertStagedFiles(t, cfg.Storage.LocalRoot, content)
	var status string
	var size int
	var charged bool
	if err := database.Reader().QueryRowContext(t.Context(), `
		SELECT status, size_bytes, discarded_at IS NULL FROM upload_sessions WHERE storage_key = ?`,
		storageKey).Scan(&status, &size, &charged); err != nil {
		t.Fatal(err)
	}
	if status != "uploaded" || size != len(content) || !charged {
		t.Fatalf("scratch cleanup changed staged reservation: status=%s, size=%d, charged=%t", status, size, charged)
	}
}

func TestLocalUploadSessionErasureAndRevocationCleanup(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	mediaRoot := filepath.Join(dir, "media")
	e, database := setupTestServerWithoutDefaultAuth(t, &config.Config{
		DBPath: filepath.Join(dir, "erasure.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: mediaRoot},
	})
	const libraryID = models.DefaultLibraryID
	owner := seedBookAuthzPrincipal(t, database, "erase-upload@example.test")
	revoked := seedBookAuthzPrincipal(t, database, "revoke-upload@example.test")
	for _, uploader := range []bookAuthzPrincipal{owner, revoked} {
		seedBookAuthzMembership(t, database, libraryID, uploader.UserID, models.InvitationRoleContributor)
	}

	const content = "personal private media"
	const ownerUpload = "33333333-3333-4333-8333-333333333333"
	const revokedUpload = "44444444-4444-4444-8444-444444444444"
	reserveAndStage := func(uploader bookAuthzPrincipal, name, id string) {
		t.Helper()
		query := fmt.Sprintf("?libraryId=%d&uploadId=%s", libraryID, id)
		body := fmt.Sprintf(`{"fileName":%q,"sizeBytes":%d,"sha256":"%x"}`, name, len(content), sha256.Sum256([]byte(content)))
		headers := bearer(uploader.Token)
		if rec := doRequestWithHeaders(t, e, http.MethodPut, "/api/upload-sessions"+query, body, headers); rec.Code != http.StatusOK {
			t.Fatalf("reserve: %d, body=%s", rec.Code, rec.Body.String())
		}
		headers["Content-Type"] = "application/octet-stream"
		if rec := doRequestWithHeaders(t, e, http.MethodPut, "/api/upload-session-content"+query, content, headers); rec.Code != http.StatusOK {
			t.Fatalf("stage: %d, body=%s", rec.Code, rec.Body.String())
		}
	}
	reserveAndStage(owner, "Erased.epub", ownerUpload)
	reserveAndStage(revoked, "Revoked.epub", revokedUpload)

	rec := doRequestWithHeaders(t, e, http.MethodGet, "/api/profile/export", "", bearer(owner.Token))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"fileName":"Erased.epub"`) ||
		strings.Contains(body, "Revoked.epub") || strings.Contains(body, "storageKey") {
		t.Fatalf("profile export did not contain only the owner's upload metadata: %d", rec.Code)
	}
	if rec := doRequestWithHeaders(t, e, http.MethodPost, "/api/profile/delete", "", bearer(owner.Token)); rec.Code != http.StatusNoContent {
		t.Fatalf("erase: %d, body=%s", rec.Code, rec.Body.String())
	}
	var name, digest, status string
	if err := database.Reader().QueryRowContext(t.Context(),
		"SELECT file_name, sha256, status FROM upload_sessions WHERE id = ?", ownerUpload).Scan(&name, &digest, &status); err != nil {
		t.Fatal(err)
	}
	if name != "" || digest == fmt.Sprintf("%x", sha256.Sum256([]byte(content))) || status != "rejected" {
		t.Fatalf("erasure retained upload metadata or an active session")
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(t.Context(), &models.LibraryMembership{
		LibraryID: libraryID, UserID: revoked.UserID, Role: models.InvitationRoleRevoked,
	}); err != nil {
		t.Fatal(err)
	}
	provider, err := storage.NewLocalProvider(mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	// A fresh service can recover the private files from the durable cleanup
	// records without either uploader's token or active grants.
	cleaner := services.NewLocalUploadService(db.NewUploadSessionRepository(database), provider)
	if count, err := cleaner.Cleanup(t.Context()); err != nil || count != 2 {
		t.Fatalf("recovered local upload cleanup = %d, err=%v", count, err)
	}
	assertStagedFiles(t, mediaRoot, "")
	var pending, erased int
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM upload_sessions WHERE discarded_at IS NULL").Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if err := database.Reader().QueryRowContext(t.Context(), "SELECT COUNT(*) FROM upload_sessions WHERE id = ?", ownerUpload).Scan(&erased); err != nil {
		t.Fatal(err)
	}
	if pending != 0 || erased != 0 {
		t.Fatalf("cleanup left %d quota reservations and %d erased upload records", pending, erased)
	}
}

func TestLocalUploadSessionRejectsDiscardFromAnotherServerDuringTransfer(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfg := &config.Config{
		DBPath: filepath.Join(dir, "concurrent.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: filepath.Join(dir, "media")},
	}
	e, database := setupTestServerWithoutDefaultAuth(t, cfg)
	otherServer, _ := setupTestServerWithoutDefaultAuth(t, cfg)
	owner := seedBookAuthzPrincipal(t, database, "staging-concurrent@example.test")
	seedBookAuthzMembership(t, database, models.DefaultLibraryID, owner.UserID, models.InvitationRoleContributor)
	const content = "in-flight private upload"
	const query = "?libraryId=1&uploadId=20202020-2020-4020-8020-202020202020"
	reservation := fmt.Sprintf(`{"fileName":"In Flight.epub","sizeBytes":%d,"sha256":"%x"}`, len(content), sha256.Sum256([]byte(content)))
	sessionURL := "/api/upload-sessions" + query
	contentURL := "/api/upload-session-content" + query
	headers := bearer(owner.Token)
	if rec := doRequestWithHeaders(t, e, http.MethodPut, sessionURL, reservation, headers); rec.Code != http.StatusOK {
		t.Fatalf("reserve: %d, body=%s", rec.Code, rec.Body.String())
	}
	started := make(chan struct{})
	allowRead := make(chan struct{})
	body := io.MultiReader(&gatedUploadRead{started: started, allow: allowRead}, strings.NewReader(content))
	req := httptest.NewRequest(http.MethodPut, contentURL, body)
	req.Header.Set("Authorization", "Bearer "+owner.Token)
	req.Header.Set("Content-Type", "application/octet-stream")
	done := make(chan *uploadDeadlineRecorder, 1)
	go func() {
		rec := &uploadDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
		e.ServeHTTP(rec, req)
		done <- rec
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(allowRead)
		t.Fatal("transfer did not reach storage")
	}
	discard := doRequestWithHeaders(t, otherServer, http.MethodDelete, sessionURL, "", headers)
	close(allowRead)
	if discard.Code != http.StatusConflict {
		t.Errorf("discard during transfer: %d, want 409. body=%s", discard.Code, discard.Body.String())
	}
	select {
	case rec := <-done:
		if rec.Code != http.StatusOK {
			t.Fatalf("in-flight stage: %d, body=%s", rec.Code, rec.Body.String())
		}
		if len(rec.deadlines) != 2 || rec.deadlines[0].IsZero() || !rec.deadlines[1].IsZero() {
			t.Fatalf("staging should set and clear the read deadline, got %v", rec.deadlines)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not finish")
	}
	if rec := doRequestWithHeaders(t, otherServer, http.MethodDelete, sessionURL, "", headers); rec.Code != http.StatusNoContent {
		t.Fatalf("discard after transfer: %d, body=%s", rec.Code, rec.Body.String())
	}
	assertStagedFiles(t, filepath.Join(dir, "media"), "")
}

type gatedUploadRead struct {
	started chan<- struct{}
	allow   <-chan struct{}
}

func (r *gatedUploadRead) Read([]byte) (int, error) {
	close(r.started)
	<-r.allow
	return 0, io.EOF
}

type uploadDeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (r *uploadDeadlineRecorder) SetReadDeadline(deadline time.Time) error {
	r.deadlines = append(r.deadlines, deadline)
	return nil
}

//go:build unix

package api_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/storage"
)

// TestScannerlessIntakeJourney proves a server with no malware scanner
// configured can still take an EPUB from reserve to a published, downloadable
// asset. Validation records the explicit "unscanned" verdict — without clamd
// no scan worker ever runs, so the empty pending status would otherwise stall
// edition review forever — review and publication accept it, the published
// asset row carries the same honest state, and the full reader journey
// (download, progress sync, auto-created reading status) works end to end.
func TestScannerlessIntakeJourney(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := &config.Config{
		DBPath: filepath.Join(dir, "scannerless.db"), DataDir: dir,
		Storage: storage.Config{Kind: storage.KindLocal, LocalRoot: filepath.Join(dir, "media")},
	}
	_, database := setupTestServerWithoutDefaultAuth(t, cfg)
	owner := seedBookAuthzPrincipal(t, database, "scannerless-owner@example.test")
	library := seedBookAuthzLibrary(t, database, "Scannerless library")
	seedBookAuthzMembership(t, database, library.ID, owner.UserID, models.InvitationRoleContributor)
	book := seedBookAuthzBook(t, database, models.Book{Title: "Test Book", Source: "manual", LibraryID: library.ID})
	// The workers start without clamd: validation runs, the scan worker is
	// never wired (WithClamAV only arms its wake on a configured socket).
	// The intake journey starts its own echo so the started workers own the
	// live upload service; use the echo it returns.
	e, _ := startUploadScanTestServer(t, database, cfg)
	adminToken := defaultAuthTokenForTest(t, e)

	request := func(method, url, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := doRequestRaw(t, e, method, url, body, "", bearer(token))
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, url, rec.Code, want, rec.Body)
		}
		return rec
	}

	content := privateIntakeEPUB(t)
	const uploadID = "8b6e10c2-4b7f-4e8f-9a1d-2c3d4e5f6a7b"
	scope := fmt.Sprintf("?libraryId=%d&uploadId=%s", library.ID, uploadID)
	statusURL, contentURL := "/api/upload-sessions"+scope, "/api/upload-session-content"+scope
	reviewURL, publishURL := "/api/upload-session-review"+scope, "/api/upload-session-publication"+scope

	reservation := fmt.Sprintf(`{"fileName":"Test Book.epub","sizeBytes":%d,"sha256":"%x"}`,
		len(content), sha256.Sum256([]byte(content)))
	request(http.MethodPut, statusURL, reservation, owner.Token, http.StatusOK)
	binaryHeaders := bearer(owner.Token)
	binaryHeaders["Content-Type"] = "application/octet-stream"
	// A concurrent cleanup pass can hold the stage lock; retry the busy 409s
	// exactly like the reviewed intake journey does.
	stage := func() *httptest.ResponseRecorder {
		return doRequestWithHeaders(t, e, http.MethodPut, contentURL, content, binaryHeaders)
	}
	if rec := retryBusyUpload(stage); rec.Code != http.StatusOK {
		t.Fatalf("PUT stage returned %d: %s", rec.Code, rec.Body)
	}

	var session api.ItemResponse[models.UploadSession]
	deadline := time.Now().Add(uploadScanTestTimeout)
	for {
		rec := doRequestRaw(t, e, http.MethodGet, statusURL, "", "", bearer(owner.Token))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET status returned %d: %s", rec.Code, rec.Body)
		}
		parseJSON(t, rec.Body, &session)
		if session.Data.Status == models.UploadUploaded && session.Data.ScanStatus == models.UploadScanUnscanned &&
			session.Data.EPUBMetadata != nil {
			break
		}
		if session.Data.Status == models.UploadRejected || !time.Now().Before(deadline) {
			t.Fatalf("upload never became unscanned-valid: status=%s scanStatus=%s metadata=%+v",
				session.Data.Status, session.Data.ScanStatus, session.Data.EPUBMetadata)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if session.Data.EPUBMetadata.Title != "Test Book" || session.Data.EPUBMetadata.Creator != "Test Author" {
		t.Fatalf("unexpected EPUB metadata: %+v", session.Data.EPUBMetadata)
	}

	choice := fmt.Sprintf(`{"bookId":%d,"newEdition":true}`, book)
	request(http.MethodPut, reviewURL, choice, owner.Token, http.StatusOK)
	rec := request(http.MethodPut, publishURL, "", owner.Token, http.StatusOK)
	var published api.ItemResponse[models.LibraryEPUBAsset]
	parseJSON(t, rec.Body, &published)
	asset := published.Data
	if asset.ID == "" || asset.LibraryID != library.ID || asset.EditionID == 0 || asset.PublishedAt == nil {
		t.Fatalf("unexpected published asset: %+v", asset)
	}

	// The asset row records the honest state, not a fabricated "clean".
	var scanStatus string
	if err := database.Reader().QueryRowContext(t.Context(),
		"SELECT scan_status FROM storage_assets WHERE id = ?", asset.ID).Scan(&scanStatus); err != nil {
		t.Fatal(err)
	}
	if scanStatus != string(models.UploadScanUnscanned) {
		t.Fatalf("storage_assets.scan_status = %q, want %q", scanStatus, models.UploadScanUnscanned)
	}

	var assets api.ListResponse[models.LibraryEPUBAsset]
	rec = request(http.MethodGet, fmt.Sprintf("/api/book-epub-assets?bookId=%d", book), "", owner.Token, http.StatusOK)
	parseJSON(t, rec.Body, &assets)
	if assets.Meta.Total != 1 || len(assets.Data) != 1 || assets.Data[0].ID != asset.ID {
		t.Fatalf("expected exactly the published asset: %+v (meta %+v)", assets.Data, assets.Meta)
	}

	rec = doRequestRaw(t, e, http.MethodGet, "/api/book-epub-asset-download?assetId="+asset.ID, "", "", bearer(owner.Token))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/epub+zip" {
		t.Fatalf("asset download returned %d (%s): %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	if rec.Body.String() != content {
		t.Fatal("asset download returned different bytes than the staged EPUB")
	}

	// Progress sync records against the unscanned asset and auto-creates the
	// work-level reading status.
	progressBody := fmt.Sprintf(
		`{"percentage":0.42,"assetId":%q,"locator":"/body/DocFragment[1]","device":"phone","deviceId":"device-1"}`,
		asset.ID)
	rec = doRequestRaw(t, e, http.MethodPut, fmt.Sprintf("/api/books/%d/progress", book), progressBody, "", bearer(owner.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT progress returned %d: %s", rec.Code, rec.Body)
	}
	rec = doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/progress", book), "", "", bearer(owner.Token))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"percentage":0.42`) {
		t.Fatalf("GET progress returned %d: %s", rec.Code, rec.Body)
	}
	rec = doRequestRaw(t, e, http.MethodGet, fmt.Sprintf("/api/books/%d/reading-status", book), "", "", bearer(owner.Token))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"reading"`) {
		t.Fatalf("GET reading-status returned %d: %s", rec.Code, rec.Body)
	}

	// The unscanned verdict is audited like every other scan outcome.
	url := fmt.Sprintf("/api/audit/events?eventType=%s&libraryId=%d&targetUserId=%d",
		"upload.scan_unscanned", library.ID, owner.UserID)
	rec = doRequestWithHeaders(t, e, http.MethodGet, url, "", bearer(adminToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("listing unscanned audits returned %d: %s", rec.Code, rec.Body)
	}
	var result auditEventAPIResponse
	parseJSON(t, rec.Body, &result)
	if result.Meta.Total != 1 || len(result.Data) != 1 {
		t.Fatalf("expected one unscanned audit for %s: %+v", uploadID, result)
	}
	if event := result.Data[0]; event.Outcome != models.AuditOutcomeSuccess ||
		event.TargetType != "upload_session" || event.TargetID != uploadID {
		t.Fatalf("unexpected unscanned audit: %+v", event)
	}
}

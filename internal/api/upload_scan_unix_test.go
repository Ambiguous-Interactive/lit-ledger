//go:build unix

package api_test

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
	"github.com/labstack/echo/v5"
)

const uploadScanTestTimeout = 5 * time.Second

// pollWait scales poll deadlines that wait on the asynchronous scan worker.
// Coverage-mode instrumentation slows the whole-package run far past the
// default, so the deadline widens there; the poll still returns as soon as
// the work lands, so the healthy path gains no wall time. Real I/O bounds
// (ClamAV socket deadlines, worker stop) keep uploadScanTestTimeout.
func pollWait() time.Time {
	if testing.CoverMode() != "" {
		return time.Now().Add(90 * time.Second)
	}
	return time.Now().Add(uploadScanTestTimeout)
}

func TestLocalUploadSessionScansWithClamAV(t *testing.T) {
	socket := testutil.TempUnixSocketPath(t, "clamd.sock")
	listener := testutil.MustListenUnixSocket(t, socket).(*net.UnixListener)
	t.Cleanup(func() { _ = listener.Close() })
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("DB_PATH", filepath.Join(dir, "test.db"))
	t.Setenv("STORAGE_PROVIDER", "local")
	t.Setenv("STORAGE_LOCAL_ROOT", filepath.Join(dir, "media"))
	t.Setenv("STORAGE_PRODUCTION", "false")
	t.Setenv("STORAGE_CLAMD_SOCKET", socket)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	_, database := setupTestServerWithoutDefaultAuth(t, cfg)
	library := seedBookAuthzLibrary(t, database, "Scan intake")
	uploader := seedBookAuthzPrincipal(t, database, "scan-uploader@example.test")
	reader := seedBookAuthzPrincipal(t, database, "scan-reader@example.test")
	seedBookAuthzMembership(t, database, library.ID, uploader.UserID, models.InvitationRoleContributor)
	seedBookAuthzMembership(t, database, library.ID, reader.UserID, models.InvitationRoleReader)

	e, stop := startUploadScanTestServer(t, database, cfg)

	content := privateIntakeEPUB(t)
	stage := func(id string, status int, message string) string {
		t.Helper()
		query := fmt.Sprintf("?libraryId=%d&uploadId=%s", library.ID, id)
		session := "/api/upload-sessions" + query
		reservation := fmt.Sprintf(`{"fileName":"Upload.epub","sizeBytes":%d,"sha256":"%x"}`, len(content), sha256.Sum256([]byte(content)))
		headers := bearer(uploader.Token)
		if rec := doRequestWithHeaders(t, e, http.MethodPut, session, reservation, headers); rec.Code != http.StatusOK {
			t.Fatalf("reserving EPUB returned %d: %s", rec.Code, rec.Body)
		}
		headers["Content-Type"] = "application/octet-stream"
		rec := retryBusyUpload(func() *httptest.ResponseRecorder {
			return doRequestWithHeaders(t, e, http.MethodPut, "/api/upload-session-content"+query, content, headers)
		})
		body := rec.Body.String()
		if rec.Code != status || (message != "" && !strings.Contains(body, `"message":"`+message+`"`)) {
			t.Fatalf("staging EPUB returned %d: %s, want %d and message %q", rec.Code, body, status, message)
		}
		return session
	}

	expect := func(url, status, scanStatus string) {
		t.Helper()
		deadline := pollWait()
		for {
			rec := doRequestWithHeaders(t, e, http.MethodGet, url, "", bearer(uploader.Token))
			body := rec.Body.String()
			if rec.Code == http.StatusOK && strings.Contains(body, `"status":"`+status+`"`) &&
				strings.Contains(body, `"scanStatus":"`+scanStatus+`"`) {
				if strings.Contains(body, socket) || strings.Contains(body, "TestThreat") || strings.Contains(body, "scanner busy") {
					t.Fatalf("private scanner details leaked: %s", body)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %s/%s: HTTP %d, %s", status, scanStatus, rec.Code, body)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	const retryID = "79d0b601-f027-4db6-a1b2-169aa43fc9e2"
	session := stage(retryID, http.StatusOK, "")
	conn := receiveClamdEPUB(t, listener, content)
	expect(session, "uploaded", "scanning")
	replyClamdEPUB(t, conn, "stream: scanner busy ERROR")
	expect(session, "uploaded", "failed")
	adminToken := defaultAuthTokenForTest(t, e)
	assertScanAudit := func(eventType, outcome, uploadID string) {
		t.Helper()
		url := fmt.Sprintf("/api/audit/events?eventType=%s&libraryId=%d&targetUserId=%d", eventType, library.ID, uploader.UserID)
		rec := doRequestWithHeaders(t, e, http.MethodGet, url, "", bearer(adminToken))
		if rec.Code != http.StatusOK {
			t.Fatalf("listing %s audits returned %d: %s", eventType, rec.Code, rec.Body)
		}
		var result auditEventAPIResponse
		parseJSON(t, rec.Body, &result)
		if result.Meta.Total != 1 || len(result.Data) != 1 {
			t.Fatalf("expected one %s audit for %s: %+v", eventType, uploadID, result)
		}
		event := result.Data[0]
		if event.Outcome != outcome || event.TargetType != "upload_session" || event.TargetID != uploadID ||
			event.ActorUserID != nil || event.ActorSessionID != nil || len(event.Metadata) != 0 {
			t.Fatalf("unexpected %s audit: %+v", eventType, event)
		}
	}
	assertScanAudit("upload.scan_failed", models.AuditOutcomeFailure, retryID)
	stage(retryID, http.StatusOK, "")
	if rec := doRequestWithHeaders(t, e, http.MethodGet, session, "", bearer(reader.Token)); rec.Code != http.StatusNotFound {
		t.Fatalf("reader accessed private scan status: %d, %s", rec.Code, rec.Body)
	}

	const infectedID = "8ec0befb-53d0-45b1-ab6d-99f189c8715a"
	infected := stage(infectedID, http.StatusOK, "")
	conn = receiveClamdEPUB(t, listener, content)
	expect(infected, "uploaded", "scanning")
	expect(session, "uploaded", "failed")
	replyClamdEPUB(t, conn, "stream: TestThreat FOUND")
	expect(infected, "rejected", "infected")
	stage(infectedID, http.StatusConflict, "resource already exists")
	infectedPath := filepath.Join(cfg.Storage.LocalRoot, "intake", fmt.Sprint(library.ID), fmt.Sprint(uploader.UserID), infectedID, "ebook")
	if _, err := os.Stat(infectedPath); err != nil {
		t.Fatalf("checking infected bytes before startup cleanup: %v", err)
	}

	const restartID = "fdbc4bd1-0ca5-488a-88ac-3d31bd668fb8"
	interrupted := stage(restartID, http.StatusOK, "")
	conn = receiveClamdEPUB(t, listener, content)
	expect(interrupted, "uploaded", "scanning")
	if err := stop(); err != nil {
		t.Fatalf("worker did not stop while awaiting ClamAV verdict: %v", err)
	}
	expect(interrupted, "uploaded", "scanning")
	if err := conn.SetReadDeadline(time.Now().Add(uploadScanTestTimeout)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("stopping worker did not close the scanner connection: %v", err)
	}

	e, _ = startUploadScanTestServer(t, database, cfg)
	conn = receiveClamdEPUB(t, listener, content)
	expect(session, "uploaded", "scanning")
	replyClamdEPUB(t, conn, "stream: OK")
	expect(session, "uploaded", "clean")
	assertScanAudit("upload.scan_clean", models.AuditOutcomeSuccess, retryID)
	assertScanAudit("upload.scan_failed", models.AuditOutcomeFailure, retryID)
	assertScanAudit("upload.scan_infected", models.AuditOutcomeSuccess, infectedID)
	replyClamdEPUB(t, receiveClamdEPUB(t, listener, content), "stream: OK")
	expect(interrupted, "uploaded", "clean")
	if _, err := os.Stat(infectedPath); !os.IsNotExist(err) {
		t.Fatalf("startup cleanup left infected bytes in place: %v", err)
	}
	expect(infected, "rejected", "infected")
}

func retryBusyUpload(request func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	deadline := pollWait()
	for {
		rec := request()
		if !isBusyUploadResponse(rec) || !time.Now().Before(deadline) {
			return rec
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func isBusyUploadResponse(rec *httptest.ResponseRecorder) bool {
	var response api.ErrorResponse
	return rec.Code == http.StatusConflict &&
		json.Unmarshal(rec.Body.Bytes(), &response) == nil &&
		response.Error.Code == http.StatusConflict &&
		response.Error.Message == "upload staging is busy. Retry this request."
}

func startUploadScanTestServer(t *testing.T, database *db.DB, cfg *config.Config) (*echo.Echo, func() error) {
	t.Helper()
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	workers := api.RegisterRoutes(e, database, cfg, nil, nil, nil, nil)
	t.Cleanup(workers.StopBackground)
	if err := workers.IdentityCleanup.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	stop := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), uploadScanTestTimeout)
		defer cancel()
		return workers.IdentityCleanup.Stop(ctx)
	}
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
	return e, stop
}

func receiveClamdEPUB(t *testing.T, listener *net.UnixListener, content string) net.Conn {
	t.Helper()
	if err := listener.SetDeadline(time.Now().Add(uploadScanTestTimeout)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatalf("ClamAV did not receive a staged EPUB: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetReadDeadline(time.Now().Add(uploadScanTestTimeout)); err != nil {
		t.Fatal(err)
	}
	input := bufio.NewReader(conn)
	if command, err := input.ReadString(0); err != nil || command != "zINSTREAM\x00" {
		t.Fatalf("ClamAV command = %q, error=%v", command, err)
	}
	var received strings.Builder
	for {
		var size uint32
		if err := binary.Read(input, binary.BigEndian, &size); err != nil {
			t.Fatal(err)
		}
		if size == 0 {
			break
		}
		if int64(size) > int64(len(content)-received.Len()) {
			t.Fatalf("scanner received excess bytes: %d", size)
		}
		if _, err := io.CopyN(&received, input, int64(size)); err != nil {
			t.Fatal(err)
		}
	}
	if received.String() != content {
		t.Fatal("ClamAV received a different file")
	}
	return conn
}

func replyClamdEPUB(t *testing.T, conn net.Conn, verdict string) {
	t.Helper()
	if _, err := io.WriteString(conn, verdict+"\x00"); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
}

package api_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/labstack/echo/v5"
)

type errorReadCloser struct {
	err error
}

func (e *errorReadCloser) Read(_ []byte) (int, error) {
	return 0, e.err
}

func (e *errorReadCloser) Close() error {
	return nil
}

func signWebhookBody(body, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func createSyncConfig(t *testing.T, database *db.DB, method, secret string, isActive bool) int64 {
	t.Helper()

	repo := db.NewSyncRepository(database)
	cfg := &models.EbookSyncConfig{
		Name:          "Webhook Ingest",
		Method:        method,
		WebhookSecret: secret,
		IsActive:      isActive,
		FilePatterns:  "*.epub",
	}
	id, err := repo.CreateConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("CreateConfig(): %v", err)
	}
	return id
}

func createWebhookConfig(t *testing.T, database *db.DB, secret string) int64 {
	t.Helper()
	return createSyncConfig(t, database, "webhook", secret, true)
}

func doWebhookRequest(t *testing.T, e *echo.Echo, body, signature string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/ebook-ready", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if signature != "" {
		req.Header.Set("X-Signature-256", signature)
	}

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func doWebhookRequestWithContentType(t *testing.T, e *echo.Echo, body, signature, contentType string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/ebook-ready", strings.NewReader(body))
	if contentType != "" {
		req.Header.Set(echo.HeaderContentType, contentType)
	}
	if signature != "" {
		req.Header.Set("X-Signature-256", signature)
	}

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func doWebhookRequestWithRawBody(t *testing.T, e *echo.Echo, body io.ReadCloser, signature, contentType string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/ebook-ready", nil)
	req.Body = body
	if contentType != "" {
		req.Header.Set(echo.HeaderContentType, contentType)
	}
	if signature != "" {
		req.Header.Set("X-Signature-256", signature)
	}

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestWebhookEbookReadyMissingSignatureRejected(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	configID := createWebhookConfig(t, database, "very-secret")

	body := `{"title":"Dune","author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, "")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing signature, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "missing X-Signature-256 header" {
		t.Fatalf("expected missing signature message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyMissingSignatureRejectedBeforeBodyParsing(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doWebhookRequest(t, e, `{"configId":`, "")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing signature even with malformed JSON, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "missing X-Signature-256 header" {
		t.Fatalf("expected missing signature message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyMissingSignatureRejectsUnreadableBodyWithoutReading(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doWebhookRequestWithRawBody(
		t,
		e,
		&errorReadCloser{err: errors.New("unexpected body read")},
		"",
		echo.MIMEApplicationJSON,
	)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing signature with unreadable body, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "missing X-Signature-256 header" {
		t.Fatalf("expected missing signature message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyInvalidSignatureRejected(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	configID := createWebhookConfig(t, database, "very-secret")

	body := `{"title":"Dune Messiah","author":"Frank Herbert","format":"epub","filePath":"incoming/dune-messiah.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, "sha256=deadbeef")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid signature, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "invalid HMAC signature" {
		t.Fatalf("expected invalid signature message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyInvalidSignatureRejectedBeforeFullPayloadUnmarshal(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	configID := createWebhookConfig(t, database, "very-secret")

	body := `{"title":123,"author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, signWebhookBody(body, "wrong-secret"))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid signature before full payload unmarshal, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "invalid HMAC signature" {
		t.Fatalf("expected invalid signature message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyInvalidSignatureRejectsUnreadableBodyWithoutReading(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doWebhookRequestWithRawBody(
		t,
		e,
		&errorReadCloser{err: errors.New("unexpected body read")},
		"sha256=deadbeef",
		echo.MIMEApplicationJSON,
	)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid signature with unreadable body, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "invalid HMAC signature" {
		t.Fatalf("expected invalid signature message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyOversizedSignatureRejectsUnreadableBodyWithoutReading(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doWebhookRequestWithRawBody(
		t,
		e,
		&errorReadCloser{err: errors.New("unexpected body read")},
		strings.Repeat("a", (1<<20)+1),
		echo.MIMEApplicationJSON,
	)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for oversized signature with unreadable body, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "invalid HMAC signature" {
		t.Fatalf("expected invalid signature message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyValidSignatureRejectsMalformedPayload(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	secret := "very-secret"
	configID := createWebhookConfig(t, database, secret)

	body := `{"title":123,"author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, signWebhookBody(body, secret))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed payload after signature verification, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "body: invalid request body" {
		t.Fatalf("expected invalid request body validation message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyRejectsBodyOverLimit(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	configID := createWebhookConfig(t, database, "very-secret")

	oversizedTitle := strings.Repeat("a", (1<<20)+32)
	body := `{"title":"` + oversizedTitle + `","author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, "sha256="+strings.Repeat("a", sha256.Size*2))

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized body, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "request body exceeds 1 MiB limit" {
		t.Fatalf("expected body-limit message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyRejectsUnsupportedContentType(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	secret := "very-secret"
	configID := createWebhookConfig(t, database, secret)

	body := `{"title":"Dune","author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequestWithContentType(t, e, body, signWebhookBody(body, secret), "text/plain")

	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for unsupported content type, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "unsupported content type; expected application/json" {
		t.Fatalf("expected unsupported content type message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyRejectsUnsupportedContentTypeBeforeBodyRead(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doWebhookRequestWithRawBody(
		t,
		e,
		&errorReadCloser{err: errors.New("unexpected body read")},
		"sha256="+strings.Repeat("a", sha256.Size*2),
		"text/plain",
	)

	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for unsupported content type before body read, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "unsupported content type; expected application/json" {
		t.Fatalf("expected unsupported content type message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyValidSignatureCreatesEvent(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	secret := "very-secret"
	configID := createWebhookConfig(t, database, secret)

	body := `{"title":"Children of Dune","author":"Frank Herbert","format":"epub","filePath":"incoming/children-of-dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, signWebhookBody(body, secret))

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid signature, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data struct {
			ID       int64  `json:"id"`
			Source   string `json:"source"`
			Status   string `json:"status"`
			FileName string `json:"fileName"`
			Format   string `json:"format"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.ID == 0 {
		t.Fatal("expected created sync event id")
	}
	if resp.Data.Source != "webhook" {
		t.Fatalf("expected source webhook, got %q", resp.Data.Source)
	}
	if resp.Data.Format != "epub" {
		t.Fatalf("expected format epub, got %q", resp.Data.Format)
	}
	if resp.Data.FileName != "children-of-dune.epub" {
		t.Fatalf("expected fileName children-of-dune.epub, got %q", resp.Data.FileName)
	}
}

func TestWebhookEbookReadyValidBareHexSignatureCreatesEvent(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	secret := "very-secret"
	configID := createWebhookConfig(t, database, secret)

	body := `{"title":"God Emperor of Dune","author":"Frank Herbert","format":"epub","filePath":"incoming/god-emperor-of-dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	prefixedSignature := signWebhookBody(body, secret)
	bareHexSignature := strings.TrimPrefix(prefixedSignature, "sha256=")
	rec := doWebhookRequest(t, e, body, bareHexSignature)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid bare-hex signature, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.ID == 0 {
		t.Fatal("expected created sync event id")
	}
}

func TestWebhookEbookReadyRejectsConfigIDMismatchAfterSignatureVerification(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	firstConfigID := createWebhookConfig(t, database, "very-secret")
	secondConfigID := createWebhookConfig(t, database, "other-secret")

	body := `{"configId":` + strconv.FormatInt(firstConfigID, 10) + `,"title":"Dune","author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` + strconv.FormatInt(secondConfigID, 10) + `}`
	rec := doWebhookRequest(t, e, body, signWebhookBody(body, "very-secret"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for configId mismatch, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if !strings.Contains(errResp.Error.Message, "configId: must match signed configId") {
		t.Fatalf("expected configId mismatch validation error, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyRejectsNonWebhookConfig(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	configID := createSyncConfig(t, database, "folder_watch", "very-secret", true)

	body := `{"title":"Dune","author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, signWebhookBody(body, "very-secret"))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-webhook config, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "forbidden" {
		t.Fatalf("expected generic forbidden message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyRejectsInactiveConfig(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	configID := createSyncConfig(t, database, "webhook", "very-secret", false)

	body := `{"title":"Dune","author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, signWebhookBody(body, "very-secret"))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for inactive config, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "forbidden" {
		t.Fatalf("expected generic forbidden message, got %q", errResp.Error.Message)
	}
}

func TestWebhookEbookReadyRejectsConfigWithoutSecret(t *testing.T) {
	t.Parallel()

	e, database := setupTestServer(t)
	configID := createSyncConfig(t, database, "webhook", "", true)

	body := `{"title":"Dune","author":"Frank Herbert","format":"epub","filePath":"incoming/dune.epub","configId":` +
		strconv.FormatInt(configID, 10) + `}`
	rec := doWebhookRequest(t, e, body, signWebhookBody(body, "very-secret"))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for missing secret, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Message != "forbidden" {
		t.Fatalf("expected generic forbidden message, got %q", errResp.Error.Message)
	}
}

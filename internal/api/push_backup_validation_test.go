package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
)

func setupTestServerWithConfig(t *testing.T, cfg *config.Config) (*echo.Echo, *db.DB) {
	t.Helper()

	database, err := db.NewDB(cfg.DBPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	api.RegisterRoutes(e, database, cfg, nil, nil, nil)
	return e, database
}

func doRequestWithRemoteAndHeaders(t *testing.T, e *echo.Echo, method, path, body, remoteAddr string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	if method == http.MethodPost || method == http.MethodPut {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestPushSubscribeValidationUsesStructuredError(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doRequest(t, e, http.MethodPost, "/api/push/subscribe", `{"endpoint":"https://example.com/push","keyP256dh":"abc"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Code != http.StatusBadRequest {
		t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
	}
	if !strings.Contains(errResp.Error.Message, "body:") {
		t.Fatalf("error.message = %q, want field-scoped validation error", errResp.Error.Message)
	}
}

func TestPushSubscribeRejectsHTTPSWithoutHost(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	tests := []struct {
		name     string
		endpoint string
	}{
		{name: "scheme only", endpoint: "https://"},
		{name: "query only", endpoint: "https://?foo=bar"},
		{name: "fragment only", endpoint: "https://#frag"},
		{name: "port without host", endpoint: "https://:443"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			payload := fmt.Sprintf(`{"endpoint":%q,"keyP256dh":"abc","keyAuth":"def"}`, tc.endpoint)
			rec := doRequest(t, e, http.MethodPost, "/api/push/subscribe", payload)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}

			var errResp struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &errResp)
			if errResp.Error.Code != http.StatusBadRequest {
				t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
			}
			if !strings.Contains(errResp.Error.Message, "endpoint:") {
				t.Fatalf("error.message = %q, want endpoint validation error", errResp.Error.Message)
			}
		})
	}
}

func TestPushListSubscriptionsCreatedAtIsString(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	rec := doRequest(t, e, http.MethodPost, "/api/push/subscribe", `{"endpoint":"https://example.com/push/1","keyP256dh":"abc","keyAuth":"def"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("subscribe expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doRequest(t, e, http.MethodGet, "/api/push/subscriptions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var listResp struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) == 0 {
		t.Fatal("list returned no subscriptions")
	}
	if listResp.Meta.Total != len(listResp.Data) {
		t.Fatalf("meta.total = %d, want %d", listResp.Meta.Total, len(listResp.Data))
	}
	if listResp.Meta.Offset != 0 {
		t.Fatalf("meta.offset = %d, want 0", listResp.Meta.Offset)
	}

	createdAt, ok := listResp.Data[0]["createdAt"].(string)
	if !ok || createdAt == "" {
		t.Fatalf("createdAt = %#v, want non-empty RFC3339 string", listResp.Data[0]["createdAt"])
	}
}

func TestPushEndpointsUseItemResponseEnvelope(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	// VAPID key endpoint
	rec := doRequest(t, e, http.MethodGet, "/api/push/vapid-key", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("vapid key expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var vapidResp struct {
		Data struct {
			PublicKey string `json:"publicKey"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &vapidResp)
	if vapidResp.Data.PublicKey == "" {
		t.Fatal("vapid key response data.publicKey is empty")
	}

	// Test push endpoint (loopback caller, no token)
	rec = doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/push/test", "", "127.0.0.1:7777", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("test push expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var testPushResp struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &testPushResp)
	if testPushResp.Data.Status != "sent" {
		t.Fatalf("test push data.status = %q, want %q", testPushResp.Data.Status, "sent")
	}

	// Subscribe endpoint
	rec = doRequest(t, e, http.MethodPost, "/api/push/subscribe", `{"endpoint":"https://example.com/push/2","keyP256dh":"abc","keyAuth":"def"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("subscribe expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var subscribeResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &subscribeResp)
	if subscribeResp.Data.ID <= 0 {
		t.Fatalf("subscribe data.id = %d, want positive", subscribeResp.Data.ID)
	}
}

func TestUnreadCountUsesItemResponseEnvelope(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doRequest(t, e, http.MethodGet, "/api/notifications/unread-count", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unread count expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var unreadResp struct {
		Data struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &unreadResp)
	if unreadResp.Data.Count < 0 {
		t.Fatalf("data.count = %d, want >= 0", unreadResp.Data.Count)
	}
}

func TestRecommendationEngineListEndpointsUseListResponse(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	createBookRec := doRequest(t, e, http.MethodPost, "/api/books", `{"title":"Engine Fixture Book"}`)
	if createBookRec.Code != http.StatusCreated {
		t.Fatalf("create book expected 201, got %d: %s", createBookRec.Code, createBookRec.Body.String())
	}
	var createBookResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	parseJSON(t, createBookRec.Body, &createBookResp)
	if createBookResp.Data.ID <= 0 {
		t.Fatalf("created book id = %d, want positive", createBookResp.Data.ID)
	}
	bookDiscoverPath := fmt.Sprintf("/api/books/%d/discover?source=awards&limit=2&offset=1", createBookResp.Data.ID)
	bookCachedPath := fmt.Sprintf("/api/books/%d/discover/cached", createBookResp.Data.ID)
	bookCachedPagedPath := fmt.Sprintf("/api/books/%d/discover/cached?limit=1&offset=1", createBookResp.Data.ID)

	rec := doRequest(t, e, http.MethodGet, "/api/discover/awards?limit=3&offset=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("discover awards expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var awardsResp struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &awardsResp)
	if awardsResp.Meta.Limit != 3 {
		t.Fatalf("awards meta.limit = %d, want 3", awardsResp.Meta.Limit)
	}
	if awardsResp.Meta.Offset != 1 {
		t.Fatalf("awards meta.offset = %d, want 1", awardsResp.Meta.Offset)
	}
	if awardsResp.Meta.Total < len(awardsResp.Data) {
		t.Fatalf("awards meta.total = %d, want >= data length %d", awardsResp.Meta.Total, len(awardsResp.Data))
	}

	rec = doRequest(t, e, http.MethodGet, bookDiscoverPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("discover by book expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var discoverResp struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &discoverResp)
	if discoverResp.Meta.Limit != 2 {
		t.Fatalf("discover meta.limit = %d, want 2", discoverResp.Meta.Limit)
	}
	if discoverResp.Meta.Offset != 1 {
		t.Fatalf("discover meta.offset = %d, want 1", discoverResp.Meta.Offset)
	}
	if discoverResp.Meta.Total < len(discoverResp.Data) {
		t.Fatalf("discover meta.total = %d, want >= data length %d", discoverResp.Meta.Total, len(discoverResp.Data))
	}

	rec = doRequest(t, e, http.MethodGet, "/api/discover/awards/lists", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("awards lists expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var listsResp struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &listsResp)
	if listsResp.Meta.Total != len(listsResp.Data) {
		t.Fatalf("awards lists meta.total = %d, want %d", listsResp.Meta.Total, len(listsResp.Data))
	}
	if listsResp.Meta.Offset != 0 {
		t.Fatalf("awards lists meta.offset = %d, want 0", listsResp.Meta.Offset)
	}

	rec = doRequest(t, e, http.MethodGet, bookCachedPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("discover cached expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var cachedResp struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &cachedResp)
	if cachedResp.Meta.Total != len(cachedResp.Data) {
		t.Fatalf("cached meta.total = %d, want %d", cachedResp.Meta.Total, len(cachedResp.Data))
	}

	rec = doRequest(t, e, http.MethodGet, bookCachedPagedPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("discover cached paged expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var cachedPagedResp struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &cachedPagedResp)
	if cachedPagedResp.Meta.Limit != 1 {
		t.Fatalf("cached paged meta.limit = %d, want 1", cachedPagedResp.Meta.Limit)
	}
	if cachedPagedResp.Meta.Offset != 1 {
		t.Fatalf("cached paged meta.offset = %d, want 1", cachedPagedResp.Meta.Offset)
	}
	if cachedPagedResp.Meta.Total < len(cachedPagedResp.Data) {
		t.Fatalf("cached paged meta.total = %d, want >= data length %d", cachedPagedResp.Meta.Total, len(cachedPagedResp.Data))
	}
	if cachedPagedResp.Meta.Total > 1 && len(cachedPagedResp.Data) != 1 {
		t.Fatalf("cached paged data length = %d, want 1 when total > 1", len(cachedPagedResp.Data))
	}
}

func TestRecommendationEngineRejectsOffsetBeyondWindow(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)

	tests := []struct {
		name       string
		path       string
		wantSubstr string
	}{
		{
			name:       "discover awards offset beyond window",
			path:       "/api/discover/awards?limit=100&offset=901",
			wantSubstr: "offset: must be <= 900",
		},
		{
			name:       "book recommendations offset beyond window",
			path:       "/api/books/1/discover?source=awards&limit=100&offset=901",
			wantSubstr: "offset: must be <= 900",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(t, e, http.MethodGet, tc.path, "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}

			var errResp struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			parseJSON(t, rec.Body, &errResp)
			if errResp.Error.Code != http.StatusBadRequest {
				t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
			}
			if !strings.Contains(errResp.Error.Message, tc.wantSubstr) {
				t.Fatalf("error.message = %q, want substring %q", errResp.Error.Message, tc.wantSubstr)
			}
		})
	}
}

func TestSNSListDevicesUsesListResponseMeta(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{DBPath: dbPath, DataDir: t.TempDir(), SNSEnabled: true})

	rec := doRequest(t, e, http.MethodGet, "/api/push/devices", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list devices expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var listResp struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &listResp)
	if listResp.Meta.Total != len(listResp.Data) {
		t.Fatalf("meta.total = %d, want %d", listResp.Meta.Total, len(listResp.Data))
	}
	if listResp.Meta.Offset != 0 {
		t.Fatalf("meta.offset = %d, want 0", listResp.Meta.Offset)
	}
}

func TestBackupDownloadRejectsTraversalPathInRecord(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, database := setupTestServerWithConfig(t, &config.Config{DBPath: dbPath, DataDir: t.TempDir()})

	now := time.Now().UTC().UnixMilli()
	result, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO backup_history (filename, size_bytes, type, status, started_at, completed_at, error_message, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"../../etc/passwd", 123, "manual", "completed", now, now, nil, nil,
	)
	if err != nil {
		t.Fatalf("insert backup_history: %v", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}

	rec := doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/backups/%d/download", id), "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Code != http.StatusInternalServerError {
		t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusInternalServerError)
	}
}

func TestSNSDeleteDeviceUsesParseIDValidation(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{DBPath: dbPath, DataDir: t.TempDir(), SNSEnabled: true})

	rec := doRequest(t, e, http.MethodDelete, "/api/push/devices/-1", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if errResp.Error.Code != http.StatusBadRequest {
		t.Fatalf("error.code = %d, want %d", errResp.Error.Code, http.StatusBadRequest)
	}
	if !strings.Contains(errResp.Error.Message, "id: must be a positive integer") {
		t.Fatalf("error.message = %q, want parseID validation message", errResp.Error.Message)
	}
}

func TestPushTestEndpointDisabledByDefault(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServer(t)
	rec := doRequest(t, e, http.MethodPost, "/api/push/test", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when unsafe admin endpoints are disabled, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPushTestEndpointRejectsPublicNetworkWithoutToken(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
		AdminToken:           "",
	})

	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/push/test", "", "198.51.100.8:4567", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for public caller without admin token, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPushTestEndpointAllowsLoopbackWithoutToken(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/push/test", "", "127.0.0.1:4567", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for loopback caller without admin token, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPushTestEndpointRejectsPrivateNetworkWithoutToken(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
	})

	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/push/test", "", "10.0.0.8:4567", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for private caller without admin token, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPushTestEndpointTokenlessIgnoresForwardedFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		cfg            *config.Config
		remoteAddr     string
		xForwardedFor  string
		wantStatusCode int
	}{
		{
			name: "trust disabled ignores forwarded header and allows loopback remote",
			cfg: &config.Config{
				DBPath:               filepath.Join(t.TempDir(), "test-trust-disabled.db"),
				DataDir:              t.TempDir(),
				UnsafeAdminEndpoints: true,
			},
			remoteAddr:     "127.0.0.1:4567",
			xForwardedFor:  "127.0.0.1",
			wantStatusCode: http.StatusOK,
		},
		{
			name: "trust disabled still rejects non-loopback remote",
			cfg: &config.Config{
				DBPath:               filepath.Join(t.TempDir(), "test-trust-disabled-public.db"),
				DataDir:              t.TempDir(),
				UnsafeAdminEndpoints: true,
			},
			remoteAddr:     "198.51.100.44:4567",
			xForwardedFor:  "127.0.0.1",
			wantStatusCode: http.StatusForbidden,
		},
		{
			name: "trusted proxy settings do not affect loopback remote allowance",
			cfg: &config.Config{
				DBPath:               filepath.Join(t.TempDir(), "test-trusted-proxy-loopback.db"),
				DataDir:              t.TempDir(),
				UnsafeAdminEndpoints: true,
				TrustProxyHeaders:    true,
				TrustedProxyCIDRs:    []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
			},
			remoteAddr:     "127.0.0.1:4567",
			xForwardedFor:  "198.51.100.44",
			wantStatusCode: http.StatusOK,
		},
		{
			name: "trusted proxy settings do not allow public remote with forwarded loopback",
			cfg: &config.Config{
				DBPath:               filepath.Join(t.TempDir(), "test-trusted-proxy-public.db"),
				DataDir:              t.TempDir(),
				UnsafeAdminEndpoints: true,
				TrustProxyHeaders:    true,
				TrustedProxyCIDRs:    []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")},
			},
			remoteAddr:     "198.51.100.44:4567",
			xForwardedFor:  "127.0.0.1",
			wantStatusCode: http.StatusForbidden,
		},
		{
			name: "untrusted proxy source ignores forwarded header and allows loopback remote",
			cfg: &config.Config{
				DBPath:               filepath.Join(t.TempDir(), "test-untrusted-proxy-loopback.db"),
				DataDir:              t.TempDir(),
				UnsafeAdminEndpoints: true,
				TrustProxyHeaders:    true,
				TrustedProxyCIDRs:    []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
			},
			remoteAddr:     "127.0.0.1:4567",
			xForwardedFor:  "198.51.100.44",
			wantStatusCode: http.StatusOK,
		},
		{
			name: "untrusted proxy source still rejects non-loopback remote",
			cfg: &config.Config{
				DBPath:               filepath.Join(t.TempDir(), "test-untrusted-proxy-public.db"),
				DataDir:              t.TempDir(),
				UnsafeAdminEndpoints: true,
				TrustProxyHeaders:    true,
				TrustedProxyCIDRs:    []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
			},
			remoteAddr:     "198.51.100.44:4567",
			xForwardedFor:  "127.0.0.1",
			wantStatusCode: http.StatusForbidden,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e, _ := setupTestServerWithConfig(t, tc.cfg)
			headers := map[string]string{"X-Forwarded-For": tc.xForwardedFor}
			rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/push/test", "", tc.remoteAddr, headers)
			if rec.Code != tc.wantStatusCode {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantStatusCode, rec.Body.String())
			}
		})
	}
}

func TestPushTestEndpointRequiresConfiguredAdminToken(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	e, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               dbPath,
		DataDir:              t.TempDir(),
		UnsafeAdminEndpoints: true,
		AdminToken:           "expected-token",
	})

	rec := doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/push/test", "", "127.0.0.1:4567", map[string]string{"X-Admin-Token": "wrong-token"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid admin token, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithRemoteAndHeaders(
		t,
		e,
		http.MethodPost,
		"/api/push/test",
		"",
		"127.0.0.1:4567",
		map[string]string{"X-Admin-Token": strings.Repeat("x", (1<<20)+1)},
	)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for oversized admin token, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doRequestWithRemoteAndHeaders(t, e, http.MethodPost, "/api/push/test", "", "198.51.100.8:4567", map[string]string{"X-Admin-Token": "expected-token"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid admin token, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestSNSTestEndpointRequiresUnsafeAdminEndpointsEnabled(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")

	eDisabled, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:     dbPath,
		DataDir:    t.TempDir(),
		SNSEnabled: true,
	})
	rec := doRequest(t, eDisabled, http.MethodPost, "/api/push/devices/test", "")
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf(
			"expected 404 or 405 for sns test endpoint when unsafe admin endpoints are disabled, got %d: %s",
			rec.Code,
			rec.Body.String(),
		)
	}

	eEnabled, _ := setupTestServerWithConfig(t, &config.Config{
		DBPath:               filepath.Join(t.TempDir(), "test-enabled.db"),
		DataDir:              t.TempDir(),
		SNSEnabled:           true,
		UnsafeAdminEndpoints: true,
	})
	rec = doRequestWithRemoteAndHeaders(t, eEnabled, http.MethodPost, "/api/push/devices/test", "", "198.51.100.8:4567", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for sns test endpoint from public caller without token, got %d: %s", rec.Code, rec.Body.String())
	}
}

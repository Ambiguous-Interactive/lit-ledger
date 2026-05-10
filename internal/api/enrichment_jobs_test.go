package api_test

import (
	"context"
	"database/sql"
	"encoding/json"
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
	"github.com/wallstop/lit-ledger/internal/metadata"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// seedEnrichmentBook inserts one minimal book row directly via SQL so the
// enrichment endpoints have at least one valid id to operate on. Returns
// the new id.
func seedEnrichmentBook(t *testing.T, database *db.DB, title string) int64 {
	t.Helper()
	now := time.Now().UnixMilli()
	res, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO books (title, source, created_at, updated_at) VALUES (?, 'manual', ?, ?)`,
		title, now, now)
	if err != nil {
		t.Fatalf("seed book: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("seed book id: %v", err)
	}
	return id
}

// doRequestRemote is a tiny variation on doRequest that lets each test
// supply its own RemoteAddr — required for the rate-limit test, where two
// in-test calls would otherwise share the limiter bucket.
func doRequestRemote(t *testing.T, e *echo.Echo, method, path, body, remoteAddr string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, reader)
	if method == http.MethodPost || method == http.MethodPut {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestEnrichmentJobsPreviewReturnsCount(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "Title One")
	_ = id

	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs/preview",
		`{"filter":{}}`, "10.0.0.1:1234")
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.Count != 1 {
		t.Fatalf("count = %d, want 1", resp.Data.Count)
	}
}

func TestEnrichmentJobsEnqueueReturnsAccepted(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "Enqueue Title")

	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]}}`, id)
	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "10.0.0.2:1234")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("enqueue: expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			JobID int64 `json:"jobId"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.JobID <= 0 {
		t.Fatalf("jobId = %d, want > 0", resp.Data.JobID)
	}
}

func TestEnrichmentJobsEnqueue409WhenActive(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "Active")
	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]}}`, id)

	// Seed an active job DIRECTLY via SQL (status='queued') so the worker
	// has nothing to actually process; this leaves the DB in a steady
	// state where the active-job guard is the only rejection path the
	// HTTP enqueue can trip. We can't rely on a real first-enqueue
	// because the worker would race to completion before the second
	// enqueue lands.
	now := time.Now().UnixMilli()
	res, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO enrichment_jobs (status, filter_json, total_books, created_at)
		 VALUES ('queued', '{}', 1, ?)`, now)
	if err != nil {
		t.Fatalf("seed active job: %v", err)
	}
	existingID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}

	// HTTP enqueue must see 409 with the existing job's id in the body.
	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "10.1.0.1:1234")
	if rec.Code != http.StatusConflict {
		t.Fatalf("enqueue: expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			JobID int64 `json:"jobId"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.JobID != existingID {
		t.Fatalf("expected existing jobId %d in 409 body, got %d", existingID, resp.Data.JobID)
	}
}

// TestEnrichmentJobsPreviewIsNotRateLimited locks in the H1 fix: the
// /preview endpoint is read-only and is fired by the filter dialog's
// live count. Sharing the Enqueue cooldown caused the operator's submit
// click to 429 when the filter changed within the cooldown window —
// preview MUST stay unlimited so the dialog never collides with itself.
func TestEnrichmentJobsPreviewIsNotRateLimited(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "PreviewRate")
	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]}}`, id)

	// Hammer preview from the same IP; every hit MUST succeed.
	for i := 0; i < 5; i++ {
		rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs/preview", body, "192.0.2.1:5000")
		if rec.Code != http.StatusOK {
			t.Fatalf("preview hit %d: expected 200, got %d: %s", i, rec.Code, rec.Body.String())
		}
	}
}

// setupTestServerForProxyTest builds an api server with TrustProxyHeaders
// enabled and 127.0.0.0/8 trusted as a proxy source. The httptest stack
// always reports loopback for RemoteAddr, so trusting 127.0.0.0/8 lets
// the X-Forwarded-For header be honored end-to-end in these tests.
func setupTestServerForProxyTest(t *testing.T) (*echo.Echo, *db.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "proxy.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	cfg := &config.Config{
		DBPath:            dbPath,
		DataDir:           t.TempDir(),
		TrustProxyHeaders: true,
		TrustedProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
	}
	api.RegisterRoutes(e, database, cfg, nil, nil, nil)
	return e, database
}

// TestEnrichmentJobsRateLimitHonorsForwardedHeaders pins M2: when the
// proxy chain is trusted, two requests with DIFFERENT X-Forwarded-For
// chains MUST bucket separately so two operators behind the same
// reverse proxy don't share a cooldown.
func TestEnrichmentJobsRateLimitHonorsForwardedHeaders(t *testing.T) {
	t.Parallel()
	e, database := setupTestServerForProxyTest(t)
	id := seedEnrichmentBook(t, database, "ProxyRate")
	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]}}`, id)

	doProxied := func(xff string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/enrichment/jobs", strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		req.Header.Set("X-Forwarded-For", xff)
		req.RemoteAddr = "127.0.0.1:1234"
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}

	// Two different upstream clients via the same proxy: both must succeed.
	rec := doProxied("203.0.113.1")
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusConflict {
		t.Fatalf("first XFF: expected 202/409, got %d: %s", rec.Code, rec.Body.String())
	}
	rec2 := doProxied("203.0.113.2")
	if rec2.Code != http.StatusAccepted && rec2.Code != http.StatusConflict {
		t.Fatalf("second XFF (different IP): expected 202/409, got %d: %s", rec2.Code, rec2.Body.String())
	}

	// Same XFF twice: second must 429.
	rec3 := doProxied("203.0.113.3")
	if rec3.Code != http.StatusAccepted && rec3.Code != http.StatusConflict {
		t.Fatalf("third XFF: expected 202/409, got %d: %s", rec3.Code, rec3.Body.String())
	}
	rec4 := doProxied("203.0.113.3")
	if rec4.Code != http.StatusTooManyRequests {
		t.Fatalf("fourth XFF (same as third): expected 429, got %d: %s", rec4.Code, rec4.Body.String())
	}
}

// TestEnrichmentJobsEnqueueRateLimit verifies the per-IP cooldown still
// gates Enqueue (the mutating endpoint). Two enqueues from the same IP
// within the window: the second 429s.
func TestEnrichmentJobsEnqueueRateLimit(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "EnqueueRate")
	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]}}`, id)

	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "192.0.2.10:5000")
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusConflict {
		t.Fatalf("first enqueue: expected 202/409, got %d: %s", rec.Code, rec.Body.String())
	}
	rec2 := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "192.0.2.10:5001")
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second enqueue: expected 429, got %d: %s", rec2.Code, rec2.Body.String())
	}
}

func TestEnrichmentJobsActiveReturnsNullWhenIdle(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)
	rec := doRequestRemote(t, e, http.MethodGet, "/api/enrichment/jobs/active", "", "10.0.0.1:1234")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var raw map[string]json.RawMessage
	parseJSON(t, rec.Body, &raw)
	if string(raw["data"]) != "null" {
		t.Fatalf("expected data=null, got %s", string(raw["data"]))
	}
}

func TestEnrichmentJobsListReturnsListResponse(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	now := time.Now().UnixMilli()
	if _, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO enrichment_jobs (status, filter_json, total_books, created_at, finished_at)
		 VALUES ('completed', '{}', 5, ?, ?)`, now, now+1); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rec := doRequestRemote(t, e, http.MethodGet, "/api/enrichment/jobs?limit=10&offset=0", "", "10.0.0.1:1234")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp struct {
		Data []models.EnrichmentJob `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Meta.Total != 1 || len(resp.Data) != 1 {
		t.Fatalf("expected 1 row, got total=%d len=%d", resp.Meta.Total, len(resp.Data))
	}
}

func TestEnrichmentJobsCancelTransitions(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	now := time.Now().UnixMilli()
	res, err := database.Writer().ExecContext(context.Background(),
		`INSERT INTO enrichment_jobs (status, filter_json, total_books, created_at)
		 VALUES ('queued', '{}', 1, ?)`, now)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	id, _ := res.LastInsertId()
	rec := doRequestRemote(t, e, http.MethodPost, fmt.Sprintf("/api/enrichment/jobs/%d/cancel", id), "", "10.0.0.1:1234")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("cancel: expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	var status string
	if err := database.Reader().QueryRowContext(context.Background(),
		`SELECT status FROM enrichment_jobs WHERE id=?`, id).Scan(&status); err != nil {
		t.Fatalf("readback: %v", err)
	}
	if status != "cancelled" {
		t.Fatalf("status = %q, want cancelled", status)
	}
}

func TestEnrichmentJobsValidationRejectsBadMissing(t *testing.T) {
	t.Parallel()
	e, _ := setupTestServer(t)
	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs/preview",
		`{"filter":{"missing":["nope"]}}`, "10.0.0.1:1234")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestCreateEnrichmentJob_AcceptsConfidenceFloor pins the new
// per-job override path: a POST /api/enrichment/jobs body that carries
// a confidenceFloor MUST persist the value on the new column AND echo
// it on the 202 response so the UI can render the resolved policy
// without a follow-up GetJob.
func TestCreateEnrichmentJob_AcceptsConfidenceFloor(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "FloorOverride")

	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]},"confidenceFloor":0.95}`, id)
	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "10.0.7.1:1234")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			JobID           int64    `json:"jobId"`
			ConfidenceFloor *float64 `json:"confidenceFloor"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.ConfidenceFloor == nil || *resp.Data.ConfidenceFloor != 0.95 {
		t.Fatalf("response confidenceFloor = %v, want 0.95 echoed", resp.Data.ConfidenceFloor)
	}

	var stored sql.NullFloat64
	if err := database.Reader().QueryRowContext(context.Background(),
		`SELECT confidence_floor FROM enrichment_jobs WHERE id=?`, resp.Data.JobID).Scan(&stored); err != nil {
		t.Fatalf("readback: %v", err)
	}
	if !stored.Valid || stored.Float64 != 0.95 {
		t.Fatalf("stored confidence_floor = %+v, want 0.95", stored)
	}
}

// decodeAPIError parses the standard error envelope returned by the
// API handler. Tests use this to assert on the wire-visible Message
// (which the validator builds from a `EnqueuePolicyValidation*`
// constant + the failing field name) so a copy-edit surfaces in CI.
func decodeAPIError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &env)
	return env.Error.Message
}

// TestCreateEnrichmentJob_RejectsInvalidFloor locks the API range
// guard: confidenceFloor outside [0.0, 1.0] MUST be rejected with a
// 400 before any DB write. Asserts the literal Message so a copy-edit
// of the validator's reason string lands as a CI failure.
func TestCreateEnrichmentJob_RejectsInvalidFloor(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "FloorReject")
	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]},"confidenceFloor":1.5}`, id)
	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "10.0.7.2:1234")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	want := "confidenceFloor: " + api.EnqueuePolicyValidationFloorRange
	if got := decodeAPIError(t, rec); got != want {
		t.Fatalf("error message = %q, want %q", got, want)
	}
}

// TestCreateEnrichmentJob_RejectsInvalidStrategy locks the API enum
// guard: a mergeStrategy outside the allowed set MUST 400 before any
// DB write. Asserts the literal Message; the constant in api/
// supplies the exact string so drift is caught at compile time.
func TestCreateEnrichmentJob_RejectsInvalidStrategy(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "StrategyReject")
	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]},"mergeStrategy":"banana"}`, id)
	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "10.0.7.3:1234")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	want := "mergeStrategy: " + api.EnqueuePolicyValidationStrategyEnum
	if got := decodeAPIError(t, rec); got != want {
		t.Fatalf("error message = %q, want %q", got, want)
	}
}

// TestCreateEnrichmentJob_RejectsZeroFloorWithConfidentOverwrite
// pins the cross-field guard: confidenceFloor=0 paired with
// confident-overwrite would silently degrade to a no-op (the
// per-field overwrite gate short-circuits when policy.Floor <= 0), so
// the validator must reject the combination upfront with the literal
// Message that explains the constraint.
func TestCreateEnrichmentJob_RejectsZeroFloorWithConfidentOverwrite(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "ZeroFloorOverwrite")
	body := fmt.Sprintf(
		`{"filter":{"bookIds":[%d]},"confidenceFloor":0.0,"mergeStrategy":"confident-overwrite"}`, id)
	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "10.0.7.4:1234")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	want := "confidenceFloor: " + api.EnqueuePolicyValidationConfidentOverwriteRequiresFloor
	if got := decodeAPIError(t, rec); got != want {
		t.Fatalf("error message = %q, want %q", got, want)
	}
}

// TestCreateEnrichmentJob_EchoesResolvedDefaults pins the M1 fix: a
// caller that omits both confidenceFloor and mergeStrategy MUST still
// see the RESOLVED policy on the 202 response (process-wide settings
// or, when absent, the package defaults from
// metadata.DefaultBulkConfidenceFloor + MergeStrategyBlankWins). The
// frontend relies on this echo to render "this job will run with
// floor=X, strategy=Y" without a follow-up GetJob.
func TestCreateEnrichmentJob_EchoesResolvedDefaults(t *testing.T) {
	t.Parallel()
	e, database := setupTestServer(t)
	id := seedEnrichmentBook(t, database, "DefaultEcho")

	body := fmt.Sprintf(`{"filter":{"bookIds":[%d]}}`, id)
	rec := doRequestRemote(t, e, http.MethodPost, "/api/enrichment/jobs", body, "10.0.7.5:1234")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data struct {
			JobID           int64    `json:"jobId"`
			ConfidenceFloor *float64 `json:"confidenceFloor"`
			MergeStrategy   *string  `json:"mergeStrategy"`
		} `json:"data"`
	}
	parseJSON(t, rec.Body, &resp)
	if resp.Data.ConfidenceFloor == nil {
		t.Fatalf("confidenceFloor = nil, want resolved default echoed")
	}
	if *resp.Data.ConfidenceFloor != metadata.DefaultBulkConfidenceFloor {
		t.Fatalf("confidenceFloor = %v, want %v (DefaultBulkConfidenceFloor)",
			*resp.Data.ConfidenceFloor, metadata.DefaultBulkConfidenceFloor)
	}
	if resp.Data.MergeStrategy == nil {
		t.Fatalf("mergeStrategy = nil, want resolved default echoed")
	}
	if *resp.Data.MergeStrategy != services.MergeStrategyBlankWins {
		t.Fatalf("mergeStrategy = %q, want %q (MergeStrategyBlankWins)",
			*resp.Data.MergeStrategy, services.MergeStrategyBlankWins)
	}
}

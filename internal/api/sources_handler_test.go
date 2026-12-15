package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources/connector"
	"github.com/labstack/echo/v5"
)

func newSourcesTestRig(t *testing.T) (*echo.Echo, *db.SourceConfigRepository, *connector.Registry, *connector.Fake) {
	e, _, repo, registry, fake := newSourcesTestRigWithDB(t)
	return e, repo, registry, fake
}

func newSourcesTestRigWithDB(t *testing.T) (*echo.Echo, *db.DB, *db.SourceConfigRepository, *connector.Registry, *connector.Fake) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	repo := db.NewSourceConfigRepository(database)
	registry := connector.NewRegistry()
	fake := &connector.Fake{
		SourceIDValue: "librarything",
		CapsValue: []connector.Capability{
			connector.CapOneShotImport,
			connector.CapTestConnection,
			connector.CapMultipleAccounts,
		},
		SchemaValue: json.RawMessage(`{"type":"object","properties":{"username":{"type":"string"}}}`),
	}
	if err := registry.Register(fake); err != nil {
		t.Fatalf("registering fake: %v", err)
	}

	e := echo.New()
	e.HTTPErrorHandler = ErrorHandler
	// The handlers now require an authenticated principal and authorize per
	// library. Inject an instance-admin principal by default so the existing
	// behavioral tests (which predate library-admin scoping) exercise handler
	// logic unchanged; authz-specific tests construct their own echo via
	// newSourcesAuthzRig with a chosen principal.
	e.Use(injectPrincipalMiddleware(instanceAdminTestPrincipal))
	h := NewSourcesHandlerV2(registry, repo)
	e.GET("/api/source-connectors", h.ListConnectors)
	e.GET("/api/source-configs", h.ListConfigs)
	e.POST("/api/source-configs", h.CreateConfig)
	e.GET("/api/source-configs/:id", h.GetConfig)
	e.PUT("/api/source-configs/:id", h.UpdateConfig)
	e.DELETE("/api/source-configs/:id", h.DeleteConfig)
	e.POST("/api/source-configs/:id/test", h.TestConfig)
	e.POST("/api/source-configs/:id/sync", h.SyncConfig)
	e.POST("/api/source-configs/:id/import", h.ImportConfig)
	e.PUT("/api/source-configs/:id/schedule", h.SetSchedule)
	e.DELETE("/api/source-configs/:id/schedule", h.ClearSchedule)

	return e, database, repo, registry, fake
}

func doSourcesRequest(t *testing.T, e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestSourcesHandler_ListConnectors(t *testing.T) {
	t.Parallel()
	e, _, _, _ := newSourcesTestRig(t)
	rec := doSourcesRequest(t, e, http.MethodGet, "/api/source-connectors", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var resp ListResponse[connectorDescriptor]
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if len(resp.Data) != 1 {
		t.Fatalf("expected 1 connector, got %d", len(resp.Data))
	}
	if resp.Data[0].ID != "librarything" {
		t.Errorf("ID = %q", resp.Data[0].ID)
	}
}

func TestSourcesHandler_CreateAndGetConfig(t *testing.T) {
	t.Parallel()
	e, database, _, _, _ := newSourcesTestRigWithDB(t)
	library := &models.Library{Name: "Sources Handler Library"}
	if _, err := db.NewLibraryRepository(database).Create(context.Background(), library); err != nil {
		t.Fatalf("Create(library): %v", err)
	}
	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		fmt.Sprintf(`{"libraryId":%d,"sourceId":"librarything","label":"Primary","settings":{"username":"alice"}}`, library.ID))
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: status = %d: %s", rec.Code, rec.Body.String())
	}
	var created ItemResponse[models.SourceConfig]
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if created.Data.ID == 0 {
		t.Fatal("expected non-zero ID")
	}
	if created.Data.LibraryID != library.ID {
		t.Fatalf("created libraryId = %d, want %d", created.Data.LibraryID, library.ID)
	}

	rec = doSourcesRequest(t, e, http.MethodGet, "/api/source-configs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("List: status = %d", rec.Code)
	}
	var list ListResponse[models.SourceConfig]
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if len(list.Data) != 1 {
		t.Errorf("list len = %d, want 1", len(list.Data))
	}

	rec = doSourcesRequest(t, e, http.MethodGet, "/api/source-configs/1", "")
	if rec.Code != http.StatusOK {
		t.Errorf("Get: status = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestSourcesHandler_CreateRejectsUnknownSource(t *testing.T) {
	t.Parallel()
	e, _, _, _ := newSourcesTestRig(t)
	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"not-a-thing","label":"X"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestSourcesHandler_CreateRejectsInvalidSettings(t *testing.T) {
	t.Parallel()
	e, _, _, _ := newSourcesTestRig(t)
	// settings field must be an object; a bare string is rejected.
	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"X","settings":"not-an-object"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestSourcesHandler_Update(t *testing.T) {
	t.Parallel()
	e, _, _, _ := newSourcesTestRig(t)
	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"Original"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d: %s", rec.Code, rec.Body.String())
	}
	rec = doSourcesRequest(t, e, http.MethodPut, "/api/source-configs/1",
		`{"label":"Renamed","enabled":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("Update: %d: %s", rec.Code, rec.Body.String())
	}
	var resp ItemResponse[models.SourceConfig]
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Data.Label != "Renamed" || resp.Data.Enabled {
		t.Errorf("Update not reflected: %+v", resp.Data)
	}
}

func TestSourcesHandler_Delete(t *testing.T) {
	t.Parallel()
	e, _, _, _ := newSourcesTestRig(t)
	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"Del"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d: %s", rec.Code, rec.Body.String())
	}
	rec = doSourcesRequest(t, e, http.MethodDelete, "/api/source-configs/1", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("Delete: %d: %s", rec.Code, rec.Body.String())
	}
	rec = doSourcesRequest(t, e, http.MethodGet, "/api/source-configs/1", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("Get after delete: %d, want 404", rec.Code)
	}
}

func TestSourcesHandler_TestDispatch(t *testing.T) {
	t.Parallel()
	e, _, _, fake := newSourcesTestRig(t)
	called := false
	fake.TestFunc = func(ctx context.Context, cfg connector.Config) error {
		called = true
		return nil
	}
	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"T"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d", rec.Code)
	}
	rec = doSourcesRequest(t, e, http.MethodPost, "/api/source-configs/1/test", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("Test: %d: %s", rec.Code, rec.Body.String())
	}
	if !called {
		t.Error("fake.TestFunc was not invoked")
	}
	var resp ItemResponse[testResultDTO]
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if !resp.Data.OK {
		t.Errorf("Test response not OK: %+v", resp.Data)
	}
}

func TestSourcesHandler_SyncRejectsMissingCapability(t *testing.T) {
	t.Parallel()
	e, _, _, _ := newSourcesTestRig(t)
	// The fake advertises OneShotImport + TestConnection, NOT ContinuousSync.
	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"NoSync"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d", rec.Code)
	}
	rec = doSourcesRequest(t, e, http.MethodPost, "/api/source-configs/1/sync", "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Sync: %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestSourcesHandler_ImportDispatch(t *testing.T) {
	t.Parallel()
	e, _, _, fake := newSourcesTestRig(t)
	var captured []byte
	fake.ImportOnceFunc = func(ctx context.Context, cfg connector.Config, payload io.Reader) (*connector.SyncReport, error) {
		captured, _ = io.ReadAll(payload)
		return &connector.SyncReport{Added: 5}, nil
	}
	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"Imp"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d", rec.Code)
	}

	// Multipart upload.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "lib.tsv")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write([]byte("Title\tAuthor\nFoo\tBar\n"))
	mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/source-configs/1/import", &buf)
	req.Header.Set(echo.HeaderContentType, mw.FormDataContentType())
	rec2 := httptest.NewRecorder()
	e.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("Import: %d: %s", rec2.Code, rec2.Body.String())
	}
	if !bytes.Contains(captured, []byte("Foo")) {
		t.Errorf("captured payload missing body: %q", captured)
	}
	var resp ItemResponse[syncReportDTO]
	_ = json.Unmarshal(rec2.Body.Bytes(), &resp)
	if resp.Data.Added != 5 {
		t.Errorf("Added = %d, want 5", resp.Data.Added)
	}
}

// fakeReloader counts Reload invocations and records the last context
// passed in so handler tests can assert that mutations poke the live
// scheduler runner.
type fakeReloader struct {
	calls int
	err   error
}

func (f *fakeReloader) Reload(ctx context.Context) error {
	f.calls++
	return f.err
}

func TestSourcesHandler_ScheduleCRUD(t *testing.T) {
	t.Parallel()
	e, _, _, fake := newSourcesTestRig(t)
	// Give the fake CapContinuousSync so schedule endpoints don't reject.
	fake.CapsValue = append(fake.CapsValue, connector.CapContinuousSync)

	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"Sched"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d", rec.Code)
	}
	rec = doSourcesRequest(t, e, http.MethodPut, "/api/source-configs/1/schedule",
		`{"cron":"0 * * * *"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("SetSchedule: %d: %s", rec.Code, rec.Body.String())
	}
	rec = doSourcesRequest(t, e, http.MethodDelete, "/api/source-configs/1/schedule", "")
	if rec.Code != http.StatusNoContent {
		t.Errorf("ClearSchedule: %d", rec.Code)
	}
}

// TestSourcesHandler_SetScheduleRejectsInvalidCron locks in B3: nonsense
// cron expressions are rejected up-front with a ValidationError and 400,
// not a 500 from the scheduler layer.
func TestSourcesHandler_SetScheduleRejectsInvalidCron(t *testing.T) {
	t.Parallel()
	e, _, _, fake := newSourcesTestRig(t)
	fake.CapsValue = append(fake.CapsValue, connector.CapContinuousSync)

	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"BadCron"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d", rec.Code)
	}
	rec = doSourcesRequest(t, e, http.MethodPut, "/api/source-configs/1/schedule",
		`{"cron":"nonsense"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("SetSchedule with bad cron: status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

// TestSourcesHandler_SetScheduleNeverLeaksCronParserError is the black-box
// sibling to TestConfigPutDataDirectoryOverrideNeverLeaksAttemptedPath:
// the cron-parser error text may carry structural parse details (field
// offsets, token fragments from the supplied expression, library
// internals). The SetSchedule handler must sanitize the response to the
// fixed "invalid cron expression" message and route the raw parser text
// to Detail, which handleError logs server-side but never serializes.
func TestSourcesHandler_SetScheduleNeverLeaksCronParserError(t *testing.T) {
	t.Parallel()
	e, _, _, fake := newSourcesTestRig(t)
	fake.CapsValue = append(fake.CapsValue, connector.CapContinuousSync)

	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"LeakProbe"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d", rec.Code)
	}

	// A cron fragment chosen to provoke a detailed parser error: extra
	// tokens trigger gocron/robfig's "expected exactly N fields, got M"
	// diagnostic which embeds the exact field count.
	probe := `zebra-sentinel-cron-token banana-sentinel apple cherry date mango`
	body := `{"cron":"` + probe + `"}`
	rec = doSourcesRequest(t, e, http.MethodPut, "/api/source-configs/1/schedule", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("SetSchedule with bad cron: status = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	respBody := rec.Body.String()
	// Sentinels from the attempted expression must not appear in the
	// response body; only the generic fixed message is allowed out.
	for _, leak := range []string{"zebra-sentinel-cron-token", "banana-sentinel"} {
		if strings.Contains(respBody, leak) {
			t.Fatalf("response body leaks attempted cron substring %q; body=%s", leak, respBody)
		}
	}
	// Parser-internal diagnostic phrases should also stay server-side.
	for _, phrase := range []string{"expected", "fields", "got"} {
		if strings.Contains(respBody, phrase) {
			t.Fatalf("response body leaks cron-parser diagnostic %q; body=%s", phrase, respBody)
		}
	}
	// Positive check: the client still gets a client-safe reason.
	if !strings.Contains(respBody, "invalid cron expression") {
		t.Fatalf("response body missing generic cron-error message: %s", respBody)
	}
}

// TestSourcesHandler_SetScheduleReloadsScheduler locks in B2: a
// successful SetSchedule must poke the scheduler reloader so the new
// job takes effect without a process restart.
func TestSourcesHandler_SetScheduleReloadsScheduler(t *testing.T) {
	t.Parallel()
	// Build a handler by hand so we can inject the fake reloader.
	dbPath := filepath.Join(t.TempDir(), "reload.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	repo := db.NewSourceConfigRepository(database)
	registry := connector.NewRegistry()
	fake := &connector.Fake{
		SourceIDValue: "librarything",
		CapsValue: []connector.Capability{
			connector.CapContinuousSync,
			connector.CapTestConnection,
		},
	}
	if err := registry.Register(fake); err != nil {
		t.Fatalf("registering fake: %v", err)
	}

	e := echo.New()
	e.HTTPErrorHandler = ErrorHandler
	e.Use(injectPrincipalMiddleware(instanceAdminTestPrincipal))
	h := NewSourcesHandlerV2(registry, repo)
	reloader := &fakeReloader{}
	h.SetReloader(reloader)

	e.POST("/api/source-configs", h.CreateConfig)
	e.PUT("/api/source-configs/:id/schedule", h.SetSchedule)
	e.DELETE("/api/source-configs/:id/schedule", h.ClearSchedule)

	rec := doSourcesRequest(t, e, http.MethodPost, "/api/source-configs",
		`{"sourceId":"librarything","label":"R"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Create: %d: %s", rec.Code, rec.Body.String())
	}
	rec = doSourcesRequest(t, e, http.MethodPut, "/api/source-configs/1/schedule",
		`{"cron":"0 * * * *"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("SetSchedule: %d: %s", rec.Code, rec.Body.String())
	}
	if reloader.calls != 1 {
		t.Errorf("reloader.Reload calls after SetSchedule = %d, want 1", reloader.calls)
	}

	rec = doSourcesRequest(t, e, http.MethodDelete, "/api/source-configs/1/schedule", "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ClearSchedule: %d: %s", rec.Code, rec.Body.String())
	}
	if reloader.calls != 2 {
		t.Errorf("reloader.Reload calls after ClearSchedule = %d, want 2", reloader.calls)
	}
}

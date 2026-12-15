package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

// systemStatusFixture wires the SystemStatusHandler against a fresh
// migrated SQLite database and exposes seed methods (seedCalibreLibrary,
// seedEbookSyncConfig) so each test populates the relevant tables
// independently before exercising the handler.
type systemStatusFixture struct {
	echo     *echo.Echo
	database *db.DB
}

func newSystemStatusFixture(t *testing.T) *systemStatusFixture {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "system_status.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	calibreSvc := services.NewCalibreSyncService(
		db.NewCalibreRepository(database),
		db.NewBookRepository(database),
		db.NewAuthorRepository(database),
		db.NewTagRepository(database),
		db.NewBookFormatRepository(database),
		calibre.NewHasher(),
	)
	syncSvc := services.NewSyncService(db.NewSyncRepository(database))
	handler := api.NewSystemStatusHandler(calibreSvc, syncSvc)

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/system/status", handler.GetStatus)

	return &systemStatusFixture{echo: e, database: database}
}

// seedCalibreLibraryRow inserts a calibre library row using the
// repository directly so the system-status handler observes a non-empty
// list. The library path is unique per call so multiple seed invocations
// in the same test do not collide on the libraries.path UNIQUE index.
func (f *systemStatusFixture) seedCalibreLibrary(t *testing.T, name string) {
	t.Helper()
	repo := db.NewCalibreRepository(f.database)
	lib := &models.CalibreLibrary{
		Name:        name,
		LibraryPath: filepath.Join(t.TempDir(), name),
		IsActive:    true,
	}
	if _, err := repo.CreateLibrary(context.Background(), lib); err != nil {
		t.Fatalf("seed calibre library %q: %v", name, err)
	}
}

func (f *systemStatusFixture) seedEbookSyncConfig(t *testing.T, name string) {
	t.Helper()
	svc := services.NewSyncService(db.NewSyncRepository(f.database))
	cfg := &models.EbookSyncConfig{
		Name:     name,
		Method:   "folder_watch",
		IsActive: true,
	}
	if _, err := svc.CreateConfig(context.Background(), cfg); err != nil {
		t.Fatalf("seed ebook sync config %q: %v", name, err)
	}
}

type systemStatusResponse struct {
	Data api.SystemStatusPayload `json:"data"`
}

func TestSystemStatusHandler_GetStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		seed func(t *testing.T, f *systemStatusFixture)
		want api.SystemStatusPayload
	}{
		{
			name: "all subsystems available",
			seed: func(t *testing.T, f *systemStatusFixture) {
				f.seedCalibreLibrary(t, "lib-a")
				f.seedEbookSyncConfig(t, "cfg-a")
			},
			want: api.SystemStatusPayload{
				Healthy:   true,
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: true},
				EbookSync: api.SubsystemStatus{Available: true},
				Deps:      []api.DepStatusSummary{},
			},
		},
		{
			name: "calibre and ebook sync unavailable",
			seed: func(t *testing.T, f *systemStatusFixture) {},
			want: api.SystemStatusPayload{
				// Empty-rows reasons are fresh-install signals (the wizard
				// owns them), NOT degraded-service signals — Healthy stays
				// true and Reasons stays empty for that branch.
				Healthy:   true,
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: false, Reason: "no libraries configured"},
				EbookSync: api.SubsystemStatus{Available: false, Reason: "no sync configs configured"},
				Deps:      []api.DepStatusSummary{},
			},
		},
		{
			name: "mixed: calibre configured, ebook sync not",
			seed: func(t *testing.T, f *systemStatusFixture) {
				f.seedCalibreLibrary(t, "only-calibre")
			},
			want: api.SystemStatusPayload{
				Healthy:   true,
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: true},
				EbookSync: api.SubsystemStatus{Available: false, Reason: "no sync configs configured"},
				Deps:      []api.DepStatusSummary{},
			},
		},
		{
			name: "mixed: ebook sync configured, calibre not",
			seed: func(t *testing.T, f *systemStatusFixture) {
				f.seedEbookSyncConfig(t, "only-ebook")
			},
			want: api.SystemStatusPayload{
				Healthy:   true,
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: false, Reason: "no libraries configured"},
				EbookSync: api.SubsystemStatus{Available: true},
				Deps:      []api.DepStatusSummary{},
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newSystemStatusFixture(t)
			tc.seed(t, f)

			req := httptest.NewRequest(http.MethodGet, "/api/system/status", nil)
			rec := httptest.NewRecorder()
			f.echo.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d. body=%s", rec.Code, http.StatusOK, rec.Body.String())
			}

			var resp systemStatusResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode: %v body=%s", err, rec.Body.String())
			}

			if !reflect.DeepEqual(resp.Data, tc.want) {
				t.Fatalf("payload = %+v, want %+v", resp.Data, tc.want)
			}
		})
	}
}

// stubCalibreLister returns the configured libraries / error verbatim.
// It exists so the system-status handler's "service errored" branch can
// be exercised without spinning up a database that knows how to fail.
type stubCalibreLister struct {
	libs []models.CalibreLibrary
	err  error
}

// ListLibraries implements the unexported calibreLibraryLister surface
// the handler depends on; the structural match is what plugs the stub
// into NewSystemStatusHandler.
func (s stubCalibreLister) ListLibraries(_ context.Context) ([]models.CalibreLibrary, error) {
	return s.libs, s.err
}

// stubEbookSyncLister returns the configured configs / error verbatim.
// See stubCalibreLister for the rationale.
type stubEbookSyncLister struct {
	configs []models.EbookSyncConfig
	err     error
}

// ListConfigs implements the unexported ebookSyncConfigLister surface
// the handler depends on; the structural match is what plugs the stub
// into NewSystemStatusHandler.
func (s stubEbookSyncLister) ListConfigs(_ context.Context) ([]models.EbookSyncConfig, error) {
	return s.configs, s.err
}

// TestSystemStatusHandler_GetStatusServiceErrors covers the per-subsystem
// "service errored" branch the database-backed fixture cannot reach: a
// transient repository failure must report Available=false with the
// distinct "temporarily unavailable" reason so the dashboard does not
// mistake a backend hiccup for a fresh-install state.
func TestSystemStatusHandler_GetStatusServiceErrors(t *testing.T) {
	t.Parallel()

	syntheticErr := errors.New("synthetic backend failure")

	tests := []struct {
		name    string
		calibre stubCalibreLister
		ebook   stubEbookSyncLister
		want    api.SystemStatusPayload
	}{
		{
			name:    "calibre service errors",
			calibre: stubCalibreLister{err: syntheticErr},
			ebook:   stubEbookSyncLister{configs: []models.EbookSyncConfig{{Name: "ok"}}},
			want: api.SystemStatusPayload{
				Healthy:   false,
				Reasons:   []string{"calibre: temporarily unavailable"},
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: false, Reason: "temporarily unavailable"},
				EbookSync: api.SubsystemStatus{Available: true},
				Deps:      []api.DepStatusSummary{},
			},
		},
		{
			name:    "ebook sync service errors",
			calibre: stubCalibreLister{libs: []models.CalibreLibrary{{Name: "ok"}}},
			ebook:   stubEbookSyncLister{err: syntheticErr},
			want: api.SystemStatusPayload{
				Healthy:   false,
				Reasons:   []string{"ebookSync: temporarily unavailable"},
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: true},
				EbookSync: api.SubsystemStatus{Available: false, Reason: "temporarily unavailable"},
				Deps:      []api.DepStatusSummary{},
			},
		},
		{
			name:    "calibre errors and ebook sync empty",
			calibre: stubCalibreLister{err: syntheticErr},
			ebook:   stubEbookSyncLister{},
			want: api.SystemStatusPayload{
				Healthy:   false,
				Reasons:   []string{"calibre: temporarily unavailable"},
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: false, Reason: "temporarily unavailable"},
				EbookSync: api.SubsystemStatus{Available: false, Reason: "no sync configs configured"},
				Deps:      []api.DepStatusSummary{},
			},
		},
		{
			name:    "calibre empty and ebook sync errors",
			calibre: stubCalibreLister{},
			ebook:   stubEbookSyncLister{err: syntheticErr},
			want: api.SystemStatusPayload{
				Healthy:   false,
				Reasons:   []string{"ebookSync: temporarily unavailable"},
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: false, Reason: "no libraries configured"},
				EbookSync: api.SubsystemStatus{Available: false, Reason: "temporarily unavailable"},
				Deps:      []api.DepStatusSummary{},
			},
		},
		{
			name:    "both services error",
			calibre: stubCalibreLister{err: syntheticErr},
			ebook:   stubEbookSyncLister{err: syntheticErr},
			want: api.SystemStatusPayload{
				Healthy:   false,
				Reasons:   []string{"calibre: temporarily unavailable", "ebookSync: temporarily unavailable"},
				Loans:     api.SubsystemStatus{Available: true},
				Contacts:  api.SubsystemStatus{Available: true},
				Calibre:   api.SubsystemStatus{Available: false, Reason: "temporarily unavailable"},
				EbookSync: api.SubsystemStatus{Available: false, Reason: "temporarily unavailable"},
				Deps:      []api.DepStatusSummary{},
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			handler := api.NewSystemStatusHandler(tc.calibre, tc.ebook)
			e := echo.New()
			e.HTTPErrorHandler = api.ErrorHandler
			e.GET("/api/system/status", handler.GetStatus)

			req := httptest.NewRequest(http.MethodGet, "/api/system/status", nil)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d. body=%s", rec.Code, http.StatusOK, rec.Body.String())
			}

			var resp systemStatusResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode: %v body=%s", err, rec.Body.String())
			}

			if !reflect.DeepEqual(resp.Data, tc.want) {
				t.Fatalf("payload = %+v, want %+v", resp.Data, tc.want)
			}
		})
	}
}

// TestSystemStatusHandler_ReasonOmittedWhenAvailable pins the omitempty
// contract on SubsystemStatus.Reason: when Available is true the wire
// payload must not carry an empty "reason": "" — that would force every
// dashboard client to explicitly check for the empty string before
// rendering the reason text.
func TestSystemStatusHandler_ReasonOmittedWhenAvailable(t *testing.T) {
	t.Parallel()

	handler := api.NewSystemStatusHandler(
		stubCalibreLister{libs: []models.CalibreLibrary{{Name: "ok"}}},
		stubEbookSyncLister{configs: []models.EbookSyncConfig{{Name: "ok"}}},
	)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.GET("/api/system/status", handler.GetStatus)

	req := httptest.NewRequest(http.MethodGet, "/api/system/status", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d. body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}

	// Decode `data` as map[string]any so the heterogeneous payload
	// (booleans, slices, nested SubsystemStatus objects) parses cleanly,
	// then narrow each subsystem entry to map[string]any below.
	var raw struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}

	for _, key := range []string{"loans", "contacts", "calibre", "ebookSync"} {
		entry, present := raw.Data[key]
		if !present {
			t.Fatalf("payload missing %q key. body=%s", key, rec.Body.String())
		}
		sub, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("payload key %q is not a JSON object: %T", key, entry)
		}
		if _, present := sub["reason"]; present {
			t.Errorf("subsystem %q wire payload carries reason key when Available=true: %v", key, sub)
		}
	}
}

// TestSystemStatusHandler_NilDependenciesPanic verifies the constructor
// rejects nil dependencies up front so the misconfigured boot path
// fails loudly instead of returning a handler that segfaults on the
// first request. Passing an explicit `nil` interface argument is the
// canonical analogue of dependency_guard_test.go's typed-nil pattern
// for interface-typed parameters: we never have to hand-pick which
// inner field of a real service to nil-out to drive the panic.
func TestSystemStatusHandler_NilDependenciesPanic(t *testing.T) {
	t.Parallel()

	t.Run("nil calibre lister", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic for nil dependency, got none")
			}
		}()
		_ = api.NewSystemStatusHandler(nil, stubEbookSyncLister{})
	})

	t.Run("nil ebook sync lister", func(t *testing.T) {
		t.Parallel()
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic for nil dependency, got none")
			}
		}()
		_ = api.NewSystemStatusHandler(stubCalibreLister{}, nil)
	})
}

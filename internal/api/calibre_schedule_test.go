package api_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// noopRunner satisfies services.Runner without invoking a real backup.
type noopRunner struct{}

func (noopRunner) Run(context.Context, int64) error { return nil }

// setupTestServerWithScheduler mirrors setupTestServer but also constructs
// a SchedulerService and threads it into RegisterRoutes so the per-library
// schedule endpoints are wired. The scheduler starts only when a test asks
// it to run and is always stopped in cleanup.
func setupTestServerWithScheduler(t *testing.T) (*echo.Echo, *db.DB) {
	t.Helper()
	server, database, _, _ := setupSchedulerTestServer(t)
	return server, database
}

func setupSchedulerTestServer(t *testing.T) (*echo.Echo, *db.DB, *services.CalibreSyncService, *services.SchedulerService) {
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

	calibreRepo := db.NewCalibreRepository(database)
	calibreSvc := services.NewCalibreSyncService(calibreRepo, db.NewBookRepository(database),
		db.NewAuthorRepository(database), db.NewTagRepository(database), db.NewBookFormatRepository(database),
		calibre.NewHasher()).WithEditions(db.NewEditionsRepository(database))
	scheduler, err := services.NewSchedulerService(
		calibreRepo,
		services.NewSyncRunner(calibreSvc),
		noopRunner{},
		slog.New(slog.NewTextHandler(&strings.Builder{}, &slog.HandlerOptions{Level: slog.LevelError})),
	)
	if err != nil {
		t.Fatalf("NewSchedulerService: %v", err)
	}
	t.Cleanup(func() { _ = scheduler.Stop() })

	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	installDefaultAuthHeaderMiddlewareForTest(t, e)
	cfg := &config.Config{
		DBPath:  dbPath,
		DataDir: t.TempDir(),
	}
	svcs := api.RegisterRoutes(e, database, cfg, scheduler, calibreSvc, nil, nil)
	t.Cleanup(svcs.StopBackground)
	return e, database, calibreSvc, scheduler
}

type blockingCalibreReader struct {
	services.CalibreReaderForTest
	started chan struct{}
	release chan struct{}
}

func (r blockingCalibreReader) ListBooksForSync(ctx context.Context, includeFormats func(*calibre.CalibreBook) bool, observe func(*calibre.CalibreBook)) ([]calibre.CalibreBook, error) {
	close(r.started)
	select {
	case <-r.release:
		return nil, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (blockingCalibreReader) Close() error { return nil }

func TestCalibreManualSyncConflictsWithScheduledSync(t *testing.T) {
	t.Parallel()

	e, database, calibreSvc, scheduler := setupSchedulerTestServer(t)
	libID := seedScheduleLibrary(t, database, "sched-shared-sync")
	reader := blockingCalibreReader{started: make(chan struct{}), release: make(chan struct{})}
	calibreSvc.SetReaderOpenerForTest(func(string) (services.CalibreReaderForTest, error) { return reader, nil })
	release := sync.OnceFunc(func() { close(reader.release) })
	defer release()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	interval := int64(60)
	schedule := &models.CalibreSchedule{
		LibraryID: libID, Kind: models.ScheduleKindSync, IntervalSeconds: &interval, Enabled: true,
	}
	if err := scheduler.CreateSchedule(ctx, schedule); err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New()
	services.WithBus(bus)(scheduler)
	_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules}, 1)
	defer unsubscribe()

	if err := scheduler.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.RunJobNowForTest(schedule.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-reader.started:
	case <-ctx.Done():
		t.Fatalf("scheduler did not start sync: %v", ctx.Err())
	}
	rec := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/sync", libID), "")
	release()
	if rec.Code != http.StatusConflict {
		t.Fatalf("manual sync during scheduled scan = %d, want conflict: %s", rec.Code, rec.Body.String())
	}
	select {
	case event := <-events:
		if event.Action != eventbus.ActionStatus {
			t.Fatalf("schedule event action = %q, want status", event.Action)
		}
	case <-ctx.Done():
		t.Fatalf("scheduler did not publish status: %v", ctx.Err())
	}
	stored, err := db.NewCalibreRepository(database).GetSchedule(ctx, schedule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastRunAt == nil || stored.LastStatus == nil || *stored.LastStatus != models.ScheduleStatusSuccess {
		t.Errorf("schedule after sync = %+v, want a successful tick", stored)
	}
}

func TestCalibreRegistrationRemovalRetiresScheduleTimers(t *testing.T) {
	t.Parallel()

	e, database, _, scheduler := setupSchedulerTestServer(t)
	libraryID := seedScheduleLibrary(t, database, "sched-removed-registration")
	otherID := seedScheduleLibrary(t, database, "sched-retained-registration")
	ctx := t.Context()
	interval := int64(60)
	for _, target := range []struct {
		libraryID int64
		kind      models.ScheduleKind
	}{
		{libraryID, models.ScheduleKindSync},
		{libraryID, models.ScheduleKindBackup},
		{otherID, models.ScheduleKindSync},
	} {
		if err := scheduler.CreateSchedule(ctx, &models.CalibreSchedule{
			LibraryID: target.libraryID, Kind: target.kind, IntervalSeconds: &interval, Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got := scheduler.JobCount(); got != 3 {
		t.Fatalf("before deletion: job count = %d, want 3", got)
	}
	rec := doRequest(t, e, http.MethodDelete, fmt.Sprintf("/api/calibre/libraries/%d", libraryID), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remove Calibre registration = %d, want 204: %s", rec.Code, rec.Body.String())
	}
	if got := scheduler.JobCount(); got != 1 {
		t.Errorf("after deletion: job count = %d, want just the unrelated timer", got)
	}
}

// seedScheduleLibrary returns a valid Calibre library id for use as the
// library foreign key on subsequent schedule endpoints.
func seedScheduleLibrary(t *testing.T, database *db.DB, name string) int64 {
	t.Helper()
	repo := db.NewCalibreRepository(database)
	lib := &models.CalibreLibrary{
		Name:        name,
		LibraryPath: t.TempDir(),
		IsActive:    true,
	}
	id, err := repo.CreateLibrary(context.Background(), lib)
	if err != nil {
		t.Fatalf("seed library %s: %v", name, err)
	}
	return id
}

func TestCalibreScheduleCreateAndList(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-create")

	body := `{"kind":"sync","intervalSeconds":120,"enabled":true}`
	rec := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data models.CalibreSchedule `json:"data"`
	}
	parseJSON(t, rec.Body, &created)
	if created.Data.ID == 0 {
		t.Fatal("expected non-zero schedule id")
	}
	if created.Data.LibraryID != libID {
		t.Fatalf("libraryId = %d, want %d", created.Data.LibraryID, libID)
	}
	if created.Data.Kind != models.ScheduleKindSync {
		t.Fatalf("kind = %q, want %q", created.Data.Kind, models.ScheduleKindSync)
	}
	if created.Data.IntervalSeconds == nil || *created.Data.IntervalSeconds != 120 {
		t.Fatalf("intervalSeconds = %v, want 120", created.Data.IntervalSeconds)
	}

	// List returns ListResponse[T] with the newly-created schedule.
	rec = doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []models.CalibreSchedule `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 1 {
		t.Fatalf("expected 1 schedule, got %d", len(listResp.Data))
	}
	if listResp.Data[0].ID != created.Data.ID {
		t.Fatalf("list id = %d, want %d", listResp.Data[0].ID, created.Data.ID)
	}
	if listResp.Meta.Total != 1 {
		t.Fatalf("meta.total = %d, want 1", listResp.Meta.Total)
	}
}

func TestCalibreScheduleListEmptyReturnsListResponse(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-empty")

	rec := doRequest(t, e, http.MethodGet, fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []models.CalibreSchedule `json:"data"`
		Meta struct {
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		} `json:"meta"`
	}
	rawBody := rec.Body.String()
	// Check the raw body for the meta envelope BEFORE parseJSON consumes it.
	if !strings.Contains(rawBody, `"meta"`) {
		t.Fatalf("response missing meta envelope: %s", rawBody)
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 0 {
		t.Fatalf("expected 0 schedules, got %d", len(listResp.Data))
	}
	if listResp.Meta.Total != 0 {
		t.Fatalf("meta.total = %d, want 0", listResp.Meta.Total)
	}
}

func TestCalibreScheduleCreateInvalidBody(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-badjson")

	rec := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), `{not json`)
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
		t.Fatalf("error.code = %d, want 400", errResp.Error.Code)
	}
}

func TestCalibreScheduleCreateInvalidKind(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-badkind")

	body := `{"kind":"bogus","intervalSeconds":600,"enabled":true}`
	rec := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if !strings.Contains(errResp.Error.Message, "sync|backup") {
		t.Fatalf("error.message = %q, want sync|backup validation error", errResp.Error.Message)
	}
}

func TestCalibreScheduleCreateIntervalBelowFloor(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-lowinterval")

	body := `{"kind":"sync","intervalSeconds":30,"enabled":true}`
	rec := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if !strings.Contains(errResp.Error.Message, "60s floor") {
		t.Fatalf("error.message = %q, want interval floor validation", errResp.Error.Message)
	}
}

func TestCalibreScheduleCreateRejectsMissingCadence(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-nocadence")

	body := `{"kind":"sync","enabled":true}`
	rec := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if !strings.Contains(errResp.Error.Message, "cron or intervalSeconds") {
		t.Fatalf("error.message = %q, want cron-or-interval validation", errResp.Error.Message)
	}
}

func TestCalibreScheduleUpdateExistingRow(t *testing.T) {
	t.Parallel()

	e, database, _, scheduler := setupSchedulerTestServer(t)
	libID := seedScheduleLibrary(t, database, "sched-update")

	repo := db.NewCalibreRepository(database)
	ctx := t.Context()
	interval := int64(120)
	original := &models.CalibreSchedule{
		LibraryID: libID, Kind: models.ScheduleKindSync, IntervalSeconds: &interval,
		Enabled: true, CreatedAt: models.FromUnixMilli(1000),
	}
	if err := scheduler.CreateSchedule(ctx, original); err != nil {
		t.Fatal(err)
	}
	nextRun := models.FromUnixMilli(original.CreatedAt.Time.UnixMilli() + 120_000)
	runError := "previous tick failed"
	if err := repo.UpdateScheduleTick(ctx, original.ID, original.Generation,
		original.CreatedAt, &nextRun, string(models.ScheduleStatusFailure), &runError); err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New()
	services.WithBus(bus)(scheduler)
	_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules}, 1)
	defer unsubscribe()

	// Update it to a different cadence.
	updateBody := `{"intervalSeconds":3600,"enabled":false}`
	rec := doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/calibre/libraries/%d/schedules/sync", libID), updateBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updated struct {
		Data models.CalibreSchedule `json:"data"`
	}
	parseJSON(t, rec.Body, &updated)
	if updated.Data.IntervalSeconds == nil || *updated.Data.IntervalSeconds != 3600 {
		t.Fatalf("intervalSeconds = %v, want 3600", updated.Data.IntervalSeconds)
	}
	if updated.Data.Enabled {
		t.Fatal("enabled = true, want false after update")
	}
	if updated.Data.ID != original.ID || !updated.Data.CreatedAt.Time.Equal(original.CreatedAt.Time.Truncate(time.Second)) ||
		updated.Data.LastStatus == nil || *updated.Data.LastStatus != models.ScheduleStatusFailure ||
		updated.Data.LastError == nil || *updated.Data.LastError != runError ||
		updated.Data.LastRunAt == nil || !updated.Data.LastRunAt.Time.Equal(original.CreatedAt.Time.Truncate(time.Second)) ||
		updated.Data.NextRunAt == nil || !updated.Data.NextRunAt.Time.Equal(nextRun.Time.Truncate(time.Second)) {
		t.Errorf("PUT response lost schedule identity or tick state: %s", rec.Body.String())
	}
	select {
	case event := <-events:
		if event.Action != eventbus.ActionUpdated {
			t.Errorf("successful PUT published %s, want %s", event.Action, eventbus.ActionUpdated)
		}
	default:
		t.Error("successful PUT published no schedule update event")
	}
}

type scheduleReaderAfterLookup struct {
	*db.CalibreRepository
	afterLookup func()
}

func (r scheduleReaderAfterLookup) GetScheduleByLibraryAndKind(ctx context.Context, libraryID int64, kind models.ScheduleKind) (*models.CalibreSchedule, error) {
	schedule, err := r.CalibreRepository.GetScheduleByLibraryAndKind(ctx, libraryID, kind)
	if err == nil {
		r.afterLookup()
	}
	return schedule, err
}

func TestCalibreScheduleUpdateAfterDelete(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		recreate bool
	}{
		{name: "deleted"},
		{name: "replaced", recreate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, database, _, scheduler := setupSchedulerTestServer(t)
			libraryID := seedScheduleLibrary(t, database, "sched-update-delete")
			repo := db.NewCalibreRepository(database)
			ctx := t.Context()
			bus := eventbus.New()
			services.WithBus(bus)(scheduler)
			if err := scheduler.Start(ctx); err != nil {
				t.Fatal(err)
			}
			path := fmt.Sprintf("/api/calibre/libraries/%d/schedules", libraryID)
			create := func(interval int64) models.CalibreSchedule {
				t.Helper()
				rec := doRequest(t, server, http.MethodPost, path,
					fmt.Sprintf(`{"kind":"sync","intervalSeconds":%d,"enabled":true}`, interval))
				if rec.Code != http.StatusCreated {
					t.Fatalf("POST returned %d: %s", rec.Code, rec.Body.String())
				}
				var response api.ItemResponse[models.CalibreSchedule]
				parseJSON(t, rec.Body, &response)
				return response.Data
			}
			original := create(60)

			var replacement *models.CalibreSchedule
			var events <-chan eventbus.Event
			reader := scheduleReaderAfterLookup{CalibreRepository: repo, afterLookup: func() {
				rec := doRequest(t, server, http.MethodDelete, fmt.Sprintf("%s/%d", path, original.ID), "")
				if rec.Code != http.StatusNoContent {
					t.Fatalf("DELETE returned %d: %s", rec.Code, rec.Body.String())
				}
				if tc.recreate {
					created := create(180)
					if created.ID != original.ID {
						t.Fatalf("expected SQLite to reuse schedule ID %d, got %d", original.ID, created.ID)
					}
					var err error
					replacement, err = repo.GetSchedule(ctx, created.ID)
					if err != nil {
						t.Fatal(err)
					}
					runError := "replacement tick failed"
					nextRun := models.FromUnixMilli(replacement.CreatedAt.Time.UnixMilli() + 180_000)
					if err := repo.UpdateScheduleTick(ctx, replacement.ID, replacement.Generation,
						replacement.CreatedAt, &nextRun, string(models.ScheduleStatusFailure), &runError); err != nil {
						t.Fatal(err)
					}
					replacement, err = repo.GetSchedule(ctx, created.ID)
					if err != nil {
						t.Fatal(err)
					}
				}
				_, updates, unsubscribe := bus.Subscribe([]string{eventbus.TopicSchedules}, 1)
				events = updates
				t.Cleanup(unsubscribe)
			}}
			updateServer := echo.New()
			updateServer.HTTPErrorHandler = api.ErrorHandler
			handler := api.ExportNewCalibreScheduleHandlerWithReader(scheduler, reader)
			updateServer.PUT("/api/calibre/libraries/:libraryId/schedules/:kind", handler.UpdateSchedule)
			rec := doRequest(t, updateServer, http.MethodPut, path+"/sync",
				`{"intervalSeconds":120,"enabled":true}`)

			rows, err := repo.ListSchedulesForLibrary(ctx, libraryID)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Code != http.StatusNotFound {
				t.Errorf("stale PUT returned %d, want 404: %s", rec.Code, rec.Body.String())
			}
			wantJobs := 0
			if replacement != nil {
				wantJobs = 1
				if len(rows) != 1 || !reflect.DeepEqual(rows[0], *replacement) {
					t.Errorf("replacement changed: got %+v, want %+v", rows, *replacement)
				}
			} else if len(rows) != 0 {
				t.Errorf("stale PUT recreated schedule: %+v", rows)
			}
			if got := scheduler.JobCount(); got != wantJobs {
				t.Errorf("registered jobs = %d, want %d", got, wantJobs)
			}
			if events == nil {
				t.Fatal("PUT never reached the lookup pause")
			}
			select {
			case event := <-events:
				t.Errorf("rejected PUT published a schedule event: %+v", event)
			default:
			}
		})
	}
}

func TestCalibreScheduleUpdateInvalidKind(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-updatebadkind")

	rec := doRequest(t, e, http.MethodPut,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules/wrongkind", libID),
		`{"intervalSeconds":600,"enabled":true}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if !strings.Contains(errResp.Error.Message, "sync|backup") {
		t.Fatalf("error.message = %q, want kind validation", errResp.Error.Message)
	}
}

func TestCalibreScheduleUpdateEmptyCronFailsValidation(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-emptycron")

	// Explicit empty-string cron is rejected by models.CalibreSchedule.Validate().
	body := `{"cron":"","enabled":true}`
	rec := doRequest(t, e, http.MethodPut,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules/sync", libID), body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	parseJSON(t, rec.Body, &errResp)
	if !strings.Contains(errResp.Error.Message, "cron must be non-empty") {
		t.Fatalf("error.message = %q, want empty-cron validation", errResp.Error.Message)
	}
}

func TestCalibreScheduleDeleteRemovesRow(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-delete")

	// Create a schedule first.
	rec := doRequest(t, e, http.MethodPost,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID),
		`{"kind":"sync","intervalSeconds":600,"enabled":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("seed create expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data models.CalibreSchedule `json:"data"`
	}
	parseJSON(t, rec.Body, &created)

	// Delete it.
	rec = doRequest(t, e, http.MethodDelete,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules/%d", libID, created.Data.ID), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}

	// List should return no rows.
	rec = doRequest(t, e, http.MethodGet,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []models.CalibreSchedule `json:"data"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 0 {
		t.Fatalf("expected 0 schedules after delete, got %d", len(listResp.Data))
	}
}

func TestCalibreScheduleDeleteInvalidLibraryID(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServerWithScheduler(t)

	rec := doRequest(t, e, http.MethodDelete, "/api/calibre/libraries/not-a-number/schedules/1", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCalibreScheduleListInvalidLibraryID(t *testing.T) {
	t.Parallel()

	e, _ := setupTestServerWithScheduler(t)

	rec := doRequest(t, e, http.MethodGet, "/api/calibre/libraries/not-a-number/schedules", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// TestDeleteScheduleWrongLibraryReturns404 verifies the (libraryId, id)
// pair check in DeleteSchedule: a DELETE under library B with the id of a
// schedule that belongs to library A must 404, and the schedule must still
// exist afterwards. Regression guard against the earlier implementation that
// deleted by id alone and therefore permitted cross-library deletes.
func TestDeleteScheduleWrongLibraryReturns404(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libA := seedScheduleLibrary(t, database, "sched-delete-a")
	libB := seedScheduleLibrary(t, database, "sched-delete-b")

	// Create a schedule under libA.
	rec := doRequest(t, e, http.MethodPost,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules", libA),
		`{"kind":"sync","intervalSeconds":600,"enabled":true}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("seed create expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data models.CalibreSchedule `json:"data"`
	}
	parseJSON(t, rec.Body, &created)

	// Attempt to delete it under libB.
	rec = doRequest(t, e, http.MethodDelete,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules/%d", libB, created.Data.ID), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}

	// Schedule should still be present under libA.
	rec = doRequest(t, e, http.MethodGet,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules", libA), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []models.CalibreSchedule `json:"data"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 1 {
		t.Fatalf("expected schedule to survive cross-library delete, got %d rows", len(listResp.Data))
	}
	if listResp.Data[0].ID != created.Data.ID {
		t.Fatalf("surviving schedule id = %d, want %d", listResp.Data[0].ID, created.Data.ID)
	}
}

// TestUpdateScheduleNonExistentReturns404 verifies that a PUT to a missing
// schedule leaves the schedule list empty.
func TestUpdateScheduleNonExistentReturns404(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-update-missing")

	rec := doRequest(t, e, http.MethodPut,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules/sync", libID),
		`{"intervalSeconds":3600,"enabled":true}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}

	// And the list should still be empty: the PUT must not have created a row.
	rec = doRequest(t, e, http.MethodGet,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []models.CalibreSchedule `json:"data"`
	}
	parseJSON(t, rec.Body, &listResp)
	if len(listResp.Data) != 0 {
		t.Fatalf("expected no schedules after 404 PUT, got %d", len(listResp.Data))
	}
}

// TestCalibreScheduleCreateIsRaceFree verifies the TOCTOU fix: N concurrent
// POSTs for the same (libraryId, kind) must converge on exactly one 201 and
// N-1 409s, with no server error. The previous read-then-upsert path had a
// race window where two concurrent checks could both see "no existing row"
// and both 201, masking a UNIQUE-constraint-silent upsert. The atomic create
// path surfaces the duplicate via db.ErrDuplicate so handleError returns 409
// deterministically.
func TestCalibreScheduleCreateIsRaceFree(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-race")

	// SQLite is a single-writer engine so fan-out is naturally serialized at
	// the storage layer; what we are actually asserting here is that the
	// handler never returns 201 twice for the same row. 20 goroutines is
	// plenty to exercise the path without making flakiness-sensitive on
	// slower hosts.
	const concurrency = 20
	body := `{"kind":"sync","intervalSeconds":600,"enabled":true}`
	url := fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID)

	statuses := make(chan int, concurrency)
	var wg sync.WaitGroup
	wg.Add(concurrency)
	start := make(chan struct{})
	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			<-start
			rec := doRequest(t, e, http.MethodPost, url, body)
			statuses <- rec.Code
		}()
	}
	close(start)
	wg.Wait()
	close(statuses)

	created, conflicts, other := 0, 0, 0
	for code := range statuses {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflicts++
		default:
			other++
			t.Errorf("unexpected status code: %d", code)
		}
	}
	if created != 1 {
		t.Fatalf("201 responses = %d, want exactly 1", created)
	}
	if conflicts != concurrency-1 {
		t.Fatalf("409 responses = %d, want %d", conflicts, concurrency-1)
	}
	if other != 0 {
		t.Fatalf("unexpected response codes: %d", other)
	}
}

// TestCalibreScheduleCreateDuplicateReturns409 verifies that a second POST
// for the same (libraryId, kind) pair returns 409 Conflict. The UNIQUE index
// on calibre_schedules(library_id, kind) is the ground truth; the atomic
// create path surfaces duplicates via db.ErrDuplicate so the 409 response
// is deterministic and free of read-then-upsert races.
func TestCalibreScheduleCreateDuplicateReturns409(t *testing.T) {
	t.Parallel()

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-duplicate")

	body := `{"kind":"sync","intervalSeconds":600,"enabled":true}`
	rec := doRequest(t, e, http.MethodPost,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first POST expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doRequest(t, e, http.MethodPost,
		fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), body)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second POST expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
}

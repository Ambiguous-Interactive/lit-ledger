package api_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/config"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
)

// noopRunner satisfies services.Runner without side effects. The schedule
// CRUD endpoints never actually fire a tick (the scheduler is never
// Start()ed in these tests), but NewSchedulerService still requires two
// non-nil Runner implementations so wiring matches production.
type noopRunner struct{}

func (noopRunner) Run(context.Context, int64) error { return nil }

// setupTestServerWithScheduler mirrors setupTestServer but also constructs
// a SchedulerService and threads it into RegisterRoutes so the per-library
// schedule endpoints are wired. The scheduler is NEVER Started() -- the
// gocron runner would otherwise fire jobs while the test is still
// arranging state -- but it is Stop()ped in cleanup so any goroutines
// created during construction unwind cleanly.
func setupTestServerWithScheduler(t *testing.T) (*echo.Echo, *db.DB) {
	t.Helper()
	server, database, _ := setupSchedulerTestServer(t)
	return server, database
}

func setupSchedulerTestServer(t *testing.T) (*echo.Echo, *db.DB, *services.CalibreSyncService) {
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
	return e, database, calibreSvc
}

type blockingCalibreReader struct {
	services.CalibreReaderForTest
	started chan struct{}
	release chan struct{}
}

func (r blockingCalibreReader) ListBooks(ctx context.Context) ([]calibre.CalibreBook, error) {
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
	e, database, calibreSvc := setupSchedulerTestServer(t)
	libID := seedScheduleLibrary(t, database, "sched-shared-sync")
	reader := blockingCalibreReader{started: make(chan struct{}), release: make(chan struct{})}
	calibreSvc.SetReaderOpenerForTest(func(string) (services.CalibreReaderForTest, error) { return reader, nil })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- services.NewSyncRunner(calibreSvc).Run(ctx, libID) }()
	select {
	case <-reader.started:
	case err := <-done:
		t.Fatalf("scheduled sync exited early: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	rec := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/sync", libID), "")
	close(reader.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("manual sync during scheduled scan = %d, want conflict: %s", rec.Code, rec.Body.String())
	}
}

// seedScheduleLibrary returns a valid Calibre library id for use as the
// library foreign key on subsequent schedule endpoints.
func seedScheduleLibrary(t *testing.T, database *db.DB, name string) int64 {
	t.Helper()
	repo := db.NewCalibreRepository(database)
	lib := &models.CalibreLibrary{
		Name:        name,
		LibraryPath: "/tmp/schedule-test-" + name,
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

	e, database := setupTestServerWithScheduler(t)
	libID := seedScheduleLibrary(t, database, "sched-update")

	// Seed a schedule via POST first.
	createBody := `{"kind":"sync","intervalSeconds":120,"enabled":true}`
	rec := doRequest(t, e, http.MethodPost, fmt.Sprintf("/api/calibre/libraries/%d/schedules", libID), createBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("seed create expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// Update it to a different cadence.
	updateBody := `{"intervalSeconds":3600,"enabled":false}`
	rec = doRequest(t, e, http.MethodPut, fmt.Sprintf("/api/calibre/libraries/%d/schedules/sync", libID), updateBody)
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

// TestUpdateScheduleNonExistentReturns404 verifies PUT is update-only: a PUT
// against a (libraryId, kind) that has never been POSTed must 404, not
// silently create a row. Previously the handler blindly called UpsertSchedule
// which happily inserted, masking operator mistakes.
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

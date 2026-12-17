package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// fakeActivityEnrich serves up an active enrichment job for the
// activity-list endpoint test.
type fakeActivityEnrich struct {
	job *models.EnrichmentJob
}

func (f *fakeActivityEnrich) GetActiveJob(_ context.Context) (*models.EnrichmentJob, error) {
	return f.job, nil
}

// GetJob resolves a job by id for the stream-frame library-audience
// check. Returns the configured job when the id matches.
func (f *fakeActivityEnrich) GetJob(_ context.Context, id int64) (*models.EnrichmentJob, error) {
	if f.job != nil && f.job.ID == id {
		return f.job, nil
	}
	return nil, nil
}

// fakeActivityCalibre returns no libraries so the calibre section is
// empty; the goal of the test is the enrichment + bus path.
type fakeActivityCalibre struct{}

func (f *fakeActivityCalibre) ListLibraries(_ context.Context) ([]models.CalibreLibrary, error) {
	return nil, nil
}
func (f *fakeActivityCalibre) GetSyncStatus(_ context.Context, _ int64) (*models.CalibreSyncLog, error) {
	return nil, nil
}

// fakeActivityBackup returns no history.
type fakeActivityBackup struct{}

func (f *fakeActivityBackup) ListHistory(_ context.Context, _, _ int) ([]models.MegaBackupRecord, int, error) {
	return nil, 0, nil
}

// TestActivityList_ReturnsActiveEnrichmentJob asserts the list endpoint
// projects an active enrichment job into an ActivityEntry.
func TestActivityList_ReturnsActiveEnrichmentJob(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	now := models.Now()
	enrich := &fakeActivityEnrich{job: &models.EnrichmentJob{
		ID:             42,
		Status:         models.EnrichmentJobStatusRunning,
		TotalBooks:     10,
		ProcessedBooks: 4,
		SucceededBooks: 3,
		FailedBooks:    1,
		CreatedAt:      now,
		StartedAt:      &now,
	}}
	svc := services.NewActivityService(enrich, &fakeActivityCalibre{}, &fakeActivityBackup{}, nil, nil, nil, bus)
	server := newActivityTestServer(t, svc, &services.AuthPrincipal{InstanceAdmin: true})
	t.Cleanup(server.Close)

	resp, err := http.Get(server.URL + "/api/activity")
	if err != nil {
		t.Fatalf("GET /api/activity: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
	var envelope struct {
		Data []services.ActivityEntry `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(envelope.Data) == 0 {
		t.Fatalf("expected at least one entry, got empty list")
	}
	got := envelope.Data[0]
	if got.ID != "42" || got.Type != "enrichment_job" {
		t.Fatalf("unexpected entry: %+v", got)
	}
	if got.Progress < 0.39 || got.Progress > 0.41 {
		t.Errorf("progress = %v, want ~0.4", got.Progress)
	}
}

// TestActivityStream_DeliversBusEvents asserts the SSE stream relays a
// bus-published TopicJobs frame as an activity entry.
func TestActivityStream_DeliversBusEvents(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	svc := services.NewActivityService(
		&fakeActivityEnrich{},
		&fakeActivityCalibre{},
		&fakeActivityBackup{},
		nil, nil, nil, bus,
	)
	server := newActivityTestServer(t, svc, &services.AuthPrincipal{InstanceAdmin: true})
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/activity/stream", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, frames := testutil.OpenSSEStream(t, http.DefaultClient, req)
	t.Cleanup(func() { _ = resp.Body.Close() })

	// ActivityHandler.Stream writes the initial keepalive after Subscribe, so
	// receiving it proves the bus subscriber is registered before publishing.
	testutil.WaitForSSEFrameContaining(t, frames, time.Second, "keepalive", "initial keepalive frame")

	bus.Publish(context.Background(), eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionProgress,
		eventbus.WithResource("enrichment_job", "7"),
	))

	frame := testutil.WaitForSSEFrameContaining(t, frames, 2*time.Second, `"id":"7"`, "activity event frame for job 7")
	if !strings.Contains(frame, "event: activity") {
		t.Fatalf("activity frame = %q, want event: activity", frame)
	}
}

// TestActivityList_RejectsUnauthenticated asserts the snapshot endpoint
// returns 401 when no principal is attached (the production route
// authentication middleware would normally attach one).
func TestActivityList_RejectsUnauthenticated(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	svc := services.NewActivityService(&fakeActivityEnrich{}, &fakeActivityCalibre{}, &fakeActivityBackup{}, nil, nil, nil, bus)
	server := newActivityTestServer(t, svc, nil)
	t.Cleanup(server.Close)

	resp, err := http.Get(server.URL + "/api/activity")
	if err != nil {
		t.Fatalf("GET /api/activity: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusUnauthorized {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d, want 401; body=%s", resp.StatusCode, body)
	}
}

// TestActivityStream_RejectsUnauthenticated asserts the SSE endpoint performs
// auth before writing any stream headers/body. A missing principal must produce
// the same clean JSON 401 shape as ordinary API endpoints, not a half-opened
// text/event-stream 200.
func TestActivityStream_RejectsUnauthenticated(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	svc := services.NewActivityService(&fakeActivityEnrich{}, &fakeActivityCalibre{}, &fakeActivityBackup{}, nil, nil, nil, bus)
	server := newActivityTestServer(t, svc, nil)
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/activity/stream", nil)
	if err != nil {
		t.Fatalf("NewRequest /api/activity/stream: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/activity/stream: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	contentType := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusUnauthorized {
		if strings.Contains(contentType, "text/event-stream") {
			t.Fatalf("status=%d, want 401; Content-Type=%q indicates SSE was opened", resp.StatusCode, contentType)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		t.Fatalf("status=%d, want 401; body=%s", resp.StatusCode, body)
	}
	if strings.Contains(contentType, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want non-SSE JSON error response", contentType)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if !strings.Contains(string(body), "unauthorized") {
		t.Fatalf("body=%s, want unauthorized error", body)
	}
}

// TestActivityList_HidesCrossLibraryEnrichmentJob asserts the snapshot
// endpoint scopes the active enrichment job by library: a library_admin
// of the job's library sees it, while a library_admin of a different
// library gets an empty list (no id / progress leak).
func TestActivityList_HidesCrossLibraryEnrichmentJob(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	now := models.Now()
	const jobLibrary = int64(7)
	enrich := &fakeActivityEnrich{job: &models.EnrichmentJob{
		ID:         42,
		LibraryID:  jobLibrary,
		Status:     models.EnrichmentJobStatusRunning,
		TotalBooks: 10,
		CreatedAt:  now,
		StartedAt:  &now,
	}}

	get := func(t *testing.T, principal *services.AuthPrincipal) []services.ActivityEntry {
		t.Helper()
		svc := services.NewActivityService(enrich, &fakeActivityCalibre{}, &fakeActivityBackup{}, nil, nil, nil, bus)
		server := newActivityTestServer(t, svc, principal)
		t.Cleanup(server.Close)
		resp, err := http.Get(server.URL + "/api/activity")
		if err != nil {
			t.Fatalf("GET /api/activity: %v", err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("status=%d body=%s", resp.StatusCode, body)
		}
		var envelope struct {
			Data []services.ActivityEntry `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return envelope.Data
	}

	owning := &services.AuthPrincipal{LibraryRoles: map[int64]string{jobLibrary: models.InvitationRoleLibraryAdmin}}
	if entries := get(t, owning); len(entries) != 1 || entries[0].ID != "42" {
		t.Fatalf("owning-library admin: got %+v, want exactly enrichment job 42", entries)
	}

	other := &services.AuthPrincipal{LibraryRoles: map[int64]string{jobLibrary + 1: models.InvitationRoleLibraryAdmin}}
	if entries := get(t, other); len(entries) != 0 {
		t.Fatalf("other-library admin saw cross-library activity: %+v", entries)
	}
}

// newActivityTestServer wraps an httptest.Server with a real Echo
// instance and the production ActivityHandler wiring. The supplied
// principal is injected into every request the way the production route
// authentication middleware would, so the handler's audience filtering
// runs against it. A nil principal leaves the request unauthenticated.
func newActivityTestServer(t *testing.T, svc *services.ActivityService, principal *services.AuthPrincipal) *httptest.Server {
	t.Helper()
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if principal != nil {
				c.Set("auth-principal", principal)
			}
			return next(c)
		}
	})
	h := api.NewActivityHandler(svc)
	e.GET("/api/activity", h.List)
	e.GET("/api/activity/stream", h.Stream)
	return httptest.NewServer(e)
}

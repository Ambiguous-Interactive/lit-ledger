package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/wallstop/lit-ledger/internal/api"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// fakeActivityEnrich serves up an active enrichment job for the
// activity-list endpoint test.
type fakeActivityEnrich struct {
	job *models.EnrichmentJob
}

func (f *fakeActivityEnrich) GetActiveJob(_ context.Context) (*models.EnrichmentJob, error) {
	return f.job, nil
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
	server := newActivityTestServer(t, svc)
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
	server := newActivityTestServer(t, svc)
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/activity/stream", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })

	// Allow the subscriber to register.
	time.Sleep(80 * time.Millisecond)

	bus.Publish(context.Background(), eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionProgress,
		eventbus.WithResource("enrichment_job", "7"),
	))

	// Drain frames until we either see an activity frame or hit the
	// deadline. Each Read returns one chunk; the activity stream emits
	// the initial keepalive, an empty snapshot (no active job), then
	// the published progress event.
	deadline := time.Now().Add(2 * time.Second)
	gotActivity := false
	for time.Now().Before(deadline) {
		buf := make([]byte, 4096)
		n, err := resp.Body.Read(buf)
		if n > 0 && contains(string(buf[:n]), "event: activity") {
			gotActivity = true
			break
		}
		if err != nil {
			break
		}
	}
	if !gotActivity {
		t.Fatalf("did not receive activity frame within deadline")
	}
}

func contains(haystack, needle string) bool {
	return len(needle) > 0 && len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// newActivityTestServer wraps an httptest.Server with a real Echo
// instance and the production ActivityHandler wiring.
func newActivityTestServer(t *testing.T, svc *services.ActivityService) *httptest.Server {
	t.Helper()
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	h := api.NewActivityHandler(svc)
	e.GET("/api/activity", h.List)
	e.GET("/api/activity/stream", h.Stream)
	return httptest.NewServer(e)
}

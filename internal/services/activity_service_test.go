package services

import (
	"context"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/deps"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
)

// fakeActivityEnrichRepo is a stub for activityEnrichmentRepo used by
// the activity-service smoke tests below.
type fakeActivityEnrichRepo struct {
	job *models.EnrichmentJob
}

func (f *fakeActivityEnrichRepo) GetActiveJob(_ context.Context) (*models.EnrichmentJob, error) {
	return f.job, nil
}

type fakeActivityCalibreSvc struct{}

func (f *fakeActivityCalibreSvc) ListLibraries(_ context.Context) ([]models.CalibreLibrary, error) {
	return nil, nil
}
func (f *fakeActivityCalibreSvc) GetSyncStatus(_ context.Context, _ int64) (*models.CalibreSyncLog, error) {
	return nil, nil
}

type fakeActivityBackupSvc struct{}

func (f *fakeActivityBackupSvc) ListHistory(_ context.Context, _, _ int) ([]models.MegaBackupRecord, int, error) {
	return nil, 0, nil
}

// TestActivityService_ListProjectsActiveEnrichmentJob verifies the
// active-job projection.
func TestActivityService_ListProjectsActiveEnrichmentJob(t *testing.T) {
	t.Parallel()
	now := models.Now()
	repo := &fakeActivityEnrichRepo{job: &models.EnrichmentJob{
		ID:             5,
		Status:         models.EnrichmentJobStatusRunning,
		TotalBooks:     20,
		ProcessedBooks: 5,
		CreatedAt:      now,
		StartedAt:      &now,
	}}
	svc := NewActivityService(repo, &fakeActivityCalibreSvc{}, &fakeActivityBackupSvc{}, nil, nil, nil, eventbus.New())
	entries, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries=%d, want 1", len(entries))
	}
	if entries[0].Type != "enrichment_job" {
		t.Fatalf("type=%s, want enrichment_job", entries[0].Type)
	}
	if entries[0].Progress < 0.24 || entries[0].Progress > 0.26 {
		t.Errorf("progress=%v, want ~0.25", entries[0].Progress)
	}
}

// TestActivityService_SubscribeRelaysProgressEvents verifies that a
// progress event published to the bus arrives on the subscribe channel
// projected as an ActivityEntry.
func TestActivityService_SubscribeRelaysProgressEvents(t *testing.T) {
	t.Parallel()
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	svc := NewActivityService(
		&fakeActivityEnrichRepo{},
		&fakeActivityCalibreSvc{},
		&fakeActivityBackupSvc{},
		nil, nil, nil, bus,
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ch, unsub, err := svc.Subscribe(ctx)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer unsub()

	// give the subscriber goroutine a chance to register
	time.Sleep(20 * time.Millisecond)

	bus.Publish(context.Background(), eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionProgress,
		eventbus.WithResource("enrichment_job", "9"),
	))

	select {
	case got := <-ch:
		if got.ID != "9" || got.Type != "enrichment_job" {
			t.Fatalf("unexpected entry: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for projected entry")
	}
}

// productionShapeManager mirrors the production Manager contract: its
// HealthCheck does NOT populate Phase or AttemptStartedAt — those live
// in the reconciler's per-dep state map. The activity service must
// overlay them via DepPhaseSource before the in-flight filter runs;
// without the overlay every dep lands in PhaseIdle.
//
// Compile-time assertion: keep this fake honest if the Manager
// interface evolves.
var _ deps.Manager = (*productionShapeManager)(nil)

type productionShapeManager struct {
	id      string
	healthy bool
}

func (p *productionShapeManager) DependencyID() string   { return p.id }
func (p *productionShapeManager) DefaultMode() deps.Mode { return deps.ModeAuto }
func (p *productionShapeManager) SupportedModes() []deps.Mode {
	return []deps.Mode{deps.ModeAuto, deps.ModeExternal}
}
func (p *productionShapeManager) SettingKeys() deps.ManagedKeys {
	return deps.ManagedKeys{EnabledKey: "dep." + p.id + ".enabled", ModeKey: "dep." + p.id + ".mode"}
}
func (p *productionShapeManager) EnsureRunning(_ context.Context) error { return nil }
func (p *productionShapeManager) HealthCheck(_ context.Context) deps.Health {
	// Production-shape: Phase and AttemptStartedAt are NOT populated by
	// the Manager. They are owned by the reconciler.
	return deps.Health{
		Reported:  deps.ModeAuto,
		Effective: deps.ModeAuto,
		Healthy:   p.healthy,
	}
}
func (p *productionShapeManager) Endpoint() (string, bool, string) { return "", false, "fake" }
func (p *productionShapeManager) Stop(_ context.Context) error     { return nil }
func (p *productionShapeManager) String() string                   { return p.id + "@prod" }

// fakeDepPhaseSource is the production-shape DepPhaseSource fake: the
// reconciler's PhaseFor / AttemptStartedAt getters surfaced through a
// minimal struct so the activity-service tests can drive the overlay
// path without spinning up the supervising goroutine.
type fakeDepPhaseSource struct {
	phase      deps.Phase
	startedAt  time.Time
	reason     string
	healthyNow bool
}

func (f *fakeDepPhaseSource) PhaseFor(_ string) deps.Phase { return f.phase }
func (f *fakeDepPhaseSource) AttemptStartedAt(_ string) time.Time {
	if f.startedAt.IsZero() {
		return time.Now().Add(-30 * time.Second)
	}
	return f.startedAt
}
func (f *fakeDepPhaseSource) PhaseSnapshotFor(_ string) deps.PhaseSnapshot {
	startedAt := f.AttemptStartedAt("")
	return deps.PhaseSnapshot{
		Phase:            f.phase,
		AttemptStartedAt: startedAt,
		PhaseUpdatedAt:   startedAt,
		Reason:           f.reason,
		EnsureDeadline:   5 * time.Minute,
		WarmupDeadline:   90 * time.Second,
	}
}

// TestActivityService_DepEntries_PhaseFilter verifies the Wave 1
// semantic change: only Pulling and Starting deps are surfaced as
// activity entries. Running, Idle, and Failed are filtered out — they
// are state, not in-flight work.
//
// (The previous behavior surfaced every unhealthy dep as a permanently-
// 0% row, which is what made the Activity page look hung; updating the
// expectation here is intentional and tracked in the bundled PR.)
func TestActivityService_DepEntries_PhaseFilter(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		phase       deps.Phase
		wantSurface bool
	}{
		{name: "pulling surfaces", phase: deps.PhasePulling, wantSurface: true},
		{name: "starting surfaces", phase: deps.PhaseStarting, wantSurface: true},
		{name: "running filtered out", phase: deps.PhaseRunning, wantSurface: false},
		{name: "idle filtered out", phase: deps.PhaseIdle, wantSurface: false},
		{name: "failed filtered out", phase: deps.PhaseFailed, wantSurface: false},
		{name: "disabled filtered out", phase: deps.PhaseDisabled, wantSurface: false},
		{name: "unset (zero phase) filtered out", phase: "", wantSurface: false},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reg := deps.NewRegistry()
			// Manager mirrors production: HealthCheck does NOT populate
			// Phase. The DepPhaseSource overlay below is what carries
			// the phase into the snapshot.
			mgr := &productionShapeManager{id: "phasy", healthy: tc.phase == deps.PhaseRunning}
			if err := reg.Register(mgr); err != nil {
				t.Fatalf("Register: %v", err)
			}
			cache := deps.NewHealthCache(0)
			phaseSource := &fakeDepPhaseSource{phase: tc.phase}
			svc := NewActivityService(
				&fakeActivityEnrichRepo{},
				&fakeActivityCalibreSvc{},
				&fakeActivityBackupSvc{},
				reg, cache, phaseSource, eventbus.New(),
			)
			entries, err := svc.List(context.Background())
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			depEntries := 0
			for _, e := range entries {
				if e.Type == "dep" {
					depEntries++
					if e.Status != string(tc.phase) {
						t.Errorf("status = %q, want %q", e.Status, tc.phase)
					}
					if e.Progress < 0 || e.Progress > 0.95 {
						t.Errorf("progress = %v, want in [0, 0.95]", e.Progress)
					}
				}
			}
			want := 0
			if tc.wantSurface {
				want = 1
			}
			if depEntries != want {
				t.Errorf("dep entries = %d, want %d (phase=%q)", depEntries, want, tc.phase)
			}
		})
	}
}

func TestActivityService_DepEntries_SurfaceDiagnosticsAndHideHealthyTransitions(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	mgr := &productionShapeManager{id: "ollama", healthy: true}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	cache := deps.NewHealthCache(0)
	svc := NewActivityService(
		&fakeActivityEnrichRepo{},
		&fakeActivityCalibreSvc{},
		&fakeActivityBackupSvc{},
		reg, cache, &fakeDepPhaseSource{
			phase:  deps.PhaseStarting,
			reason: "supervisor ensure succeeded; waiting up to 1m30s for health check",
		}, eventbus.New(),
	)
	entries, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("healthy dep should not remain in active jobs despite stale Starting phase: %+v", entries)
	}

	mgr.healthy = false
	cache.InvalidateAll()
	entries, err = svc.List(context.Background())
	if err != nil {
		t.Fatalf("List unhealthy: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if got := entries[0].Detail["diagnostic"]; got == "" {
		t.Fatalf("diagnostic detail missing: %+v", entries[0].Detail)
	}
	if got := entries[0].Detail["ensureDeadlineSeconds"]; got != float64(300) {
		t.Fatalf("ensureDeadlineSeconds = %#v, want 300", got)
	}
}

func TestProjectEventToActivity_DepPhasePayloadDrivesStatus(t *testing.T) {
	t.Parallel()
	payload := map[string]any{
		"depId":      "ollama",
		"phase":      "starting",
		"diagnostic": "waiting for health",
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicDeps,
		eventbus.ActionStatus,
		eventbus.WithResource("dep", "ollama"),
		eventbus.WithPayload(payload),
	)
	entry, ok := projectEventToActivity(evt)
	if !ok {
		t.Fatal("projectEventToActivity returned ok=false")
	}
	if entry.Status != "starting" {
		t.Fatalf("entry.Status = %q, want starting", entry.Status)
	}
	if entry.Detail["diagnostic"] != "waiting for health" {
		t.Fatalf("diagnostic detail missing: %+v", entry.Detail)
	}
}

// TestActivityService_DepEntries_OverlayAppliedBeforeFilter pins the
// production wiring shape: the Manager's HealthCheck does NOT populate
// Phase. Without the DepPhaseSource overlay every dep would be
// PhaseIdle and the in-flight filter would surface zero entries —
// which is exactly the dead-in-production bug the overlay fixes.
//
// Regression context: see DepPhaseSource doc comment in
// activity_service.go.
func TestActivityService_DepEntries_OverlayAppliedBeforeFilter(t *testing.T) {
	t.Parallel()
	reg := deps.NewRegistry()
	// HealthCheck returns Phase="" — the production shape.
	mgr := &productionShapeManager{id: "overlay", healthy: false}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	cache := deps.NewHealthCache(0)

	// Without overlay: nothing surfaces (Phase="" is filtered out).
	svcNoSrc := NewActivityService(
		&fakeActivityEnrichRepo{},
		&fakeActivityCalibreSvc{},
		&fakeActivityBackupSvc{},
		reg, cache, nil, eventbus.New(),
	)
	entries, err := svcNoSrc.List(context.Background())
	if err != nil {
		t.Fatalf("List (no overlay): %v", err)
	}
	for _, e := range entries {
		if e.Type == "dep" {
			t.Fatalf("dep surfaced without overlay; production Manager.HealthCheck does NOT populate Phase: %+v", e)
		}
	}

	// With overlay: PhasePulling surfaces.
	cache2 := deps.NewHealthCache(0)
	svcWithSrc := NewActivityService(
		&fakeActivityEnrichRepo{},
		&fakeActivityCalibreSvc{},
		&fakeActivityBackupSvc{},
		reg, cache2, &fakeDepPhaseSource{phase: deps.PhasePulling}, eventbus.New(),
	)
	entries, err = svcWithSrc.List(context.Background())
	if err != nil {
		t.Fatalf("List (with overlay): %v", err)
	}
	depCount := 0
	for _, e := range entries {
		if e.Type == "dep" {
			depCount++
			if e.Status != string(deps.PhasePulling) {
				t.Errorf("status = %q, want %q (overlay must win over Manager.HealthCheck zero value)",
					e.Status, deps.PhasePulling)
			}
		}
	}
	if depCount != 1 {
		t.Errorf("dep entries = %d, want 1", depCount)
	}
}

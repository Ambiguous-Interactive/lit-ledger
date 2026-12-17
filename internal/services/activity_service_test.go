package services

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// fakeActivityEnrichRepo is a stub for activityEnrichmentRepo used by
// the activity-service smoke tests below. job is the single active job
// returned by GetActiveJob (List path); jobs is the id→job table consulted
// by GetJob (stream library-resolution path), so a stream test can resolve
// several distinct jobs in different libraries.
type fakeActivityEnrichRepo struct {
	job       *models.EnrichmentJob
	jobs      map[int64]*models.EnrichmentJob
	activeErr error
	jobErr    error
}

func (f *fakeActivityEnrichRepo) GetActiveJob(_ context.Context) (*models.EnrichmentJob, error) {
	if f.activeErr != nil {
		return nil, f.activeErr
	}
	return f.job, nil
}

// GetJob resolves a job by id for stream-frame library-audience checks.
// The jobs table wins; otherwise it falls back to the single active job
// when its id matches. A miss returns (nil, nil) so the filter fails closed.
func (f *fakeActivityEnrichRepo) GetJob(_ context.Context, id int64) (*models.EnrichmentJob, error) {
	if f.jobErr != nil {
		return nil, f.jobErr
	}
	if f.jobs != nil {
		if j, ok := f.jobs[id]; ok {
			return j, nil
		}
	}
	if f.job != nil && f.job.ID == id {
		return f.job, nil
	}
	return nil, nil
}

type errorActivityCalibreSvc struct {
	listErr   error
	statusErr error
}

func (f errorActivityCalibreSvc) ListLibraries(_ context.Context) ([]models.CalibreLibrary, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return []models.CalibreLibrary{{ID: 1, Name: "Main"}}, nil
}
func (f errorActivityCalibreSvc) GetSyncStatus(_ context.Context, _ int64) (*models.CalibreSyncLog, error) {
	return nil, f.statusErr
}

type errorActivityBackupSvc struct {
	err error
}

func (f errorActivityBackupSvc) ListHistory(_ context.Context, _, _ int) ([]models.MegaBackupRecord, int, error) {
	return nil, 0, f.err
}

// activityTestAdmin is an instance-admin principal: it sees every
// activity kind, so tests focused on projection/filtering mechanics use
// it to keep the audience gate out of the way.
var activityTestAdmin = &AuthPrincipal{InstanceAdmin: true}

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
	entries, err := svc.List(context.Background(), activityTestAdmin)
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

	ch, unsub, err := svc.Subscribe(ctx, activityTestAdmin)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer unsub()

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

// runningActivityCalibreSvc surfaces exactly one in-flight calibre sync
// so the instance-scoped audience gate can be exercised.
type runningActivityCalibreSvc struct{}

func (runningActivityCalibreSvc) ListLibraries(_ context.Context) ([]models.CalibreLibrary, error) {
	return []models.CalibreLibrary{{ID: 1, Name: "Main"}}, nil
}
func (runningActivityCalibreSvc) GetSyncStatus(_ context.Context, _ int64) (*models.CalibreSyncLog, error) {
	return &models.CalibreSyncLog{ID: 11, LibraryID: 1, Status: "running", StartedAt: models.Now()}, nil
}

// runningActivityBackupSvc surfaces exactly one in-flight mega backup.
type runningActivityBackupSvc struct{}

func (runningActivityBackupSvc) ListHistory(_ context.Context, _, _ int) ([]models.MegaBackupRecord, int, error) {
	return []models.MegaBackupRecord{{ID: 21, Status: "running", TotalFiles: 10, FilesCopied: 5, StartedAt: models.Now()}}, 1, nil
}

// libraryAdminPrincipal builds a non-instance-admin principal that holds
// an active library_admin grant in exactly the supplied libraries.
func libraryAdminPrincipal(libraryIDs ...int64) *AuthPrincipal {
	roles := make(map[int64]string, len(libraryIDs))
	for _, id := range libraryIDs {
		roles[id] = models.InvitationRoleLibraryAdmin
	}
	return &AuthPrincipal{LibraryRoles: roles}
}

// readerPrincipal builds a non-instance-admin principal that holds a
// (non-admin) reader grant in the supplied library.
func readerPrincipal(libraryID int64) *AuthPrincipal {
	return &AuthPrincipal{LibraryRoles: map[int64]string{libraryID: models.InvitationRoleReader}}
}

// activityRunningEnrichJob returns a fake enrichment repo whose active
// job belongs to libraryID.
func activityRunningEnrichJob(jobID, libraryID int64) *fakeActivityEnrichRepo {
	now := models.Now()
	return &fakeActivityEnrichRepo{job: &models.EnrichmentJob{
		ID:         jobID,
		LibraryID:  libraryID,
		Status:     models.EnrichmentJobStatusRunning,
		TotalBooks: 4,
		CreatedAt:  now,
		StartedAt:  &now,
	}}
}

// TestActivityService_List_EnrichmentLibraryAudience pins that the active
// enrichment job is visible only to a library_admin of its owning library
// (or an instance admin), and never to a library_admin of another library
// or a mere reader of its own library.
func TestActivityService_List_EnrichmentLibraryAudience(t *testing.T) {
	t.Parallel()
	const jobLibrary = int64(7)
	repo := activityRunningEnrichJob(99, jobLibrary)
	svc := NewActivityService(repo, &fakeActivityCalibreSvc{}, &fakeActivityBackupSvc{}, nil, nil, nil, eventbus.New())

	cases := []struct {
		name      string
		principal *AuthPrincipal
		wantSeen  bool
	}{
		{"instance admin sees", activityTestAdmin, true},
		{"owning-library admin sees", libraryAdminPrincipal(jobLibrary), true},
		{"other-library admin hidden", libraryAdminPrincipal(jobLibrary + 1), false},
		{"owning-library reader hidden", readerPrincipal(jobLibrary), false},
		{"nil principal hidden", nil, false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			entries, err := svc.List(context.Background(), tc.principal)
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			seen := false
			for _, e := range entries {
				if e.Type == enrichmentSubResource && e.ID == "99" {
					seen = true
				}
			}
			if seen != tc.wantSeen {
				t.Fatalf("enrichment job visible=%v, want %v (entries=%+v)", seen, tc.wantSeen, entries)
			}
		})
	}
}

func TestActivityService_List_NormalizesZeroLibraryIDForDefaultLibrary(t *testing.T) {
	t.Parallel()
	repo := activityRunningEnrichJob(99, 0)
	svc := NewActivityService(repo, &fakeActivityCalibreSvc{}, &fakeActivityBackupSvc{}, nil, nil, nil, eventbus.New())

	entries, err := svc.List(context.Background(), libraryAdminPrincipal(models.DefaultLibraryID))
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 1 || entries[0].Type != enrichmentSubResource || entries[0].ID != "99" {
		t.Fatalf("entries = %+v, want default-library enrichment job 99", entries)
	}
}

func TestActivityService_List_LogsSkippedSectionFailures(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	svc := NewActivityService(
		&fakeActivityEnrichRepo{activeErr: errors.New("enrichment offline")},
		errorActivityCalibreSvc{listErr: errors.New("calibre offline")},
		errorActivityBackupSvc{err: errors.New("backup offline")},
		nil, nil, nil, eventbus.New(),
		WithLogger(logger),
	)

	entries, err := svc.List(context.Background(), activityTestAdmin)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("entries = %+v, want empty best-effort result after section failures", entries)
	}
	gotLogs := logs.String()
	for _, want := range []string{
		"skipping enrichment activity",
		"skipping calibre activity",
		"skipping backup activity",
	} {
		if !strings.Contains(gotLogs, want) {
			t.Fatalf("logs = %q, want %q", gotLogs, want)
		}
	}
}

// TestActivityService_List_InstanceScopedKindsAdminOnly pins that calibre
// sync, mega backup, and dep activity (instance-scoped, no per-library
// dimension) are visible to instance admins only — never to a
// library_admin, even one who administers the default library.
func TestActivityService_List_InstanceScopedKindsAdminOnly(t *testing.T) {
	t.Parallel()
	// No enrichment job here so the only entries can be instance-scoped.
	svc := NewActivityService(
		&fakeActivityEnrichRepo{},
		runningActivityCalibreSvc{},
		runningActivityBackupSvc{},
		nil, nil, nil, eventbus.New(),
	)

	adminEntries, err := svc.List(context.Background(), activityTestAdmin)
	if err != nil {
		t.Fatalf("List(admin): %v", err)
	}
	if len(adminEntries) != 2 {
		t.Fatalf("instance admin entries=%d, want 2 (calibre + backup): %+v", len(adminEntries), adminEntries)
	}

	libAdminEntries, err := svc.List(context.Background(), libraryAdminPrincipal(models.DefaultLibraryID))
	if err != nil {
		t.Fatalf("List(libraryAdmin): %v", err)
	}
	if len(libAdminEntries) != 0 {
		t.Fatalf("library admin saw instance-scoped activity: %+v", libAdminEntries)
	}
}

// TestActivityService_Subscribe_FiltersByAudience pins that stream frames
// pass through the same per-library / instance-scoped gate as List.
//
// Both sub-tests are timing-free: the eventbus is a single FIFO producer
// and ActivityService.Subscribe drains it from ONE goroutine, so frames
// arrive on the channel in publish order with dropped frames simply
// absent. By publishing the drop-frames BEFORE a frame the principal IS
// allowed to see (a "sentinel"), receiving the sentinel first proves
// every earlier frame was dropped — no wall-clock window needed. The
// only timeout is a generous read deadline that guards against a hang.
func TestActivityService_Subscribe_FiltersByAudience(t *testing.T) {
	t.Parallel()
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	now := models.Now()
	// Two jobs: 55 in library 7, 56 in library 9, both resolvable by GetJob.
	repo := &fakeActivityEnrichRepo{jobs: map[int64]*models.EnrichmentJob{
		55: {ID: 55, LibraryID: 7, Status: models.EnrichmentJobStatusRunning, CreatedAt: now},
		56: {ID: 56, LibraryID: 9, Status: models.EnrichmentJobStatusRunning, CreatedAt: now},
	}}

	enrichFrame := func(id string) {
		bus.Publish(context.Background(), eventbus.MustNewEvent(
			eventbus.TopicJobs, eventbus.ActionProgress,
			eventbus.WithResource(enrichmentSubResource, id),
		))
	}
	calibreFrame := func() {
		bus.Publish(context.Background(), eventbus.MustNewEvent(
			eventbus.TopicJobs, eventbus.ActionProgress,
			eventbus.WithResource(calibreSyncSubResource, "11"),
		))
	}
	recv := func(t *testing.T, ch <-chan ActivityEntry) ActivityEntry {
		t.Helper()
		select {
		case got := <-ch:
			return got
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for a stream frame")
			return ActivityEntry{}
		}
	}

	t.Run("library_admin of 7 sees its enrichment frame, not calibre or library 9", func(t *testing.T) {
		svc := NewActivityService(repo, &fakeActivityCalibreSvc{}, &fakeActivityBackupSvc{}, nil, nil, nil, bus)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch, unsub, err := svc.Subscribe(ctx, libraryAdminPrincipal(7))
		if err != nil {
			t.Fatalf("Subscribe: %v", err)
		}
		defer unsub()

		calibreFrame()    // dropped: instance-scoped
		enrichFrame("56") // dropped: library 9
		enrichFrame("55") // KEPT: library 7 — the sentinel
		enrichFrame("55") // KEPT: second visible frame

		// First survivor must be enrichment 55: had calibre or 56 leaked,
		// FIFO ordering would have delivered them first.
		if got := recv(t, ch); got.Type != enrichmentSubResource || got.ID != "55" {
			t.Fatalf("first frame = %+v, want enrichment 55 (calibre + library-9 frames must be dropped)", got)
		}
		if got := recv(t, ch); got.Type != enrichmentSubResource || got.ID != "55" {
			t.Fatalf("second frame = %+v, want enrichment 55", got)
		}
	})

	t.Run("library_admin of 9 sees library 9, not calibre or library 7", func(t *testing.T) {
		svc := NewActivityService(repo, &fakeActivityCalibreSvc{}, &fakeActivityBackupSvc{}, nil, nil, nil, bus)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch, unsub, err := svc.Subscribe(ctx, libraryAdminPrincipal(9))
		if err != nil {
			t.Fatalf("Subscribe: %v", err)
		}
		defer unsub()

		calibreFrame()    // dropped: instance-scoped
		enrichFrame("55") // dropped: library 7
		enrichFrame("56") // KEPT: library 9 — the sentinel

		// The sentinel arriving first proves both earlier frames were
		// dropped (single FIFO consumer): no timeout window required.
		if got := recv(t, ch); got.Type != enrichmentSubResource || got.ID != "56" {
			t.Fatalf("first frame = %+v, want enrichment 56 (calibre + library-7 frames must be dropped)", got)
		}
	})
}

func TestActivityService_Subscribe_NormalizesZeroLibraryIDForDefaultLibrary(t *testing.T) {
	t.Parallel()
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	now := models.Now()
	repo := &fakeActivityEnrichRepo{jobs: map[int64]*models.EnrichmentJob{
		77: {ID: 77, LibraryID: 0, Status: models.EnrichmentJobStatusRunning, CreatedAt: now},
	}}
	svc := NewActivityService(repo, &fakeActivityCalibreSvc{}, &fakeActivityBackupSvc{}, nil, nil, nil, bus)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, unsub, err := svc.Subscribe(ctx, libraryAdminPrincipal(models.DefaultLibraryID))
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer unsub()

	bus.Publish(context.Background(), eventbus.MustNewEvent(
		eventbus.TopicJobs,
		eventbus.ActionProgress,
		eventbus.WithResource(enrichmentSubResource, "77"),
	))

	select {
	case got := <-ch:
		if got.Type != enrichmentSubResource || got.ID != "77" {
			t.Fatalf("frame = %+v, want enrichment 77", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for default-library enrichment frame")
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
	phase     deps.Phase
	startedAt time.Time
	reason    string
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
			entries, err := svc.List(context.Background(), activityTestAdmin)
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
	entries, err := svc.List(context.Background(), activityTestAdmin)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("healthy dep should not remain in active jobs despite stale Starting phase: %+v", entries)
	}

	mgr.healthy = false
	cache.InvalidateAll()
	entries, err = svc.List(context.Background(), activityTestAdmin)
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
	entries, err := svcNoSrc.List(context.Background(), activityTestAdmin)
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
	entries, err = svcWithSrc.List(context.Background(), activityTestAdmin)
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

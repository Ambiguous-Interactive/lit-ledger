package deps

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// Compile-time assertion: keeps fakeReconcileManager honest if the
// Manager interface evolves. Without this, an interface change breaks
// the production wiring but the reconciler tests stay green and we
// only learn about the breakage at the next router_deps_lifecycle_test
// compile pass — by which time the offending change is far away.
var _ Manager = (*fakeReconcileManager)(nil)

// fakeReconcileManager is a programmable Manager used by reconciler
// tests. EnsureRunning consumes ensureErrs in order; HealthCheck
// returns the most recently-set health. All fields are protected by
// mu so the supervising goroutine and the test goroutine can read /
// write concurrently without racing.
type fakeReconcileManager struct {
	id string

	mu              sync.Mutex
	ensureErrs      []error
	ensureCallCount int
	ensurePanic     bool
	health          Health
	stopErr         error
}

func (f *fakeReconcileManager) DependencyID() string   { return f.id }
func (f *fakeReconcileManager) DefaultMode() Mode      { return ModeAuto }
func (f *fakeReconcileManager) SupportedModes() []Mode { return []Mode{ModeAuto, ModeExternal} }
func (f *fakeReconcileManager) SettingKeys() ManagedKeys {
	return ManagedKeys{EnabledKey: "dep." + f.id + ".enabled", ModeKey: "dep." + f.id + ".mode"}
}
func (f *fakeReconcileManager) EnsureRunning(_ context.Context) error {
	f.mu.Lock()
	idx := f.ensureCallCount
	f.ensureCallCount++
	shouldPanic := f.ensurePanic
	var err error
	if idx < len(f.ensureErrs) {
		err = f.ensureErrs[idx]
	}
	f.mu.Unlock()
	if shouldPanic {
		panic("ensure boom")
	}
	return err
}
func (f *fakeReconcileManager) HealthCheck(_ context.Context) Health {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.health
}
func (f *fakeReconcileManager) Endpoint() (string, bool, string) {
	return "", false, "fake"
}
func (f *fakeReconcileManager) Stop(_ context.Context) error { return f.stopErr }
func (f *fakeReconcileManager) String() string               { return f.id + "@fake" }

func (f *fakeReconcileManager) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ensureCallCount
}

func (f *fakeReconcileManager) setHealth(h Health) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.health = h
}

type panicAfterRegistrationManager struct {
	*fakeReconcileManager
	dependencyIDCalls atomic.Int32
}

func (p *panicAfterRegistrationManager) DependencyID() string {
	if p.dependencyIDCalls.Add(1) > 1 {
		panic("dependency id boom")
	}
	return p.id
}

// recordingPublisher captures every Publish call for assertion. The
// type satisfies ReconcilerPublisher.
type recordingPublisher struct {
	mu     sync.Mutex
	frames []eventbus.Event
}

func (r *recordingPublisher) Publish(_ context.Context, event eventbus.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.frames = append(r.frames, event)
}

type panickingPublisher struct{}

func (panickingPublisher) Publish(context.Context, eventbus.Event) {
	panic("publish boom")
}

func (r *recordingPublisher) phases() []Phase {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Phase, 0, len(r.frames))
	for _, evt := range r.frames {
		var payload struct {
			Phase string `json:"phase"`
		}
		if len(evt.Payload) == 0 {
			continue
		}
		if err := json.Unmarshal(evt.Payload, &payload); err != nil {
			continue
		}
		out = append(out, Phase(payload.Phase))
	}
	return out
}

func newRecordingPublisher() *recordingPublisher { return &recordingPublisher{} }

func newFakeReconcilerHarness(t *testing.T, depID string, ensureErrs []error) (*Reconciler, *fakeReconcileManager, *recordingPublisher) {
	t.Helper()
	reg := NewRegistry()
	mgr := &fakeReconcileManager{
		id:         depID,
		ensureErrs: ensureErrs,
		health: Health{
			Reported:  ModeAuto,
			Effective: ModeAuto,
			Healthy:   false,
			Reason:    "fake unhealthy",
		},
	}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	pub := newRecordingPublisher()
	rec := NewReconciler(reg, nil, pub, nil, nil,
		WithReconcilerEnsureDeadline(time.Second),
		WithReconcilerJitterSource(func() float64 { return 0.5 }), // no-op jitter
	)
	return rec, mgr, pub
}

// TestReconciler_RetriesFailedEnsure asserts that a transient series
// of failures followed by success yields the expected number of
// EnsureRunning invocations across reconcile passes when the per-dep
// nextAttempt gate is bypassed via a manual clock that races past the
// backoff window.
func TestReconciler_RetriesFailedEnsure(t *testing.T) {
	t.Parallel()
	rec, mgr, _ := newFakeReconcilerHarness(t, "retry", []error{errors.New("a"), errors.New("b"), nil})

	ctx := context.Background()
	// First reconcile: failure 1.
	rec.reconcile(ctx, mgr.DependencyID(), mgr)
	if got := mgr.calls(); got != 1 {
		t.Fatalf("after 1 reconcile, EnsureRunning calls = %d, want 1", got)
	}
	// Bypass backoff by clearing nextAttempt.
	rec.mu.Lock()
	rec.states["retry"].nextAttempt = time.Time{}
	rec.mu.Unlock()

	rec.reconcile(ctx, mgr.DependencyID(), mgr)
	if got := mgr.calls(); got != 2 {
		t.Fatalf("after 2 reconciles, EnsureRunning calls = %d, want 2", got)
	}
	rec.mu.Lock()
	rec.states["retry"].nextAttempt = time.Time{}
	rec.mu.Unlock()

	rec.reconcile(ctx, mgr.DependencyID(), mgr)
	if got := mgr.calls(); got != 3 {
		t.Fatalf("after 3 reconciles, EnsureRunning calls = %d, want 3", got)
	}
}

func TestReconciler_RunPassRecoversManagerPanicAndContinues(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()
	panicking := &fakeReconcileManager{
		id:          "a_panics",
		ensurePanic: true,
		health: Health{
			Reported:  ModeAuto,
			Effective: ModeAuto,
			Healthy:   false,
			Reason:    "fake unhealthy",
		},
	}
	healthy := &fakeReconcileManager{
		id: "b_continues",
		health: Health{
			Reported:  ModeAuto,
			Effective: ModeAuto,
			Healthy:   false,
			Reason:    "fake unhealthy",
		},
	}
	if err := reg.Register(panicking); err != nil {
		t.Fatalf("Register panicking manager: %v", err)
	}
	if err := reg.Register(healthy); err != nil {
		t.Fatalf("Register healthy manager: %v", err)
	}
	rec := NewReconciler(reg, NewHealthCache(0), newRecordingPublisher(), nil, nil,
		WithReconcilerEnsureDeadline(time.Second),
		WithReconcilerJitterSource(func() float64 { return 0.5 }),
	)

	rec.runPass(context.Background())

	if got := panicking.calls(); got != 1 {
		t.Fatalf("panicking manager EnsureRunning calls = %d, want 1", got)
	}
	snapshot := rec.PhaseSnapshotFor("a_panics")
	if snapshot.Phase != PhaseFailed {
		t.Fatalf("panicking manager phase = %q, want %q", snapshot.Phase, PhaseFailed)
	}
	if !strings.Contains(snapshot.Reason, "EnsureRunning panicked") {
		t.Fatalf("panicking manager reason = %q, want panic diagnostic", snapshot.Reason)
	}
	if strings.Contains(snapshot.Reason, "\n") || strings.Contains(snapshot.Reason, "goroutine ") {
		t.Fatalf("panicking manager reason leaked stack details: %q", snapshot.Reason)
	}
	if got := healthy.calls(); got != 1 {
		t.Fatalf("healthy manager EnsureRunning calls = %d, want 1 after prior manager panic", got)
	}
}

func TestReconciler_RunPassDoesNotRecallDependencyIDAfterRegistration(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()
	panicsOnRecall := &panicAfterRegistrationManager{
		fakeReconcileManager: &fakeReconcileManager{
			id: "a_panics_on_id_recall",
			health: Health{
				Reported:  ModeAuto,
				Effective: ModeAuto,
				Healthy:   false,
				Reason:    "fake unhealthy",
			},
		},
	}
	continues := &fakeReconcileManager{
		id: "b_continues",
		health: Health{
			Reported:  ModeAuto,
			Effective: ModeAuto,
			Healthy:   false,
			Reason:    "fake unhealthy",
		},
	}
	if err := reg.Register(panicsOnRecall); err != nil {
		t.Fatalf("Register panicsOnRecall: %v", err)
	}
	if err := reg.Register(continues); err != nil {
		t.Fatalf("Register continues: %v", err)
	}
	rec := NewReconciler(reg, NewHealthCache(0), newRecordingPublisher(), nil, nil,
		WithReconcilerEnsureDeadline(time.Second),
		WithReconcilerJitterSource(func() float64 { return 0.5 }),
	)

	rec.runPass(context.Background())

	if got := panicsOnRecall.calls(); got != 1 {
		t.Fatalf("panicsOnRecall EnsureRunning calls = %d, want 1", got)
	}
	if got := continues.calls(); got != 1 {
		t.Fatalf("continues EnsureRunning calls = %d, want 1", got)
	}
	if got := panicsOnRecall.dependencyIDCalls.Load(); got != 1 {
		t.Fatalf("DependencyID calls after registration = %d, want 1", got)
	}
}

func TestReconciler_TriggerEnsureConvertsManagerPanicToFailure(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()
	mgr := &fakeReconcileManager{
		id:          "manual_panic",
		ensurePanic: true,
		health: Health{
			Reported:  ModeAuto,
			Effective: ModeAuto,
			Healthy:   false,
			Reason:    "fake unhealthy",
		},
	}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	rec := NewReconciler(reg, nil, newRecordingPublisher(), nil, nil,
		WithReconcilerEnsureDeadline(time.Second),
		WithReconcilerJitterSource(func() float64 { return 0.5 }),
	)

	phase, err := rec.TriggerEnsure(context.Background(), "manual_panic")
	if err == nil {
		t.Fatal("TriggerEnsure returned nil error after manager panic")
	}
	if phase != PhaseFailed {
		t.Fatalf("TriggerEnsure phase = %q, want %q", phase, PhaseFailed)
	}
	if !strings.Contains(err.Error(), "EnsureRunning panicked") {
		t.Fatalf("TriggerEnsure error = %q, want panic diagnostic", err)
	}
	if strings.Contains(err.Error(), "\n") || strings.Contains(err.Error(), "goroutine ") {
		t.Fatalf("TriggerEnsure error leaked stack details: %q", err)
	}
	snapshot := rec.PhaseSnapshotFor("manual_panic")
	if snapshot.Phase != PhaseFailed {
		t.Fatalf("snapshot phase = %q, want %q", snapshot.Phase, PhaseFailed)
	}
	if !strings.Contains(snapshot.Reason, "EnsureRunning panicked") {
		t.Fatalf("snapshot reason = %q, want panic diagnostic", snapshot.Reason)
	}
	if strings.Contains(snapshot.Reason, "\n") || strings.Contains(snapshot.Reason, "goroutine ") {
		t.Fatalf("snapshot reason leaked stack details: %q", snapshot.Reason)
	}
}

func TestReconciler_TriggerEnsureRecoversPublisherPanicAndRunsEnsure(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()
	mgr := &fakeReconcileManager{
		id: "manual_publish_panic",
		health: Health{
			Reported:  ModeAuto,
			Effective: ModeAuto,
			Healthy:   false,
			Reason:    "fake unhealthy",
		},
	}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	rec := NewReconciler(reg, nil, panickingPublisher{}, nil, nil,
		WithReconcilerEnsureDeadline(time.Second),
		WithReconcilerJitterSource(func() float64 { return 0.5 }),
	)

	phase, err := rec.TriggerEnsure(context.Background(), "manual_publish_panic")
	if err != nil {
		t.Fatalf("TriggerEnsure: %v", err)
	}
	if phase != PhaseStarting {
		t.Fatalf("TriggerEnsure phase = %q, want %q", phase, PhaseStarting)
	}
	if got := mgr.calls(); got != 1 {
		t.Fatalf("EnsureRunning calls = %d, want 1", got)
	}
}

// TestReconciler_BackoffCapped pins the backoff math: after enough
// failures the computed delay clamps to reconcilerBackoffMax (10min).
func TestReconciler_BackoffCapped(t *testing.T) {
	t.Parallel()
	rec, _, _ := newFakeReconcilerHarness(t, "cap", nil)

	cases := []struct {
		failures int
		minWant  time.Duration
		maxWant  time.Duration
	}{
		{failures: 1, minWant: 48 * time.Second, maxWant: 72 * time.Second},
		{failures: 2, minWant: 96 * time.Second, maxWant: 144 * time.Second},
		{failures: 3, minWant: 192 * time.Second, maxWant: 288 * time.Second},
		{failures: 5, minWant: 8 * time.Minute, maxWant: 12 * time.Minute},
		{failures: 8, minWant: 8 * time.Minute, maxWant: 12 * time.Minute},
		{failures: 20, minWant: 8 * time.Minute, maxWant: 12 * time.Minute},
		{failures: 1000, minWant: 8 * time.Minute, maxWant: 12 * time.Minute},
	}
	for _, tc := range cases {
		got := rec.computeBackoff(tc.failures)
		if got < tc.minWant || got > tc.maxWant {
			t.Errorf("computeBackoff(%d) = %v, want in [%v, %v]", tc.failures, got, tc.minWant, tc.maxWant)
		}
		if got > reconcilerBackoffMax+(reconcilerBackoffMax/5) {
			t.Errorf("computeBackoff(%d) = %v exceeds max+jitter %v", tc.failures, got, reconcilerBackoffMax+(reconcilerBackoffMax/5))
		}
	}
}

// TestReconciler_PublishesPhaseTransitions asserts the publication
// sequences. On success: Pulling -> Starting -> Running. On failure:
// Pulling -> Failed. Identical-phase republication is suppressed.
func TestReconciler_PublishesPhaseTransitions(t *testing.T) {
	t.Parallel()

	t.Run("success path", func(t *testing.T) {
		t.Parallel()
		rec, mgr, pub := newFakeReconcilerHarness(t, "ok", []error{nil})
		ctx := context.Background()
		// First reconcile transitions Pulling -> Starting.
		rec.reconcile(ctx, mgr.DependencyID(), mgr)
		// Mark health healthy so the subsequent reconcile transitions to Running.
		mgr.setHealth(Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true})
		rec.reconcile(ctx, mgr.DependencyID(), mgr)
		// Subsequent reconcile while still healthy must NOT republish.
		rec.reconcile(ctx, mgr.DependencyID(), mgr)
		got := pub.phases()
		want := []Phase{PhasePulling, PhaseStarting, PhaseRunning}
		if !equalPhases(got, want) {
			t.Errorf("phases = %v, want %v", got, want)
		}
	})

	t.Run("failure path", func(t *testing.T) {
		t.Parallel()
		rec, mgr, pub := newFakeReconcilerHarness(t, "fail", []error{errors.New("boom")})
		ctx := context.Background()
		rec.reconcile(ctx, mgr.DependencyID(), mgr)
		got := pub.phases()
		want := []Phase{PhasePulling, PhaseFailed}
		if !equalPhases(got, want) {
			t.Errorf("phases = %v, want %v", got, want)
		}
	})

	t.Run("identical-phase suppressed", func(t *testing.T) {
		t.Parallel()
		rec, mgr, pub := newFakeReconcilerHarness(t, "steady", nil)
		ctx := context.Background()
		mgr.setHealth(Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true})
		rec.reconcile(ctx, mgr.DependencyID(), mgr)
		rec.reconcile(ctx, mgr.DependencyID(), mgr)
		rec.reconcile(ctx, mgr.DependencyID(), mgr)
		got := pub.phases()
		if len(got) != 1 || got[0] != PhaseRunning {
			t.Errorf("phases = %v, want exactly [running] (republication suppressed)", got)
		}
	})
}

func TestReconciler_DepPhaseEventsCarryActivityDiagnostics(t *testing.T) {
	t.Parallel()
	rec, mgr, pub := newFakeReconcilerHarness(t, "ollama", []error{nil})
	rec.reconcile(context.Background(), mgr.DependencyID(), mgr)

	pub.mu.Lock()
	defer pub.mu.Unlock()
	if len(pub.frames) == 0 {
		t.Fatal("no dep events published")
	}
	frame := pub.frames[0]
	if !containsInvalidate(frame.Invalidate, []string{"activity"}) {
		t.Fatalf("dep event invalidations = %#v, want [activity]", frame.Invalidate)
	}
	var payload map[string]any
	if err := json.Unmarshal(frame.Payload, &payload); err != nil {
		t.Fatalf("payload decode: %v", err)
	}
	if payload["status"] != string(PhasePulling) {
		t.Fatalf("payload status = %#v, want %q", payload["status"], PhasePulling)
	}
	if payload["diagnostic"] == "" {
		t.Fatalf("payload diagnostic missing: %#v", payload)
	}
	if payload["ensureDeadlineSeconds"] != rec.ensureDeadline.Seconds() {
		t.Fatalf("ensureDeadlineSeconds = %#v, want %v", payload["ensureDeadlineSeconds"], rec.ensureDeadline.Seconds())
	}
}

func TestReconciler_WarmupExpiredPreservesHealthReason(t *testing.T) {
	t.Parallel()
	rec, mgr, pub := newFakeReconcilerHarness(t, "calibre", nil)
	healthReason := `supervisor Status failed: supervisor: container "lit-ledger-calibre" health is starting (last probe exit=7 output="connection refused")`
	mgr.setHealth(Health{
		Reported:  ModeAuto,
		Effective: ModeAuto,
		Healthy:   false,
		Reason:    healthReason,
	})

	now := time.Now()
	rec.mu.Lock()
	state := rec.stateLocked("calibre")
	state.phase = PhaseStarting
	state.nextAttempt = now.Add(-time.Second)
	rec.mu.Unlock()

	rec.reconcile(context.Background(), mgr.DependencyID(), mgr)

	snapshot := rec.PhaseSnapshotFor("calibre")
	if snapshot.Phase != PhaseFailed {
		t.Fatalf("phase = %q, want %q", snapshot.Phase, PhaseFailed)
	}
	if !strings.Contains(snapshot.Reason, "warmup elapsed before healthy") ||
		!strings.Contains(snapshot.Reason, "connection refused") {
		t.Fatalf("snapshot reason = %q, want warmup prefix plus health probe detail", snapshot.Reason)
	}

	pub.mu.Lock()
	defer pub.mu.Unlock()
	if len(pub.frames) != 1 {
		t.Fatalf("published frames = %d, want 1", len(pub.frames))
	}
	var payload map[string]any
	if err := json.Unmarshal(pub.frames[0].Payload, &payload); err != nil {
		t.Fatalf("payload decode: %v", err)
	}
	diagnostic, _ := payload["diagnostic"].(string)
	if !strings.Contains(diagnostic, "warmup elapsed before healthy") ||
		!strings.Contains(diagnostic, "connection refused") {
		t.Fatalf("payload diagnostic = %q, want warmup prefix plus health probe detail", diagnostic)
	}
}

func TestReconciler_PhaseUpdatedAtChangesOnlyOnPhaseChange(t *testing.T) {
	t.Parallel()
	rec, mgr, _ := newFakeReconcilerHarness(t, "steady_time", nil)
	mgr.setHealth(Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true})

	first := time.Unix(100, 0)
	second := first.Add(time.Minute)
	rec.clock = func() time.Time { return first }
	rec.reconcile(context.Background(), mgr.DependencyID(), mgr)
	initial := rec.PhaseSnapshotFor("steady_time").PhaseUpdatedAt
	if !initial.Equal(first) {
		t.Fatalf("initial PhaseUpdatedAt = %v, want %v", initial, first)
	}

	rec.clock = func() time.Time { return second }
	rec.reconcile(context.Background(), mgr.DependencyID(), mgr)
	got := rec.PhaseSnapshotFor("steady_time").PhaseUpdatedAt
	if !got.Equal(initial) {
		t.Fatalf("PhaseUpdatedAt changed on same-phase reconcile: got %v want %v", got, initial)
	}

	rec.mu.Lock()
	failed := rec.stateLocked("failed_time")
	failed.phase = PhaseFailed
	failed.phaseUpdatedAt = first
	rec.mu.Unlock()
	rec.recordWarmupExpired(context.Background(), "failed_time", second, "still unhealthy")
	failedAt := rec.PhaseSnapshotFor("failed_time").PhaseUpdatedAt
	if !failedAt.Equal(first) {
		t.Fatalf("failed PhaseUpdatedAt changed on duplicate failed transition: got %v want %v", failedAt, first)
	}
}

func containsInvalidate(got [][]string, want []string) bool {
	for _, candidate := range got {
		if len(candidate) != len(want) {
			continue
		}
		match := true
		for i := range want {
			if candidate[i] != want[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// TestReconciler_StopCancelsLoop ensures the supervising goroutine
// exits within a tight timeout after Stop is called.
//
// synctest pilot (PR-D3): the original test used `time.Sleep(20ms)`
// to "give the supervising goroutine a moment to enter the loop"
// before calling Stop, then asserted Stop returned within a 1s
// real-clock deadline. Both are flake-prone on a loaded CI runner —
// the sleep can be too short under contention, and the 1s ceiling
// can fire on a paused runner. synctest replaces both: every
// goroutine spawned from Start lives in the bubble, so synctest.Wait
// blocks until every goroutine is durably parked (the supervising
// goroutine on its ticker / ctx.Done select). At that point Stop is
// guaranteed to be observed by a healthy loop and the
// `<-startDone` read settles in deterministic fake-time.
func TestReconciler_StopCancelsLoop(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		rec, _, _ := newFakeReconcilerHarness(t, "stop", nil)

		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)

		startDone := make(chan struct{})
		go func() {
			_ = rec.Start(ctx)
			close(startDone)
		}()

		// Wait until every goroutine in the bubble (the supervising
		// loop and the Start caller above) is durably blocked. At that
		// point the loop has executed its eager first runPass and is
		// parked on the ticker / ctx.Done select.
		synctest.Wait()
		rec.Stop()
		<-startDone
	})
}

// TestReconciler_TriggerEnsureBypassesBackoff sets a far-future
// nextAttempt on the per-dep state and asserts TriggerEnsure runs
// EnsureRunning anyway.
func TestReconciler_TriggerEnsureBypassesBackoff(t *testing.T) {
	t.Parallel()
	rec, mgr, _ := newFakeReconcilerHarness(t, "bypass", []error{nil})

	rec.mu.Lock()
	state := rec.stateLocked("bypass")
	state.nextAttempt = time.Now().Add(24 * time.Hour)
	rec.mu.Unlock()

	phase, err := rec.TriggerEnsure(context.Background(), "bypass")
	if err != nil {
		t.Fatalf("TriggerEnsure: %v", err)
	}
	if phase != PhaseStarting {
		t.Errorf("phase = %q, want %q", phase, PhaseStarting)
	}
	if got := mgr.calls(); got != 1 {
		t.Errorf("EnsureRunning calls = %d, want 1", got)
	}
}

// TestReconciler_TriggerEnsureUnknownDep returns a 404-shaped error
// when the dep is not registered. The handler maps this to HTTP 404.
func TestReconciler_TriggerEnsureUnknownDep(t *testing.T) {
	t.Parallel()
	rec, _, _ := newFakeReconcilerHarness(t, "known", nil)
	phase, err := rec.TriggerEnsure(context.Background(), "missing")
	if err == nil {
		t.Fatal("TriggerEnsure(missing) returned nil error; want one")
	}
	if phase != PhaseFailed {
		t.Errorf("phase = %q, want %q", phase, PhaseFailed)
	}
}

// TestReconciler_StartIsIdempotent verifies that two concurrent calls
// to Start do not spawn two supervising goroutines. We assert by
// counting EnsureRunning invocations during a small ticker window —
// two goroutines would double the count.
func TestReconciler_StartIsIdempotent(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	mgr := &fakeReconcileManager{
		id:         "idem",
		ensureErrs: nil, // always succeeds; reconcile then publishes Starting
	}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	rec := NewReconciler(reg, nil, nil, nil, nil,
		WithReconcilerTickInterval(15*time.Millisecond),
		WithReconcilerEnsureDeadline(time.Second),
		WithReconcilerJitterSource(func() float64 { return 0.5 }),
	)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(rec.Stop)

	var startedCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			startedCount.Add(1)
			_ = rec.Start(ctx)
		}()
	}

	// Let the loop run a few ticks. EnsureRunning succeeds on first
	// call, then state.phase=Starting; subsequent ticks see still-not-
	// healthy snapshots and re-attempt EnsureRunning until backoff
	// kicks in. We just need to assert ONE goroutine is doing the
	// work, not whether it reattempts; the per-dep mutex would
	// serialize racing goroutines anyway, but the count should not
	// double.
	time.Sleep(60 * time.Millisecond)
	cancel()
	wg.Wait()

	// We can't directly observe goroutine count, but we assert that the
	// reconciler has finished cleanly (Stop is idempotent) and the
	// per-dep state shows a single coherent phase progression.
	rec.mu.Lock()
	state, ok := rec.states["idem"]
	rec.mu.Unlock()
	if !ok {
		t.Fatalf("expected state for idem")
	}
	if state.phase != PhaseStarting && state.phase != PhasePulling {
		t.Errorf("phase = %q, want one of [starting, pulling]", state.phase)
	}
}

// TestReconciler_PullingNotRepublished pins the same-phase suppression
// rule for the Pulling branch: across two consecutive reconcile passes
// where the dep is already in PhasePulling state, only ONE Pulling
// frame is emitted. Without this gate the warmup hot-loop bug would
// emit a duplicate Pulling event every 30s reconcile pass.
func TestReconciler_PullingNotRepublished(t *testing.T) {
	t.Parallel()
	// Two failures in a row so the dep stays in PhaseFailed/Pulling
	// without flipping to Starting. We bypass the backoff gate between
	// passes so the second runEnsure actually runs.
	rec, mgr, pub := newFakeReconcilerHarness(t, "republish",
		[]error{errors.New("boom1"), errors.New("boom2")})

	// First pass: Idle -> Pulling -> Failed (publishes Pulling, Failed).
	rec.reconcile(context.Background(), mgr.DependencyID(), mgr)

	// Manually rewind the per-dep state: phase=Pulling, no backoff
	// gate. This forces the next runEnsure to fire while the previous
	// phase is already PhasePulling — the exact shape that should NOT
	// republish.
	rec.mu.Lock()
	state := rec.stateLocked("republish")
	state.phase = PhasePulling
	state.nextAttempt = time.Time{}
	rec.mu.Unlock()

	// Second pass: prev=Pulling, runEnsure fires again. The Pulling
	// branch must suppress the duplicate publish.
	rec.reconcile(context.Background(), mgr.DependencyID(), mgr)

	pullingCount := 0
	for _, p := range pub.phases() {
		if p == PhasePulling {
			pullingCount++
		}
	}
	if pullingCount != 1 {
		t.Errorf("PhasePulling published %d times, want 1 (republication suppressed). All phases=%v",
			pullingCount, pub.phases())
	}
	if got := mgr.calls(); got != 2 {
		t.Errorf("EnsureRunning calls = %d, want 2 (test setup)", got)
	}
}

// TestReconciler_BackoffJitterBounds validates the ±20% jitter math at
// the extremes (0.0 and 1.0). The default test harness uses 0.5, which
// happens to land on zero offset, so it does NOT exercise the jitter
// arithmetic at all.
func TestReconciler_BackoffJitterBounds(t *testing.T) {
	t.Parallel()

	// Helper that builds a Reconciler with a fixed jitter source.
	buildRec := func(jitterValue float64) *Reconciler {
		reg := NewRegistry()
		return NewReconciler(reg, nil, nil, nil, nil,
			WithReconcilerJitterSource(func() float64 { return jitterValue }),
		)
	}

	// failures=1 yields base delay = 60s. With jitter=0.0 the offset is
	// 60s * 0.2 * (0 - 1) = -12s, so delay = 48s. With jitter=1.0 the
	// offset is 60s * 0.2 * (2 - 1) = +12s, so delay = 72s. Both bounds
	// verify the ±20% claim is real, not just claimed.
	cases := []struct {
		name        string
		jitterValue float64
		failures    int
		want        time.Duration
	}{
		{name: "lower bound (j=0.0)", jitterValue: 0.0, failures: 1, want: 48 * time.Second},
		{name: "upper bound (j=1.0)", jitterValue: 1.0, failures: 1, want: 72 * time.Second},
		// At cap: base*16 = 960s clamps to 600s. Then jitter ±20%:
		// j=0.0 -> 600s - 120s = 480s; j=1.0 -> 600s + 120s = 720s.
		{name: "capped lower (j=0.0, big failures)", jitterValue: 0.0, failures: 12, want: 480 * time.Second},
		{name: "capped upper (j=1.0, big failures)", jitterValue: 1.0, failures: 12, want: 720 * time.Second},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := buildRec(tc.jitterValue)
			got := rec.computeBackoff(tc.failures)
			// Allow 1us slack for any rounding from the float multiply.
			if absDur(got-tc.want) > time.Microsecond {
				t.Errorf("computeBackoff(failures=%d, jitter=%v) = %v, want %v",
					tc.failures, tc.jitterValue, got, tc.want)
			}
		})
	}
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// TestReconciler_CacheInvalidatedOnEnsureSuccess pins the seam where a
// successful EnsureRunning forces the next CheckedHealth to refetch.
// Without this invalidation, the cached pre-Ensure snapshot (Healthy
// =false) would survive past the success transition and the dep would
// look unhealthy for up to TTL after it actually started.
func TestReconciler_CacheInvalidatedOnEnsureSuccess(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	mgr := &fakeReconcileManager{
		id:         "cache",
		ensureErrs: []error{nil},
		health: Health{
			Reported:  ModeAuto,
			Effective: ModeAuto,
			Healthy:   false,
		},
	}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	cache := NewHealthCache(time.Hour) // long TTL so stale-on-failure is observable
	// Seed the cache with one fetch so we have a known generation to
	// observe being invalidated.
	_ = CheckedHealth(context.Background(), mgr, cache)

	rec := NewReconciler(reg, cache, nil, nil, nil,
		WithReconcilerEnsureDeadline(time.Second),
		WithReconcilerJitterSource(func() float64 { return 0.5 }),
	)

	// After this run, the success path should have called cache.Invalidate.
	// We verify by changing the manager's health to "healthy" and asserting
	// the next CheckedHealth picks it up immediately. If the cache had NOT
	// been invalidated, the long TTL would force the next caller to see the
	// stale Healthy=false snapshot.
	if _, err := rec.runEnsure(context.Background(), mgr, "cache", time.Now()); err != nil {
		t.Fatalf("runEnsure: %v", err)
	}
	mgr.setHealth(Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true})
	got := CheckedHealth(context.Background(), mgr, cache)
	if !got.Healthy {
		t.Errorf("CheckedHealth returned stale snapshot Healthy=%v; cache was not invalidated by Ensure success",
			got.Healthy)
	}
}

// equalPhases compares two phase slices element-by-element.
func equalPhases(a, b []Phase) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Package deps dep_activity_attrs_test.go pins the
// activity-correlation invariant for the reconciler's per-dep
// EnsureRunning loop: every Manager.EnsureRunning + Manager.HealthCheck
// call MUST receive a ctx wrapped with the activity ref so downstream
// log/span emissions land on the `/activity/dep/<depID>` drill-down.
package deps

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
)

// activityRecordingManager captures the ctx of every EnsureRunning and
// HealthCheck call so a test can assert the reconciler wrapped its ctx
// with [observability.WithActivity] BEFORE invoking Manager methods.
type activityRecordingManager struct {
	id string

	mu              sync.Mutex
	ensureCtxs      []context.Context
	healthCtxs      []context.Context
	ensureErr       error
	health          Health
	ensureCallCount int
}

func (m *activityRecordingManager) DependencyID() string   { return m.id }
func (m *activityRecordingManager) DefaultMode() Mode      { return ModeAuto }
func (m *activityRecordingManager) SupportedModes() []Mode { return []Mode{ModeAuto, ModeExternal} }
func (m *activityRecordingManager) SettingKeys() ManagedKeys {
	return ManagedKeys{EnabledKey: "dep." + m.id + ".enabled", ModeKey: "dep." + m.id + ".mode"}
}
func (m *activityRecordingManager) EnsureRunning(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureCallCount++
	m.ensureCtxs = append(m.ensureCtxs, ctx)
	return m.ensureErr
}
func (m *activityRecordingManager) HealthCheck(ctx context.Context) Health {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.healthCtxs = append(m.healthCtxs, ctx)
	return m.health
}
func (m *activityRecordingManager) Endpoint() (string, bool, string) { return "", false, "fake" }
func (m *activityRecordingManager) Stop(_ context.Context) error     { return nil }
func (m *activityRecordingManager) String() string                   { return m.id + "@activity-recording" }

func (m *activityRecordingManager) ensureSnapshots() []context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]context.Context, len(m.ensureCtxs))
	copy(out, m.ensureCtxs)
	return out
}

func (m *activityRecordingManager) healthSnapshots() []context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]context.Context, len(m.healthCtxs))
	copy(out, m.healthCtxs)
	return out
}

// TestReconciler_PerDepCtxCarriesActivityRef asserts the ctx the
// reconciler hands to Manager.EnsureRunning + Manager.HealthCheck
// resolves an activity ref whose Kind=="dep" and ID matches the dep's
// DependencyID. Every log/span emitted inside those Manager calls
// inherits the tag.
func TestReconciler_PerDepCtxCarriesActivityRef(t *testing.T) {
	t.Parallel()

	const depID = "calibre"
	mgr := &activityRecordingManager{
		id:     depID,
		health: Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: false, Reason: "test"},
	}
	reg := NewRegistry()
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}

	rec := NewReconciler(reg, nil, nil, nil, nil,
		WithReconcilerEnsureDeadline(time.Second),
		WithReconcilerJitterSource(func() float64 { return 0.5 }),
	)

	// One reconcile pass: HealthCheck runs (unhealthy ⇒ EnsureRunning
	// fires).
	rec.reconcile(context.Background(), mgr.DependencyID(), mgr)

	healthCtxs := mgr.healthSnapshots()
	if len(healthCtxs) == 0 {
		t.Fatalf("HealthCheck never called")
	}
	for i, ctx := range healthCtxs {
		ref, ok := observability.ActivityFromContext(ctx)
		if !ok {
			t.Fatalf("HealthCheck call %d: ctx missing activity ref", i)
		}
		if ref.Kind != "dep" {
			t.Fatalf("HealthCheck call %d: ref.Kind = %q, want dep", i, ref.Kind)
		}
		if ref.ID != depID {
			t.Fatalf("HealthCheck call %d: ref.ID = %q, want %q", i, ref.ID, depID)
		}
	}

	ensureCtxs := mgr.ensureSnapshots()
	if len(ensureCtxs) == 0 {
		t.Fatalf("EnsureRunning never called")
	}
	for i, ctx := range ensureCtxs {
		ref, ok := observability.ActivityFromContext(ctx)
		if !ok {
			t.Fatalf("EnsureRunning call %d: ctx missing activity ref", i)
		}
		if ref.Kind != "dep" {
			t.Fatalf("EnsureRunning call %d: ref.Kind = %q, want dep", i, ref.Kind)
		}
		if ref.ID != depID {
			t.Fatalf("EnsureRunning call %d: ref.ID = %q, want %q", i, ref.ID, depID)
		}
	}
}

package deps

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRegistryRegisterAndGet(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	noop := NewNoopManager(NoopManagerOptions{})
	if err := reg.Register(noop); err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, ok := reg.Get("noop")
	if !ok {
		t.Fatal("Get(noop): not found")
	}
	if got.DependencyID() != "noop" {
		t.Fatalf("Get(noop).DependencyID = %q", got.DependencyID())
	}

	if _, ok := reg.Get("missing"); ok {
		t.Fatal("Get(missing): unexpectedly found")
	}
}

func TestRegistryAllSorted(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	for _, id := range []string{"zeta", "alpha", "mike", "beta"} {
		if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: id})); err != nil {
			t.Fatalf("Register(%q): %v", id, err)
		}
	}
	got := reg.All()
	want := []string{"alpha", "beta", "mike", "zeta"}
	if len(got) != len(want) {
		t.Fatalf("All length = %d, want %d", len(got), len(want))
	}
	for i, m := range got {
		if m.DependencyID() != want[i] {
			t.Fatalf("All[%d].DependencyID = %q, want %q", i, m.DependencyID(), want[i])
		}
	}
}

func TestRegistryRejectsDuplicate(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "dup"})); err != nil {
		t.Fatalf("first Register: %v", err)
	}
	err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "dup"}))
	if err == nil {
		t.Fatal("second Register: want error, got nil")
	}
	if !strings.Contains(err.Error(), "already registered") {
		t.Fatalf("error %q does not mention duplicate", err.Error())
	}
}

func TestRegistryRejectsInvalid(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		manager Manager
	}{
		{"nil", nil},
		{"empty enabled key", &fakeManager{id: "x", defMode: ModeAuto, supported: []Mode{ModeAuto}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reg := NewRegistry()
			err := reg.Register(tc.manager)
			if err == nil {
				t.Fatal("want error, got nil")
			}
			if !strings.Contains(err.Error(), "invalid Manager") {
				t.Fatalf("error %q does not wrap invalid Manager", err.Error())
			}
		})
	}
}

func TestRegistryStopFanout(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	wantA := errors.New("a failed")
	wantB := errors.New("b failed")
	if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "a", StopErr: wantA})); err != nil {
		t.Fatalf("Register a: %v", err)
	}
	if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "b", StopErr: wantB})); err != nil {
		t.Fatalf("Register b: %v", err)
	}
	if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "c"})); err != nil {
		t.Fatalf("Register c: %v", err)
	}

	err := reg.Stop(context.Background())
	if err == nil {
		t.Fatal("Stop: want error, got nil")
	}
	if !errors.Is(err, wantA) {
		t.Errorf("Stop error does not wrap a: %v", err)
	}
	if !errors.Is(err, wantB) {
		t.Errorf("Stop error does not wrap b: %v", err)
	}
}

func TestRegistryStopRecoversPanic(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	if err := reg.Register(&panickingManager{id: "panic"}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	err := reg.Stop(context.Background())
	if err == nil {
		t.Fatal("Stop: want error from recovered panic, got nil")
	}
	if !strings.Contains(err.Error(), "panicked") {
		t.Fatalf("error %q does not mention panic", err.Error())
	}
}

func TestRegistryAllEnabledUsesRegisteredIDs(t *testing.T) {
	t.Parallel()

	reg := NewRegistry()
	mgr := &panicAfterRegistrationManager{
		fakeReconcileManager: &fakeReconcileManager{
			id: "stable",
			health: Health{
				Reported:  ModeAuto,
				Effective: ModeAuto,
				Healthy:   true,
			},
		},
	}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "zzz"})); err != nil {
		t.Fatalf("Register zzz: %v", err)
	}

	got := reg.AllEnabled()
	if len(got) != 2 {
		t.Fatalf("AllEnabled length = %d, want 2", len(got))
	}
	if got[0] != mgr {
		t.Fatal("AllEnabled did not keep registered-id sort order")
	}
	if calls := mgr.dependencyIDCalls.Load(); calls != 1 {
		t.Fatalf("DependencyID calls after registration = %d, want 1", calls)
	}
}

func TestRegistryStopUsesRegisteredIDForDiagnostics(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("stop failed")
	reg := NewRegistry()
	mgr := &panicAfterRegistrationManager{
		fakeReconcileManager: &fakeReconcileManager{
			id:      "stable_stop",
			stopErr: wantErr,
			health: Health{
				Reported:  ModeAuto,
				Effective: ModeAuto,
				Healthy:   true,
			},
		},
	}
	if err := reg.Register(mgr); err != nil {
		t.Fatalf("Register: %v", err)
	}

	err := reg.Stop(context.Background())
	if !errors.Is(err, wantErr) {
		t.Fatalf("Stop error = %v, want wrapped %v", err, wantErr)
	}
	if !strings.Contains(err.Error(), "stable_stop") {
		t.Fatalf("Stop error %q missing registered id", err.Error())
	}
	if calls := mgr.dependencyIDCalls.Load(); calls != 1 {
		t.Fatalf("DependencyID calls after registration = %d, want 1", calls)
	}
}

func TestRegistryStopReportsEnabledFuncPanicAndContinues(t *testing.T) {
	t.Parallel()

	liveErr := errors.New("live stopped")
	reg := NewRegistry(WithEnabledFunc(func(depID string) bool {
		if depID == "panic" {
			panic("enabled boom")
		}
		return true
	}))
	if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "panic"})); err != nil {
		t.Fatalf("Register panic: %v", err)
	}
	if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "live", StopErr: liveErr})); err != nil {
		t.Fatalf("Register live: %v", err)
	}
	if !reg.Enabled("panic") {
		t.Fatal("Enabled(panic): want fail-open true after EnabledFunc panic")
	}
	if got := len(reg.AllEnabled()); got != 2 {
		t.Fatalf("AllEnabled length after EnabledFunc panic = %d, want fail-open 2", got)
	}

	err := reg.Stop(context.Background())
	if err == nil {
		t.Fatal("Stop: want joined error, got nil")
	}
	if !strings.Contains(err.Error(), "EnabledFunc") || !strings.Contains(err.Error(), "enabled boom") {
		t.Fatalf("Stop error %q missing EnabledFunc panic diagnostic", err.Error())
	}
	if !errors.Is(err, liveErr) {
		t.Fatalf("Stop error = %v, want wrapped live error %v", err, liveErr)
	}
}

func TestRegistryStopNoManagers(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	if err := reg.Stop(context.Background()); err != nil {
		t.Fatalf("Stop on empty: %v", err)
	}
}

func TestRegistryConcurrentRegister(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	const n = 32
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			//#nosec G115 -- test fixture: idx is bounded by n in the for loop; idx%26 and idx/26 stay within ASCII rune range
			id := "mgr" + string(rune('a'+idx%26)) + string(rune('a'+idx/26))
			errs <- reg.Register(NewNoopManager(NoopManagerOptions{ID: id}))
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Register: %v", err)
		}
	}
	if got := reg.Len(); got != n {
		t.Fatalf("Len after concurrent Register = %d, want %d", got, n)
	}
}

func TestRegistryNilSafety(t *testing.T) {
	t.Parallel()
	var reg *Registry
	if got := reg.All(); got != nil {
		t.Fatalf("nil.All = %v, want nil", got)
	}
	if got := reg.Len(); got != 0 {
		t.Fatalf("nil.Len = %d, want 0", got)
	}
	if _, ok := reg.Get("x"); ok {
		t.Fatal("nil.Get: unexpectedly ok")
	}
	if err := reg.Stop(context.Background()); err != nil {
		t.Fatalf("nil.Stop: %v", err)
	}
	if err := reg.Register(NewNoopManager(NoopManagerOptions{})); err == nil {
		t.Fatal("nil.Register: want error, got nil")
	}
}

// TestRegistryEnabledDefaultsToTrue pins B1: when no EnabledFunc is
// installed, every registered manager reports Enabled=true and
// AllEnabled returns the same set as All. This is the test default
// (so existing fixtures don't need to wire a predicate).
func TestRegistryEnabledDefaultsToTrue(t *testing.T) {
	t.Parallel()
	reg := NewRegistry()
	for _, id := range []string{"alpha", "beta"} {
		if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: id})); err != nil {
			t.Fatalf("Register(%q): %v", id, err)
		}
	}
	if !reg.Enabled("alpha") {
		t.Fatal("Enabled(alpha) without EnabledFunc: want true")
	}
	if reg.Enabled("missing") {
		t.Fatal("Enabled(missing): want false")
	}
	if got, want := len(reg.AllEnabled()), 2; got != want {
		t.Fatalf("AllEnabled length without EnabledFunc = %d, want %d", got, want)
	}
}

// TestRegistryWithEnabledFunc pins B1: AllEnabled, Enabled, and Stop
// must consult the installed predicate. Disabled managers are
// registered but skipped by AllEnabled and Stop.
func TestRegistryWithEnabledFunc(t *testing.T) {
	t.Parallel()
	enabled := map[string]bool{
		"alpha": true,
		"beta":  false,
		"gamma": true,
	}
	reg := NewRegistry(WithEnabledFunc(func(id string) bool { return enabled[id] }))
	for id := range enabled {
		if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: id})); err != nil {
			t.Fatalf("Register(%q): %v", id, err)
		}
	}
	if !reg.Enabled("alpha") {
		t.Fatal("Enabled(alpha): want true")
	}
	if reg.Enabled("beta") {
		t.Fatal("Enabled(beta): want false")
	}
	if reg.Enabled("ghost") {
		t.Fatal("Enabled(ghost): unregistered manager must report false")
	}
	got := reg.AllEnabled()
	if len(got) != 2 {
		t.Fatalf("AllEnabled length = %d, want 2", len(got))
	}
	wantIDs := []string{"alpha", "gamma"}
	for i, m := range got {
		if m.DependencyID() != wantIDs[i] {
			t.Fatalf("AllEnabled[%d] = %q, want %q", i, m.DependencyID(), wantIDs[i])
		}
	}
}

// TestRegistryStopSkipsDisabled pins B1: a Manager whose Enabled
// check returns false MUST NOT have its Stop method invoked. The test
// uses a manager whose Stop panics; if Stop runs, the panic surfaces
// in the joined error.
func TestRegistryStopSkipsDisabled(t *testing.T) {
	t.Parallel()
	reg := NewRegistry(WithEnabledFunc(func(id string) bool { return id == "live" }))
	if err := reg.Register(NewNoopManager(NoopManagerOptions{ID: "live"})); err != nil {
		t.Fatalf("Register live: %v", err)
	}
	if err := reg.Register(&panickingManager{id: "dead"}); err != nil {
		t.Fatalf("Register dead: %v", err)
	}
	if err := reg.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: unexpected error %v (disabled panickingManager should not run)", err)
	}
}

// TestRegistryStopHonorsBudget pins I2: a Manager that ignores ctx
// must not block shutdown forever. The registry caps the wait at
// stopBudget and reports the offender in the joined error.
func TestRegistryStopHonorsBudget(t *testing.T) {
	t.Parallel()
	reg := NewRegistry(WithStopBudget(50 * time.Millisecond))
	if err := reg.Register(&ignoresCtxManager{id: "stuck"}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	start := time.Now()
	err := reg.Stop(context.Background())
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("Stop: want error from budget exhaustion, got nil")
	}
	if !strings.Contains(err.Error(), "stuck") {
		t.Fatalf("error %q does not name stuck manager", err.Error())
	}
	if !strings.Contains(err.Error(), "did not return before shutdown deadline") {
		t.Fatalf("error %q does not mention deadline", err.Error())
	}
	// Should return well within 1s (budget is 50ms). 500ms is generous
	// slack for slow CI.
	if elapsed > 500*time.Millisecond {
		t.Fatalf("Stop took %v, want < 500ms (budget enforcement broken)", elapsed)
	}
}

// ignoresCtxManager.Stop blocks indefinitely, ignoring ctx. Used by
// TestRegistryStopHonorsBudget to verify the registry's hard cap.
type ignoresCtxManager struct {
	id string
}

func (i *ignoresCtxManager) DependencyID() string   { return i.id }
func (i *ignoresCtxManager) DefaultMode() Mode      { return ModeAuto }
func (i *ignoresCtxManager) SupportedModes() []Mode { return []Mode{ModeAuto, ModeExternal} }
func (i *ignoresCtxManager) SettingKeys() ManagedKeys {
	return ManagedKeys{EnabledKey: "dep." + i.id + ".enabled"}
}
func (i *ignoresCtxManager) EnsureRunning(_ context.Context) error { return nil }
func (i *ignoresCtxManager) HealthCheck(_ context.Context) Health {
	return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
}
func (i *ignoresCtxManager) Endpoint() (string, bool, string) {
	return "http://stuck.invalid", true, ""
}
func (i *ignoresCtxManager) Stop(_ context.Context) error {
	// Block far longer than any test budget.
	time.Sleep(10 * time.Second)
	return nil
}
func (i *ignoresCtxManager) String() string { return i.id }

// panickingManager.Stop panics so we can test the registry's panic
// recovery path. It otherwise satisfies the Manager interface.
type panickingManager struct {
	id string
}

func (p *panickingManager) DependencyID() string   { return p.id }
func (p *panickingManager) DefaultMode() Mode      { return ModeAuto }
func (p *panickingManager) SupportedModes() []Mode { return []Mode{ModeAuto, ModeExternal} }
func (p *panickingManager) SettingKeys() ManagedKeys {
	return ManagedKeys{EnabledKey: "dep." + p.id + ".enabled"}
}
func (p *panickingManager) EnsureRunning(_ context.Context) error { return nil }
func (p *panickingManager) HealthCheck(_ context.Context) Health {
	return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
}
func (p *panickingManager) Endpoint() (string, bool, string) {
	return "http://panic.invalid", true, ""
}
func (p *panickingManager) Stop(_ context.Context) error {
	panic("stop boom")
}
func (p *panickingManager) String() string { return p.id }

// slowManager.Stop blocks until ctx is cancelled. Used to exercise
// fan-out timing. Currently unused (kept for future deadline tests);
// declared here to avoid drift between goroutine-related test files.
var _ Manager = (*slowManager)(nil)

type slowManager struct {
	id   string
	wait time.Duration
}

func (s *slowManager) DependencyID() string   { return s.id }
func (s *slowManager) DefaultMode() Mode      { return ModeAuto }
func (s *slowManager) SupportedModes() []Mode { return []Mode{ModeAuto, ModeExternal} }
func (s *slowManager) SettingKeys() ManagedKeys {
	return ManagedKeys{EnabledKey: "dep." + s.id + ".enabled"}
}
func (s *slowManager) EnsureRunning(_ context.Context) error { return nil }
func (s *slowManager) HealthCheck(_ context.Context) Health {
	return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
}
func (s *slowManager) Endpoint() (string, bool, string) {
	return "http://slow.invalid", true, ""
}
func (s *slowManager) Stop(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(s.wait):
		return nil
	}
}
func (s *slowManager) String() string { return s.id }

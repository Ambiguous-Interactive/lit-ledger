package services

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

type fakeOIDCPurger struct {
	mu     sync.Mutex
	calls  int
	before models.UnixTime
	ret    int64
	err    error
	panic  bool
}

func (f *fakeOIDCPurger) DeleteExpired(_ context.Context, before models.UnixTime) (int64, error) {
	f.mu.Lock()
	f.calls++
	f.before = before
	f.mu.Unlock()
	if f.panic {
		panic("oidc purger boom")
	}
	return f.ret, f.err
}

func (f *fakeOIDCPurger) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type fakeCutoffPurger struct {
	mu     sync.Mutex
	calls  int
	cutoff models.UnixTime
	ret    int64
	err    error
	panic  bool
}

func (f *fakeCutoffPurger) DeleteTerminalBefore(_ context.Context, cutoff models.UnixTime) (int64, error) {
	f.mu.Lock()
	f.calls++
	f.cutoff = cutoff
	f.mu.Unlock()
	if f.panic {
		panic("cutoff purger boom")
	}
	return f.ret, f.err
}

func (f *fakeCutoffPurger) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeCutoffPurger) lastCutoff() models.UnixTime {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cutoff
}

func TestIdentityCleanupServiceSweepCutoffs(t *testing.T) {
	t.Parallel()

	now := models.FromUnixMilli(10_000_000_000_000)
	oidc := &fakeOIDCPurger{}
	sessions := &fakeCutoffPurger{}
	invitations := &fakeCutoffPurger{}
	cfg := IdentityCleanupConfig{
		Interval:            time.Hour,
		SessionRetention:    48 * time.Hour,
		InvitationRetention: 72 * time.Hour,
	}
	svc := NewIdentityCleanupService(oidc, sessions, invitations, cfg)
	svc.now = func() models.UnixTime { return now }

	svc.sweep(context.Background())

	if oidc.callCount() != 1 || sessions.callCount() != 1 || invitations.callCount() != 1 {
		t.Fatalf("call counts oidc=%d sessions=%d invitations=%d, want 1 each",
			oidc.callCount(), sessions.callCount(), invitations.callCount())
	}
	if !oidc.before.Time.Equal(now.Time) {
		t.Fatalf("oidc cutoff = %v, want now %v", oidc.before.Time, now.Time)
	}
	wantSession := now.Time.Add(-cfg.SessionRetention)
	if !sessions.lastCutoff().Time.Equal(wantSession) {
		t.Fatalf("session cutoff = %v, want now-retention %v", sessions.lastCutoff().Time, wantSession)
	}
	wantInvitation := now.Time.Add(-cfg.InvitationRetention)
	if !invitations.lastCutoff().Time.Equal(wantInvitation) {
		t.Fatalf("invitation cutoff = %v, want now-retention %v", invitations.lastCutoff().Time, wantInvitation)
	}
}

func TestIdentityCleanupServiceSweepErrorIsolation(t *testing.T) {
	t.Parallel()

	oidc := &fakeOIDCPurger{err: errors.New("oidc purge failed")}
	sessions := &fakeCutoffPurger{}
	invitations := &fakeCutoffPurger{}
	svc := NewIdentityCleanupService(oidc, sessions, invitations, IdentityCleanupConfig{})

	svc.sweep(context.Background())

	// A failing first purge must not block the others.
	if oidc.callCount() != 1 || sessions.callCount() != 1 || invitations.callCount() != 1 {
		t.Fatalf("call counts oidc=%d sessions=%d invitations=%d, want 1 each despite oidc error",
			oidc.callCount(), sessions.callCount(), invitations.callCount())
	}
}

func TestIdentityCleanupServiceSweepPanicRecovered(t *testing.T) {
	t.Parallel()

	oidc := &fakeOIDCPurger{panic: true}
	sessions := &fakeCutoffPurger{}
	invitations := &fakeCutoffPurger{}
	svc := NewIdentityCleanupService(oidc, sessions, invitations, IdentityCleanupConfig{})

	// A panicking purge must be recovered and must not abort the remaining
	// purges or crash the test.
	svc.sweep(context.Background())

	if sessions.callCount() != 1 || invitations.callCount() != 1 {
		t.Fatalf("call counts sessions=%d invitations=%d, want 1 each despite oidc panic",
			sessions.callCount(), invitations.callCount())
	}
}

func TestIdentityCleanupServiceRunContinuesAfterSweepSetupPanic(t *testing.T) {
	t.Parallel()

	oidc := &fakeOIDCPurger{}
	svc := NewIdentityCleanupService(oidc, &fakeCutoffPurger{}, &fakeCutoffPurger{},
		IdentityCleanupConfig{Interval: 10 * time.Millisecond})

	var nowCalls atomic.Int32
	svc.now = func() models.UnixTime {
		if nowCalls.Add(1) == 1 {
			panic("clock boom")
		}
		return models.Now()
	}

	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop(context.Background()) })

	waitForCondition(t, func() bool {
		return nowCalls.Load() >= 2 && oidc.callCount() >= 1
	})

	if err := svc.Stop(context.Background()); err != nil {
		t.Fatalf("Stop returned error: %v", err)
	}
}

func TestIdentityCleanupServiceStartStop(t *testing.T) {
	t.Parallel()

	oidc := &fakeOIDCPurger{}
	sessions := &fakeCutoffPurger{}
	invitations := &fakeCutoffPurger{}
	svc := NewIdentityCleanupService(oidc, sessions, invitations, IdentityCleanupConfig{Interval: time.Hour})

	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	// Double Start is guarded (no-op).
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("second Start returned error: %v", err)
	}

	// The initial immediate sweep should have run.
	waitForCondition(t, func() bool { return oidc.callCount() >= 1 })

	if err := svc.Stop(context.Background()); err != nil {
		t.Fatalf("Stop returned error: %v", err)
	}
	// Idempotent Stop.
	if err := svc.Stop(context.Background()); err != nil {
		t.Fatalf("second Stop returned error: %v", err)
	}
}

func TestIdentityCleanupServiceStopBeforeStart(t *testing.T) {
	t.Parallel()

	svc := NewIdentityCleanupService(&fakeOIDCPurger{}, &fakeCutoffPurger{}, &fakeCutoffPurger{}, IdentityCleanupConfig{})
	if err := svc.Stop(context.Background()); err != nil {
		t.Fatalf("Stop before Start = %v, want nil (no-op)", err)
	}
}

// blockingOIDCPurger blocks inside DeleteExpired until release is closed, so a
// test can pin the sweeper goroutine mid-sweep and assert Stop honors its
// context deadline instead of waiting unbounded for the goroutine to drain.
type blockingOIDCPurger struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (b *blockingOIDCPurger) DeleteExpired(_ context.Context, _ models.UnixTime) (int64, error) {
	b.once.Do(func() { close(b.entered) })
	<-b.release
	return 0, nil
}

func TestIdentityCleanupServiceStopHonorsContext(t *testing.T) {
	t.Parallel()

	purger := &blockingOIDCPurger{entered: make(chan struct{}), release: make(chan struct{})}
	svc := NewIdentityCleanupService(purger, &fakeCutoffPurger{}, &fakeCutoffPurger{}, IdentityCleanupConfig{Interval: time.Hour})

	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	// Ensure the sweeper goroutine is pinned inside the (blocking) purge so
	// doneCh cannot close before Stop's context is observed.
	<-purger.entered

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := svc.Stop(ctx); err != context.Canceled {
		t.Fatalf("Stop(cancelled ctx) = %v, want context.Canceled", err)
	}

	// Release the goroutine so the test does not leak it.
	close(purger.release)
}

// ctxCapturingPurger records the context passed to DeleteExpired so a test can
// assert both value propagation (the sentinel survives) and cancellation
// immunity (the captured ctx's Err() stays nil after the parent is cancelled).
type ctxCapturingPurger struct {
	mu       sync.Mutex
	calls    int
	captured context.Context
}

func (f *ctxCapturingPurger) DeleteExpired(ctx context.Context, _ models.UnixTime) (int64, error) {
	f.mu.Lock()
	f.calls++
	f.captured = ctx
	f.mu.Unlock()
	return 0, nil
}

func (f *ctxCapturingPurger) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *ctxCapturingPurger) capturedCtx() context.Context {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.captured
}

type cleanupCtxKey struct{}

// TestIdentityCleanupServiceStartPropagatesContextValuesNotCancellation
// locks rule 41's detachedWorkerContext semantics for the sweeper: the worker
// root carries the lifecycle ctx's VALUES (so observability context
// propagates) but is immune to its CANCELLATION (so SIGTERM-driven cancel of
// the lifecycle ctx never tears the worker down — Stop() is the terminator).
func TestIdentityCleanupServiceStartPropagatesContextValuesNotCancellation(t *testing.T) {
	t.Parallel()

	oidc := &ctxCapturingPurger{}
	svc := NewIdentityCleanupService(oidc, &fakeCutoffPurger{}, &fakeCutoffPurger{},
		IdentityCleanupConfig{Interval: 10 * time.Millisecond})

	const sentinel = "value-propagated"
	parent, cancelParent := context.WithCancel(context.WithValue(context.Background(), cleanupCtxKey{}, sentinel))
	t.Cleanup(cancelParent)

	if err := svc.Start(parent); err != nil {
		t.Fatalf("Start returned error: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop(context.Background()) })

	// Wait for the initial sweep to record a captured context.
	waitForCondition(t, func() bool { return oidc.callCount() >= 1 })

	swept := oidc.capturedCtx()
	if swept == nil {
		t.Fatal("sweeper did not capture a context")
	}
	// VALUE propagation: the sentinel set on the parent reaches the sweep ctx.
	if got, _ := swept.Value(cleanupCtxKey{}).(string); got != sentinel {
		t.Fatalf("captured ctx sentinel = %q, want %q (value propagation broken)", got, sentinel)
	}

	callsBeforeCancel := oidc.callCount()

	// Cancel the parent: the worker must NOT be torn down by this — the
	// detached worker root is immune to parent cancellation.
	cancelParent()

	// The captured worker ctx's Err() stays nil even after the parent cancels.
	if err := oidc.capturedCtx().Err(); err != nil {
		t.Fatalf("captured worker ctx Err() = %v after parent cancel, want nil (cancellation immunity broken)", err)
	}
	// A subsequent tick still occurs after the parent was cancelled.
	waitForCondition(t, func() bool { return oidc.callCount() > callsBeforeCancel })

	// Stop() is the sole terminator and shuts down cleanly.
	if err := svc.Stop(context.Background()); err != nil {
		t.Fatalf("Stop returned error: %v", err)
	}
}

func waitForCondition(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met within deadline")
}

package deps

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHealthCacheHit(t *testing.T) {
	t.Parallel()
	cache := newHealthCache(5 * time.Second)
	var calls int32
	fetch := func(_ context.Context) Health {
		atomic.AddInt32(&calls, 1)
		return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
	}
	first := cache.getOrFetch(context.Background(), "a", fetch)
	second := cache.getOrFetch(context.Background(), "a", fetch)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("fetch calls = %d, want 1", got)
	}
	if first.CheckedAt.IsZero() {
		t.Fatal("first.CheckedAt is zero")
	}
	if !second.CheckedAt.Equal(first.CheckedAt) {
		t.Fatalf("CheckedAt drifted between hits: first=%v second=%v", first.CheckedAt, second.CheckedAt)
	}
}

func TestHealthCacheMissDifferentKeys(t *testing.T) {
	t.Parallel()
	cache := newHealthCache(5 * time.Second)
	var calls int32
	fetch := func(_ context.Context) Health {
		atomic.AddInt32(&calls, 1)
		return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
	}
	cache.getOrFetch(context.Background(), "a", fetch)
	cache.getOrFetch(context.Background(), "b", fetch)
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("fetch calls = %d, want 2 (different keys)", got)
	}
}

func TestHealthCacheExpiry(t *testing.T) {
	t.Parallel()
	cache := newHealthCache(100 * time.Millisecond)
	var nowVal atomic.Int64
	cache.now = func() time.Time { return time.Unix(0, nowVal.Load()) }
	nowVal.Store(int64(time.Second))

	var calls int32
	fetch := func(_ context.Context) Health {
		atomic.AddInt32(&calls, 1)
		return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
	}
	cache.getOrFetch(context.Background(), "a", fetch)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("after first fetch calls = %d, want 1", got)
	}

	nowVal.Store(int64(time.Second + 50*time.Millisecond))
	cache.getOrFetch(context.Background(), "a", fetch)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("within TTL: calls = %d, want 1", got)
	}

	nowVal.Store(int64(time.Second + 200*time.Millisecond))
	cache.getOrFetch(context.Background(), "a", fetch)
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("past TTL: calls = %d, want 2", got)
	}
}

func TestHealthCacheInvalidate(t *testing.T) {
	t.Parallel()
	cache := newHealthCache(5 * time.Second)
	var calls int32
	fetch := func(_ context.Context) Health {
		atomic.AddInt32(&calls, 1)
		return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
	}
	cache.getOrFetch(context.Background(), "a", fetch)
	cache.invalidate("a")
	cache.getOrFetch(context.Background(), "a", fetch)
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("after invalidate: calls = %d, want 2", got)
	}

	cache.getOrFetch(context.Background(), "b", fetch)
	cache.invalidateAll()
	cache.getOrFetch(context.Background(), "a", fetch)
	cache.getOrFetch(context.Background(), "b", fetch)
	if got := atomic.LoadInt32(&calls); got != 5 {
		t.Fatalf("after invalidateAll: calls = %d, want 5", got)
	}
}

func TestHealthCacheConcurrent(t *testing.T) {
	t.Parallel()
	cache := newHealthCache(time.Second)
	var calls int32
	// gate makes every concurrent caller wait inside the singleflight
	// callback, so all N goroutines reach Do() before the first fetch
	// completes. Without the gate, on a fast machine the first call
	// might finish, populate the cache, and let subsequent callers hit
	// the cache instead of the singleflight — masking a regression where
	// singleflight is removed.
	gate := make(chan struct{})
	fetch := func(_ context.Context) Health {
		atomic.AddInt32(&calls, 1)
		<-gate
		return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
	}

	const n = 50
	var wg sync.WaitGroup
	results := make(chan Health, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- cache.getOrFetch(context.Background(), "shared", fetch)
		}()
	}
	// Give every goroutine time to reach singleflight.Do before
	// releasing the gate. Without this, a slow scheduler could let
	// goroutines arrive serially after the cache is already populated.
	time.Sleep(20 * time.Millisecond)
	close(gate)
	wg.Wait()
	close(results)

	got := atomic.LoadInt32(&calls)
	// I1: singleflight coalesces concurrent cold-cache callers. Exactly
	// one fetch MUST run no matter how many goroutines race.
	if got != 1 {
		t.Fatalf("calls = %d, want exactly 1 (singleflight failed)", got)
	}
	// All N callers must observe the same Health result.
	first := <-results
	for r := range results {
		if r != first {
			t.Fatalf("singleflight broadcast mismatch: %+v vs %+v", r, first)
		}
	}
}

// TestHealthCachePanicRecovered pins B3: a panicking HealthCheck must
// NOT crash the cache. The recovered panic surfaces as Healthy=false
// with a Reason that names the panic value.
func TestHealthCachePanicRecovered(t *testing.T) {
	t.Parallel()
	cache := newHealthCache(time.Second)
	got := cache.getOrFetch(context.Background(), "boom", func(_ context.Context) Health {
		panic("kaboom")
	})
	if got.Healthy {
		t.Fatal("Healthy = true after panic, want false")
	}
	if !strings.Contains(got.Reason, "kaboom") {
		t.Fatalf("Reason %q does not contain panic value", got.Reason)
	}
	if !strings.Contains(got.Reason, "panicked") {
		t.Fatalf("Reason %q does not mention panic", got.Reason)
	}
	if got.CheckedAt.IsZero() {
		t.Fatal("CheckedAt is zero on panic; cache must still stamp")
	}
}

func TestHealthCacheOnChangePanicDoesNotEscape(t *testing.T) {
	t.Parallel()

	cache := newHealthCache(time.Second)
	cache.onChange = func(string, bool, Health, Health) {
		panic("onChange boom")
	}
	var recovered any
	var stack []byte
	cache.onChangePanic = func(_ string, rec any, gotStack []byte) {
		recovered = rec
		stack = gotStack
	}
	var calls int32
	got := cache.getOrFetch(context.Background(), "boom", func(_ context.Context) Health {
		atomic.AddInt32(&calls, 1)
		return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
	})
	if !got.Healthy {
		t.Fatalf("Health after onChange panic = %+v, want healthy fetch result", got)
	}

	again := cache.getOrFetch(context.Background(), "boom", func(_ context.Context) Health {
		atomic.AddInt32(&calls, 1)
		return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: false}
	})
	if !again.Healthy {
		t.Fatalf("cached Health after onChange panic = %+v, want original healthy result", again)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("fetch calls = %d, want 1", got)
	}
	if recovered != "onChange boom" {
		t.Fatalf("recovered panic = %#v, want onChange boom", recovered)
	}
	if !strings.Contains(string(stack), "callHealthChangeHook") {
		t.Fatalf("stack missing callHealthChangeHook frame: %s", stack)
	}
}

// TestCheckedHealthRecoversManagerPanic pins B3 at the public seam: a
// Manager whose HealthCheck panics is reported as Healthy=false with
// the panic value in Reason.
func TestCheckedHealthRecoversManagerPanic(t *testing.T) {
	t.Parallel()
	m := NewNoopManager(NoopManagerOptions{ID: "panicker", HealthCheckPanic: "explode"})
	// nil cache exercises the public-seam path.
	got := CheckedHealth(context.Background(), m, nil)
	if got.Healthy {
		t.Fatal("Healthy = true after panic, want false")
	}
	if !strings.Contains(got.Reason, "explode") {
		t.Fatalf("Reason %q does not contain panic value", got.Reason)
	}
	// And again with a cache, so the cache path's recover is exercised.
	cache := NewHealthCache(time.Second)
	got = CheckedHealth(context.Background(), m, cache)
	if got.Healthy {
		t.Fatal("Healthy = true after panic (cached path), want false")
	}
	if !strings.Contains(got.Reason, "explode") {
		t.Fatalf("Reason %q does not contain panic value (cached path)", got.Reason)
	}
}

func TestCheckedHealthRecoversDependencyIDPanicWithCache(t *testing.T) {
	t.Parallel()

	cache := NewHealthCache(time.Second)
	got := CheckedHealth(context.Background(), panickingDependencyIDManager{}, cache)
	if got.Healthy {
		t.Fatal("Healthy = true after DependencyID panic, want false")
	}
	if !strings.Contains(got.Reason, "DependencyID panicked") {
		t.Fatalf("Reason %q does not mention DependencyID panic", got.Reason)
	}
	if got.CheckedAt.IsZero() {
		t.Fatal("CheckedAt is zero on DependencyID panic")
	}
}

func TestHealthCacheTTLZeroDefault(t *testing.T) {
	t.Parallel()
	cache := newHealthCache(0)
	if cache.ttl != defaultHealthTTL {
		t.Fatalf("ttl = %v, want default %v", cache.ttl, defaultHealthTTL)
	}
}

func TestHealthCacheFetchIgnoresCallerCancellation(t *testing.T) {
	t.Parallel()

	cache := newHealthCache(time.Second)

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	var calls int32
	fetch := func(ctx context.Context) Health {
		atomic.AddInt32(&calls, 1)
		if err := ctx.Err(); err != nil {
			return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: false, Reason: err.Error()}
		}
		return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
	}

	first := cache.getOrFetch(canceledCtx, "shared", fetch)
	if !first.Healthy {
		t.Fatalf("first miss inherited caller cancellation: %+v", first)
	}

	second := cache.getOrFetch(context.Background(), "shared", fetch)
	if !second.Healthy {
		t.Fatalf("cached result was poisoned by canceled caller: %+v", second)
	}

	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("fetch calls = %d, want 1", got)
	}
}

func TestCheckedHealthNilCache(t *testing.T) {
	t.Parallel()
	m := NewNoopManager(NoopManagerOptions{Healthy: true})
	got := CheckedHealth(context.Background(), m, nil)
	if !got.Healthy {
		t.Fatal("Healthy = false, want true")
	}
	if got.CheckedAt.IsZero() {
		t.Fatal("CheckedAt is zero; CheckedHealth must stamp it")
	}
}

func TestCheckedHealthNilManager(t *testing.T) {
	t.Parallel()
	got := CheckedHealth(context.Background(), nil, nil)
	if got.Healthy {
		t.Fatal("nil manager should not report healthy")
	}
}

func TestCheckedHealthCachesAcrossCalls(t *testing.T) {
	t.Parallel()
	cache := NewHealthCache(time.Second)
	var calls int32
	m := &countingManager{
		base: NewNoopManager(NoopManagerOptions{ID: "count", Healthy: true}),
		hit:  &calls,
	}
	first := CheckedHealth(context.Background(), m, cache)
	if !first.Healthy {
		t.Fatal("first not healthy")
	}
	CheckedHealth(context.Background(), m, cache)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("HealthCheck calls = %d, want 1 (cache hit)", got)
	}

	cache.Invalidate("count")
	CheckedHealth(context.Background(), m, cache)
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("HealthCheck calls after Invalidate = %d, want 2", got)
	}

	cache.InvalidateAll()
	CheckedHealth(context.Background(), m, cache)
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("HealthCheck calls after InvalidateAll = %d, want 3", got)
	}
}

func TestHealthCacheNilSafety(t *testing.T) {
	t.Parallel()
	var c *HealthCache
	c.Invalidate("x")
	c.InvalidateAll()
	got := c.GetOrFetch(context.Background(), "x", func(_ context.Context) Health {
		return Health{Healthy: true}
	})
	if !got.Healthy {
		t.Fatal("nil HealthCache fallback did not invoke fetch")
	}
}

// countingManager increments hit on every HealthCheck call so the
// test can assert cache memoization.
type countingManager struct {
	base Manager
	hit  *int32
}

func (c *countingManager) DependencyID() string                    { return c.base.DependencyID() }
func (c *countingManager) DefaultMode() Mode                       { return c.base.DefaultMode() }
func (c *countingManager) SupportedModes() []Mode                  { return c.base.SupportedModes() }
func (c *countingManager) SettingKeys() ManagedKeys                { return c.base.SettingKeys() }
func (c *countingManager) EnsureRunning(ctx context.Context) error { return c.base.EnsureRunning(ctx) }
func (c *countingManager) HealthCheck(ctx context.Context) Health {
	atomic.AddInt32(c.hit, 1)
	return c.base.HealthCheck(ctx)
}
func (c *countingManager) Endpoint() (string, bool, string) {
	return c.base.Endpoint()
}
func (c *countingManager) Stop(ctx context.Context) error { return c.base.Stop(ctx) }
func (c *countingManager) String() string                 { return c.base.String() }

type panickingDependencyIDManager struct{}

func (panickingDependencyIDManager) DependencyID() string { panic("id boom") }
func (panickingDependencyIDManager) DefaultMode() Mode    { return ModeAuto }
func (panickingDependencyIDManager) SupportedModes() []Mode {
	return []Mode{ModeAuto, ModeExternal}
}
func (panickingDependencyIDManager) SettingKeys() ManagedKeys {
	return ManagedKeys{EnabledKey: "dep.panicking.enabled"}
}
func (panickingDependencyIDManager) EnsureRunning(context.Context) error { return nil }
func (panickingDependencyIDManager) HealthCheck(context.Context) Health {
	return Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true}
}
func (panickingDependencyIDManager) Endpoint() (string, bool, string) {
	return "http://panic.invalid", true, ""
}
func (panickingDependencyIDManager) Stop(context.Context) error { return nil }
func (panickingDependencyIDManager) String() string             { return "panic@auto" }

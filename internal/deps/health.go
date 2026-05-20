package deps

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// defaultHealthTTL is the default cache freshness window for
// Manager.HealthCheck results. Per the Phase 3 plan, deps health
// must NOT share the 30 s availabilityCache TTL in
// internal/recommendations/provider.go: a deps banner needs to flip
// stale within ~5 s of an underlying state change.
//
// TODO(phase-6): consider an asymmetric TTL — cache failure-state for
// 1s and success-state for 5s — so a recovering dep flips Healthy=true
// faster than a regressing one flips Healthy=false. Today the TTL is
// symmetric for simplicity.
const defaultHealthTTL = 5 * time.Second

// defaultHealthFetchTimeout bounds one Manager.HealthCheck run when a
// cache miss triggers a fetch. The fetch runs on a detached context so a
// canceled caller cannot poison the shared cache entry for other callers.
const defaultHealthFetchTimeout = 3 * time.Second

// healthCache memoizes per-Manager HealthCheck results for at most
// TTL. Entries are keyed by Manager.DependencyID. The cache is safe
// for concurrent use.
//
// Concurrent calls for the same depID on a cold cache are coalesced
// via golang.org/x/sync/singleflight so exactly one fetch runs per
// (depID, generation); the rest of the callers wait for the in-flight
// result and reuse it. This matters when a real Manager's HealthCheck
// makes a network call (Calibre supervisor RPC, Ollama HTTP probe):
// without singleflight, N concurrent /api/system/status requests
// would amplify into N parallel probes.
type healthCache struct {
	mu      sync.RWMutex
	entries map[string]healthEntry
	ttl     time.Duration
	sf      singleflight.Group
	// now is overridden by tests so expiry can be exercised
	// deterministically. Production callers leave it nil and the cache
	// uses time.Now.
	now func() time.Time
	// onChange is invoked from getOrFetch ONLY when a fresh fetch result
	// differs from the previously-cached snapshot. The hook receives the
	// dep id, the previous-cached entry presence flag, the previous
	// Health value (zero when no prior entry), and the new Health value.
	// The hook MUST NOT block; callers wire it to a non-blocking
	// publisher.
	onChange func(depID string, hadPrev bool, prev, next Health)
	// onChangePanic is invoked after recovering a panic from onChange.
	onChangePanic func(depID string, recovered any, stack []byte)
}

type healthEntry struct {
	value Health
	at    time.Time
}

// newHealthCache constructs a cache with the supplied TTL. A zero or
// negative ttl falls back to defaultHealthTTL — callers cannot
// disable caching by accident.
func newHealthCache(ttl time.Duration) *healthCache {
	if ttl <= 0 {
		ttl = defaultHealthTTL
	}
	return &healthCache{
		entries: make(map[string]healthEntry),
		ttl:     ttl,
	}
}

// nowOrTime returns the current time using the test override if set.
func (c *healthCache) nowOrTime() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// recoveredFetch invokes fetch(ctx) but recovers any panic so a buggy
// HealthCheck cannot crash the cache (or the callers awaiting on the
// singleflight). On panic the returned Health describes the failure
// in operator-facing terms; on a clean call the result is forwarded
// unchanged.
func recoveredFetch(ctx context.Context, fetch func(ctx context.Context) Health, now time.Time) (h Health) {
	defer func() {
		if rec := recover(); rec != nil {
			h = Health{
				Healthy:   false,
				Reason:    fmt.Sprintf("HealthCheck panicked: %v", rec),
				CheckedAt: now,
			}
		}
	}()
	return fetch(ctx)
}

// getOrFetch returns a cached Health for depID when the entry is
// fresher than TTL; otherwise invokes fetch (coalesced via
// singleflight), caches the result, and returns it. The cached
// Health.CheckedAt is rewritten to the cache's own clock so consumers
// see a consistent monotonic timestamp even when a Manager forgot to
// stamp its own snapshot.
//
// fetch panics are recovered and reported as Healthy=false with
// Reason="HealthCheck panicked: ...". On misses, fetch runs with an
// internal timeout on a detached background context so one canceled
// request cannot cache a cancellation-shaped result for everyone else.
func (c *healthCache) getOrFetch(ctx context.Context, depID string, fetch func(ctx context.Context) Health) Health {
	now := c.nowOrTime()
	c.mu.RLock()
	entry, ok := c.entries[depID]
	c.mu.RUnlock()
	if ok && now.Sub(entry.at) < c.ttl {
		return entry.value
	}

	// Coalesce concurrent cold-cache callers for the same depID. The
	// singleflight key is the depID; the fetch closure runs at most
	// once across all in-flight callers, then the result is broadcast
	// to every waiter. shared==true means we got someone else's
	// result, but the value itself is identical so the caller doesn't
	// care.
	v, _, _ := c.sf.Do(depID, func() (any, error) {
		// Re-check the cache after winning the singleflight: another
		// caller may have populated it between our RUnlock above and
		// the singleflight callback firing.
		nowInner := c.nowOrTime()
		c.mu.RLock()
		entry, ok := c.entries[depID]
		c.mu.RUnlock()
		if ok && nowInner.Sub(entry.at) < c.ttl {
			return entry.value, nil
		}

		fetchCtx, cancel := context.WithTimeout(context.Background(), defaultHealthFetchTimeout)
		defer cancel()

		got := recoveredFetch(fetchCtx, fetch, nowInner)
		stamp := c.nowOrTime()
		got.CheckedAt = stamp

		c.mu.Lock()
		prevEntry, hadPrev := c.entries[depID]
		c.entries[depID] = healthEntry{value: got, at: stamp}
		hook := c.onChange
		panicHook := c.onChangePanic
		c.mu.Unlock()

		if hook != nil && healthChanged(hadPrev, prevEntry.value, got) {
			callHealthChangeHook(depID, hadPrev, prevEntry.value, got, hook, panicHook)
		}
		return got, nil
	})
	return v.(Health)
}

func callHealthChangeHook(
	depID string,
	hadPrev bool,
	prev Health,
	next Health,
	hook func(depID string, hadPrev bool, prev, next Health),
	onPanic func(depID string, recovered any, stack []byte),
) {
	defer func() {
		if rec := recover(); rec != nil && onPanic != nil {
			func() {
				defer func() {
					_ = recover()
				}()
				onPanic(depID, rec, debug.Stack())
			}()
		}
	}()
	hook(depID, hadPrev, prev, next)
}

// healthChanged reports whether a new Health snapshot differs in a way
// the change-hook should publish. We compare on Healthy + Reason +
// Effective so a CheckedAt-only refresh does not trigger a publish (the
// cache refresh runs every TTL even when nothing changed).
func healthChanged(hadPrev bool, prev, next Health) bool {
	if !hadPrev {
		return true
	}
	if prev.Healthy != next.Healthy {
		return true
	}
	if prev.Reason != next.Reason {
		return true
	}
	if prev.Effective != next.Effective {
		return true
	}
	return false
}

// invalidate drops a single key, forcing the next getOrFetch to call
// fetch. Useful from /api/system/status?refresh=1 (Phase 6).
func (c *healthCache) invalidate(depID string) {
	c.mu.Lock()
	delete(c.entries, depID)
	c.mu.Unlock()
}

// invalidateAll clears every entry. Used by tests and by the
// shutdown path so a restart-mid-test cannot serve stale data.
func (c *healthCache) invalidateAll() {
	c.mu.Lock()
	c.entries = make(map[string]healthEntry)
	c.mu.Unlock()
}

// CheckedHealth is the public seam Phase 6 endpoints will use. It
// invokes m.HealthCheck (via the cache when one is supplied), stamps
// CheckedAt, and returns the snapshot. A nil cache disables memoization
// (every call invokes m.HealthCheck) — useful for tests that exercise
// the Manager directly.
//
// Panics in m.HealthCheck are recovered: the returned Health reports
// Healthy=false with Reason="HealthCheck panicked: <recovered>". The
// recovery seam is symmetric with Registry.Stop's panic handling so a
// buggy Manager cannot take down the /api/system/status endpoint.
func CheckedHealth(ctx context.Context, m Manager, cache *HealthCache) Health {
	if m == nil {
		return Health{}
	}
	if cache == nil || cache.inner == nil {
		return checkedHealthForIDUncached(ctx, m)
	}
	depID, err := dependencyIDForHealth(m)
	if err != nil {
		return unhealthyDependencyIDHealth(err)
	}
	return CheckedHealthForID(ctx, depID, m, cache)
}

// CheckedHealthForID is the registered-ID variant of [CheckedHealth]. Use it
// when iterating managers returned from [Registry.AllEntries] or
// [Registry.AllEnabledEntries] so callers do not re-enter Manager.DependencyID.
func CheckedHealthForID(ctx context.Context, depID string, m Manager, cache *HealthCache) Health {
	if m == nil {
		return Health{}
	}
	if depID == "" {
		return unhealthyDependencyIDHealth(fmt.Errorf("DependencyID returned empty id"))
	}
	if cache == nil || cache.inner == nil {
		return checkedHealthForIDUncached(ctx, m)
	}
	return cache.inner.getOrFetch(ctx, depID, m.HealthCheck)
}

func checkedHealthForIDUncached(ctx context.Context, m Manager) Health {
	now := time.Now()
	got := recoveredFetch(ctx, m.HealthCheck, now)
	if got.CheckedAt.IsZero() {
		got.CheckedAt = now
	}
	return got
}

func unhealthyDependencyIDHealth(err error) Health {
	return Health{
		Healthy:   false,
		Reason:    err.Error(),
		CheckedAt: time.Now(),
	}
}

func dependencyIDForHealth(m Manager) (id string, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			id = ""
			err = fmt.Errorf("DependencyID panicked: %v", rec)
		}
	}()
	id = m.DependencyID()
	if id == "" {
		return "", fmt.Errorf("DependencyID returned empty id")
	}
	return id, nil
}

// NewHealthCache is the exported constructor Phase 6 will use to wire
// a process-wide cache. Kept thin so tests can drive the unexported
// cache directly while production code stays on the public seam.
func NewHealthCache(ttl time.Duration) *HealthCache {
	return &HealthCache{inner: newHealthCache(ttl)}
}

// HealthCache is the exported wrapper around the unexported cache.
// Exporting only the wrapper lets the package evolve the internal
// representation (e.g., add singleflight) without breaking callers.
type HealthCache struct {
	inner *healthCache
}

// GetOrFetch is the exported equivalent of healthCache.getOrFetch.
func (c *HealthCache) GetOrFetch(ctx context.Context, depID string, fetch func(ctx context.Context) Health) Health {
	if c == nil || c.inner == nil {
		now := time.Now()
		got := recoveredFetch(ctx, fetch, now)
		if got.CheckedAt.IsZero() {
			got.CheckedAt = now
		}
		return got
	}
	return c.inner.getOrFetch(ctx, depID, fetch)
}

// Invalidate drops a single cached entry.
func (c *HealthCache) Invalidate(depID string) {
	if c == nil || c.inner == nil {
		return
	}
	c.inner.invalidate(depID)
}

// InvalidateAll drops every cached entry.
func (c *HealthCache) InvalidateAll() {
	if c == nil || c.inner == nil {
		return
	}
	c.inner.invalidateAll()
}

// SetOnChange installs a hook invoked when a fresh HealthCheck result
// differs from the previously-cached snapshot for the same dep id. The
// hook is called from inside the cache's singleflight callback; it MUST
// NOT block. Pass nil to clear the hook.
//
// The hook is the seam Phase 2 wires to the eventbus: a state flip
// publishes a [eventbus.TopicDeps] frame, and the activity service
// observes the change without polling. The hook fires only on real
// changes (Healthy / Reason / Effective) — a TTL-driven re-fetch that
// returns the same shape is silently absorbed.
func (c *HealthCache) SetOnChange(hook func(depID string, hadPrev bool, prev, next Health)) {
	if c == nil || c.inner == nil {
		return
	}
	c.inner.mu.Lock()
	c.inner.onChange = hook
	c.inner.mu.Unlock()
}

// SetOnChangePanicHandler installs a diagnostic hook invoked after recovering
// an on-change callback panic. The cache still returns and stores the fetched
// health snapshot; this hook is for operator diagnostics only.
func (c *HealthCache) SetOnChangePanicHandler(hook func(depID string, recovered any, stack []byte)) {
	if c == nil || c.inner == nil {
		return
	}
	c.inner.mu.Lock()
	c.inner.onChangePanic = hook
	c.inner.mu.Unlock()
}

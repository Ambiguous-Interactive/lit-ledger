package metadata

import (
	"testing"
	"time"

	"go.uber.org/goleak"
)

// TestMain installs a package-wide goroutine-leak gate over every test in
// internal/metadata. The cache cleanup goroutine launched by
// StartCleanup was previously fire-and-forget (no stop signal), so every
// router build leaked one goroutine forever — under the race detector the
// api/db suites accumulated enough leaked goroutines to blow past the 10m
// per-package timeout. With Cache.Stop wired in, this gate proves no test
// in the package leaves a goroutine behind, catching any future
// reintroduction of an unstoppable background loop at the package level.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// TestCache_StartCleanupStopReleasesGoroutine is the focused regression
// test for the leak: StartCleanup then Stop must leave no goroutine. It
// runs under its own goleak.VerifyNone snapshot (in addition to the
// package-wide TestMain gate) so the failure points directly at this
// lifecycle rather than at whichever test happens to run last.
func TestCache_StartCleanupStopReleasesGoroutine(t *testing.T) {
	defer goleak.VerifyNone(t)

	c := NewCache(time.Hour)
	// A short interval keeps the cleanup loop actually ticking so the test
	// exercises the select{stopCh, ticker.C} path, not just an idle wait.
	c.StartCleanup(5 * time.Millisecond)
	c.Stop()
}

// TestCache_StopIsIdempotent verifies Stop is safe to call repeatedly and
// before StartCleanup, matching how a defer / t.Cleanup may fire on a
// cache whose lifecycle was never started.
func TestCache_StopIsIdempotent(t *testing.T) {
	defer goleak.VerifyNone(t)

	// Stop before StartCleanup: no-op, no panic, no goroutine.
	c := NewCache(time.Hour)
	c.Stop()
	c.Stop()

	// StartCleanup then double Stop: the second Stop is a no-op.
	c2 := NewCache(time.Hour)
	c2.StartCleanup(time.Hour)
	c2.Stop()
	c2.Stop()
}

// TestCache_DoubleStartCleanupDoesNotLeak verifies that a second
// StartCleanup call does not launch (and thereby leak) a second cleanup
// goroutine. A single Stop must release everything.
func TestCache_DoubleStartCleanupDoesNotLeak(t *testing.T) {
	defer goleak.VerifyNone(t)

	c := NewCache(time.Hour)
	c.StartCleanup(time.Hour)
	c.StartCleanup(time.Hour) // no-op; must not spawn a second goroutine
	c.Stop()
}

// TestCache_StartCleanupAfterStopIsNoop verifies the single-lifecycle
// guarantee: once Stopped, a later StartCleanup must not resurrect the
// goroutine (which would leak, since the caller already ran its cleanup).
func TestCache_StartCleanupAfterStopIsNoop(t *testing.T) {
	defer goleak.VerifyNone(t)

	c := NewCache(time.Hour)
	c.Stop()
	c.StartCleanup(5 * time.Millisecond) // no-op after Stop
}

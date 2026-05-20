package services

import "context"

// detachedWorkerContext returns a context that propagates any values carried
// on parent (e.g. OTel baggage / activity attributes) but is immune to
// parent's cancellation and deadline. Long-running background workers and
// scheduler ticks use it so SIGTERM-driven cancellation of the lifecycle
// context passed to Start never aborts in-flight work mid-operation — Stop() /
// gocron Shutdown() remains the sole termination signal — while any
// observability context still propagates (a bare context.Background()
// silently drops it). A nil parent falls back to context.Background() so
// callers need no guard.
func detachedWorkerContext(parent context.Context) context.Context {
	if parent == nil {
		return context.Background()
	}
	return context.WithoutCancel(parent)
}

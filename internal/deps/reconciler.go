package deps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/observability"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// activityKind is the activity-correlation `kind` value attached to
// every log/span emitted by the reconciler. Mirrors the literal
// `depActivitySubResource = "dep"` constant in
// `internal/services/activity_service.go`. Duplicated as a literal here
// to keep the deps package free of any services-side import (services
// imports deps; the reverse would cycle).
const activityKind = "dep"

// Phase transitions:
//
//	Idle/Failed → Pulling → Starting → Running (success)
//	                              ↘ Failed (warmup expired)
//
// The reconciler enters Pulling on the failure-or-idle branch when the
// per-dep nextAttempt gate has fired. On EnsureRunning success the dep
// transitions to Starting and a warmup cooldown is installed (see
// reconcilerWarmupCooldown) — during this window the dep is allowed to
// be unhealthy without re-triggering Ensure. If the dep is still
// unhealthy when the cooldown elapses, it transitions to Failed and
// normal failure-backoff resumes. A successful HealthCheck during the
// cooldown clears it and lands the dep in Running.

// Default tuning constants for the reconciler. Production callers may
// override via [ReconcilerOption] hooks; tests typically override the
// tick interval to drive the loop synchronously via clock advancement.
const (
	// defaultTickInterval is how often the supervising goroutine wakes
	// to evaluate every enabled dep. 30s is the plan-mandated cadence:
	// fast enough that a transient supervisor blip recovers within the
	// "fresh page load" window, slow enough that idle deps don't burn
	// CPU. Each iteration only invokes EnsureRunning when the per-dep
	// nextAttempt gate has fired, so the actual remediation rate is
	// governed by the backoff schedule rather than this interval.
	defaultTickInterval = 30 * time.Second
	// defaultEnsureDeadline bounds one EnsureRunning attempt. Image
	// pulls legitimately take this long on first run; the previous
	// boot-time fan-out used 30s, which timed out cold pulls and left
	// the dep stuck in Failed forever. Backoff prevents a stuck pull
	// from hot-looping.
	defaultEnsureDeadline = 5 * time.Minute
	// reconcilerBackoffBase is the smallest wait between attempts.
	// Doubled per consecutive failure with ±20% jitter, capped at
	// reconcilerBackoffMax.
	reconcilerBackoffBase = 60 * time.Second
	// reconcilerBackoffMax is the upper bound on the per-dep backoff
	// gap. With base=60s and cap=10min, the schedule rises 60s, 120s,
	// 240s, 480s, 600s, 600s… so a permanently-broken dep retries
	// roughly every 10 minutes after the first 10 minutes.
	reconcilerBackoffMax = 10 * time.Minute
	// reconcilerBackoffShiftCap caps the failure-counter exponent so
	// the math.Pow doesn't overflow when a long-broken dep accumulates
	// thousands of failures. The cap is reached after 8 failures (60s *
	// 256 = 256min), which is already above reconcilerBackoffMax — the
	// final clamp is the load-bearing limit.
	reconcilerBackoffShiftCap = 8
	// reconcilerWarmupCooldown is the per-dep grace window after a
	// successful EnsureRunning. During this window an unhealthy probe
	// is treated as "container is still warming up" rather than
	// failure: no re-Ensure, no Pulling republish, no Failed flip. If
	// the dep is still unhealthy when the window elapses, the next
	// reconcile pass transitions it to Failed and normal failure-
	// backoff takes over. 90s is comfortably above the typical
	// container warmup (Calibre ~10s, Ollama ~20s including model load
	// on a cached image) and well below the 5-minute EnsureRunning
	// deadline so a stuck pull is still detected promptly.
	reconcilerWarmupCooldown = 90 * time.Second
)

// ReconcilerPublisher is the narrow [eventbus.Bus] surface the
// [Reconciler] needs. The subset interface lets tests substitute a
// recording fake without spinning up a real bus and lets router wiring
// pass the *eventbus.Bus directly without a wrapping shim.
type ReconcilerPublisher interface {
	Publish(ctx context.Context, event eventbus.Event)
}

// ReconcilerOption configures a [Reconciler] at construction time. The
// option type is exported so production wiring (router.go) and tests
// share the same surface.
type ReconcilerOption func(*Reconciler)

// WithReconcilerTickInterval overrides the default tick interval. A
// zero or negative value falls back to [defaultTickInterval]. Tests use
// a small interval together with a fake clock so reconcile passes run
// deterministically.
func WithReconcilerTickInterval(d time.Duration) ReconcilerOption {
	return func(r *Reconciler) {
		if d > 0 {
			r.tickInterval = d
		}
	}
}

// WithReconcilerEnsureDeadline overrides the per-attempt EnsureRunning
// deadline. A zero or negative value falls back to
// [defaultEnsureDeadline].
func WithReconcilerEnsureDeadline(d time.Duration) ReconcilerOption {
	return func(r *Reconciler) {
		if d > 0 {
			r.ensureDeadline = d
		}
	}
}

// WithReconcilerJitterSource installs a deterministic jitter source. The
// supplied func MUST return values in [0, 1). Default jitter uses a
// non-deterministic [rand.Rand]; tests pass a fixed-output func to make
// backoff math reproducible.
func WithReconcilerJitterSource(fn func() float64) ReconcilerOption {
	return func(r *Reconciler) {
		if fn != nil {
			r.jitter = fn
		}
	}
}

// reconcileState is the per-dep state the reconciler keeps under r.mu.
// The four fields capture exactly what the backoff schedule and the
// publish-on-transition rule need — anything richer goes into the bus
// frame instead.
type reconcileState struct {
	lastAttempt         time.Time
	nextAttempt         time.Time
	consecutiveFailures int
	phase               Phase
	phaseUpdatedAt      time.Time
	attemptStartedAt    time.Time
	lastReason          string
}

// PhaseSnapshot is the read-only lifecycle state the reconciler exposes
// to API/UI projection layers. Managers intentionally do not own these
// fields; they describe the supervisor lifecycle around Manager.EnsureRunning.
type PhaseSnapshot struct {
	Phase               Phase
	AttemptStartedAt    time.Time
	PhaseUpdatedAt      time.Time
	NextAttemptAt       time.Time
	ConsecutiveFailures int
	Reason              string
	EnsureDeadline      time.Duration
	WarmupDeadline      time.Duration
}

// Reconciler drives EnsureRunning for every enabled Manager on a
// 30-second tick, retrying transient failures with exponential backoff
// and publishing phase transitions to the eventbus so the SSE bridge
// can refresh the React app's deps query without polling.
//
// One Reconciler is constructed per process; cmd/server/main.go owns
// the lifecycle ([Reconciler.Start] in a goroutine, [Reconciler.Stop]
// deferred). The supervising goroutine is the SOLE caller of
// EnsureRunning in production wiring — see the load-bearing test
// internal/api/router_deps_lifecycle_test.go::TestRouterServices_DepsReconcilerInvokesEnsure
// and `.llm/skills/dependency-autohost/SKILL.md` "Lifecycle invariant".
//
// Reconciler is goroutine-safe: every read or write of the per-dep
// state map goes through r.mu. The supervising goroutine, the public
// [Reconciler.TriggerEnsure] entry point, and the [Reconciler.Stop]
// path may all touch state concurrently.
type Reconciler struct {
	reg            *Registry
	cache          *HealthCache
	bus            ReconcilerPublisher
	logger         *slog.Logger
	clock          func() time.Time
	tickInterval   time.Duration
	ensureDeadline time.Duration
	jitter         func() float64

	mu     sync.Mutex
	states map[string]*reconcileState

	// startOnce guards [Reconciler.Start] so a second concurrent call
	// is a no-op rather than a goroutine leak. The first Start owns
	// stop and the supervising goroutine; subsequent Starts return nil
	// without spawning a second loop. Stop is idempotent via stopOnce.
	startOnce sync.Once
	stopOnce  sync.Once
	stop      context.CancelFunc
	done      chan struct{}
}

// NewReconciler constructs a Reconciler. reg, cache, and logger are
// required; bus may be nil (publishing becomes a no-op) and clock may
// be nil (defaults to time.Now). Pass options to override the tick
// interval, ensure deadline, or jitter source.
func NewReconciler(
	reg *Registry,
	cache *HealthCache,
	bus ReconcilerPublisher,
	logger *slog.Logger,
	clock func() time.Time,
	opts ...ReconcilerOption,
) *Reconciler {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if clock == nil {
		clock = time.Now
	}
	r := &Reconciler{
		reg:            reg,
		cache:          cache,
		bus:            bus,
		logger:         logger,
		clock:          clock,
		tickInterval:   defaultTickInterval,
		ensureDeadline: defaultEnsureDeadline,
		states:         make(map[string]*reconcileState),
	}
	// Default jitter: a private, time-seeded Rand so tests that
	// override via WithReconcilerJitterSource get deterministic math
	// without poisoning the shared rand.Source.
	//#nosec G404 -- non-crypto backoff jitter; deterministic source is injected via WithReconcilerJitterSource in tests
	src := rand.New(rand.NewSource(time.Now().UnixNano()))
	r.jitter = src.Float64
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// Start spawns the supervising goroutine. The goroutine runs an
// immediate first reconciliation pass (replacing today's boot-time
// goroutine fan-out) and then ticks every tickInterval until ctx is
// canceled or [Reconciler.Stop] runs.
//
// Start is idempotent: a second call is a no-op (no second goroutine,
// no error). The startOnce guard makes the no-op concurrent-safe so
// router wiring can call Start from main.go and a future SIGHUP
// handler without having to track whether Start already ran.
//
// Start returns nil when the goroutine exits cleanly. Errors from
// reconcile are logged with slog rather than surfaced — a failing dep
// is operator-visible via /api/deps and /api/system/status, and the
// reconciler must keep running so the next attempt eventually fires.
func (r *Reconciler) Start(ctx context.Context) error {
	if r == nil {
		return errors.New("deps: Start called on nil *Reconciler")
	}
	r.startOnce.Do(func() {
		//#nosec G118 -- cancel is stored to r.stop and invoked by Reconciler.Stop() (which is also wired into deferred shutdown via the supervising context)
		loopCtx, cancel := context.WithCancel(ctx)
		r.mu.Lock()
		r.stop = cancel
		r.done = make(chan struct{})
		r.mu.Unlock()

		go r.loop(loopCtx)
	})
	r.mu.Lock()
	done := r.done
	r.mu.Unlock()
	if done == nil {
		// Defensive belt-and-suspenders: sync.Once.Do is a synchronous
		// barrier, so by the time the second concurrent caller exits
		// startOnce.Do the first call's r.done assignment has already
		// happened. This branch should be unreachable today; we keep
		// it so a future refactor that breaks the Once invariant (e.g.,
		// moving the assignment outside the Do callback) cannot turn
		// "Start before init" into a nil-channel deadlock here.
		return nil
	}
	<-done
	return nil
}

// Stop cancels the supervising goroutine and waits for it to exit.
// Idempotent and safe to call before Start (no-op).
func (r *Reconciler) Stop() {
	if r == nil {
		return
	}
	r.stopOnce.Do(func() {
		r.mu.Lock()
		stop := r.stop
		done := r.done
		r.mu.Unlock()
		if stop != nil {
			stop()
		}
		if done != nil {
			<-done
		}
	})
}

// loop runs the supervising goroutine. The first iteration runs
// immediately so a fresh boot does not wait tickInterval before the
// first EnsureRunning attempt — this is what replaces the deleted
// boot-time goroutine fan-out in cmd/server/main.go. Subsequent
// iterations wait for the ticker.
func (r *Reconciler) loop(ctx context.Context) {
	defer func() {
		r.mu.Lock()
		done := r.done
		r.mu.Unlock()
		if done != nil {
			close(done)
		}
	}()
	defer func() {
		// Recover panics in this goroutine so a buggy Manager cannot
		// crash the process. CLAUDE.md rule #11 requires panic recovery
		// for goroutines that invoke external callbacks.
		if rec := recover(); rec != nil {
			r.logger.Error("deps reconciler loop panicked",
				slog.Any("recovered", rec),
			)
		}
	}()

	r.runPass(ctx)

	ticker := time.NewTicker(r.tickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.runPass(ctx)
		}
	}
}

// runPass iterates every enabled manager and calls reconcile. Errors and
// manager panics are absorbed into slog; the loop continues so one bad dep
// cannot starve the others.
func (r *Reconciler) runPass(ctx context.Context) {
	if r.reg == nil {
		return
	}
	managers, errs := r.reg.allEnabledEntries()
	for _, err := range errs {
		r.logger.Error("deps reconciler manager enablement failed",
			slog.Any("err", err),
		)
	}
	for _, entry := range managers {
		if ctx.Err() != nil {
			return
		}
		r.reconcileSafely(ctx, entry.ID, entry.Manager)
	}
}

// reconcileSafely wraps one manager reconciliation in its own panic boundary
// so a buggy dependency manager cannot abort the rest of the pass.
func (r *Reconciler) reconcileSafely(ctx context.Context, depID string, m Manager) {
	if depID == "" {
		depID = "<unknown>"
	}
	defer func() {
		if rec := recover(); rec != nil {
			r.logger.Error("deps reconciler manager panicked",
				slog.String("depID", depID),
				slog.Any("recovered", rec),
				slog.String("stack", string(debug.Stack())),
			)
		}
	}()
	r.reconcile(ctx, depID, m)
}

// reconcile evaluates one Manager. Phase transitions are publish-once:
// the per-dep state's previous phase is compared to the new phase and
// only a real change emits a TopicDeps frame. This suppresses the
// every-tick re-publish that would otherwise flood subscribers when a
// dep is steady-state running.
//
// Warmup invariant: after a successful EnsureRunning the dep enters
// Starting and a cooldown window opens (reconcilerWarmupCooldown).
// During the window an unhealthy probe is treated as "container is
// still warming up" — no re-Ensure, no Pulling republish. Once the
// window elapses without the dep flipping Healthy, the dep transitions
// to Failed and the standard failure-backoff schedule takes over.
func (r *Reconciler) reconcile(ctx context.Context, depID string, m Manager) {
	if m == nil {
		return
	}
	// Tag ctx with the activity correlation key so every log/span
	// emitted by CheckedHealth, EnsureRunning, and downstream calls is
	// stamped with `lit_ledger.activity.kind=dep` +
	// `lit_ledger.activity.id=<depID>`. Powers
	// `/activity/dep/<depID>`'s log+span tabs. The constant lives in
	// `internal/services/activity_service.go` (depActivitySubResource =
	// "dep"); we duplicate the literal here rather than import services
	// to keep the deps package free of the services dependency (services
	// already imports deps; reversing it would cycle).
	ctx = observability.WithActivity(ctx, activityKind, depID)
	health := CheckedHealthForID(ctx, depID, m, r.cache)
	now := r.clock()

	if health.Healthy {
		prev := r.transitionLocked(depID, PhaseRunning, now, true /*resetFailures*/, false /*setAttemptStarted*/, false /*scheduleWarmup*/, "")
		if prev != PhaseRunning {
			r.publish(ctx, depID, PhaseRunning, "")
		}
		return
	}

	// Unhealthy. Three sub-cases:
	//   1. We are inside the warmup cooldown after a successful Ensure
	//      (phase=Starting, nextAttempt is in the future). Do nothing
	//      this tick — the container is still coming up.
	//   2. Warmup cooldown elapsed and we are still unhealthy: flip the
	//      dep to Failed and let the standard backoff schedule resume.
	//   3. Either no prior attempt or the failure backoff has fired:
	//      run a fresh EnsureRunning attempt.
	r.mu.Lock()
	state := r.stateLocked(depID)
	prevPhase := state.phase
	cooldownActive := !state.nextAttempt.IsZero() && now.Before(state.nextAttempt)
	r.mu.Unlock()

	if cooldownActive {
		// cooldownActive is true in two distinct cases:
		//   1. Post-success warmup: phase=Starting, container is coming
		//      up; reconcilerWarmupCooldown gates re-Ensure so we don't
		//      hot-loop while a legitimately-warming dep is still
		//      reporting unhealthy.
		//   2. Post-failure backoff: phase=Failed, exponential backoff
		//      (computeBackoff) gates the next Ensure attempt so a stuck
		//      dep doesn't pin EnsureRunning every 30s.
		// Either way we must NOT re-fire EnsureRunning this tick. No
		// phase change, no publish.
		return
	}

	// Cooldown elapsed. If the previous phase was Starting (warmup)
	// and we are still unhealthy, the container failed to come up
	// healthy in time — record a virtual EnsureRunning failure so the
	// standard backoff schedule starts ticking and the UI flips to
	// Failed. Without this, a perpetually-unhealthy container would
	// hot-loop EnsureRunning every 30s (no nextAttempt was set on the
	// success path).
	if prevPhase == PhaseStarting {
		r.recordWarmupExpired(ctx, depID, now, health.Reason)
		return
	}

	// runEnsure logs and records its own failures (publishes Failed,
	// bumps backoff). The reconcile loop is fire-and-forget: the next
	// tick observes the recorded state.
	_, _ = r.runEnsure(ctx, m, depID, now)
}

// recordWarmupExpired transitions a Starting-but-still-unhealthy dep
// into Failed without re-firing EnsureRunning. The warmup window has
// elapsed, so the dep gets a backoff schedule like any other failure;
// the *next* eligible reconcile pass will run a fresh Ensure attempt.
func (r *Reconciler) recordWarmupExpired(ctx context.Context, depID string, now time.Time, healthReason string) {
	reason := "warmup elapsed before healthy"
	if detail := strings.TrimSpace(healthReason); detail != "" {
		reason = fmt.Sprintf("%s: %s", reason, detail)
	}
	r.mu.Lock()
	state := r.stateLocked(depID)
	state.consecutiveFailures++
	failures := state.consecutiveFailures
	state.lastAttempt = now
	backoff := r.computeBackoff(failures)
	state.nextAttempt = now.Add(backoff)
	prev := state.phase
	state.phase = PhaseFailed
	if prev != PhaseFailed {
		state.phaseUpdatedAt = now
	}
	state.lastReason = reason
	r.mu.Unlock()

	if prev != PhaseFailed {
		r.publish(ctx, depID, PhaseFailed, reason)
	}
	r.logger.Warn("dep warmup expired without becoming healthy",
		slog.String("dep", depID),
		slog.String("reason", reason),
		slog.Int("failures", failures),
		slog.Duration("nextAttemptIn", backoff),
	)
}

// runEnsure performs one EnsureRunning attempt: publish Pulling, run
// EnsureRunning under a bounded context, then publish Starting on
// success or Failed (with backoff bookkeeping) on error. Shared by the
// reconcile loop and TriggerEnsure.
//
// Identical-phase republication is suppressed across ALL three branches
// (Pulling, Starting, Failed). Without that, an already-Pulling dep
// (e.g., the very next reconcile pass after the warmup gate clears)
// would emit a duplicate Pulling frame on every retry.
func (r *Reconciler) runEnsure(ctx context.Context, m Manager, depID string, now time.Time) (Phase, error) {
	pullingReason := fmt.Sprintf("supervisor ensure started; image pull/create/start may take up to %s", r.ensureDeadline)
	prevPulling := r.transitionLocked(depID, PhasePulling, now, false /*resetFailures*/, true /*setAttemptStarted*/, false /*scheduleWarmup*/, pullingReason)
	if prevPulling != PhasePulling {
		r.publish(ctx, depID, PhasePulling, pullingReason)
	}
	r.logger.Info("dep EnsureRunning started",
		slog.String("dep", depID),
		slog.Duration("deadline", r.ensureDeadline),
	)

	ensureCtx, cancel := context.WithTimeout(ctx, r.ensureDeadline)
	defer cancel()
	panicRecovered, panicStack, err := runEnsureRunning(ensureCtx, m, depID)
	end := r.clock()
	if panicRecovered != nil {
		r.logger.Error("dep EnsureRunning panic recovered",
			slog.String("dep", depID),
			slog.Any("panic", panicRecovered),
			slog.String("stack", string(panicStack)),
		)
	}

	if err == nil {
		// Success: dep enters Starting. resetFailures clears the failure
		// counter; scheduleWarmup installs the warmup cooldown so the
		// next reconcile tick does not hot-loop EnsureRunning while the
		// container is legitimately warming up. Without scheduleWarmup,
		// nextAttempt is zero and the next 30s tick re-fires Ensure
		// even though the dep is doing the right thing.
		//
		// Invalidate the cache BEFORE the phase=Starting transition+publish:
		// a concurrent CheckedHealth observer reacting to the Starting event
		// must see a fresh cache miss, not the stale pre-Ensure Healthy=false
		// snapshot. The cache uses its own locking, so we deliberately do
		// NOT hold r.mu across this call to avoid a lock-ordering hazard.
		if r.cache != nil {
			r.cache.Invalidate(depID)
		}
		startingReason := fmt.Sprintf("supervisor ensure succeeded; waiting up to %s for health check", reconcilerWarmupCooldown)
		prevStarting := r.transitionLocked(depID, PhaseStarting, end, true /*resetFailures*/, false /*setAttemptStarted*/, true /*scheduleWarmup*/, startingReason)
		if prevStarting != PhaseStarting {
			r.publish(ctx, depID, PhaseStarting, startingReason)
		}
		return PhaseStarting, nil
	}

	// Failure path: bump consecutiveFailures, compute backoff, schedule
	// nextAttempt. The state-mutation goes through transitionLocked so
	// the publish-on-change semantics stay consistent.
	r.mu.Lock()
	state := r.stateLocked(depID)
	state.consecutiveFailures++
	failures := state.consecutiveFailures
	state.lastAttempt = end
	backoff := r.computeBackoff(failures)
	state.nextAttempt = end.Add(backoff)
	prev := state.phase
	state.phase = PhaseFailed
	if prev != PhaseFailed {
		state.phaseUpdatedAt = end
	}
	state.lastReason = err.Error()
	r.mu.Unlock()

	if prev != PhaseFailed {
		r.publish(ctx, depID, PhaseFailed, err.Error())
	}
	r.logger.Warn("dep EnsureRunning failed",
		slog.String("dep", depID),
		slog.Int("failures", failures),
		slog.Duration("nextAttemptIn", backoff),
		slog.Any("err", err),
	)
	return PhaseFailed, fmt.Errorf("deps: EnsureRunning %q: %w", depID, err)
}

func runEnsureRunning(ctx context.Context, m Manager, depID string) (recovered any, stack []byte, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("manager EnsureRunning panicked for %q: %v", depID, rec)
			recovered = rec
			stack = debug.Stack()
		}
	}()
	err = m.EnsureRunning(ctx)
	return nil, nil, err
}

// TriggerEnsure runs one synchronous EnsureRunning attempt for depID,
// bypassing the per-dep backoff gate. Used by the operator-facing
// POST /api/deps/:id/ensure handler. Returns the terminal phase plus
// the EnsureRunning error (nil on success).
//
// A 404-style "not registered" surface is the bool-pair pattern: callers
// that want HTTP 404 inspect r.reg.Get(depID) themselves before calling
// TriggerEnsure. TriggerEnsure assumes a valid manager is registered
// and returns an error otherwise so middleware can map it to a 502.
func (r *Reconciler) TriggerEnsure(ctx context.Context, depID string) (Phase, error) {
	if r == nil || r.reg == nil {
		return PhaseFailed, errors.New("deps: reconciler not initialized")
	}
	m, ok := r.reg.Get(depID)
	if !ok {
		return PhaseFailed, fmt.Errorf("deps: manager %q not registered", depID)
	}
	now := r.clock()
	// Bypass the backoff gate by clearing nextAttempt before the run.
	r.mu.Lock()
	state := r.stateLocked(depID)
	state.nextAttempt = time.Time{}
	r.mu.Unlock()
	return r.runEnsure(ctx, m, depID, now)
}

// stateLocked returns (and lazily creates) the per-dep state under
// r.mu held. Caller holds r.mu.
func (r *Reconciler) stateLocked(depID string) *reconcileState {
	if r.states == nil {
		r.states = make(map[string]*reconcileState)
	}
	state, ok := r.states[depID]
	if !ok {
		state = &reconcileState{phase: PhaseIdle}
		r.states[depID] = state
	}
	return state
}

// transitionLocked stamps a phase transition for depID and returns the
// previous phase. Acquires r.mu internally; the *Locked suffix is for
// readability against the rest of the per-dep state operations.
//
// scheduleWarmup, when true, sets nextAttempt = now + reconcilerWarmupCooldown.
// This is the success-of-EnsureRunning path: the dep is in Starting and
// the reconciler must NOT re-fire Ensure during the warmup window even
// though the dep is still unhealthy. resetFailures+scheduleWarmup are
// orthogonal — a successful Ensure resets the failure counter (the
// previous failures are no longer relevant) AND opens a warmup window.
// The Healthy path uses resetFailures=true, scheduleWarmup=false (clear
// any lingering cooldown so a manual Restart isn't blocked).
func (r *Reconciler) transitionLocked(depID string, next Phase, now time.Time, resetFailures bool, setAttemptStarted bool, scheduleWarmup bool, reason string) Phase {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.stateLocked(depID)
	prev := state.phase
	state.phase = next
	if prev != next {
		state.phaseUpdatedAt = now
	}
	state.lastAttempt = now
	state.lastReason = reason
	if resetFailures {
		state.consecutiveFailures = 0
		state.nextAttempt = time.Time{}
	}
	if scheduleWarmup {
		state.nextAttempt = now.Add(reconcilerWarmupCooldown)
	}
	if setAttemptStarted {
		state.attemptStartedAt = now
	}
	return prev
}

// PhaseFor returns the current phase the reconciler has recorded for
// depID. PhaseIdle is returned for unknown deps. The caller may use
// this to decorate a Health snapshot before serializing it for
// /api/deps; the activity feed uses it to decide whether a dep is
// in-flight work.
func (r *Reconciler) PhaseFor(depID string) Phase {
	if r == nil {
		return PhaseIdle
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	state, ok := r.states[depID]
	if !ok {
		return PhaseIdle
	}
	return state.phase
}

// AttemptStartedAt returns the wall-clock time of the most recent
// PhasePulling transition for depID, or the zero value if none.
// Used by the activity feed to compute elapsed-since-pull progress.
func (r *Reconciler) AttemptStartedAt(depID string) time.Time {
	if r == nil {
		return time.Time{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	state, ok := r.states[depID]
	if !ok {
		return time.Time{}
	}
	return state.attemptStartedAt
}

// PhaseSnapshotFor returns the current lifecycle snapshot for depID.
// Unknown deps report PhaseIdle with the reconciler's configured
// deadlines so callers can still render deadline-aware diagnostics.
func (r *Reconciler) PhaseSnapshotFor(depID string) PhaseSnapshot {
	if r == nil {
		return PhaseSnapshot{Phase: PhaseIdle}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	state, ok := r.states[depID]
	if !ok {
		return PhaseSnapshot{
			Phase:          PhaseIdle,
			EnsureDeadline: r.ensureDeadline,
			WarmupDeadline: reconcilerWarmupCooldown,
		}
	}
	return PhaseSnapshot{
		Phase:               state.phase,
		AttemptStartedAt:    state.attemptStartedAt,
		PhaseUpdatedAt:      state.phaseUpdatedAt,
		NextAttemptAt:       state.nextAttempt,
		ConsecutiveFailures: state.consecutiveFailures,
		Reason:              state.lastReason,
		EnsureDeadline:      r.ensureDeadline,
		WarmupDeadline:      reconcilerWarmupCooldown,
	}
}

// computeBackoff returns the wait-before-next-attempt given the current
// consecutiveFailures count. The schedule is base * 2^min(failures-1, 8)
// clamped to max, then jittered ±20% so a fleet of deps coming back
// from a shared outage do not synchronize their retries.
//
// failures==0 should not happen on this path (we only call from the
// failure branch which has already incremented), but the function
// handles it defensively.
//
// r.jitter() is not concurrency-safe on its own (default is a *rand.Rand
// closure; tests pass a closure over a non-atomic counter). All callers
// today (runEnsure failure path, recordWarmupExpired) hold r.mu when they
// invoke computeBackoff, so the per-dep mutex de-facto serializes access.
// New callers MUST preserve that invariant.
func (r *Reconciler) computeBackoff(failures int) time.Duration {
	if failures < 1 {
		failures = 1
	}
	shift := failures - 1
	if shift > reconcilerBackoffShiftCap {
		shift = reconcilerBackoffShiftCap
	}
	delay := reconcilerBackoffBase << shift
	// Two clamp conditions:
	//   - delay > reconcilerBackoffMax: the normal "schedule capped"
	//     case (reached at shift=4 with 60s base / 10min cap).
	//   - delay < reconcilerBackoffBase: defensive overflow guard. A
	//     left-shift on a time.Duration (int64 ns) wraps to negative if
	//     shift gets large; reconcilerBackoffShiftCap keeps shift well
	//     below the danger zone today, but the < base check catches any
	//     future change to the cap that lets the shift wrap silently.
	if delay > reconcilerBackoffMax || delay < reconcilerBackoffBase {
		delay = reconcilerBackoffMax
	}
	// ±20% jitter. r.jitter() returns [0, 1); shift to [-1, 1) by
	// 2*v - 1, then scale to ±0.2 of the delay.
	if r.jitter != nil {
		j := r.jitter()
		offset := time.Duration(float64(delay) * 0.2 * (2*j - 1))
		delay += offset
	}
	if delay < 0 {
		delay = reconcilerBackoffBase
	}
	return delay
}

// publish emits a TopicDeps frame for a phase transition. A nil bus
// makes this a no-op so test wiring doesn't have to construct a real
// publisher just to exercise the lifecycle. The payload mirrors the
// shape healthCache.SetOnChange already publishes so SSE consumers see
// a single stable schema for both the cache-driven "health flipped"
// frame and the reconciler-driven "phase advanced" frame.
func (r *Reconciler) publish(ctx context.Context, depID string, phase Phase, reason string) {
	if r.bus == nil {
		return
	}
	payload := map[string]any{
		"depId":  depID,
		"phase":  string(phase),
		"status": string(phase),
	}
	snapshot := r.PhaseSnapshotFor(depID)
	if snapshot.AttemptStartedAt.IsZero() && phase == PhasePulling {
		snapshot.AttemptStartedAt = r.clock()
	}
	if reason == "" {
		reason = snapshot.Reason
	}
	if reason != "" {
		payload["reason"] = reason
		payload["diagnostic"] = reason
	}
	if !snapshot.AttemptStartedAt.IsZero() {
		payload["attemptStartedAt"] = snapshot.AttemptStartedAt
	}
	if !snapshot.PhaseUpdatedAt.IsZero() {
		payload["phaseUpdatedAt"] = snapshot.PhaseUpdatedAt
	}
	if !snapshot.NextAttemptAt.IsZero() {
		payload["nextAttemptAt"] = snapshot.NextAttemptAt
	}
	payload["consecutiveFailures"] = snapshot.ConsecutiveFailures
	payload["ensureDeadlineSeconds"] = snapshot.EnsureDeadline.Seconds()
	payload["warmupDeadlineSeconds"] = snapshot.WarmupDeadline.Seconds()
	data, err := json.Marshal(payload)
	if err != nil {
		// payload is a static-shape map[string]any of strings — Marshal
		// cannot legitimately fail. Log and swallow rather than crash
		// the supervising goroutine.
		r.logger.Warn("deps reconciler publish marshal failed",
			slog.String("dep", depID),
			slog.Any("err", err),
		)
		return
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicDeps,
		eventbus.ActionStatus,
		eventbus.WithResource("dep", depID),
		eventbus.WithInvalidate(
			[]string{"deps"},
			[]string{"deps", depID},
			[]string{"activity"},
			[]string{"system", "status"},
		),
		eventbus.WithPayload(json.RawMessage(data)),
	)
	defer func() {
		if rec := recover(); rec != nil {
			r.logger.Error("deps reconciler publish panicked",
				slog.String("dep", depID),
				slog.Any("recovered", rec),
				slog.String("stack", string(debug.Stack())),
			)
		}
	}()
	r.bus.Publish(ctx, evt)
}

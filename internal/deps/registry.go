package deps

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Registry holds the registered Manager instances for a single
// process. Unlike internal/settings.Register (which panics from init()
// to surface programmer errors at process start), deps registration
// happens at server startup via cmd/server/main.go — failures must be
// reportable so main.go can log and exit cleanly. Register therefore
// returns errors.
//
// The zero value is NOT usable: callers MUST construct via NewRegistry
// so the underlying map is initialized. Registry is goroutine-safe.
//
// The registry owns the per-dep "enabled" check via the optional
// EnabledFunc passed through WithEnabledFunc. When EnabledFunc is nil
// (the default — and the only case in tests) every registered Manager
// is treated as enabled. Production wiring in cmd/server/main.go (Phase
// 6) installs an EnabledFunc that reads the dep.<id>.enabled key from
// app_config so Enabled / AllEnabled / Stop can short-circuit
// disabled managers.
type Registry struct {
	mu          sync.RWMutex
	managers    map[string]Manager
	enabledFunc func(depID string) bool
	// stopBudget is the hard cap on how long Stop will wait for the
	// fan-out goroutines to finish even if the caller's ctx has no
	// deadline. Defaults to 30s; tests override via WithStopBudget.
	stopBudget time.Duration
}

// RegistryEntry is a registered Manager paired with the stable ID captured
// when [Registry.Register] validated it. Consumers that need to iterate
// managers should prefer entries over re-calling Manager.DependencyID.
type RegistryEntry struct {
	ID      string
	Manager Manager
}

// RegistryOption configures a Registry at construction time.
// Constructed options are applied in order; later options shadow
// earlier ones (e.g., a second WithEnabledFunc replaces the first).
type RegistryOption func(*Registry)

// WithEnabledFunc installs an enablement predicate consulted by
// Registry.Enabled, Registry.AllEnabled, and Registry.Stop. fn MUST be
// goroutine-safe (it is invoked from arbitrary call sites without
// serialization).
//
// fn returning true means "enabled" (the manager participates in
// lifecycle and health). fn returning false means "disabled" (the
// manager is registered but the registry will skip it for Stop and
// AllEnabled; tests can still reach the bare manager via Get).
//
// A nil fn is silently ignored — pass WithEnabledFunc only when you
// have a real predicate.
func WithEnabledFunc(fn func(depID string) bool) RegistryOption {
	return func(r *Registry) {
		if fn == nil {
			return
		}
		r.enabledFunc = fn
	}
}

// WithStopBudget overrides the registry's hard cap on Stop fan-out
// duration. The default is 30s; tests use a sub-millisecond budget to
// exercise the deadline path. A zero or negative budget falls back to
// the default.
func WithStopBudget(d time.Duration) RegistryOption {
	return func(r *Registry) {
		if d <= 0 {
			return
		}
		r.stopBudget = d
	}
}

// defaultStopBudget is the registry's hard cap on Stop fan-out wait
// time when the caller's ctx has no deadline. Chosen to match the
// supervisor RPC's worst-case (a single unix-socket round trip) plus
// generous slack for I/O scheduling jitter.
const defaultStopBudget = 30 * time.Second

// NewRegistry constructs an empty Registry ready for Register calls.
// Pass options to install hooks (WithEnabledFunc) or override defaults.
func NewRegistry(opts ...RegistryOption) *Registry {
	r := &Registry{
		managers:   make(map[string]Manager),
		stopBudget: defaultStopBudget,
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Register validates m's invariants and stores it under
// m.DependencyID(). Returns an error on:
//
//   - validateManagerInvariants failure (empty ID, missing
//     EnabledKey, DefaultMode not in SupportedModes, etc.)
//   - duplicate ID — the registry refuses to silently shadow a
//     previously-registered Manager.
//
// Errors are wrapped with %w so callers may use errors.Is /
// errors.As to inspect.
func (r *Registry) Register(m Manager) error {
	if r == nil {
		return errors.New("deps: Register called on nil *Registry")
	}
	id, err := validateManagerInvariantsWithID(m)
	if err != nil {
		return fmt.Errorf("deps: invalid Manager: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.managers == nil {
		r.managers = make(map[string]Manager)
	}
	if _, exists := r.managers[id]; exists {
		return fmt.Errorf("deps: Manager %q already registered", id)
	}
	r.managers[id] = m
	return nil
}

// All returns every registered Manager, sorted by registered ID. The
// returned slice is freshly allocated; the caller may freely mutate it
// without affecting the registry. Disabled managers are still included
// — callers that want enabled-only semantics use AllEnabled instead.
func (r *Registry) All() []Manager {
	if r == nil {
		return nil
	}
	entries := r.allEntries()
	out := make([]Manager, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Manager)
	}
	return out
}

// AllEntries returns every registered Manager with its stable registered ID,
// sorted by ID. The returned slice is freshly allocated.
func (r *Registry) AllEntries() []RegistryEntry {
	return r.allEntries()
}

// AllEnabled returns every registered Manager whose Enabled check
// returns true, sorted by registered ID. When the registry has no
// EnabledFunc installed, AllEnabled is equivalent to All — useful for
// tests that don't want to wire a predicate.
func (r *Registry) AllEnabled() []Manager {
	if r == nil {
		return nil
	}
	entries, _ := r.allEnabledEntries()
	out := make([]Manager, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Manager)
	}
	return out
}

// AllEnabledEntries returns every enabled registered Manager with its stable
// registered ID, sorted by ID. Enablement callback panics fail open: the entry
// remains enabled so lifecycle and status paths do not silently drop it. Call
// internal diagnostics-aware helpers when the caller must observe those panics.
func (r *Registry) AllEnabledEntries() []RegistryEntry {
	entries, _ := r.allEnabledEntries()
	return entries
}

func (r *Registry) allEntries() []RegistryEntry {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]RegistryEntry, 0, len(r.managers))
	for id, m := range r.managers {
		out = append(out, RegistryEntry{ID: id, Manager: m})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *Registry) allEnabledEntries() ([]RegistryEntry, []error) {
	if r == nil {
		return nil, nil
	}
	all := r.allEntries()
	if r.enabledFunc == nil {
		return all, nil
	}
	out := make([]RegistryEntry, 0, len(all))
	var errs []error
	for _, entry := range all {
		enabled, err := r.enabled(entry.ID)
		if err != nil {
			errs = append(errs, err)
		}
		if enabled {
			out = append(out, entry)
		}
	}
	return out, errs
}

func (r *Registry) enabled(depID string) (enabled bool, err error) {
	if r == nil {
		return false, nil
	}
	if r.enabledFunc == nil {
		return true, nil
	}
	defer func() {
		if rec := recover(); rec != nil {
			enabled = true
			err = fmt.Errorf("deps: EnabledFunc for Manager %q panicked: %v", depID, rec)
		}
	}()
	return r.enabledFunc(depID), nil
}

// Enabled reports whether the Manager registered under depID is
// enabled. Returns true when no EnabledFunc is installed (so tests
// don't have to wire one), false when depID is not registered.
func (r *Registry) Enabled(depID string) bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	_, ok := r.managers[depID]
	r.mu.RUnlock()
	if !ok {
		return false
	}
	if r.enabledFunc == nil {
		return true
	}
	enabled, err := r.enabled(depID)
	return enabled || err != nil
}

// Get returns the Manager registered under depID, or false if none.
// Get does NOT consult EnabledFunc; callers that want enabled-only
// semantics combine Get with Enabled, or use AllEnabled.
func (r *Registry) Get(depID string) (Manager, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.managers[depID]
	return m, ok
}

// Stop fan-outs Manager.Stop across every enabled registered Manager.
// Disabled managers are skipped: their lifecycle is a no-op by
// definition. Each Stop call runs in its own goroutine so a slow
// Manager cannot block shutdown of the others. Errors are joined via
// errors.Join so the caller sees every failure in one shot.
//
// Stop honors ctx AND its own internal stopBudget: even if the caller
// passes context.Background() (no deadline), the registry caps the
// total wait at stopBudget so a misbehaving Manager that ignores ctx
// cannot block shutdown forever. When the deadline fires, managers
// that haven't returned are reported in the joined error and the
// fan-out returns immediately; their goroutines leak (a Manager that
// ignores ctx is broken anyway, and the process is shutting down).
func (r *Registry) Stop(ctx context.Context) error {
	if r == nil {
		return nil
	}
	managers, preflightErrs := r.allEnabledEntries()
	if len(managers) == 0 {
		return errors.Join(preflightErrs...)
	}

	errs := make([]error, len(managers))
	done := make([]chan struct{}, len(managers))
	var wg sync.WaitGroup
	for i, entry := range managers {
		done[i] = make(chan struct{})
		wg.Add(1)
		go func(idx int, depID string, mgr Manager) {
			defer wg.Done()
			defer close(done[idx])
			defer func() {
				// Recover panics in third-party Stop implementations so
				// one misbehaving Manager cannot crash the shutdown
				// goroutine. Per CLAUDE.md rule #11, external-callback
				// goroutines must recover.
				if rec := recover(); rec != nil {
					errs[idx] = fmt.Errorf("deps: Manager %q Stop panicked: %v", depID, rec)
				}
			}()
			if err := mgr.Stop(ctx); err != nil {
				errs[idx] = fmt.Errorf("deps: Manager %q Stop: %w", depID, err)
			}
		}(i, entry.ID, entry.Manager)
	}

	allDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(allDone)
	}()

	// Establish the absolute deadline: the caller's ctx deadline if any,
	// AND a hard cap at stopBudget. We use a derived ctx so the inner
	// select sees the same deadline behavior the managers do.
	budgetCtx, cancel := context.WithTimeout(ctx, r.stopBudget)
	defer cancel()

	select {
	case <-allDone:
		return errors.Join(append(preflightErrs, errs...)...)
	case <-budgetCtx.Done():
		// Deadline fired. Walk the per-manager done channels and append
		// a synthetic error for each Stop that hasn't returned, so the
		// joined error names the offenders. Do NOT wait for them —
		// they are by definition unresponsive.
		stalled := make([]string, 0, len(managers))
		for i, ch := range done {
			select {
			case <-ch:
				// finished; errs[i] is whatever Stop returned (possibly nil).
			default:
				stalled = append(stalled, managers[i].ID)
				errs[i] = fmt.Errorf("deps: Manager %q Stop did not return before shutdown deadline (%v)", managers[i].ID, budgetCtx.Err())
			}
		}
		_ = stalled // names captured in errs already; kept for readability
		return errors.Join(append(preflightErrs, errs...)...)
	}
}

// Len returns the number of registered Managers. Useful for tests and
// for /api/system/status to short-circuit when nothing is wired.
func (r *Registry) Len() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.managers)
}

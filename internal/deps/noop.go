package deps

import (
	"context"
	"fmt"
	"time"
)

// noopDepID is the DependencyID used by NewNoopManager. The matching
// "dep.noop.enabled" Setting is registered in
// internal/settings/noop.go so the contract test's
// "EnabledKey-must-be-registered" invariant is satisfied even when a
// production Registry adopts the noop manager (e.g. as a placeholder
// while a real backend is being implemented). The setting is
// Surfaced=false — operators never see it in the Settings UI.
const noopDepID = "noop"

// NoopManagerOptions tunes the test-only Manager returned by
// NewNoopManager. Every field has a sensible zero default so callers
// can pass an empty struct for the common case.
type NoopManagerOptions struct {
	// ID overrides DependencyID. Defaults to "noop". Multiple noop
	// managers in the same Registry must declare different IDs;
	// callers that need uniqueness should set this.
	ID string
	// Mode is the configured Mode reported in HealthCheck and used by
	// Endpoint to decide which URL to return. Defaults to ModeExternal
	// because the noop manager has no supervisor backing.
	Mode Mode
	// Healthy is the value HealthCheck reports for Healthy.
	Healthy bool
	// Endpoint is the URL Endpoint() returns when EndpointReady is true.
	// Defaults to "http://noop.invalid".
	Endpoint string
	// EndpointReady controls the (ready, reason) tuple Endpoint() returns.
	// Defaults to true (the noop is treated as already-running). Set
	// false to simulate a ModeAuto manager whose supervisor RPC has not
	// returned an address yet, paired with EndpointReason for the
	// not-yet-running message.
	EndpointReady *bool
	// EndpointReason is the reason string Endpoint() returns when
	// EndpointReady is false. Default depends on the Mode:
	// "not yet running" for ModeAuto, "misconfigured: empty endpoint"
	// for ModeExternal. Callers that need a custom message set this.
	EndpointReason string
	// Reason is reported as Health.Reason. Empty by default; set when
	// Healthy is false to give callers a concrete failure mode to
	// assert against in tests.
	Reason string
	// EnabledKey overrides ManagedKeys.EnabledKey. Defaults to
	// "dep.noop.enabled".
	EnabledKey string
	// ModeKey overrides ManagedKeys.ModeKey. Defaults to
	// "dep.noop.mode".
	ModeKey string
	// SupportedModes overrides the declared Modes. Defaults to
	// {ModeAuto, ModeExternal}. Must contain Mode.
	SupportedModes []Mode
	// EnsureErr, if non-nil, is returned from EnsureRunning. Otherwise
	// EnsureRunning succeeds.
	EnsureErr error
	// StopErr, if non-nil, is returned from Stop. Otherwise Stop
	// succeeds.
	StopErr error
	// HealthCheckPanic, if non-empty, makes HealthCheck panic with this
	// string. Used by tests that exercise the cache's panic-recovery
	// path; production callers leave it empty.
	HealthCheckPanic string
}

// NewNoopManager returns a Manager useful for tests and as a
// placeholder Manager in non-production wiring. Every method honors
// the options set in opts and otherwise returns a healthy, idle
// dependency.
func NewNoopManager(opts NoopManagerOptions) Manager {
	if opts.ID == "" {
		opts.ID = noopDepID
	}
	if !opts.Mode.Valid() {
		opts.Mode = ModeExternal
	}
	if opts.Endpoint == "" {
		opts.Endpoint = "http://noop.invalid"
	}
	if opts.EnabledKey == "" {
		opts.EnabledKey = "dep." + opts.ID + ".enabled"
	}
	if opts.ModeKey == "" {
		opts.ModeKey = "dep." + opts.ID + ".mode"
	}
	if len(opts.SupportedModes) == 0 {
		opts.SupportedModes = []Mode{ModeAuto, ModeExternal}
	}
	if !containsMode(opts.SupportedModes, opts.Mode) {
		opts.SupportedModes = append(opts.SupportedModes, opts.Mode)
	}
	return &noopManager{opts: opts}
}

func containsMode(modes []Mode, want Mode) bool {
	for _, m := range modes {
		if m == want {
			return true
		}
	}
	return false
}

type noopManager struct {
	opts NoopManagerOptions
}

func (n *noopManager) DependencyID() string { return n.opts.ID }
func (n *noopManager) DefaultMode() Mode    { return n.opts.Mode }
func (n *noopManager) SupportedModes() []Mode {
	out := make([]Mode, len(n.opts.SupportedModes))
	copy(out, n.opts.SupportedModes)
	return out
}
func (n *noopManager) SettingKeys() ManagedKeys {
	return ManagedKeys{
		EnabledKey: n.opts.EnabledKey,
		ModeKey:    n.opts.ModeKey,
	}
}
func (n *noopManager) EnsureRunning(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("noopManager.EnsureRunning: %w", err)
	}
	return n.opts.EnsureErr
}
func (n *noopManager) HealthCheck(ctx context.Context) Health {
	if n.opts.HealthCheckPanic != "" {
		panic(n.opts.HealthCheckPanic)
	}
	if err := ctx.Err(); err != nil {
		return Health{
			Reported:  n.opts.Mode,
			Effective: n.opts.Mode,
			Healthy:   false,
			Reason:    "context cancelled: " + err.Error(),
			CheckedAt: time.Now(),
		}
	}
	return Health{
		Reported:  n.opts.Mode,
		Effective: n.opts.Mode,
		Healthy:   n.opts.Healthy,
		Reason:    n.opts.Reason,
		CheckedAt: time.Now(),
	}
}
func (n *noopManager) Endpoint() (string, bool, string) {
	// EndpointReady takes precedence when explicitly set: tests that
	// simulate a ModeAuto manager whose supervisor RPC has not yet
	// returned set EndpointReady=&false plus a EndpointReason.
	if n.opts.EndpointReady != nil {
		if *n.opts.EndpointReady {
			return n.opts.Endpoint, true, ""
		}
		reason := n.opts.EndpointReason
		if reason == "" {
			reason = defaultNotReadyReason(n.opts.Mode)
		}
		return "", false, reason
	}
	if n.opts.Endpoint == "" {
		return "", false, defaultNotReadyReason(n.opts.Mode)
	}
	return n.opts.Endpoint, true, ""
}
func (n *noopManager) Stop(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("noopManager.Stop: %w", err)
	}
	return n.opts.StopErr
}

// defaultNotReadyReason picks the operator-facing reason for an empty
// endpoint based on the manager's Mode. ModeAuto is "not yet running"
// (transient, callers retry); ModeExternal is "misconfigured" (the
// user-supplied URL is empty).
func defaultNotReadyReason(m Mode) string {
	switch m {
	case ModeAuto:
		return "not yet running"
	default:
		return "misconfigured: empty endpoint"
	}
}
func (n *noopManager) String() string {
	return fmt.Sprintf("%s@%s", n.opts.ID, n.opts.Mode)
}

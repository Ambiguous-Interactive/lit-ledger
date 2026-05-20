// Package deps defines the per-dependency Manager interface and the
// registry that owns a process-wide, ordered collection of registered
// Manager instances.
//
// A Manager owns the lifecycle, configuration, and health reporting of
// one external dependency the application needs (Calibre, Ollama,
// future LLM backends). Two top-level orthogonal axes drive a Manager's
// behavior:
//
//  1. enabled (bool, separate top-level Setting per dep) — when false,
//     callers MUST short-circuit the Manager: EnsureRunning is skipped,
//     HealthCheck is not invoked, and downstream callers must not assume
//     an Endpoint. The Manager itself never sees the disabled state.
//     The Registry owns the enablement check via the optional
//     EnabledFunc passed to NewRegistry; Registry.Enabled and
//     Registry.AllEnabled expose the result, and Registry.Stop skips
//     disabled managers. When no EnabledFunc is supplied (test default),
//     all managers are treated as enabled.
//  2. Mode — two-state (auto or external). For ModeAuto, EnsureRunning
//     dispatches to the supervisor sidecar via the Phase 4 RPC. For
//     ModeExternal, EnsureRunning is a no-op and Endpoint() returns the
//     user-configured URL.
//
// Health reports BOTH the configured (Reported) and observed
// (Effective) Mode so logs and /api/system/status do not lie when an
// auto-mode dep falls back to external because the supervisor socket
// is unreachable.
//
// Phase 3 ships only the interface and the registry. Phase 3.5 adds
// concrete Calibre and Ollama managers; Phase 4 adds the supervisor
// client EnsureRunning will dispatch to.
package deps

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Mode is a Manager's operational mode. Mode is two-state:
// the per-dep "enabled" toggle is modeled separately (a bool Setting
// short-circuited at the registry layer), so Mode never needs a
// "disabled" sentinel. Storage form is canonical lowercase; ParseMode is
// case-insensitive on input.
//
// IMPORTANT: All reads of dep.*.mode out of app_config MUST go through
// ParseMode before being compared against the constants below. The
// storage column is text and a writer that bypasses the canonical
// pipeline (e.g., a hand-written SQL migration that stamps "AUTO") would
// otherwise produce a value that compares unequal to ModeAuto. Phase 3.5
// wiring will enforce this through a single read path; Phase 3 documents
// the contract here so concrete managers in Phase 3.5 inherit it.
type Mode string

// Mode constants.
const (
	// ModeAuto delegates lifecycle to the supervisor sidecar.
	ModeAuto Mode = "auto"
	// ModeExternal expects the operator to manage the dependency
	// out-of-band; EnsureRunning is a no-op in this mode.
	ModeExternal Mode = "external"
)

// String returns the canonical lowercase form of m.
func (m Mode) String() string { return string(m) }

// Valid reports whether m is one of the two declared Mode values.
func (m Mode) Valid() bool {
	switch m {
	case ModeAuto, ModeExternal:
		return true
	default:
		return false
	}
}

// ParseMode normalizes s and returns the canonical Mode. The match is
// case-insensitive on input; storage stays canonical lowercase via the
// returned value.
func ParseMode(s string) (Mode, error) {
	switch Mode(strings.ToLower(strings.TrimSpace(s))) {
	case ModeAuto:
		return ModeAuto, nil
	case ModeExternal:
		return ModeExternal, nil
	default:
		return "", fmt.Errorf("deps: unknown mode %q (valid values: %q, %q)", s, string(ModeAuto), string(ModeExternal))
	}
}

// Phase is the lifecycle phase the reconciler reports for a dependency.
// The zero value ("") is interpreted by callers as PhaseIdle — a
// just-registered dep that the reconciler has not yet observed. The
// canonical lowercase string forms are stable across releases; both Go
// and TypeScript consumers compare on the constants below.
type Phase string

// Phase constants. The reconciler drives Health.Phase through the
// transitions Idle → Pulling → Starting → Running on success, and
// (Pulling | Running) → Failed → Idle on transient failure. Disabled is
// a steady state used for managers the registry's EnabledFunc rejects.
const (
	// PhaseDisabled marks a manager whose registry-level enable toggle
	// is false. Reported only by the snapshot path; the reconciler
	// never advances a disabled dep.
	PhaseDisabled Phase = "disabled"
	// PhaseIdle is the default zero-value. Either the dep has never
	// been reconciled, or it transitioned out of Failed back into the
	// "waiting for next attempt" gap.
	PhaseIdle Phase = "idle"
	// PhasePulling is set immediately before EnsureRunning runs. The UI
	// renders this with a yellow + spinner pill; activity feed surfaces
	// it as in-flight work.
	PhasePulling Phase = "pulling"
	// PhaseStarting is the brief window between a successful
	// EnsureRunning and the first healthy probe. The UI keeps the
	// yellow pill but drops the spinner.
	PhaseStarting Phase = "starting"
	// PhaseRunning is the steady-state success phase: the most recent
	// HealthCheck reported Healthy=true.
	PhaseRunning Phase = "running"
	// PhaseFailed is the most recent EnsureRunning attempt returned an
	// error. Backoff bookkeeping is internal to the reconciler; this
	// constant is what the UI renders as red.
	PhaseFailed Phase = "failed"
)

// Health is the snapshot a Manager returns from HealthCheck. It is
// JSON-marshallable for /api/system/status and /api/deps. Reported is
// the configured Mode; Effective is the Mode actually in force after
// fallback rules. The two fields differ when, for example, the
// supervisor socket is unreachable and an auto-mode dep silently falls
// back to a user-configured external URL — the difference is what makes
// the system status banner truthful.
type Health struct {
	// Reported is the Mode the user configured. It MUST equal one of
	// SupportedModes for the Manager.
	Reported Mode `json:"reportedMode"`
	// Effective is the Mode actually in force. Differs from Reported
	// when a fallback rule kicks in (supervisor unreachable, configured
	// URL invalid, etc.). Always one of SupportedModes.
	Effective Mode `json:"effectiveMode"`
	// Healthy is true when the dependency is reachable and ready to
	// serve requests in its Effective mode.
	Healthy bool `json:"healthy"`
	// Reason is a short operator-facing string. Empty when Healthy is
	// true; otherwise names the proximate cause ("docker daemon
	// unavailable", "endpoint unreachable", etc.).
	//
	// Reason MUST NOT include unescaped untrusted input. Implementations
	// that include endpoint response text or remote error bodies in
	// Reason MUST sanitize first (strip control characters, truncate to
	// a sane length, redact credentials). The Reason field reaches the
	// frontend via /api/system/status and is rendered as plain text;
	// untrusted bytes leaking here become a UI-rendering hazard.
	Reason string `json:"reason,omitempty"`
	// CheckedAt is the wall-clock time the cache (or the caller) filled
	// in this snapshot. Used by healthCache to compute TTL freshness; a
	// zero value means "not yet stamped".
	CheckedAt time.Time `json:"checkedAt"`
	// Phase is the lifecycle phase the reconciler set for this dep. The
	// zero value ("") is interpreted by callers as [PhaseIdle]; the
	// JSON `omitempty` tag drops the field when no reconciler has yet
	// observed the dep. Managers themselves do not populate Phase —
	// the reconciler stamps it on every reconcile pass and on
	// TriggerEnsure transitions.
	Phase Phase `json:"phase,omitempty"`
	// AttemptStartedAt is the wall-clock time the most recent EnsureRunning
	// attempt began (set by the reconciler on the [PhaseIdle] →
	// [PhasePulling] transition). Zero when no attempt has run. The
	// activity feed reads this to compute "elapsed since pull started"
	// for the in-flight progress bar; never used by Manager
	// implementations directly.
	AttemptStartedAt time.Time `json:"attemptStartedAt,omitempty"`
}

// ManagedKeys describes which app_config keys a Manager owns. The
// registry's contract test reads this struct to assert each declared
// key is registered in internal/settings with the right Kind.
//
// EnabledKey is required: every Manager has a top-level enable toggle
// that the registry consults BEFORE asking the Manager to do anything.
// ModeKey is required for managers that support more than one Mode;
// single-mode managers may leave it empty (no concrete Manager today
// has a single Mode, but the field is future-proofing for, e.g., a
// SaaS-only LLM backend that has no auto path).
type ManagedKeys struct {
	// EnabledKey is the app_config row key whose KindBool value drives
	// the enabled/disabled short-circuit. MUST be non-empty.
	EnabledKey string
	// ModeKey is the app_config row key whose KindEnum value records
	// the configured Mode. May be empty for single-mode managers.
	ModeKey string
	// OptionalKeys lists additional keys the Manager owns whose
	// presence and validity is mode-dependent (e.g., dep.ollama.url is
	// meaningful only in ModeExternal). The contract test does not
	// enforce a Kind on these — the per-Setting registration in
	// internal/settings does.
	OptionalKeys []string
}

// Manager is the per-dependency lifecycle and configuration interface.
//
// Implementations MUST be goroutine-safe: EnsureRunning, HealthCheck,
// Endpoint, Stop may be called concurrently from arbitrary goroutines
// (the registry's Stop fan-out and the health cache both invoke them
// without serializing).
//
// Implementations MUST honor ctx for cancellation; long-running
// supervisor RPCs in particular must abort cleanly when ctx is done.
type Manager interface {
	// DependencyID returns the stable identifier ("calibre", "ollama")
	// used in Settings keys, supervisor RPC DepID, and log lines. MUST
	// be lowercase, non-empty, and unique across registered managers.
	DependencyID() string
	// DefaultMode returns the Mode applied when the user has not
	// configured ModeKey. MUST be in SupportedModes.
	DefaultMode() Mode
	// SupportedModes returns the Modes this Manager understands. MUST
	// be non-empty and contain DefaultMode.
	SupportedModes() []Mode
	// SettingKeys returns the app_config keys this Manager owns. The
	// registry's contract test cross-checks every key against
	// internal/settings.
	SettingKeys() ManagedKeys
	// EnsureRunning starts (in ModeAuto via the supervisor RPC) or
	// validates (in ModeExternal) the dependency. MUST be idempotent:
	// callers may invoke it on every server start and after a
	// configuration change without side effects beyond the first
	// transition. MUST honor ctx.
	EnsureRunning(ctx context.Context) error
	// HealthCheck returns a fresh snapshot. The returned Health.CheckedAt
	// MAY be zero — callers (the healthCache in particular) stamp it.
	HealthCheck(ctx context.Context) Health
	// Endpoint returns the address the application uses to talk to the
	// dependency in its current Effective mode, plus a readiness flag
	// and an operator-facing reason when the address is not yet usable.
	//
	// The three valid return shapes are:
	//
	//   - (url, true, "") — the dependency has a known endpoint. url is
	//     non-empty and ready to be dialed.
	//   - ("", false, "not yet running") — the manager is in ModeAuto
	//     and the supervisor RPC has not returned the assigned address
	//     yet. Callers MUST NOT treat the empty url as a configuration
	//     error; retry after EnsureRunning completes.
	//   - ("", false, "misconfigured: <reason>") — the manager is in
	//     ModeExternal and the user-configured URL is empty or invalid,
	//     OR the manager is in ModeAuto and the supervisor reported a
	//     permanent failure. Callers MUST surface reason to the operator.
	//
	// MUST be safe to call before EnsureRunning. Implementations MUST NOT
	// block on network I/O — Endpoint reads cached state.
	Endpoint() (url string, ready bool, reason string)
	// Stop releases any resources the Manager is holding. For ModeAuto
	// it asks the supervisor to stop the dependency container; for
	// ModeExternal it is a no-op. MUST honor ctx (Stop is invoked from
	// a deadline-bounded shutdown path).
	Stop(ctx context.Context) error
	// String returns a short, human-readable identifier for log lines.
	// Conventional form: DependencyID() + "@" + Mode.
	String() string
}

// dependencyIDPattern is the canonical character set for a Manager's
// DependencyID: a leading lowercase letter followed by any number of
// lowercase letters, digits, or underscores. Dots and dashes are
// disallowed because the ID is concatenated into Settings keys
// ("dep." + id + ".enabled") and a dot would split the key into an
// extra segment that downstream split-on-dot code interprets
// incorrectly. Dashes would survive the concatenation but break
// snake_case grep on app_config keys.
var dependencyIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// validateManagerInvariants checks the structural invariants every
// Manager MUST satisfy before it can be added to a Registry. Returning
// an error (rather than panicking) lets main.go decide whether a
// failure is fatal or recoverable; tests use it directly to assert on
// the message shape.
func validateManagerInvariants(m Manager) error {
	_, err := validateManagerInvariantsWithID(m)
	return err
}

func validateManagerInvariantsWithID(m Manager) (id string, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			id = ""
			err = fmt.Errorf("manager validation panicked: %v", rec)
		}
	}()
	if m == nil {
		return "", errors.New("manager must not be nil")
	}
	if id == "" {
		id = m.DependencyID()
	}
	if id == "" {
		return "", errors.New("dependency id must not be empty")
	}
	if strings.ToLower(id) != id {
		return "", fmt.Errorf("dependency id %q must be lowercase", id)
	}
	if !dependencyIDPattern.MatchString(id) {
		return "", fmt.Errorf("dependency id %q must match %s (lowercase letter start, letters/digits/underscores only — no dots, dashes, or whitespace)", id, dependencyIDPattern.String())
	}

	supported := m.SupportedModes()
	if len(supported) == 0 {
		return "", fmt.Errorf("manager %q: supported modes must not be empty", id)
	}
	seen := make(map[Mode]struct{}, len(supported))
	for _, mode := range supported {
		if !mode.Valid() {
			return "", fmt.Errorf("manager %q: supported modes contains invalid mode %q", id, mode)
		}
		if _, dup := seen[mode]; dup {
			return "", fmt.Errorf("manager %q: supported modes lists %q more than once", id, mode)
		}
		seen[mode] = struct{}{}
	}

	defMode := m.DefaultMode()
	if !defMode.Valid() {
		return "", fmt.Errorf("manager %q: default mode %q is not a valid Mode", id, defMode)
	}
	if _, ok := seen[defMode]; !ok {
		return "", fmt.Errorf("manager %q: default mode %q is not in supported modes %v", id, defMode, supported)
	}

	keys := m.SettingKeys()
	if keys.EnabledKey == "" {
		return "", fmt.Errorf("manager %q: enabled key must not be empty", id)
	}
	return id, nil
}

// supportedModesSorted returns SupportedModes in canonical order
// (ModeAuto first, ModeExternal second) so logs and JSON dumps are
// stable regardless of how the Manager declares them. Internal helper
// shared by Registry.All and the contract test.
//
// TODO(phase-6): consume in /api/deps response so the frontend can
// render mode pickers in canonical order without re-sorting client-side.
func supportedModesSorted(modes []Mode) []Mode {
	canonical := []Mode{ModeAuto, ModeExternal}
	out := make([]Mode, 0, len(modes))
	have := make(map[Mode]struct{}, len(modes))
	for _, m := range modes {
		have[m] = struct{}{}
	}
	for _, m := range canonical {
		if _, ok := have[m]; ok {
			out = append(out, m)
		}
	}
	// Append any mode the Manager declares that is not in the canonical
	// list (future-proofing for, e.g., a "containerized-but-not-
	// supervised" mode). Stable-sort to keep output deterministic.
	extra := make([]Mode, 0)
	for _, m := range modes {
		if m == ModeAuto || m == ModeExternal {
			continue
		}
		extra = append(extra, m)
	}
	sort.Slice(extra, func(i, j int) bool { return string(extra[i]) < string(extra[j]) })
	out = append(out, extra...)
	return out
}

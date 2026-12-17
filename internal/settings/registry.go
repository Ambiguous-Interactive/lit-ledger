// Package settings is the source of truth for every user-tunable
// app_config key the application exposes.
//
// The registry has three jobs that downstream features depend on:
//
//  1. Settings search: every Setting carries a Label/Description/Group
//     so the UI can fuzzy-match user queries against a static index.
//  2. Reset to defaults: every Setting declares its canonical Default
//     value and a Resetable flag so the API can revert a key without
//     reaching into per-feature code.
//  3. Wizard / dependency wiring: WizardStep and KindDependency carry
//     enough metadata that the wizard step components and the Phase 3
//     auto-host dependency manager read their schema from here instead
//     of duplicating literal keys in TypeScript and Go.
//
// Registration is intended to happen from package init() in feature
// subpackages (Phase 2) so the global registry is finalized before any
// HTTP handler runs. Register panics on misuse to surface programmer
// errors at init time rather than as silent runtime drift.
//
// FormatDefault, Validate, and the Kind/Sensitivity tables live in
// validate.go to keep this file focused on the registry surface area.
package settings

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Sensitivity controls how a Setting's value is exposed via /api/config.
type Sensitivity int

// Sensitivity levels for registered settings.
const (
	// SensPublic values are returned in plaintext via /api/config list
	// endpoints.
	SensPublic Sensitivity = iota
	// SensRedactInList values are returned as "***" by list endpoints
	// and only readable via per-key fetches.
	SensRedactInList
	// SensSecret values are never returned via /api/config; they are
	// only consulted server-side or surfaced via dedicated test
	// actions.
	SensSecret
)

// Kind classifies a Setting's expected value shape.
type Kind int

// Kind values for registered settings. Each kind drives kind-specific
// validation in Validate and serialization in FormatDefault.
const (
	KindString Kind = iota
	KindBool
	KindInt
	KindURL
	KindPath
	KindEnum
	KindJSON
	// KindDependency is reserved for dependency-manager owned keys
	// (Phase 3). The generic FormatDefault path refuses to format a
	// KindDependency default — callers must consult the dependency
	// manager (deps.Manager.SettingKeys) for those values.
	KindDependency
	// KindRatio is a normalized [0.0, 1.0] floating-point value stored
	// as its 2-decimal canonical string form (e.g. "0.85"). The frontend
	// renders these settings as a slider + numeric override pair; the
	// 2-decimal canonicalization keeps storage idempotent across a
	// slider drag and a typed entry. The validator runs as a built-in
	// (no per-Setting Validator wiring required); the canonicalizer
	// runs from Normalize so the API handler's pre-persist Normalize
	// step pins the stored form.
	KindRatio
)

// EnumOption is one selectable value for a KindEnum Setting.
type EnumOption struct {
	Value string
	Label string
}

// Setting is a typed description of a single app_config key.
//
// Setting is registered once per process (at init() time) and the global
// registry returned by All / Get is read-only thereafter; do not mutate
// fields on a returned Setting.
//
// KindEnum match is case-sensitive — Options must enumerate the exact
// stored form. KindBool is normalized to lowercase before validation by
// Normalize; the API handler is expected to call Normalize before
// persisting so storage stays case-stable. KindInt is unbounded; bounded
// integer settings should provide a custom Validator that enforces the
// range.
type Setting struct {
	// Key is the app_config row key. It MUST match exactly the literal
	// passed to ConfigRepository / ConfigService.
	Key string
	// Kind classifies the value shape. See Kind constants.
	Kind Kind
	// Group is a UI grouping label (e.g. "Calibre", "External APIs").
	Group string
	// Label is the short, English-language display label.
	Label string
	// Description is the longer English-language description shown
	// under the field. Indexed by the search hook.
	Description string
	// Default is the typed default value. nil means "no default" and
	// Defaults() will skip this key. Callers MUST use untyped nil
	// (`Default: nil`); a typed nil pointer (`Default: (*T)(nil)`) reads
	// as non-nil under interface comparison and will produce surprising
	// FormatDefault failures at registration.
	Default any
	// Required is true when an empty stored value is invalid. Required
	// keys with Default==nil are allowed (the UI prompts the user).
	Required bool
	// WizardStep matches a config.WizardStep value when the Setting is
	// rendered in the setup wizard, "" otherwise. Stored as a string to
	// keep this package free of an internal/config import (avoiding an
	// import cycle); downstream callers compare the value to
	// config.StepCalibre etc.
	//
	// TODO(phase-2): validate against config.WizardStep enum once
	// subpackage registrations exist (the per-feature subpackages can
	// reference config without inducing a cycle in this root package).
	WizardStep string
	// Options enumerates the valid values for KindEnum settings.
	Options []EnumOption
	// Validator is an optional caller-supplied validator that operates
	// on the raw stored string form. Run after kind-specific validation.
	Validator func(value string) error
	// Surfaced is true when the Setting is rendered in the Settings UI.
	// False settings still flow through validation/reset but are
	// invisible to end users (e.g. wizard_state).
	Surfaced bool
	// Resetable is true when POST /api/config/reset is permitted to
	// rewrite this key to its default. Wizard state, auto-generated
	// keys, and irreversible flags set this to false.
	//
	// Resetable=false is also used for keys whose "reset" semantics is
	// row-deletion rather than overwrite — Phase 6 will introduce a
	// ResetMode field to model this. Today, callers of /api/config/reset
	// must skip these keys.
	Resetable bool
	// Sensitivity controls /api/config exposure; see Sensitivity.
	Sensitivity Sensitivity
	// TestOnly is true for entries that exist solely to satisfy contract
	// tests — for example, the dep.noop.* keys backing the test fake
	// exported by internal/deps. TestOnly entries MUST NOT surface to
	// end-users via /api/config or the generated TS mirror; they are
	// invisible to production code paths even when Surfaced is true.
	//
	// Production-visible Settings MUST leave this field false. The
	// generator (cmd/generate-settings-registry) skips TestOnly entries
	// so the frontend never sees them, and the API layer is expected to
	// filter them out of /api/config list responses (TODO(phase-6):
	// internal/api/config.go must consult settings.All() and drop
	// TestOnly entries before returning the list — Phase 6 wiring).
	TestOnly bool
}

// deepCopy returns a copy of s whose Options slice is freshly allocated.
// All other fields are scalar or read-only references (string, function
// values, interface{} for Default). The registry treats Default as
// read-only by contract; callers who store mutable types in Default are
// already outside the supported envelope.
//
// MAINTAINER: when adding a new reference-typed field to Setting (slice,
// map, pointer to mutable struct), extend deepCopy so the registry's
// in-memory view cannot be mutated by callers of Get / All. Tests in
// registry_review_test.go (TestSettingDeepCopyIsolation) exercise the
// invariant — extend them to cover the new field too.
func (s Setting) deepCopy() Setting {
	if len(s.Options) == 0 {
		s.Options = nil
		return s
	}
	opts := make([]EnumOption, len(s.Options))
	copy(opts, s.Options)
	s.Options = opts
	return s
}

var (
	registryMu sync.RWMutex
	registry   = map[string]Setting{}
)

// Register adds s to the global registry. Panics on:
//
//   - empty Key
//   - duplicate Key
//   - unrecognized Kind
//   - KindEnum without Options or with a non-string / out-of-Options
//     Default
//   - KindDependency with Resetable=true (dependency keys are owned by
//     deps.Manager.SettingKeys; resets flow through the manager-specific
//     path, not the generic Defaults())
//   - a Default whose Go type does not match the declared Kind, or whose
//     formatted form fails Validate (caught at registration so type
//     mismatches surface at init() rather than at first /api/config/reset)
//
// Intended to be called from a package init() so registration completes
// before any HTTP handler runs. The Setting is defensively deep-copied
// before insertion: callers may mutate their Setting literal afterward
// without affecting the registry's view.
func Register(s Setting) {
	if err := validateRegistration(s); err != nil {
		panic(fmt.Errorf("settings.Register(%q): %w; check the Setting literal at the call site", s.Key, err))
	}

	registryMu.Lock()
	defer registryMu.Unlock()

	if _, exists := registry[s.Key]; exists {
		panic(fmt.Errorf("settings.Register(%q): duplicate key; remove one of the registrations or rename the key", s.Key))
	}
	registry[s.Key] = s.deepCopy()
}

// MustRegisterAll registers every Setting in settings, panicking on the
// first invalid entry. Equivalent to calling Register in a loop; useful
// for subpackages that declare a static slice of registrations.
func MustRegisterAll(settings ...Setting) {
	for _, s := range settings {
		Register(s)
	}
}

// All returns every registered Setting, sorted by Key. The returned
// slice contains deep copies (independent Options backing storage); the
// caller may freely mutate any returned Setting without affecting the
// registry's view.
func All() []Setting {
	registryMu.RLock()
	defer registryMu.RUnlock()

	out := make([]Setting, 0, len(registry))
	for _, s := range registry {
		out = append(out, s.deepCopy())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// Get returns the Setting registered under key, or false if no such key
// is registered. The returned Setting is a deep copy and may be safely
// mutated by the caller without affecting the registry.
func Get(key string) (Setting, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()

	s, ok := registry[key]
	if !ok {
		return Setting{}, false
	}
	return s.deepCopy(), true
}

// Defaults returns a map of every Resetable=true Setting's Key to its
// canonical app_config string form. Settings with Default==nil are
// omitted ("no default to reset to").
//
// Credential semantics (canonical phrasing — kept in sync with
// ResetAll and ResetKey in `internal/api/config_reset.go`): settings
// with `Sensitivity >= SensRedactInList` (credentials: API keys,
// tokens, secrets) are preserved across a reset unless the caller
// explicitly passes `includeSecrets=true`. The opt-in is the user's
// affirmative consent to wipe credentials. Concretely, this function
// OMITS such keys from its returned map when `includeSecrets=false`,
// so an API key (SensRedactInList) and a SensSecret value are both
// treated as the same class of "must not be silently wiped". Sensitivity
// ordering is enforced by the const block at the top of this file
// (SensPublic < SensRedactInList < SensSecret) so the `>=` comparison
// is stable.
//
// FormatDefault does the per-Kind serialization. KindDependency entries
// with Resetable=true are rejected at Register time by
// validateRegistration AND re-checked by frozenSettingViolation, so the
// generic registry path never sees one here. As a belt-and-suspenders
// guard against a future regression (e.g. someone bypassing Register
// via reflection), an ErrKindNotResetable from FormatDefault is treated
// as "skip this key" rather than a panic. Any other FormatDefault
// failure is a programmer error and panics with a message that points
// the reader back at the Register/frozenSettingViolation enforcement.
func Defaults(includeSecrets bool) map[string]string {
	registryMu.RLock()
	defer registryMu.RUnlock()

	out := make(map[string]string, len(registry))
	for key, s := range registry {
		if !s.Resetable {
			continue
		}
		if s.Sensitivity >= SensRedactInList && !includeSecrets {
			continue
		}
		formatted, ok, err := FormatDefault(s)
		if err != nil {
			if errors.Is(err, ErrKindNotResetable) {
				// Defensive: validateRegistration / frozenSettingViolation
				// should have rejected this combination at Register time.
				continue
			}
			panic(fmt.Errorf("settings.Defaults: formatting default for %q: %w (this should have been rejected at Register; check validateRegistration / frozenSettingViolation)", key, err))
		}
		if !ok {
			continue
		}
		out[key] = formatted
	}
	return out
}

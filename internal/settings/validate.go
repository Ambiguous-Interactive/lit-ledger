package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// ErrKindNotResetable is returned by FormatDefault when the registered
// Kind is not formattable through the generic registry path. Today only
// KindDependency has this property; dependency keys are owned by
// deps.Manager.SettingKeys (Phase 3) and the registry refuses to
// fabricate a default that would race with the manager's own state.
var ErrKindNotResetable = errors.New("kind cannot be reset via the generic registry path")

// FormatDefault converts s.Default to the canonical string form stored
// in the app_config table. Returns ("", false, nil) if no default is
// declared (s.Default == nil). Returns ErrKindNotResetable for
// KindDependency.
//
// Per-kind rules:
//
//   - KindBool: "true" / "false"
//   - KindString, KindURL, KindPath, KindEnum: the string value itself
//   - KindInt: strconv.Itoa
//   - KindJSON: json.Marshal of the typed default
//   - KindDependency: ErrKindNotResetable
func FormatDefault(s Setting) (string, bool, error) {
	if s.Default == nil {
		return "", false, nil
	}
	switch s.Kind {
	case KindString, KindURL, KindPath, KindEnum:
		v, ok := s.Default.(string)
		if !ok {
			return "", false, fmt.Errorf("setting %q: kind %v requires a string Default, got %T", s.Key, s.Kind, s.Default)
		}
		return v, true, nil
	case KindBool:
		v, ok := s.Default.(bool)
		if !ok {
			return "", false, fmt.Errorf("setting %q: bool setting requires a bool Default, got %T", s.Key, s.Default)
		}
		return strconv.FormatBool(v), true, nil
	case KindInt:
		v, ok := s.Default.(int)
		if !ok {
			return "", false, fmt.Errorf("setting %q: int setting requires an int Default, got %T", s.Key, s.Default)
		}
		return strconv.Itoa(v), true, nil
	case KindJSON:
		raw, err := json.Marshal(s.Default)
		if err != nil {
			return "", false, fmt.Errorf("setting %q: marshaling json default: %w", s.Key, err)
		}
		return string(raw), true, nil
	case KindDependency:
		return "", false, fmt.Errorf("setting %q: %w", s.Key, ErrKindNotResetable)
	default:
		return "", false, fmt.Errorf("setting %q: unknown kind %v", s.Key, s.Kind)
	}
}

// Validate runs kind-specific validation on value first (cheap, fast-
// fail) and then s.Validator if set. value is the raw string as stored
// in app_config. KindPath is intentionally NOT validated here:
// filesystem checks (existence, writability, OS-specific path shape)
// belong in the caller because they have side effects the registry
// refuses to take on.
func Validate(s Setting, value string) error {
	if err := validateKind(s, value); err != nil {
		return err
	}
	if s.Validator != nil {
		return s.Validator(value)
	}
	return nil
}

// Normalize returns value transformed to its canonical stored form for
// the given Setting. Today Normalize lowercases KindBool values so
// stored "True"/"TRUE" don't drift from "true"; every other Kind is
// passed through unchanged. Callers (the API handler in particular)
// should call Normalize before persisting so storage stays case-stable
// and idempotent.
func Normalize(s Setting, value string) string {
	if s.Kind == KindBool {
		return strings.ToLower(value)
	}
	return value
}

func validateKind(s Setting, value string) error {
	switch s.Kind {
	case KindBool:
		// Lowercase before comparison so "True"/"TRUE" round-trips
		// through Normalize without raising.
		lower := strings.ToLower(value)
		if lower != "true" && lower != "false" {
			return fmt.Errorf("setting %q: bool value must be \"true\" or \"false\" (case-insensitive), got %q", s.Key, value)
		}
	case KindInt:
		if _, err := strconv.Atoi(value); err != nil {
			return fmt.Errorf("setting %q: int value %q is not a valid integer: %w", s.Key, value, err)
		}
	case KindURL:
		u, err := url.Parse(value)
		if err != nil {
			return fmt.Errorf("setting %q: url value %q is not a valid URL: %w", s.Key, value, err)
		}
		if u.Host == "" {
			return fmt.Errorf("setting %q: url value %q has no host", s.Key, value)
		}
		// Scheme allowlist: only http/https are accepted. Other schemes
		// (file://, javascript:, gopher://) routinely surface as XSS or
		// SSRF vectors when ingested by frontend redirectors or backend
		// HTTP clients. Settings that need a non-http scheme should use
		// KindString with a custom Validator instead.
		switch u.Scheme {
		case "http", "https":
		default:
			return fmt.Errorf("setting %q: url scheme %q is not allowed (only \"http\" or \"https\")", s.Key, u.Scheme)
		}
	case KindEnum:
		for _, opt := range s.Options {
			if opt.Value == value {
				return nil
			}
		}
		return fmt.Errorf("setting %q: enum value %q is not in declared Options", s.Key, value)
	case KindString, KindPath, KindJSON, KindDependency:
		// String/Path are caller-validated; JSON is structural and the
		// registry does not enforce a schema; Dependency keys are owned
		// by deps.Manager.
		return nil
	default:
		return fmt.Errorf("setting %q: unknown kind %v", s.Key, s.Kind)
	}
	return nil
}

// validateRegistration enforces invariants checked at Register time.
// Returning errors (rather than panicking inline) keeps the panic path
// in Register short and gives tests a way to assert on the message
// shape.
//
// Closing the storage cycle: when Default != nil, this validator runs
// FormatDefault followed by Validate so a Default whose Go type doesn't
// match the declared Kind, or whose serialized form fails kind
// validation, is rejected at init() rather than surfacing later from
// Defaults() or POST /api/config/reset.
func validateRegistration(s Setting) error {
	if s.Key == "" {
		return errors.New("setting key must not be empty; every Setting needs a stable app_config row key")
	}
	if s.Kind < KindString || s.Kind > KindDependency {
		return fmt.Errorf("setting kind %d is not a recognized settings.Kind value", int(s.Kind))
	}
	if s.Kind == KindDependency && s.Resetable {
		return errors.New("dependency settings cannot have Resetable=true; dependency keys are owned by deps.Manager and reset via the dependency-specific path, not the generic Defaults()")
	}
	if s.Kind == KindEnum {
		if len(s.Options) == 0 {
			return errors.New("enum settings require at least one EnumOption in Options")
		}
		if s.Default != nil {
			defaultStr, ok := s.Default.(string)
			if !ok {
				return fmt.Errorf("enum default must be a string, got %T", s.Default)
			}
			if !enumOptionMatches(s.Options, defaultStr) {
				return fmt.Errorf("enum default %q is not in declared Options", defaultStr)
			}
		}
	}
	// Resetable=true with no Default and not Required is an
	// unsatisfiable shape: POST /api/config/reset would have nothing to
	// revert the key to. Catching this at Register fails init() fast;
	// frozenSettingViolation re-checks the same invariant on the
	// FROZEN registry (defense-in-depth against a future caller that
	// bypasses Register, e.g. through reflection).
	if !s.Required && s.Default == nil && s.Resetable {
		return fmt.Errorf("resetable settings with Required=false and Default=nil must choose one for %q: set Required=true, supply a Default, or mark Resetable=false", s.Key)
	}
	if s.Default != nil {
		// KindDependency Defaults are NOT advisory — they are forbidden.
		// The Phase 5 TS mirror (cmd/generate-settings-registry) emits
		// `default: null` for every KindDependency entry regardless of
		// what the registration carries, on the rationale that the
		// dependency manager owns the live value and any hint stored
		// here would lie about its origin to TS consumers. Earlier
		// drafts of validateRegistration tolerated a non-nil Default
		// here as a "hint", but that turns the generator's silent drop
		// into hidden behavior. Reject it at Register so the
		// registration site gets a fast, loud error instead.
		// frozenSettingViolation in registry_contract_test.go mirrors
		// the same rule as defense-in-depth.
		if s.Kind == KindDependency {
			return fmt.Errorf("dependency settings must have Default=nil; the dependency manager owns the live value, and any Default would be dropped silently by the TS mirror")
		}
		formatted, _, err := FormatDefault(s)
		if err != nil {
			return fmt.Errorf("formatting default at registration: %w", err)
		}
		if err := Validate(s, formatted); err != nil {
			return fmt.Errorf("default %q does not pass kind validation: %w", formatted, err)
		}
	}
	return nil
}

func enumOptionMatches(options []EnumOption, value string) bool {
	for _, opt := range options {
		if opt.Value == value {
			return true
		}
	}
	return false
}

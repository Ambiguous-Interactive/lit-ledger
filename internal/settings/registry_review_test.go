package settings

import (
	"sort"
	"strings"
	"testing"
)

// TestRegisterRejectsDependencyResetable pins B2: validateRegistration
// must refuse a KindDependency setting with Resetable=true. Dependency
// keys are owned by deps.Manager; the generic Defaults() path can't
// produce a value safely.
func TestRegisterRejectsDependencyResetable(t *testing.T) {
	cases := []struct {
		name       string
		setting    Setting
		wantSubstr string
	}{
		{
			name: "dependency cannot be resetable",
			setting: Setting{
				Key:       "dep.calibre.binary",
				Kind:      KindDependency,
				Resetable: true,
			},
			wantSubstr: "dependency settings cannot have Resetable=true",
		},
		{
			name: "dependency non-resetable accepted",
			setting: Setting{
				Key:       "dep.calibre.binary",
				Kind:      KindDependency,
				Resetable: false,
			},
		},
		{
			// Phase-5 finding #5: a non-nil Default on a KindDependency
			// entry was previously silently tolerated, which paired
			// poorly with the TS mirror's behavior of dropping the
			// value. validateRegistration now rejects the combination.
			name: "dependency cannot have non-nil default",
			setting: Setting{
				Key:     "dep.calibre.binary",
				Kind:    KindDependency,
				Default: "calibre",
			},
			wantSubstr: "dependency settings must have Default=nil",
		},
		{
			name: "dependency with nil default accepted",
			setting: Setting{
				Key:     "dep.calibre.nilok",
				Kind:    KindDependency,
				Default: nil,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withFreshRegistry(t)

			defer func() {
				r := recover()
				if tc.wantSubstr == "" {
					if r != nil {
						t.Fatalf("unexpected panic: %v", r)
					}
					return
				}
				if r == nil {
					t.Fatalf("expected panic with %q, got none", tc.wantSubstr)
				}
				err, _ := r.(error)
				if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("panic %v does not contain %q", r, tc.wantSubstr)
				}
			}()

			Register(tc.setting)
		})
	}
}

// TestRegisterRejectsDefaultTypeMismatch pins I1: a Default whose Go
// type does not match the declared Kind, or whose serialized form
// fails kind validation, must panic at Register rather than at first
// Defaults() / reset call.
func TestRegisterRejectsDefaultTypeMismatch(t *testing.T) {
	cases := []struct {
		name       string
		setting    Setting
		wantSubstr string
	}{
		{
			name: "bool default as string panics at register",
			setting: Setting{
				Key:     "test.bool",
				Kind:    KindBool,
				Default: "true",
			},
			wantSubstr: "requires a bool Default",
		},
		{
			name: "int default as int64 panics at register",
			setting: Setting{
				Key:     "test.int",
				Kind:    KindInt,
				Default: int64(5),
			},
			wantSubstr: "requires an int Default",
		},
		{
			name: "enum default as int panics at register",
			setting: Setting{
				Key:     "test.enum",
				Kind:    KindEnum,
				Default: 42,
				Options: []EnumOption{{Value: "a", Label: "A"}},
			},
			wantSubstr: "enum default must be a string",
		},
		{
			name: "url default with disallowed scheme panics",
			setting: Setting{
				Key:     "test.url",
				Kind:    KindURL,
				Default: "ftp://example.com",
			},
			wantSubstr: "scheme \"ftp\" is not allowed",
		},
		{
			name: "url default with no host panics",
			setting: Setting{
				Key:     "test.url.empty",
				Kind:    KindURL,
				Default: "http://",
			},
			wantSubstr: "has no host",
		},
		{
			// file:// is a known SSRF / local-file-disclosure vector
			// when ingested by HTTP clients that follow redirects.
			name: "url default with file scheme panics",
			setting: Setting{
				Key:     "test.url.file",
				Kind:    KindURL,
				Default: "file://x",
			},
			wantSubstr: "scheme \"file\" is not allowed",
		},
		{
			// javascript: parses as an opaque URL with empty Host;
			// the host check fires before the scheme allowlist would.
			// Either failure mode keeps the XSS vector out.
			name: "url default with javascript scheme panics",
			setting: Setting{
				Key:     "test.url.javascript",
				Kind:    KindURL,
				Default: "javascript:alert(1)",
			},
			wantSubstr: "has no host",
		},
		{
			// data: opaque URLs likewise have no Host; the host check
			// rejects them before the scheme allowlist is consulted.
			name: "url default with data scheme panics",
			setting: Setting{
				Key:     "test.url.data",
				Kind:    KindURL,
				Default: "data:text/plain,abc",
			},
			wantSubstr: "has no host",
		},
		{
			// gopher:// surfaces in classic SSRF chains; the scheme
			// allowlist must keep it out.
			name: "url default with gopher scheme panics",
			setting: Setting{
				Key:     "test.url.gopher",
				Kind:    KindURL,
				Default: "gopher://x",
			},
			wantSubstr: "scheme \"gopher\" is not allowed",
		},
		{
			name: "string default with int type panics",
			setting: Setting{
				Key:     "test.string",
				Kind:    KindString,
				Default: 42,
			},
			wantSubstr: "requires a string Default",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withFreshRegistry(t)

			defer func() {
				r := recover()
				if r == nil {
					t.Fatalf("expected panic with %q, got none", tc.wantSubstr)
				}
				err, _ := r.(error)
				if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("panic %v does not contain %q", r, tc.wantSubstr)
				}
			}()

			Register(tc.setting)
		})
	}
}

// TestRegisterRejectsResetableWithoutDefault pins I1-followup: a
// Setting with Resetable=true, Required=false, and Default=nil is an
// unsatisfiable shape (POST /api/config/reset would have nothing to
// revert to), so validateRegistration must panic at Register rather
// than letting frozenSettingViolation surface the failure later in
// CI. The rule lives in BOTH validateRegistration and
// frozenSettingViolation as defense-in-depth.
func TestRegisterRejectsResetableWithoutDefault(t *testing.T) {
	cases := []struct {
		name       string
		setting    Setting
		wantPanic  bool
		wantSubstr string
	}{
		{
			name: "resetable without default panics",
			setting: Setting{
				Key:       "test.needs_default",
				Kind:      KindString,
				Resetable: true,
				Required:  false,
				Default:   nil,
			},
			wantPanic:  true,
			wantSubstr: "resetable settings with Required=false and Default=nil must choose one",
		},
		{
			name: "required without default ok",
			setting: Setting{
				Key:       "test.required_no_default",
				Kind:      KindString,
				Resetable: true,
				Required:  true,
				Default:   nil,
			},
			wantPanic: false,
		},
		{
			name: "non-resetable without default ok",
			setting: Setting{
				Key:       "test.nonresetable_no_default",
				Kind:      KindString,
				Resetable: false,
				Required:  false,
				Default:   nil,
			},
			wantPanic: false,
		},
		{
			name: "resetable with default ok",
			setting: Setting{
				Key:       "test.resetable_with_default",
				Kind:      KindString,
				Resetable: true,
				Required:  false,
				Default:   "value",
			},
			wantPanic: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withFreshRegistry(t)

			defer func() {
				r := recover()
				if !tc.wantPanic {
					if r != nil {
						t.Fatalf("unexpected panic: %v", r)
					}
					return
				}
				if r == nil {
					t.Fatalf("expected panic with %q, got none", tc.wantSubstr)
				}
				err, _ := r.(error)
				if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
					t.Fatalf("panic %v does not contain %q", r, tc.wantSubstr)
				}
			}()

			Register(tc.setting)
		})
	}
}

// TestSettingDeepCopyIsolation pins I2: Register, Get, and All return
// Setting values whose Options slice is independent of the registry's
// backing storage, so mutations on a returned Setting cannot corrupt
// subsequent reads.
func TestSettingDeepCopyIsolation(t *testing.T) {
	withFreshRegistry(t)

	original := Setting{
		Key:  "test.enum",
		Kind: KindEnum,
		Options: []EnumOption{
			{Value: "a", Label: "A"},
			{Value: "b", Label: "B"},
		},
		Default: "a",
	}
	Register(original)

	// Mutate the caller's literal AFTER Register; the registry's view
	// must be unaffected (covers N6 — defensive copy on the way in).
	original.Options[0].Value = "MUTATED-CALLER"

	first, ok := Get("test.enum")
	if !ok {
		t.Fatalf("Get: not found")
	}
	if first.Options[0].Value != "a" {
		t.Fatalf("Register did not deep-copy Options: got %q", first.Options[0].Value)
	}

	// Mutate the returned Setting; the registry's view must be
	// unaffected (covers I2 — Get returns a copy).
	first.Options[0].Value = "MUTATED-FIRST"

	second, ok := Get("test.enum")
	if !ok {
		t.Fatalf("Get: not found on second call")
	}
	if second.Options[0].Value != "a" {
		t.Fatalf("Get returned shared backing storage: got %q after mutation", second.Options[0].Value)
	}

	// Same invariant via All().
	all := All()
	for i := range all {
		if all[i].Key == "test.enum" {
			all[i].Options[0].Value = "MUTATED-ALL"
		}
	}
	third, _ := Get("test.enum")
	if third.Options[0].Value != "a" {
		t.Fatalf("All() returned shared backing storage: got %q", third.Options[0].Value)
	}
}

// TestNormalize covers I3: KindBool values are lowercased so storage
// stays case-stable; every other Kind is passed through unchanged.
func TestNormalize(t *testing.T) {
	cases := []struct {
		name    string
		setting Setting
		input   string
		want    string
	}{
		{name: "bool lowercase passthrough", setting: Setting{Kind: KindBool}, input: "true", want: "true"},
		{name: "bool mixed case lowered", setting: Setting{Kind: KindBool}, input: "True", want: "true"},
		{name: "bool upper case lowered", setting: Setting{Kind: KindBool}, input: "TRUE", want: "true"},
		{name: "string preserved", setting: Setting{Kind: KindString}, input: "Mixed Case", want: "Mixed Case"},
		{name: "url preserved", setting: Setting{Kind: KindURL}, input: "https://Example.com/Path", want: "https://Example.com/Path"},
		{name: "enum preserved (I4a: case-sensitive)", setting: Setting{Kind: KindEnum}, input: "Auto", want: "Auto"},
		{name: "int preserved", setting: Setting{Kind: KindInt}, input: "42", want: "42"},
		{name: "json preserved", setting: Setting{Kind: KindJSON}, input: `{"A":1}`, want: `{"A":1}`},
		{name: "path preserved", setting: Setting{Kind: KindPath}, input: "/Some/Path", want: "/Some/Path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Normalize(tc.setting, tc.input)
			if got != tc.want {
				t.Fatalf("Normalize(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestLegacyKeysRegistered pins N5: the nine pre-existing app_config
// keys captured by legacy.go must remain registered as long as the
// rest of the codebase references them. The contract test catches
// missing keys via the AST walk; this test is a higher-level invariant
// that survives even if the AST walker were temporarily disabled.
func TestLegacyKeysRegistered(t *testing.T) {
	wantKeys := []string{
		"calibre_enabled",
		"data_directory_override",
		"google_books_api_key",
		"mega_library_backup",
		"tastedive_api_key",
		"vapid_private_key",
		"vapid_public_key",
		"wizard_completed",
		"wizard_state",
	}
	sort.Strings(wantKeys)

	for _, key := range wantKeys {
		t.Run(key, func(t *testing.T) {
			if _, ok := Get(key); !ok {
				t.Fatalf("legacy app_config key %q is not registered; was legacy.go modified?", key)
			}
		})
	}
}

// TestFrozenSettingViolationCredentialSuffixes covers N9: keys whose
// names end in credential-shaped suffixes must declare at least
// SensRedactInList. We exercise the violation reporter directly via a
// withFreshRegistry-installed Setting that intentionally violates the
// rule.
func TestFrozenSettingViolationCredentialSuffixes(t *testing.T) {
	cases := []struct {
		name       string
		setting    Setting
		wantSubstr string
	}{
		{
			name: "api_key requires redaction",
			setting: Setting{
				Key:         "leaky.something_api_key",
				Kind:        KindString,
				Default:     "",
				Sensitivity: SensPublic,
			},
			wantSubstr: "requires Sensitivity >= SensRedactInList",
		},
		{
			name: "secret requires redaction",
			setting: Setting{
				Key:         "leaky.foo_secret",
				Kind:        KindString,
				Default:     "",
				Sensitivity: SensPublic,
			},
			wantSubstr: "requires Sensitivity >= SensRedactInList",
		},
		{
			name: "private_key requires redaction",
			setting: Setting{
				Key:         "leaky.foo_private_key",
				Kind:        KindString,
				Default:     "",
				Sensitivity: SensPublic,
			},
			wantSubstr: "requires Sensitivity >= SensRedactInList",
		},
		{
			name: "api_key with redaction passes",
			setting: Setting{
				Key:         "ok.something_api_key",
				Kind:        KindString,
				Default:     "",
				Sensitivity: SensRedactInList,
			},
			wantSubstr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withFreshRegistry(t)
			Register(tc.setting)
			// Single source of truth: CredentialSuffixViolation lives in
			// credentials.go and is shared with the cross-package
			// contract test. Adding a new credential suffix only
			// requires touching that production file — both test suites
			// pick it up automatically.
			got := CredentialSuffixViolation(tc.setting)
			if tc.wantSubstr == "" {
				if got != "" {
					t.Fatalf("expected no violation, got %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.wantSubstr) {
				t.Fatalf("violation %q does not contain %q", got, tc.wantSubstr)
			}
		})
	}
}

// TestDefaultsSkipsKindNotResetable pins N12: Defaults() must continue
// past an ErrKindNotResetable rather than panic, even if a future
// regression bypasses Register's KindDependency-Resetable rejection.
// We use the test helpers to install such a setting directly into the
// registry without going through Register.
func TestDefaultsSkipsKindNotResetable(t *testing.T) {
	withFreshRegistry(t)

	// Inject a malformed entry by direct registry manipulation —
	// simulating a hypothetical future bypass of Register's checks.
	registryMu.Lock()
	registry["dep.bypass.example"] = Setting{
		Key:       "dep.bypass.example",
		Kind:      KindDependency,
		Default:   "anything",
		Resetable: true,
	}
	registry["normal.key"] = Setting{
		Key:       "normal.key",
		Kind:      KindString,
		Default:   "ok",
		Resetable: true,
	}
	registryMu.Unlock()

	// Defaults must NOT panic; the dependency entry is silently
	// skipped (per N12) and the normal entry round-trips.
	got := Defaults(false)
	if _, present := got["dep.bypass.example"]; present {
		t.Fatalf("Defaults included a KindDependency Resetable bypass entry: %v", got)
	}
	if got["normal.key"] != "ok" {
		t.Fatalf("Defaults skipped normal entry alongside the bypass: got %v", got)
	}
}

// FuzzValidate (N14) exercises Validate against a one-Setting-per-Kind
// matrix to ensure no input causes a panic. The seed corpus covers the
// known edge cases (empty, well-formed, malformed bool, malformed URL,
// negative int, NUL byte). The fuzzer extends the corpus with random
// strings; the only assertion is that Validate returns either nil or a
// non-nil error.
func FuzzValidate(f *testing.F) {
	for _, seed := range []string{"", "true", "True", "http://x", "-1", "0", "\x00", "null", "{}", "/a"} {
		f.Add(seed)
	}
	settingsMatrix := []Setting{
		{Key: "f.string", Kind: KindString},
		{Key: "f.bool", Kind: KindBool},
		{Key: "f.int", Kind: KindInt},
		{Key: "f.url", Kind: KindURL},
		{Key: "f.path", Kind: KindPath},
		{Key: "f.enum", Kind: KindEnum, Options: []EnumOption{{Value: "auto"}, {Value: "external"}}},
		{Key: "f.json", Kind: KindJSON},
	}
	f.Fuzz(func(t *testing.T, value string) {
		for _, s := range settingsMatrix {
			// The contract is "Validate must never panic": its return
			// is either nil or a non-nil error. The compiler enforces
			// the type-shape; we only need to call it and let the
			// fuzzer surface any panic.
			_ = Validate(s, value)
		}
	})
}

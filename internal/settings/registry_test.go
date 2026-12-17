package settings

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// withFreshRegistry replaces the package-level registry for the duration
// of the test, restoring it (including the legacy.go init() population)
// when the test ends. Tests using this helper must NOT run with t.Parallel
// — multiple subtests racing on the same global would flake the suite.
//
// The snapshot+install is performed atomically by swapForTest so a
// parallel goroutine in a different test file (e.g. the contract test
// at registry_contract_test.go which does run with t.Parallel and
// shares the test binary's global registry) cannot observe an empty
// state between the snapshot and reinstall.
func withFreshRegistry(t *testing.T) {
	t.Helper()
	saved := swapForTest(nil)
	t.Cleanup(func() {
		swapForTest(saved)
	})
}

func TestRegisterAndGet(t *testing.T) {
	withFreshRegistry(t)

	want := Setting{
		Key:         "test.string",
		Kind:        KindString,
		Group:       "Test",
		Label:       "Test string",
		Description: "Test setting.",
		Default:     "hello",
		Surfaced:    true,
		Resetable:   true,
	}
	Register(want)

	got, ok := Get("test.string")
	if !ok {
		t.Fatalf("Get(%q): not found", want.Key)
	}
	if got.Default != want.Default {
		t.Fatalf("Get(%q).Default = %v, want %v", want.Key, got.Default, want.Default)
	}

	if _, ok := Get("test.nope"); ok {
		t.Fatalf("Get(%q): unexpectedly found", "test.nope")
	}
}

func TestAllSortedAndStable(t *testing.T) {
	withFreshRegistry(t)

	keys := []string{"zeta", "alpha", "mike", "beta"}
	for _, k := range keys {
		Register(Setting{Key: k, Kind: KindString, Default: ""})
	}

	first := All()
	wantOrder := []string{"alpha", "beta", "mike", "zeta"}
	if len(first) != len(wantOrder) {
		t.Fatalf("All() length = %d, want %d", len(first), len(wantOrder))
	}
	for i, s := range first {
		if s.Key != wantOrder[i] {
			t.Fatalf("All()[%d].Key = %q, want %q", i, s.Key, wantOrder[i])
		}
	}

	second := All()
	for i := range first {
		if first[i].Key != second[i].Key {
			t.Fatalf("All() ordering changed between calls at %d: %q vs %q", i, first[i].Key, second[i].Key)
		}
	}
}

func TestRegisterPanics(t *testing.T) {
	cases := []struct {
		name        string
		setup       func()
		register    Setting
		wantSubstr  string
		expectPanic bool
	}{
		{
			name:        "empty key",
			register:    Setting{Key: "", Kind: KindString},
			wantSubstr:  "setting key must not be empty",
			expectPanic: true,
		},
		{
			name: "duplicate key",
			setup: func() {
				Register(Setting{Key: "dup", Kind: KindString, Default: ""})
			},
			register:    Setting{Key: "dup", Kind: KindString, Default: ""},
			wantSubstr:  "duplicate key",
			expectPanic: true,
		},
		{
			name:        "enum without options",
			register:    Setting{Key: "enum.empty", Kind: KindEnum, Default: "a"},
			wantSubstr:  "enum settings require at least one EnumOption",
			expectPanic: true,
		},
		{
			name: "enum default not in options",
			register: Setting{
				Key:     "enum.bad-default",
				Kind:    KindEnum,
				Default: "missing",
				Options: []EnumOption{{Value: "a"}, {Value: "b"}},
			},
			wantSubstr:  "is not in declared Options",
			expectPanic: true,
		},
		{
			name: "enum non-string default",
			register: Setting{
				Key:     "enum.non-string",
				Kind:    KindEnum,
				Default: 42,
				Options: []EnumOption{{Value: "a"}},
			},
			wantSubstr:  "enum default must be a string",
			expectPanic: true,
		},
		{
			name:        "unknown kind",
			register:    Setting{Key: "kind.unknown", Kind: Kind(999)},
			wantSubstr:  "not a recognized settings.Kind",
			expectPanic: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withFreshRegistry(t)
			if tc.setup != nil {
				tc.setup()
			}

			defer func() {
				r := recover()
				if r == nil && tc.expectPanic {
					t.Fatalf("expected panic, got none")
				}
				if r != nil && !tc.expectPanic {
					t.Fatalf("unexpected panic: %v", r)
				}
				if r != nil {
					msg, ok := r.(error)
					var text string
					if ok {
						text = msg.Error()
					} else {
						text = formatPanicValue(r)
					}
					if !strings.Contains(text, tc.wantSubstr) {
						t.Fatalf("panic text %q does not contain %q", text, tc.wantSubstr)
					}
				}
			}()

			Register(tc.register)
		})
	}
}

func formatPanicValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case error:
		return t.Error()
	default:
		return ""
	}
}

func TestFormatDefault(t *testing.T) {
	cases := []struct {
		name        string
		setting     Setting
		wantValue   string
		wantOK      bool
		wantErr     bool
		wantErrIs   error
		wantErrText string
	}{
		{
			name:      "string",
			setting:   Setting{Key: "k", Kind: KindString, Default: "hello"},
			wantValue: "hello", wantOK: true,
		},
		{
			name:      "url",
			setting:   Setting{Key: "k", Kind: KindURL, Default: "http://x.test"},
			wantValue: "http://x.test", wantOK: true,
		},
		{
			name:      "path",
			setting:   Setting{Key: "k", Kind: KindPath, Default: "/tmp"},
			wantValue: "/tmp", wantOK: true,
		},
		{
			name: "enum",
			setting: Setting{
				Key: "k", Kind: KindEnum, Default: "auto",
				Options: []EnumOption{{Value: "auto"}, {Value: "external"}},
			},
			wantValue: "auto", wantOK: true,
		},
		{
			name:      "bool true",
			setting:   Setting{Key: "k", Kind: KindBool, Default: true},
			wantValue: "true", wantOK: true,
		},
		{
			name:      "bool false",
			setting:   Setting{Key: "k", Kind: KindBool, Default: false},
			wantValue: "false", wantOK: true,
		},
		{
			name:      "int",
			setting:   Setting{Key: "k", Kind: KindInt, Default: 42},
			wantValue: "42", wantOK: true,
		},
		{
			name:      "json map",
			setting:   Setting{Key: "k", Kind: KindJSON, Default: map[string]int{"a": 1}},
			wantValue: `{"a":1}`, wantOK: true,
		},
		{
			name:    "nil default",
			setting: Setting{Key: "k", Kind: KindString, Default: nil},
			wantOK:  false,
		},
		{
			name:      "dependency rejected",
			setting:   Setting{Key: "dep.calibre.binary", Kind: KindDependency, Default: "calibre"},
			wantErr:   true,
			wantErrIs: ErrKindNotResetable,
		},
		{
			name:        "string default with wrong type",
			setting:     Setting{Key: "k", Kind: KindString, Default: 42},
			wantErr:     true,
			wantErrText: "requires a string Default",
		},
		{
			name:        "bool default with wrong type",
			setting:     Setting{Key: "k", Kind: KindBool, Default: "true"},
			wantErr:     true,
			wantErrText: "requires a bool Default",
		},
		{
			name:        "int default with wrong type",
			setting:     Setting{Key: "k", Kind: KindInt, Default: "42"},
			wantErr:     true,
			wantErrText: "requires an int Default",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotValue, gotOK, err := FormatDefault(tc.setting)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("FormatDefault: expected error, got value=%q ok=%v", gotValue, gotOK)
				}
				if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
					t.Fatalf("FormatDefault: errors.Is(err, %v) = false; err = %v", tc.wantErrIs, err)
				}
				if tc.wantErrText != "" && !strings.Contains(err.Error(), tc.wantErrText) {
					t.Fatalf("FormatDefault: err %q does not contain %q", err.Error(), tc.wantErrText)
				}
				return
			}
			if err != nil {
				t.Fatalf("FormatDefault: unexpected error: %v", err)
			}
			if gotOK != tc.wantOK {
				t.Fatalf("FormatDefault ok = %v, want %v", gotOK, tc.wantOK)
			}
			if gotValue != tc.wantValue {
				t.Fatalf("FormatDefault value = %q, want %q", gotValue, tc.wantValue)
			}
		})
	}
}

func TestDefaults(t *testing.T) {
	withFreshRegistry(t)

	MustRegisterAll(
		Setting{
			Key:         "public.bool",
			Kind:        KindBool,
			Default:     true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			// Required=true so validateRegistration accepts a nil
			// Default; Defaults() must still skip the key because
			// FormatDefault returns ok=false on nil. Verifies the
			// "no default to reset to" branch independently of the
			// new validateRegistration shape rule.
			Key:         "public.string-no-default",
			Kind:        KindString,
			Default:     nil,
			Required:    true,
			Resetable:   true,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "public.not-resetable",
			Kind:        KindString,
			Default:     "value",
			Resetable:   false,
			Sensitivity: SensPublic,
		},
		Setting{
			Key:         "secret.api-key",
			Kind:        KindString,
			Default:     "default-secret",
			Resetable:   true,
			Sensitivity: SensSecret,
		},
		Setting{
			Key:         "redact.api-key",
			Kind:        KindString,
			Default:     "redactable",
			Resetable:   true,
			Sensitivity: SensRedactInList,
		},
	)

	// Credential gate: any Sensitivity >= SensRedactInList key is
	// excluded unless includeSecrets=true. This mirrors the user-aligned
	// "credentials persist across reset unless explicitly opted in" rule
	// — an API key tagged SensRedactInList is just as much a credential
	// as a SensSecret value from the user's perspective.
	got := Defaults(false)
	want := map[string]string{
		"public.bool": "true",
	}
	if len(got) != len(want) {
		t.Fatalf("Defaults(false): got %d keys, want %d (got=%v)", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("Defaults(false)[%q] = %q, want %q", k, got[k], v)
		}
	}
	if _, present := got["redact.api-key"]; present {
		t.Fatalf("Defaults(false) included a SensRedactInList key (credentials must persist by default): %v", got)
	}
	if _, present := got["secret.api-key"]; present {
		t.Fatalf("Defaults(false) included a SensSecret key: %v", got)
	}

	gotWithSecrets := Defaults(true)
	if gotWithSecrets["secret.api-key"] != "default-secret" {
		t.Fatalf("Defaults(true) missing secret key: got %v", gotWithSecrets)
	}
	if gotWithSecrets["redact.api-key"] != "redactable" {
		t.Fatalf("Defaults(true) missing SensRedactInList key (opt-in must reset credentials too): got %v", gotWithSecrets)
	}
	if _, present := gotWithSecrets["public.string-no-default"]; present {
		t.Fatalf("Defaults(true) included a key with nil default: %v", gotWithSecrets)
	}
	if _, present := gotWithSecrets["public.not-resetable"]; present {
		t.Fatalf("Defaults(true) included a non-resetable key: %v", gotWithSecrets)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name    string
		setting Setting
		value   string
		wantErr bool
	}{
		{name: "bool true ok", setting: Setting{Key: "k", Kind: KindBool}, value: "true"},
		{name: "bool false ok", setting: Setting{Key: "k", Kind: KindBool}, value: "false"},
		// I3: case-insensitive bool acceptance. Storage normalizes via
		// Normalize before persisting so the stored form stays "true"/
		// "false"; validation accepts mixed case so the API handler
		// rejects only genuinely malformed inputs.
		{name: "bool mixed case ok", setting: Setting{Key: "k", Kind: KindBool}, value: "True"},
		{name: "bool upper case ok", setting: Setting{Key: "k", Kind: KindBool}, value: "TRUE"},
		{name: "bool empty", setting: Setting{Key: "k", Kind: KindBool}, value: "", wantErr: true},
		{name: "bool not a bool word", setting: Setting{Key: "k", Kind: KindBool}, value: "yes", wantErr: true},
		{name: "int ok", setting: Setting{Key: "k", Kind: KindInt}, value: "42"},
		{name: "int negative ok", setting: Setting{Key: "k", Kind: KindInt}, value: "-1"},
		{name: "int alpha", setting: Setting{Key: "k", Kind: KindInt}, value: "abc", wantErr: true},
		{name: "url ok", setting: Setting{Key: "k", Kind: KindURL}, value: "http://x.test"},
		{name: "url no host", setting: Setting{Key: "k", Kind: KindURL}, value: "http://", wantErr: true},
		{name: "url malformed", setting: Setting{Key: "k", Kind: KindURL}, value: "://broken", wantErr: true},
		{
			name: "enum ok",
			setting: Setting{
				Key: "k", Kind: KindEnum,
				Options: []EnumOption{{Value: "auto"}, {Value: "external"}},
			},
			value: "auto",
		},
		{
			name: "enum miss",
			setting: Setting{
				Key: "k", Kind: KindEnum,
				Options: []EnumOption{{Value: "auto"}, {Value: "external"}},
			},
			value: "manual", wantErr: true,
		},
		{name: "string ok", setting: Setting{Key: "k", Kind: KindString}, value: "anything"},
		{name: "path ok", setting: Setting{Key: "k", Kind: KindPath}, value: "/some/path"},
		{name: "json ok", setting: Setting{Key: "k", Kind: KindJSON}, value: `{"a":1}`},
		{
			name: "custom validator runs after kind",
			setting: Setting{
				Key:  "k",
				Kind: KindString,
				Validator: func(v string) error {
					if v == "bad" {
						return errors.New("rejected")
					}
					return nil
				},
			},
			value: "bad", wantErr: true,
		},
		{
			name: "kind validation runs first (custom validator never sees malformed bool)",
			setting: Setting{
				Key:  "k",
				Kind: KindBool,
				Validator: func(v string) error {
					t.Fatalf("custom validator should not run when kind validation fails (saw value=%q)", v)
					return nil
				},
			},
			value: "yes", wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.setting, tc.value)
			if tc.wantErr && err == nil {
				t.Fatalf("Validate(%q): expected error, got nil", tc.value)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("Validate(%q): unexpected error: %v", tc.value, err)
			}
		})
	}
}

func TestMustRegisterAllPanicsOnFirstBad(t *testing.T) {
	withFreshRegistry(t)

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic from MustRegisterAll")
		}
		if _, ok := Get("first.ok"); !ok {
			t.Fatal("first registration should have succeeded before panic")
		}
		if _, ok := Get("third.unreached"); ok {
			t.Fatal("registrations after the panicking entry must not run")
		}
	}()

	MustRegisterAll(
		Setting{Key: "first.ok", Kind: KindString, Default: ""},
		Setting{Key: "", Kind: KindString},
		Setting{Key: "third.unreached", Kind: KindString, Default: ""},
	)
}

// TestConcurrentRegister exercises the sync.RWMutex under -race. The
// goroutines each register a unique key and then call All() / Get() in
// a tight loop. A data race in registry would surface as a -race
// failure; a missing lock would surface as a Go map concurrent access
// fatal panic.
func TestConcurrentRegister(t *testing.T) {
	withFreshRegistry(t)

	const goroutines = 32
	const perGoroutine = 16

	var wg sync.WaitGroup
	wg.Add(goroutines)

	for g := 0; g < goroutines; g++ {
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				key := keyFor(g, i)
				Register(Setting{Key: key, Kind: KindString, Default: ""})
				if _, ok := Get(key); !ok {
					t.Errorf("Get(%q): not found immediately after Register", key)
					return
				}
				_ = All()
			}
		}(g)
	}

	wg.Wait()

	got := All()
	wantTotal := goroutines * perGoroutine
	if len(got) != wantTotal {
		t.Fatalf("All() length = %d, want %d", len(got), wantTotal)
	}
}

func keyFor(g, i int) string {
	var b strings.Builder
	b.WriteString("concurrent.")
	b.WriteString(itoa(g))
	b.WriteString(".")
	b.WriteString(itoa(i))
	return b.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

// TestKindRatio_ValidatesBounds locks the [0.0, 1.0] inclusive range
// for KindRatio. Boundary values pass; NaN, infinities, out-of-range,
// non-numeric, and empty strings reject. The cases double as the
// contract for the frontend slider primitive: the slider clamps inputs
// to [0, 1] AND the backend rejects out-of-range values, so a typed
// override that bypasses the slider still cannot store a malformed
// value.
func TestKindRatio_ValidatesBounds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "lower bound 0.0 ok", input: "0.0", wantErr: false},
		{name: "midpoint 0.5 ok", input: "0.5", wantErr: false},
		{name: "upper bound 1.0 ok", input: "1.0", wantErr: false},
		{name: "below zero rejected", input: "-0.01", wantErr: true},
		{name: "above one rejected", input: "1.01", wantErr: true},
		{name: "NaN rejected", input: "NaN", wantErr: true},
		{name: "non-numeric rejected", input: "abc", wantErr: true},
		{name: "empty rejected", input: "", wantErr: true},
		{name: "positive infinity rejected", input: "Inf", wantErr: true},
		{name: "negative infinity rejected", input: "-Inf", wantErr: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := Validate(Setting{Key: "k", Kind: KindRatio}, tc.input)
			if tc.wantErr && err == nil {
				t.Fatalf("Validate(KindRatio, %q) = nil, want error", tc.input)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("Validate(KindRatio, %q) = %v, want nil", tc.input, err)
			}
		})
	}
}

// TestKindRatio_NormalizesToTwoDecimals locks the canonical 2-decimal
// stored form. The slider step on the frontend is 0.01, so storing
// "0.850" / "0.8500" / "0.85" all as "0.85" makes the modified-vs-
// default comparison robust against trailing-zero noise.
//
// The test also covers the malformed-passthrough rule: Normalize
// returns the raw value unchanged when validateRatio fails, so the
// downstream Validate step can surface the structural error to the
// caller instead of silently rounding to 0 or 1.
func TestKindRatio_NormalizesToTwoDecimals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "trailing zero stripped", input: "0.850", want: "0.85"},
		{name: "single decimal padded", input: "0.5", want: "0.50"},
		{name: "integer one padded", input: "1", want: "1.00"},
		{name: "integer zero padded", input: "0", want: "0.00"},
		{name: "already canonical", input: "0.85", want: "0.85"},
		{name: "long fraction rounded down", input: "0.844", want: "0.84"},
		{name: "long fraction rounded up", input: "0.846", want: "0.85"},
		// Malformed passthrough: see Normalize doc comment.
		{name: "non-numeric passes through unchanged", input: "abc", want: "abc"},
		{name: "out-of-range passes through unchanged", input: "1.5", want: "1.5"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Normalize(Setting{Key: "k", Kind: KindRatio}, tc.input)
			if got != tc.want {
				t.Fatalf("Normalize(KindRatio, %q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestKindRatio_FormatDefaultAcceptsStringAndFloat verifies that a
// Setting registered with a string-form Default ("0.85") OR a typed
// float64 Default (0.85) both round-trip to the canonical 2-decimal
// stored form. Registration sites already write the string form
// today; the float64 path is exercised so a future
// `metadata.DefaultBulkConfidenceFloor`-style typed constant can
// flow into Default without an inline strconv.FormatFloat call.
func TestKindRatio_FormatDefaultAcceptsStringAndFloat(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		setting Setting
		want    string
		wantOK  bool
		wantErr bool
	}{
		{name: "string default", setting: Setting{Key: "k", Kind: KindRatio, Default: "0.85"}, want: "0.85", wantOK: true},
		{name: "float64 default", setting: Setting{Key: "k", Kind: KindRatio, Default: 0.85}, want: "0.85", wantOK: true},
		{name: "string trailing zero", setting: Setting{Key: "k", Kind: KindRatio, Default: "0.500"}, want: "0.50", wantOK: true},
		{name: "string out of range", setting: Setting{Key: "k", Kind: KindRatio, Default: "1.5"}, wantErr: true},
		{name: "wrong type", setting: Setting{Key: "k", Kind: KindRatio, Default: 5}, wantErr: true},
		{name: "nil default", setting: Setting{Key: "k", Kind: KindRatio, Default: nil}, wantOK: false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok, err := FormatDefault(tc.setting)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("FormatDefault(%v): expected error, got value=%q ok=%v", tc.setting.Default, got, ok)
				}
				return
			}
			if err != nil {
				t.Fatalf("FormatDefault(%v): unexpected error: %v", tc.setting.Default, err)
			}
			if ok != tc.wantOK {
				t.Fatalf("FormatDefault(%v): ok = %v, want %v", tc.setting.Default, ok, tc.wantOK)
			}
			if got != tc.want {
				t.Fatalf("FormatDefault(%v): value = %q, want %q", tc.setting.Default, got, tc.want)
			}
		})
	}
}

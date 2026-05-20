package deps

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestModeValid(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   Mode
		want bool
	}{
		{"auto", ModeAuto, true},
		{"external", ModeExternal, true},
		{"empty", Mode(""), false},
		{"unknown", Mode("disabled"), false},
		{"uppercase", Mode("AUTO"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.in.Valid(); got != tc.want {
				t.Fatalf("Mode(%q).Valid() = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseMode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		in      string
		want    Mode
		wantErr bool
	}{
		{"lower auto", "auto", ModeAuto, false},
		{"lower external", "external", ModeExternal, false},
		{"upper", "AUTO", ModeAuto, false},
		{"mixed", "External", ModeExternal, false},
		{"with whitespace", "  auto  ", ModeAuto, false},
		{"empty", "", "", true},
		{"unknown", "disabled", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseMode(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseMode(%q) returned nil error, want error", tc.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMode(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("ParseMode(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestHealthJSONRoundtrip(t *testing.T) {
	t.Parallel()
	in := Health{
		Reported:  ModeAuto,
		Effective: ModeExternal,
		Healthy:   false,
		Reason:    "supervisor unreachable",
		CheckedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	wantSubstrings := []string{
		`"reportedMode":"auto"`,
		`"effectiveMode":"external"`,
		`"healthy":false`,
		`"reason":"supervisor unreachable"`,
		`"checkedAt":`,
	}
	for _, sub := range wantSubstrings {
		if !strings.Contains(string(raw), sub) {
			t.Fatalf("Marshal output %s missing %q", raw, sub)
		}
	}
	var out Health
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if out != in {
		t.Fatalf("roundtrip mismatch: got %+v, want %+v", out, in)
	}
}

func TestHealthOmitsEmptyReason(t *testing.T) {
	t.Parallel()
	in := Health{Reported: ModeAuto, Effective: ModeAuto, Healthy: true, CheckedAt: time.Now()}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if strings.Contains(string(raw), "reason") {
		t.Fatalf("expected reason to be omitted, got %s", raw)
	}
}

func TestValidateManagerInvariants(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		manager    Manager
		wantErrSub string
	}{
		{
			name:    "valid noop",
			manager: NewNoopManager(NoopManagerOptions{}),
		},
		{
			name:       "nil manager",
			manager:    nil,
			wantErrSub: "must not be nil",
		},
		{
			name:       "dependency id panic",
			manager:    panickingDependencyIDManager{},
			wantErrSub: "validation panicked",
		},
		{
			name:       "empty id",
			manager:    &fakeManager{id: "", defMode: ModeAuto, supported: []Mode{ModeAuto}, enabledKey: "dep.fake.enabled"},
			wantErrSub: "dependency id must not be empty",
		},
		{
			name:       "uppercase id",
			manager:    NewNoopManager(NoopManagerOptions{ID: "Calibre"}),
			wantErrSub: "lowercase",
		},
		{
			name:       "default mode not in supported",
			manager:    &fakeManager{id: "fake", defMode: ModeAuto, supported: []Mode{ModeExternal}, enabledKey: "dep.fake.enabled"},
			wantErrSub: "default mode",
		},
		{
			name:       "empty enabled key",
			manager:    &fakeManager{id: "fake", defMode: ModeAuto, supported: []Mode{ModeAuto}, enabledKey: ""},
			wantErrSub: "enabled key",
		},
		{
			name:       "invalid supported mode",
			manager:    &fakeManager{id: "fake", defMode: ModeAuto, supported: []Mode{ModeAuto, "bogus"}, enabledKey: "dep.fake.enabled"},
			wantErrSub: "invalid mode",
		},
		{
			name:       "duplicate supported mode",
			manager:    &fakeManager{id: "fake", defMode: ModeAuto, supported: []Mode{ModeAuto, ModeAuto}, enabledKey: "dep.fake.enabled"},
			wantErrSub: "more than once",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateManagerInvariants(tc.manager)
			if tc.wantErrSub == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErrSub)
			}
			if !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantErrSub)
			}
		})
	}
}

func TestSupportedModesSortedCanonical(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   []Mode
		want []Mode
	}{
		{"both canonical", []Mode{ModeExternal, ModeAuto}, []Mode{ModeAuto, ModeExternal}},
		{"only auto", []Mode{ModeAuto}, []Mode{ModeAuto}},
		{"only external", []Mode{ModeExternal}, []Mode{ModeExternal}},
		{"with extra", []Mode{ModeExternal, "zeta", ModeAuto, "alpha"}, []Mode{ModeAuto, ModeExternal, "alpha", "zeta"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := supportedModesSorted(tc.in)
			if len(got) != len(tc.want) {
				t.Fatalf("length: got %d, want %d", len(got), len(tc.want))
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("at %d: got %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestNoopManagerSurface(t *testing.T) {
	t.Parallel()
	m := NewNoopManager(NoopManagerOptions{
		ID:       "fixture",
		Mode:     ModeAuto,
		Healthy:  true,
		Endpoint: "http://fixture.invalid",
	})
	if m.DependencyID() != "fixture" {
		t.Fatalf("DependencyID = %q", m.DependencyID())
	}
	if m.DefaultMode() != ModeAuto {
		t.Fatalf("DefaultMode = %q", m.DefaultMode())
	}
	got := m.HealthCheck(context.Background())
	if !got.Healthy {
		t.Fatalf("Healthy = false, want true")
	}
	if got.Reported != ModeAuto || got.Effective != ModeAuto {
		t.Fatalf("modes: reported=%q effective=%q", got.Reported, got.Effective)
	}
	if err := m.EnsureRunning(context.Background()); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !strings.Contains(m.String(), "fixture") {
		t.Fatalf("String = %q, want substring %q", m.String(), "fixture")
	}
}

func TestNoopManagerSupportedModesIncludesDefaultMode(t *testing.T) {
	t.Parallel()

	m := NewNoopManager(NoopManagerOptions{
		Mode:           ModeExternal,
		SupportedModes: []Mode{ModeAuto},
	})

	got := m.SupportedModes()
	if len(got) != 2 {
		t.Fatalf("SupportedModes length = %d, want 2", len(got))
	}
	if got[0] != ModeAuto {
		t.Fatalf("SupportedModes[0] = %q, want %q", got[0], ModeAuto)
	}
	if got[1] != ModeExternal {
		t.Fatalf("SupportedModes[1] = %q, want %q", got[1], ModeExternal)
	}
}

func TestNoopManagerHonorsContextCancellation(t *testing.T) {
	t.Parallel()
	m := NewNoopManager(NoopManagerOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.EnsureRunning(ctx); err == nil {
		t.Fatal("EnsureRunning(canceled): want error, got nil")
	}
	if err := m.Stop(ctx); err == nil {
		t.Fatal("Stop(canceled): want error, got nil")
	}
	got := m.HealthCheck(ctx)
	if got.Healthy {
		t.Fatal("HealthCheck(canceled): Healthy = true, want false")
	}
	if !strings.Contains(got.Reason, "context cancelled") {
		t.Fatalf("HealthCheck(canceled): Reason %q does not mention cancellation", got.Reason)
	}
}

// TestNoopManagerEndpointSignature pins B2: Endpoint returns
// (url, ready, reason). The three valid shapes are exercised here so a
// future signature drift fails loudly.
func TestNoopManagerEndpointSignature(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		opts       NoopManagerOptions
		wantURL    string
		wantReady  bool
		wantReason string
	}{
		{
			name:      "ready external",
			opts:      NoopManagerOptions{Endpoint: "http://x.test", Mode: ModeExternal},
			wantURL:   "http://x.test",
			wantReady: true,
		},
		{
			name:       "not ready auto (no endpoint)",
			opts:       NoopManagerOptions{Endpoint: "", Mode: ModeAuto, EndpointReady: ptrBool(false)},
			wantReady:  false,
			wantReason: "not yet running",
		},
		{
			name:       "misconfigured external (empty url, ready=false)",
			opts:       NoopManagerOptions{Endpoint: "", Mode: ModeExternal, EndpointReady: ptrBool(false)},
			wantReady:  false,
			wantReason: "misconfigured: empty endpoint",
		},
		{
			name:       "explicit reason override",
			opts:       NoopManagerOptions{Endpoint: "", Mode: ModeAuto, EndpointReady: ptrBool(false), EndpointReason: "supervisor returned err"},
			wantReady:  false,
			wantReason: "supervisor returned err",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := NewNoopManager(tc.opts)
			gotURL, gotReady, gotReason := m.Endpoint()
			if gotURL != tc.wantURL {
				t.Errorf("url = %q, want %q", gotURL, tc.wantURL)
			}
			if gotReady != tc.wantReady {
				t.Errorf("ready = %v, want %v", gotReady, tc.wantReady)
			}
			if gotReason != tc.wantReason {
				t.Errorf("reason = %q, want %q", gotReason, tc.wantReason)
			}
		})
	}
}

// ptrBool returns a pointer to b. Used by table tests that need to
// distinguish "field unset" from "field set to false".
func ptrBool(b bool) *bool { return &b }

func TestNoopManagerErrorPassthrough(t *testing.T) {
	t.Parallel()
	wantEnsure := errors.New("ensure failed")
	wantStop := errors.New("stop failed")
	m := NewNoopManager(NoopManagerOptions{EnsureErr: wantEnsure, StopErr: wantStop})
	if err := m.EnsureRunning(context.Background()); !errors.Is(err, wantEnsure) {
		t.Fatalf("EnsureRunning = %v, want %v", err, wantEnsure)
	}
	if err := m.Stop(context.Background()); !errors.Is(err, wantStop) {
		t.Fatalf("Stop = %v, want %v", err, wantStop)
	}
}

// TestValidateManagerInvariantsDependencyIDPattern pins I5: the
// DependencyID character set must enforce the snake_case-only regex
// so a dotted/dashed/whitespace ID can never make it into Settings
// keys. Each case constructs a fakeManager with the candidate ID; the
// expected behavior is whether validateManagerInvariants accepts it.
func TestValidateManagerInvariantsDependencyIDPattern(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		id   string
		ok   bool
	}{
		{"single letter", "a", true},
		{"lowercase alphanumeric", "calibre2", true},
		{"underscore middle", "ollama_chat", true},
		{"trailing digit", "lib7", true},
		{"trailing underscore", "x_", true},
		{"leading digit", "1abc", false},
		{"leading underscore", "_calibre", false},
		{"contains dot", "calibre.binary", false},
		{"contains dash", "open-library", false},
		{"contains uppercase", "Calibre", false},
		{"contains space", "calibre svc", false},
		{"empty", "", false},
		{"contains slash", "a/b", false},
		{"contains colon", "a:b", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := &fakeManager{
				id:         tc.id,
				defMode:    ModeAuto,
				supported:  []Mode{ModeAuto},
				enabledKey: "dep.fake.enabled",
			}
			err := validateManagerInvariants(m)
			if tc.ok {
				if err != nil {
					t.Fatalf("validateManagerInvariants(%q): unexpected error %v", tc.id, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validateManagerInvariants(%q): want error, got nil", tc.id)
			}
		})
	}
}

// fakeManager is a minimal manager useful for negative-test fixtures
// where NewNoopManager normalizes inputs we want to leave broken. It
// is intentionally NOT exported.
type fakeManager struct {
	id         string
	defMode    Mode
	supported  []Mode
	enabledKey string
	modeKey    string
}

func (f *fakeManager) DependencyID() string   { return f.id }
func (f *fakeManager) DefaultMode() Mode      { return f.defMode }
func (f *fakeManager) SupportedModes() []Mode { return f.supported }
func (f *fakeManager) SettingKeys() ManagedKeys {
	return ManagedKeys{EnabledKey: f.enabledKey, ModeKey: f.modeKey}
}
func (f *fakeManager) EnsureRunning(_ context.Context) error { return nil }
func (f *fakeManager) HealthCheck(_ context.Context) Health {
	return Health{Reported: f.defMode, Effective: f.defMode, Healthy: true}
}
func (f *fakeManager) Endpoint() (string, bool, string) {
	return "http://fake.invalid", true, ""
}
func (f *fakeManager) Stop(_ context.Context) error { return nil }
func (f *fakeManager) String() string               { return f.id }

package main

import (
	"bytes"
	"flag"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/settings"
)

// updateGolden, when set via `-update`, instructs TestUpdateGolden to
// rewrite testdata/golden.ts from the live fixture. Standard Go pattern
// for golden-file maintenance: the flag is non-default so unit tests
// stay byte-stable in CI, and a developer regenerating after a
// deliberate format change runs:
//
//	go test -run TestUpdateGolden -update ./cmd/generate-settings-registry/
//
// The flag lives on the test binary's flag.CommandLine; `go test`
// merges it into the standard test flag set so `-update` Just Works.
var updateGolden = flag.Bool("update", false, "rewrite testdata/golden.ts from a fresh Generate(fixtureSettings()) run; used by TestUpdateGolden")

// fixtureSettings returns a representative slice of settings.Setting
// values that exercise every Kind reachable through the generator's
// public API plus the WizardStep / Sensitivity / Options dimensions.
//
// The fixture is intentionally registered NOT through settings.Register
// (which mutates a process-global registry shared with every other test
// in this binary) but built and passed directly into Generate. This
// keeps the tests hermetic: nothing they do can poison the live
// registry seen by `go run ./cmd/generate-settings-registry`.
//
// MAINTAINER: when you add a new Kind to internal/settings, append a
// fixture entry for it here AND update testdata/golden.ts. The
// snapshot test will fail loudly otherwise — that's by design.
func fixtureSettings() []settings.Setting {
	return []settings.Setting{
		{
			Key:         "fixture.bool",
			Kind:        settings.KindBool,
			Group:       "Fixture",
			Label:       "Boolean fixture",
			Description: "A bool with default true.",
			Default:     true,
			WizardStep:  string(config.StepCalibre),
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: settings.SensPublic,
		},
		{
			// Phase-5 finding #1: cover KindDependency. The non-nil
			// Default ("calibre") is preserved here as a fixture-only
			// shape — validateRegistration rejects this combination at
			// Register time, so a real registration cannot reach the
			// generator with a non-nil KindDependency Default. The
			// fixture bypasses Register, so it CAN reach toTSSetting,
			// which exercises the defense-in-depth `default: null`
			// short-circuit in defaultLiteral.
			Key:         "fixture.dependency",
			Kind:        settings.KindDependency,
			Group:       "Fixture",
			Label:       "Dependency fixture",
			Description: "A KindDependency entry with a hint Default that the generator MUST drop.",
			Default:     "calibre",
			Surfaced:    true,
			Resetable:   false,
			Sensitivity: settings.SensPublic,
		},
		{
			Key:         "fixture.enum",
			Kind:        settings.KindEnum,
			Group:       "Fixture",
			Label:       "Enum fixture",
			Description: "An enum with two options. Default \"auto\" tests \"-quoting.",
			Default:     "auto",
			Options: []settings.EnumOption{
				{Value: "auto", Label: "Auto"},
				{Value: "external", Label: "External"},
			},
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: settings.SensPublic,
		},
		{
			Key:         "fixture.int",
			Kind:        settings.KindInt,
			Group:       "Fixture",
			Label:       "Int fixture",
			Description: "An int with default 42.",
			Default:     42,
			Required:    true,
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: settings.SensPublic,
		},
		{
			// Phase-5 finding #1: KindJSON with a typed default. The
			// generator delegates to settings.FormatDefault, which
			// json.Marshal's the value; the result must round-trip
			// cleanly through JSON.parse on the TS side.
			Key:         "fixture.json",
			Kind:        settings.KindJSON,
			Group:       "Fixture",
			Label:       "JSON fixture",
			Description: "A KindJSON entry with a structured default.",
			Default:     map[string]any{"foo": "bar"},
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: settings.SensPublic,
		},
		{
			Key:         "fixture.path",
			Kind:        settings.KindPath,
			Group:       "Other",
			Label:       "Path fixture",
			Description: "A KindPath with no default.",
			Default:     nil,
			Surfaced:    true,
			Resetable:   false,
			Sensitivity: settings.SensPublic,
		},
		{
			// Phase-5 finding #1: Required=true with Default=nil. This
			// shape is legal — the UI prompts the user to fill it in —
			// and the TS output must surface `default: null,
			// required: true`.
			Key:         "fixture.required_no_default",
			Kind:        settings.KindString,
			Group:       "Other",
			Label:       "Required fixture",
			Description: "A required string with no default; the UI prompts the user.",
			Default:     nil,
			Required:    true,
			Surfaced:    true,
			Resetable:   false,
			Sensitivity: settings.SensPublic,
		},
		{
			Key:         "fixture.secret",
			Kind:        settings.KindString,
			Group:       "Secrets",
			Label:       "Secret fixture",
			Description: "A SensSecret string. The default is empty (the registry forbids non-empty secret defaults at registration today, but the generator path emits whatever it sees).",
			Default:     "",
			Surfaced:    false,
			Resetable:   true,
			Sensitivity: settings.SensSecret,
		},
		{
			Key:         "fixture.ratio",
			Kind:        settings.KindRatio,
			Group:       "Fixture",
			Label:       "Ratio fixture",
			Description: "A KindRatio entry; the canonical 2-decimal stored form means \"0.850\" round-trips as \"0.85\".",
			Default:     "0.85",
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: settings.SensPublic,
		},
		{
			Key:         "fixture.url",
			Kind:        settings.KindURL,
			Group:       "Fixture",
			Label:       "URL fixture",
			Description: "A KindURL with default http://localhost:1234.",
			Default:     "http://localhost:1234",
			WizardStep:  string(config.StepLLM),
			Surfaced:    true,
			Resetable:   true,
			Sensitivity: settings.SensPublic,
		},
	}
}

// TestGenerateGoldenSnapshot is the byte-equality contract: a fixed
// fixture must produce a fixed file. Update testdata/golden.ts only by
// invoking the generator against the fixture (or by reviewing a
// human-written diff as a deliberate format change).
func TestGenerateGoldenSnapshot(t *testing.T) {
	t.Parallel()

	got, err := Generate(fixtureSettings())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	goldenPath := filepath.Join("testdata", "golden.ts")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read %s: %v", goldenPath, err)
	}
	gotNorm := normalizeLineEndings(got)
	wantNorm := normalizeLineEndings(want)

	if !bytes.Equal(gotNorm, wantNorm) {
		// Surface enough context to make a diff useful; CI logs are the
		// audit trail for "what was the on-disk vs. the fresh
		// generation diff."
		const ctx = 200
		idx := firstDiffByte(gotNorm, wantNorm)
		gotLF, gotCRLF, gotCR := newlineCounts(got)
		wantLF, wantCRLF, wantCR := newlineCounts(want)
		t.Fatalf("Generate output != golden\n\nfirst mismatch byte index (newline-normalized): %d\nraw newline counts got: LF=%d CRLF=%d CR=%d\nraw newline counts want: LF=%d CRLF=%d CR=%d\n\nfirst %d bytes of got (normalized):\n%s\n\nfirst %d bytes of want (normalized):\n%s\n\n(regenerate via: go test -run TestUpdateGolden -update ./cmd/generate-settings-registry/)",
			idx,
			gotLF, gotCRLF, gotCR,
			wantLF, wantCRLF, wantCR,
			ctx, head(gotNorm, ctx),
			ctx, head(wantNorm, ctx),
		)
	}
}

// TestGenerateIsDeterministic runs the generator twice on the same
// fixture and asserts byte-equality. Catches a regression where the
// template (or a helper) starts depending on map-iteration order or
// time.Now() — both of which would defeat the byte-equality lint.
func TestGenerateIsDeterministic(t *testing.T) {
	t.Parallel()

	in := fixtureSettings()
	first, err := Generate(in)
	if err != nil {
		t.Fatalf("Generate (first): %v", err)
	}
	second, err := Generate(in)
	if err != nil {
		t.Fatalf("Generate (second): %v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("Generate is not deterministic: byte length first=%d second=%d", len(first), len(second))
	}
}

// TestGenerateSortsByKey shuffles the fixture before passing it to
// Generate and asserts the output matches the canonically-sorted
// golden. Closes the loophole where Generate accidentally relies on
// the input being pre-sorted.
func TestGenerateSortsByKey(t *testing.T) {
	t.Parallel()

	in := fixtureSettings()
	// Deterministic shuffle — using a seeded rand so the test failure
	// (if any) is reproducible.
	r := rand.New(rand.NewSource(0xC0FFEE)) //nolint:gosec // shuffle order is not security-sensitive
	r.Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })

	got, err := Generate(in)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	goldenPath := filepath.Join("testdata", "golden.ts")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read %s: %v", goldenPath, err)
	}
	gotNorm := normalizeLineEndings(got)
	wantNorm := normalizeLineEndings(want)
	if !bytes.Equal(gotNorm, wantNorm) {
		idx := firstDiffByte(gotNorm, wantNorm)
		gotLF, gotCRLF, gotCR := newlineCounts(got)
		wantLF, wantCRLF, wantCR := newlineCounts(want)
		t.Fatalf("Generate output for shuffled input != golden\nfirst mismatch byte index (newline-normalized): %d\nraw newline counts got: LF=%d CRLF=%d CR=%d\nraw newline counts want: LF=%d CRLF=%d CR=%d", idx, gotLF, gotCRLF, gotCR, wantLF, wantCRLF, wantCR)
	}
}

// TestGenerateEnumOptionsPreserved is a focused check: KindEnum
// settings must serialize their Options in declaration order with
// both `value` and `label` fields. Catches a regression where someone
// "simplifies" optionsLiteral to emit only values (which would break
// the Settings UI's <select> labeling).
func TestGenerateEnumOptionsPreserved(t *testing.T) {
	t.Parallel()

	got, err := Generate(fixtureSettings())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	want := `options: Object.freeze([{"value":"auto","label":"Auto"},{"value":"external","label":"External"}])`
	if !bytes.Contains(got, []byte(want)) {
		t.Fatalf("Generate output missing expected enum options literal:\n  want: %s\n  not found in output", want)
	}
}

func TestGenerateRejectsInvalidEnumShape(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		input      []settings.Setting
		wantErrSub string
	}{
		{
			name: "generate wraps empty enum options with setting key",
			input: []settings.Setting{
				{
					Key:         "fixture.enum.invalid",
					Kind:        settings.KindEnum,
					Group:       "Fixture",
					Label:       "Invalid enum fixture",
					Description: "Missing options should fail loudly.",
					Default:     "auto",
					Surfaced:    true,
					Resetable:   true,
					Sensitivity: settings.SensPublic,
				},
			},
			wantErrSub: "setting \"fixture.enum.invalid\": enum setting \"fixture.enum.invalid\" has empty Options; enum settings require at least one EnumOption",
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := Generate(tc.input)
			if err == nil {
				t.Fatalf("Generate() error = nil, want substring %q", tc.wantErrSub)
			}
			if got := err.Error(); got != tc.wantErrSub {
				t.Fatalf("Generate() error = %q, want %q", got, tc.wantErrSub)
			}
		})
	}
}

// TestWizardStepUnionMatchesConfig is the contract that keeps the
// hardcoded wizardSteps slice in this package in lockstep with
// internal/config's WizardStep enum. Adding a step in config without
// updating the generator's union would let drift slip past the
// byte-equality lint (the lint checks output stability, not "is the
// union complete").
func TestWizardStepUnionMatchesConfig(t *testing.T) {
	t.Parallel()

	all := config.AllSteps()
	// The generator's slice starts with "" (the not-in-wizard sentinel)
	// and then every WizardStep in declaration order.
	want := make([]string, 0, len(all)+1)
	want = append(want, "")
	for _, s := range all {
		want = append(want, string(s))
	}

	if len(want) != len(wizardSteps) {
		t.Fatalf("wizardSteps slice length=%d, config.AllSteps+empty=%d; update wizardSteps in gen.go and regenerate web/src/lib/settings-registry.ts",
			len(wizardSteps), len(want))
	}
	for i, w := range want {
		if wizardSteps[i] != w {
			t.Fatalf("wizardSteps[%d] = %q, want %q (sourced from internal/config); update gen.go and regenerate web/src/lib/settings-registry.ts",
				i, wizardSteps[i], w)
		}
	}
}

// TestUpdateGolden regenerates testdata/golden.ts from the live
// fixture when the test binary is invoked with `-update`, and skips
// otherwise. Standard Go pattern: the flag is opt-in so CI runs see a
// no-op skip and developers refreshing after a deliberate format
// change run a single command. The hand-edited error message in
// TestGenerateGoldenSnapshot points here, so the breadcrumb-trail is
// consistent.
//
// Verify with:
//
//	go test -run TestUpdateGolden -update ./cmd/generate-settings-registry/
//
// Idempotent: a second run with `-update` (no source changes between
// runs) produces a byte-equal file. The byte-equality lint and the
// snapshot test catch any drift introduced by a future template edit.
func TestUpdateGolden(t *testing.T) {
	if !*updateGolden {
		t.Skip("pass -update to rewrite testdata/golden.ts (e.g. go test -run TestUpdateGolden -update ./cmd/generate-settings-registry/)")
	}

	got, err := Generate(fixtureSettings())
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	goldenPath := filepath.Join("testdata", "golden.ts")
	if err := os.WriteFile(goldenPath, got, 0o644); err != nil {
		t.Fatalf("write %s: %v", goldenPath, err)
	}
	t.Logf("wrote %d bytes to %s", len(got), goldenPath)
}

// TestKindNamesCoverAllKinds is finding #2: every Kind constant added
// to internal/settings MUST appear in kindNames AND kindTSOrder, or
// the generator silently emits an unrecognized-Kind error at runtime
// for the new value (caught by the snapshot test, but the failure
// mode is "byte mismatch in golden" rather than "you forgot to wire
// up Kind X"). This test fails loudly with a more specific message.
//
// The contract: kindNames and kindTSOrder must both have one entry
// per Kind value, indexed densely from KindString (0) to KindRatio
// (the last constant; updated when a new Kind is appended to the
// enum block in internal/settings/registry.go).
func TestKindNamesCoverAllKinds(t *testing.T) {
	t.Parallel()

	if want := int(settings.KindRatio) + 1; len(kindNames) != want {
		t.Fatalf("kindNames has %d entries, expected %d (one per Kind from KindString to KindRatio); update kindNames in gen.go AND the TS Kind union", len(kindNames), want)
	}
	if len(kindTSOrder) != len(kindNames) {
		t.Fatalf("kindTSOrder length %d != kindNames length %d; both must list every Kind exactly once", len(kindTSOrder), len(kindNames))
	}
}

// TestSensitivityNamesCoverAllSensitivities is the symmetric check
// for finding #2: every Sensitivity constant added to
// internal/settings MUST appear in sensitivityNames AND
// sensitivityTSOrder. Same failure-mode rationale as
// TestKindNamesCoverAllKinds.
func TestSensitivityNamesCoverAllSensitivities(t *testing.T) {
	t.Parallel()

	if want := int(settings.SensSecret) + 1; len(sensitivityNames) != want {
		t.Fatalf("sensitivityNames has %d entries, expected %d (one per Sensitivity from SensPublic to SensSecret); update sensitivityNames in gen.go AND the TS Sensitivity union", len(sensitivityNames), want)
	}
	if len(sensitivityTSOrder) != len(sensitivityNames) {
		t.Fatalf("sensitivityTSOrder length %d != sensitivityNames length %d; both must list every Sensitivity exactly once", len(sensitivityTSOrder), len(sensitivityNames))
	}
}

// TestCheckModeIgnoresCRLFOnDisk simulates the Windows-clone failure
// mode: the existing on-disk file has been rewritten to CRLF by Git for
// Windows' default core.autocrlf=true, but the LF-only generator output
// is otherwise byte-equal. The -check comparison MUST normalize line
// endings before declaring "out of date" — otherwise every Windows
// contributor's first `make lint-settings-registry-mirror` run fails
// spuriously and the only remediation is a manual git config tweak.
//
// We exercise the production normalizeLineEndings helper directly (the
// same one main() uses under -check) so a regression that drops the
// normalization, or splits the comparison and the normalization across
// two paths, surfaces here.
func TestCheckModeIgnoresCRLFOnDisk(t *testing.T) {
	t.Parallel()

	lfBody := []byte("import { type Setting } from './types';\nexport const settings = [];\n")
	crlfBody := []byte("import { type Setting } from './types';\r\nexport const settings = [];\r\n")

	if bytes.Equal(lfBody, crlfBody) {
		t.Fatal("test precondition failed: LF and CRLF byte sequences should differ before normalization")
	}

	if !bytes.Equal(normalizeLineEndings(lfBody), normalizeLineEndings(crlfBody)) {
		t.Fatalf("normalizeLineEndings did not collapse CRLF to LF: lf=%q crlf=%q",
			string(normalizeLineEndings(lfBody)),
			string(normalizeLineEndings(crlfBody)),
		)
	}

	// A genuinely-stale on-disk file (different content, not just line
	// endings) must still be detected as out of date after normalization
	// — the fix is "normalize line endings", NOT "ignore all differences."
	staleBody := []byte("import { type Setting } from './types';\nexport const settings = [/* added */];\n")
	if bytes.Equal(normalizeLineEndings(lfBody), normalizeLineEndings(staleBody)) {
		t.Fatal("normalizeLineEndings spuriously equated bodies with real content differences; the -check trip-wire must still fire for genuine drift")
	}
}

// normalizeLineEndings is defined in main.go (used by the -check command
// to make the on-disk comparison autocrlf-immune). The tests reuse the
// same helper rather than re-declaring it so a future change to the
// production normalization rule cannot silently diverge from the tests.

func newlineCounts(b []byte) (lf, crlf, cr int) {
	crlf = bytes.Count(b, []byte("\r\n"))
	cr = bytes.Count(b, []byte("\r")) - crlf
	lf = bytes.Count(b, []byte("\n")) - crlf
	return lf, crlf, cr
}

func firstDiffByte(a, b []byte) int {
	limit := len(a)
	if len(b) < limit {
		limit = len(b)
	}
	for i := 0; i < limit; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	if len(a) != len(b) {
		return limit
	}
	return -1
}

// head returns the first n bytes of b, or all of b if shorter. Used
// only by error messages — no production callers.
func head(b []byte, n int) []byte {
	if len(b) <= n {
		return b
	}
	return b[:n]
}

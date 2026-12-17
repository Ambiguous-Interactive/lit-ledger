package api

import (
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

// TestExtractCalibreEnabledFromStepDataStringCases pins the case-insensitive
// accept-list and the reject-list for string values of
// stepData.calibre.enabled. The production code normalises "true"/"false"
// (any case, with surrounding whitespace trimmed) and rejects everything
// else — including "1" / "yes" which callers sometimes assume are
// boolean-equivalent.
//
// Boolean and exotic-JSON shapes are already covered by the integration
// tests in wizard_integration_test.go; this file exercises the string
// branch directly because the extractor is unexported.
func TestExtractCalibreEnabledFromStepDataStringCases(t *testing.T) {
	t.Parallel()

	acceptTests := []struct {
		name    string
		enabled string
		want    string
	}{
		{name: "lower true", enabled: "true", want: "true"},
		{name: "upper TRUE", enabled: "TRUE", want: "true"},
		{name: "mixed True", enabled: "True", want: "true"},
		{name: "whitespace trimmed TRUE", enabled: "  TRUE  ", want: "true"},
		{name: "lower false", enabled: "false", want: "false"},
		{name: "upper FALSE", enabled: "FALSE", want: "false"},
	}

	for _, tc := range acceptTests {
		tc := tc
		t.Run("accept/"+tc.name, func(t *testing.T) {
			t.Parallel()

			stepData := map[string]any{
				"calibre": map[string]any{
					"enabled": tc.enabled,
				},
			}
			got, err := extractCalibreEnabledFromStepData(stepData)
			if err != nil {
				t.Fatalf("extractCalibreEnabledFromStepData(%q) returned unexpected error: %v", tc.enabled, err)
			}
			if got == nil {
				t.Fatalf("extractCalibreEnabledFromStepData(%q) = nil, want %q", tc.enabled, tc.want)
			}
			if got != nil && *got != tc.want {
				t.Fatalf("extractCalibreEnabledFromStepData(%q) = %q, want %q", tc.enabled, *got, tc.want)
			}
		})
	}

	rejectTests := []struct {
		name    string
		enabled string
	}{
		{name: "digit 1", enabled: "1"},
		{name: "digit 0", enabled: "0"},
		{name: "yes", enabled: "yes"},
		{name: "no", enabled: "no"},
		{name: "t", enabled: "t"},
		{name: "garbage", enabled: "not-a-bool"},
	}

	for _, tc := range rejectTests {
		tc := tc
		t.Run("reject/"+tc.name, func(t *testing.T) {
			t.Parallel()

			stepData := map[string]any{
				"calibre": map[string]any{
					"enabled": tc.enabled,
				},
			}
			got, err := extractCalibreEnabledFromStepData(stepData)
			if err == nil {
				if got != nil {
					t.Fatalf("extractCalibreEnabledFromStepData(%q) = %q, nil err; want validation error", tc.enabled, *got)
				}
				t.Fatalf("extractCalibreEnabledFromStepData(%q) returned nil error; want validation error", tc.enabled)
			}

			var vErr *services.ValidationError
			if !errors.As(err, &vErr) {
				t.Fatalf("extractCalibreEnabledFromStepData(%q) returned %T (%v); want *services.ValidationError", tc.enabled, err, err)
			}
			if vErr.Field != "stepData.calibre.enabled" {
				t.Errorf("ValidationError.Field = %q, want %q", vErr.Field, "stepData.calibre.enabled")
			}
		})
	}
}

package settings

import "testing"

// TestBulkConfidenceFloorValidation table-tests the validation that
// pins `enrichment.bulk.confidence_floor` to a parseable float in
// [0.0, 1.0]. The validation moved to KindRatio's built-in
// validateRatio (see registry_test.go for the full coverage); this
// test exists to lock in the per-setting integration: a Setting
// registered with Kind=KindRatio inherits the bound rule without
// the registration site wiring a Validator field.
//
// Notable invariants encoded below:
//
//   - "  0.5 " is REJECTED: the validator does NOT implicitly trim;
//     the upstream config writer is expected to deliver the exact
//     stored form. Implicit trim would mask "user typed leading
//     space" bugs that are visible nowhere else.
//   - "0.0" and "1.0" are accepted (range is inclusive).
//   - Negative values, out-of-range values, and non-numeric values
//     all error.
func TestBulkConfidenceFloorValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "non-numeric is rejected", input: "banana", wantErr: true},
		{name: "above one is rejected", input: "1.5", wantErr: true},
		{name: "negative is rejected", input: "-0.1", wantErr: true},
		{name: "in range mid-value is accepted", input: "0.85", wantErr: false},
		{name: "untrimmed whitespace is rejected", input: "  0.5 ", wantErr: true},
		{name: "zero is accepted (inclusive lower bound)", input: "0.0", wantErr: false},
		{name: "one is accepted (inclusive upper bound)", input: "1.0", wantErr: false},
	}
	// The Setting under test is the live registration; we pull it
	// from the global registry rather than building a fresh literal
	// so the test fails loudly if the registration ever drifts away
	// from KindRatio (e.g. a future "store as enum of presets"
	// migration).
	got, ok := Get("enrichment.bulk.confidence_floor")
	if !ok {
		t.Fatalf("Get(%q): not registered", "enrichment.bulk.confidence_floor")
	}
	if got.Kind != KindRatio {
		t.Fatalf("enrichment.bulk.confidence_floor: Kind = %v, want KindRatio (the slider+numeric primitive on the frontend assumes ratio)", got.Kind)
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := Validate(got, tc.input)
			if tc.wantErr && err == nil {
				t.Fatalf("Validate(%q) = nil, want error", tc.input)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("Validate(%q) = %v, want nil", tc.input, err)
			}
		})
	}
}

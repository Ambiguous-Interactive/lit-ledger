package services

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestByValueWriterContract_DetectsSyntheticViolation parses an
// in-memory Go source with two violating functions and one approved
// shape, and confirms the walker flags only the violators. The main
// contract test runs against the live services tree; this test keeps
// the walker honest if the package is ever fully clean.
func TestByValueWriterContract_DetectsSyntheticViolation(t *testing.T) {
	t.Parallel()

	src := `package services

type widget struct {
	Name string
}

// Violator: write to by-value param, no widget in returns.
func validateWidget(w widget) error {
	w.Name = "norm"
	return nil
}

// Violator: normalize prefix, same shape.
func normalizeWidget(w widget) error {
	w.Name = "norm"
	return nil
}

// Approved: returns widget along with error so caller observes mutation.
func validateOkWidget(w widget) (widget, error) {
	w.Name = "norm"
	return w, nil
}

// Approved: returns *widget so caller observes the mutated value.
func validateStarWidget(w widget) (*widget, error) {
	w.Name = "norm"
	return &w, nil
}

// Approved: takes pointer — write is visible.
func validatePtrWidget(w *widget) error {
	w.Name = "norm"
	return nil
}

// Approved: by-value but no field write.
func validateInert(w widget) error {
	_ = w
	return nil
}

// Approved: prefix outside the validate*/normalize* set.
func touchWidget(w widget) error {
	w.Name = "norm"
	return nil
}
`

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "synth.go", src, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	got := byValueWriterViolations(fset, file)
	if len(got) != 2 {
		t.Fatalf("violations = %d (%v), want 2 (validateWidget + normalizeWidget)", len(got), got)
	}

	// Confirm both violator names appear in the output. Match the exact
	// ": function <name> " prefix that formatByValueWriterViolation emits
	// so this check cannot drift into a substring false-positive (e.g.
	// "validateWidget" inside "validateOkWidget").
	var sawValidate, sawNormalize bool
	for _, line := range got {
		if strings.Contains(line, ": function validateWidget ") {
			sawValidate = true
		}
		if strings.Contains(line, ": function normalizeWidget ") {
			sawNormalize = true
		}
	}
	if !sawValidate || !sawNormalize {
		t.Fatalf("violations missing one of expected names: %v", got)
	}
}

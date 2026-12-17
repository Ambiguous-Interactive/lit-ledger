package api

import (
	"fmt"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestMessageContractViolationsDetectsAllShapes exercises
// messageContractViolations with in-memory Go source for every detection
// rule in validation_error_detail_contract_test.go. The goal is to prove
// that the walker catches each documented anti-pattern; without this, a
// regression in the walker would silently re-open a leak class across the
// package (the main contract test only runs against the current snapshot
// of internal/api/*.go — if every offender gets removed, the walker could
// rot undetected).
func TestMessageContractViolationsDetectsAllShapes(t *testing.T) {
	t.Parallel()

	// Each snippet is pasted verbatim into a wrapper file that imports
	// nothing real — we only need the AST, not type info. Declarations
	// reference undefined identifiers (err, foo, e); that is fine because
	// parser.ParseFile does not resolve names.
	violating := []struct {
		name    string
		snippet string
		imports string
	}{
		{
			name:    "direct ident err.Error()",
			snippet: `_ = &ValidationError{Message: err.Error()}`,
		},
		{
			name:    "chained foo.Bar().Error()",
			snippet: `_ = &ValidationError{Message: foo.Bar().Error()}`,
		},
		{
			name:    "pointer-deref (*e).Error()",
			snippet: `_ = &ValidationError{Message: (*e).Error()}`,
		},
		{
			name:    "call-expr fmt.Errorf(...).Error()",
			imports: `"fmt"`,
			snippet: `_ = &ValidationError{Message: fmt.Errorf("x").Error()}`,
		},
		{
			name:    "fmt.Sprintf with err arg",
			imports: `"fmt"`,
			snippet: `_ = &ValidationError{Message: fmt.Sprintf("x: %v", err)}`,
		},
		{
			name:    "string concat prefix + err.Error()",
			snippet: `_ = &ValidationError{Message: "prefix: " + err.Error()}`,
		},
		{
			name:    "string concat err.Error() + suffix",
			snippet: `_ = &ValidationError{Message: err.Error() + " suffix"}`,
		},
		{
			name:    "non-ValidationError shape",
			snippet: `_ = testResultDTO{Message: err.Error()}`,
		},
		{
			name:    "aliased fmt import with Sprintf",
			imports: `f "fmt"`,
			snippet: `_ = &ValidationError{Message: f.Sprintf("x: %v", err)}`,
		},
		{
			name:    "different alias fx with Errorf",
			imports: `fx "fmt"`,
			snippet: `_ = &ValidationError{Message: fx.Errorf("x: %v", err)}`,
		},
		{
			name:    "dot fmt import with Sprintf",
			imports: `. "fmt"`,
			snippet: `_ = &ValidationError{Message: Sprintf("x: %v", err)}`,
		},
	}

	for _, tc := range violating {
		tc := tc
		t.Run("violates/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if !snippetViolates(t, tc.imports, tc.snippet) {
				t.Fatalf("expected violation for snippet: %s", tc.snippet)
			}
		})
	}

	approved := []struct {
		name    string
		snippet string
		imports string
	}{
		{
			name:    "pure basic literal",
			snippet: `_ = &ValidationError{Message: "must be absolute"}`,
		},
		{
			name:    "literal concat",
			snippet: `_ = &ValidationError{Message: "a" + "b"}`,
		},
		{
			name:    "clientSafeMessage wraps err.Error()",
			snippet: `_ = &ValidationError{Message: clientSafeMessage(err.Error())}`,
		},
		{
			name:    "clientSafeMessage wraps fmt.Sprintf(..., err)",
			imports: `"fmt"`,
			snippet: `_ = &ValidationError{Message: clientSafeMessage(fmt.Sprintf("x: %v", err))}`,
		},
		{
			name:    "fmt.Sprintf with only basic-literal args",
			imports: `"fmt"`,
			snippet: `_ = &ValidationError{Message: fmt.Sprintf("x: %s", "y")}`,
		},
		{
			name:    "bare Sprintf with no fmt import is ignored",
			snippet: `_ = &ValidationError{Message: Sprintf("x: %v", err)}`,
		},
	}

	for _, tc := range approved {
		tc := tc
		t.Run("approves/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if snippetViolates(t, tc.imports, tc.snippet) {
				t.Fatalf("unexpected violation for snippet: %s", tc.snippet)
			}
		})
	}
}

// snippetViolates parses `snippet` inside a minimal Go file (optionally
// with `imports`, a single import spec or parenthesized group body)
// and runs the shared walker, returning true if it produced at least
// one violation.
func snippetViolates(t *testing.T, imports, snippet string) bool {
	t.Helper()

	var importBlock string
	if imports != "" {
		importBlock = "import (\n\t" + imports + "\n)\n\n"
	}

	src := fmt.Sprintf(`package api

%sfunc _sample() {
	%s
}
`, importBlock, snippet)

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "snippet.go", src, 0)
	if err != nil {
		t.Fatalf("ParseFile(snippet): %v\n---\n%s", err, src)
	}
	v := messageContractViolations(fset, file)
	if len(v) > 0 {
		reasons := make([]string, 0, len(v))
		for _, violation := range v {
			reasons = append(reasons, violation.Line)
		}
		t.Logf("violations: %s", strings.Join(reasons, "; "))
		return true
	}
	return false
}

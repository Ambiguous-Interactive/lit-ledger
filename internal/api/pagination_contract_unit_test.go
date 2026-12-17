package api

import (
	"fmt"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestPaginationContractViolationsDetectsAllShapes exercises
// paginationContractViolations against synthetic Go source for every
// detection rule in pagination_contract_test.go. Without this, a
// regression in the walker would silently re-open the bug class across
// the package (the main contract test only runs against the current
// snapshot of internal/api/*.go — if every offender is fixed, a walker
// bug could rot undetected).
func TestPaginationContractViolationsDetectsAllShapes(t *testing.T) {
	t.Parallel()

	violating := []struct {
		name    string
		snippet string
		// imports is additional top-level Go source (typically import
		// stanzas) inserted before the snippet so the file parses with
		// aliased / dot imports. Kept optional so the pre-existing
		// simple fixtures stay readable.
		imports string
	}{
		{
			name: "unpagedListMetadata without reject guard",
			snippet: `func List(c echoContext) error {
	xs := fetch(c)
	_ = unpagedListMetadata(len(xs))
	return nil
}`,
		},
		{
			name: "ListMetadata literal with explicit Offset: 0 no guard",
			snippet: `func List(c echoContext) error {
	xs := fetch(c)
	_ = ListMetadata{Total: len(xs), Limit: len(xs), Offset: 0}
	return nil
}`,
		},
		{
			name: "ListMetadata literal with Offset omitted no guard",
			snippet: `func List(c echoContext) error {
	xs := fetch(c)
	_ = ListMetadata{Total: len(xs), Limit: len(xs)}
	return nil
}`,
		},
		{
			name: "guard appears after the literal",
			snippet: `func List(c echoContext) error {
	xs := fetch(c)
	_ = ListMetadata{Total: len(xs), Limit: len(xs), Offset: 0}
	if err := rejectPaginationParams(c); err != nil {
		return err
	}
	return nil
}`,
		},
		{
			name: "reject guard after unpagedListMetadata call",
			snippet: `func List(c echoContext) error {
	_ = unpagedListMetadata(3)
	if err := rejectPaginationParams(c); err != nil {
		return err
	}
	return nil
}`,
		},
		{
			name: "positional ListMetadata with zero Offset no guard",
			snippet: `func List(c echoContext) error {
	xs := fetch(c)
	_ = ListMetadata{len(xs), len(xs), 0}
	return nil
}`,
		},
		{
			name: "positional ListMetadata with omitted Offset no guard",
			snippet: `func List(c echoContext) error {
	xs := fetch(c)
	_ = ListMetadata{len(xs), len(xs)}
	return nil
}`,
		},
		{
			name: "qualified helper selector no guard on unpagedListMetadata",
			snippet: `func List(c echoContext) error {
	_ = apiutil.UnpagedListMetadata(3)
	return nil
}`,
		},
		{
			name: "aliased helper selector no guard on unpagedListMetadata",
			snippet: `func List(c echoContext) error {
	_ = au.UnpagedListMetadata(3)
	return nil
}`,
		},
		{
			name: "dot-imported helper no guard on unpagedListMetadata",
			// With a dot-imported apiutil the exported PascalCase spelling
			// is a bare ident; the walker still flags the unguarded call.
			imports: `import . "` + "github.com/Ambiguous-Interactive/lit-ledger/internal/api/apiutil" + `"`,
			snippet: `func List(c echoContext) error {
	_ = UnpagedListMetadata(3)
	return nil
}`,
		},
	}

	for _, tc := range violating {
		tc := tc
		t.Run("violates/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if !paginationSnippetViolatesWithImports(t, tc.imports, tc.snippet) {
				t.Fatalf("expected violation for snippet:\n%s", tc.snippet)
			}
		})
	}

	approved := []struct {
		name    string
		snippet string
		imports string
	}{
		{
			name: "unpagedListMetadata guarded by rejectPaginationParams",
			snippet: `func List(c echoContext) error {
	if err := rejectPaginationParams(c); err != nil {
		return err
	}
	_ = unpagedListMetadata(3)
	return nil
}`,
		},
		{
			name: "unpagedListMetadata guarded by rejectOffsetParam",
			snippet: `func List(c echoContext) error {
	if err := rejectOffsetParam(c); err != nil {
		return err
	}
	_ = unpagedListMetadata(3)
	return nil
}`,
		},
		{
			name: "unpagedListMetadata guarded by rejectLimitParam",
			snippet: `func List(c echoContext) error {
	if err := rejectLimitParam(c); err != nil {
		return err
	}
	_ = unpagedListMetadata(3)
	return nil
}`,
		},
		{
			name: "ListMetadata literal with parsePagination produces real offset",
			snippet: `func List(c echoContext) error {
	limit, offset := parsePagination(c)
	_ = ListMetadata{Total: 0, Limit: limit, Offset: offset}
	return nil
}`,
		},
		{
			name: "ListMetadata literal with parseWindowedPagination",
			snippet: `func List(c echoContext) error {
	limit, offset, fetch, err := parseWindowedPagination(c, 1000, "endpoint")
	if err != nil {
		return err
	}
	_ = fetch
	_ = ListMetadata{Total: 0, Limit: limit, Offset: offset}
	return nil
}`,
		},
		{
			name: "ListMetadata with non-zero explicit offset is outside contract",
			snippet: `func List(c echoContext) error {
	_ = ListMetadata{Total: 0, Limit: 0, Offset: 5}
	return nil
}`,
		},
		{
			name: "ListMetadata with variable Offset is outside contract",
			snippet: `func List(c echoContext) error {
	offset := 2
	_ = ListMetadata{Total: 0, Limit: 0, Offset: offset}
	return nil
}`,
		},
		{
			name: "engine-branch shape: reject before ListMetadata literal",
			snippet: `func Get(c echoContext) error {
	if err := rejectOffsetParam(c); err != nil {
		return err
	}
	limit := 20
	_ = ListMetadata{Total: 0, Limit: limit, Offset: 0}
	return nil
}`,
		},
		{
			name: "positional ListMetadata with non-zero Offset is outside contract",
			snippet: `func List(c echoContext) error {
	_ = ListMetadata{1, 1, 5}
	return nil
}`,
		},
		{
			name: "qualified helper selector guard before unpagedListMetadata",
			// Models the post-relocation shape: helpers live in an
			// apiutil sub-package. The walker matches both the reject
			// and the constructor via their exported PascalCase
			// spellings.
			snippet: `func List(c echoContext) error {
	if err := apiutil.RejectPaginationParams(c); err != nil {
		return err
	}
	_ = apiutil.UnpagedListMetadata(3)
	return nil
}`,
		},
		{
			name: "aliased helper selector guard before unpagedListMetadata",
			snippet: `func List(c echoContext) error {
	if err := au.RejectPaginationParams(c); err != nil {
		return err
	}
	_ = au.UnpagedListMetadata(3)
	return nil
}`,
		},
		{
			name:    "dot-imported helper guard before unpagedListMetadata",
			imports: `import . "github.com/Ambiguous-Interactive/lit-ledger/internal/api/apiutil"`,
			snippet: `func List(c echoContext) error {
	if err := RejectPaginationParams(c); err != nil {
		return err
	}
	_ = UnpagedListMetadata(3)
	return nil
}`,
		},
		{
			// Rule #20 is a LEXICAL contract, not a control-flow contract.
			// A guard call syntactically preceding the flagged site
			// satisfies the walker even if the guard lives on an
			// unreachable branch. This pins that by-design behavior so a
			// future "make it control-flow aware" change is an explicit
			// choice rather than an accidental regression. The intended
			// discipline is: authors place the guard at function entry;
			// the integration test in pagination_reject_integration_test
			// is the layer that asserts runtime behavior on the wire.
			name: "guard_in_dead_branch_passes_by_design",
			snippet: `func List(c echoContext) error {
	if false {
		if err := rejectPaginationParams(c); err != nil {
			return err
		}
	}
	_ = unpagedListMetadata(3)
	return nil
}`,
		},
	}

	for _, tc := range approved {
		tc := tc
		t.Run("approves/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if paginationSnippetViolatesWithImports(t, tc.imports, tc.snippet) {
				t.Fatalf("unexpected violation for snippet:\n%s", tc.snippet)
			}
		})
	}
}

// paginationSnippetViolatesWithImports parses `snippet` inside a
// minimal Go file (optionally prefixed with the given `imports`
// stanza) and runs the shared walker, returning true if it produced
// at least one violation.
func paginationSnippetViolatesWithImports(t *testing.T, imports, snippet string) bool {
	t.Helper()

	// Parser does not resolve names — unreferenced helpers do not need
	// declarations. The snippets call rejectOffsetParam /
	// rejectLimitParam / rejectPaginationParams / parsePagination /
	// parseWindowedPagination / unpagedListMetadata / fetch / aliased
	// apiutil members, none of which need to exist for
	// `parser.ParseFile` to succeed. The dot-import fixture references
	// a real in-repo path that does not yet exist; `parser.ParseFile`
	// with mode 0 does not resolve imports, so the test is hermetic.
	src := fmt.Sprintf(`package sample

%s

%s
`, imports, snippet)

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "snippet.go", src, 0)
	if err != nil {
		t.Fatalf("ParseFile(snippet): %v\n---\n%s", err, src)
	}
	violations := paginationContractViolations(fset, file)
	if len(violations) > 0 {
		reasons := make([]string, 0, len(violations))
		for _, v := range violations {
			reasons = append(reasons, v.Line)
		}
		t.Logf("violations: %s", strings.Join(reasons, "; "))
		return true
	}
	return false
}

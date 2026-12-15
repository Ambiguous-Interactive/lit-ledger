package api

import (
	"fmt"
	"go/ast"
	"go/token"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestPaginationContract enforces rule #20 in `.llm/context.md`: list
// endpoints that hard-code `Meta.Offset=0` (or use `unpagedListMetadata`)
// MUST reject caller-supplied `offset` / `limit` query params at the top
// of the handler. Silently dropping those params while emitting a
// ListResponse whose `meta.offset=0` lies about what the server did.
//
// The walker runs over every non-test Go file in internal/api/ and flags
// two shapes:
//
//  1. Any call to `unpagedListMetadata(...)` whose enclosing function
//     does NOT contain an earlier (by token.Pos) call to
//     `rejectOffsetParam`, `rejectLimitParam`, or
//     `rejectPaginationParams`.
//
//  2. Any `ListMetadata{...}` composite literal whose enclosing function
//     does NOT contain an earlier call to one of:
//     `rejectOffsetParam`, `rejectLimitParam`, `rejectPaginationParams`,
//     `parsePagination`, or `parseWindowedPagination` — and whose
//     `Offset` field is either explicitly `0` or omitted (Go
//     zero-initializes to 0). Positional ListMetadata literals are
//     inspected via element index 2 (the Offset slot); a positional
//     `ListMetadata{0, 0, 0}` is treated the same as a keyed literal
//     with `Offset: 0`.
//
// Shape 2 also catches sites that hand-construct a ListMetadata literal
// instead of routing through `unpagedListMetadata`.
//
// Source positions are compared via go/token so this test is robust
// against formatting (per rule #17). Import-local names are resolved via
// testutil.ImportLocalNames (per rule #19); dot-imports and aliases
// route to the same detection path, and an exported shape of the helper
// set (e.g. `apiutil.RejectOffsetParam`) also satisfies the contract —
// so a future refactor that splits the helpers into a sub-package does
// not silently disable the contract.
//
// Lexical, not control-flow aware: the walker checks for a guard call
// whose token.Pos strictly precedes the flagged site. A guard placed in
// a dead branch (`if false { rejectOffsetParam(c) }`) therefore passes
// by design. The rule's intent is that authors put the guard at
// function entry; the contract test pins the source-level discipline,
// not the runtime behavior. The handler integration tests in
// `pagination_reject_integration_test.go` are the layer that asserts
// the runtime contract (actual 400 on the wire for `?offset=5`).
func TestPaginationContract(t *testing.T) {
	t.Parallel()

	fset, pkgs := parsePackagesByFileName(t, ".", func(name string) bool {
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	})

	var violations []paginationContractViolation
	for _, files := range pkgs {
		for _, file := range files {
			violations = append(violations, paginationContractViolations(fset, file)...)
		}
	}

	if len(violations) == 0 {
		return
	}

	sort.Slice(violations, func(i, j int) bool {
		if violations[i].Pos.Filename != violations[j].Pos.Filename {
			return violations[i].Pos.Filename < violations[j].Pos.Filename
		}
		return violations[i].Pos.Line < violations[j].Pos.Line
	})

	msgs := make([]string, 0, len(violations))
	for _, v := range violations {
		msgs = append(msgs, v.Line)
	}
	t.Fatalf("pagination contract violations:\n%s", strings.Join(msgs, "\n"))
}

// paginationContractViolation describes a single flagged site.
type paginationContractViolation struct {
	Pos  token.Position
	Line string
}

// paginationContractViolations walks an *ast.File and returns every site
// that fails rule #20. Factored out so the unit test can exercise it
// against synthetic source.
func paginationContractViolations(fset *token.FileSet, file *ast.File) []paginationContractViolation {
	var out []paginationContractViolation

	helperResolver := newPaginationHelperResolver(file)

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}

		// unpagedListMetadata is the canonical constructor; it is the
		// function the rule tells handlers to call. Its own body trivially
		// contains `ListMetadata{..., Offset: 0}` by design — exempt it so
		// the contract does not flag the helper that codifies the rule.
		// The guard matches any of the exported/unexported shape so the
		// exempt stays in force if the helper is moved to a sub-package.
		if fn.Recv == nil && fn.Name != nil {
			n := fn.Name.Name
			if n == "unpagedListMetadata" || n == "UnpagedListMetadata" {
				continue
			}
		}

		rejectPositions, paginationParsePositions := collectGuardCallPositions(fn, helperResolver)

		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.CallExpr:
				if !helperResolver.isHelperCall(node, "unpagedListMetadata") {
					return true
				}
				if !posPrecededBy(node.Pos(), rejectPositions) {
					pos := fset.Position(node.Pos())
					out = append(out, paginationContractViolation{
						Pos: pos,
						Line: fmt.Sprintf(
							"%s:%d: function %q calls unpagedListMetadata without a preceding rejectOffsetParam / rejectLimitParam / rejectPaginationParams",
							pos.Filename, pos.Line, fn.Name.Name,
						),
					})
				}
			case *ast.CompositeLit:
				if !isListMetadataLit(node) {
					return true
				}
				if !offsetFieldIsZero(node) {
					return true
				}
				guardPositions := append([]token.Pos(nil), rejectPositions...)
				guardPositions = append(guardPositions, paginationParsePositions...)
				if posPrecededBy(node.Pos(), guardPositions) {
					return true
				}
				pos := fset.Position(node.Pos())
				out = append(out, paginationContractViolation{
					Pos: pos,
					Line: fmt.Sprintf(
						"%s:%d: function %q constructs ListMetadata{Offset: 0} without a preceding rejectOffsetParam / rejectLimitParam / rejectPaginationParams / parsePagination / parseWindowedPagination",
						pos.Filename, pos.Line, fn.Name.Name,
					),
				})
			}
			return true
		})
	}

	return out
}

// collectGuardCallPositions returns positions of reject* calls and
// parsePagination / parseWindowedPagination calls inside the function
// body. The two slices are separated so the walker can demand that
// `unpagedListMetadata` sites specifically route through a reject
// guard, while hand-constructed `ListMetadata{Offset:0}` literals may
// also satisfy the contract via a pagination-parser call (which
// produces a real offset rather than a silent zero).
func collectGuardCallPositions(fn *ast.FuncDecl, resolver *paginationHelperResolver) (rejectPositions, paginationParsePositions []token.Pos) {
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch {
		case resolver.isHelperCall(call, "rejectOffsetParam"),
			resolver.isHelperCall(call, "rejectLimitParam"),
			resolver.isHelperCall(call, "rejectPaginationParams"):
			rejectPositions = append(rejectPositions, call.Pos())
		case resolver.isHelperCall(call, "parsePagination"),
			resolver.isHelperCall(call, "parseWindowedPagination"):
			paginationParsePositions = append(paginationParsePositions, call.Pos())
		}
		return true
	})
	return rejectPositions, paginationParsePositions
}

// paginationHelperResolver resolves helper identifiers across the three
// import shapes the walker must tolerate:
//
//  1. Bare ident (`rejectOffsetParam(c)`) — the in-package shape today.
//  2. Dot import (`. "…/apiutil"` + `RejectOffsetParam(c)`) — matches
//     when the file dot-imports any package; the PascalCase spelling
//     then lights up the bare-ident branch.
//  3. Qualified selector (`apiutil.RejectOffsetParam(c)`) — matches any
//     `<ident>.<Sel>` expression whose selector matches the helper's
//     lowercase (in-package) or PascalCase (exported) spelling.
//
// The resolver is intentionally import-path-agnostic: the future
// sub-package path is not known at contract-authoring time. A fully
// rule-#19 compliant implementation would resolve to a specific path
// via testutil.ImportLocalNames, but that ties the contract to a path
// that does not yet exist. Instead we rely on the uniquely-named
// helpers (`rejectOffsetParam` / `RejectOffsetParam`, etc.) and accept
// any package-qualified ident whose selector matches. The only
// false-positive class is a same-named function in an unrelated
// package, which is a naming collision the reviewer is expected to
// catch — `RejectOffsetParam` is a strong guard-word.
//
// testutil.ImportLocalNames is still queried against a speculative
// relocation target ("…/internal/api/apiutil") so rule #19's
// `dotImported` flag is honored for the concrete path once it exists:
// a dot-import of that path lights up `anyDotImport` directly rather
// than via the generic dot-import scan below.
type paginationHelperResolver struct {
	// anyDotImport signals that the file has at least one `. "pkg"`
	// import, in which case PascalCase-named helpers may appear as
	// bare idents.
	anyDotImport bool
}

// newPaginationHelperResolver inspects file's imports to learn which
// shapes of helper call are reachable. Every file that dot-imports any
// package flips anyDotImport on.
func newPaginationHelperResolver(file *ast.File) *paginationHelperResolver {
	r := &paginationHelperResolver{}
	if file == nil {
		return r
	}

	// Rule-#19 probe: if helpers are moved to an in-repo apiutil
	// sub-package and the current file dot-imports it, honor the
	// dotImported flag. Unreachable today (no file imports that path)
	// but the probe documents the intended resolution path.
	if _, dotProbed, _ := testutil.ImportLocalNames(file, "github.com/Ambiguous-Interactive/lit-ledger/internal/api/apiutil"); dotProbed {
		r.anyDotImport = true
	}

	for _, imp := range file.Imports {
		if imp == nil || imp.Name == nil {
			continue
		}
		if imp.Name.Name == "." {
			r.anyDotImport = true
		}
	}

	return r
}

// isHelperCall reports whether call dispatches to the named helper
// under any of the three supported shapes. `name` is the in-package
// (lowercase-initial) spelling; the PascalCase spelling is derived by
// uppercasing the first rune.
func (r *paginationHelperResolver) isHelperCall(call *ast.CallExpr, name string) bool {
	if call == nil || name == "" {
		return false
	}
	exportedName := exportName(name)

	switch fun := call.Fun.(type) {
	case *ast.Ident:
		if fun.Name == name {
			return true
		}
		// Dot-import shape: PascalCase bare ident resolves to the
		// dot-imported helper package. Match only when the file has a
		// dot import so unrelated local functions with the same
		// capitalised name (should any exist) are not flagged.
		if r.anyDotImport && fun.Name == exportedName {
			return true
		}
		return false
	case *ast.SelectorExpr:
		if fun.Sel == nil {
			return false
		}
		if fun.Sel.Name != name && fun.Sel.Name != exportedName {
			return false
		}
		// A selector on any ident counts. We do not require the receiver
		// ident to be a known imported package name — the helper name
		// set is unique enough that a collision is a reviewer signal
		// rather than a walker-design problem.
		_, ok := fun.X.(*ast.Ident)
		return ok
	default:
		return false
	}
}

// exportName returns the PascalCase spelling of an in-package helper:
// "rejectOffsetParam" → "RejectOffsetParam". Empty string stays empty.
func exportName(name string) string {
	if name == "" {
		return ""
	}
	first := name[0]
	if first >= 'a' && first <= 'z' {
		return string(first-('a'-'A')) + name[1:]
	}
	return name
}

// isListMetadataLit reports whether lit is a `ListMetadata{...}` literal.
// Qualified selectors like `api.ListMetadata{...}` also match so callers
// from other packages (should any ever appear in this directory) are
// included. package-qualified literals are rare in-package but cheap to
// handle.
func isListMetadataLit(lit *ast.CompositeLit) bool {
	switch t := lit.Type.(type) {
	case *ast.Ident:
		return t.Name == "ListMetadata"
	case *ast.SelectorExpr:
		return t.Sel != nil && t.Sel.Name == "ListMetadata"
	default:
		return false
	}
}

// offsetFieldIsZero reports whether the ListMetadata literal's Offset
// field is explicitly `0` OR omitted (Go zero-initializes to 0), under
// both keyed and positional literal shapes.
//
// Keyed form: any `Offset: X` key-value pair is inspected; non-literal
// or non-zero X means the author already has a real offset.
//
// Positional form: the ListMetadata struct declares fields in order
// Total, Limit, Offset, so element index 2 is Offset. A positional
// literal with fewer than 3 elements zero-initializes Offset by
// omission, which is also in scope.
func offsetFieldIsZero(lit *ast.CompositeLit) bool {
	if len(lit.Elts) == 0 {
		return true
	}
	// Positional vs keyed: a literal is positional iff its first
	// element is NOT a KeyValueExpr. Go requires uniform choice, so one
	// check on the head element is authoritative.
	if _, keyed := lit.Elts[0].(*ast.KeyValueExpr); !keyed {
		// Positional: Offset is the third element (index 2). Fewer
		// elements means Offset is zero-initialized by omission.
		if len(lit.Elts) < 3 {
			return true
		}
		basicLit, ok := lit.Elts[2].(*ast.BasicLit)
		if !ok {
			return false
		}
		return basicLit.Kind == token.INT && basicLit.Value == "0"
	}

	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			return false
		}
		keyIdent, ok := kv.Key.(*ast.Ident)
		if !ok || keyIdent.Name != "Offset" {
			continue
		}
		basicLit, ok := kv.Value.(*ast.BasicLit)
		if !ok {
			return false
		}
		return basicLit.Kind == token.INT && basicLit.Value == "0"
	}
	// Offset omitted — Go zero-initializes to 0.
	return true
}

// posPrecededBy reports whether target appears strictly after any guard
// in guards (by token.Pos ordering within the same file).
func posPrecededBy(target token.Pos, guards []token.Pos) bool {
	for _, g := range guards {
		if g < target {
			return true
		}
	}
	return false
}

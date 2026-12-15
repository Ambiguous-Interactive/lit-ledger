package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestPublishStatusTerminalCarriesBooksInvalidate locks CLAUDE.md
// rule 26 at the source level: every
// `eventbus.MustNewEvent(eventbus.TopicJobs, eventbus.ActionStatus, …)`
// call inside `internal/services/enrichment_job_service.go` MUST
// produce an event whose Invalidate list includes `[]string{"books"}`
// when the surrounding context references a terminal job status.
//
// Two complementary AST checks make the contract robust:
//
//  1. Helper-call match — the call site forwards an enrichment-helper
//     invocation (today: `enrichmentTerminalInvalidate(...)`) into
//     `eventbus.WithInvalidate`. We assert the helper's body contains
//     a literal `[]string{"books"}` element.
//
//  2. Inline-literal match — if a future refactor inlines the keys as
//     `[]string{"books"}` into a `WithInvalidate` argument list, that
//     also satisfies the contract.
//
// At least one of (1) or (2) MUST hold for every terminal call site.
// The walker honors import aliasing via testutil.ImportLocalNames per
// CLAUDE.md rule 19 so dot-imports / aliases of the eventbus or
// models packages cannot bypass the contract.
func TestPublishStatusTerminalCarriesBooksInvalidate(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}

	servicesDir := filepath.Dir(thisFile)
	sourcePath := filepath.Join(servicesDir, "enrichment_job_service.go")

	files := testutil.WalkGoSourceFiles(t, []string{servicesDir}, testutil.WalkOptions{})
	var matched bool
	for _, f := range files {
		if f == sourcePath {
			matched = true
			break
		}
	}
	if !matched {
		t.Fatalf("walker did not find %s", sourcePath)
	}

	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, sourcePath, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", sourcePath, err)
	}

	eventbusNames, eventbusDot, _ := testutil.ImportLocalNames(node,
		"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus")
	if len(eventbusNames) == 0 && !eventbusDot {
		t.Fatal("eventbus import not resolved; cannot enforce terminal-invalidate contract")
	}
	modelsNames, modelsDot, _ := testutil.ImportLocalNames(node,
		"github.com/Ambiguous-Interactive/lit-ledger/internal/models")
	if len(modelsNames) == 0 && !modelsDot {
		t.Fatal("models import not resolved; cannot enforce terminal-invalidate contract")
	}

	// Resolve helper-function bodies up front so the per-call check can
	// inspect their literal sets without re-walking the file. Today only
	// `enrichmentTerminalInvalidate` qualifies; if a future refactor adds
	// siblings, name them here.
	helperBodies := collectHelperFuncs(node, []string{"enrichmentTerminalInvalidate"})
	if _, ok := helperBodies["enrichmentTerminalInvalidate"]; !ok {
		t.Fatal("enrichmentTerminalInvalidate helper not found; cannot enforce terminal-invalidate contract")
	}
	if !helperBodyContainsBooksLiteral(helperBodies["enrichmentTerminalInvalidate"]) {
		t.Fatalf("enrichmentTerminalInvalidate body missing []string{\"books\"} literal at %s",
			fset.Position(helperBodies["enrichmentTerminalInvalidate"].Pos()))
	}

	// Walk every CallExpr; for each `eventbus.MustNewEvent(eventbus.TopicJobs,
	// eventbus.ActionStatus, ...)`, decide whether the surrounding func body
	// references a terminal status (e.g. `models.EnrichmentJobStatus*` or the
	// IsTerminal() method). When it does, assert the call's WithInvalidate
	// argument list either:
	//   - includes a literal `[]string{"books"}`, OR
	//   - forwards `enrichmentTerminalInvalidate(...)` (which the helper
	//     check above proved carries the literal).
	violations := make([]string, 0)
	ast.Inspect(node, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			return true
		}
		bodyMentionsTerminal := funcBodyMentionsTerminalStatus(fn.Body, modelsNames, modelsDot)
		if !bodyMentionsTerminal {
			return true
		}
		// Pre-compute the set of identifiers in fn.Body that received an
		// `enrichmentTerminalInvalidate(...)` value — either via short-var
		// declaration (`v := enrichmentTerminalInvalidate(...)`) or via
		// regular assignment (`v = enrichmentTerminalInvalidate(...)`).
		// The contract is satisfied when WithInvalidate spreads one of
		// these names with `...`.
		terminalVars := collectTerminalAssignedVars(fn.Body)
		ast.Inspect(fn.Body, func(inner ast.Node) bool {
			call, ok := inner.(*ast.CallExpr)
			if !ok || !isMustNewEventStatusCall(call, eventbusNames, eventbusDot) {
				return true
			}
			// The call carries WithInvalidate options inside its arg list
			// (variadic Option). Locate any nested CallExpr whose function
			// resolves to eventbus.WithInvalidate, then scan its args for
			// either a "books" literal, an enrichmentTerminalInvalidate
			// forwarding call, OR a spread of a variable previously
			// assigned from enrichmentTerminalInvalidate.
			ok = mustNewEventCallSatisfiesContract(call, eventbusNames, eventbusDot, terminalVars)
			if !ok {
				violations = append(violations, fset.Position(call.Pos()).String())
			}
			return true
		})
		return true
	})

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("terminal-status MustNewEvent calls missing []string{\"books\"} invalidate:\n%s",
			strings.Join(violations, "\n"))
	}
}

// collectHelperFuncs returns a map from helper name to its FuncDecl body
// for every name in `wanted` that exists in the file. Top-level
// (non-method) functions only — enrichmentTerminalInvalidate is a
// package-scoped helper.
func collectHelperFuncs(file *ast.File, wanted []string) map[string]*ast.FuncDecl {
	want := make(map[string]struct{}, len(wanted))
	for _, n := range wanted {
		want[n] = struct{}{}
	}
	out := make(map[string]*ast.FuncDecl)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		if _, ok := want[fn.Name.Name]; !ok {
			continue
		}
		out[fn.Name.Name] = fn
	}
	return out
}

// helperBodyContainsBooksLiteral reports whether the helper body
// contains a `[]string{"books"}` composite literal anywhere in its
// statements.
func helperBodyContainsBooksLiteral(fn *ast.FuncDecl) bool {
	if fn == nil || fn.Body == nil {
		return false
	}
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		if isBooksStringSlice(n) {
			found = true
			return false
		}
		return true
	})
	return found
}

// isBooksStringSlice matches `[]string{"books"}` composite literals.
// Tolerates extra trailing elements so a hypothetical
// `[]string{"books", "v2"}` still passes — only "books" must be the
// first element to satisfy the cache-key contract.
func isBooksStringSlice(n ast.Node) bool {
	cl, ok := n.(*ast.CompositeLit)
	if !ok {
		return false
	}
	at, ok := cl.Type.(*ast.ArrayType)
	if !ok {
		return false
	}
	if at.Len != nil { // not a slice literal
		return false
	}
	id, ok := at.Elt.(*ast.Ident)
	if !ok || id.Name != "string" {
		return false
	}
	if len(cl.Elts) == 0 {
		return false
	}
	first, ok := cl.Elts[0].(*ast.BasicLit)
	if !ok || first.Kind != token.STRING {
		return false
	}
	return first.Value == `"books"`
}

// isMustNewEventStatusCall matches `<eventbus>.MustNewEvent(<eventbus>.TopicJobs,
// <eventbus>.ActionStatus, …)` honoring import-local names.
func isMustNewEventStatusCall(call *ast.CallExpr, names map[string]struct{}, dotImport bool) bool {
	if !isQualifiedSelectorCall(call.Fun, names, dotImport, "MustNewEvent") {
		return false
	}
	if len(call.Args) < 2 {
		return false
	}
	if !isQualifiedSelectorIdent(call.Args[0], names, dotImport, "TopicJobs") {
		return false
	}
	if !isQualifiedSelectorIdent(call.Args[1], names, dotImport, "ActionStatus") {
		return false
	}
	return true
}

// isQualifiedSelectorCall reports whether expr is a CallExpr's Fun
// resolving to <pkg>.<sel> (or just <sel> when the package is dot-imported).
func isQualifiedSelectorCall(expr ast.Expr, names map[string]struct{}, dotImport bool, sel string) bool {
	switch fn := expr.(type) {
	case *ast.SelectorExpr:
		if fn.Sel == nil || fn.Sel.Name != sel {
			return false
		}
		x, ok := fn.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, matched := names[x.Name]
		return matched
	case *ast.Ident:
		return dotImport && fn.Name == sel
	}
	return false
}

// isQualifiedSelectorIdent reports whether expr resolves to <pkg>.<name>
// (or just <name> when the package is dot-imported).
func isQualifiedSelectorIdent(expr ast.Expr, names map[string]struct{}, dotImport bool, name string) bool {
	switch x := expr.(type) {
	case *ast.SelectorExpr:
		if x.Sel == nil || x.Sel.Name != name {
			return false
		}
		id, ok := x.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, matched := names[id.Name]
		return matched
	case *ast.Ident:
		return dotImport && x.Name == name
	}
	return false
}

// mustNewEventCallSatisfiesContract checks that one of the call's
// trailing Option arguments is a `<eventbus>.WithInvalidate(...)` call
// whose own arg list either contains a `[]string{"books"}` literal,
// forwards an `enrichmentTerminalInvalidate(...)` call, OR spreads a
// variable previously assigned from `enrichmentTerminalInvalidate`.
func mustNewEventCallSatisfiesContract(
	call *ast.CallExpr,
	names map[string]struct{},
	dotImport bool,
	terminalVars map[string]struct{},
) bool {
	for _, arg := range call.Args {
		opt, ok := arg.(*ast.CallExpr)
		if !ok {
			continue
		}
		if !isQualifiedSelectorCall(opt.Fun, names, dotImport, "WithInvalidate") {
			continue
		}
		// Match either a forwarded enrichmentTerminalInvalidate(...)
		// call, an inline `[]string{"books"}` literal, OR a spread of
		// a variable bound to enrichmentTerminalInvalidate's result.
		for _, optArg := range opt.Args {
			if forwardsTerminalHelper(optArg) {
				return true
			}
			if isBooksStringSlice(optArg) {
				return true
			}
			if id, ok := optArg.(*ast.Ident); ok {
				if _, ok := terminalVars[id.Name]; ok {
					return true
				}
			}
		}
	}
	return false
}

// collectTerminalAssignedVars walks body and returns the set of
// identifier names that received an `enrichmentTerminalInvalidate(...)`
// value via short-var decl OR plain assignment. Used to honor the
// publishStatus shape:
//
//	invalidate := enrichmentInvalidate(jobID)
//	if … IsTerminal() { invalidate = enrichmentTerminalInvalidate(jobID) }
//	eventbus.MustNewEvent(…, eventbus.WithInvalidate(invalidate...), …)
//
// The walker is intentionally lenient: if `enrichmentTerminalInvalidate`
// is assigned ANYWHERE in the body, the name is considered terminal
// (even on a conditional branch). This is an over-approximation that
// trades a small risk of false negatives for resilience to future
// refactors that move the assignment around.
func collectTerminalAssignedVars(body *ast.BlockStmt) map[string]struct{} {
	out := make(map[string]struct{})
	if body == nil {
		return out
	}
	ast.Inspect(body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		// LHS / RHS must be 1:1 — multi-value assignments are not the
		// shape publishStatus uses, and skipping them avoids spurious
		// matches when a helper returns (value, error).
		if len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		if !forwardsTerminalHelper(assign.Rhs[0]) {
			return true
		}
		id, ok := assign.Lhs[0].(*ast.Ident)
		if !ok {
			return true
		}
		out[id.Name] = struct{}{}
		return true
	})
	return out
}

// forwardsTerminalHelper reports whether expr is a call to the
// `enrichmentTerminalInvalidate` helper (typically with `...` spread).
func forwardsTerminalHelper(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok {
		return false
	}
	return id.Name == "enrichmentTerminalInvalidate"
}

// funcBodyMentionsTerminalStatus reports whether body contains any
// reference to the terminal-status surface — either one of the
// `models.EnrichmentJobStatusCompleted/Failed/Cancelled` constants or
// a call to `IsTerminal()` on a status value.
func funcBodyMentionsTerminalStatus(body *ast.BlockStmt, modelsNames map[string]struct{}, modelsDot bool) bool {
	terminalConsts := map[string]struct{}{
		"EnrichmentJobStatusCompleted": {},
		"EnrichmentJobStatusFailed":    {},
		"EnrichmentJobStatusCancelled": {},
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if x.Sel == nil {
				return true
			}
			if _, ok := terminalConsts[x.Sel.Name]; ok {
				if id, ok := x.X.(*ast.Ident); ok {
					if _, ok := modelsNames[id.Name]; ok {
						found = true
						return false
					}
				}
			}
			if x.Sel.Name == "IsTerminal" {
				found = true
				return false
			}
		case *ast.Ident:
			if modelsDot {
				if _, ok := terminalConsts[x.Name]; ok {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

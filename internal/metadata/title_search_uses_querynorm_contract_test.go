package metadata

import (
	"fmt"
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

// TestTitleSearchUsesQuerynormContract is a source-level contract: every
// type that implements Provider AND defines a SearchByTitle method MUST
// reference querynorm.Variants somewhere in the same .go file.
//
// Rationale: a provider that hand-rolls its title query bypasses the
// decorated-title cascade (e.g. "The Horse and His Boy (The Chronicles
// of Narnia, No. 5)") and silently regresses recall. The contract pins
// the integration into source so a future provider can't ship without
// it. See [.llm/skills/source-query-resilience/SKILL.md].
//
// Scope: every .go file under internal/metadata/ (excluding tests and
// the querynorm sub-package itself). The cache provider is exempt by
// virtue of its SearchByTitle method delegating to an inner Provider —
// the rule below skips a SearchByTitle whose body's only call shape is
// `p.inner.SearchByTitle(...)`.
//
// Import-local names for "querynorm" are resolved via
// testutil.ImportLocalNames per rule #19 in .llm/context.md.
func TestTitleSearchUsesQuerynormContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	roots := []string{filepath.Join(repoRoot, "internal", "metadata")}

	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{
		ExtraSkipDirs: []string{"querynorm"},
	})
	if len(files) == 0 {
		t.Fatal("no Go files found for title-search-uses-querynorm contract scan")
	}

	violations := make([]string, 0)
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		violations = append(violations, titleSearchQuerynormViolations(path, fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"title-search-uses-querynorm contract violations:\n%s\n\nFix: every Provider.SearchByTitle implementation must call querynorm.Variants on the input before issuing requests.",
			strings.Join(violations, "\n"),
		)
	}
}

// titleSearchQuerynormViolations returns one violation entry per
// SearchByTitle method declaration in path that does not reference the
// identifier "Variants" reachable through the file's import of
// "github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm".
//
// A method body that consists solely of a call to another Provider's
// SearchByTitle (the wrapper/cache pattern) is exempt: the cascade
// happens once on the inner provider, not at every wrap layer.
//
// Per .llm/context.md rule #19, both the querynorm and net/http
// import-local names are resolved via testutil.ImportLocalNames so
// aliased imports (`qn "…/querynorm"`, `nethttp "net/http"`) and
// dot-imports (`. "…/querynorm"`, `. "net/http"`) are honoured by the
// contract.
//
// Limitation: HTTP-surface detection treats any `*.Do(...)` call as
// HTTP work (covers `client.Do(req)` regardless of how `client` is
// declared) and any `*.NewRequest`/`*.NewRequestWithContext` selector
// as request construction. The verb-set check (`Get`, `Post`, `Head`,
// `PostForm`) is keyed on the file's resolved net/http local name(s),
// so aliased imports (`nethttp "net/http"`) cannot bypass the rule.
//
// Dot-imported `net/http` is also handled: when `. "net/http"` is
// present the detection additionally matches bare `*ast.Ident` calls
// to the canonical request-construction surface — `Get`, `Post`,
// `Head`, `PostForm`, `NewRequest`, `NewRequestWithContext` — as
// Ident-form (since the dot-import drops the package qualifier). The
// `.Do(...)` selector check already covers `client.Do(req)` whether
// the client value comes from `http.DefaultClient` or a dot-imported
// `(&Client{}).Do(req)` because the call shape is still a SelectorExpr.
//
// Residual gap: a local variable of type `*http.Client` whose receiver
// name is something the heuristic doesn't inspect by name and which
// dispatches via a non-`Do` method (none exist on `*http.Client` today)
// could in principle slip through. The currently-known shape — `client
// := &http.Client{}; client.Do(req)` — is caught by the receiver-name
// `.Do` rule. A bare `Do(name)` free function unrelated to net/http
// would false-positive here, but no such helper exists in the
// metadata package.
func titleSearchQuerynormViolations(path string, fset *token.FileSet, file *ast.File) []string {
	const querynormImport = "github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"

	names, dotImported, imported := testutil.ImportLocalNames(file, querynormImport)
	httpNames, dotImportedHTTP, _ := testutil.ImportLocalNames(file, "net/http")

	out := make([]string, 0)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if fn.Name.Name != "SearchByTitle" {
			continue
		}
		// Only methods (with receivers) are subject — package-level
		// SearchByTitle helpers used by the providers themselves are
		// fine.
		if fn.Recv == nil {
			continue
		}
		if isProviderDelegationMethod(fn, httpNames, dotImportedHTTP) {
			continue
		}

		referencesVariants := false
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			if !imported {
				return false
			}
			ident, ok := node.(*ast.Ident)
			if !ok {
				return true
			}
			if ident.Name != "Variants" {
				return true
			}
			// Must be reached either via a known local name (sel.X is
			// the import-local ident) or via dot-import (bare ident).
			parent := findEnclosingSelector(file, ident)
			if parent != nil {
				if pkgIdent, ok := parent.X.(*ast.Ident); ok {
					if _, bound := names[pkgIdent.Name]; bound {
						referencesVariants = true
						return false
					}
				}
				return true
			}
			if dotImported {
				referencesVariants = true
				return false
			}
			return true
		})

		if !referencesVariants {
			pos := fset.Position(fn.Pos())
			recvType := receiverTypeName(fn.Recv)
			out = append(out, fmt.Sprintf("%s:%d: method %s.SearchByTitle does not reference querynorm.Variants",
				filepath.ToSlash(path), pos.Line, recvType))
		}
	}
	return out
}

// findEnclosingSelector returns the *ast.SelectorExpr whose .Sel is
// ident, or nil if ident is not a selector's right-hand side. Walks the
// file once and stops at the match.
func findEnclosingSelector(file *ast.File, ident *ast.Ident) *ast.SelectorExpr {
	var found *ast.SelectorExpr
	ast.Inspect(file, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel == ident {
			found = sel
			return false
		}
		return true
	})
	return found
}

// isProviderDelegationMethod reports whether fn's body is the
// "delegate to an embedded inner Provider" wrapper shape — recognised
// as the conjunction of two conditions:
//
//  1. The body calls `<receiver>.<field>.SearchByTitle(...)` SOMEWHERE
//     (the inner-provider delegation). The call may sit in a
//     ReturnStmt or in an AssignStmt whose result is later returned;
//     either way the outer SearchByTitle effectively forwards to it.
//  2. The body does NOT itself reference `net/http`'s request surface
//     (`http.NewRequest*`, `http.Get`/`Post`/`Head`/`PostForm`, or
//     any `*.Do(...)` call). HTTP construction inside the wrapper is
//     forbidden — this is the P0-5 bypass that the previous blacklist
//     missed.
//
// (1) ensures the call really delegates somewhere; (2) ensures the
// wrapper doesn't issue its own request and then call inner so the
// AST scan finds the SearchByTitle reference. Together they replace
// the previous blacklist with a structural test that cannot be bypassed
// by constructing requests via `client.Do(...)` or struct literals.
//
// Hand-rolled query normalization is detected separately by the rest
// of the contract test: a wrapper that doesn't reference
// `querynorm.Variants` will fail UNLESS isProviderDelegationMethod
// returns true. So a malicious wrapper that does its own normalization
// would either need to (a) reference querynorm.Variants (defeats the
// purpose) or (b) issue HTTP work (detected by bodyIssuesHTTPRequest).
//
// httpNames is the set of import-local identifiers in the file that
// resolve to "net/http" (per testutil.ImportLocalNames). The verb-
// gated checks (`http.Get`/`Post`/`Head`/`PostForm`) consult this set
// instead of literal `"http"` so an aliased import (`nethttp
// "net/http"`) cannot bypass the rule. dotImportedHTTP is true when
// the file contains `. "net/http"`; in that case bare Ident-form
// calls to net/http's request-construction surface (`Get`, `Post`,
// `Head`, `PostForm`, `NewRequest`, `NewRequestWithContext`) are also
// matched as HTTP work.
func isProviderDelegationMethod(fn *ast.FuncDecl, httpNames map[string]struct{}, dotImportedHTTP bool) bool {
	if fn.Body == nil || len(fn.Body.List) == 0 {
		return false
	}
	if bodyIssuesHTTPRequest(fn.Body, httpNames, dotImportedHTTP) {
		return false
	}
	return bodyDelegatesViaInnerSearchByTitle(fn.Body, fn.Recv)
}

// bodyDelegatesViaInnerSearchByTitle reports whether the body's
// final return either (a) returns directly the result of an
// `inner.SearchByTitle(...)` call, or (b) returns variables that
// were assigned from `inner.SearchByTitle(...)` AND not subsequently
// reassigned or mutated in scope.
//
// The "not subsequently reassigned" check is structural: between the
// inner-call AssignStmt and the final return, no statement may
// reassign or call append on the LHS variables of the assignment.
// Cache-write side-effects (e.g. `p.cache.SetCandidates(key, cands, raw)`)
// are tolerated because they only READ the variables; a mutation
// (e.g. `cands = append(cands, ...)`) is not.
//
// Returns true only when the delegation flow makes the wrapper a
// transparent forwarder of the inner result.
func bodyDelegatesViaInnerSearchByTitle(body *ast.BlockStmt, recv *ast.FieldList) bool {
	recvName := receiverIdentName(recv)
	stmts := body.List
	if len(stmts) == 0 {
		return false
	}

	// Case (a): final return directly contains the inner call.
	if ret, ok := stmts[len(stmts)-1].(*ast.ReturnStmt); ok {
		for _, e := range ret.Results {
			if isInnerSearchByTitleCall(e, recvName) {
				return true
			}
		}
	}

	// Case (b): walk forward looking for an AssignStmt whose RHS is
	// the inner call; once found, every subsequent statement up to
	// and including the final return must not REASSIGN or mutate
	// the LHS names of that assignment.
	for i, stmt := range stmts {
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok {
			continue
		}
		if len(assign.Rhs) != 1 {
			continue
		}
		if !isInnerSearchByTitleCall(assign.Rhs[0], recvName) {
			continue
		}
		// Names assigned from the inner call.
		assignedNames := map[string]struct{}{}
		for _, lhs := range assign.Lhs {
			if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
				assignedNames[id.Name] = struct{}{}
			}
		}
		// Walk every subsequent statement and reject if any of them
		// reassigns or mutates an assignedName.
		clean := true
		for _, after := range stmts[i+1:] {
			if statementReassignsOrMutates(after, assignedNames) {
				clean = false
				break
			}
		}
		if clean {
			return true
		}
	}
	return false
}

// isInnerSearchByTitleCall reports whether expr is a CallExpr of the
// form `<X>.<Y>.SearchByTitle(...)` (or `<X>.SearchByTitle(...)`)
// where X is an Ident that is NOT the method's own receiver — i.e.
// the canonical "delegate to a different provider" shape. Self-calls
// are excluded so an infinite-recursion shape never accidentally
// counts as delegation.
func isInnerSearchByTitleCall(expr ast.Expr, recvName string) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "SearchByTitle" {
		return false
	}
	switch x := sel.X.(type) {
	case *ast.SelectorExpr:
		rootIdent, ok := x.X.(*ast.Ident)
		if !ok {
			return false
		}
		// `<receiver>.<field>.SearchByTitle(...)` — accept only
		// when root IS the receiver (so the call goes through the
		// receiver's embedded inner provider, not a random global).
		if recvName != "" && rootIdent.Name != recvName {
			return false
		}
		return true
	case *ast.Ident:
		// `<bound>.SearchByTitle(...)` — accept unless it's the
		// receiver itself (self-recursion is not delegation).
		if recvName != "" && x.Name == recvName {
			return false
		}
		return true
	}
	return false
}

// statementReassignsOrMutates reports whether stmt assigns to or
// invokes a mutating function on any of the names in tracked. The
// recognised mutations are AssignStmt LHS (any token) and
// `append(name, ...)` / `name = append(name, ...)` patterns. Plain
// reads via SelectorExpr (e.g. cache.Set(name)) are NOT mutations.
func statementReassignsOrMutates(stmt ast.Stmt, tracked map[string]struct{}) bool {
	mutated := false
	ast.Inspect(stmt, func(n ast.Node) bool {
		if mutated {
			return false
		}
		switch s := n.(type) {
		case *ast.AssignStmt:
			// LHS reassignment of a tracked name.
			for _, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					if _, t := tracked[id.Name]; t {
						mutated = true
						return false
					}
				}
			}
		case *ast.IncDecStmt:
			if id, ok := s.X.(*ast.Ident); ok {
				if _, t := tracked[id.Name]; t {
					mutated = true
					return false
				}
			}
		case *ast.CallExpr:
			// `append(tracked, ...)` — even when not assigned back.
			if ident, ok := s.Fun.(*ast.Ident); ok && ident.Name == "append" {
				for _, arg := range s.Args {
					if id, ok := arg.(*ast.Ident); ok {
						if _, t := tracked[id.Name]; t {
							mutated = true
							return false
						}
					}
				}
			}
		}
		return true
	})
	return mutated
}

// receiverIdentName returns the receiver variable name (e.g. `p` in
// `func (p *Foo) Bar(...)`) or "" if anonymous.
func receiverIdentName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	names := recv.List[0].Names
	if len(names) == 0 {
		return ""
	}
	return names[0].Name
}

// bodyIssuesHTTPRequest reports whether body anywhere references
// net/http's request surface:
//
//   - any `<x>.NewRequest(...)` / `.NewRequestWithContext(...)` call
//     (the request-builder construction)
//   - `http.Get`, `http.Post`, `http.PostForm`, `http.Head` (the
//     net/http package-level convenience verbs — keyed on the file's
//     resolved net/http local name(s) so an aliased import
//     `nethttp "net/http"` is detected, and to avoid colliding with
//     unrelated `cache.Get`/`db.Post` selectors)
//   - any `<x>.Do(...)` call (the canonical `client.Do(req)` shape)
//   - when `dotImportedHTTP` is true, ALSO bare `*ast.Ident` calls to
//     the canonical net/http request surface — `Get`, `Post`, `Head`,
//     `PostForm`, `NewRequest`, `NewRequestWithContext` — since the
//     dot-import drops the package qualifier and the call shape is no
//     longer a SelectorExpr.
//
// httpNames is the set of import-local identifiers that resolve to
// "net/http" in the surrounding file (typically {"http"}, but may be
// {"nethttp"}, {"http", "nethttp"}, or empty when the file does not
// import net/http at all). The verb-gated check (`Get`/`Post`/`Head`/
// `PostForm`) consults this set instead of the literal string
// `"http"` so aliased imports cannot bypass the rule (.llm/context.md
// rule #19).
//
// The `.Do(...)` and `.NewRequest*` detections are name-based; a
// hypothetical local helper named `Do` or `NewRequest` unrelated to
// net/http would false-positive here, but no such helper exists in the
// metadata package and we accept the risk for the security benefit.
func bodyIssuesHTTPRequest(body *ast.BlockStmt, httpNames map[string]struct{}, dotImportedHTTP bool) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		// Dot-imported net/http: bare Ident calls to the canonical
		// request surface. Checked first so the SelectorExpr branch
		// below doesn't have to special-case Ident-form callees.
		if dotImportedHTTP {
			if ident, ok := call.Fun.(*ast.Ident); ok {
				switch ident.Name {
				case "Get", "Post", "Head", "PostForm",
					"NewRequest", "NewRequestWithContext":
					found = true
					return false
				}
			}
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		// `.NewRequest` / `.NewRequestWithContext` — net/http's
		// constructors. Always considered HTTP.
		if sel.Sel.Name == "NewRequest" || sel.Sel.Name == "NewRequestWithContext" {
			found = true
			return false
		}
		// `.Do(...)` — typical client.Do(req) dispatch.
		if sel.Sel.Name == "Do" {
			found = true
			return false
		}
		// `http.Get` / `http.Post` / `http.Head` / `http.PostForm`
		// — only when the LHS of the selector is one of the file's
		// resolved net/http local names. This catches aliased imports
		// (e.g. `nethttp "net/http"` → `nethttp.Get(...)`) without
		// colliding with `cache.Get`, `db.Post`, etc.
		if x, ok := sel.X.(*ast.Ident); ok {
			if _, isHTTP := httpNames[x.Name]; isHTTP {
				switch sel.Sel.Name {
				case "Get", "Post", "Head", "PostForm":
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

// (removed: isAllowedPrecedingStmt, exprCallsSearchByTitle, and
// isCacheLookupIfStmt. The simpler conjunction in
// isProviderDelegationMethod (delegation-call present AND no HTTP
// surface) replaces the per-statement allowlist with a single
// body-level structural check; per-statement scrutiny added no
// security against the bypass attacks the whitelist is designed to
// catch.)

// (no longer needed: cache-lookup IfStmt and pure-delegation
// helpers; the body-level scan in bodyDelegatesViaInnerSearchByTitle
// + bodyIssuesHTTPRequest replaces them with a single structural
// check on the body as a whole.)

// receiverTypeName returns the named (possibly pointer) receiver type as
// a string for error messages.
func receiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return "(no-receiver)"
	}
	switch t := recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return "*" + id.Name
		}
	case *ast.Ident:
		return t.Name
	}
	return "(unknown-receiver)"
}

func TestTitleSearchUsesQuerynormContract_DetectsViolations(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "missing_querynorm_import_violates",
			src: `package metadata
import "context"
type FakeProvider struct{}
func (p *FakeProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
    return nil, "", nil
}
`,
			want: 1,
		},
		{
			name: "querynorm_referenced_passes",
			src: `package metadata
import (
    "context"
    "github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"
)
type FakeProvider struct{}
func (p *FakeProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
    _ = querynorm.Variants(title, author)
    return nil, "", nil
}
`,
			want: 0,
		},
		{
			name: "aliased_import_passes",
			src: `package metadata
import (
    "context"
    qn "github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"
)
type FakeProvider struct{}
func (p *FakeProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
    _ = qn.Variants(title, author)
    return nil, "", nil
}
`,
			want: 0,
		},
		{
			name: "dot_import_passes",
			src: `package metadata
import (
    "context"
    . "github.com/Ambiguous-Interactive/lit-ledger/internal/metadata/querynorm"
)
type FakeProvider struct{}
func (p *FakeProvider) SearchByTitle(ctx context.Context, title, author string) ([]Candidate, string, error) {
    _ = Variants(title, author)
    return nil, "", nil
}
`,
			want: 0,
		},
		{
			name: "delegation_to_inner_provider_passes",
			src: `package metadata
import "context"
type Wrapper struct{ inner *FakeProvider }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper is exempted (delegation), FakeProvider lacks
			// querynorm — so 1 violation.
			want: 1,
		},
		{
			name: "package_level_helper_function_not_subject",
			src: `package metadata
import "context"
func SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
`,
			want: 0,
		},
		// P0-5: tighter delegation whitelist. Each of the cases
		// below verifies that "shape" — not absence-of-known-bad —
		// drives exemption.
		{
			name: "delegation_with_http_get_must_NOT_exempt",
			src: `package metadata
import (
    "context"
    "net/http"
)
type Wrapper struct{ inner *FakeProvider; client *http.Client }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    _, _ = http.Get("https://example.com")
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper does network work before delegating — must
			// NOT exempt; FakeProvider also lacks querynorm. Two
			// violations.
			want: 2,
		},
		{
			name: "delegation_with_client_do_must_NOT_exempt",
			src: `package metadata
import (
    "context"
    "net/http"
)
type Wrapper struct{ inner *FakeProvider; client *http.Client }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    req := &http.Request{}
    _, _ = w.client.Do(req)
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper does work via client.Do (the bypass that
			// the old NewRequest/NewRequestWithContext blacklist
			// missed). Must NOT exempt; FakeProvider lacks
			// querynorm. Two violations.
			want: 2,
		},
		{
			name: "pure_delegation_passes",
			src: `package metadata
import "context"
type Wrapper struct{ inner *FakeProvider }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper exempted. FakeProvider missing querynorm.
			want: 1,
		},
		{
			name: "delegation_with_cache_check_passes",
			src: `package metadata
import "context"
type cache interface{ Get(string) ([]Candidate, string, bool) }
type Wrapper struct{ inner *FakeProvider; cache cache }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    if c, raw, ok := w.cache.Get(t); ok {
        return c, raw, nil
    }
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper exempted (cache + delegation). FakeProvider
			// missing querynorm.
			want: 1,
		},
		{
			name: "delegation_that_mutates_result_must_NOT_exempt",
			src: `package metadata
import "context"
type Wrapper struct{ inner *FakeProvider }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    res, raw, err := w.inner.SearchByTitle(ctx, t, a)
    if err != nil { return nil, raw, err }
    res = append(res, Candidate{})
    return res, raw, nil
}
`,
			// Wrapper has post-processing — not pure delegation.
			// Must NOT exempt; FakeProvider lacks querynorm. Two
			// violations.
			want: 2,
		},
		// P0-A (round 3): aliased net/http imports must NOT bypass
		// the contract. `nethttp.Get(...)` is structurally identical
		// to `http.Get(...)` once import-local names are resolved
		// via testutil.ImportLocalNames. The previous implementation
		// keyed on the literal string `"http"`, so the alias slipped
		// past — and a "wrapper that does an aliased fetch then
		// delegates" was wrongly exempted.
		{
			name: "delegation_with_aliased_nethttp_get_is_NOT_exempt",
			src: `package metadata
import (
    "context"
    nethttp "net/http"
)
type Wrapper struct{ inner *FakeProvider }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    _, _ = nethttp.Get("https://example.com")
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper does network work via the aliased import
			// before delegating — must NOT exempt; FakeProvider also
			// lacks querynorm. Two violations.
			want: 2,
		},
		{
			name: "delegation_with_aliased_nethttp_no_call_passes",
			src: `package metadata
import (
    "context"
    _ "net/http"
)
type Wrapper struct{ inner *FakeProvider }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper imports net/http only for side effects (no
			// usage in the delegation body). Wrapper is exempt;
			// FakeProvider lacks querynorm. One violation.
			want: 1,
		},
		// P0-A (round 4): dot-imported `net/http` must NOT bypass the
		// contract. With `. "net/http"` in scope a wrapper can call
		// bare `Get(...)` / `NewRequest(...)` (no `http.` qualifier),
		// which the round-3 SelectorExpr-only HTTP detection missed.
		// The verb-set is the canonical net/http construction surface
		// — Get/Post/Head/PostForm/NewRequest/NewRequestWithContext —
		// matched as Ident-form when the file dot-imports net/http.
		{
			name: "delegation_with_dot_imported_nethttp_get_is_NOT_exempt",
			src: `package metadata
import (
    "context"
    . "net/http"
)
type Wrapper struct{ inner *FakeProvider }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    _, _ = Get("https://example.com")
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper does network work via the dot-imported bare
			// Get(...) before delegating — must NOT exempt; FakeProvider
			// also lacks querynorm. Two violations.
			want: 2,
		},
		{
			name: "delegation_with_dot_imported_nethttp_newrequest_is_NOT_exempt",
			src: `package metadata
import (
    "context"
    . "net/http"
)
type Wrapper struct{ inner *FakeProvider }
type FakeProvider struct{}
func (f *FakeProvider) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) { return nil, "", nil }
func (w *Wrapper) SearchByTitle(ctx context.Context, t, a string) ([]Candidate, string, error) {
    _, _ = NewRequest("GET", "https://example.com", nil)
    return w.inner.SearchByTitle(ctx, t, a)
}
`,
			// Wrapper constructs an HTTP request via dot-imported bare
			// NewRequest(...) before delegating — must NOT exempt;
			// FakeProvider also lacks querynorm. Two violations.
			want: 2,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "src.go", tc.src, 0)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v", err)
			}
			got := titleSearchQuerynormViolations("src.go", fset, file)
			if len(got) != tc.want {
				t.Fatalf("titleSearchQuerynormViolations: got %d (%v), want %d", len(got), got, tc.want)
			}
		})
	}
}

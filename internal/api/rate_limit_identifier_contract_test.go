package api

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

// limiterMethodName is the selector on resetRateLimiter that mutates
// per-bucket cooldown state. The contract scans every Go file in the
// repo for calls of this shape and re-validates the first argument.
const limiterMethodName = "allow"

// knownLimiterAccessorNames are the function/method selector names that
// today produce a *resetRateLimiter (or reference it). The repo-wide
// contract narrows down `.allow(...)` matches to those that look like
// limiter accesses to avoid false positives on unrelated `someMap.allow`
// or `someAcl.allow` callers in other packages. If a future limiter
// helper lands under a new name, add it here.
//
// Heuristic boundary: a `.allow(...)` call is treated as a limiter
// invocation when one of the following holds at the call site or in the
// enclosing function body:
//
//   - the call's receiver is a chained selector ending in one of these
//     names (e.g. `h.recoveryLimiter().allow(x)` matches because the
//     parent CallExpr selector is `recoveryLimiter`);
//   - the enclosing function body assigns a `limiter` ident from one of
//     these accessor calls (e.g. `limiter := h.rateLimit(); … limiter.allow(x)`).
//
// `resetRateLimiter` is included for symmetry with the underlying type
// name; the others are the accessor methods at every current call site.
// This list is intentionally narrow — exact-type inference without
// go/types is infeasible across the whole repo, so the heuristic accepts
// a few unrelated false positives in exchange for repo-wide coverage.
var knownLimiterAccessorNames = map[string]struct{}{
	"bootstrapLimiter":      {},
	"oidcCallbackRateLimit": {},
	"oidcLimiter":           {},
	"rateLimit":             {},
	"rateLimiter":           {},
	"recoveryLimiter":       {},
	"recoveryRateLimiter":   {},
	"redeemLimiter":         {},
	"resetRateLimiter":      {},
}

// TestRateLimitIdentifierContract is a source-level contract that
// prevents the recovery-limiter bucket-key class of bug from regressing.
//
// The original bug: rejectRecoveryRateLimited used
// requestRemoteIdentifier(c.Request()) — the raw client IP string — as
// the limiter's bucket key. Loopback admits both "127.0.0.1" and "::1"
// (and any 127/8 alias), so an attacker with local access could
// alternate between them to obtain N independent rate-limit buckets per
// cooldown window. The fix routes every bucket key through
// requestRateLimitIdentifier, which collapses loopback families into
// the literal "loopback" via rateLimitBucketKey.
//
// To make sure a future edit cannot quietly reintroduce the pattern,
// this test scans every non-test .go file under the repository root and
// flags any call expression whose selector name is "allow" (matching
// resetRateLimiter.allow) when the first argument is either
//
//   - a direct call to requestRemoteIdentifier(...) — the buggy shape
//     that produced the original CVE, or
//   - a SelectorExpr ending in `.RemoteAddr` — the equally-buggy raw
//     net/http shape.
//
// Both are sourced via canonical bucket-key path requestRateLimitIdentifier
// today; either pattern at the .allow call site is a contract violation.
//
// The walk is repo-wide so a future hand-rolled limiter under
// `internal/services/` (or anywhere else) is also covered. To keep the
// signal-to-noise high across the whole tree, the contract narrows
// `.allow(...)` matches to call sites that look like a limiter
// invocation (see knownLimiterAccessorNames).
//
// Implementation notes:
//
//   - testutil.WalkGoSourceFiles is mandatory (rule 23) so the canonical
//     skip list (vendor, node_modules, web, testdata, …) and dotfile
//     directory pruning apply automatically.
//   - All detected symbols are package-local (`requestRemoteIdentifier`
//     and `allow` are unexported method/function names on the
//     resetRateLimiter type), so rule 19 (testutil.ImportLocalNames)
//     does not apply — the contract matches by ident name only and
//     ignores cross-package alias resolution.
//   - go/parser + AST is mandatory (rule 17) — no lexical brace scans.
func TestRateLimitIdentifierContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	// thisFile = <repo>/internal/api/rate_limit_identifier_contract_test.go
	// Walk from the repo root so contributors adding a limiter under
	// internal/services/ (or anywhere else) are also covered. The
	// canonical skip list prunes vendor/, web/, testdata/, .* dirs.
	repoRoot := filepath.Dir(filepath.Dir(filepath.Dir(thisFile)))
	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatal("no non-test Go files found under repo root for rate-limit identifier contract")
	}

	violations := make([]string, 0)
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		violations = append(violations, rateLimitAllowArgumentViolations(path, fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"rate-limit identifier contract violations (rate-limit bucketing MUST go through requestRateLimitIdentifier, never requestRemoteIdentifier or raw .RemoteAddr):\n%s",
			strings.Join(violations, "\n"),
		)
	}
}

// rateLimitAllowArgumentViolations returns every limiter-shaped "allow"
// call whose first argument is the raw-IP anti-pattern. See the parent
// test docstring for the rule.
func rateLimitAllowArgumentViolations(path string, fset *token.FileSet, fileAST *ast.File) []string {
	violations := make([]string, 0)

	// Visit each function body so per-function local assignments can be
	// inspected when an .allow(identifier) call references a previously
	// bound name. The original bug shape was:
	//
	//	identifier := requestRemoteIdentifier(c.Request())
	//	if h.recoveryLimiter().allow(identifier) { ... }
	//
	// The argument at the call site is a bare Ident; the unsafe value
	// is on the assignment's RHS. We collect every assignment/binding
	// in the enclosing function and resolve the call-site Ident against
	// it before deciding the call is safe.
	ast.Inspect(fileAST, func(node ast.Node) bool {
		funcDecl, isFunc := node.(*ast.FuncDecl)
		if !isFunc || funcDecl.Body == nil {
			return true
		}
		bindings := collectLocalBindings(funcDecl.Body)
		ast.Inspect(funcDecl.Body, func(inner ast.Node) bool {
			call, ok := inner.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != limiterMethodName {
				return true
			}
			if len(call.Args) == 0 {
				return true
			}
			if !callLooksLikeLimiterInvocation(sel, bindings) {
				return true
			}
			reason, bad := allowArgumentIsRawIP(call.Args[0], bindings)
			if !bad {
				return true
			}
			pos := fset.Position(call.Pos())
			violations = append(
				violations,
				fmt.Sprintf("%s:%d: %s — wrap the bucket key in requestRateLimitIdentifier(...) instead", filepath.ToSlash(path), pos.Line, reason),
			)
			return true
		})
		// Don't double-descend; the inner Inspect already covered the body.
		return false
	})

	return violations
}

// callLooksLikeLimiterInvocation reports whether the SelectorExpr in a
// `<receiver>.allow(...)` call has a receiver shape that looks like a
// limiter access. This narrows the repo-wide scan so unrelated
// `someMap.allow` / `someAcl.allow` shapes in other packages are not
// flagged. See knownLimiterAccessorNames for the heuristic boundary.
//
// Matched receiver shapes:
//
//   - chained selector ending in a known limiter accessor name
//     (`h.recoveryLimiter().allow`, `h.rateLimit().allow`);
//   - a bare ident bound earlier in the same function to a known
//     limiter accessor call (`limiter := h.rateLimit(); limiter.allow`).
//
// The matcher is intentionally permissive on the limiter side because a
// reviewer would rather see a couple of false positives than miss a real
// regression. False positives can be silenced by renaming the unrelated
// method on the receiver type.
func callLooksLikeLimiterInvocation(sel *ast.SelectorExpr, bindings map[string][]ast.Expr) bool {
	if sel == nil || sel.X == nil {
		return false
	}
	return exprLooksLikeLimiterAccessor(sel.X, bindings, map[string]struct{}{})
}

// exprLooksLikeLimiterAccessor recursively inspects the receiver of a
// `<x>.allow(...)` call. It returns true when the receiver is (or
// resolves through local bindings to) a call/selector that names one of
// knownLimiterAccessorNames.
func exprLooksLikeLimiterAccessor(expr ast.Expr, bindings map[string][]ast.Expr, visited map[string]struct{}) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel != nil {
			if _, hit := knownLimiterAccessorNames[sel.Sel.Name]; hit {
				return true
			}
		}
		if ident, ok := e.Fun.(*ast.Ident); ok {
			if _, hit := knownLimiterAccessorNames[ident.Name]; hit {
				return true
			}
		}
	case *ast.SelectorExpr:
		if e.Sel != nil {
			if _, hit := knownLimiterAccessorNames[e.Sel.Name]; hit {
				return true
			}
		}
		// Descend into chains like x.y.allow — already covered by the
		// CallExpr branch above for typical accessor patterns, but a
		// future field-style access (`h.rateLimiter.allow(...)`) is also
		// caught here.
		if e.X != nil {
			return exprLooksLikeLimiterAccessor(e.X, bindings, visited)
		}
	case *ast.ParenExpr:
		return exprLooksLikeLimiterAccessor(e.X, bindings, visited)
	case *ast.Ident:
		if _, seen := visited[e.Name]; seen {
			return false
		}
		visited[e.Name] = struct{}{}
		for _, bound := range bindings[e.Name] {
			if exprLooksLikeLimiterAccessor(bound, bindings, visited) {
				return true
			}
		}
	}
	return false
}

// collectLocalBindings walks a function body and returns a map from
// local identifier name to every RHS expression ever assigned to that
// name. Recording ALL RHSes (rather than the last one) is required so
// branched assignments like
//
//	var id string
//	if useLegacy {
//	    id = requestRemoteIdentifier(r)  // BUG
//	} else {
//	    id = requestRateLimitIdentifier(r, false, nil)
//	}
//	limiter.allow(id)
//
// still trip the contract — overwriting with a safe value in one branch
// does NOT make the call safe. Strictly-stricter; legitimate code only
// ever assigns the canonical helper.
//
// Collected shapes:
//
//   - `*ast.AssignStmt`: `x := f()`, `x, y := f(), g()`, `x = f()`.
//     Multi-value tuple assignments (`x, err := f()` with one RHS) are
//     skipped because there is no single RHS expression to attribute.
//   - `*ast.ValueSpec`: `var x = expr` and `var x, y = e1, e2` (inside
//     a function body, or at file scope when scanned via the outer
//     ast.Inspect). Untyped var declarations without an initializer
//     contribute no RHS.
//
// Shadowing is not modeled — every assignment to the name contributes
// an entry, which is conservative and produces more violations rather
// than fewer.
func collectLocalBindings(body *ast.BlockStmt) map[string][]ast.Expr {
	out := map[string][]ast.Expr{}
	if body == nil {
		return out
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.AssignStmt:
			if len(v.Lhs) != len(v.Rhs) {
				return true
			}
			for i, lhs := range v.Lhs {
				ident, ok := lhs.(*ast.Ident)
				if !ok || ident.Name == "_" {
					continue
				}
				out[ident.Name] = append(out[ident.Name], v.Rhs[i])
			}
		case *ast.ValueSpec:
			// `var x = expr` / `var x, y = e1, e2`. Without a paired
			// RHS expression we can't attribute a shape, so skip both
			// uninitialized vars and tuple-return inits.
			if len(v.Values) == 0 || len(v.Names) != len(v.Values) {
				return true
			}
			for i, name := range v.Names {
				if name == nil || name.Name == "_" {
					continue
				}
				out[name.Name] = append(out[name.Name], v.Values[i])
			}
		}
		return true
	})
	return out
}

// allowArgumentIsRawIP reports whether the given expression is the
// raw-IP anti-pattern that the contract forbids at an `.allow(...)`
// call site.
//
// Matched shapes:
//   - requestRemoteIdentifier(...)        — the original CVE pattern.
//   - <anything>.RemoteAddr               — raw net/http selector.
//   - strings.TrimSpace(<one of the above>) — trivial wrapper.
//
// The matcher is intentionally narrow: a violation only fires when the
// argument's outermost form is clearly the raw-IP shape. An identifier
// pre-computed earlier in the function (`identifier := …; limiter.allow(identifier)`)
// is resolved through bindings (a map of local name → every RHS ever
// assigned), so a buggy `identifier := requestRemoteIdentifier(...)`
// shape — including one buried in just one branch of an if/else — still
// fires a violation at the `.allow(identifier)` call site.
func allowArgumentIsRawIP(arg ast.Expr, bindings map[string][]ast.Expr) (string, bool) {
	return exprIsRawIPShape(arg, bindings, map[string]struct{}{})
}

// TestRateLimitIdentifierContractDetectsKnownAntiPatterns exercises
// rateLimitAllowArgumentViolations against synthetic fixtures that
// model the regressions the repo-wide contract must catch. Each
// sub-test parses a small Go source string in-memory and asserts the
// helper flags exactly one violation. The fixtures cover the bug
// shapes called out in the adversarial review:
//
//   - branched assignment (`if … { id = requestRemoteIdentifier(r) } else { id = requestRateLimitIdentifier(…) }`)
//   - `var x = requestRemoteIdentifier(r); … allow(x)` (ValueSpec init)
//   - multiple `:=` reassignments where ONE branch is the buggy shape
//
// Each fixture also confirms a paired "happy path" variant produces no
// violation, so the fixtures double as regression tests against
// false-positive drift in the collector.
func TestRateLimitIdentifierContractDetectsKnownAntiPatterns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		src         string
		wantTripped bool
	}{
		{
			name: "branched assignment buggy in one arm trips",
			src: `package fixture

import "net/http"

type limiter struct{}

func (l *limiter) allow(string) bool { return true }

func requestRemoteIdentifier(*http.Request) string { return "" }
func requestRateLimitIdentifier(*http.Request, bool, []any) string { return "" }
func recoveryLimiter() *limiter { return nil }

func handle(r *http.Request, useLegacy bool) {
	var id string
	if useLegacy {
		id = requestRemoteIdentifier(r)
	} else {
		id = requestRateLimitIdentifier(r, false, nil)
	}
	_ = recoveryLimiter().allow(id)
}
`,
			wantTripped: true,
		},
		{
			name: "branched assignment safe both arms does not trip",
			src: `package fixture

import "net/http"

type limiter struct{}

func (l *limiter) allow(string) bool { return true }

func requestRateLimitIdentifier(*http.Request, bool, []any) string { return "" }
func recoveryLimiter() *limiter { return nil }

func handle(r *http.Request, useLegacy bool) {
	var id string
	if useLegacy {
		id = requestRateLimitIdentifier(r, false, nil)
	} else {
		id = requestRateLimitIdentifier(r, true, nil)
	}
	_ = recoveryLimiter().allow(id)
}
`,
			wantTripped: false,
		},
		{
			name: "var initializer trips on requestRemoteIdentifier",
			src: `package fixture

import "net/http"

type limiter struct{}

func (l *limiter) allow(string) bool { return true }

func requestRemoteIdentifier(*http.Request) string { return "" }
func rateLimit() *limiter { return nil }

func handle(r *http.Request) {
	var x = requestRemoteIdentifier(r)
	_ = rateLimit().allow(x)
}
`,
			wantTripped: true,
		},
		{
			name: "multiple short var declarations buggy in one branch trips",
			src: `package fixture

import "net/http"

type limiter struct{}

func (l *limiter) allow(string) bool { return true }

func requestRemoteIdentifier(*http.Request) string { return "" }
func requestRateLimitIdentifier(*http.Request, bool, []any) string { return "" }
func rateLimiter() *limiter { return nil }

func handle(r *http.Request, useLegacy bool) {
	id := requestRateLimitIdentifier(r, false, nil)
	if useLegacy {
		id := requestRemoteIdentifier(r) //nolint:govet // intentional shadow for the fixture
		_ = id
	}
	_ = rateLimiter().allow(id)
}
`,
			wantTripped: true,
		},
		{
			name: "direct requestRemoteIdentifier at call site trips",
			src: `package fixture

import "net/http"

type limiter struct{}

func (l *limiter) allow(string) bool { return true }

func requestRemoteIdentifier(*http.Request) string { return "" }
func rateLimit() *limiter { return nil }

func handle(r *http.Request) {
	_ = rateLimit().allow(requestRemoteIdentifier(r))
}
`,
			wantTripped: true,
		},
		{
			name: "raw RemoteAddr at call site trips",
			src: `package fixture

import "net/http"

type limiter struct{}

func (l *limiter) allow(string) bool { return true }

func rateLimit() *limiter { return nil }

func handle(r *http.Request) {
	_ = rateLimit().allow(r.RemoteAddr)
}
`,
			wantTripped: true,
		},
		{
			name: "unrelated allow on a map does not trip",
			src: `package fixture

import "net/http"

type permitMap map[string]bool

func (p permitMap) allow(s string) bool { return p[s] }

func requestRemoteIdentifier(*http.Request) string { return "" }

func handle(r *http.Request, p permitMap) {
	_ = p.allow(requestRemoteIdentifier(r))
}
`,
			wantTripped: false,
		},
		{
			name: "canonical helper does not trip",
			src: `package fixture

import "net/http"

type limiter struct{}

func (l *limiter) allow(string) bool { return true }

func requestRateLimitIdentifier(*http.Request, bool, []any) string { return "" }
func rateLimit() *limiter { return nil }

func handle(r *http.Request) {
	identifier := requestRateLimitIdentifier(r, false, nil)
	_ = rateLimit().allow(identifier)
}
`,
			wantTripped: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			fileAST, err := parser.ParseFile(fset, "fixture.go", tc.src, 0)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v", err)
			}
			vs := rateLimitAllowArgumentViolations("fixture.go", fset, fileAST)
			gotTripped := len(vs) > 0
			if gotTripped != tc.wantTripped {
				t.Fatalf("violations tripped = %v (%v), want %v", gotTripped, vs, tc.wantTripped)
			}
		})
	}
}

// exprIsRawIPShape inspects expr (recursively, via bindings for bare
// identifiers) and returns a non-empty reason when the expression is
// the raw-IP anti-pattern. For bare identifiers, ANY recorded RHS that
// matches the anti-pattern produces a violation — branched assignments
// where one branch carries the bug are caught even if other branches
// use the canonical helper. visited guards against cyclic binding
// chains (`a := b; b := a`) which would otherwise stack-overflow.
func exprIsRawIPShape(expr ast.Expr, bindings map[string][]ast.Expr, visited map[string]struct{}) (string, bool) {
	switch e := expr.(type) {
	case *ast.CallExpr:
		// Direct call: requestRemoteIdentifier(<args>).
		if ident, ok := e.Fun.(*ast.Ident); ok && ident.Name == "requestRemoteIdentifier" {
			return "limiter.allow argument is requestRemoteIdentifier(...) — raw IP string is bucket-bypassable", true
		}
		// strings.TrimSpace(<inner>) — descend into the inner arg.
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel != nil {
			if sel.Sel.Name == "TrimSpace" && len(e.Args) == 1 {
				return exprIsRawIPShape(e.Args[0], bindings, visited)
			}
		}
	case *ast.SelectorExpr:
		if e.Sel != nil && e.Sel.Name == "RemoteAddr" {
			return "limiter.allow argument is <x>.RemoteAddr — raw net/http selector is bucket-bypassable", true
		}
	case *ast.ParenExpr:
		return exprIsRawIPShape(e.X, bindings, visited)
	case *ast.Ident:
		if _, seen := visited[e.Name]; seen {
			return "", false
		}
		bound, ok := bindings[e.Name]
		if !ok {
			return "", false
		}
		visited[e.Name] = struct{}{}
		for _, rhs := range bound {
			if reason, bad := exprIsRawIPShape(rhs, bindings, visited); bad {
				return reason, true
			}
		}
	}
	return "", false
}

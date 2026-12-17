package contracts

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestNoRawContentTypeMediaTypeComparison enforces Go Code Rule 58:
// HTTP Content-Type comparisons MUST route through
// internal/httpheader.MediaTypeEqual (which tolerates parameters, ASCII
// case, and surrounding whitespace) rather than raw string ==/!= against
// a media-type value. A raw `req.Header.Get("Content-Type") ==
// "application/json"` check spuriously rejects valid values like
// "application/json; charset=utf-8".
//
// Detection (AST-based per Rule 17; walks via testutil.WalkGoSourceFiles
// per Rule 23) flags any ==/!= *ast.BinaryExpr where one operand is a
// "Content-Type header value" and the other operand is NOT an empty-string
// literal (`ct == ""` / `ct != ""` are legitimate presence checks). A
// Content-Type header value operand is either a direct
// `<x>.Get("Content-Type")` call (header name matched case-insensitively)
// or an *ast.Ident assigned from such a call within the same function body
// (covering the hoisted-variable and if/switch-init shapes). This catches
// the direct, hoisted-variable, and named-constant comparison shapes that
// occur in practice.
//
// Documented limitation: per-function taint tracking ignores
// reassignment/shadowing, so an ident reassigned away from a Content-Type
// Get may still be flagged. Over-flagging there is safe; the goal is to
// never MISS the common shapes. After the httpheader refactor there are
// ZERO violations.
func TestNoRawContentTypeMediaTypeComparison(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	roots := []string{
		filepath.Join(repoRoot, "internal"),
		filepath.Join(repoRoot, "cmd"),
	}

	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{
		IncludeTests: false,
	})

	var violations []string
	fset := token.NewFileSet()
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		violations = append(violations, rawContentTypeComparisons(path, fset, file)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"raw Content-Type media-type comparison(s):\n  %s\n\n"+
				"Fix: use internal/httpheader.MediaTypeEqual(headerValue, \"<media/type>\") "+
				"instead of raw ==/!= against a media-type value; it tolerates parameters "+
				"(charset/boundary), ASCII case, and surrounding whitespace.",
			strings.Join(violations, "\n  "),
		)
	}
}

// rawContentTypeComparisons walks every function in file and flags
// Content-Type media-type equality comparisons. It first collects the set
// of idents tainted by a `.Get("Content-Type")` assignment per function,
// then inspects ==/!= BinaryExprs against that set plus direct Get calls.
func rawContentTypeComparisons(path string, fset *token.FileSet, file *ast.File) []string {
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			return true
		}
		tainted := contentTypeTaintedIdents(fn.Body)
		ast.Inspect(fn.Body, func(bn ast.Node) bool {
			bin, ok := bn.(*ast.BinaryExpr)
			if !ok {
				return true
			}
			if bin.Op != token.EQL && bin.Op != token.NEQ {
				return true
			}
			leftCT := isContentTypeValue(bin.X, tainted)
			rightCT := isContentTypeValue(bin.Y, tainted)
			if !leftCT && !rightCT {
				return true
			}
			// The "other" operand is the one that isn't the Content-Type
			// value (when both are, pick Y as other). Allow only an empty
			// string literal there — `ct == ""` is a legitimate
			// presence/absence check.
			other := bin.Y
			if !leftCT {
				other = bin.X
			}
			if isEmptyStringLiteral(other) {
				return true
			}
			pos := fset.Position(bin.Pos())
			out = append(out, fmt.Sprintf(
				"%s: Content-Type compared with %s against a non-empty value (route through internal/httpheader.MediaTypeEqual)",
				pos.String(), bin.Op.String(),
			))
			return true
		})
		return true
	})
	return out
}

// contentTypeTaintedIdents returns the set of ident names within body that
// were assigned (via := or =, including if/switch Init assignments) from a
// `.Get("Content-Type")` call.
func contentTypeTaintedIdents(body *ast.BlockStmt) map[string]bool {
	tainted := map[string]bool{}
	record := func(assign *ast.AssignStmt) {
		if assign == nil || len(assign.Rhs) != len(assign.Lhs) {
			// Multi-value/unbalanced assignments don't taint cleanly; skip.
			return
		}
		for i, rhs := range assign.Rhs {
			if !isContentTypeGetCall(rhs) {
				continue
			}
			if ident, ok := assign.Lhs[i].(*ast.Ident); ok && ident.Name != "_" {
				tainted[ident.Name] = true
			}
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.AssignStmt:
			record(s)
		case *ast.IfStmt:
			if a, ok := s.Init.(*ast.AssignStmt); ok {
				record(a)
			}
		case *ast.SwitchStmt:
			if a, ok := s.Init.(*ast.AssignStmt); ok {
				record(a)
			}
		}
		return true
	})
	return tainted
}

// isContentTypeValue reports whether expr is a Content-Type header value:
// a direct `.Get("Content-Type")` call or a tainted ident.
func isContentTypeValue(expr ast.Expr, tainted map[string]bool) bool {
	if isContentTypeGetCall(expr) {
		return true
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return tainted[ident.Name]
	}
	return false
}

// isContentTypeGetCall reports whether expr is a call of the form
// <x>.Get("Content-Type") (the header-name argument matched
// case-insensitively).
func isContentTypeGetCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Get" {
		return false
	}
	argLit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || argLit.Kind != token.STRING {
		return false
	}
	arg, err := strconv.Unquote(argLit.Value)
	if err != nil {
		return false
	}
	return strings.EqualFold(arg, "Content-Type")
}

// isEmptyStringLiteral reports whether expr is the string literal "".
func isEmptyStringLiteral(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return false
	}
	return value == ""
}

// TestRawContentTypeComparisonDetectorFlagsBypassShapes verifies the
// detector fires on all three true-positive shapes — direct,
// hoisted-variable (including if-init), and named-constant — and stays
// quiet on empty-string presence checks, non-Content-Type headers, and
// unrelated literal comparisons.
func TestRawContentTypeComparisonDetectorFlagsBypassShapes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		src       string
		wantCount int
	}{
		{
			name: "direct literal comparison",
			src: `package sample
import "net/http"
func f(h http.Header) bool { return h.Get("Content-Type") == "application/json" }`,
			wantCount: 1,
		},
		{
			name: "hoisted variable",
			src: `package sample
import "net/http"
func f(h http.Header) bool {
	got := h.Get("Content-Type")
	return got != "text/event-stream"
}`,
			wantCount: 1,
		},
		{
			name: "hoisted variable if-init",
			src: `package sample
import "net/http"
func f(h http.Header) bool {
	if got := h.Get("content-type"); got != "text/event-stream" {
		return true
	}
	return false
}`,
			wantCount: 1,
		},
		{
			name: "named constant",
			src: `package sample
import (
	"net/http"
	echo "example.com/echo"
)
func f(h http.Header) bool {
	_ = http.Header{}
	return h.Get("Content-Type") == echo.MIMEApplicationJSON
}`,
			wantCount: 1,
		},
		{
			name: "empty-string presence check is allowed",
			src: `package sample
import "net/http"
func f(h http.Header) bool { return h.Get("Content-Type") == "" }`,
			wantCount: 0,
		},
		{
			name: "hoisted empty-string presence check is allowed",
			src: `package sample
import "net/http"
func f(h http.Header) bool {
	ct := h.Get("Content-Type")
	return ct != ""
}`,
			wantCount: 0,
		},
		{
			name: "different header is ignored",
			src: `package sample
import "net/http"
func f(h http.Header) bool { return h.Get("Accept") == "x/y" }`,
			wantCount: 0,
		},
		{
			name: "unrelated literal comparison is ignored",
			src: `package sample
func f(a string) bool { return a == "b/c" }`,
			wantCount: 0,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "sample.go", tc.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v", err)
			}
			got := rawContentTypeComparisons("sample.go", fset, file)
			if len(got) != tc.wantCount {
				t.Fatalf("detector found %d violations, want %d:\n%s", len(got), tc.wantCount, strings.Join(got, "\n"))
			}
		})
	}
}

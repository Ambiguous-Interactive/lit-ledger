package testutil_test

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

// TestNoHandRolledListSeparatorSplit enforces rule 22: PATH-style env
// values must be parsed with filepath.SplitList, not
// strings.Split(x, string(filepath.ListSeparator)). SplitList handles
// Windows quoted-path escapes correctly; a hand split drops quoted
// segments or corrupts paths containing the separator character.
//
// Scope: all Go sources under internal/ and cmd/ (including tests —
// tests must not demonstrate the bad shape either).
//
// Detection is narrow: we flag only the shape
// strings.Split(..., string(filepath.ListSeparator)). We do NOT flag
// bare ":" / ";" string literals because those split calls are usually
// unrelated to path lists and flagging them generates noise.
func TestNoHandRolledListSeparatorSplit(t *testing.T) {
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

	thisFileAbs, err := filepath.Abs(thisFile)
	if err != nil {
		t.Fatalf("filepath.Abs(%q): %v", thisFile, err)
	}
	allow := map[string]struct{}{
		thisFileAbs: {},
	}

	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{
		IncludeTests: true,
	})

	var violations []string
	for _, path := range files {
		if _, ok := allow[path]; ok {
			continue
		}
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		violations = append(violations, listSeparatorSplitViolations(path, fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"rule 22 violations (hand-rolled filepath.ListSeparator split):\n%s\n\nFix: replace with filepath.SplitList(x) so Windows quoted-path escapes are handled.",
			strings.Join(violations, "\n"),
		)
	}
}

// listSeparatorSplitViolations reports every strings.Split call whose
// second argument is a conversion of filepath.ListSeparator.
func listSeparatorSplitViolations(path string, fset *token.FileSet, file *ast.File) []string {
	stringsNames, stringsDot, stringsImported := testutil.ImportLocalNames(file, "strings")
	filepathNames, filepathDot, filepathImported := testutil.ImportLocalNames(file, "path/filepath")
	if !stringsImported || !filepathImported {
		return nil
	}

	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		if !isStringsSplitCall(call, stringsNames, stringsDot) {
			return true
		}
		if !isFilepathListSeparatorConversion(call.Args[1], filepathNames, filepathDot) {
			return true
		}
		pos := fset.Position(call.Pos())
		out = append(out, pos.String()+": strings.Split on filepath.ListSeparator; use filepath.SplitList (rule 22)")
		return true
	})
	return out
}

func isStringsSplitCall(call *ast.CallExpr, names map[string]struct{}, dotImported bool) bool {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		if !ok || fn.Sel == nil {
			return false
		}
		if _, bound := names[pkg.Name]; !bound {
			return false
		}
		return fn.Sel.Name == "Split"
	case *ast.Ident:
		if !dotImported {
			return false
		}
		return fn.Name == "Split"
	}
	return false
}

// unparen strips any *ast.ParenExpr wrappers so the AST matcher is
// robust against redundant parentheses like (string(filepath.ListSeparator)).
func unparen(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

// isFilepathListSeparatorConversion returns true for the AST shape
// string(filepath.ListSeparator), in any alias form permitted by rule
// 19 (aliased or dot-imported filepath). Redundant parentheses around
// the outer conversion, the inner selector, or the package/identifier
// are stripped before matching.
func isFilepathListSeparatorConversion(expr ast.Expr, names map[string]struct{}, dotImported bool) bool {
	call, ok := unparen(expr).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	id, ok := unparen(call.Fun).(*ast.Ident)
	if !ok || id.Name != "string" {
		return false
	}
	switch inner := unparen(call.Args[0]).(type) {
	case *ast.SelectorExpr:
		pkg, ok := unparen(inner.X).(*ast.Ident)
		if !ok || inner.Sel == nil {
			return false
		}
		if _, bound := names[pkg.Name]; !bound {
			return false
		}
		return inner.Sel.Name == "ListSeparator"
	case *ast.Ident:
		if !dotImported {
			return false
		}
		return inner.Name == "ListSeparator"
	}
	return false
}

// TestNoDirectFilepathWalkInContractTests enforces rule 23: source-level
// contract tests (and any test-file walker) must use
// testutil.WalkGoSourceFiles so the canonical skip list is applied
// consistently. Direct filepath.Walk / filepath.WalkDir calls silently
// diverge (forgetting node_modules, testdata, dotfile dirs, etc.) and
// produce false positives or false negatives.
//
// Allowlist: the helper implementation itself, its unit test, and this
// contract file. Any new hit must migrate to WalkGoSourceFiles.
func TestNoDirectFilepathWalkInContractTests(t *testing.T) {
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

	thisFileAbs, err := filepath.Abs(thisFile)
	if err != nil {
		t.Fatalf("filepath.Abs(%q): %v", thisFile, err)
	}
	allow := map[string]struct{}{
		filepath.Join(repoRoot, "internal", "testutil", "repowalk.go"):      {},
		filepath.Join(repoRoot, "internal", "testutil", "repowalk_test.go"): {},
		thisFileAbs: {},
	}

	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{
		IncludeTests: true,
	})

	var violations []string
	for _, path := range files {
		if _, ok := allow[path]; ok {
			continue
		}
		if !strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		violations = append(violations, filepathWalkViolations(path, fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"rule 23 violations (direct filepath.Walk/WalkDir in contract tests):\n%s\n\nFix: migrate to testutil.WalkGoSourceFiles so the canonical skip list is applied.",
			strings.Join(violations, "\n"),
		)
	}
}

func filepathWalkViolations(path string, fset *token.FileSet, file *ast.File) []string {
	names, dotImported, imported := testutil.ImportLocalNames(file, "path/filepath")
	if !imported {
		return nil
	}

	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !isFilepathWalkCall(call, names, dotImported) {
			return true
		}
		pos := fset.Position(call.Pos())
		out = append(out, pos.String()+": filepath.Walk/WalkDir bypasses canonical skip list; use testutil.WalkGoSourceFiles (rule 23)")
		return true
	})
	return out
}

func isFilepathWalkCall(call *ast.CallExpr, names map[string]struct{}, dotImported bool) bool {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		if !ok || fn.Sel == nil {
			return false
		}
		if _, bound := names[pkg.Name]; !bound {
			return false
		}
		return fn.Sel.Name == "Walk" || fn.Sel.Name == "WalkDir"
	case *ast.Ident:
		if !dotImported {
			return false
		}
		return fn.Name == "Walk" || fn.Name == "WalkDir"
	}
	return false
}

// TestListSeparatorSplitDetector covers the AST matcher across the
// shapes rule 22 forbids and the shapes it must not false-positive on.
func TestListSeparatorSplitDetector(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "plain_strings_split_on_listseparator",
			src: `package p
import (
	"path/filepath"
	"strings"
)
func F(x string) []string { return strings.Split(x, string(filepath.ListSeparator)) }
`,
			want: 1,
		},
		{
			name: "aliased_strings_and_filepath",
			src: `package p
import (
	fp "path/filepath"
	s "strings"
)
func F(x string) []string { return s.Split(x, string(fp.ListSeparator)) }
`,
			want: 1,
		},
		{
			name: "dot_imported_strings",
			src: `package p
import (
	"path/filepath"
	. "strings"
)
func F(x string) []string { return Split(x, string(filepath.ListSeparator)) }
`,
			want: 1,
		},
		{
			name: "split_on_colon_literal_not_flagged",
			src: `package p
import "strings"
func F(x string) []string { return strings.Split(x, ":") }
`,
			want: 0,
		},
		{
			name: "parenthesized_outer_conversion_flagged",
			src: `package p
import (
	"path/filepath"
	"strings"
)
func F(x string) []string { return strings.Split(x, (string(filepath.ListSeparator))) }
`,
			want: 1,
		},
		{
			name: "parenthesized_inner_selector_flagged",
			src: `package p
import (
	"path/filepath"
	"strings"
)
func F(x string) []string { return strings.Split(x, string((filepath.ListSeparator))) }
`,
			want: 1,
		},
		{
			name: "filepath_splitlist_is_fine",
			src: `package p
import "path/filepath"
func F(x string) []string { return filepath.SplitList(x) }
`,
			want: 0,
		},
		{
			name: "different_split_second_arg",
			src: `package p
import (
	"path/filepath"
	"strings"
)
func F(x string) []string { return strings.Split(x, string(filepath.Separator)) }
`,
			want: 0,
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
			got := listSeparatorSplitViolations("src.go", fset, file)
			if len(got) != tc.want {
				t.Fatalf("listSeparatorSplitViolations: got %d (%v), want %d", len(got), got, tc.want)
			}
		})
	}
}

// TestFilepathWalkDetector covers the AST matcher across the shapes
// rule 23 forbids and the shapes it must not false-positive on.
func TestFilepathWalkDetector(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "plain_filepath_walkdir",
			src: `package p
import "path/filepath"
func F() { _ = filepath.WalkDir("x", nil) }
`,
			want: 1,
		},
		{
			name: "plain_filepath_walk",
			src: `package p
import "path/filepath"
func F() { _ = filepath.Walk("x", nil) }
`,
			want: 1,
		},
		{
			name: "aliased_filepath",
			src: `package p
import fp "path/filepath"
func F() { _ = fp.WalkDir("x", nil) }
`,
			want: 1,
		},
		{
			name: "dot_imported_filepath",
			src: `package p
import . "path/filepath"
func F() { _ = WalkDir("x", nil) }
`,
			want: 1,
		},
		{
			name: "not_filepath_walk_call",
			src: `package p
import "path/filepath"
func F() string { return filepath.Join("a", "b") }
`,
			want: 0,
		},
		{
			name: "unrelated_walk_method",
			src: `package p
type T struct{}
func (T) WalkDir(s string, f any) error { return nil }
func F(t T) { _ = t.WalkDir("x", nil) }
`,
			want: 0,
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
			got := filepathWalkViolations("src.go", fset, file)
			if len(got) != tc.want {
				t.Fatalf("filepathWalkViolations: got %d (%v), want %d", len(got), got, tc.want)
			}
		})
	}
}

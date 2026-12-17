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

// TestNoDirectOSSymlinkInTests is a source-level contract: *_test.go files
// must create symlinks through testutil.RequireSymlink, never os.Symlink
// directly.
//
// Why: os.Symlink fails on Windows without the symlink privilege / Developer
// Mode. A direct call paired with t.Fatalf turns an unsupported-platform
// situation into a hard CI failure; a direct call paired with an ad-hoc
// t.Skipf duplicates (and inevitably drifts from) the canonical skip message.
// testutil.RequireSymlink centralizes the GOOS+err diagnostic and the
// skip-not-fail policy.
//
// The os alias is resolved via testutil.ImportLocalNames so aliased
// (`o "os"`) and dot-imported (`. "os"`) call shapes are caught too.
//
// Allowlist: testutil's own RequireSymlink helper (symlink.go is a non-test
// file and is already excluded by the *_test.go filter) and this contract
// file (its detector unit-test snippets embed the os.Symlink shape as string
// literals, but the live AST below would still flag any real call here).
func TestNoDirectOSSymlinkInTests(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	thisFileAbs, err := filepath.Abs(thisFile)
	if err != nil {
		t.Fatalf("filepath.Abs(%q): %v", thisFile, err)
	}
	allow := map[string]struct{}{
		thisFileAbs: {},
	}

	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{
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
		fileAST, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, parseErr)
		}
		violations = append(violations, osSymlinkViolations(fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"direct os.Symlink in *_test.go files:\n%s\n\nFix: call testutil.RequireSymlink(t, oldname, newname) so the test skips (not fails) on platforms that cannot create symlinks.",
			strings.Join(violations, "\n"),
		)
	}
}

// osSymlinkViolations reports every os.Symlink call in file, honoring the
// import alias under which "os" is reachable.
func osSymlinkViolations(fset *token.FileSet, file *ast.File) []string {
	osNames, osDot, osImported := testutil.ImportLocalNames(file, "os")
	if !osImported {
		return nil
	}

	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !isOSSymlinkCall(call, osNames, osDot) {
			return true
		}
		pos := fset.Position(call.Pos())
		out = append(out, pos.String()+": os.Symlink in test; use testutil.RequireSymlink")
		return true
	})
	return out
}

func isOSSymlinkCall(call *ast.CallExpr, osNames map[string]struct{}, osDot bool) bool {
	switch fn := unparenExpr(call.Fun).(type) {
	case *ast.SelectorExpr:
		pkg, ok := unparenExpr(fn.X).(*ast.Ident)
		if !ok || fn.Sel == nil {
			return false
		}
		if _, bound := osNames[pkg.Name]; !bound {
			return false
		}
		return fn.Sel.Name == "Symlink"
	case *ast.Ident:
		if !osDot {
			return false
		}
		return fn.Name == "Symlink"
	}
	return false
}

// TestOSSymlinkDetector covers the AST matcher across the shapes the contract
// forbids and the shapes it must not false-positive on.
func TestOSSymlinkDetector(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "plain_os_symlink",
			src: `package p
import "os"
func F() { _ = os.Symlink("a", "b") }
`,
			want: 1,
		},
		{
			name: "aliased_os",
			src: `package p
import o "os"
func F() { _ = o.Symlink("a", "b") }
`,
			want: 1,
		},
		{
			name: "dot_imported_os",
			src: `package p
import . "os"
func F() { _ = Symlink("a", "b") }
`,
			want: 1,
		},
		{
			name: "os_not_imported_no_flag",
			src: `package p
type fakeOS struct{}
func (fakeOS) Symlink(a, b string) error { return nil }
func F(os fakeOS) { _ = os.Symlink("a", "b") }
`,
			want: 0,
		},
		{
			name: "other_os_call_not_flagged",
			src: `package p
import "os"
func F() { _, _ = os.Stat("a") }
`,
			want: 0,
		},
		{
			name: "require_symlink_helper_not_flagged",
			src: `package p
import "testing"
func F(t *testing.T) { testutil.RequireSymlink(t, "a", "b") }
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
			got := osSymlinkViolations(fset, file)
			if len(got) != tc.want {
				t.Fatalf("osSymlinkViolations: got %d (%v), want %d", len(got), got, tc.want)
			}
		})
	}
}

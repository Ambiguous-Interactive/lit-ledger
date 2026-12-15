package testutil_test

import (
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

// homeEnvVarNames are the env vars os.UserHomeDir consults: HOME (unix),
// USERPROFILE (windows), home (plan9). os.UserHomeDir never reads
// HOMEDRIVE/HOMEPATH, so this set is EXACTLY what testutil.SetHomeDir sets —
// no contradiction. Setting any single one in a test (rather than all of them
// via SetHomeDir) is a classic cross-platform bug: a test that only sets HOME
// redirects the home dir on Unix but not on Windows (where USERPROFILE wins)
// or plan9 (where home wins).
var homeEnvVarNames = map[string]struct{}{
	"HOME":        {},
	"USERPROFILE": {},
	"home":        {}, // plan9
}

// TestNoDirectHomeEnvSetenvInTests is a source-level contract: *_test.go
// files must redirect the home directory through testutil.SetHomeDir, never
// by calling Setenv on an individual home-related env var.
//
// Why: t.Setenv("HOME", dir) (or os.Setenv) only covers Unix. On Windows
// os.UserHomeDir() reads USERPROFILE, on plan9 it reads home, so a single-var
// redirect leaves production code reading the operator's real home directory.
// testutil.SetHomeDir sets all of them at once.
//
// Detection flags any call whose selector/identifier is named Setenv and
// whose first argument is a string literal in homeEnvVarNames. That matches
// t.Setenv (method on *testing.T), os.Setenv (any import alias), and a
// dot-imported os.Setenv. It does NOT flag testutil.SetHomeDir, which sets
// the vars internally without a literal first arg at the call site.
//
// There are currently no such calls; this contract prevents reintroduction.
func TestNoDirectHomeEnvSetenvInTests(t *testing.T) {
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
		violations = append(violations, homeEnvSetenvViolations(fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"direct Setenv of a home-related env var in *_test.go files:\n%s\n\nFix: call testutil.SetHomeDir(t, dir), which sets HOME, USERPROFILE, and home so os.UserHomeDir() is redirected on every OS.",
			strings.Join(violations, "\n"),
		)
	}
}

// homeEnvSetenvViolations reports every Setenv call whose first argument is a
// string literal naming a home-related env var. It is import-alias-agnostic
// for os (it matches on the Setenv identifier rather than the receiver
// expression) so t.Setenv, os.Setenv, and dot-imported Setenv are all caught.
func homeEnvSetenvViolations(fset *token.FileSet, file *ast.File) []string {
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		if !isSetenvCall(call) {
			return true
		}
		name, ok := stringLiteralValue(call.Args[0])
		if !ok {
			return true
		}
		if _, banned := homeEnvVarNames[name]; !banned {
			return true
		}
		pos := fset.Position(call.Pos())
		out = append(out, pos.String()+": Setenv("+strconv.Quote(name)+", …) in test; use testutil.SetHomeDir")
		return true
	})
	return out
}

func isSetenvCall(call *ast.CallExpr) bool {
	switch fn := unparenExpr(call.Fun).(type) {
	case *ast.SelectorExpr:
		return fn.Sel != nil && fn.Sel.Name == "Setenv"
	case *ast.Ident:
		return fn.Name == "Setenv"
	}
	return false
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
	lit, ok := unparenExpr(expr).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return value, true
}

// TestHomeEnvSetenvDetector covers the AST matcher across the shapes the
// contract forbids and the shapes it must not false-positive on.
func TestHomeEnvSetenvDetector(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "t_setenv_home",
			src: `package p
import "testing"
func F(t *testing.T) { t.Setenv("HOME", "/tmp") }
`,
			want: 1,
		},
		{
			name: "os_setenv_userprofile",
			src: `package p
import "os"
func F() { _ = os.Setenv("USERPROFILE", "/tmp") }
`,
			want: 1,
		},
		{
			name: "dot_imported_setenv_home_plan9",
			src: `package p
import . "os"
func F() { _ = Setenv("home", "/tmp") }
`,
			want: 1,
		},
		{
			name: "unrelated_env_var_not_flagged",
			src: `package p
import "testing"
func F(t *testing.T) { t.Setenv("FS_BROWSE_ROOTS", "x") }
`,
			want: 0,
		},
		{
			name: "non_literal_first_arg_not_flagged",
			src: `package p
import "testing"
func F(t *testing.T, k string) { t.Setenv(k, "x") }
`,
			want: 0,
		},
		{
			name: "set_home_dir_helper_not_flagged",
			src: `package p
import "testing"
func F(t *testing.T) { testutil.SetHomeDir(t, "/tmp") }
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
			got := homeEnvSetenvViolations(fset, file)
			if len(got) != tc.want {
				t.Fatalf("homeEnvSetenvViolations: got %d (%v), want %d", len(got), got, tc.want)
			}
		})
	}
}

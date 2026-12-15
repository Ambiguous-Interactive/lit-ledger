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

// TestExecTestBinaryCallsRequireG204Suppression enforces that test-only
// subprocess stubs using os.Args[0] carry an explicit G204 rationale.
//
// Why: this pattern is valid for helper-process tests, but gosec reports
// G204 unless the call site documents intent. Without this guard, CI fails
// at lint time with little guidance on where to annotate.
func TestExecTestBinaryCallsRequireG204Suppression(t *testing.T) {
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
		IncludeTests: true,
	})

	var violations []string
	for _, path := range files {
		if !strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		violations = append(violations, osArgsZeroExecViolations(fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"unsuppressed G204 test-binary subprocess stubs:\n%s\n\nFix: annotate each intentional exec.Command*/os.Args[0] test helper call on the same line with //#nosec G204 -- <why safe>.",
			strings.Join(violations, "\n"),
		)
	}
}

func osArgsZeroExecViolations(fset *token.FileSet, file *ast.File) []string {
	execNames, execDot, execImported := testutil.ImportLocalNames(file, "os/exec")
	osNames, osDot, osImported := testutil.ImportLocalNames(file, "os")
	if !execImported || !osImported {
		return nil
	}

	lineComments := commentsByLine(fset, file)
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		argIndex, ok := execCommandArgIndex(call, execNames, execDot)
		if !ok || len(call.Args) <= argIndex {
			return true
		}
		if !isOSArgsZero(call.Args[argIndex], osNames, osDot) {
			return true
		}

		line := fset.Position(call.Pos()).Line
		if hasG204Suppression(lineComments, line) {
			return true
		}

		pos := fset.Position(call.Pos())
		out = append(out, pos.String()+": exec.Command*/os.Args[0] in test helper requires //#nosec G204 rationale")
		return true
	})
	return out
}

func execCommandArgIndex(call *ast.CallExpr, execNames map[string]struct{}, execDot bool) (int, bool) {
	switch fn := unparenExpr(call.Fun).(type) {
	case *ast.SelectorExpr:
		pkg, ok := unparenExpr(fn.X).(*ast.Ident)
		if !ok || fn.Sel == nil {
			return 0, false
		}
		if _, bound := execNames[pkg.Name]; !bound {
			return 0, false
		}
		switch fn.Sel.Name {
		case "Command":
			return 0, true
		case "CommandContext":
			return 1, true
		}
	case *ast.Ident:
		if !execDot {
			return 0, false
		}
		switch fn.Name {
		case "Command":
			return 0, true
		case "CommandContext":
			return 1, true
		}
	}
	return 0, false
}

func isOSArgsZero(expr ast.Expr, osNames map[string]struct{}, osDot bool) bool {
	indexExpr, ok := unparenExpr(expr).(*ast.IndexExpr)
	if !ok || !isLiteralZero(indexExpr.Index) {
		return false
	}

	switch target := unparenExpr(indexExpr.X).(type) {
	case *ast.SelectorExpr:
		pkg, ok := unparenExpr(target.X).(*ast.Ident)
		if !ok || target.Sel == nil || target.Sel.Name != "Args" {
			return false
		}
		_, bound := osNames[pkg.Name]
		return bound
	case *ast.Ident:
		return osDot && target.Name == "Args"
	}
	return false
}

func commentsByLine(fset *token.FileSet, file *ast.File) map[int][]string {
	out := make(map[int][]string)
	for _, group := range file.Comments {
		for _, comment := range group.List {
			line := fset.Position(comment.Slash).Line
			out[line] = append(out[line], comment.Text)
		}
	}
	return out
}

func hasG204Suppression(comments map[int][]string, line int) bool {
	for _, comment := range comments[line] {
		upper := strings.ToUpper(comment)
		if strings.Contains(upper, "#NOSEC") && strings.Contains(upper, "G204") {
			return true
		}
	}
	return false
}

func isLiteralZero(expr ast.Expr) bool {
	lit, ok := unparenExpr(expr).(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return false
	}
	value, err := strconv.ParseInt(lit.Value, 0, 64)
	return err == nil && value == 0
}

func unparenExpr(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

func TestOSArgsZeroExecViolations(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "unsuppressed_command_context",
			src: `package p
import (
	"context"
	"os"
	"os/exec"
)
func f(ctx context.Context) { _ = exec.CommandContext(ctx, os.Args[0], "-test.run=^x$", "--") }
`,
			want: 1,
		},
		{
			name: "suppressed_same_line",
			src: `package p
import (
	"os"
	"os/exec"
)
func f() { _ = exec.Command(os.Args[0]) //#nosec G204 -- test helper
}
`,
			want: 0,
		},
		{
			name: "suppressed_previous_line_not_allowed",
			src: `package p
import (
	"os"
	"os/exec"
)
func f() {
	//#nosec G204 -- test helper
	_ = exec.Command(os.Args[0])
}
`,
			want: 1,
		},
		{
			name: "suppressed_same_line_uppercase",
			src: `package p
import (
	"os"
	"os/exec"
)
func f() { _ = exec.Command(os.Args[0]) //#NOSEC G204 -- test helper
}
`,
			want: 0,
		},
		{
			name: "suppressed_same_line_mixed_case",
			src: `package p
import (
	"os"
	"os/exec"
)
func f() { _ = exec.Command(os.Args[0]) //#NoSeC G204 -- test helper
}
`,
			want: 0,
		},
		{
			name: "aliased_imports",
			src: `package p
import (
	"context"
	o "os"
	e "os/exec"
)
func f(ctx context.Context) { _ = e.CommandContext(ctx, o.Args[0]) }
`,
			want: 1,
		},
		{
			name: "dot_imports",
			src: `package p
import (
	. "os"
	. "os/exec"
)
func f() { _ = Command(Args[0]) }
`,
			want: 1,
		},
		{
			name: "non_os_args_call",
			src: `package p
import "os/exec"
func f() { _ = exec.Command("echo", "ok") }
`,
			want: 0,
		},
		{
			name: "non_zero_index",
			src: `package p
import (
	"os"
	"os/exec"
)
func f() { _ = exec.Command(os.Args[1]) }
`,
			want: 0,
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			fileAST, err := parser.ParseFile(fset, "snippet.go", tc.src, parser.ParseComments)
			if err != nil {
				t.Fatalf("parser.ParseFile: %v", err)
			}
			got := len(osArgsZeroExecViolations(fset, fileAST))
			if got != tc.want {
				t.Fatalf("osArgsZeroExecViolations() = %d, want %d", got, tc.want)
			}
		})
	}
}

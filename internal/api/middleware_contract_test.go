package api

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestErrorHandlerDoesNotStringifyArbitraryHTTPErrorMessages(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	sourcePath := filepath.Join(filepath.Dir(thisFile), "middleware.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, sourcePath, nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", sourcePath, err)
	}

	if violation := middlewareMessageSprintViolation(fset, file); violation != "" {
		t.Fatal(violation)
	}
}

// middlewareMessageSprintViolation scans file for fmt.Sprint calls whose
// sole argument is a `.Message` selector — the specific anti-pattern that
// would stringify an HTTP error's user-controllable Message field. Returns
// the diagnostic string on first match, empty otherwise. Factored out so
// middleware_contract_unit_test.go can drive it against synthetic source.
func middlewareMessageSprintViolation(fset *token.FileSet, file *ast.File) string {
	fmtNames, fmtDot, _ := testutil.ImportLocalNames(file, "fmt")

	var out string
	ast.Inspect(file, func(node ast.Node) bool {
		if out != "" {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return true
		}

		// Selector form: <fmt>.Sprint(...) where <fmt> is a local ident
		// bound to the fmt package.
		var matched bool
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel != nil && sel.Sel.Name == "Sprint" {
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if _, bound := fmtNames[pkg.Name]; bound {
				matched = true
			}
		}

		// Dot-import form: bare Sprint resolves to fmt.
		if !matched && fmtDot {
			if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "Sprint" {
				matched = true
			}
		}
		if !matched {
			return true
		}

		argSel, ok := call.Args[0].(*ast.SelectorExpr)
		if !ok || argSel.Sel == nil || argSel.Sel.Name != "Message" {
			return true
		}

		out = fmt.Sprintf("middleware error handling must not expose he.Message via fmt.Sprint at line %d", fset.Position(call.Pos()).Line)
		return false
	})
	return out
}

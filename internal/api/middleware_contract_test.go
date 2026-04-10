package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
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

	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "Sprint" {
			return true
		}

		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != "fmt" || len(call.Args) != 1 {
			return true
		}

		argSel, ok := call.Args[0].(*ast.SelectorExpr)
		if !ok || argSel.Sel == nil || argSel.Sel.Name != "Message" {
			return true
		}

		t.Fatalf("middleware error handling must not expose he.Message via fmt.Sprint at line %d", fset.Position(call.Pos()).Line)
		return false
	})
}

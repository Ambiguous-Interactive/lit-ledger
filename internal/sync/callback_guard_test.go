package sync

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFolderWatcherCallbackInvokedOnlyViaSafetyWrapper(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}

	sourcePath := filepath.Join(filepath.Dir(thisFile), "folder_watcher.go")
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, sourcePath, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(%q) returned unexpected error: %v", sourcePath, err)
	}

	foundAsyncDispatch := false

	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}

		ast.Inspect(fn.Body, func(n ast.Node) bool {
			goStmt, ok := n.(*ast.GoStmt)
			if ok {
				if selector, ok := goStmt.Call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "invokeCallbackSafely" {
					foundAsyncDispatch = true
				}
			}

			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}

			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "callback" {
				return true
			}

			if fn.Name.Name != "invokeCallbackSafely" {
				pos := fset.Position(call.Pos())
				t.Fatalf("direct callback invocation outside invokeCallbackSafely at %s:%d", filepath.Base(pos.Filename), pos.Line)
			}

			return true
		})
	}

	if !foundAsyncDispatch {
		t.Fatal("expected folder watcher to dispatch invokeCallbackSafely in a goroutine")
	}
}

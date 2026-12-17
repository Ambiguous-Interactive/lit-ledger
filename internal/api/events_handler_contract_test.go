package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRegisterRoutesWiresEventsHandlerWithNotificationService(t *testing.T) {
	t.Parallel()

	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	sourcePath := filepath.Join(filepath.Dir(filename), "router.go")
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", sourcePath, err)
	}

	registerRoutes := findFuncDecl(fileAST, "RegisterRoutes")
	if registerRoutes == nil {
		t.Fatal("RegisterRoutes not found")
	}

	var found bool
	ast.Inspect(registerRoutes.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		fun, ok := call.Fun.(*ast.Ident)
		if !ok || fun.Name != "NewEventsHandler" {
			return true
		}
		if len(call.Args) < 2 {
			t.Fatalf("%s: RegisterRoutes must pass notificationSvc into NewEventsHandler", fset.Position(call.Lparen))
		}
		if ident, ok := call.Args[1].(*ast.Ident); ok && ident.Name == "notificationSvc" {
			found = true
			return true
		}
		t.Fatalf("%s: NewEventsHandler second arg = %#v, want notificationSvc", fset.Position(call.Args[1].Pos()), call.Args[1])
		return true
	})
	if !found {
		t.Fatal("RegisterRoutes did not wire NewEventsHandler(bus, notificationSvc)")
	}
}

func findFuncDecl(fileAST *ast.File, name string) *ast.FuncDecl {
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

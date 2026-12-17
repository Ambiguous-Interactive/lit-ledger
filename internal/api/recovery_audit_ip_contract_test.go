package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRecoveryFailureAuditSetsTransportRemoteIP(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	sourcePath := filepath.Join(filepath.Dir(thisFile), "auth.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, sourcePath, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(%q) returned error: %v", sourcePath, err)
	}

	fn := findAPIContractFunction(file, "recordRecoveryFailureAudit")
	if fn == nil || fn.Body == nil {
		t.Fatal("recordRecoveryFailureAudit function not found")
	}

	hasExplicitTransportIP := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		kv, ok := node.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "IPAddress" {
			return true
		}
		hasExplicitTransportIP = isRequestRemoteIdentifierCall(kv.Value)
		return !hasExplicitTransportIP
	})
	if !hasExplicitTransportIP {
		t.Fatal("recordRecoveryFailureAudit must set IPAddress with requestRemoteIdentifier(c.Request()) so recovery failures never trust forwarded headers")
	}
}

func findAPIContractFunction(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name != nil && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

func isRequestRemoteIdentifierCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok || ident.Name != "requestRemoteIdentifier" || len(call.Args) != 1 {
		return false
	}
	requestCall, ok := call.Args[0].(*ast.CallExpr)
	if !ok || len(requestCall.Args) != 0 {
		return false
	}
	selector, ok := requestCall.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel == nil || selector.Sel.Name != "Request" {
		return false
	}
	receiver, ok := selector.X.(*ast.Ident)
	return ok && receiver.Name == "c"
}

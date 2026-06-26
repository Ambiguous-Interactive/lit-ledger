package api

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOIDCStartHandlersUseAuditIPAddress(t *testing.T) {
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

	for _, functionName := range []string{"StartOIDCLogin", "StartNativeOIDCLogin"} {
		t.Run(functionName, func(t *testing.T) {
			fn := findAPIContractFunction(file, functionName)
			if fn == nil || fn.Body == nil {
				t.Fatalf("%s function not found", functionName)
			}
			if err := oidcStartIPAddressContractError(fn.Body); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func oidcStartIPAddressContractError(body *ast.BlockStmt) error {
	foundOIDCStartInput := false
	foundAuditIP := false
	foundRemoteIdentifierIP := false

	ast.Inspect(body, func(node ast.Node) bool {
		lit, ok := node.(*ast.CompositeLit)
		if !ok || !isServicesOIDCStartInput(lit.Type) {
			return true
		}
		foundOIDCStartInput = true
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok || key.Name != "IPAddress" {
				continue
			}
			if isRequestAuditIPAddressCall(kv.Value) {
				foundAuditIP = true
			}
			if isRequestRemoteIdentifierExpr(kv.Value) {
				foundRemoteIdentifierIP = true
			}
		}
		return true
	})

	switch {
	case !foundOIDCStartInput:
		return fmt.Errorf("services.OIDCStartInput construction not found")
	case foundRemoteIdentifierIP:
		return fmt.Errorf("OIDCStartInput.IPAddress must use requestAuditIPAddress, not requestRemoteIdentifier")
	case !foundAuditIP:
		return fmt.Errorf("OIDCStartInput.IPAddress must be set from requestAuditIPAddress(c.Request(), h.trustProxyHeaders, h.trustedProxyCIDRs)")
	default:
		return nil
	}
}

func isServicesOIDCStartInput(expr ast.Expr) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "OIDCStartInput" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "services"
}

func isRequestAuditIPAddressCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 3 {
		return false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok || ident.Name != "requestAuditIPAddress" {
		return false
	}
	if !isEchoContextRequestCall(call.Args[0]) {
		return false
	}
	trustProxy, ok := call.Args[1].(*ast.SelectorExpr)
	if !ok || trustProxy.Sel == nil || trustProxy.Sel.Name != "trustProxyHeaders" {
		return false
	}
	trustedProxyCIDRs, ok := call.Args[2].(*ast.SelectorExpr)
	if !ok || trustedProxyCIDRs.Sel == nil || trustedProxyCIDRs.Sel.Name != "trustedProxyCIDRs" {
		return false
	}
	return true
}

func isRequestRemoteIdentifierExpr(expr ast.Expr) bool {
	if isRequestRemoteIdentifierCall(expr) {
		return true
	}
	found := false
	ast.Inspect(expr, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if ok && isRequestRemoteIdentifierCall(call) {
			found = true
			return false
		}
		return true
	})
	return found
}

func isEchoContextRequestCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel == nil || selector.Sel.Name != "Request" {
		return false
	}
	receiver, ok := selector.X.(*ast.Ident)
	return ok && receiver.Name == "c"
}

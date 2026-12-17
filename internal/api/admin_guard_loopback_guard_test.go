package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestUnsafeAdminMiddlewareTokenlessModeIsLoopbackOnly(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}

	sourcePath := filepath.Join(filepath.Dir(thisFile), "admin_guard.go")
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, sourcePath, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(%q) returned unexpected error: %v", sourcePath, err)
	}

	var targetFn *ast.FuncDecl
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if fn.Name.Name == "unsafeAdminMiddleware" {
			targetFn = fn
			break
		}
	}

	if targetFn == nil || targetFn.Body == nil {
		t.Fatal("unsafeAdminMiddleware function not found")
	}

	usesLoopbackCheck := false
	usesPrivateCheck := false
	usesLinkLocalCheck := false
	usesClientResolverCall := false
	passesFalseForTrustProxyHeaders := false
	passesTrustedProxyCIDRs := false

	ast.Inspect(targetFn.Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "requestUnsafeAdminClientIP" {
				usesClientResolverCall = true
				if len(call.Args) > 1 {
					if falseIdent, ok := call.Args[1].(*ast.Ident); ok && falseIdent.Name == "false" {
						passesFalseForTrustProxyHeaders = true
					}
				}
				for _, arg := range call.Args {
					selector, ok := arg.(*ast.SelectorExpr)
					if !ok || selector.Sel == nil {
						continue
					}
					switch selector.Sel.Name {
					case "TrustedProxyCIDRs":
						passesTrustedProxyCIDRs = true
					}
				}
			}
			if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "isLoopbackAddr" {
				usesLoopbackCheck = true
			}
		}

		selector, ok := n.(*ast.SelectorExpr)
		if !ok || selector.Sel == nil {
			return true
		}

		switch selector.Sel.Name {
		case "IsLoopback":
			usesLoopbackCheck = true
		case "IsPrivate":
			usesPrivateCheck = true
		case "IsLinkLocalUnicast":
			usesLinkLocalCheck = true
		}

		return true
	})

	if !usesLoopbackCheck {
		t.Fatal("unsafeAdminMiddleware must enforce loopback-only access when ADMIN_TOKEN is not configured")
	}
	if !usesClientResolverCall {
		t.Fatal("unsafeAdminMiddleware must resolve caller IP with requestUnsafeAdminClientIP")
	}
	if !passesFalseForTrustProxyHeaders || !passesTrustedProxyCIDRs {
		t.Fatal("unsafeAdminMiddleware tokenless path must pass literal false and TrustedProxyCIDRs into requestUnsafeAdminClientIP")
	}
	if usesPrivateCheck {
		t.Fatal("unsafeAdminMiddleware must not allow tokenless access based on private IP ranges")
	}
	if usesLinkLocalCheck {
		t.Fatal("unsafeAdminMiddleware must not allow tokenless access based on link-local IP ranges")
	}
}

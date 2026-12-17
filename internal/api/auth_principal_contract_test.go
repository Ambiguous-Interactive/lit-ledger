package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestAuthHandlersUseMiddlewarePrincipal(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	files := testutil.WalkGoSourceFiles(t, []string{"."}, testutil.WalkOptions{})
	var principalUses int
	var directAuthBypasses []string
	requiredHandlers := map[string]bool{
		"Me":                        false,
		"Logout":                    false,
		"RefreshSession":            false,
		"authenticateInstanceAdmin": false,
	}

	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q) returned error: %v", path, err)
		}
		base := filepath.Base(path)

		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if _, required := requiredHandlers[fn.Name.Name]; required {
				requiredHandlers[fn.Name.Name] = callsIdent(fn.Body, "requireAuthenticatedPrincipal")
			}
		}

		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if callsIdentExpr(call, "AuthenticatedPrincipal") {
				principalUses++
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch selector.Sel.Name {
			case "AuthenticateBearerToken":
				if base != "auth_middleware.go" {
					position := fset.Position(selector.Sel.Pos())
					directAuthBypasses = append(directAuthBypasses, position.String())
				}
			case "Logout":
				position := fset.Position(selector.Sel.Pos())
				directAuthBypasses = append(directAuthBypasses, position.String())
			}
			return true
		})
	}

	var missingHandlers []string
	for name, ok := range requiredHandlers {
		if !ok {
			missingHandlers = append(missingHandlers, name)
		}
	}
	if len(missingHandlers) > 0 {
		t.Fatalf("auth handlers must call requireAuthenticatedPrincipal directly: missing %s", strings.Join(missingHandlers, ", "))
	}
	if len(directAuthBypasses) > 0 {
		t.Fatalf("auth handlers must use AuthenticatedPrincipal from routeAuthenticationMiddleware instead of re-authenticating bearer tokens; bypass calls at %s", strings.Join(directAuthBypasses, ", "))
	}
	if principalUses == 0 {
		t.Fatal("auth handlers must call AuthenticatedPrincipal so middleware-provided principals stay load-bearing")
	}
}

func callsIdent(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if callsIdentExpr(call, name) {
			found = true
			return false
		}
		return true
	})
	return found
}

func callsIdentExpr(call *ast.CallExpr, name string) bool {
	ident, ok := call.Fun.(*ast.Ident)
	return ok && ident.Name == name
}

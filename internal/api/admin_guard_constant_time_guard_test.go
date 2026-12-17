package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSecureStringsEqualUsesDigestConstantTimeComparison(t *testing.T) {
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
		if fn.Name.Name == "secureStringsEqual" {
			targetFn = fn
			break
		}
	}

	if targetFn == nil || targetFn.Body == nil {
		t.Fatal("secureStringsEqual function not found")
	}

	usesDigest := false
	usesConstantTimeCompare := false
	usesLenEqualityCheck := false

	ast.Inspect(targetFn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if ok {
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == "sha256" && selector.Sel.Name == "Sum256" {
					usesDigest = true
				}
				if pkg, ok := selector.X.(*ast.Ident); ok && pkg.Name == "subtle" && selector.Sel.Name == "ConstantTimeCompare" {
					usesConstantTimeCompare = true
				}
			}
		}

		binExpr, ok := n.(*ast.BinaryExpr)
		if !ok {
			return true
		}
		if binExpr.Op != token.EQL && binExpr.Op != token.NEQ {
			return true
		}
		if isLenCall(binExpr.X) || isLenCall(binExpr.Y) {
			usesLenEqualityCheck = true
		}
		return true
	})

	if !usesDigest {
		t.Fatal("secureStringsEqual must normalize inputs with sha256.Sum256 before comparison")
	}
	if !usesConstantTimeCompare {
		t.Fatal("secureStringsEqual must use subtle.ConstantTimeCompare")
	}
	if usesLenEqualityCheck {
		t.Fatal("secureStringsEqual must not compare len(a) and len(b) directly")
	}
}

func isLenCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	ident, ok := call.Fun.(*ast.Ident)
	return ok && ident.Name == "len"
}

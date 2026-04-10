package api

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestSecuritySensitiveForbiddenMessagesAreGeneric(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	apiDir := filepath.Dir(thisFile)
	files, err := filepath.Glob(filepath.Join(apiDir, "*.go"))
	if err != nil {
		t.Fatalf("Glob(%q): %v", filepath.Join(apiDir, "*.go"), err)
	}

	var totalFound int
	for _, path := range files {
		fileName := filepath.Base(path)
		if fileName == "" || fileName == "doc.go" {
			continue
		}
		if strings.HasSuffix(fileName, "_test.go") {
			continue
		}

		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}

		ast.Inspect(parsed, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok || len(call.Args) < 2 {
				return true
			}

			if !isJSONCall(call) || !isForbiddenStatusExpr(call.Args[0]) {
				return true
			}

			totalFound++

			message, ok := extractErrorResponseMessageLiteral(call.Args[1])
			if !ok {
				pos := fset.Position(call.Pos())
				t.Fatalf("forbidden response message in %s at line %d must be a literal \"forbidden\" ErrorResponse message to avoid accidental policy-detail leakage", fileName, pos.Line)
			}

			if message != "forbidden" {
				pos := fset.Position(call.Pos())
				t.Fatalf("forbidden response message in %s at line %d = %q, want %q", fileName, pos.Line, message, "forbidden")
			}

			return true
		})
	}

	if totalFound == 0 {
		t.Fatal("expected at least one forbidden response in runtime API files")
	}
}

func isJSONCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}

	return sel.Sel.Name == "JSON"
}

func isForbiddenStatusExpr(expr ast.Expr) bool {
	switch v := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := v.X.(*ast.Ident)
		if !ok {
			return false
		}
		return pkg.Name == "http" && v.Sel != nil && v.Sel.Name == "StatusForbidden"
	case *ast.BasicLit:
		return v.Kind == token.INT && v.Value == "403"
	default:
		return false
	}
}

func extractErrorResponseMessageLiteral(expr ast.Expr) (string, bool) {
	respLit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return "", false
	}

	errorExpr, ok := getCompositeFieldValue(respLit, "Error")
	if !ok {
		return "", false
	}

	errorLit, ok := errorExpr.(*ast.CompositeLit)
	if !ok {
		return "", false
	}

	messageExpr, ok := getCompositeFieldValue(errorLit, "Message")
	if !ok {
		return "", false
	}

	basic, ok := messageExpr.(*ast.BasicLit)
	if !ok || basic.Kind != token.STRING {
		return "", false
	}

	message, err := strconv.Unquote(basic.Value)
	if err != nil {
		return "", false
	}

	return message, true
}

func getCompositeFieldValue(cl *ast.CompositeLit, keyName string) (ast.Expr, bool) {
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}

		key, err := compositeKeyName(kv.Key)
		if err != nil {
			continue
		}

		if key == keyName {
			return kv.Value, true
		}
	}

	return nil, false
}

func compositeKeyName(expr ast.Expr) (string, error) {
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name, nil
	}

	if sel, ok := expr.(*ast.SelectorExpr); ok && sel.Sel != nil {
		return sel.Sel.Name, nil
	}

	return "", fmt.Errorf("unsupported key expression type %T", expr)
}

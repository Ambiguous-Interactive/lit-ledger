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

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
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

		found, failure := forbiddenMessageViolations(fset, parsed, fileName)
		totalFound += found
		if failure != "" {
			t.Fatal(failure)
		}
	}

	if totalFound == 0 {
		t.Fatal("expected at least one forbidden response in runtime API files")
	}
}

// forbiddenMessageViolations walks file and returns (countOfForbiddenJSONCallsSeen,
// firstFailureMessage). Factored out of the Inspect body so unit tests can
// drive it against synthetic source without the filesystem walk.
func forbiddenMessageViolations(fset *token.FileSet, file *ast.File, fileName string) (int, string) {
	httpNames, httpDot, _ := testutil.ImportLocalNames(file, "net/http")

	var found int
	var failure string
	ast.Inspect(file, func(node ast.Node) bool {
		if failure != "" {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}

		if !isJSONCall(call) || !isForbiddenStatusExpr(call.Args[0], httpNames, httpDot) {
			return true
		}

		found++

		message, ok := extractErrorResponseMessageLiteral(call.Args[1])
		if !ok {
			pos := fset.Position(call.Pos())
			failure = fmt.Sprintf("forbidden response message in %s at line %d must be a literal \"forbidden\" ErrorResponse message to avoid accidental policy-detail leakage", fileName, pos.Line)
			return false
		}

		if message != "forbidden" {
			pos := fset.Position(call.Pos())
			failure = fmt.Sprintf("forbidden response message in %s at line %d = %q, want %q", fileName, pos.Line, message, "forbidden")
			return false
		}

		return true
	})
	return found, failure
}

func isJSONCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}

	return sel.Sel.Name == "JSON"
}

func isForbiddenStatusExpr(expr ast.Expr, httpNames map[string]struct{}, httpDot bool) bool {
	switch v := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := v.X.(*ast.Ident)
		if !ok {
			return false
		}
		if _, bound := httpNames[pkg.Name]; !bound {
			return false
		}
		return v.Sel != nil && v.Sel.Name == "StatusForbidden"
	case *ast.Ident:
		return httpDot && v.Name == "StatusForbidden"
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

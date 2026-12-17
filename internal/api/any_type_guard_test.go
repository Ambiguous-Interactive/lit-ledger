package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAPIUsesAnyInsteadOfMapStringInterface(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}

	apiDir := filepath.Dir(thisFile)
	entries, err := os.ReadDir(apiDir)
	if err != nil {
		t.Fatalf("ReadDir(%q) returned unexpected error: %v", apiDir, err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}

		fullPath := filepath.Join(apiDir, name)
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, fullPath, nil, parser.AllErrors)
		if err != nil {
			t.Fatalf("ParseFile(%q) returned unexpected error: %v", fullPath, err)
		}

		ast.Inspect(node, func(n ast.Node) bool {
			mapType, ok := n.(*ast.MapType)
			if !ok {
				return true
			}

			keyIdent, ok := mapType.Key.(*ast.Ident)
			if !ok || keyIdent.Name != "string" {
				return true
			}

			ifaceType, ok := mapType.Value.(*ast.InterfaceType)
			if !ok {
				return true
			}

			if ifaceType.Methods == nil || len(ifaceType.Methods.List) == 0 {
				pos := fset.Position(ifaceType.Pos())
				t.Fatalf("%s:%d uses map[string]interface{}; use map[string]any for consistency", name, pos.Line)
			}

			return true
		})
	}
}

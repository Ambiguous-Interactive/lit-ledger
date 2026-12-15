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

func TestLoopbackChecksExplicitlyUnmapIPv4MappedAddresses(t *testing.T) {
	t.Parallel()

	files := testutil.WalkGoSourceFiles(t, []string{"."}, testutil.WalkOptions{})
	fset := token.NewFileSet()
	var violations []string
	for _, file := range files {
		if !strings.Contains(filepath.ToSlash(file), "/internal/api/") {
			continue
		}
		node, err := parser.ParseFile(fset, file, nil, parser.AllErrors)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", file, err)
		}

		ast.Inspect(node, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel == nil || selector.Sel.Name != "IsLoopback" {
				return true
			}
			receiverCall, ok := selector.X.(*ast.CallExpr)
			if !ok {
				violations = append(violations, fset.Position(selector.Pos()).String())
				return true
			}
			receiverSelector, ok := receiverCall.Fun.(*ast.SelectorExpr)
			if !ok || receiverSelector.Sel == nil || receiverSelector.Sel.Name != "Unmap" {
				violations = append(violations, fset.Position(selector.Pos()).String())
			}
			return true
		})
	}

	if len(violations) > 0 {
		t.Fatalf("loopback checks must call Unmap().IsLoopback() so IPv4-mapped IPv6 loopback is accepted consistently:\n%s", strings.Join(violations, "\n"))
	}
}

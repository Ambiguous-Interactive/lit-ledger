package api

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNoRawMapJSONResponseInHandlers(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	apiDir := filepath.Dir(thisFile)

	entries, err := os.ReadDir(apiDir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", apiDir, err)
	}

	var offenders []string
	fset := token.NewFileSet()

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}

		path := filepath.Join(apiDir, name)
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}

		ast.Inspect(file, func(node ast.Node) bool {
			switch fn := node.(type) {
			case *ast.FuncDecl:
				if fn.Body != nil {
					offenders = append(offenders, findJSONDataEnvelopeOffendersInBody(fset, name, fn.Body)...)
				}
				return false
			case *ast.FuncLit:
				if fn.Body != nil {
					offenders = append(offenders, findJSONDataEnvelopeOffendersInBody(fset, name, fn.Body)...)
				}
				return false
			default:
				return true
			}
		})
	}

	if len(offenders) > 0 {
		t.Fatalf("raw map responses in c.JSON are disallowed in API handlers; use ListResponse/ItemResponse or typed payload structs instead. offenders: %s", strings.Join(offenders, ", "))
	}
}

func findJSONDataEnvelopeOffendersInBody(fset *token.FileSet, fileName string, body *ast.BlockStmt) []string {
	flaggedVars := collectRawMapVars(body)
	offenders := []string{}

	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}

		offenderNode, ok := disallowedSecondArgFromJSONCall(call, flaggedVars)
		if !ok {
			return true
		}

		pos := fset.Position(offenderNode.Pos())
		offenders = append(offenders, fmt.Sprintf("%s:%d", fileName, pos.Line))
		return true
	})

	return offenders
}

func collectRawMapVars(body *ast.BlockStmt) map[string]struct{} {
	vars := map[string]struct{}{}

	ast.Inspect(body, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			for i, rhs := range n.Rhs {
				cl, ok := rhs.(*ast.CompositeLit)
				if !ok || !isStringMapType(cl.Type) {
					continue
				}
				if i >= len(n.Lhs) {
					continue
				}
				ident, ok := n.Lhs[i].(*ast.Ident)
				if !ok {
					continue
				}
				vars[ident.Name] = struct{}{}
			}
		case *ast.ValueSpec:
			for i, value := range n.Values {
				cl, ok := value.(*ast.CompositeLit)
				if !ok || !isStringMapType(cl.Type) {
					continue
				}
				if i >= len(n.Names) {
					continue
				}
				vars[n.Names[i].Name] = struct{}{}
			}
		}
		return true
	})

	return vars
}

func disallowedSecondArgFromJSONCall(call *ast.CallExpr, flaggedVars map[string]struct{}) (ast.Node, bool) {
	if len(call.Args) < 2 {
		return nil, false
	}

	funSel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || funSel.Sel == nil || funSel.Sel.Name != "JSON" {
		return nil, false
	}

	switch arg := call.Args[1].(type) {
	case *ast.CompositeLit:
		if !isStringMapType(arg.Type) {
			return nil, false
		}
		return arg, true
	case *ast.Ident:
		_, ok := flaggedVars[arg.Name]
		if !ok {
			return nil, false
		}
		return arg, true
	default:
		return nil, false
	}
}

func TestDisallowedSecondArgFromJSONCall(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		source    string
		wantMatch bool
	}{
		{
			name: "matches direct data map in JSON call",
			source: `package api
type ctx struct{}
func (ctx) JSON(code int, body any) error { return nil }
func f(c ctx) error {
  return c.JSON(200, map[string]any{"data": "x"})
}`,
			wantMatch: true,
		},
		{
			name: "matches direct non-data map in JSON call",
			source: `package api
type ctx struct{}
func (ctx) JSON(code int, body any) error { return nil }
func f(c ctx) error {
  return c.JSON(200, map[string]int{"count": 1})
}`,
			wantMatch: true,
		},
		{
			name: "does not match non JSON map literal",
			source: `package api
func f() {
  _ = map[string]any{"data": "x"}
}`,
			wantMatch: false,
		},
		{
			name: "matches JSON call with data envelope via local var",
			source: `package api
type ctx struct{}
func (ctx) JSON(code int, body any) error { return nil }
func f(c ctx) error {
  body := map[string]any{"data": "x"}
  return c.JSON(200, body)
}`,
			wantMatch: true,
		},
		{
			name: "matches map with string values",
			source: `package api
type ctx struct{}
func (ctx) JSON(code int, body any) error { return nil }
func f(c ctx) error {
  return c.JSON(200, map[string]string{"data": "x"})
}`,
			wantMatch: true,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "matcher_test.go", tc.source, 0)
			if err != nil {
				t.Fatalf("ParseFile(): %v", err)
			}

			matched := false
			ast.Inspect(file, func(node ast.Node) bool {
				body, ok := node.(*ast.BlockStmt)
				if !ok {
					return true
				}
				if len(findJSONDataEnvelopeOffendersInBody(fset, "matcher_test.go", body)) > 0 {
					matched = true
				}
				return false
			})

			if matched != tc.wantMatch {
				t.Fatalf("matched = %v, want %v", matched, tc.wantMatch)
			}
		})
	}
}

func isStringMapType(expr ast.Expr) bool {
	m, ok := expr.(*ast.MapType)
	if !ok {
		return false
	}

	keyIdent, ok := m.Key.(*ast.Ident)
	if !ok || keyIdent.Name != "string" {
		return false
	}

	return true
}

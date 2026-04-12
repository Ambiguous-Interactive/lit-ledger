package api

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestRuntimeGoDisallowsPointerFormatVerb(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	targetDirs := []string{
		filepath.Join(repoRoot, "internal"),
		filepath.Join(repoRoot, "cmd"),
	}

	files := runtimeGoFiles(t, targetDirs)
	if len(files) == 0 {
		t.Fatal("no runtime Go files found for pointer-format contract")
	}

	var violations []string

	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}

		constStrings := collectStringConsts(fileAST)
		violations = append(violations, pointerFormatViolations(path, fileAST, fset, constStrings)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("pointer-format contract violations:\n%s", strings.Join(violations, "\n"))
	}
}

func pointerFormatViolations(path string, fileAST *ast.File, fset *token.FileSet, constStrings map[string]string) []string {
	var violations []string

	ast.Inspect(fileAST, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}

		if !isFmtStringBuilderCall(call) {
			return true
		}

		if len(call.Args) == 0 {
			return true
		}

		format, resolved := resolveStringExpr(call.Args[0], constStrings)
		if !resolved {
			return true
		}

		if containsPointerFormatVerb(format) {
			pos := fset.Position(call.Pos())
			violations = append(violations, fmt.Sprintf("%s:%d: pointer verb %%p is disallowed in fmt.Sprintf/fmt.Errorf runtime format strings", path, pos.Line))
		}

		return true
	})

	return violations
}

func containsPointerFormatVerb(format string) bool {
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}

		if i+1 < len(format) && format[i+1] == '%' {
			i++
			continue
		}

		for j := i + 1; j < len(format); j++ {
			c := format[j]
			if c == '%' {
				break
			}
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
				if c == 'p' {
					return true
				}
				i = j
				break
			}
		}
	}

	return false
}

func runtimeGoFiles(t *testing.T, roots []string) []string {
	t.Helper()

	var files []string

	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			files = append(files, path)
			return nil
		})
		if err != nil {
			t.Fatalf("filepath.WalkDir(%q): %v", root, err)
		}
	}

	sort.Strings(files)
	return files
}

func isFmtStringBuilderCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "fmt" {
		return false
	}

	switch sel.Sel.Name {
	case "Sprintf", "Errorf":
		return true
	default:
		return false
	}
}

func collectStringConsts(fileAST *ast.File) map[string]string {
	consts := make(map[string]string)

	for _, decl := range fileAST.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}

		for _, spec := range gen.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok || len(valueSpec.Values) == 0 {
				continue
			}

			for idx, name := range valueSpec.Names {
				valueIndex := idx
				if valueIndex >= len(valueSpec.Values) {
					valueIndex = len(valueSpec.Values) - 1
				}

				if valueIndex < 0 {
					continue
				}

				if resolved, ok := resolveStringExpr(valueSpec.Values[valueIndex], consts); ok {
					consts[name.Name] = resolved
				}
			}
		}
	}

	return consts
}

func resolveStringExpr(expr ast.Expr, consts map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		unquoted, err := strconv.Unquote(e.Value)
		if err != nil {
			return "", false
		}
		return unquoted, true
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, ok := resolveStringExpr(e.X, consts)
		if !ok {
			return "", false
		}
		right, ok := resolveStringExpr(e.Y, consts)
		if !ok {
			return "", false
		}
		return left + right, true
	case *ast.ParenExpr:
		return resolveStringExpr(e.X, consts)
	case *ast.Ident:
		value, ok := consts[e.Name]
		if !ok {
			return "", false
		}
		return value, true
	default:
		return "", false
	}
}

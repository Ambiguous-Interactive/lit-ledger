package main

import (
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestMainAppliesGlobalBodyLimit(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	mainPath := filepath.Join(filepath.Dir(thisFile), "main.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, mainPath, nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", mainPath, err)
	}

	const expectedBodyLimitConst = "defaultBodyLimitBytes"
	const expectedBodyLimitBytes = 1 * 1024 * 1024
	var found bool

	runFunc := findFunctionByName(file, "run")
	if runFunc == nil || runFunc.Body == nil {
		t.Fatal("run() function must exist")
	}

	ast.Inspect(runFunc.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if !ok || ident.Name != "applyBodyLimitMiddleware" || len(call.Args) != 1 {
			return true
		}
		found = true
		return false
	})

	if got, ok := findConstIntValue(fset, file, expectedBodyLimitConst); !ok || got != expectedBodyLimitBytes {
		t.Fatalf("%s must be defined as %d bytes", expectedBodyLimitConst, expectedBodyLimitBytes)
	}

	if !found {
		t.Fatal("run() must apply body-limit middleware via applyBodyLimitMiddleware")
	}
}

func TestHealthRouteUsesItemResponseEnvelope(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	mainPath := filepath.Join(filepath.Dir(thisFile), "main.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, mainPath, nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", mainPath, err)
	}
	typeInfo := buildTypeInfo(fset, file)

	foundHealthRoute := false
	usesReadinessHandler := false
	apiImportAliases, _ := collectImportAliases(file, "github.com/Ambiguous-Interactive/lit-ledger/internal/api")

	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "GET" || len(call.Args) < 2 {
			return true
		}

		route, ok := stringExprValue(call.Args[0], typeInfo)
		if !ok || route != "/api/health" {
			return true
		}
		foundHealthRoute = true

		// The readiness handler owns the ItemResponse envelope (pinned to
		// exact JSON bodies by internal/api health handler tests), so the
		// route must be wired to api.NewHealthHandler(...).Health rather
		// than an ad-hoc closure whose body the envelope contract cannot
		// see.
		usesReadinessHandler = healthRouteUsesReadinessHandler(call.Args[1], apiImportAliases)
		return false
	})

	if !foundHealthRoute {
		t.Fatal("/api/health route must be registered")
	}
	if !usesReadinessHandler {
		t.Fatal("/api/health must be wired to api.NewHealthHandler(...).Health, whose ItemResponse envelope (ok / 503 unavailable) is pinned by the internal/api handler tests")
	}
}

// healthRouteUsesReadinessHandler reports whether expr is the method value
// api.NewHealthHandler(<ping>).Health.
func healthRouteUsesReadinessHandler(expr ast.Expr, apiAliases map[string]bool) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Health" {
		return false
	}
	constructor, ok := sel.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	constructorSel, ok := constructor.Fun.(*ast.SelectorExpr)
	if !ok || constructorSel.Sel == nil || constructorSel.Sel.Name != "NewHealthHandler" {
		return false
	}
	pkg, ok := constructorSel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return apiAliases[pkg.Name]
}

func collectImportAliases(file *ast.File, importPath string) (map[string]bool, bool) {
	aliases := map[string]bool{}
	hasDotImport := false

	for _, imp := range file.Imports {
		path, ok := stringExprValue(imp.Path, nil)
		if !ok || path != importPath {
			continue
		}

		if imp.Name == nil {
			aliases[defaultImportName(importPath)] = true
			continue
		}

		switch imp.Name.Name {
		case ".":
			hasDotImport = true
		case "_":
			// Ignore blank imports for alias matching.
		default:
			aliases[imp.Name.Name] = true
		}
	}

	return aliases, hasDotImport
}

func buildTypeInfo(fset *token.FileSet, file *ast.File) *types.Info {
	if fset == nil || file == nil {
		return nil
	}

	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
	}

	cfg := &types.Config{
		Importer: importer.Default(),
		Error:    func(error) {},
	}

	_, _ = cfg.Check(file.Name.Name, fset, []*ast.File{file}, info)
	return info
}

func defaultImportName(importPath string) string {
	parts := strings.Split(importPath, "/")
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

func unwrapParenExpr(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

func findFunctionByName(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name != nil && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

func findConstIntValue(fset *token.FileSet, file *ast.File, constName string) (int64, bool) {
	if fset == nil || file == nil {
		return 0, false
	}

	cfg := &types.Config{
		Importer: importer.Default(),
		Error:    func(error) {},
	}

	pkg, _ := cfg.Check(file.Name.Name, fset, []*ast.File{file}, nil)
	if pkg == nil {
		return 0, false
	}

	obj := pkg.Scope().Lookup(constName)
	constObj, ok := obj.(*types.Const)
	if !ok {
		return 0, false
	}

	value := constObj.Val()
	if value == nil || value.Kind() != constant.Int {
		return 0, false
	}

	parsed, exact := constant.Int64Val(value)
	if !exact {
		return 0, false
	}

	return parsed, true
}

func stringExprValue(expr ast.Expr, typeInfo *types.Info) (string, bool) {
	if typeInfo != nil {
		expr = unwrapParenExpr(expr)
		if tv, ok := typeInfo.Types[expr]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
			return constant.StringVal(tv.Value), true
		}
	}

	lit, ok := unwrapParenExpr(expr).(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return value, true
}

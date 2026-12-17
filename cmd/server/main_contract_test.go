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
	usesItemResponse := false
	apiImportAliases, hasDotAPIImport := collectImportAliases(file, "github.com/Ambiguous-Interactive/lit-ledger/internal/api")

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

		handlerBody, ok := findRouteHandlerBody(file, call.Args[1:])
		if !ok || handlerBody == nil {
			return false
		}

		usesItemResponse = functionReturnsJSONItemResponse(handlerBody, typeInfo, apiImportAliases, hasDotAPIImport)
		return false
	})

	if !foundHealthRoute {
		t.Fatal("/api/health route must be registered")
	}
	if !usesItemResponse {
		t.Fatal("/api/health handler must return c.JSON with api.ItemResponse payload")
	}
}

func functionReturnsJSONItemResponse(body *ast.BlockStmt, typeInfo *types.Info, apiImportAliases map[string]bool, hasDotAPIImport bool) bool {
	found := false

	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "JSON" {
			return true
		}

		if jsonPayloadIsAPIItemResponse(call.Args[1], typeInfo, apiImportAliases, hasDotAPIImport) {
			found = true
			return false
		}

		return true
	})

	return found
}

func jsonPayloadIsAPIItemResponse(expr ast.Expr, typeInfo *types.Info, apiImportAliases map[string]bool, hasDotAPIImport bool) bool {
	expr = unwrapParenExpr(expr)

	if typeInfo != nil {
		if tv, ok := typeInfo.Types[expr]; ok && typeIsAPIItemResponse(tv.Type) {
			return true
		}
	}

	payload, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}

	index, ok := unwrapParenExpr(payload.Type).(*ast.IndexExpr)
	if !ok {
		return false
	}

	return isAPIItemResponseType(index.X, apiImportAliases, hasDotAPIImport)
}

func typeIsAPIItemResponse(t types.Type) bool {
	if t == nil {
		return false
	}

	if ptr, ok := t.(*types.Pointer); ok {
		return typeIsAPIItemResponse(ptr.Elem())
	}

	named, ok := t.(*types.Named)
	if !ok {
		return false
	}

	obj := named.Obj()
	if obj == nil || obj.Pkg() == nil {
		return false
	}

	return obj.Name() == "ItemResponse" && obj.Pkg().Path() == "github.com/Ambiguous-Interactive/lit-ledger/internal/api"
}

func isAPIItemResponseType(expr ast.Expr, apiImportAliases map[string]bool, hasDotAPIImport bool) bool {
	expr = unwrapParenExpr(expr)

	if sel, ok := expr.(*ast.SelectorExpr); ok {
		pkgIdent, ok := sel.X.(*ast.Ident)
		if !ok || sel.Sel == nil {
			return false
		}
		return sel.Sel.Name == "ItemResponse" && apiImportAliases[pkgIdent.Name]
	}

	if hasDotAPIImport {
		if ident, ok := expr.(*ast.Ident); ok {
			return ident.Name == "ItemResponse"
		}
	}

	return false
}

func findRouteHandlerBody(file *ast.File, args []ast.Expr) (*ast.BlockStmt, bool) {
	for i := len(args) - 1; i >= 0; i-- {
		arg := unwrapParenExpr(args[i])

		handler, ok := arg.(*ast.FuncLit)
		if ok && handler.Body != nil {
			return handler.Body, true
		}

		handlerName, ok := arg.(*ast.Ident)
		if !ok {
			continue
		}

		handlerDecl := findFunctionByName(file, handlerName.Name)
		if handlerDecl != nil && handlerDecl.Body != nil {
			return handlerDecl.Body, true
		}
	}
	return nil, false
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

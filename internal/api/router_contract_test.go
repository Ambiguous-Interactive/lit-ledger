package api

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

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestImportRoutesAreRegistered(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	routerPath := filepath.Join(filepath.Dir(thisFile), "router.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, routerPath, nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", routerPath, err)
	}
	typeInfo := buildTypeInfo(fset, file)

	registerRoutes := findFunctionByName(file, "RegisterRoutes")
	if registerRoutes == nil || registerRoutes.Body == nil {
		t.Fatal("RegisterRoutes function must exist")
	}

	registered := map[string]bool{}
	wantedRoutes := map[string]bool{
		"/api/import/csv":          false,
		"/api/import/librarything": false,
		"/api/import/json":         false,
	}
	groupPrefixes := map[string]string{}
	rootReceivers := collectRootReceiverNames(registerRoutes)

	ast.Inspect(registerRoutes.Body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			// Skip nested handlers/closures so only top-level route wiring is analyzed.
			return false
		}

		recordGroupPrefixAssignments(node, groupPrefixes, rootReceivers, typeInfo)

		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}

		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Name != "POST" || len(call.Args) == 0 {
			return true
		}

		prefix, ok := routeReceiverPrefix(sel.X, groupPrefixes, rootReceivers, typeInfo)
		if !ok {
			return true
		}

		route, ok := stringExprValue(call.Args[0], typeInfo)
		if !ok {
			return true
		}

		fullRoute := joinRoutePath(prefix, route)
		if _, wanted := wantedRoutes[route]; wanted {
			registered[route] = true
		}
		if _, wanted := wantedRoutes[fullRoute]; wanted {
			registered[fullRoute] = true
		}

		return true
	})

	for route := range wantedRoutes {
		if !registered[route] {
			t.Fatalf("route %q must be registered in RegisterRoutes", route)
		}
	}
}

func TestRegisterRoutesCommonOptionsThreadLogger(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	routerPath := filepath.Join(filepath.Dir(thisFile), "router.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, routerPath, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", routerPath, err)
	}
	registerRoutes := findFunctionByName(file, "RegisterRoutes")
	if registerRoutes == nil || registerRoutes.Body == nil {
		t.Fatal("RegisterRoutes function must exist")
	}
	servicesNames, _, servicesImported := testutil.ImportLocalNames(file, "github.com/Ambiguous-Interactive/lit-ledger/internal/services")
	if !servicesImported {
		t.Fatal("router.go must import internal/services")
	}

	found := false
	ast.Inspect(registerRoutes.Body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		assign, ok := node.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		ident, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || ident.Name != "commonOpts" {
			return true
		}
		lit, ok := assign.Rhs[0].(*ast.CompositeLit)
		if !ok {
			return true
		}
		for _, elt := range lit.Elts {
			call, ok := elt.(*ast.CallExpr)
			if !ok {
				continue
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != "WithLogger" {
				continue
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				continue
			}
			if _, bound := servicesNames[pkg.Name]; bound {
				if len(call.Args) != 1 {
					continue
				}
				arg, ok := call.Args[0].(*ast.Ident)
				if !ok || arg.Name != "routerLogger" {
					continue
				}
				found = true
				return false
			}
		}
		return true
	})
	if !found {
		t.Fatal("RegisterRoutes commonOpts must include services.WithLogger(routerLogger) so option-aware services use the configured logger")
	}
}

func TestRegisterRoutesDepsHandlerThreadsLogger(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	routerPath := filepath.Join(filepath.Dir(thisFile), "router.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, routerPath, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", routerPath, err)
	}
	registerRoutes := findFunctionByName(file, "RegisterRoutes")
	if registerRoutes == nil || registerRoutes.Body == nil {
		t.Fatal("RegisterRoutes function must exist")
	}

	found := false
	ast.Inspect(registerRoutes.Body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		assign, ok := node.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		ident, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || ident.Name != "depsHandler" {
			return true
		}
		if selectorChainCalls(assign.Rhs[0], "WithLogger", "routerLogger") {
			found = true
			return false
		}
		return true
	})
	if !found {
		t.Fatal("RegisterRoutes depsHandler must call WithLogger(routerLogger) so dep restart diagnostics use the configured logger")
	}
}

func TestRegisterRoutesWiresMembershipAwareBookServices(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	routerPath := filepath.Join(filepath.Dir(thisFile), "router.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, routerPath, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", routerPath, err)
	}
	registerRoutes := findFunctionByName(file, "RegisterRoutes")
	if registerRoutes == nil || registerRoutes.Body == nil {
		t.Fatal("RegisterRoutes function must exist")
	}

	requiredBookServiceAssignments := map[string]bool{
		"bookSvc": false,
		"loanSvc": false,
	}
	requiredBookServiceHandlers := map[string]bool{
		"loans":           false,
		"metadataHandler": false,
		"overlapHandler":  false,
		"recHandler":      false,
		"engineHandler":   false,
		"feedHandler":     false,
	}

	ast.Inspect(registerRoutes.Body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		assign, ok := node.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != len(assign.Rhs) {
			return true
		}
		for i, lhs := range assign.Lhs {
			ident, ok := lhs.(*ast.Ident)
			if !ok {
				continue
			}
			rhs := assign.Rhs[i]
			switch ident.Name {
			case "bookSvc":
				requiredBookServiceAssignments["bookSvc"] =
					callTreeContainsSelector(rhs, "NewBookService") &&
						selectorChainCalls(rhs, "WithLibraryMemberships", "libraryMembershipRepo")
			case "loanSvc":
				requiredBookServiceAssignments["loanSvc"] =
					callTreeContainsSelector(rhs, "NewLoanService") &&
						selectorChainCalls(rhs, "WithBookService", "bookSvc")
			default:
				if _, required := requiredBookServiceHandlers[ident.Name]; required {
					requiredBookServiceHandlers[ident.Name] = selectorChainCalls(rhs, "WithBookService", "bookSvc")
				}
			}
		}
		return true
	})

	var missing []string
	for name, found := range requiredBookServiceAssignments {
		if !found {
			missing = append(missing, name)
		}
	}
	for name, found := range requiredBookServiceHandlers {
		if !found {
			missing = append(missing, name+".WithBookService(bookSvc)")
		}
	}
	if len(missing) > 0 {
		t.Fatalf("RegisterRoutes must keep membership-aware book/loan service wiring: missing %s", strings.Join(missing, ", "))
	}
}

func selectorChainCalls(expr ast.Expr, methodName, singleIdentArg string) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return false
	}
	if sel.Sel.Name == methodName {
		if len(call.Args) != 1 {
			return false
		}
		arg, ok := call.Args[0].(*ast.Ident)
		return ok && arg.Name == singleIdentArg
	}
	return selectorChainCalls(sel.X, methodName, singleIdentArg)
}

func callTreeContainsSelector(expr ast.Expr, selectorName string) bool {
	switch n := unwrapParenExpr(expr).(type) {
	case *ast.CallExpr:
		if callTreeContainsSelector(n.Fun, selectorName) {
			return true
		}
		for _, arg := range n.Args {
			if callTreeContainsSelector(arg, selectorName) {
				return true
			}
		}
	case *ast.SelectorExpr:
		if n.Sel != nil && n.Sel.Name == selectorName {
			return true
		}
		return callTreeContainsSelector(n.X, selectorName)
	case *ast.Ident:
		return n.Name == selectorName
	}
	return false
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

func findFunctionByName(file *ast.File, name string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name != nil && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

func collectRootReceiverNames(fn *ast.FuncDecl) map[string]bool {
	roots := map[string]bool{}
	if fn == nil || fn.Type == nil || fn.Type.Params == nil {
		return roots
	}

	for _, param := range fn.Type.Params.List {
		if param == nil || !isEchoType(param.Type) {
			continue
		}
		for _, name := range param.Names {
			if name != nil {
				roots[name.Name] = true
			}
		}
	}

	return roots
}

func isEchoType(expr ast.Expr) bool {
	expr = unwrapParenExpr(expr)
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = unwrapParenExpr(star.X)
	}

	switch n := expr.(type) {
	case *ast.Ident:
		return n.Name == "Echo"
	case *ast.SelectorExpr:
		return n.Sel != nil && n.Sel.Name == "Echo"
	default:
		return false
	}
}

func recordGroupPrefixAssignments(node ast.Node, groupPrefixes map[string]string, rootReceivers map[string]bool, typeInfo *types.Info) {
	switch n := node.(type) {
	case *ast.AssignStmt:
		for i, lhs := range n.Lhs {
			ident, ok := lhs.(*ast.Ident)
			if !ok || i >= len(n.Rhs) {
				continue
			}
			if prefix, ok := groupPrefixFromExpr(n.Rhs[i], groupPrefixes, rootReceivers, typeInfo); ok {
				groupPrefixes[ident.Name] = prefix
			}
		}
	case *ast.ValueSpec:
		for i, name := range n.Names {
			if name == nil || i >= len(n.Values) {
				continue
			}
			if prefix, ok := groupPrefixFromExpr(n.Values[i], groupPrefixes, rootReceivers, typeInfo); ok {
				groupPrefixes[name.Name] = prefix
			}
		}
	}
}

func routeReceiverPrefix(expr ast.Expr, groupPrefixes map[string]string, rootReceivers map[string]bool, typeInfo *types.Info) (string, bool) {
	expr = unwrapParenExpr(expr)

	switch n := expr.(type) {
	case *ast.Ident:
		if rootReceivers[n.Name] {
			return "", true
		}
		prefix, ok := groupPrefixes[n.Name]
		return prefix, ok
	case *ast.CallExpr:
		return groupPrefixFromExpr(n, groupPrefixes, rootReceivers, typeInfo)
	default:
		return "", false
	}
}

func groupPrefixFromExpr(expr ast.Expr, groupPrefixes map[string]string, rootReceivers map[string]bool, typeInfo *types.Info) (string, bool) {
	call, ok := unwrapParenExpr(expr).(*ast.CallExpr)
	if !ok {
		return "", false
	}

	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Group" || len(call.Args) == 0 {
		return "", false
	}

	basePrefix, ok := routeReceiverPrefix(sel.X, groupPrefixes, rootReceivers, typeInfo)
	if !ok {
		return "", false
	}

	segment, ok := stringExprValue(call.Args[0], typeInfo)
	if !ok {
		return "", false
	}

	return joinRoutePath(basePrefix, segment), true
}

func joinRoutePath(prefix, route string) string {
	prefix = normalizeRoutePath(prefix)
	route = normalizeRoutePath(route)

	if prefix == "" {
		return route
	}
	if route == "" {
		return prefix
	}

	prefix = strings.TrimSuffix(prefix, "/")
	return prefix + route
}

func normalizeRoutePath(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "/") {
		return path
	}
	return "/" + path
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

func unwrapParenExpr(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

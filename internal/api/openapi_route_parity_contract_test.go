package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

type openAPIContract struct {
	Paths map[string]map[string]any `yaml:"paths"`
}

type routeContractKey struct {
	Method string
	Path   string
}

var openAPIPathParamPattern = regexp.MustCompile(`\{([^}/]+)\}`)

func TestDocumentedOpenAPIRoutesAreRegistered(t *testing.T) {
	t.Parallel()

	repoRoot := repositoryRoot(t)
	wanted := openAPIRoutes(t, filepath.Join(repoRoot, "docs", "openapi.yaml"))
	registered := map[routeContractKey]struct{}{}

	for key := range routesFromFunction(t, filepath.Join(repoRoot, "internal", "api", "router.go"), "RegisterRoutes") {
		registered[key] = struct{}{}
	}
	for key := range routesFromFunction(t, filepath.Join(repoRoot, "cmd", "server", "main.go"), "run") {
		registered[key] = struct{}{}
	}

	var missing []string
	for _, key := range wanted {
		if _, ok := registered[key]; !ok {
			missing = append(missing, key.Method+" "+key.Path)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("documented OpenAPI routes must be registered in cmd/server/main.go or api.RegisterRoutes; missing: %s", strings.Join(missing, ", "))
	}
}

func repositoryRoot(tb testing.TB) string {
	tb.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		tb.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
}

func openAPIRoutes(tb testing.TB, path string) []routeContractKey {
	tb.Helper()

	var doc openAPIContract
	source, err := os.ReadFile(path)
	if err != nil {
		tb.Fatalf("read %s: %v", path, err)
	}
	if err := yaml.Unmarshal(source, &doc); err != nil {
		tb.Fatalf("parse %s: %v", path, err)
	}

	methods := validHTTPMethods()
	routes := make([]routeContractKey, 0)
	for routePath, pathItem := range doc.Paths {
		if !strings.HasPrefix(routePath, "/api/") {
			continue
		}
		for method := range pathItem {
			upper := strings.ToUpper(method)
			if _, ok := methods[upper]; !ok {
				continue
			}
			routes = append(routes, routeContractKey{
				Method: upper,
				Path:   openAPIPathParamPattern.ReplaceAllString(routePath, `:$1`),
			})
		}
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path == routes[j].Path {
			return routes[i].Method < routes[j].Method
		}
		return routes[i].Path < routes[j].Path
	})
	return routes
}

func routesFromFunction(tb testing.TB, sourcePath, functionName string) map[routeContractKey]struct{} {
	tb.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, sourcePath, nil, 0)
	if err != nil {
		tb.Fatalf("ParseFile(%q): %v", sourcePath, err)
	}
	typeInfo := buildTypeInfo(fset, file)

	fn := findFunctionByName(file, functionName)
	if fn == nil || fn.Body == nil {
		tb.Fatalf("%s must exist in %s", functionName, sourcePath)
	}

	echoNames := echoLocalNames(file)
	groupPrefixes := map[string]string{}
	rootReceivers := collectRootReceiverNames(fn)
	registered := map[routeContractKey]struct{}{}
	methods := validHTTPMethods()

	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}

		recordEchoNewAssignments(node, rootReceivers, echoNames)
		recordGroupPrefixAssignments(node, groupPrefixes, rootReceivers, typeInfo)

		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil {
			return true
		}
		method := sel.Sel.Name
		if _, ok := methods[method]; !ok {
			return true
		}
		prefix, ok := routeReceiverPrefix(sel.X, groupPrefixes, rootReceivers, typeInfo)
		if !ok {
			return true
		}
		routePath, ok := stringExprValue(call.Args[0], typeInfo)
		if !ok {
			return true
		}
		registered[routeContractKey{Method: method, Path: joinRoutePath(prefix, routePath)}] = struct{}{}
		return true
	})

	return registered
}

func recordEchoNewAssignments(node ast.Node, rootReceivers map[string]bool, echoNames map[string]struct{}) {
	switch n := node.(type) {
	case *ast.AssignStmt:
		for i, lhs := range n.Lhs {
			ident, ok := lhs.(*ast.Ident)
			if !ok || i >= len(n.Rhs) {
				continue
			}
			if isEchoNewCall(n.Rhs[i], echoNames) {
				rootReceivers[ident.Name] = true
			}
		}
	case *ast.ValueSpec:
		for i, name := range n.Names {
			if name == nil || i >= len(n.Values) {
				continue
			}
			if isEchoNewCall(n.Values[i], echoNames) {
				rootReceivers[name.Name] = true
			}
		}
	}
}

func isEchoNewCall(expr ast.Expr, echoNames map[string]struct{}) bool {
	call, ok := unwrapParenExpr(expr).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "New" {
		return false
	}
	pkg, ok := unwrapParenExpr(sel.X).(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = echoNames[pkg.Name]
	return ok
}

func echoLocalNames(file *ast.File) map[string]struct{} {
	names := map[string]struct{}{}
	if file == nil {
		return names
	}
	for _, imp := range file.Imports {
		if imp == nil || imp.Path == nil {
			continue
		}
		unquoted, err := strconv.Unquote(imp.Path.Value)
		if err != nil || unquoted != "github.com/labstack/echo/v5" {
			continue
		}
		if imp.Name == nil {
			names["echo"] = struct{}{}
			continue
		}
		if imp.Name.Name != "_" && imp.Name.Name != "." {
			names[imp.Name.Name] = struct{}{}
		}
	}
	return names
}

func validHTTPMethods() map[string]struct{} {
	return map[string]struct{}{
		http.MethodDelete:  {},
		http.MethodGet:     {},
		http.MethodHead:    {},
		http.MethodOptions: {},
		http.MethodPatch:   {},
		http.MethodPost:    {},
		http.MethodPut:     {},
	}
}

package api

import (
	"fmt"
	"go/ast"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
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
	registered := registeredServerRoutes(t, repoRoot)

	var missing []string
	for _, key := range openAPIRoutes(t, filepath.Join(repoRoot, "docs", "openapi.yaml")) {
		if _, ok := registered[key]; !ok {
			missing = append(missing, formatRouteContractKey(key))
		}
	}
	if len(missing) > 0 {
		t.Fatalf("documented OpenAPI routes must be registered in cmd/server/main.go or api.RegisterRoutes; missing: %s", strings.Join(missing, ", "))
	}
}

// TestRegisteredAPIRoutesAreDocumented fails when a registered /api/* route
// has no docs/openapi.yaml operation. Routes that predate this contract sit in
// a shrink-only allowlist. OPDS and KOSync routes live under /opds and are
// documented in docs/opds.md.
func TestRegisteredAPIRoutesAreDocumented(t *testing.T) {
	t.Parallel()

	repoRoot := repositoryRoot(t)
	registered := registeredServerRoutes(t, repoRoot)
	documented := map[routeContractKey]struct{}{}
	for _, key := range openAPIRoutes(t, filepath.Join(repoRoot, "docs", "openapi.yaml")) {
		documented[key] = struct{}{}
	}
	allowlistPath := filepath.Join(repoRoot, filepath.FromSlash(undocumentedAPIRoutesAllowlist))
	allowlisted := loadUndocumentedAPIRouteAllowlist(t, allowlistPath)

	drift := compareUndocumentedAPIRoutes(registered, documented, allowlisted)
	if len(drift.Undocumented) > 0 {
		t.Errorf("registered /api routes without a docs/openapi.yaml operation (%d): %s\n"+
			"Document each route in docs/openapi.yaml. %s only shrinks; never add a route to it.",
			len(drift.Undocumented), strings.Join(drift.Undocumented, ", "), undocumentedAPIRoutesAllowlist)
	}
	if len(drift.NowDocumented) > 0 {
		t.Errorf("%s lists routes docs/openapi.yaml now documents (%d); delete their lines and lower \"# Count:\": %s",
			undocumentedAPIRoutesAllowlist, len(drift.NowDocumented), strings.Join(drift.NowDocumented, ", "))
	}
	if len(drift.Unregistered) > 0 {
		t.Errorf("%s lists routes the server no longer registers (%d); delete their lines and lower \"# Count:\": %s",
			undocumentedAPIRoutesAllowlist, len(drift.Unregistered), strings.Join(drift.Unregistered, ", "))
	}

	t.Logf("%s allowlists %d undocumented /api routes", undocumentedAPIRoutesAllowlist, len(allowlisted))
}

// undocumentedAPIRoutesAllowlist is the repository-relative path of the
// shrink-only list of registered /api routes that docs/openapi.yaml does not
// document yet.
const undocumentedAPIRoutesAllowlist = "internal/api/testdata/openapi-undocumented-routes.txt"

var undocumentedAPIRouteCountPattern = regexp.MustCompile(`^# Count: (0|[1-9][0-9]*)$`)

// undocumentedAPIRouteDrift lists sorted "METHOD /path" routes that break the
// OpenAPI coverage contract.
type undocumentedAPIRouteDrift struct {
	// Undocumented routes are registered under /api/ with no OpenAPI
	// operation and no allowlist entry.
	Undocumented []string
	// NowDocumented routes are allowlisted although the spec documents them.
	NowDocumented []string
	// Unregistered routes are allowlisted although the server no longer
	// registers them.
	Unregistered []string
}

func compareUndocumentedAPIRoutes(registered, documented, allowlisted map[routeContractKey]struct{}) undocumentedAPIRouteDrift {
	var drift undocumentedAPIRouteDrift
	for key := range registered {
		if !isAPIRoutePath(key.Path) {
			continue
		}
		_, isDocumented := documented[key]
		_, isAllowlisted := allowlisted[key]
		if !isDocumented && !isAllowlisted {
			drift.Undocumented = append(drift.Undocumented, formatRouteContractKey(key))
		}
	}
	for key := range allowlisted {
		if _, ok := documented[key]; ok {
			drift.NowDocumented = append(drift.NowDocumented, formatRouteContractKey(key))
		}
		if _, ok := registered[key]; !ok {
			drift.Unregistered = append(drift.Unregistered, formatRouteContractKey(key))
		}
	}
	sort.Strings(drift.Undocumented)
	sort.Strings(drift.NowDocumented)
	sort.Strings(drift.Unregistered)
	return drift
}

func loadUndocumentedAPIRouteAllowlist(tb testing.TB, path string) map[routeContractKey]struct{} {
	tb.Helper()

	source, err := os.ReadFile(path)
	if err != nil {
		tb.Fatalf("read %s: %v", path, err)
	}
	entries, err := parseUndocumentedAPIRouteAllowlist(string(source))
	if err != nil {
		tb.Fatalf("%s: %v", path, err)
	}
	return entries
}

// parseUndocumentedAPIRouteAllowlist parses "METHOD /api/path" lines sorted by
// path, then method. A "# Count: N" header must equal the number of entries,
// so a net addition shows up as a raised count in review. A PR that swaps one
// line for another keeps the count, so review must also read added lines.
func parseUndocumentedAPIRouteAllowlist(source string) (map[routeContractKey]struct{}, error) {
	methods := validHTTPMethods()
	entries := map[routeContractKey]struct{}{}
	declaredCount := -1
	var previous *routeContractKey
	for index, line := range strings.Split(strings.TrimSuffix(source, "\n"), "\n") {
		lineNumber := index + 1
		if match := undocumentedAPIRouteCountPattern.FindStringSubmatch(line); match != nil {
			if declaredCount >= 0 {
				return nil, fmt.Errorf("line %d: duplicate \"# Count:\" header", lineNumber)
			}
			count, err := strconv.Atoi(match[1])
			if err != nil {
				return nil, fmt.Errorf("line %d: parse count: %w", lineNumber, err)
			}
			declaredCount = count
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0]+" "+fields[1] != line {
			return nil, fmt.Errorf("line %d: want \"METHOD /api/path\", got %q", lineNumber, line)
		}
		key := routeContractKey{Method: fields[0], Path: fields[1]}
		if _, ok := methods[key.Method]; !ok {
			return nil, fmt.Errorf("line %d: unknown HTTP method %q", lineNumber, key.Method)
		}
		if !isAPIRoutePath(key.Path) {
			return nil, fmt.Errorf("line %d: path %q must be /api or start with /api/", lineNumber, key.Path)
		}
		if previous != nil && !routeContractKeyLess(*previous, key) {
			return nil, fmt.Errorf("line %d: %q must sort after %q by path, then method, with no duplicates",
				lineNumber, line, formatRouteContractKey(*previous))
		}
		entries[key] = struct{}{}
		previous = &key
	}

	if declaredCount < 0 {
		return nil, fmt.Errorf("missing \"# Count: N\" header")
	}
	if declaredCount != len(entries) {
		return nil, fmt.Errorf("header says \"# Count: %d\" but lists %d routes", declaredCount, len(entries))
	}
	return entries, nil
}

// registeredServerRoutes returns every route the server registers, through
// the same AST walker the route classification contract uses.
func registeredServerRoutes(t *testing.T, repoRoot string) map[routeContractKey]struct{} {
	t.Helper()

	return registeredRoutesForClassification(t,
		routeWalkTarget{
			SourcePath:   filepath.Join(repoRoot, "internal", "api", "router.go"),
			FunctionName: "RegisterRoutes",
		},
		routeWalkTarget{
			SourcePath:   filepath.Join(repoRoot, "cmd", "server", "main.go"),
			FunctionName: "run",
		},
	)
}

// isAPIRoutePath reports whether a path is in the JSON API's scope: /api
// itself or anything below it.
func isAPIRoutePath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

func routeContractKeyLess(a, b routeContractKey) bool {
	if a.Path == b.Path {
		return a.Method < b.Method
	}
	return a.Path < b.Path
}

func formatRouteContractKey(key routeContractKey) string {
	return key.Method + " " + key.Path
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
		if !isAPIRoutePath(routePath) {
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
		return routeContractKeyLess(routes[i], routes[j])
	})
	return routes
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

func TestCompareUndocumentedAPIRoutes(t *testing.T) {
	t.Parallel()

	route := func(method, path string) routeContractKey {
		return routeContractKey{Method: method, Path: path}
	}
	set := func(keys ...routeContractKey) map[routeContractKey]struct{} {
		out := map[routeContractKey]struct{}{}
		for _, key := range keys {
			out[key] = struct{}{}
		}
		return out
	}
	books := route("GET", "/api/books")
	newRoute := route("POST", "/api/widgets")
	opds := route("GET", "/opds/browse")
	spa := route("GET", "/*")

	tests := []struct {
		name        string
		registered  map[routeContractKey]struct{}
		documented  map[routeContractKey]struct{}
		allowlisted map[routeContractKey]struct{}
		want        undocumentedAPIRouteDrift
	}{
		{
			name:       "documented route passes",
			registered: set(books),
			documented: set(books),
		},
		{
			name:        "allowlisted route passes",
			registered:  set(books),
			allowlisted: set(books),
		},
		{
			name:        "new route without an operation fails",
			registered:  set(books, newRoute),
			allowlisted: set(books),
			want:        undocumentedAPIRouteDrift{Undocumented: []string{"POST /api/widgets"}},
		},
		{
			name:       "same path with another method is a separate route",
			registered: set(books, route("DELETE", "/api/books")),
			documented: set(books),
			want:       undocumentedAPIRouteDrift{Undocumented: []string{"DELETE /api/books"}},
		},
		{
			name:       "routes outside /api/ are out of scope",
			registered: set(opds, spa),
		},
		{
			name:       "bare /api is in scope",
			registered: set(route("GET", "/api")),
			want:       undocumentedAPIRouteDrift{Undocumented: []string{"GET /api"}},
		},
		{
			name:       "a path that only starts with /api is out of scope",
			registered: set(route("GET", "/apical")),
		},
		{
			name:        "allowlisted route that is now documented fails",
			registered:  set(books),
			documented:  set(books),
			allowlisted: set(books),
			want:        undocumentedAPIRouteDrift{NowDocumented: []string{"GET /api/books"}},
		},
		{
			name:        "allowlisted route that is no longer registered fails",
			registered:  set(books),
			documented:  set(books),
			allowlisted: set(newRoute),
			want:        undocumentedAPIRouteDrift{Unregistered: []string{"POST /api/widgets"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := compareUndocumentedAPIRoutes(tc.registered, tc.documented, tc.allowlisted)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("compareUndocumentedAPIRoutes() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseUndocumentedAPIRouteAllowlist(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		source    string
		wantCount int
		wantError string
	}{
		{
			name:      "sorted by path then method",
			source:    "# header\n#\n# Count: 3\nGET /api/books\nPOST /api/books\nDELETE /api/books/:id\n",
			wantCount: 3,
		},
		{name: "empty list", source: "# Count: 0\n", wantCount: 0},
		{name: "no trailing newline", source: "# Count: 1\nGET /api/books", wantCount: 1},
		{name: "missing count", source: "GET /api/books\n", wantError: `missing "# Count: N" header`},
		{name: "malformed count is not a header", source: "# Count: 01\nGET /api/books\n", wantError: `missing "# Count: N" header`},
		{name: "count too low", source: "# Count: 1\nGET /api/books\nPOST /api/books\n", wantError: `header says "# Count: 1" but lists 2 routes`},
		{name: "count too high", source: "# Count: 3\nGET /api/books\nPOST /api/books\n", wantError: `header says "# Count: 3" but lists 2 routes`},
		{name: "duplicate count", source: "# Count: 0\n# Count: 0\n", wantError: `line 2: duplicate "# Count:" header`},
		{name: "duplicate entry", source: "# Count: 2\nGET /api/books\nGET /api/books\n", wantError: "line 3: \"GET /api/books\" must sort after"},
		{name: "methods out of order", source: "# Count: 2\nPOST /api/books\nGET /api/books\n", wantError: "line 3: \"GET /api/books\" must sort after"},
		{name: "paths out of order", source: "# Count: 2\nGET /api/books/:id\nGET /api/books\n", wantError: "line 3: \"GET /api/books\" must sort after"},
		{name: "lowercase method", source: "# Count: 1\nget /api/books\n", wantError: `line 2: unknown HTTP method "get"`},
		{name: "bare /api", source: "# Count: 1\nGET /api\n", wantCount: 1},
		{name: "path outside /api/", source: "# Count: 1\nGET /opds/browse\n", wantError: `line 2: path "/opds/browse" must be /api or start with /api/`},
		{name: "path that only starts with /api", source: "# Count: 1\nGET /apical\n", wantError: `line 2: path "/apical" must be /api or start with /api/`},
		{name: "extra field", source: "# Count: 1\nGET /api/books extra\n", wantError: `line 2: want "METHOD /api/path"`},
		{name: "double space", source: "# Count: 1\nGET  /api/books\n", wantError: `line 2: want "METHOD /api/path"`},
		{name: "trailing space", source: "# Count: 1\nGET /api/books \n", wantError: `line 2: want "METHOD /api/path"`},
		{name: "carriage return", source: "# Count: 1\r\nGET /api/books\r\n", wantError: `want "METHOD /api/path"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			entries, err := parseUndocumentedAPIRouteAllowlist(tc.source)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("parseUndocumentedAPIRouteAllowlist() error = %v, want it to contain %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseUndocumentedAPIRouteAllowlist() error = %v", err)
			}
			if len(entries) != tc.wantCount {
				t.Fatalf("parseUndocumentedAPIRouteAllowlist() returned %d entries, want %d", len(entries), tc.wantCount)
			}
		})
	}
}

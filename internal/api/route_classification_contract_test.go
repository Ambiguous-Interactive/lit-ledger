package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// routeClassificationFixture mirrors docs/permissions/route-classification.yaml.
type routeClassificationFixture struct {
	Version         int                        `yaml:"version"`
	Classifications []routeClassificationEntry `yaml:"classifications"`
}

type routeClassificationEntry struct {
	Method         string `yaml:"method"`
	Path           string `yaml:"path"`
	Classification string `yaml:"classification"`
	AdminScope     string `yaml:"admin_scope,omitempty"`
	Rationale      string `yaml:"rationale"`
}

// permissionMatrixFixture mirrors docs/permissions/permission-matrix.yaml.
type permissionMatrixFixture struct {
	Version       int                            `yaml:"version"`
	Roles         []permissionMatrixRole         `yaml:"roles"`
	Permissions   []permissionMatrixPermission   `yaml:"permissions"`
	Matrix        map[string][]string            `yaml:"matrix"`
	ContactStates []permissionMatrixContactState `yaml:"contact_states"`
}

type permissionMatrixRole struct {
	ID          string `yaml:"id"`
	Scope       string `yaml:"scope"`
	Description string `yaml:"description"`
}

type permissionMatrixPermission struct {
	ID          string `yaml:"id"`
	Scope       string `yaml:"scope"`
	Description string `yaml:"description"`
}

type permissionMatrixContactState struct {
	ID          string `yaml:"id"`
	Description string `yaml:"description"`
}

var allowedRouteClassifications = map[string]struct{}{
	"public":         {},
	"authenticated":  {},
	"library-scoped": {},
	"opds-scoped":    {},
	"admin-scoped":   {},
	"unsafe-admin":   {},
}

var allowedAdminScopes = map[string]struct{}{
	"":         {},
	"instance": {},
	"library":  {},
}

var allowedRoleScopes = map[string]struct{}{
	"instance": {},
	"library":  {},
	"user":     {},
}

var allowedPermissionScopes = map[string]struct{}{
	"instance": {},
	"library":  {},
	"user":     {},
}

// TestRouteClassificationCoversEveryRegisteredRoute AST-walks
// RegisterRoutes plus cmd/server/main.go::run and asserts the YAML
// fixture is in lockstep with the registered route set. Drift in
// either direction (a route added without classification, or a YAML
// entry pointing at a removed route) fails the test.
func TestRouteClassificationCoversEveryRegisteredRoute(t *testing.T) {
	t.Parallel()

	repoRoot := repositoryRoot(t)
	registered := registeredRoutesForClassification(
		t,
		routeWalkTarget{
			SourcePath:   filepath.Join(repoRoot, "internal", "api", "router.go"),
			FunctionName: "RegisterRoutes",
		},
		routeWalkTarget{
			SourcePath:   filepath.Join(repoRoot, "cmd", "server", "main.go"),
			FunctionName: "run",
		},
	)
	fixture := loadRouteClassificationFixture(t, filepath.Join(repoRoot, "docs", "permissions", "route-classification.yaml"))

	fixtureKeys := map[routeContractKey]routeClassificationEntry{}
	for _, entry := range fixture.Classifications {
		method := strings.ToUpper(strings.TrimSpace(entry.Method))
		path := strings.TrimSpace(entry.Path)
		key := routeContractKey{Method: method, Path: path}
		if _, dup := fixtureKeys[key]; dup {
			t.Fatalf("duplicate fixture entry for %s %s", method, path)
		}
		fixtureKeys[key] = entry
	}

	var missingFromFixture []string
	for key := range registered {
		if _, ok := fixtureKeys[key]; !ok {
			missingFromFixture = append(missingFromFixture, key.Method+" "+key.Path)
		}
	}
	sort.Strings(missingFromFixture)

	var missingFromRouter []string
	for key := range fixtureKeys {
		if _, ok := registered[key]; !ok {
			missingFromRouter = append(missingFromRouter, key.Method+" "+key.Path)
		}
	}
	sort.Strings(missingFromRouter)

	if len(missingFromFixture) > 0 || len(missingFromRouter) > 0 {
		t.Fatalf("route classification drift detected.\nroutes registered but unclassified (%d): %s\nfixture entries with no matching route (%d): %s",
			len(missingFromFixture), strings.Join(missingFromFixture, ", "),
			len(missingFromRouter), strings.Join(missingFromRouter, ", "))
	}

	for key, entry := range fixtureKeys {
		if _, ok := allowedRouteClassifications[entry.Classification]; !ok {
			t.Errorf("%s %s: classification %q is not one of %v", key.Method, key.Path, entry.Classification, sortedMapKeys(allowedRouteClassifications))
		}
		if _, ok := allowedAdminScopes[entry.AdminScope]; !ok {
			t.Errorf("%s %s: admin_scope %q is not one of %v", key.Method, key.Path, entry.AdminScope, sortedMapKeys(allowedAdminScopes))
		}
		if entry.Classification == "admin-scoped" && entry.AdminScope == "" {
			t.Errorf("%s %s: admin-scoped routes must declare admin_scope (instance | library)", key.Method, key.Path)
		}
		if entry.Classification != "admin-scoped" && entry.AdminScope != "" {
			t.Errorf("%s %s: admin_scope %q only meaningful for admin-scoped routes", key.Method, key.Path, entry.AdminScope)
		}
		if strings.TrimSpace(entry.Rationale) == "" {
			t.Errorf("%s %s: rationale must be non-empty", key.Method, key.Path)
		}
	}
}

func TestRouteAuthenticationMiddlewareMatchesClassificationFixture(t *testing.T) {
	t.Parallel()

	repoRoot := repositoryRoot(t)
	fixture := loadRouteClassificationFixture(t, filepath.Join(repoRoot, "docs", "permissions", "route-classification.yaml"))

	for _, entry := range fixture.Classifications {
		entry := entry
		t.Run(entry.Method+" "+entry.Path, func(t *testing.T) {
			requestPath := entry.Path
			if requestPath == "/*" {
				requestPath = "/"
			}
			requiresBearer := routeRequiresBearerSession(entry.Method, entry.Path, requestPath)
			requiresAdminScopedSession := routeRequiresAdminScopedSession(entry.Method, entry.Path, requestPath)
			switch entry.Classification {
			case "public", "unsafe-admin", "opds-scoped":
				if requiresBearer {
					t.Fatalf("%s route requires bearer session, want public/delegated bypass", entry.Classification)
				}
				if entry.Classification == "opds-scoped" && requestPath != "/opds" && !strings.HasPrefix(requestPath, "/opds/") {
					t.Fatalf("OPDS credential routes must be under /opds")
				}
			default:
				if !requiresBearer {
					t.Fatalf("%s route does not require bearer session", entry.Classification)
				}
			}

			if entry.Classification == "admin-scoped" {
				if !requiresAdminScopedSession {
					t.Fatalf("admin-scoped route does not require admin-scoped session")
				}
				return
			}
			if requiresAdminScopedSession {
				t.Fatalf("%s route with admin_scope=%q unexpectedly requires instance admin session", entry.Classification, entry.AdminScope)
			}
		})
	}
}

// TestPermissionMatrixFixtureIsInternallyConsistent loads
// docs/permissions/permission-matrix.yaml and verifies role IDs are
// unique, permission IDs are unique, every role in `matrix` is
// declared in `roles`, every permission listed in `matrix` is declared
// in `permissions`, and every role declared in `roles` has a matrix
// entry (possibly empty).
func TestPermissionMatrixFixtureIsInternallyConsistent(t *testing.T) {
	t.Parallel()

	repoRoot := repositoryRoot(t)
	fixture := loadPermissionMatrixFixture(t, filepath.Join(repoRoot, "docs", "permissions", "permission-matrix.yaml"))

	roleIDs := map[string]struct{}{}
	for _, role := range fixture.Roles {
		id := strings.TrimSpace(role.ID)
		if id == "" {
			t.Errorf("role with empty id detected")
			continue
		}
		if _, dup := roleIDs[id]; dup {
			t.Errorf("duplicate role id %q", id)
		}
		roleIDs[id] = struct{}{}
		if _, ok := allowedRoleScopes[role.Scope]; !ok {
			t.Errorf("role %q: scope %q is not one of %v", id, role.Scope, sortedMapKeys(allowedRoleScopes))
		}
		if strings.TrimSpace(role.Description) == "" {
			t.Errorf("role %q: description must be non-empty", id)
		}
	}

	permissionIDs := map[string]struct{}{}
	for _, perm := range fixture.Permissions {
		id := strings.TrimSpace(perm.ID)
		if id == "" {
			t.Errorf("permission with empty id detected")
			continue
		}
		if _, dup := permissionIDs[id]; dup {
			t.Errorf("duplicate permission id %q", id)
		}
		permissionIDs[id] = struct{}{}
		if _, ok := allowedPermissionScopes[perm.Scope]; !ok {
			t.Errorf("permission %q: scope %q is not one of %v", id, perm.Scope, sortedMapKeys(allowedPermissionScopes))
		}
		if strings.TrimSpace(perm.Description) == "" {
			t.Errorf("permission %q: description must be non-empty", id)
		}
	}

	for role, grants := range fixture.Matrix {
		if _, ok := roleIDs[role]; !ok {
			t.Errorf("matrix references undeclared role %q", role)
		}
		seen := map[string]struct{}{}
		for _, grant := range grants {
			if _, ok := permissionIDs[grant]; !ok {
				t.Errorf("matrix[%q] references undeclared permission %q", role, grant)
			}
			if _, dup := seen[grant]; dup {
				t.Errorf("matrix[%q] lists permission %q more than once", role, grant)
			}
			seen[grant] = struct{}{}
		}
	}

	for role := range roleIDs {
		if _, ok := fixture.Matrix[role]; !ok {
			t.Errorf("matrix missing entry for declared role %q (use [] for revoked-style empty grant)", role)
		}
	}

	// instance_admin must be a superset of every other role's grants:
	// any permission granted anywhere in the matrix must also be granted
	// to instance_admin. Phase 6 middleware relies on this invariant to
	// shortcut the (caller, library) lookup when the caller is an
	// instance_admin.
	instanceAdminSet := map[string]struct{}{}
	for _, perm := range fixture.Matrix["instance_admin"] {
		instanceAdminSet[perm] = struct{}{}
	}
	for role, grants := range fixture.Matrix {
		if role == "instance_admin" {
			continue
		}
		for _, perm := range grants {
			if _, ok := instanceAdminSet[perm]; !ok {
				t.Errorf("permission %q granted to role %q but missing from instance_admin (instance_admin must be a superset of every role)", perm, role)
			}
		}
	}

	contactStateIDs := map[string]struct{}{}
	for _, state := range fixture.ContactStates {
		id := strings.TrimSpace(state.ID)
		if id == "" {
			t.Errorf("contact_state with empty id detected")
			continue
		}
		if _, dup := contactStateIDs[id]; dup {
			t.Errorf("duplicate contact_state id %q", id)
		}
		contactStateIDs[id] = struct{}{}
		if strings.TrimSpace(state.Description) == "" {
			t.Errorf("contact_state %q: description must be non-empty", id)
		}
	}
}

// routeWalkTarget names a function whose body the classification
// walker must scan for route registrations.
type routeWalkTarget struct {
	SourcePath   string
	FunctionName string
}

// registeredRoutesForClassification AST-walks each named function and
// returns every (method, path) tuple registered via either
// e.<METHOD>(path, ...) direct calls or e.Add(method, path, ...) calls
// (including the calibre / mega-backup for-range loop pattern where
// path is a string concatenation against a struct-field loop variable).
//
// The walker honors rule 17 (AST not lexical) and skips nested
// FuncLits so closures cannot accidentally register phantom routes.
// Routes from every target are merged into a single map; collisions
// across targets are allowed and idempotent.
func registeredRoutesForClassification(t *testing.T, targets ...routeWalkTarget) map[routeContractKey]struct{} {
	t.Helper()

	registered := map[routeContractKey]struct{}{}
	for _, target := range targets {
		walkRoutesIntoRegistry(t, target, registered)
	}
	return registered
}

// walkRoutesIntoRegistry parses target.SourcePath, locates
// target.FunctionName, and merges every detected route into out.
func walkRoutesIntoRegistry(t *testing.T, target routeWalkTarget, out map[routeContractKey]struct{}) {
	t.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, target.SourcePath, nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", target.SourcePath, err)
	}
	typeInfo := buildTypeInfo(fset, file)

	fn := findFunctionByName(file, target.FunctionName)
	if fn == nil || fn.Body == nil {
		t.Fatalf("%s function must exist in %s", target.FunctionName, target.SourcePath)
	}

	echoNames := echoLocalNames(file)
	httpNames := httpLocalNames(file)
	groupPrefixes := map[string]string{}
	rootReceivers := collectRootReceiverNames(fn)
	methods := validHTTPMethods()

	// Collect named slice literals so the e.Add range-loop pattern
	// can be expanded. We only care about composite literals of the
	// inline anonymous struct shape used by calibreBackupRoutes
	// (struct{ method string; path string; h echo.HandlerFunc }{...}).
	sliceLiterals := collectStructSliceLiterals(fn)

	// Track range statements as they are entered so the inner e.Add
	// call recognises its loop variable. Use a manual visitor (not
	// ast.Inspect) so push/pop on RangeStmt boundaries is reliable.
	var loopStack []routeLoopFrame

	visitor := &routeWalker{
		t:             t,
		sourcePath:    target.SourcePath,
		functionName:  target.FunctionName,
		echoNames:     echoNames,
		httpNames:     httpNames,
		rootReceivers: rootReceivers,
		groupPrefixes: groupPrefixes,
		typeInfo:      typeInfo,
		methods:       methods,
		sliceLiterals: sliceLiterals,
		loopStack:     &loopStack,
		registered:    out,
	}
	ast.Walk(visitor, fn.Body)
}

// routeLoopFrame captures the loop variable and source slice ident
// for a range statement whose body may register routes via e.Add.
type routeLoopFrame struct {
	valueName string
	sourceVar string
}

// routeWalker is an ast.Visitor that records both e.<METHOD>(path, ...)
// and e.Add(method, path, ...) registrations, expanding the latter
// inside range-loops backed by struct-slice composite literals.
type routeWalker struct {
	t             *testing.T
	sourcePath    string
	functionName  string
	echoNames     map[string]struct{}
	httpNames     map[string]struct{}
	rootReceivers map[string]bool
	groupPrefixes map[string]string
	typeInfo      *types.Info
	methods       map[string]struct{}
	sliceLiterals map[string][]map[string]string
	loopStack     *[]routeLoopFrame
	registered    map[routeContractKey]struct{}
}

func (v *routeWalker) Visit(node ast.Node) ast.Visitor {
	if node == nil {
		// Post-order: pop any loop frame this Visit pushed. The push
		// marker is recorded via the marker visitor below.
		return v
	}
	if _, ok := node.(*ast.FuncLit); ok {
		// Skip nested handler/closure bodies so they cannot register
		// phantom routes.
		return nil
	}

	recordEchoNewAssignments(node, v.rootReceivers, v.echoNames)
	recordGroupPrefixAssignments(node, v.groupPrefixes, v.rootReceivers, v.typeInfo)

	if rs, ok := node.(*ast.RangeStmt); ok {
		frame := routeLoopFrame{}
		if rs.Value != nil {
			if valueIdent, ok := rs.Value.(*ast.Ident); ok {
				frame.valueName = valueIdent.Name
			}
		}
		if sourceIdent, ok := unwrapParenExpr(rs.X).(*ast.Ident); ok {
			frame.sourceVar = sourceIdent.Name
		}
		*v.loopStack = append(*v.loopStack, frame)
		// Return a child visitor that pops the frame when the
		// RangeStmt subtree is fully walked.
		return &routeWalkerLoopExit{parent: v}
	}

	if call, ok := node.(*ast.CallExpr); ok && len(call.Args) > 0 {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel != nil {
			if _, isMethod := v.methods[sel.Sel.Name]; isMethod {
				if prefix, ok := routeReceiverPrefix(sel.X, v.groupPrefixes, v.rootReceivers, v.typeInfo); ok {
					if routePath, ok := stringExprValue(call.Args[0], v.typeInfo); ok {
						v.registered[routeContractKey{Method: sel.Sel.Name, Path: joinRoutePath(prefix, routePath)}] = struct{}{}
					}
				}
			}
			if sel.Sel.Name == "Add" && len(call.Args) >= 2 {
				if prefix, ok := routeReceiverPrefix(sel.X, v.groupPrefixes, v.rootReceivers, v.typeInfo); ok {
					handled := false
					inLoop := len(*v.loopStack) > 0
					if inLoop {
						frame := (*v.loopStack)[len(*v.loopStack)-1]
						if entries, hasEntries := v.sliceLiterals[frame.sourceVar]; hasEntries && frame.valueName != "" {
							expandAddInLoop(call, frame.valueName, entries, prefix, v.httpNames, v.typeInfo, v.registered)
							handled = true
						}
					}
					if !handled {
						if method, methodOK := httpMethodFromExpr(call.Args[0], v.httpNames, v.typeInfo); methodOK {
							if routePath, pathOK := stringExprValue(call.Args[1], v.typeInfo); pathOK {
								v.registered[routeContractKey{Method: method, Path: joinRoutePath(prefix, routePath)}] = struct{}{}
								handled = true
							}
						}
					}
					if !handled && inLoop && v.callReferencesLoopVar(call) {
						// We're inside a range-loop whose source slice we
						// did not resolve, and the e.Add args reference the
						// loop variable's fields. Failing silently would
						// drop every route this loop registers. Surface
						// drift loudly so the walker (or the production
						// pattern that introduced it) gets updated.
						frame := (*v.loopStack)[len(*v.loopStack)-1]
						v.t.Errorf(
							"route_classification_contract_test: AST walker encountered an unhandled range source in %s::%s; expected a known struct-slice literal (see calibreBackupRoutes). The walker must be extended to support the new pattern. (loop value=%q source=%q)",
							v.sourcePath, v.functionName, frame.valueName, frame.sourceVar,
						)
					}
				}
			}
		}
	}

	return v
}

// callReferencesLoopVar reports whether any argument of call (or any
// transitive sub-expression) reads a field on the current range loop's
// value variable. Used to distinguish "e.Add with literal args inside
// an unrelated for-loop" (safe) from "e.Add(r.method, r.path, …) with
// no resolved slice literal" (silent route loss).
func (v *routeWalker) callReferencesLoopVar(call *ast.CallExpr) bool {
	if len(*v.loopStack) == 0 || call == nil {
		return false
	}
	frame := (*v.loopStack)[len(*v.loopStack)-1]
	if frame.valueName == "" {
		return false
	}
	found := false
	ast.Inspect(call, func(node ast.Node) bool {
		if node == nil || found {
			return false
		}
		expr, ok := node.(ast.Expr)
		if !ok {
			return true
		}
		if _, fieldOK := loopVarFieldRef(expr, frame.valueName); fieldOK {
			found = true
			return false
		}
		return true
	})
	return found
}

// routeWalkerLoopExit forwards Visit to its parent until it sees the
// post-order nil sentinel for the RangeStmt subtree, at which point it
// pops the loop frame the parent pushed.
type routeWalkerLoopExit struct {
	parent *routeWalker
	popped bool
}

func (l *routeWalkerLoopExit) Visit(node ast.Node) ast.Visitor {
	if node == nil {
		if !l.popped {
			if len(*l.parent.loopStack) > 0 {
				*l.parent.loopStack = (*l.parent.loopStack)[:len(*l.parent.loopStack)-1]
			}
			l.popped = true
		}
		return nil
	}
	return l.parent.Visit(node)
}

// expandAddInLoop emits one route per slice-literal entry for the
// calibreBackupRoutes-style pattern. method and path expressions may
// reference the range loop variable's struct fields.
func expandAddInLoop(
	call *ast.CallExpr,
	loopVar string,
	entries []map[string]string,
	prefix string,
	httpNames map[string]struct{},
	typeInfo *types.Info,
	out map[routeContractKey]struct{},
) {
	if len(call.Args) < 2 {
		return
	}
	for _, entry := range entries {
		method, mok := methodFromLoopArg(call.Args[0], loopVar, entry, httpNames, typeInfo)
		if !mok {
			continue
		}
		if _, isValid := validHTTPMethods()[method]; !isValid {
			continue
		}
		routePath, pok := pathFromLoopArg(call.Args[1], loopVar, entry, typeInfo)
		if !pok {
			continue
		}
		out[routeContractKey{Method: method, Path: joinRoutePath(prefix, routePath)}] = struct{}{}
	}
}

// methodFromLoopArg resolves the first arg of e.Add. Accepts a struct-
// field reference (`r.method`), a string literal, or a net/http
// MethodX constant.
func methodFromLoopArg(expr ast.Expr, loopVar string, entry map[string]string, httpNames map[string]struct{}, typeInfo *types.Info) (string, bool) {
	expr = unwrapParenExpr(expr)
	if field, ok := loopVarFieldRef(expr, loopVar); ok {
		v, ok := entry[field]
		if !ok {
			return "", false
		}
		return strings.ToUpper(v), true
	}
	return httpMethodFromExpr(expr, httpNames, typeInfo)
}

// pathFromLoopArg resolves the second arg of e.Add. Accepts a struct-
// field reference (`r.path`), a string literal, or a left/right string
// concatenation (`"/prefix" + r.path` or `r.path + "/suffix"`).
func pathFromLoopArg(expr ast.Expr, loopVar string, entry map[string]string, typeInfo *types.Info) (string, bool) {
	expr = unwrapParenExpr(expr)
	switch n := expr.(type) {
	case *ast.BinaryExpr:
		if n.Op != token.ADD {
			return "", false
		}
		left, lok := pathFromLoopArg(n.X, loopVar, entry, typeInfo)
		right, rok := pathFromLoopArg(n.Y, loopVar, entry, typeInfo)
		if !lok || !rok {
			return "", false
		}
		return left + right, true
	case *ast.SelectorExpr:
		field, ok := loopVarFieldRef(n, loopVar)
		if !ok {
			return "", false
		}
		v, ok := entry[field]
		return v, ok
	}
	return stringExprValue(expr, typeInfo)
}

// loopVarFieldRef recognises `<loopVar>.<field>` and returns the field
// name when it matches.
func loopVarFieldRef(expr ast.Expr, loopVar string) (string, bool) {
	sel, ok := unwrapParenExpr(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return "", false
	}
	ident, ok := unwrapParenExpr(sel.X).(*ast.Ident)
	if !ok || ident.Name != loopVar {
		return "", false
	}
	return sel.Sel.Name, true
}

// collectStructSliceLiterals walks fn for assignments of the form
//
//	name := []struct{ method string; path string; h echo.HandlerFunc }{
//	    {http.MethodPost, "/run", handler},
//	    ...
//	}
//
// and returns one map per element keyed by struct field name to the
// resolved string value. Only string-typed fields are captured; other
// fields are silently ignored so the row count stays in sync with the
// slice length.
func collectStructSliceLiterals(fn *ast.FuncDecl) map[string][]map[string]string {
	out := map[string][]map[string]string{}
	if fn == nil || fn.Body == nil {
		return out
	}

	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if _, ok := node.(*ast.FuncLit); ok {
			return false
		}
		assign, ok := node.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			return true
		}
		ident, ok := assign.Lhs[0].(*ast.Ident)
		if !ok {
			return true
		}
		composite, ok := unwrapParenExpr(assign.Rhs[0]).(*ast.CompositeLit)
		if !ok {
			return true
		}
		arr, ok := composite.Type.(*ast.ArrayType)
		if !ok {
			return true
		}
		structType, ok := arr.Elt.(*ast.StructType)
		if !ok || structType.Fields == nil {
			return true
		}

		fieldNames := []string{}
		for _, field := range structType.Fields.List {
			for _, name := range field.Names {
				if name != nil {
					fieldNames = append(fieldNames, name.Name)
				}
			}
		}
		if len(fieldNames) == 0 {
			return true
		}

		entries := make([]map[string]string, 0, len(composite.Elts))
		for _, elt := range composite.Elts {
			lit, ok := unwrapParenExpr(elt).(*ast.CompositeLit)
			if !ok {
				continue
			}
			entry := make(map[string]string, len(fieldNames))
			for i, value := range lit.Elts {
				if i >= len(fieldNames) {
					break
				}
				resolved, ok := constantStringOrHTTPMethod(value)
				if !ok {
					continue
				}
				entry[fieldNames[i]] = resolved
			}
			entries = append(entries, entry)
		}
		out[ident.Name] = entries
		return true
	})
	return out
}

// constantStringOrHTTPMethod resolves expressions of the form
// http.MethodPost / "POST" / "any-other-string-literal" to their
// constant value. Returns ok=false for non-constant expressions.
func constantStringOrHTTPMethod(expr ast.Expr) (string, bool) {
	expr = unwrapParenExpr(expr)
	switch n := expr.(type) {
	case *ast.BasicLit:
		if n.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(n.Value)
		if err != nil {
			return "", false
		}
		return v, true
	case *ast.SelectorExpr:
		if n.Sel == nil {
			return "", false
		}
		pkg, ok := unwrapParenExpr(n.X).(*ast.Ident)
		if !ok {
			return "", false
		}
		if pkg.Name != "http" {
			return "", false
		}
		return httpMethodConstantValue(n.Sel.Name)
	}
	return "", false
}

// httpMethodFromExpr resolves the first argument to e.Add(...) to an
// upper-case HTTP method name. Accepts string literals and net/http
// MethodX constants.
func httpMethodFromExpr(expr ast.Expr, httpNames map[string]struct{}, _ *types.Info) (string, bool) {
	expr = unwrapParenExpr(expr)
	switch n := expr.(type) {
	case *ast.BasicLit:
		if n.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(n.Value)
		if err != nil {
			return "", false
		}
		upper := strings.ToUpper(v)
		if _, ok := validHTTPMethods()[upper]; !ok {
			return "", false
		}
		return upper, true
	case *ast.SelectorExpr:
		if n.Sel == nil {
			return "", false
		}
		pkg, ok := unwrapParenExpr(n.X).(*ast.Ident)
		if !ok {
			return "", false
		}
		if _, isHTTP := httpNames[pkg.Name]; !isHTTP {
			return "", false
		}
		return httpMethodConstantValue(n.Sel.Name)
	}
	return "", false
}

// httpMethodConstantValue resolves a net/http MethodX constant name
// ("MethodGet", "MethodPost", …) to its canonical upper-case HTTP
// method string. Returns ok=false for anything unrecognised.
func httpMethodConstantValue(name string) (string, bool) {
	switch name {
	case "MethodGet":
		return http.MethodGet, true
	case "MethodPost":
		return http.MethodPost, true
	case "MethodPut":
		return http.MethodPut, true
	case "MethodDelete":
		return http.MethodDelete, true
	case "MethodPatch":
		return http.MethodPatch, true
	case "MethodHead":
		return http.MethodHead, true
	case "MethodOptions":
		return http.MethodOptions, true
	}
	return "", false
}

// httpLocalNames returns the set of local identifiers under which the
// net/http package is reachable in file. Mirrors echoLocalNames but
// for net/http; used to recognise http.MethodX constants in e.Add
// arguments.
func httpLocalNames(file *ast.File) map[string]struct{} {
	names := map[string]struct{}{}
	if file == nil {
		return names
	}
	for _, imp := range file.Imports {
		if imp == nil || imp.Path == nil {
			continue
		}
		unquoted, err := strconv.Unquote(imp.Path.Value)
		if err != nil || unquoted != "net/http" {
			continue
		}
		if imp.Name == nil {
			names["http"] = struct{}{}
			continue
		}
		if imp.Name.Name != "_" && imp.Name.Name != "." {
			names[imp.Name.Name] = struct{}{}
		}
	}
	return names
}

// loadRouteClassificationFixture reads and YAML-decodes the route
// classification fixture at path. Fails the test if the file is
// missing, malformed, an unexpected version, or empty.
func loadRouteClassificationFixture(t *testing.T, path string) routeClassificationFixture {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var fixture routeClassificationFixture
	if err := yaml.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	if fixture.Version != 1 {
		t.Fatalf("%s: version must be 1, got %d", path, fixture.Version)
	}
	if len(fixture.Classifications) == 0 {
		t.Fatalf("%s: classifications must be non-empty", path)
	}
	return fixture
}

// loadPermissionMatrixFixture reads and YAML-decodes the permission
// matrix fixture at path. Fails the test if the file is missing,
// malformed, an unexpected version, or has empty top-level sections.
func loadPermissionMatrixFixture(t *testing.T, path string) permissionMatrixFixture {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var fixture permissionMatrixFixture
	if err := yaml.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	if fixture.Version != 1 {
		t.Fatalf("%s: version must be 1, got %d", path, fixture.Version)
	}
	if len(fixture.Roles) == 0 {
		t.Fatalf("%s: roles must be non-empty", path)
	}
	if len(fixture.Permissions) == 0 {
		t.Fatalf("%s: permissions must be non-empty", path)
	}
	if fixture.Matrix == nil {
		t.Fatalf("%s: matrix must be non-nil", path)
	}
	return fixture
}

// sortedMapKeys returns the keys of m in lexicographic order. Used
// inside test error messages so failure output is stable across runs.
func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

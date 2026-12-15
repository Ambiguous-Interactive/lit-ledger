package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

type recoverBindingScope struct {
	parent   *recoverBindingScope
	bindings map[string]bool
}

func newRecoverBindingScope(parent *recoverBindingScope) *recoverBindingScope {
	return &recoverBindingScope{
		parent:   parent,
		bindings: map[string]bool{},
	}
}

func (s *recoverBindingScope) lookup(name string) (bool, bool) {
	for scope := s; scope != nil; scope = scope.parent {
		if value, ok := scope.bindings[name]; ok {
			return value, true
		}
	}

	return false, false
}

func (s *recoverBindingScope) bind(name string, value bool, define bool) {
	if define {
		s.bindings[name] = value
		return
	}

	for scope := s; scope != nil; scope = scope.parent {
		if _, ok := scope.bindings[name]; ok {
			scope.bindings[name] = value
			return
		}
	}

	// Keep analysis resilient to incomplete declarations in malformed snippets.
	s.bindings[name] = value
}

type unsafeRecoverAssertion struct {
	position token.Pos
	reason   string
}

func hasUnsafeRecoverAssertion(fn *ast.FuncDecl) unsafeRecoverAssertion {
	if fn == nil || fn.Body == nil {
		return unsafeRecoverAssertion{}
	}

	root := newRecoverBindingScope(nil)
	seedFunctionScope(root, fn)

	analysis := unsafeRecoverAssertion{}
	walkBlock(fn.Body, root, &analysis)
	return analysis
}

func seedFunctionScope(scope *recoverBindingScope, fn *ast.FuncDecl) {
	if scope == nil || fn == nil {
		return
	}

	if fn.Recv != nil {
		for _, field := range fn.Recv.List {
			for _, name := range field.Names {
				scope.bindings[name.Name] = false
			}
		}
	}

	if fn.Type == nil {
		return
	}

	if fn.Type.Params != nil {
		for _, field := range fn.Type.Params.List {
			for _, name := range field.Names {
				scope.bindings[name.Name] = false
			}
		}
	}

	if fn.Type.Results != nil {
		for _, field := range fn.Type.Results.List {
			for _, name := range field.Names {
				scope.bindings[name.Name] = false
			}
		}
	}
}

func walkBlock(block *ast.BlockStmt, parent *recoverBindingScope, analysis *unsafeRecoverAssertion) {
	if block == nil || analysis == nil || analysis.position.IsValid() {
		return
	}

	scope := newRecoverBindingScope(parent)
	for _, stmt := range block.List {
		if analysis.position.IsValid() {
			return
		}
		walkStmt(stmt, scope, analysis)
	}
}

func walkStmtList(stmts []ast.Stmt, parent *recoverBindingScope, analysis *unsafeRecoverAssertion) {
	if analysis == nil || analysis.position.IsValid() {
		return
	}

	scope := newRecoverBindingScope(parent)
	for _, stmt := range stmts {
		if analysis.position.IsValid() {
			return
		}
		walkStmt(stmt, scope, analysis)
	}
}

func walkStmt(stmt ast.Stmt, scope *recoverBindingScope, analysis *unsafeRecoverAssertion) {
	if stmt == nil || scope == nil || analysis == nil || analysis.position.IsValid() {
		return
	}

	switch s := stmt.(type) {
	case *ast.AssignStmt:
		checkAssignForUnsafeRecoverAssertion(s, scope, analysis)
		applyAssignBindings(s, scope)
		walkExprList(s.Rhs, scope, analysis)
	case *ast.BlockStmt:
		walkBlock(s, scope, analysis)
	case *ast.DeclStmt:
		applyDeclBindings(s, scope, analysis)
	case *ast.ExprStmt:
		walkExpr(s.X, scope, analysis)
	case *ast.DeferStmt:
		walkExpr(s.Call, scope, analysis)
	case *ast.GoStmt:
		walkExpr(s.Call, scope, analysis)
	case *ast.IfStmt:
		ifScope := newRecoverBindingScope(scope)
		if s.Init != nil {
			walkStmt(s.Init, ifScope, analysis)
		}
		walkExpr(s.Cond, ifScope, analysis)
		walkBlock(s.Body, ifScope, analysis)
		if s.Else != nil {
			walkStmt(s.Else, ifScope, analysis)
		}
	case *ast.ForStmt:
		forScope := newRecoverBindingScope(scope)
		if s.Init != nil {
			walkStmt(s.Init, forScope, analysis)
		}
		walkExpr(s.Cond, forScope, analysis)
		walkBlock(s.Body, forScope, analysis)
		if s.Post != nil {
			walkStmt(s.Post, forScope, analysis)
		}
	case *ast.RangeStmt:
		rangeScope := newRecoverBindingScope(scope)
		if key, ok := s.Key.(*ast.Ident); ok && key.Name != "_" {
			rangeScope.bind(key.Name, false, s.Tok == token.DEFINE)
		}
		if value, ok := s.Value.(*ast.Ident); ok && value.Name != "_" {
			rangeScope.bind(value.Name, false, s.Tok == token.DEFINE)
		}
		walkExpr(s.X, rangeScope, analysis)
		walkBlock(s.Body, rangeScope, analysis)
	case *ast.SwitchStmt:
		switchScope := newRecoverBindingScope(scope)
		if s.Init != nil {
			walkStmt(s.Init, switchScope, analysis)
		}
		walkExpr(s.Tag, switchScope, analysis)
		for _, clause := range s.Body.List {
			caseClause, ok := clause.(*ast.CaseClause)
			if !ok {
				continue
			}
			walkExprList(caseClause.List, switchScope, analysis)
			walkStmtList(caseClause.Body, switchScope, analysis)
		}
	case *ast.TypeSwitchStmt:
		typeSwitchScope := newRecoverBindingScope(scope)
		if s.Init != nil {
			walkStmt(s.Init, typeSwitchScope, analysis)
		}
		walkStmt(s.Assign, typeSwitchScope, analysis)
		for _, clause := range s.Body.List {
			caseClause, ok := clause.(*ast.CaseClause)
			if !ok {
				continue
			}
			walkStmtList(caseClause.Body, typeSwitchScope, analysis)
		}
	case *ast.SelectStmt:
		for _, clause := range s.Body.List {
			commClause, ok := clause.(*ast.CommClause)
			if !ok {
				continue
			}
			clauseScope := newRecoverBindingScope(scope)
			if commClause.Comm != nil {
				walkStmt(commClause.Comm, clauseScope, analysis)
			}
			walkStmtList(commClause.Body, clauseScope, analysis)
		}
	case *ast.LabeledStmt:
		walkStmt(s.Stmt, scope, analysis)
	case *ast.ReturnStmt:
		walkExprList(s.Results, scope, analysis)
	}
}

func applyDeclBindings(stmt *ast.DeclStmt, scope *recoverBindingScope, analysis *unsafeRecoverAssertion) {
	if stmt == nil || scope == nil || analysis == nil {
		return
	}

	decl, ok := stmt.Decl.(*ast.GenDecl)
	if !ok {
		return
	}

	for _, spec := range decl.Specs {
		valueSpec, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}

		for i, name := range valueSpec.Names {
			if name == nil || name.Name == "_" {
				continue
			}

			var value ast.Expr
			if i < len(valueSpec.Values) {
				value = valueSpec.Values[i]
			}

			if reason, unsafe := unsafeRecoverAssertionReason(value, scope); unsafe && len(valueSpec.Names) != 2 {
				analysis.position = value.Pos()
				analysis.reason = reason
				return
			}

			scope.bind(name.Name, inferRecoverBinding(value, scope), true)
		}

		walkExprList(valueSpec.Values, scope, analysis)
	}
}

func checkAssignForUnsafeRecoverAssertion(assign *ast.AssignStmt, scope *recoverBindingScope, analysis *unsafeRecoverAssertion) {
	if assign == nil || scope == nil || analysis == nil || analysis.position.IsValid() {
		return
	}

	if len(assign.Rhs) != 1 {
		return
	}

	reason, unsafe := unsafeRecoverAssertionReason(assign.Rhs[0], scope)
	if !unsafe {
		return
	}

	if len(assign.Lhs) == 2 {
		return
	}

	analysis.position = assign.Rhs[0].Pos()
	analysis.reason = reason
}

func applyAssignBindings(assign *ast.AssignStmt, scope *recoverBindingScope) {
	if assign == nil || scope == nil {
		return
	}

	for i, lhs := range assign.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}

		var rhs ast.Expr
		if i < len(assign.Rhs) {
			rhs = assign.Rhs[i]
		} else if len(assign.Rhs) == 1 {
			rhs = assign.Rhs[0]
		}

		scope.bind(ident.Name, inferRecoverBinding(rhs, scope), assign.Tok == token.DEFINE)
	}
}

func walkExpr(expr ast.Expr, scope *recoverBindingScope, analysis *unsafeRecoverAssertion) {
	if expr == nil || scope == nil || analysis == nil || analysis.position.IsValid() {
		return
	}

	ast.Inspect(expr, func(node ast.Node) bool {
		if analysis.position.IsValid() {
			return false
		}

		funcLit, ok := node.(*ast.FuncLit)
		if !ok {
			return true
		}

		walkBlock(funcLit.Body, scope, analysis)
		return false
	})
}

func walkExprList(exprs []ast.Expr, scope *recoverBindingScope, analysis *unsafeRecoverAssertion) {
	for _, expr := range exprs {
		if analysis != nil && analysis.position.IsValid() {
			return
		}
		walkExpr(expr, scope, analysis)
	}
}

func unsafeRecoverAssertionReason(expr ast.Expr, scope *recoverBindingScope) (string, bool) {
	typeAssert, ok := unwrapRecoverParenExpr(expr).(*ast.TypeAssertExpr)
	if !ok || typeAssert.Type == nil {
		return "", false
	}

	if isRecoverCall(typeAssert.X) {
		return "direct recover() type assertion", true
	}

	ident, ok := unwrapRecoverParenExpr(typeAssert.X).(*ast.Ident)
	if !ok {
		return "", false
	}

	recovered, exists := scope.lookup(ident.Name)
	if !exists || !recovered {
		return "", false
	}

	return "type assertion on value derived from recover()", true
}

func inferRecoverBinding(expr ast.Expr, scope *recoverBindingScope) bool {
	if expr == nil {
		return false
	}

	if isRecoverCall(expr) {
		return true
	}

	ident, ok := unwrapRecoverParenExpr(expr).(*ast.Ident)
	if !ok {
		return false
	}

	recovered, exists := scope.lookup(ident.Name)
	return exists && recovered
}

func isRecoverCall(expr ast.Expr) bool {
	call, ok := unwrapRecoverParenExpr(expr).(*ast.CallExpr)
	if !ok {
		return false
	}

	ident, ok := unwrapRecoverParenExpr(call.Fun).(*ast.Ident)
	if !ok {
		return false
	}

	return ident.Name == "recover" && len(call.Args) == 0
}

func unwrapRecoverParenExpr(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

func TestRecoverStringAssertionsUseCommaOK(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	dir := filepath.Dir(thisFile)
	fset, pkgs := parsePackagesByFileName(t, dir, func(name string) bool {
		return strings.HasSuffix(name, "_test.go")
	})

	pkgNames := make([]string, 0, len(pkgs))
	for pkgName := range pkgs {
		pkgNames = append(pkgNames, pkgName)
	}
	sort.Strings(pkgNames)

	for _, pkgName := range pkgNames {
		files := pkgs[pkgName]
		if files == nil {
			continue
		}

		fileNames := make([]string, 0, len(files))
		for fileName := range files {
			fileNames = append(fileNames, fileName)
		}
		sort.Strings(fileNames)

		for _, fileName := range fileNames {
			file := files[fileName]
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}

				unsafeAssertion := hasUnsafeRecoverAssertion(fn)
				if !unsafeAssertion.position.IsValid() {
					continue
				}

				pos := fset.Position(unsafeAssertion.position)
				t.Fatalf(
					"unsafe recover type assertion in %s (%s) function %s:%d (%s); use comma-ok form: got, ok := recovered.(T)",
					filepath.Base(fileName),
					pkgName,
					fn.Name.Name,
					pos.Line,
					unsafeAssertion.reason,
				)
			}
		}
	}
}

func TestRecoverAssertionAnalyzerCases(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		source     string
		wantUnsafe bool
	}{
		{
			name: "safe direct comma-ok assertion",
			source: `package sample
func target() {
	defer func() {
		value, ok := recover().(string)
		_, _ = value, ok
	}()
}
`,
			wantUnsafe: false,
		},
		{
			name: "unsafe direct recover assertion",
			source: `package sample
func target() {
	defer func() {
		value := recover().(string)
		_ = value
	}()
}
`,
			wantUnsafe: true,
		},
		{
			name: "unsafe recover variable assertion",
			source: `package sample
func target() {
	defer func() {
		recovered := recover()
		value := recovered.(string)
		_ = value
	}()
}
`,
			wantUnsafe: true,
		},
		{
			name: "safe recover variable assertion with comma-ok",
			source: `package sample
func target() {
	defer func() {
		recovered := recover()
		value, ok := recovered.(string)
		_, _ = value, ok
	}()
}
`,
			wantUnsafe: false,
		},
		{
			name: "safe assertion on shadowed non-recover variable",
			source: `package sample
func target() {
	defer func() {
		recovered := recover()
		{
			recovered := any("value")
			value := recovered.(string)
			_ = value
		}
		value, ok := recovered.(string)
		_, _ = value, ok
	}()
}
`,
			wantUnsafe: false,
		},
		{
			name: "unsafe assertion through alias derived from recover",
			source: `package sample
func target() {
	defer func() {
		recovered := recover()
		alias := recovered
		value := alias.(string)
		_ = value
	}()
}
`,
			wantUnsafe: true,
		},
		{
			name: "safe after reassignment away from recover value",
			source: `package sample
func target() {
	defer func() {
		recovered := recover()
		recovered = any("value")
		value := recovered.(string)
		_ = value
	}()
}
`,
			wantUnsafe: false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			unsafeAssertion, err := hasUnsafeRecoverAssertionInSource(tc.source)
			if err != nil {
				t.Fatalf("hasUnsafeRecoverAssertionInSource(): %v", err)
			}

			if unsafeAssertion != tc.wantUnsafe {
				t.Fatalf("unsafe assertion detected = %v, want %v", unsafeAssertion, tc.wantUnsafe)
			}
		})
	}
}

func hasUnsafeRecoverAssertionInSource(source string) (bool, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "recover_contract_snippet_test.go", source, 0)
	if err != nil {
		return false, err
	}

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if hasUnsafeRecoverAssertion(fn).position.IsValid() {
			return true, nil
		}
	}

	return false, nil
}

func TestContractTestsAvoidDeprecatedASTObjectAPIs(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	dir := filepath.Dir(thisFile)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}

	offenders := []string{}
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_contract_test.go") {
			continue
		}

		path := filepath.Join(dir, entry.Name())
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}

		astImportNames := collectGoAstImportNames(file)
		astIdentNames := collectAstIdentNames(file, astImportNames)

		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.StarExpr:
				if !isAstObjectType(n, astImportNames) {
					return true
				}

				pos := fset.Position(n.Pos())
				offenders = append(offenders, filepath.Base(path)+":"+strconv.Itoa(pos.Line)+": ast.Object")
			case *ast.SelectorExpr:
				if !isDeprecatedAstIdentObjSelector(n, astIdentNames, astImportNames) {
					return true
				}

				pos := fset.Position(n.Pos())
				offenders = append(offenders, filepath.Base(path)+":"+strconv.Itoa(pos.Line)+": .Obj usage")
			}

			return true
		})
	}

	if len(offenders) == 0 {
		return
	}

	sort.Strings(offenders)
	t.Fatalf("deprecated AST object APIs are disallowed in contract tests; offenders: %s", strings.Join(offenders, ", "))
}

// collectGoAstImportNames returns the local identifiers bound to the
// go/ast import in file. It delegates to testutil.ImportLocalNames so
// the dot-import shape is handled consistently with other contract
// tests; callers that need the dotImported flag should call the
// shared helper directly.
func collectGoAstImportNames(file *ast.File) map[string]struct{} {
	names, _, _ := testutil.ImportLocalNames(file, "go/ast")
	return names
}

func collectAstIdentNames(file *ast.File, astImportNames map[string]struct{}) map[string]struct{} {
	names := map[string]struct{}{}
	if file == nil {
		return names
	}

	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			for i, rhs := range n.Rhs {
				if !isTypeAssertionToAstIdent(rhs, astImportNames) || i >= len(n.Lhs) {
					continue
				}
				ident, ok := n.Lhs[i].(*ast.Ident)
				if ok {
					names[ident.Name] = struct{}{}
				}
			}
		case *ast.ValueSpec:
			if isAstIdentType(n.Type, astImportNames) {
				for _, name := range n.Names {
					if name != nil {
						names[name.Name] = struct{}{}
					}
				}
			}
			for i, value := range n.Values {
				if !isTypeAssertionToAstIdent(value, astImportNames) || i >= len(n.Names) {
					continue
				}
				if n.Names[i] != nil {
					names[n.Names[i].Name] = struct{}{}
				}
			}
		case *ast.FuncDecl:
			collectAstIdentFieldNames(names, n.Type, astImportNames)
		case *ast.FuncLit:
			collectAstIdentFieldNames(names, n.Type, astImportNames)
		}

		return true
	})

	return names
}

func collectAstIdentFieldNames(names map[string]struct{}, fnType *ast.FuncType, astImportNames map[string]struct{}) {
	if fnType == nil {
		return
	}

	collectFieldNamesByType(names, fnType.Params, astImportNames)
	collectFieldNamesByType(names, fnType.Results, astImportNames)
}

func collectFieldNamesByType(names map[string]struct{}, fieldList *ast.FieldList, astImportNames map[string]struct{}) {
	if fieldList == nil {
		return
	}

	for _, field := range fieldList.List {
		if !isAstIdentType(field.Type, astImportNames) {
			continue
		}
		for _, name := range field.Names {
			if name != nil {
				names[name.Name] = struct{}{}
			}
		}
	}
}

func isDeprecatedAstIdentObjSelector(sel *ast.SelectorExpr, astIdentNames map[string]struct{}, astImportNames map[string]struct{}) bool {
	if sel == nil || sel.Sel == nil || sel.Sel.Name != "Obj" {
		return false
	}

	if isTypeAssertionToAstIdent(sel.X, astImportNames) {
		return true
	}

	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}

	_, exists := astIdentNames[ident.Name]
	return exists
}

func isTypeAssertionToAstIdent(expr ast.Expr, astImportNames map[string]struct{}) bool {
	typeAssert, ok := unwrapRecoverParenExpr(expr).(*ast.TypeAssertExpr)
	if !ok {
		return false
	}

	return isAstIdentType(typeAssert.Type, astImportNames)
}

func isAstObjectType(expr ast.Expr, astImportNames map[string]struct{}) bool {
	star, ok := unwrapRecoverParenExpr(expr).(*ast.StarExpr)
	if !ok {
		return false
	}

	return isAstObjectSelector(star.X, astImportNames)
}

func isAstIdentType(expr ast.Expr, astImportNames map[string]struct{}) bool {
	star, ok := unwrapRecoverParenExpr(expr).(*ast.StarExpr)
	if !ok {
		return false
	}

	sel, ok := unwrapRecoverParenExpr(star.X).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Ident" {
		return false
	}

	pkg, ok := unwrapRecoverParenExpr(sel.X).(*ast.Ident)
	if !ok {
		return false
	}

	_, exists := astImportNames[pkg.Name]
	return exists
}

func isAstObjectSelector(expr ast.Expr, astImportNames map[string]struct{}) bool {
	sel, ok := unwrapRecoverParenExpr(expr).(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "Object" {
		return false
	}

	pkg, ok := unwrapRecoverParenExpr(sel.X).(*ast.Ident)
	if !ok {
		return false
	}

	_, exists := astImportNames[pkg.Name]
	return exists
}

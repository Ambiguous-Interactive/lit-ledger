package db

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestRepositoryContractListTotalsUseBaselines prevents contract tests from
// asserting hardcoded positive totals for repository-wide List/ListRecent or
// count calls. Those APIs include seed rows and non-contract decoys, so tests
// must assert a baseline-relative total or filter to contract-owned rows.
func TestRepositoryContractListTotalsUseBaselines(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dbRoot := filepath.Dir(thisFile)

	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{IncludeTests: true})
	var violations []string
	for _, path := range files {
		if !strings.HasSuffix(path, "_contract_test.go") {
			continue
		}
		violations = append(violations, repositoryContractListTotalViolations(t, path)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"repository contract List/count total isolation violations:\n%s\n\nFix: capture a pre-insert baseline total and assert the contract delta, or assert against a contract-filtered slice instead of a repository-wide total.",
			strings.Join(violations, "\n"),
		)
	}
}

// TestRepositoryContractPaginatedListOffsetsUseBaselines prevents contract
// tests from capturing a repository-wide baseline and then asserting
// positional page contents from hardcoded offsets. Baseline rows can sort
// before contract rows depending on the repository ORDER BY, so positional
// pages must offset by the captured baseline total.
func TestRepositoryContractPaginatedListOffsetsUseBaselines(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dbRoot := filepath.Dir(thisFile)

	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{IncludeTests: true})
	var violations []string
	for _, path := range files {
		if !strings.HasSuffix(path, "_contract_test.go") {
			continue
		}
		violations = append(violations, repositoryContractPaginatedListOffsetViolations(t, path)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"repository contract paginated List offset isolation violations:\n%s\n\nFix: page positional assertions with offsets derived from the captured pre-insert baseline total, or assert contract-owned rows after filtering instead of indexing a repository-wide page.",
			strings.Join(violations, "\n"),
		)
	}
}

func repositoryContractListTotalViolations(t *testing.T, path string) []string {
	t.Helper()

	return repositoryContractListTotalViolationsFromSource(t, path, nil)
}

func repositoryContractPaginatedListOffsetViolations(t *testing.T, path string) []string {
	t.Helper()

	return repositoryContractPaginatedListOffsetViolationsFromSource(t, path, nil)
}

func repositoryContractListTotalViolationsFromSource(t *testing.T, path string, src any) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	packageIntConstants, packageStringValues, packageRepoTypes := repositoryContractPackageFacts(fileAST)
	helperAssertions := repositoryContractHelperAssertions(fileAST, packageIntConstants, packageStringValues, packageRepoTypes)
	var violations []string
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		facts := collectRepositoryContractListIsolationFacts(fn, packageIntConstants, packageStringValues, packageRepoTypes)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			binary, ok := n.(*ast.BinaryExpr)
			if !ok || !isComparisonOperator(binary.Op) {
				return true
			}
			varName, literal, ok := repositoryWideTotalLiteralComparison(binary, facts)
			if !ok {
				return true
			}
			if !latestRepositoryWideTotalAssignment(facts.assignments[varName], binary.Pos()) {
				return true
			}
			violations = append(violations, fset.Position(binary.Pos()).String()+": repository-wide total "+varName+" compared to hardcoded positive literal "+literal)
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			tainted, literal, ok := repositoryWideTotalCallAssertion(call, facts)
			if !ok {
				tainted, literal, ok = repositoryWideTotalHelperAssertion(call, facts, helperAssertions)
			}
			if !ok {
				return true
			}
			violations = append(violations, fset.Position(call.Pos()).String()+": repository-wide total "+tainted+" asserted against hardcoded positive literal "+literal)
			return true
		})
	}
	return violations
}

func repositoryContractPaginatedListOffsetViolationsFromSource(t *testing.T, path string, src any) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	_, packageStringValues, packageRepoTypes := repositoryContractPackageFacts(fileAST)
	var violations []string
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		facts := collectRepositoryContractPaginatedListOffsetFacts(fn, packageStringValues, packageRepoTypes)
		positionalUses := repositoryContractSliceIndexUses(fn.Body)
		assignments := repositoryContractIdentifierAssignmentPositions(fn.Body)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			assign, ok := n.(*ast.AssignStmt)
			if !ok {
				return true
			}
			violation, ok := repositoryContractPaginatedListOffsetViolation(fset, assign.Pos(), assign.Lhs, assign.Rhs, facts, positionalUses, assignments)
			if ok {
				violations = append(violations, violation)
			}
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			violation, ok := repositoryContractPaginatedListOffsetViolation(fset, spec.Pos(), identExprs(spec.Names), spec.Values, facts, positionalUses, assignments)
			if ok {
				violations = append(violations, violation)
			}
			return true
		})
	}
	return violations
}

type repositoryContractPaginatedListOffsetFacts struct {
	baselines    map[repositoryContractPaginatedListKey][]repositoryContractPaginatedListBaseline
	exprAliases  map[string][]repositoryContractExprAlias
	repoRoots    map[string]string
	repoTypes    map[string]string
	stringValues map[string]string
}

type repositoryContractExprAlias struct {
	pos   token.Pos
	expr  ast.Expr
	valid bool
}

type repositoryContractPaginatedListBaseline struct {
	name string
	pos  token.Pos
}

type repositoryContractPaginatedListKey struct {
	receiverRoot string
	receiverType string
	method       string
	filter       string
}

func collectRepositoryContractPaginatedListOffsetFacts(fn *ast.FuncDecl, packageStringValues, packageRepoTypes map[string]string) repositoryContractPaginatedListOffsetFacts {
	facts := repositoryContractPaginatedListOffsetFacts{
		baselines:    make(map[repositoryContractPaginatedListKey][]repositoryContractPaginatedListBaseline),
		exprAliases:  make(map[string][]repositoryContractExprAlias),
		repoRoots:    make(map[string]string),
		repoTypes:    copyStringMap(packageRepoTypes),
		stringValues: copyStringMap(packageStringValues),
	}
	facts.recordRepositoryParameters(fn.Type)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			facts.recordPaginatedListOffsetAssign(node.Pos(), node.Lhs, node.Rhs)
		case *ast.ValueSpec:
			facts.recordPaginatedListOffsetAssign(node.Pos(), identExprs(node.Names), node.Values)
		}
		return true
	})
	return facts
}

func (facts repositoryContractPaginatedListOffsetFacts) recordRepositoryParameters(fnType *ast.FuncType) {
	if fnType == nil || fnType.Params == nil {
		return
	}
	for _, field := range fnType.Params.List {
		repoType, ok := repositoryTypeName(field.Type)
		if !ok {
			continue
		}
		for _, name := range field.Names {
			facts.repoTypes[name.Name] = repoType
			facts.repoRoots[name.Name] = name.Name
		}
	}
}

func (facts repositoryContractPaginatedListOffsetFacts) recordPaginatedListOffsetAssign(pos token.Pos, lhs []ast.Expr, rhs []ast.Expr) {
	if len(rhs) == 1 {
		if call, ok := rhs[0].(*ast.CallExpr); ok {
			if key, _, ok := facts.repositoryWidePaginatedListCall(call); ok && repositoryContractBaselineCaptureLHS(lhs) {
				if ident, ok := lhs[1].(*ast.Ident); ok && ident.Name != "_" {
					facts.baselines[key] = append(facts.baselines[key], repositoryContractPaginatedListBaseline{
						name: ident.Name,
						pos:  pos,
					})
				}
			}
		}
	}
	for i, expr := range lhs {
		ident, ok := expr.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		if i < len(rhs) {
			facts.recordPaginatedListOffsetSingleAssignment(pos, ident.Name, rhs[i])
			continue
		}
		facts.recordInvalidExprAlias(pos, ident.Name)
	}
}

func (facts repositoryContractPaginatedListOffsetFacts) recordPaginatedListOffsetSingleAssignment(pos token.Pos, name string, rhs ast.Expr) {
	if repoType, ok := newRepositoryType(rhs); ok {
		facts.repoTypes[name] = repoType
		facts.repoRoots[name] = name
		delete(facts.stringValues, name)
		facts.recordInvalidExprAlias(pos, name)
		return
	}
	if ident, ok := rhs.(*ast.Ident); ok {
		if repoType, repoAlias := facts.repoTypes[ident.Name]; repoAlias {
			facts.repoTypes[name] = repoType
			if root, ok := facts.repoRoots[ident.Name]; ok {
				facts.repoRoots[name] = root
			} else {
				facts.repoRoots[name] = ident.Name
			}
			delete(facts.stringValues, name)
			facts.recordInvalidExprAlias(pos, name)
			return
		}
	}
	delete(facts.stringValues, name)
	delete(facts.repoTypes, name)
	delete(facts.repoRoots, name)
	facts.exprAliases[name] = append(facts.exprAliases[name], repositoryContractExprAlias{
		pos:   pos,
		expr:  rhs,
		valid: true,
	})
}

func (facts repositoryContractPaginatedListOffsetFacts) recordInvalidExprAlias(pos token.Pos, name string) {
	facts.exprAliases[name] = append(facts.exprAliases[name], repositoryContractExprAlias{
		pos:   pos,
		valid: false,
	})
}

func repositoryContractSliceIndexUses(body *ast.BlockStmt) map[string][]token.Pos {
	uses := make(map[string][]token.Pos)
	ast.Inspect(body, func(n ast.Node) bool {
		index, ok := n.(*ast.IndexExpr)
		if !ok {
			return true
		}
		ident, ok := index.X.(*ast.Ident)
		if !ok {
			return true
		}
		uses[ident.Name] = append(uses[ident.Name], index.Pos())
		return true
	})
	return uses
}

func repositoryContractIdentifierAssignmentPositions(body *ast.BlockStmt) map[string][]token.Pos {
	assignments := make(map[string][]token.Pos)
	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			for _, lhs := range node.Lhs {
				if ident, ok := lhs.(*ast.Ident); ok && ident.Name != "_" {
					assignments[ident.Name] = append(assignments[ident.Name], node.Pos())
				}
			}
		case *ast.ValueSpec:
			for _, ident := range node.Names {
				if ident.Name != "_" {
					assignments[ident.Name] = append(assignments[ident.Name], node.Pos())
				}
			}
		}
		return true
	})
	return assignments
}

func repositoryContractPaginatedListOffsetViolation(
	fset *token.FileSet,
	pos token.Pos,
	lhs []ast.Expr,
	rhs []ast.Expr,
	facts repositoryContractPaginatedListOffsetFacts,
	positionalUses map[string][]token.Pos,
	assignments map[string][]token.Pos,
) (string, bool) {
	if len(rhs) != 1 || len(lhs) == 0 {
		return "", false
	}
	call, ok := rhs[0].(*ast.CallExpr)
	if !ok {
		return "", false
	}
	key, offset, ok := facts.repositoryWidePaginatedListCall(call)
	if !ok {
		return "", false
	}
	pageName, ok := lhs[0].(*ast.Ident)
	if !ok || pageName.Name == "_" || !hasUseBetween(positionalUses[pageName.Name], pos, nextAssignmentAfter(assignments[pageName.Name], pos)) {
		return "", false
	}
	baselineNames := facts.baselineNamesBefore(key, pos)
	if len(baselineNames) > 0 && facts.exprContainsBaselineIdent(offset, baselineNames, pos, nil) {
		return "", false
	}
	return fset.Position(pos).String() + ": repository-wide " + key.receiverType + "." + key.method + " page " + pageName.Name + " uses positional assertions with offset " + exprSource(offset) + " that is not derived from captured baseline total", true
}

func repositoryContractBaselineCaptureLHS(lhs []ast.Expr) bool {
	if len(lhs) < 2 {
		return false
	}
	first, ok := lhs[0].(*ast.Ident)
	return ok && first.Name == "_"
}

func (facts repositoryContractPaginatedListOffsetFacts) baselineNamesBefore(key repositoryContractPaginatedListKey, pos token.Pos) map[string]struct{} {
	names := make(map[string]struct{})
	for _, baseline := range facts.baselines[key] {
		if baseline.pos < pos {
			names[baseline.name] = struct{}{}
		}
	}
	return names
}

func (facts repositoryContractPaginatedListOffsetFacts) repositoryWidePaginatedListCall(call *ast.CallExpr) (repositoryContractPaginatedListKey, ast.Expr, bool) {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) < 3 {
		return repositoryContractPaginatedListKey{}, nil, false
	}
	var receiverRoot string
	var receiverType string
	if receiver, ok := selector.X.(*ast.Ident); ok {
		var typeOK bool
		receiverType, typeOK = facts.repoTypes[receiver.Name]
		if !typeOK {
			return repositoryContractPaginatedListKey{}, nil, false
		}
		receiverRoot = receiver.Name
		if root, ok := facts.repoRoots[receiver.Name]; ok {
			receiverRoot = root
		}
	} else if repoType, ok := newRepositoryType(selector.X); ok {
		receiverType = repoType
		receiverRoot = "inline:" + repoType
	} else {
		return repositoryContractPaginatedListKey{}, nil, false
	}
	key := repositoryContractPaginatedListKey{
		receiverRoot: receiverRoot,
		receiverType: receiverType,
		method:       selector.Sel.Name,
	}
	switch selector.Sel.Name {
	case "List":
		if !repositoryListRequiresBaseline(receiverType) {
			return repositoryContractPaginatedListKey{}, nil, false
		}
		// NotificationRepository.List is per-user: List(ctx, userID, limit,
		// offset, unreadOnly). The offset is Args[3] and the unreadOnly filter
		// is Args[4], one position later than the other repositories' List
		// (ctx, limit, offset, ...) because of the leading userID.
		if receiverType == "NotificationRepository" {
			if len(call.Args) >= 5 {
				key.filter = exprSource(call.Args[4])
			}
			if len(call.Args) < 4 {
				return repositoryContractPaginatedListKey{}, nil, false
			}
			return key, call.Args[3], true
		}
		return key, call.Args[2], true
	case "ListRecent":
		// RecommendationRepository.ListRecent is per-user: ListRecent(ctx,
		// userID, limit, offset, source). The offset is Args[3], one position
		// later than the pre-per-user signature because of the leading userID.
		if receiverType != "RecommendationRepository" || !facts.lastArgumentResolvesToEmptyString(call) {
			return repositoryContractPaginatedListKey{}, nil, false
		}
		if len(call.Args) < 4 {
			return repositoryContractPaginatedListKey{}, nil, false
		}
		key.filter = "source="
		return key, call.Args[3], true
	default:
		return repositoryContractPaginatedListKey{}, nil, false
	}
}

func (facts repositoryContractPaginatedListOffsetFacts) lastArgumentResolvesToEmptyString(call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	value, ok := facts.stringExprValue(call.Args[len(call.Args)-1], call.Pos(), nil)
	return ok && value == ""
}

func (facts repositoryContractPaginatedListOffsetFacts) stringExprValue(expr ast.Expr, before token.Pos, seen map[string]struct{}) (string, bool) {
	if value, ok := stringLiteralValue(expr); ok {
		return value, true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return "", false
	}
	if value, ok := facts.stringValues[ident.Name]; ok {
		return value, true
	}
	if seen == nil {
		seen = make(map[string]struct{})
	}
	if _, ok := seen[ident.Name]; ok {
		return "", false
	}
	seen[ident.Name] = struct{}{}
	alias, ok := facts.exprAliasBefore(ident.Name, before)
	if !ok {
		return "", false
	}
	return facts.stringExprValue(alias, before, seen)
}

func nextAssignmentAfter(positions []token.Pos, pos token.Pos) token.Pos {
	var next token.Pos
	for _, assignmentPos := range positions {
		if assignmentPos <= pos {
			continue
		}
		if next == token.NoPos || assignmentPos < next {
			next = assignmentPos
		}
	}
	return next
}

func hasUseBetween(positions []token.Pos, after, before token.Pos) bool {
	for _, usePos := range positions {
		if usePos > after && (before == token.NoPos || usePos < before) {
			return true
		}
	}
	return false
}

func (facts repositoryContractPaginatedListOffsetFacts) exprContainsBaselineIdent(expr ast.Expr, baselineNames map[string]struct{}, before token.Pos, seen map[string]struct{}) bool {
	if len(baselineNames) == 0 {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		ident, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if _, ok := baselineNames[ident.Name]; ok {
			found = true
			return false
		}
		alias, ok := facts.exprAliasBefore(ident.Name, before)
		if !ok {
			return true
		}
		if seen == nil {
			seen = make(map[string]struct{})
		}
		if _, ok := seen[ident.Name]; ok {
			return true
		}
		seen[ident.Name] = struct{}{}
		if facts.exprContainsBaselineIdent(alias, baselineNames, before, seen) {
			found = true
			return false
		}
		return true
	})
	return found
}

func (facts repositoryContractPaginatedListOffsetFacts) exprAliasBefore(name string, before token.Pos) (ast.Expr, bool) {
	assignments := facts.exprAliases[name]
	for i := len(assignments) - 1; i >= 0; i-- {
		if assignments[i].pos < before {
			return assignments[i].expr, assignments[i].valid
		}
	}
	return nil, false
}

func identExprs(idents []*ast.Ident) []ast.Expr {
	exprs := make([]ast.Expr, 0, len(idents))
	for _, ident := range idents {
		exprs = append(exprs, ident)
	}
	return exprs
}

func exprSource(expr ast.Expr) string {
	var buf bytes.Buffer
	if err := format.Node(&buf, token.NewFileSet(), expr); err != nil {
		return "<expr>"
	}
	return buf.String()
}

type repositoryContractHelperAssertion struct {
	paramIndex int
	literal    string
}

func repositoryContractHelperAssertions(fileAST *ast.File, packageIntConstants, packageStringValues, packageRepoTypes map[string]string) map[string][]repositoryContractHelperAssertion {
	helpers := make(map[string][]repositoryContractHelperAssertion)
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Type == nil || fn.Type.Params == nil {
			continue
		}
		paramIndexes := functionParamIndexes(fn.Type.Params)
		if len(paramIndexes) == 0 {
			continue
		}
		facts := collectRepositoryContractListIsolationFacts(fn, packageIntConstants, packageStringValues, packageRepoTypes)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			binary, ok := n.(*ast.BinaryExpr)
			if !ok || !isComparisonOperator(binary.Op) {
				return true
			}
			paramName, literal, ok := parameterLiteralComparison(binary, facts)
			if !ok {
				return true
			}
			paramIndex, ok := paramIndexes[paramName]
			if !ok {
				return true
			}
			helpers[fn.Name.Name] = append(helpers[fn.Name.Name], repositoryContractHelperAssertion{
				paramIndex: paramIndex,
				literal:    literal,
			})
			return true
		})
	}
	return helpers
}

func functionParamIndexes(params *ast.FieldList) map[string]int {
	indexes := make(map[string]int)
	index := 0
	for _, field := range params.List {
		for _, name := range field.Names {
			indexes[name.Name] = index
			index++
		}
	}
	return indexes
}

func parameterLiteralComparison(binary *ast.BinaryExpr, facts repositoryContractListIsolationFacts) (paramName, literal string, ok bool) {
	if ident, identOK := binary.X.(*ast.Ident); identOK {
		if literal, ok := facts.positiveIntegerValue(binary.Y); ok {
			return ident.Name, literal, true
		}
	}
	if ident, identOK := binary.Y.(*ast.Ident); identOK {
		if literal, ok := facts.positiveIntegerValue(binary.X); ok {
			return ident.Name, literal, true
		}
	}
	return "", "", false
}

func repositoryContractPackageFacts(fileAST *ast.File) (map[string]string, map[string]string, map[string]string) {
	intConstants := make(map[string]string)
	stringValues := make(map[string]string)
	repoTypes := make(map[string]string)
	for _, decl := range fileAST.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		switch genDecl.Tok {
		case token.CONST, token.VAR:
		default:
			continue
		}
		for _, spec := range genDecl.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range valueSpec.Names {
				if i >= len(valueSpec.Values) {
					continue
				}
				if literal, ok := positiveIntegerLiteral(valueSpec.Values[i]); ok {
					intConstants[name.Name] = literal
				}
				if value, ok := stringLiteralValue(valueSpec.Values[i]); ok {
					stringValues[name.Name] = value
				}
				if repoType, ok := newRepositoryType(valueSpec.Values[i]); ok {
					repoTypes[name.Name] = repoType
				}
			}
		}
	}
	return intConstants, stringValues, repoTypes
}

type repositoryContractListIsolationFacts struct {
	assignments   map[string][]repositoryContractListTotalAssignment
	intConstants  map[string]string
	repoTypes     map[string]string
	stringValues  map[string]string
	totalAliases  map[string]string
	totalVarNames map[string]struct{}
}

type repositoryContractListTotalAssignment struct {
	pos                 token.Pos
	repositoryWideTotal bool
}

func collectRepositoryContractListIsolationFacts(fn *ast.FuncDecl, packageIntConstants, packageStringValues, packageRepoTypes map[string]string) repositoryContractListIsolationFacts {
	facts := repositoryContractListIsolationFacts{
		assignments:   make(map[string][]repositoryContractListTotalAssignment),
		intConstants:  copyStringMap(packageIntConstants),
		repoTypes:     copyStringMap(packageRepoTypes),
		stringValues:  copyStringMap(packageStringValues),
		totalAliases:  make(map[string]string),
		totalVarNames: make(map[string]struct{}),
	}
	facts.recordRepositoryParameters(fn.Type)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.DeclStmt:
			facts.recordConstDecl(node)
		case *ast.AssignStmt:
			facts.recordAssign(node)
		case *ast.ValueSpec:
			facts.recordValueSpec(node)
		}
		return true
	})
	return facts
}

func (facts repositoryContractListIsolationFacts) recordRepositoryParameters(fnType *ast.FuncType) {
	if fnType == nil || fnType.Params == nil {
		return
	}
	for _, field := range fnType.Params.List {
		repoType, ok := repositoryTypeName(field.Type)
		if !ok {
			continue
		}
		for _, name := range field.Names {
			facts.repoTypes[name.Name] = repoType
		}
	}
}

func repositoryTypeName(expr ast.Expr) (string, bool) {
	switch typed := expr.(type) {
	case *ast.StarExpr:
		return repositoryTypeName(typed.X)
	case *ast.Ident:
		if strings.HasSuffix(typed.Name, "Repository") {
			return typed.Name, true
		}
	}
	return "", false
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func (facts repositoryContractListIsolationFacts) recordConstDecl(stmt *ast.DeclStmt) {
	decl, ok := stmt.Decl.(*ast.GenDecl)
	if !ok || decl.Tok != token.CONST {
		return
	}
	for _, spec := range decl.Specs {
		valueSpec, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range valueSpec.Names {
			if i >= len(valueSpec.Values) {
				continue
			}
			if literal, ok := positiveIntegerLiteral(valueSpec.Values[i]); ok {
				facts.intConstants[name.Name] = literal
			}
			if value, ok := stringLiteralValue(valueSpec.Values[i]); ok {
				facts.stringValues[name.Name] = value
			}
		}
	}
}

func (facts repositoryContractListIsolationFacts) recordValueSpec(spec *ast.ValueSpec) {
	repositoryWideResultIndex := -1
	if len(spec.Values) == 1 {
		if call, ok := spec.Values[0].(*ast.CallExpr); ok {
			repositoryWideResultIndex = facts.repositoryWideTotalResultIndex(call, len(spec.Names))
		}
	}
	for i, name := range spec.Names {
		if i < len(spec.Values) {
			facts.recordSingleValueAssignment(name.Name, spec.Values[i])
		} else {
			facts.recordZeroValueSpec(name.Name, spec.Type)
		}
		_, aliasTainted := facts.totalVarNames[name.Name]
		repositoryWideTotal := i == repositoryWideResultIndex || aliasTainted
		facts.assignments[name.Name] = append(facts.assignments[name.Name], repositoryContractListTotalAssignment{
			pos:                 spec.Pos(),
			repositoryWideTotal: repositoryWideTotal,
		})
		if i == repositoryWideResultIndex {
			facts.totalVarNames[name.Name] = struct{}{}
		}
	}
}

func (facts repositoryContractListIsolationFacts) recordZeroValueSpec(name string, expr ast.Expr) {
	if expr == nil {
		return
	}
	if repoType, ok := repositoryTypeName(expr); ok {
		facts.repoTypes[name] = repoType
		return
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return
	}
	if ident.Name == "string" {
		facts.stringValues[name] = ""
	}
}

func (facts repositoryContractListIsolationFacts) recordAssign(assign *ast.AssignStmt) {
	repositoryWideResultIndex := -1
	if len(assign.Rhs) == 1 {
		if call, ok := assign.Rhs[0].(*ast.CallExpr); ok {
			repositoryWideResultIndex = facts.repositoryWideTotalResultIndex(call, len(assign.Lhs))
		}
	}
	for i, lhs := range assign.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}

		if i < len(assign.Rhs) {
			facts.recordSingleValueAssignment(ident.Name, assign.Rhs[i])
		}
		_, aliasTainted := facts.totalVarNames[ident.Name]
		repositoryWideTotal := i == repositoryWideResultIndex || aliasTainted
		facts.assignments[ident.Name] = append(facts.assignments[ident.Name], repositoryContractListTotalAssignment{
			pos:                 assign.Pos(),
			repositoryWideTotal: repositoryWideTotal,
		})
		if i == repositoryWideResultIndex {
			facts.totalVarNames[ident.Name] = struct{}{}
		}
	}
}

func (facts repositoryContractListIsolationFacts) recordSingleValueAssignment(name string, rhs ast.Expr) {
	if literal, ok := positiveIntegerLiteral(rhs); ok {
		facts.intConstants[name] = literal
		delete(facts.totalAliases, name)
		delete(facts.totalVarNames, name)
		return
	}
	if value, ok := stringLiteralValue(rhs); ok {
		facts.stringValues[name] = value
		delete(facts.totalAliases, name)
		delete(facts.totalVarNames, name)
		return
	}
	if repoType, ok := newRepositoryType(rhs); ok {
		facts.repoTypes[name] = repoType
		delete(facts.totalAliases, name)
		delete(facts.totalVarNames, name)
		return
	}
	if ident, ok := rhs.(*ast.Ident); ok {
		if repoType, repoAlias := facts.repoTypes[ident.Name]; repoAlias {
			facts.repoTypes[name] = repoType
			delete(facts.totalAliases, name)
			delete(facts.totalVarNames, name)
			return
		}
		if _, tainted := facts.totalVarNames[ident.Name]; tainted {
			facts.totalAliases[name] = ident.Name
			facts.totalVarNames[name] = struct{}{}
			return
		}
		if root, tainted := facts.totalAliases[ident.Name]; tainted {
			facts.totalAliases[name] = root
			facts.totalVarNames[name] = struct{}{}
			return
		}
	}
	delete(facts.totalAliases, name)
	delete(facts.totalVarNames, name)
	delete(facts.repoTypes, name)
}

func newRepositoryType(expr ast.Expr) (string, bool) {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return "", false
	}
	const prefix = "New"
	if !strings.HasPrefix(ident.Name, prefix) || !strings.HasSuffix(ident.Name, "Repository") {
		return "", false
	}
	return strings.TrimPrefix(ident.Name, prefix), true
}

func (facts repositoryContractListIsolationFacts) repositoryWideTotalResultIndex(call *ast.CallExpr, lhsCount int) int {
	selector, receiverType, ok := facts.repositoryCallSelector(call)
	if !ok {
		return -1
	}
	switch selector.Sel.Name {
	case "List":
		if lhsCount >= 3 && repositoryListRequiresBaseline(receiverType) {
			return 1
		}
	case "ListRecent":
		if lhsCount >= 3 && receiverType == "RecommendationRepository" && facts.lastArgumentResolvesToEmptyString(call) {
			return 1
		}
	case "CountTotal":
		if lhsCount >= 2 && receiverType == "BookRepository" {
			return 0
		}
	case "UnreadCount":
		if lhsCount >= 2 && receiverType == "NotificationRepository" {
			return 0
		}
	}
	return -1
}

func (facts repositoryContractListIsolationFacts) repositoryCallSelector(call *ast.CallExpr) (*ast.SelectorExpr, string, bool) {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil, "", false
	}
	if ident, ok := selector.X.(*ast.Ident); ok {
		repoType, ok := facts.repoTypes[ident.Name]
		return selector, repoType, ok
	}
	if repoType, ok := newRepositoryType(selector.X); ok {
		return selector, repoType, true
	}
	return nil, "", false
}

func repositoryListRequiresBaseline(receiverType string) bool {
	switch receiverType {
	case "AuthorRepository",
		"BackupRepository",
		"ContactRepository",
		"ImportHistoryRepository",
		"NotificationRepository":
		// NOTE: ReadingStatusRepository, UserRatingRepository, and
		// UserReviewRepository were removed from this set in Phase 5. Their
		// List/ListByStatus/CountByStatus now take a leading userID and filter
		// by user_id, so they are no longer repository-wide: a fresh per-user
		// contract scope cannot observe other users' rows or seed decoys. The
		// per-user contract tests assert exact per-user totals and positional
		// page order, which is deterministic precisely because the result is
		// scoped to the seeded contract user.
		return true
	default:
		return false
	}
}

func (facts repositoryContractListIsolationFacts) lastArgumentResolvesToEmptyString(call *ast.CallExpr) bool {
	if len(call.Args) == 0 {
		return false
	}
	value, ok := facts.stringValue(call.Args[len(call.Args)-1])
	return ok && value == ""
}

func (facts repositoryContractListIsolationFacts) stringValue(expr ast.Expr) (string, bool) {
	if value, ok := stringLiteralValue(expr); ok {
		return value, true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return "", false
	}
	value, ok := facts.stringValues[ident.Name]
	return value, ok
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	return value, err == nil
}

func latestRepositoryWideTotalAssignment(assignments []repositoryContractListTotalAssignment, before token.Pos) bool {
	for i := len(assignments) - 1; i >= 0; i-- {
		if assignments[i].pos < before {
			return assignments[i].repositoryWideTotal
		}
	}
	return false
}

func repositoryWideTotalLiteralComparison(binary *ast.BinaryExpr, facts repositoryContractListIsolationFacts) (varName, literal string, ok bool) {
	if ident, identOK := binary.X.(*ast.Ident); identOK {
		if literal, ok := facts.positiveIntegerValue(binary.Y); ok {
			return ident.Name, literal, true
		}
	}
	if ident, identOK := binary.Y.(*ast.Ident); identOK {
		if literal, ok := facts.positiveIntegerValue(binary.X); ok {
			return ident.Name, literal, true
		}
	}
	return "", "", false
}

func repositoryWideTotalCallAssertion(call *ast.CallExpr, facts repositoryContractListIsolationFacts) (taintedVar, literal string, ok bool) {
	if isTestingDiagnosticCall(call) {
		return "", "", false
	}
	if _, _, isRepositoryCall := facts.repositoryCallSelector(call); isRepositoryCall {
		return "", "", false
	}
	var foundTainted string
	var foundLiteral string
	for _, arg := range call.Args {
		if ident, identOK := arg.(*ast.Ident); identOK {
			if latestRepositoryWideTotalAssignment(facts.assignments[ident.Name], call.Pos()) && foundTainted == "" {
				foundTainted = ident.Name
			}
		}
		if literal, literalOK := facts.positiveIntegerValue(arg); literalOK && foundLiteral == "" {
			foundLiteral = literal
		}
	}
	return foundTainted, foundLiteral, foundTainted != "" && foundLiteral != ""
}

func repositoryWideTotalHelperAssertion(call *ast.CallExpr, facts repositoryContractListIsolationFacts, helpers map[string][]repositoryContractHelperAssertion) (taintedVar, literal string, ok bool) {
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return "", "", false
	}
	assertions := helpers[ident.Name]
	if len(assertions) == 0 {
		return "", "", false
	}
	for _, assertion := range assertions {
		if assertion.paramIndex >= len(call.Args) {
			continue
		}
		argIdent, ok := call.Args[assertion.paramIndex].(*ast.Ident)
		if !ok {
			continue
		}
		if latestRepositoryWideTotalAssignment(facts.assignments[argIdent.Name], call.Pos()) {
			return argIdent.Name, assertion.literal, true
		}
	}
	return "", "", false
}

func isTestingDiagnosticCall(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	receiver, ok := selector.X.(*ast.Ident)
	if !ok || receiver.Name != "t" {
		return false
	}
	switch selector.Sel.Name {
	case "Error", "Errorf", "Fatal", "Fatalf", "Log", "Logf":
		return true
	default:
		return false
	}
}

func (facts repositoryContractListIsolationFacts) positiveIntegerValue(expr ast.Expr) (string, bool) {
	if literal, ok := positiveIntegerLiteral(expr); ok {
		return literal, true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return "", false
	}
	literal, ok := facts.intConstants[ident.Name]
	return literal, ok
}

func positiveIntegerLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.INT {
		return "", false
	}
	value, err := strconv.ParseInt(lit.Value, 0, 64)
	if err != nil || value <= 0 {
		return "", false
	}
	return lit.Value, true
}

func isComparisonOperator(op token.Token) bool {
	switch op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		return true
	default:
		return false
	}
}

func TestRepositoryContractListTotalViolations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		src            string
		wantViolations int
	}{
		{
			name: "flags package constants",
			src: `package db

const packageWantTotal = 4

func TestPackageConst(t *testing.T) {
	repo := NewNotificationRepository(database)
	_, listedTotal, err := repo.List(ctx, userID, 100, 0, false)
	_, _ = listedTotal, err
	if listedTotal != packageWantTotal {
		t.Fatal()
	}
}`,
			wantViolations: 1,
		},
		{
			name: "flags var repositories var multi return and repository parameters",
			src: `package db

func TestVarShapes(t *testing.T) {
	var repo = NewNotificationRepository(database)
	var _, listedTotal, err = repo.List(ctx, userID, 100, 0, false)
	_ = err
	if listedTotal != 4 {
		t.Fatal()
	}
	assertNotificationTotal(t, repo)
}

func assertNotificationTotal(t *testing.T, repo *NotificationRepository) {
	_, unreadTotal, err := repo.List(ctx, userID, 100, 0, true)
	_ = err
	if unreadTotal != 3 {
		t.Fatal()
	}
}`,
			wantViolations: 2,
		},
		{
			name: "flags zero string source receiver aliases and helper body assertions",
			src: `package db

func TestAliasesAndHelpers(t *testing.T) {
	repo := NewNotificationRepository(database)
	other := repo
	_, total, err := other.List(ctx, userID, 100, 0, false)
	_ = err
	if total != 4 {
		t.Fatal()
	}
	recs := NewRecommendationRepository(database)
	var source string
	_, recentTotal, err := recs.ListRecent(ctx, userID, 100, 0, source)
	_ = err
	if recentTotal != 2 {
		t.Fatal()
	}
	_, unreadTotal, err := repo.List(ctx, userID, 100, 0, true)
	_ = err
	assertTotal(t, unreadTotal)
}

func assertTotal(t *testing.T, got int) {
	if got != 3 {
		t.Fatal()
	}
}`,
			wantViolations: 3,
		},
		{
			name: "flags hardcoded repository wide totals",
			src: `package db

func TestBad(t *testing.T) {
	repo := NewNotificationRepository(database)
	listed, listedTotal, err := repo.List(ctx, userID, 100, 0, false)
	_, _, _ = listed, listedTotal, err
	if listedTotal != 4 {
		t.Fatal()
	}
	unreadBefore, err := repo.UnreadCount(ctx, userID)
	_, _ = unreadBefore, err
	if unreadBefore == 3 {
		t.Fatal()
	}
}`,
			wantViolations: 2,
		},
		{
			name: "allows baselines source filters and zero counts",
			src: `package db

func TestGood(t *testing.T) {
	repo := NewNotificationRepository(database)
	_, baselineTotal, err := repo.List(ctx, userID, 1, 0, false)
	_, _, _ = baselineTotal, err, repo
	listed, listedTotal, err := repo.List(ctx, userID, 100, 0, false)
	_, _, _ = listed, listedTotal, err
	if listedTotal != baselineTotal+3 {
		t.Fatal()
	}
	recs := NewRecommendationRepository(database)
	listedManual, totalManual, err := recs.ListRecent(ctx, userID, 100, 0, "contract.recommendation.manual")
	_, _, _ = listedManual, totalManual, err
	if totalManual != 1 {
		t.Fatal()
	}
	books := NewBookRepository(database)
	listedBooks, filteredTotal, err := books.List(ctx, 100, 0, BookFilter{})
	_, _, _ = listedBooks, filteredTotal, err
	if filteredTotal != 1 {
		t.Fatal()
	}
	zeroUnread, err := repo.UnreadCount(ctx, userID)
	_, _ = zeroUnread, err
	if zeroUnread != 0 {
		t.Fatal()
	}
}`,
			wantViolations: 0,
		},
		{
			name: "uses latest assignment before comparison",
			src: `package db

func TestReassignment(t *testing.T) {
	repo := NewNotificationRepository(database)
	_, total, err := repo.List(ctx, userID, 1, 0, false)
	_, _ = total, err
	total = 1
	if total != 1 {
		t.Fatal()
	}
}`,
			wantViolations: 0,
		},
		{
			name: "flags constants aliases helpers and empty source constants",
			src: `package db

func TestBypasses(t *testing.T) {
	repo := NewNotificationRepository(database)
	const wantListed = 4
	_, listedTotal, err := repo.List(ctx, userID, 100, 0, false)
	_, _ = listedTotal, err
	gotTotal := listedTotal
	if gotTotal != wantListed {
		t.Fatal()
	}
	wantUnread := 3
	unreadBefore, err := repo.UnreadCount(ctx, userID)
	_, _ = unreadBefore, err
	assertTotal(t, unreadBefore, wantUnread)
	recs := NewRecommendationRepository(database)
	allSource := ""
	_, recentTotal, err := recs.ListRecent(ctx, userID, 100, 0, allSource)
	_, _ = recentTotal, err
	if recentTotal > 2 {
		t.Fatal()
	}
}`,
			wantViolations: 3,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := repositoryContractListTotalViolationsFromSource(t, tc.name+".go", tc.src)
			if len(got) != tc.wantViolations {
				t.Fatalf("violations len = %d, want %d: %+v", len(got), tc.wantViolations, got)
			}
		})
	}
}

func TestRepositoryContractPaginatedListOffsetViolations(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		src            string
		wantViolations int
	}{
		{
			name: "flags hardcoded positional offsets after baseline",
			src: `package db

func TestBad(t *testing.T) {
	repo := NewImportHistoryRepository(database)
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	_, _ = baselineTotal, err
	page, total, err := repo.List(ctx, 2, 0)
	_, _, _ = total, err, page[0]
	page, total, err = repo.List(ctx, 2, 2)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 2,
		},
		{
			name: "flags positional repository page without baseline",
			src: `package db

func TestNoBaseline(t *testing.T) {
	repo := NewImportHistoryRepository(database)
	page, total, err := repo.List(ctx, 2, 0)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 1,
		},
		{
			name: "does not treat prior page total as baseline",
			src: `package db

func TestPageTotalIsNotBaseline(t *testing.T) {
	repo := NewImportHistoryRepository(database)
	page, total, err := repo.List(ctx, 2, 0)
	_, _, _ = total, err, page
	page, total, err = repo.List(ctx, 2, total)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 1,
		},
		{
			name: "flags inline repository constructors",
			src: `package db

func TestInlineConstructor(t *testing.T) {
	_, baselineTotal, err := NewImportHistoryRepository(database).List(ctx, 1, 0)
	_, _ = baselineTotal, err
	page, total, err := NewImportHistoryRepository(database).List(ctx, 2, 0)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 1,
		},
		{
			name: "flags hardcoded offset alias",
			src: `package db

func TestBadAlias(t *testing.T) {
	repo := NewImportHistoryRepository(database)
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	_, _ = baselineTotal, err
	offset := 0
	page, total, err := repo.List(ctx, 2, offset)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 1,
		},
		{
			name: "uses alias value at list call position",
			src: `package db

func TestBadAliasReassignedLater(t *testing.T) {
	repo := NewImportHistoryRepository(database)
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	_, _ = baselineTotal, err
	offset := 0
	page, total, err := repo.List(ctx, 2, offset)
	offset = baselineTotal
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 1,
		},
		{
			name: "allows page variable reuse after reassignment",
			src: `package db

func TestPageReuse(t *testing.T) {
	repo := NewImportHistoryRepository(database)
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	_, _ = baselineTotal, err
	page, total, err := repo.List(ctx, 2, 0)
	_, _, _ = total, err, page
	page, total, err = repo.List(ctx, 2, baselineTotal)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 0,
		},
		{
			name: "allows baseline offsets and aliases",
			src: `package db

func TestGood(t *testing.T) {
	repo := NewImportHistoryRepository(database)
	_, baselineTotal, err := repo.List(ctx, 1, 0)
	_, _ = baselineTotal, err
	page, total, err := repo.List(ctx, 2, baselineTotal)
	_, _, _ = total, err, page[0]
	offset := baselineTotal + 2
	page, total, err = repo.List(ctx, 2, offset)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 0,
		},
		{
			name: "allows broad fetch with contract filtering and no positional indexing",
			src: `package db

func TestFilter(t *testing.T) {
	repo := NewNotificationRepository(database)
	_, baselineTotal, err := repo.List(ctx, userID, 1, 0, false)
	_, _ = baselineTotal, err
	listed, listedTotal, err := repo.List(ctx, userID, 100, 0, false)
	contractListed := filterNotificationContractRows(listed)
	_, _, _ = listedTotal, err, contractListed
}`,
			wantViolations: 0,
		},
		{
			name: "keeps notification unread filters separate",
			src: `package db

func TestNotificationFilters(t *testing.T) {
	repo := NewNotificationRepository(database)
	_, baselineTotal, err := repo.List(ctx, userID, 1, 0, false)
	_, _ = baselineTotal, err
	_, baselineUnreadTotal, err := repo.List(ctx, userID, 1, 0, true)
	_, _ = baselineUnreadTotal, err
	unreadPage, unreadTotal, err := repo.List(ctx, userID, 2, baselineTotal, true)
	_, _, _ = unreadTotal, err, unreadPage[0]
}`,
			wantViolations: 1,
		},
		{
			name: "allows matching notification unread baseline",
			src: `package db

func TestNotificationFiltersGood(t *testing.T) {
	repo := NewNotificationRepository(database)
	_, baselineUnreadTotal, err := repo.List(ctx, userID, 1, 0, true)
	_, _ = baselineUnreadTotal, err
	unreadPage, unreadTotal, err := repo.List(ctx, userID, 2, baselineUnreadTotal, true)
	_, _, _ = unreadTotal, err, unreadPage[0]
}`,
			wantViolations: 0,
		},
		{
			name: "allows isolated recommendation source filters",
			src: `package db

func TestRecommendationSourceFilter(t *testing.T) {
	repo := NewRecommendationRepository(database)
	_, baselineTotal, err := repo.ListRecent(ctx, userID, 1, 0, "")
	_, _ = baselineTotal, err
	page, total, err := repo.ListRecent(ctx, userID, 2, 0, "contract.recommendation.manual")
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 0,
		},
		{
			name: "flags package empty recommendation source",
			src: `package db

const allRecommendationSources = ""

func TestRecommendationAllSource(t *testing.T) {
	repo := NewRecommendationRepository(database)
	_, baselineTotal, err := repo.ListRecent(ctx, userID, 1, 0, allRecommendationSources)
	_, _ = baselineTotal, err
	page, total, err := repo.ListRecent(ctx, userID, 2, 0, allRecommendationSources)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 1,
		},
		{
			name: "flags local alias to package empty recommendation source",
			src: `package db

const allRecommendationSources = ""

func TestRecommendationAllSourceAlias(t *testing.T) {
	repo := NewRecommendationRepository(database)
	source := allRecommendationSources
	_, baselineTotal, err := repo.ListRecent(ctx, userID, 1, 0, source)
	_, _ = baselineTotal, err
	page, total, err := repo.ListRecent(ctx, userID, 2, 0, source)
	_, _, _ = total, err, page[0]
}`,
			wantViolations: 1,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := repositoryContractPaginatedListOffsetViolationsFromSource(t, tc.name+".go", tc.src)
			if len(got) != tc.wantViolations {
				t.Fatalf("violations len = %d, want %d: %+v", len(got), tc.wantViolations, got)
			}
		})
	}
}

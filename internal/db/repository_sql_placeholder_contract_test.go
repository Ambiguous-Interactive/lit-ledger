package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/db/dialect"
	"github.com/wallstop/lit-ledger/internal/testutil"
)

// TestRepositorySQLCallPlaceholdersGoThroughDialectRewriter prevents a
// common Postgres portability regression: passing SQLite-shaped "?"
// placeholders directly to database/sql query methods. Repository SQL may use
// "?" as its authoring form, but it must route those queries through
// Dialect().RewritePlaceholders before execution.
func TestRepositorySQLCallPlaceholdersGoThroughDialectRewriter(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{
		ExtraSkipDirs: []string{"dialect"},
	})

	packageConstants := repositorySQLPackageStringConstants(t, files)
	var violations []string
	for _, path := range files {
		violations = append(violations, repositorySQLRawPlaceholderCallViolations(t, path, packageConstants)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"repository SQL calls passed raw bindable ? placeholders without dialect rewriting:\n%s\n\nFix: assign query := db.Dialect().RewritePlaceholders(sql) before Exec/Query/QueryRow/Prepare, or pass Dialect().RewritePlaceholders(...) directly.",
			strings.Join(violations, "\n"),
		)
	}
}

var repositorySQLRawDoNothingUpsertPattern = regexp.MustCompile(`(?is)\bON\s+CONFLICT\b.*\bDO\s+NOTHING\b`)

// TestRepositorySQLDoNothingUpsertsUseDialectHelper prevents direct raw
// ON CONFLICT ... DO NOTHING fragments from bypassing the dialect helper.
func TestRepositorySQLDoNothingUpsertsUseDialectHelper(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{
		ExtraSkipDirs: []string{"dialect"},
	})

	packageConstants := repositorySQLPackageStringConstants(t, files)
	var violations []string
	for _, path := range files {
		violations = append(violations, repositorySQLRawDoNothingUpsertViolations(t, path, packageConstants)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"repository SQL contains raw ON CONFLICT ... DO NOTHING fragments:\n%s\n\nFix: compose the fragment with db.Dialect().OnConflictDoNothing(target).",
			strings.Join(violations, "\n"),
		)
	}
}

func TestRepositorySQLDoNothingConflictTargetsIncludeLeadingSpace(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{
		ExtraSkipDirs: []string{"dialect"},
	})

	var violations []string
	for _, path := range files {
		violations = append(violations, repositorySQLDoNothingConflictTargetSpacingViolations(t, path)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"repository OnConflictDoNothing conflict targets must be empty or include the documented leading space:\n%s",
			strings.Join(violations, "\n"),
		)
	}
}

func TestRepositorySQLRewriteHelpersDelegateToDialect(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{
		ExtraSkipDirs: []string{"dialect"},
	})

	helperCount := 0
	var violations []string
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		for _, decl := range fileAST.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "rewrite" || fn.Recv == nil || fn.Body == nil {
				continue
			}
			helperCount++
			if !repositorySQLRewriteHelperReturnsDialectRewrite(fn) {
				pos := fset.Position(fn.Pos())
				violations = append(violations, pos.String()+": rewrite helper must return Dialect().RewritePlaceholders(query)")
			}
		}
	}

	if helperCount == 0 {
		t.Fatal("expected at least one repository rewrite helper; the contract is no longer protecting anything")
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("repository rewrite helper contract violations:\n%s", strings.Join(violations, "\n"))
	}
}

func repositorySQLRewriteHelperReturnsDialectRewrite(fn *ast.FuncDecl) bool {
	if fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 || len(fn.Type.Params.List[0].Names) != 1 {
		return false
	}
	inputName := fn.Type.Params.List[0].Names[0].Name
	if inputName == "" || inputName == "_" {
		return false
	}

	foundReturn := false
	allReturnsRewrite := true
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		ret, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		foundReturn = true
		if len(ret.Results) != 1 || !repositorySQLIsDialectRewriteOfIdent(ret.Results[0], inputName) {
			allReturnsRewrite = false
		}
		return true
	})
	return foundReturn && allReturnsRewrite
}

func repositorySQLIsDialectRewriteOfIdent(expr ast.Expr, identName string) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || !repositorySQLIsDialectRewriteCall(call) || len(call.Args) != 1 {
		return false
	}
	ident, ok := call.Args[0].(*ast.Ident)
	return ok && ident.Name == identName
}

func repositorySQLRawPlaceholderCallViolations(
	t *testing.T,
	path string,
	packageConstants map[string]string,
) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	return repositorySQLRawPlaceholderCallViolationsFromAST(fset, fileAST, packageConstants, true)
}

func repositorySQLRawDoNothingUpsertViolations(
	t *testing.T,
	path string,
	packageConstants map[string]string,
) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	return repositorySQLRawDoNothingUpsertViolationsFromAST(fset, fileAST, packageConstants, true)
}

func repositorySQLDoNothingConflictTargetSpacingViolations(t *testing.T, path string) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	var violations []string
	ast.Inspect(fileAST, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || !repositorySQLIsOnConflictDoNothingCall(call) || len(call.Args) != 1 {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		target, err := strconv.Unquote(lit.Value)
		if err != nil || target == "" || strings.HasPrefix(target, " ") {
			return true
		}
		pos := fset.Position(lit.Pos())
		violations = append(violations, pos.String()+": conflict target "+strconv.Quote(target)+" must include a leading space")
		return true
	})
	return violations
}

func repositorySQLRawPlaceholderCallViolationsFromAST(
	fset *token.FileSet,
	fileAST *ast.File,
	packageConstants map[string]string,
	includePositions bool,
) []string {
	scanner := repositorySQLPlaceholderCallScanner{
		fset:             fset,
		includePositions: includePositions,
	}
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		scanner.scanBlock(fn.Body, repositorySQLCopyStringMap(packageConstants))
	}

	return scanner.violations
}

func repositorySQLRawDoNothingUpsertViolationsFromAST(
	fset *token.FileSet,
	fileAST *ast.File,
	packageConstants map[string]string,
	includePositions bool,
) []string {
	scanner := repositorySQLDoNothingUpsertScanner{
		fset:             fset,
		packageConstants: packageConstants,
		includePositions: includePositions,
	}
	for _, decl := range fileAST.Decls {
		scanner.scanDecl(decl)
	}
	return uniqueStrings(scanner.violations)
}

type repositorySQLDoNothingUpsertScanner struct {
	fset             *token.FileSet
	packageConstants map[string]string
	includePositions bool
	violations       []string
}

func (s *repositorySQLDoNothingUpsertScanner) scanDecl(decl ast.Decl) {
	switch node := decl.(type) {
	case *ast.GenDecl:
		for _, specNode := range node.Specs {
			spec, ok := specNode.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, value := range spec.Values {
				s.scanExpr(value)
			}
		}
	case *ast.FuncDecl:
		s.scanBlock(node.Body)
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanBlock(block *ast.BlockStmt) {
	if block == nil {
		return
	}
	for _, stmt := range block.List {
		s.scanStmt(stmt)
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanStmt(stmt ast.Stmt) {
	switch node := stmt.(type) {
	case nil:
	case *ast.BlockStmt:
		s.scanBlock(node)
	case *ast.AssignStmt:
		for _, expr := range node.Rhs {
			s.scanExpr(expr)
		}
	case *ast.DeclStmt:
		s.scanDecl(node.Decl)
	case *ast.ExprStmt:
		s.scanExpr(node.X)
	case *ast.ReturnStmt:
		for _, expr := range node.Results {
			s.scanExpr(expr)
		}
	case *ast.IfStmt:
		s.scanStmt(node.Init)
		s.scanExpr(node.Cond)
		s.scanBlock(node.Body)
		s.scanStmt(node.Else)
	case *ast.ForStmt:
		s.scanStmt(node.Init)
		s.scanExpr(node.Cond)
		s.scanStmt(node.Post)
		s.scanBlock(node.Body)
	case *ast.RangeStmt:
		s.scanExpr(node.X)
		s.scanBlock(node.Body)
	case *ast.SwitchStmt:
		s.scanStmt(node.Init)
		s.scanExpr(node.Tag)
		s.scanCaseClauses(node.Body)
	case *ast.TypeSwitchStmt:
		s.scanStmt(node.Init)
		s.scanStmt(node.Assign)
		s.scanCaseClauses(node.Body)
	case *ast.SelectStmt:
		if node.Body == nil {
			return
		}
		for _, stmt := range node.Body.List {
			clause, ok := stmt.(*ast.CommClause)
			if !ok {
				continue
			}
			s.scanStmt(clause.Comm)
			for _, bodyStmt := range clause.Body {
				s.scanStmt(bodyStmt)
			}
		}
	case *ast.GoStmt:
		s.scanExpr(node.Call)
	case *ast.DeferStmt:
		s.scanExpr(node.Call)
	case *ast.SendStmt:
		s.scanExpr(node.Chan)
		s.scanExpr(node.Value)
	case *ast.LabeledStmt:
		s.scanStmt(node.Stmt)
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanCaseClauses(block *ast.BlockStmt) {
	if block == nil {
		return
	}
	for _, stmt := range block.List {
		clause, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		for _, expr := range clause.List {
			s.scanExpr(expr)
		}
		for _, bodyStmt := range clause.Body {
			s.scanStmt(bodyStmt)
		}
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanExpr(expr ast.Expr) {
	if expr == nil {
		return
	}
	if call, ok := expr.(*ast.CallExpr); ok && repositorySQLIsOnConflictDoNothingCall(call) {
		return
	}
	if value, ok := repositorySQLConstStringValue(expr, s.packageConstants); ok &&
		repositorySQLRawDoNothingUpsertPattern.MatchString(value) {
		message := "raw DO NOTHING upsert fragment: " + strconv.Quote(firstLine(value))
		if s.includePositions {
			pos := s.fset.Position(expr.Pos())
			message = pos.String() + ": " + message
		}
		s.violations = append(s.violations, message)
		return
	}

	switch node := expr.(type) {
	case *ast.BinaryExpr:
		s.scanExpr(node.X)
		s.scanExpr(node.Y)
	case *ast.CallExpr:
		s.scanExpr(node.Fun)
		for _, arg := range node.Args {
			s.scanExpr(arg)
		}
	case *ast.CompositeLit:
		for _, elt := range node.Elts {
			s.scanExpr(elt)
		}
	case *ast.FuncLit:
		s.scanBlock(node.Body)
	case *ast.IndexExpr:
		s.scanExpr(node.X)
		s.scanExpr(node.Index)
	case *ast.IndexListExpr:
		s.scanExpr(node.X)
		for _, index := range node.Indices {
			s.scanExpr(index)
		}
	case *ast.KeyValueExpr:
		s.scanExpr(node.Key)
		s.scanExpr(node.Value)
	case *ast.ParenExpr:
		s.scanExpr(node.X)
	case *ast.SelectorExpr:
		s.scanExpr(node.X)
	case *ast.SliceExpr:
		s.scanExpr(node.X)
		s.scanExpr(node.Low)
		s.scanExpr(node.High)
		s.scanExpr(node.Max)
	case *ast.StarExpr:
		s.scanExpr(node.X)
	case *ast.UnaryExpr:
		s.scanExpr(node.X)
	}
}

func repositorySQLPackageStringConstants(t *testing.T, files []string) map[string]string {
	t.Helper()

	values := map[string]string{}
	for {
		before := len(values)
		for _, path := range files {
			fset := token.NewFileSet()
			fileAST, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parser.ParseFile(%q): %v", path, err)
			}
			values = repositorySQLStringConstants(fileAST, values)
		}
		if len(values) == before {
			return values
		}
	}
}

func repositorySQLStringConstants(fileAST *ast.File, seed map[string]string) map[string]string {
	values := make(map[string]string, len(seed))
	for name, value := range seed {
		values[name] = value
	}
	for _, decl := range fileAST.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		var previousValues []ast.Expr
		for _, specNode := range gen.Specs {
			spec, ok := specNode.(*ast.ValueSpec)
			if !ok {
				continue
			}
			specValues := spec.Values
			if len(specValues) == 0 {
				specValues = previousValues
			} else {
				previousValues = spec.Values
			}
			for i, name := range spec.Names {
				if name.Name == "_" || i >= len(specValues) {
					continue
				}
				if value, ok := repositorySQLConstStringValue(specValues[i], values); ok {
					values[name.Name] = value
				}
			}
		}
	}
	return values
}

func repositorySQLConstStringValue(expr ast.Expr, constants map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(e.Value)
		return value, err == nil
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		left, ok := repositorySQLConstStringValue(e.X, constants)
		if !ok {
			return "", false
		}
		right, ok := repositorySQLConstStringValue(e.Y, constants)
		if !ok {
			return "", false
		}
		return left + right, true
	case *ast.Ident:
		value, ok := constants[e.Name]
		return value, ok
	case *ast.ParenExpr:
		return repositorySQLConstStringValue(e.X, constants)
	default:
		return "", false
	}
}

type repositorySQLPlaceholderCallScanner struct {
	fset             *token.FileSet
	includePositions bool
	violations       []string
}

func (s *repositorySQLPlaceholderCallScanner) scanBlock(block *ast.BlockStmt, constants map[string]string) {
	for _, stmt := range block.List {
		s.scanStmt(stmt, constants)
	}
}

func (s *repositorySQLPlaceholderCallScanner) scanStmt(stmt ast.Stmt, constants map[string]string) {
	switch node := stmt.(type) {
	case *ast.AssignStmt:
		for _, expr := range node.Rhs {
			s.scanExpr(expr, constants)
		}
		applyRepositorySQLAssignments(node.Tok, node.Lhs, node.Rhs, constants)
	case *ast.DeclStmt:
		s.scanDeclStmt(node, constants)
	case *ast.ExprStmt:
		s.scanExpr(node.X, constants)
	case *ast.ReturnStmt:
		for _, expr := range node.Results {
			s.scanExpr(expr, constants)
		}
	case *ast.IfStmt:
		branchConstants := repositorySQLCopyStringMap(constants)
		if node.Init != nil {
			s.scanStmt(node.Init, branchConstants)
		}
		if node.Cond != nil {
			s.scanExpr(node.Cond, branchConstants)
		}
		bodyConstants := repositorySQLCopyStringMap(branchConstants)
		s.scanBlock(node.Body, bodyConstants)
		mergeRepositorySQLRawConstants(constants, bodyConstants)
		if node.Else != nil {
			elseConstants := repositorySQLCopyStringMap(branchConstants)
			s.scanStmt(node.Else, elseConstants)
			mergeRepositorySQLRawConstants(constants, elseConstants)
		}
	case *ast.ForStmt:
		loopConstants := repositorySQLCopyStringMap(constants)
		if node.Init != nil {
			s.scanStmt(node.Init, loopConstants)
		}
		if node.Cond != nil {
			s.scanExpr(node.Cond, loopConstants)
		}
		s.scanBlock(node.Body, repositorySQLCopyStringMap(loopConstants))
		if node.Post != nil {
			s.scanStmt(node.Post, repositorySQLCopyStringMap(loopConstants))
		}
	case *ast.RangeStmt:
		s.scanExpr(node.X, constants)
		bodyConstants := repositorySQLCopyStringMap(constants)
		clearRepositorySQLAssignedIdent(node.Key, bodyConstants)
		clearRepositorySQLAssignedIdent(node.Value, bodyConstants)
		s.scanBlock(node.Body, bodyConstants)
	case *ast.BlockStmt:
		s.scanBlock(node, constants)
	case *ast.SwitchStmt:
		switchConstants := repositorySQLCopyStringMap(constants)
		if node.Init != nil {
			s.scanStmt(node.Init, switchConstants)
		}
		if node.Tag != nil {
			s.scanExpr(node.Tag, switchConstants)
		}
		for _, stmt := range node.Body.List {
			clause, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			clauseConstants := repositorySQLCopyStringMap(switchConstants)
			for _, expr := range clause.List {
				s.scanExpr(expr, clauseConstants)
			}
			for _, bodyStmt := range clause.Body {
				s.scanStmt(bodyStmt, clauseConstants)
			}
			mergeRepositorySQLRawConstants(constants, clauseConstants)
		}
	case *ast.TypeSwitchStmt:
		switchConstants := repositorySQLCopyStringMap(constants)
		if node.Init != nil {
			s.scanStmt(node.Init, switchConstants)
		}
		if node.Assign != nil {
			s.scanStmt(node.Assign, switchConstants)
		}
		for _, stmt := range node.Body.List {
			clause, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			clauseConstants := repositorySQLCopyStringMap(switchConstants)
			for _, bodyStmt := range clause.Body {
				s.scanStmt(bodyStmt, clauseConstants)
			}
			mergeRepositorySQLRawConstants(constants, clauseConstants)
		}
	case *ast.SelectStmt:
		for _, stmt := range node.Body.List {
			clause, ok := stmt.(*ast.CommClause)
			if !ok {
				continue
			}
			clauseConstants := repositorySQLCopyStringMap(constants)
			if clause.Comm != nil {
				s.scanStmt(clause.Comm, clauseConstants)
			}
			for _, bodyStmt := range clause.Body {
				s.scanStmt(bodyStmt, clauseConstants)
			}
			mergeRepositorySQLRawConstants(constants, clauseConstants)
		}
	case *ast.GoStmt:
		s.scanExpr(node.Call, constants)
	case *ast.DeferStmt:
		s.scanExpr(node.Call, constants)
	case *ast.LabeledStmt:
		s.scanStmt(node.Stmt, constants)
	case *ast.SendStmt:
		s.scanExpr(node.Chan, constants)
		s.scanExpr(node.Value, constants)
	case *ast.IncDecStmt, *ast.BranchStmt, *ast.EmptyStmt:
	default:
		ast.Inspect(stmt, func(n ast.Node) bool {
			expr, ok := n.(ast.Expr)
			if !ok {
				return true
			}
			s.scanExpr(expr, constants)
			return false
		})
	}
}

func (s *repositorySQLPlaceholderCallScanner) scanDeclStmt(stmt *ast.DeclStmt, constants map[string]string) {
	gen, ok := stmt.Decl.(*ast.GenDecl)
	if !ok {
		return
	}
	for _, specNode := range gen.Specs {
		spec, ok := specNode.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for _, expr := range spec.Values {
			s.scanExpr(expr, constants)
		}
		for i, name := range spec.Names {
			if name.Name == "_" || i >= len(spec.Values) {
				continue
			}
			if value, ok := repositorySQLConstStringValue(spec.Values[i], constants); ok {
				constants[name.Name] = value
			} else {
				delete(constants, name.Name)
			}
		}
	}
}

func (s *repositorySQLPlaceholderCallScanner) scanExpr(expr ast.Expr, constants map[string]string) {
	ast.Inspect(expr, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		argIndex, ok := repositorySQLQueryArgIndex(call)
		if !ok || argIndex >= len(call.Args) {
			return true
		}

		queryArg := call.Args[argIndex]
		if repositorySQLIsDialectRewriteCall(queryArg) {
			return true
		}

		fragments := repositorySQLBindablePlaceholderFragments(queryArg, constants)
		if len(fragments) == 0 {
			return true
		}

		message := repositorySQLCallName(call) + " query argument contains raw placeholder fragment(s): " + strings.Join(fragments, "; ")
		if s.includePositions {
			pos := s.fset.Position(queryArg.Pos())
			message = pos.String() + ": " + message
		}
		s.violations = append(s.violations, message)
		return true
	})
}

func applyRepositorySQLAssignments(tok token.Token, lhs []ast.Expr, rhs []ast.Expr, constants map[string]string) {
	for i, left := range lhs {
		ident, ok := left.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		if i >= len(rhs) {
			delete(constants, ident.Name)
			continue
		}
		value, ok := repositorySQLConstStringValue(rhs[i], constants)
		if tok == token.ADD_ASSIGN {
			existing, hadExisting := constants[ident.Name]
			switch {
			case hadExisting && ok:
				constants[ident.Name] = existing + value
			case hadExisting:
				constants[ident.Name] = existing
			case ok:
				constants[ident.Name] = value
			default:
				delete(constants, ident.Name)
			}
			continue
		}
		if ok {
			constants[ident.Name] = value
		} else {
			delete(constants, ident.Name)
		}
	}
}

func mergeRepositorySQLRawConstants(dst, src map[string]string) {
	for name, value := range src {
		if repositorySQLHasBindableQuestionPlaceholder(value) {
			dst[name] = value
		}
	}
}

func clearRepositorySQLAssignedIdent(expr ast.Expr, constants map[string]string) {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name == "_" {
		return
	}
	delete(constants, ident.Name)
}

func repositorySQLCopyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func repositorySQLQueryArgIndex(call *ast.CallExpr) (int, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return 0, false
	}
	switch sel.Sel.Name {
	case "Exec", "Query", "QueryRow", "Prepare":
		return 0, true
	case "ExecContext", "QueryContext", "QueryRowContext", "PrepareContext":
		return 1, true
	default:
		return 0, false
	}
}

func repositorySQLCallName(call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "<unknown>"
	}
	return sel.Sel.Name
}

func repositorySQLIsDialectRewriteCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if sel.Sel.Name == "RewritePlaceholders" {
		return repositorySQLIsDialectMethodCall(sel.X, "Dialect")
	}
	if sel.Sel.Name != "rewrite" {
		return false
	}
	receiver, ok := sel.X.(*ast.Ident)
	return ok && receiver.Name == "r"
}

func repositorySQLIsOnConflictDoNothingCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "OnConflictDoNothing" && repositorySQLIsDialectMethodCall(sel.X, "Dialect")
}

func repositorySQLIsDialectMethodCall(expr ast.Expr, method string) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == method
}

func repositorySQLBindablePlaceholderFragments(expr ast.Expr, constants map[string]string) []string {
	var fragments []string
	ast.Inspect(expr, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			if repositorySQLIsDialectRewriteCall(node) {
				return false
			}
		case *ast.BasicLit:
			if node.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(node.Value)
			if err == nil && repositorySQLHasBindableQuestionPlaceholder(value) {
				fragments = append(fragments, strconv.Quote(firstLine(value)))
			}
		case *ast.Ident:
			if value, ok := constants[node.Name]; ok && repositorySQLHasBindableQuestionPlaceholder(value) {
				fragments = append(fragments, node.Name+"="+strconv.Quote(firstLine(value)))
			}
		}
		return true
	})
	return uniqueStrings(fragments)
}

func repositorySQLHasBindableQuestionPlaceholder(query string) bool {
	return dialect.NewPostgres().RewritePlaceholders(query) != query
}

func uniqueStrings(in []string) []string {
	if len(in) < 2 {
		return in
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, value := range in {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func TestRepositorySQLRawPlaceholderCallDetectorSmoke(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "raw exec context literal",
			src: `package db
func f(ctx context.Context, tx *sql.Tx) {
	_, _ = tx.ExecContext(ctx, "DELETE FROM books WHERE id = ?", 1)
}`,
			want: 1,
		},
		{
			name: "raw concatenated literal",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, table string) {
	_, _ = tx.ExecContext(ctx, "DELETE FROM " + table + " WHERE id = ?", 1)
}`,
			want: 1,
		},
		{
			name: "raw package constant",
			src: `package db
const deleteBookSQL = "DELETE FROM books WHERE id = ?"
func f(ctx context.Context, tx *sql.Tx) {
	_, _ = tx.ExecContext(ctx, deleteBookSQL, 1)
}`,
			want: 1,
		},
		{
			name: "rewritten direct call allowed",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, database *DB) {
	_, _ = tx.ExecContext(ctx, database.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?"), 1)
}`,
		},
		{
			name: "fake rewrite placeholders rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, fake fakeDialect) {
	_, _ = tx.ExecContext(ctx, fake.RewritePlaceholders("DELETE FROM books WHERE id = ?"), 1)
}`,
			want: 1,
		},
		{
			name: "repository rewrite helper direct call allowed",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, r *BookRepository) {
	_, _ = tx.ExecContext(ctx, r.rewrite("DELETE FROM books WHERE id = ?"), 1)
}`,
		},
		{
			name: "unapproved rewrite receiver rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, x *BookRepository) {
	_, _ = tx.ExecContext(ctx, x.rewrite("DELETE FROM books WHERE id = ?"), 1)
}`,
			want: 1,
		},
		{
			name: "fmt sprintf raw placeholder rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx) {
	_, _ = tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM books WHERE id = ?"), 1)
}`,
			want: 1,
		},
		{
			name: "raw local variable",
			src: `package db
func f(ctx context.Context, tx *sql.Tx) {
	query := "DELETE FROM books WHERE id = ?"
	_, _ = tx.ExecContext(ctx, query, 1)
}`,
			want: 1,
		},
		{
			name: "raw local before later rewrite rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, database *DB) {
	query := "DELETE FROM books WHERE id = ?"
	_, _ = tx.ExecContext(ctx, query, 1)
	query = database.Dialect().RewritePlaceholders(query)
}`,
			want: 1,
		},
		{
			name: "raw local plus assign rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx) {
	query := "DELETE FROM books WHERE id = ?"
	query += " ORDER BY id"
	_, _ = tx.ExecContext(ctx, query, 1)
}`,
			want: 1,
		},
		{
			name: "rewritten then branch raw rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, database *DB, raw bool) {
	query := database.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?")
	if raw {
		query = "DELETE FROM books WHERE id = ?"
	}
	_, _ = tx.ExecContext(ctx, query, 1)
}`,
			want: 1,
		},
		{
			name: "rewritten then switch raw rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, database *DB, mode string) {
	query := database.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?")
	switch mode {
	case "raw":
		query = "DELETE FROM books WHERE id = ?"
	}
	_, _ = tx.ExecContext(ctx, query, 1)
}`,
			want: 1,
		},
		{
			name: "rewritten variable use allowed",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, database *DB) {
	query := database.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?")
	_, _ = tx.ExecContext(ctx, query, 1)
}`,
		},
		{
			name: "question in SQL string literal allowed",
			src: `package db
func f(ctx context.Context, tx *sql.Tx) {
	_, _ = tx.ExecContext(ctx, "SELECT '?' AS literal")
}`,
		},
		{
			name: "query without placeholder allowed",
			src: `package db
func f(ctx context.Context, tx *sql.Tx) {
	_, _ = tx.ExecContext(ctx, "SELECT name FROM schema_migrations")
}`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "contract_smoke.go")
			constants := repositorySQLStringConstants(mustParseRepositorySQLSmoke(t, path, tc.src), nil)
			got := len(repositorySQLRawPlaceholderCallViolationsFromSource(t, path, tc.src, constants))
			if got != tc.want {
				t.Fatalf("violations = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRepositorySQLRawDoNothingUpsertDetectorSmoke(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		src              string
		packageConstants map[string]string
		want             int
	}{
		{
			name: "raw do nothing literal",
			src: `package db
const q = ` + "`" + `INSERT INTO t (id) VALUES (?)
ON CONFLICT DO NOTHING` + "`" + `
`,
			want: 1,
		},
		{
			name: "rewritten placeholders still raw conflict",
			src: `package db
func f(database *DB) string {
	return database.Dialect().RewritePlaceholders(` + "`" + `INSERT INTO t (id) VALUES (?)
ON CONFLICT(id) DO NOTHING` + "`" + `)
}`,
			want: 1,
		},
		{
			name: "raw concatenated conflict",
			src: `package db
func f() string {
	return ` + "`" + `INSERT INTO t (id) VALUES (?)` + "`" + ` + " ON CONFLICT" + "(id) DO NOTHING"
}`,
			want: 1,
		},
		{
			name: "raw conflict const from another file",
			src: `package db
func f() string {
	return rawDoNothingFromAnotherFile
}`,
			packageConstants: map[string]string{
				"rawDoNothingFromAnotherFile": `INSERT INTO t (id) VALUES (?)
ON CONFLICT(id) DO NOTHING`,
			},
			want: 1,
		},
		{
			name: "dialect helper allowed",
			src: `package db
func f(database *DB) string {
	return ` + "`" + `INSERT INTO t (id) VALUES (?)` + "`" + ` + database.Dialect().OnConflictDoNothing(" (id)")
}`,
		},
		{
			name: "do update not this contract",
			src: `package db
const q = ` + "`" + `INSERT INTO t (id) VALUES (?)
ON CONFLICT(id) DO UPDATE SET id = excluded.id` + "`" + `
`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "contract_smoke.go")
			got := len(repositorySQLRawDoNothingUpsertViolationsFromSource(t, path, tc.src, tc.packageConstants))
			if got != tc.want {
				t.Fatalf("violations = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRepositorySQLRawDoNothingUpsertDetectorPackageConstantsSmoke(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	constPath := filepath.Join(dir, "constants.go")
	usePath := filepath.Join(dir, "use.go")
	mustWriteRepositorySQLSmokeFile(t, constPath, `package db
const crossFileConflictHead = " ON CONFLICT"
const crossFileConflictTail = "(id) DO NOTHING"
const rawDoNothingFromAnotherFile = `+"`"+`INSERT INTO t (id) VALUES (?)`+"`"+` + crossFileConflictHead + crossFileConflictTail
`)
	mustWriteRepositorySQLSmokeFile(t, usePath, `package db
func f() string {
	return rawDoNothingFromAnotherFile
}
`)

	constants := repositorySQLPackageStringConstants(t, []string{constPath, usePath})
	violations := repositorySQLRawDoNothingUpsertViolations(t, usePath, constants)
	if len(violations) != 1 {
		t.Fatalf("violations = %d, want 1: %#v", len(violations), violations)
	}
}

func TestRepositorySQLRewriteHelperDetectorSmoke(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		want bool
	}{
		{
			name: "direct return accepted",
			src: `package db
func (r *BookRepository) rewrite(query string) string {
	return r.db.Dialect().RewritePlaceholders(query)
}`,
			want: true,
		},
		{
			name: "discarded rewrite rejected",
			src: `package db
func (r *BookRepository) rewrite(query string) string {
	_ = r.db.Dialect().RewritePlaceholders(query)
	return query
}`,
		},
		{
			name: "wrong argument rejected",
			src: `package db
func (r *BookRepository) rewrite(query string) string {
	return r.db.Dialect().RewritePlaceholders("SELECT ?")
}`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fileAST := mustParseRepositorySQLSmoke(t, filepath.Join(t.TempDir(), "contract_smoke.go"), tc.src)
			var got bool
			for _, decl := range fileAST.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Name.Name != "rewrite" {
					continue
				}
				got = repositorySQLRewriteHelperReturnsDialectRewrite(fn)
			}
			if got != tc.want {
				t.Fatalf("repositorySQLRewriteHelperReturnsDialectRewrite = %v, want %v", got, tc.want)
			}
		})
	}
}

func repositorySQLRawPlaceholderCallViolationsFromSource(
	t *testing.T,
	path string,
	src any,
	packageConstants map[string]string,
) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	return repositorySQLRawPlaceholderCallViolationsFromAST(fset, fileAST, packageConstants, false)
}

func repositorySQLRawDoNothingUpsertViolationsFromSource(
	t *testing.T,
	path string,
	src string,
	packageConstants map[string]string,
) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	constants := repositorySQLStringConstants(fileAST, packageConstants)
	return repositorySQLRawDoNothingUpsertViolationsFromAST(fset, fileAST, constants, false)
}

func mustWriteRepositorySQLSmokeFile(t *testing.T, path, src string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatalf("os.WriteFile(%q): %v", path, err)
	}
}

func mustParseRepositorySQLSmoke(t *testing.T, path, src string) *ast.File {
	t.Helper()

	fileAST, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}
	return fileAST
}

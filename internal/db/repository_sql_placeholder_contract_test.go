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

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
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
var repositorySQLRawDoUpdateUpsertPattern = regexp.MustCompile(`(?is)\bON\s+CONFLICT\b.*\bDO\s+UPDATE\s+SET\b`)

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

// TestRepositorySQLDoUpdateUpsertsUseDialectHelper prevents direct raw
// ON CONFLICT ... DO UPDATE SET fragments from bypassing the dialect helper.
func TestRepositorySQLDoUpdateUpsertsUseDialectHelper(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{
		ExtraSkipDirs: []string{"dialect"},
	})

	packageConstants := repositorySQLPackageStringConstants(t, files)
	var violations []string
	for _, path := range files {
		violations = append(violations, repositorySQLRawDoUpdateUpsertViolations(t, path, packageConstants)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"repository SQL contains raw ON CONFLICT ... DO UPDATE SET fragments:\n%s\n\nFix: compose the fragment with db.Dialect().OnConflictDoUpdate(target, updateClause).",
			strings.Join(violations, "\n"),
		)
	}
}

func TestRepositorySQLConflictTargetsIncludeLeadingSpace(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{
		ExtraSkipDirs: []string{"dialect"},
	})

	packageConstants := repositorySQLPackageStringConstants(t, files)
	var violations []string
	for _, path := range files {
		violations = append(violations, repositorySQLConflictTargetSpacingViolations(t, path, packageConstants)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"repository ON CONFLICT DO NOTHING helper targets must be empty or include a non-whitespace target with the documented leading space; DO UPDATE targets must be non-empty/non-whitespace and include the documented leading space:\n%s",
			strings.Join(violations, "\n"),
		)
	}
}

func TestRepositorySQLConflictTargetSpacingDetectorSmoke(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "do nothing empty target allowed",
			src: `package db
func f(database *DB) string {
	return database.Dialect().OnConflictDoNothing("")
}`,
		},
		{
			name: "do nothing whitespace-only target rejected",
			src: `package db
func f(database *DB) string {
	return database.Dialect().OnConflictDoNothing(" ")
}`,
			want: 1,
		},
		{
			name: "do update empty target rejected",
			src: `package db
func f(database *DB) string {
	return database.Dialect().OnConflictDoUpdate("", "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update whitespace-only target rejected",
			src: `package db
func f(database *DB) string {
	return database.Dialect().OnConflictDoUpdate(" ", "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update whitespace-only constant target rejected",
			src: `package db
const target = " "
func f(database *DB) string {
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update whitespace-only local target rejected",
			src: `package db
func f(database *DB) string {
	target := " "
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update assembled local target allowed",
			src: `package db
func f(database *DB) string {
	target := " "
	target += "(id)"
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
		},
		{
			name: "do update dialect parameter target allowed",
			src: `package db
import "github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
func f(d dialect.Dialect) string {
	return d.OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
		},
		{
			name: "do update aliased dialect parameter target allowed",
			src: `package db
import dbdialect "github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
func f(d dbdialect.Dialect) string {
	return d.OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
		},
		{
			name: "do update fake dialect import rejected",
			src: `package db
import dialect "example.com/not-the-db-dialect"
func f(d dialect.Dialect) string {
	return d.OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update leading-space target allowed",
			src: `package db
func f(database *DB) string {
	return database.Dialect().OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
		},
		{
			name: "do nothing non-empty target without leading space rejected",
			src: `package db
func f(database *DB) string {
	return database.Dialect().OnConflictDoNothing("(id)")
}`,
			want: 1,
		},
		{
			name: "do update non-dialect d receiver rejected",
			src: `package db
type fakeDialect struct{}
func f(d fakeDialect) string {
	return d.OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update fake dialect method receiver rejected",
			src: `package db
type fakeDB struct{}
func f(database fakeDB) string {
	return database.Dialect().OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update fake db selector receiver rejected",
			src: `package db
type fakeRepository struct{ db fakeDB }
func f(fake fakeRepository) string {
	return fake.db.Dialect().OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update shadowed d receiver rejected",
			src: `package db
import "github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
type fakeDialect struct{}
func f(d dialect.Dialect) string {
	{
		d := fakeDialect{}
		return d.OnConflictDoUpdate(" (id)", "id = excluded.id")
	}
}`,
			want: 1,
		},
		{
			name: "do update func literal shadowed d receiver rejected",
			src: `package db
import "github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
type fakeDialect struct{}
func f(d dialect.Dialect) string {
	return func(d fakeDialect) string {
		return d.OnConflictDoUpdate(" (id)", "id = excluded.id")
	}(fakeDialect{})
}`,
			want: 1,
		},
		{
			name: "do update if init scoped target rejected after if",
			src: `package db
func f(database *DB, cond bool) string {
	target := " "
	if target := " (id)"; cond {
		_ = target
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update valid outer target survives if init shadow",
			src: `package db
func f(database *DB, cond bool) string {
	target := " (id)"
	if target := " "; cond {
		_ = target
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
		},
		{
			name: "do update valid outer target survives for init shadow",
			src: `package db
func f(database *DB, cond bool) string {
	target := " (id)"
	for target := " "; cond; cond = false {
		_ = target
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
		},
		{
			name: "do update branch-local target shadow rejected after branch",
			src: `package db
func f(database *DB, cond bool) string {
	target := " "
	if cond {
		target := " (id)"
		_ = target
	} else {
		target := " (id)"
		_ = target
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update valid outer target survives loop local shadow",
			src: `package db
func f(database *DB, cond bool) string {
	target := " (id)"
	for cond {
		target := " "
		_ = target
		cond = false
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
		},
		{
			name: "do update valid outer target survives range local shadow",
			src: `package db
func f(database *DB, items []string) string {
	target := " (id)"
	for _, item := range items {
		target := item
		_ = target
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
		},
		{
			name: "do update valid outer target survives nested func literal assignment",
			src: `package db
func f(database *DB, cond bool) string {
	target := " (id)"
	for cond {
		_ = func() string {
			target := " "
			return target
		}
		cond = false
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
		},
		{
			name: "do update branch-local target shadow does not poison outer target",
			src: `package db
func f(database *DB, cond bool) string {
	target := " (id)"
	if cond {
		target := " "
		_ = target
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
		},
		{
			name: "do update differing if branch target rejected",
			src: `package db
func f(database *DB, cond bool) string {
	target := " (id)"
	if cond {
		target = " "
	} else {
		target = " (id)"
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update loop-mutated target rejected after loop",
			src: `package db
func f(database *DB, cond bool) string {
	target := " (id)"
	for cond {
		target = " "
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "do update range-mutated target rejected after range",
			src: `package db
func f(database *DB, items []string) string {
	target := " (id)"
	for _, item := range items {
		_ = item
		target = " "
	}
	return database.Dialect().OnConflictDoUpdate(target, "id = excluded.id")
}`,
			want: 1,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "contract_smoke.go")
			mustWriteRepositorySQLSmokeFile(t, path, tc.src)
			constants := repositorySQLStringConstants(mustParseRepositorySQLSmoke(t, path, tc.src), nil)
			got := len(repositorySQLConflictTargetSpacingViolations(t, path, constants))
			if got != tc.want {
				t.Fatalf("violations = %d, want %d", got, tc.want)
			}
		})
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
		if len(ret.Results) != 1 || !repositorySQLIsDialectRewriteOfIdent(
			ret.Results[0],
			inputName,
			repositorySQLRepositoryReceiverIdentifiers(fn),
		) {
			allReturnsRewrite = false
		}
		return true
	})
	return foundReturn && allReturnsRewrite
}

func repositorySQLIsDialectRewriteOfIdent(
	expr ast.Expr,
	identName string,
	repositoryReceivers map[string]struct{},
) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || !repositorySQLIsDialectRewriteCall(call, nil, repositoryReceivers) || len(call.Args) != 1 {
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

func repositorySQLRawDoUpdateUpsertViolations(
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

	return repositorySQLRawDoUpdateUpsertViolationsFromAST(fset, fileAST, packageConstants, true)
}

func repositorySQLConflictTargetSpacingViolations(t *testing.T, path string, packageConstants map[string]string) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	scanner := repositorySQLConflictTargetSpacingScanner{
		fset:                fset,
		dialectPackageNames: repositorySQLDialectPackageNames(fileAST),
	}
	for _, decl := range fileAST.Decls {
		scanner.scanDecl(decl, repositorySQLCopyStringMap(packageConstants))
	}
	return uniqueStrings(scanner.violations)
}

type repositorySQLConflictTargetSpacingScanner struct {
	fset                *token.FileSet
	dialectPackageNames map[string]struct{}
	dialectIdentifiers  map[string]struct{}
	dbIdentifiers       map[string]struct{}
	repositoryReceivers map[string]struct{}
	violations          []string
}

func (s *repositorySQLConflictTargetSpacingScanner) scanDecl(decl ast.Decl, constants map[string]string) {
	switch node := decl.(type) {
	case *ast.GenDecl:
		s.scanGenDecl(node, constants)
	case *ast.FuncDecl:
		previousDialectIdentifiers := s.dialectIdentifiers
		previousDBIdentifiers := s.dbIdentifiers
		previousRepositoryReceivers := s.repositoryReceivers
		s.dialectIdentifiers = repositorySQLDialectIdentifiers(node, s.dialectPackageNames)
		s.dbIdentifiers = repositorySQLDBIdentifiers(node)
		s.repositoryReceivers = repositorySQLRepositoryReceiverIdentifiers(node)
		defer func() {
			s.dialectIdentifiers = previousDialectIdentifiers
			s.dbIdentifiers = previousDBIdentifiers
			s.repositoryReceivers = previousRepositoryReceivers
		}()
		s.scanBlock(node.Body, constants)
	}
}

func (s *repositorySQLConflictTargetSpacingScanner) scanGenDecl(decl *ast.GenDecl, constants map[string]string) {
	if decl == nil {
		return
	}
	var previousValues []ast.Expr
	for _, specNode := range decl.Specs {
		spec, ok := specNode.(*ast.ValueSpec)
		if !ok {
			continue
		}
		specValues := spec.Values
		if decl.Tok == token.CONST {
			if len(specValues) == 0 {
				specValues = previousValues
			} else {
				previousValues = spec.Values
			}
		}
		for _, value := range specValues {
			s.scanExpr(value, constants)
		}
		repositorySQLApplyDialectValueSpec(spec, s.dialectIdentifiers, s.dialectPackageNames)
		repositorySQLApplyDBValueSpec(spec, s.dbIdentifiers)
		for i, name := range spec.Names {
			if name.Name == "_" || i >= len(specValues) {
				continue
			}
			if value, ok := repositorySQLConstStringValue(specValues[i], constants); ok {
				constants[name.Name] = value
			} else {
				delete(constants, name.Name)
			}
		}
	}
}

func (s *repositorySQLConflictTargetSpacingScanner) scanBlock(block *ast.BlockStmt, constants map[string]string) {
	if block == nil {
		return
	}
	previousDialectIdentifiers := s.dialectIdentifiers
	previousDBIdentifiers := s.dbIdentifiers
	s.dialectIdentifiers = repositorySQLCopyStringSet(previousDialectIdentifiers)
	s.dbIdentifiers = repositorySQLCopyStringSet(previousDBIdentifiers)
	beforeConstants := repositorySQLCopyStringMap(constants)
	declaredNames := repositorySQLBlockDeclaredIdents(block)
	for _, stmt := range block.List {
		s.scanStmt(stmt, constants)
	}
	restoreRepositorySQLDeclaredIdents(constants, beforeConstants, declaredNames)
	s.dialectIdentifiers = previousDialectIdentifiers
	s.dbIdentifiers = previousDBIdentifiers
}

func (s *repositorySQLConflictTargetSpacingScanner) scanStmt(stmt ast.Stmt, constants map[string]string) {
	switch node := stmt.(type) {
	case nil:
	case *ast.BlockStmt:
		s.scanBlock(node, constants)
	case *ast.AssignStmt:
		for _, expr := range node.Rhs {
			s.scanExpr(expr, constants)
		}
		applyRepositorySQLAssignments(node.Tok, node.Lhs, node.Rhs, constants)
		repositorySQLApplyDialectAssignment(node.Tok, node.Lhs, s.dialectIdentifiers)
		repositorySQLApplyDBAssignment(node.Tok, node.Lhs, s.dbIdentifiers)
	case *ast.DeclStmt:
		gen, ok := node.Decl.(*ast.GenDecl)
		if ok {
			s.scanGenDecl(gen, constants)
		}
	case *ast.ExprStmt:
		s.scanExpr(node.X, constants)
	case *ast.ReturnStmt:
		for _, expr := range node.Results {
			s.scanExpr(expr, constants)
		}
	case *ast.IfStmt:
		branchConstants, scopedNames, restoreDialectIdentifiers := s.scanControlInit(node.Init, constants)
		s.scanExpr(node.Cond, branchConstants)
		bodyConstants := repositorySQLCopyStringMap(branchConstants)
		s.scanBlock(node.Body, bodyConstants)
		mergedConstants := repositorySQLIntersectStringMaps(branchConstants, bodyConstants)
		if node.Else != nil {
			elseConstants := repositorySQLCopyStringMap(branchConstants)
			s.scanStmt(node.Else, elseConstants)
			mergedConstants = repositorySQLIntersectStringMaps(bodyConstants, elseConstants)
		}
		restoreRepositorySQLDeclaredIdents(mergedConstants, constants, scopedNames)
		restoreDialectIdentifiers()
		replaceRepositorySQLStringMap(constants, mergedConstants)
	case *ast.ForStmt:
		loopConstants, _, restoreDialectIdentifiers := s.scanControlInit(node.Init, constants)
		s.scanExpr(node.Cond, loopConstants)
		s.scanBlock(node.Body, loopConstants)
		s.scanStmt(node.Post, loopConstants)
		restoreDialectIdentifiers()
		clearRepositorySQLAssignedIdents(constants, repositorySQLMutatedTrackedIdentsInStmt(node.Body, constants))
		clearRepositorySQLAssignedIdents(constants, repositorySQLMutatedTrackedIdentsInStmt(node.Post, constants))
	case *ast.RangeStmt:
		s.scanExpr(node.X, constants)
		bodyConstants := repositorySQLCopyStringMap(constants)
		clearRepositorySQLAssignedIdent(node.Key, bodyConstants)
		clearRepositorySQLAssignedIdent(node.Value, bodyConstants)
		s.scanBlock(node.Body, bodyConstants)
		assigned := repositorySQLMutatedTrackedIdentsInStmt(node.Body, constants)
		if node.Tok == token.ASSIGN {
			collectRepositorySQLAssignedIdent(node.Key, assigned)
			collectRepositorySQLAssignedIdent(node.Value, assigned)
		}
		clearRepositorySQLAssignedIdents(constants, assigned)
	case *ast.SwitchStmt:
		switchConstants, scopedNames, restoreDialectIdentifiers := s.scanControlInit(node.Init, constants)
		s.scanExpr(node.Tag, switchConstants)
		mergedConstants := s.scanCaseClauses(node.Body, switchConstants)
		restoreRepositorySQLDeclaredIdents(mergedConstants, constants, scopedNames)
		restoreDialectIdentifiers()
		replaceRepositorySQLStringMap(constants, mergedConstants)
	case *ast.TypeSwitchStmt:
		switchConstants, scopedNames, restoreDialectIdentifiers := s.scanControlInit(node.Init, constants)
		s.scanStmt(node.Assign, switchConstants)
		mergedConstants := s.scanCaseClauses(node.Body, switchConstants)
		restoreRepositorySQLDeclaredIdents(mergedConstants, constants, scopedNames)
		restoreDialectIdentifiers()
		replaceRepositorySQLStringMap(constants, mergedConstants)
	case *ast.SelectStmt:
		if node.Body == nil {
			return
		}
		mergedConstants := repositorySQLCopyStringMap(constants)
		for _, stmt := range node.Body.List {
			clause, ok := stmt.(*ast.CommClause)
			if !ok {
				continue
			}
			clauseConstants := repositorySQLCopyStringMap(constants)
			s.scanStmt(clause.Comm, clauseConstants)
			for _, bodyStmt := range clause.Body {
				s.scanStmt(bodyStmt, clauseConstants)
			}
			mergedConstants = repositorySQLIntersectStringMaps(mergedConstants, clauseConstants)
		}
		replaceRepositorySQLStringMap(constants, mergedConstants)
	case *ast.GoStmt:
		s.scanExpr(node.Call, constants)
	case *ast.DeferStmt:
		s.scanExpr(node.Call, constants)
	case *ast.SendStmt:
		s.scanExpr(node.Chan, constants)
		s.scanExpr(node.Value, constants)
	case *ast.LabeledStmt:
		s.scanStmt(node.Stmt, constants)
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

func (s *repositorySQLConflictTargetSpacingScanner) scanControlInit(
	stmt ast.Stmt,
	constants map[string]string,
) (map[string]string, map[string]struct{}, func()) {
	if assign, ok := stmt.(*ast.AssignStmt); ok && assign.Tok == token.DEFINE {
		scopedConstants := repositorySQLCopyStringMap(constants)
		previousDialectIdentifiers := s.dialectIdentifiers
		previousDBIdentifiers := s.dbIdentifiers
		s.dialectIdentifiers = repositorySQLCopyStringSet(previousDialectIdentifiers)
		s.dbIdentifiers = repositorySQLCopyStringSet(previousDBIdentifiers)
		s.scanStmt(assign, scopedConstants)
		return scopedConstants, repositorySQLAssignedIdentsInAssign(assign), func() {
			s.dialectIdentifiers = previousDialectIdentifiers
			s.dbIdentifiers = previousDBIdentifiers
		}
	}
	s.scanStmt(stmt, constants)
	return constants, nil, func() {}
}

func (s *repositorySQLConflictTargetSpacingScanner) scanCaseClauses(
	block *ast.BlockStmt,
	baseConstants map[string]string,
) map[string]string {
	mergedConstants := repositorySQLCopyStringMap(baseConstants)
	if block == nil {
		return mergedConstants
	}
	for _, stmt := range block.List {
		clause, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		clauseConstants := repositorySQLCopyStringMap(baseConstants)
		for _, expr := range clause.List {
			s.scanExpr(expr, clauseConstants)
		}
		for _, bodyStmt := range clause.Body {
			s.scanStmt(bodyStmt, clauseConstants)
		}
		mergedConstants = repositorySQLIntersectStringMaps(mergedConstants, clauseConstants)
	}
	return mergedConstants
}

func (s *repositorySQLConflictTargetSpacingScanner) scanExpr(expr ast.Expr, constants map[string]string) {
	if expr == nil {
		return
	}
	if call, ok := expr.(*ast.CallExpr); ok {
		s.scanConflictTargetCall(call, constants)
	}
	switch node := expr.(type) {
	case *ast.BinaryExpr:
		s.scanExpr(node.X, constants)
		s.scanExpr(node.Y, constants)
	case *ast.CallExpr:
		s.scanExpr(node.Fun, constants)
		for _, arg := range node.Args {
			s.scanExpr(arg, constants)
		}
	case *ast.CompositeLit:
		for _, elt := range node.Elts {
			s.scanExpr(elt, constants)
		}
	case *ast.FuncLit:
		s.scanFuncLit(node, constants)
	case *ast.IndexExpr:
		s.scanExpr(node.X, constants)
		s.scanExpr(node.Index, constants)
	case *ast.IndexListExpr:
		s.scanExpr(node.X, constants)
		for _, index := range node.Indices {
			s.scanExpr(index, constants)
		}
	case *ast.KeyValueExpr:
		s.scanExpr(node.Key, constants)
		s.scanExpr(node.Value, constants)
	case *ast.ParenExpr:
		s.scanExpr(node.X, constants)
	case *ast.SelectorExpr:
		s.scanExpr(node.X, constants)
	case *ast.SliceExpr:
		s.scanExpr(node.X, constants)
		s.scanExpr(node.Low, constants)
		s.scanExpr(node.High, constants)
		s.scanExpr(node.Max, constants)
	case *ast.StarExpr:
		s.scanExpr(node.X, constants)
	case *ast.UnaryExpr:
		s.scanExpr(node.X, constants)
	}
}

func (s *repositorySQLConflictTargetSpacingScanner) scanFuncLit(node *ast.FuncLit, constants map[string]string) {
	if node == nil {
		return
	}
	previousDialectIdentifiers := s.dialectIdentifiers
	previousDBIdentifiers := s.dbIdentifiers
	s.dialectIdentifiers = repositorySQLScopedDialectIdentifiers(
		previousDialectIdentifiers,
		node.Type.Params,
		s.dialectPackageNames,
	)
	s.dbIdentifiers = repositorySQLScopedDBIdentifiers(previousDBIdentifiers, node.Type.Params)
	s.scanBlock(node.Body, repositorySQLCopyStringMap(constants))
	s.dialectIdentifiers = previousDialectIdentifiers
	s.dbIdentifiers = previousDBIdentifiers
}

func (s *repositorySQLConflictTargetSpacingScanner) scanConflictTargetCall(call *ast.CallExpr, constants map[string]string) {
	if len(call.Args) < 1 {
		return
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return
	}
	isDoNothing := sel.Sel.Name == "OnConflictDoNothing"
	isDoUpdate := sel.Sel.Name == "OnConflictDoUpdate"
	if !isDoNothing && !isDoUpdate {
		return
	}
	if !repositorySQLIsDialectLikeReceiver(sel.X, s.dialectIdentifiers, s.dbIdentifiers, s.repositoryReceivers) {
		pos := s.fset.Position(sel.X.Pos())
		s.violations = append(s.violations, pos.String()+": ON CONFLICT helper receiver must be database Dialect() or a dialect.Dialect parameter")
		return
	}
	targetArg := call.Args[0]
	target, ok := repositorySQLConstStringValue(targetArg, constants)
	if !ok {
		pos := s.fset.Position(targetArg.Pos())
		s.violations = append(s.violations, pos.String()+": ON CONFLICT helper target must be a static string literal or constant")
		return
	}
	if isDoNothing && (target == "" || strings.HasPrefix(target, " ") && strings.TrimSpace(target) != "") {
		return
	}
	if isDoUpdate && target != "" && strings.HasPrefix(target, " ") && strings.TrimSpace(target) != "" {
		return
	}
	pos := s.fset.Position(targetArg.Pos())
	helperName := "OnConflictDoNothing"
	requirement := "must be empty or include a leading-space non-whitespace target"
	if isDoUpdate {
		helperName = "OnConflictDoUpdate"
		requirement = "must be non-empty/non-whitespace and include a leading space"
	}
	s.violations = append(s.violations, pos.String()+": conflict target "+strconv.Quote(target)+" for "+helperName+" "+requirement)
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
		scanner.dbIdentifiers = repositorySQLDBIdentifiers(fn)
		scanner.repositoryReceivers = repositorySQLRepositoryReceiverIdentifiers(fn)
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
		fset:                 fset,
		packageConstants:     packageConstants,
		includePositions:     includePositions,
		rawPattern:           repositorySQLRawDoNothingUpsertPattern,
		allowedConflictCall:  repositorySQLIsOnConflictDoNothingCall,
		conflictFragmentName: "DO NOTHING",
		dialectPackageNames:  repositorySQLDialectPackageNames(fileAST),
	}
	for _, decl := range fileAST.Decls {
		scanner.scanDecl(decl)
	}
	return uniqueStrings(scanner.violations)
}

func repositorySQLRawDoUpdateUpsertViolationsFromAST(
	fset *token.FileSet,
	fileAST *ast.File,
	packageConstants map[string]string,
	includePositions bool,
) []string {
	scanner := repositorySQLDoNothingUpsertScanner{
		fset:                 fset,
		packageConstants:     packageConstants,
		includePositions:     includePositions,
		rawPattern:           repositorySQLRawDoUpdateUpsertPattern,
		allowedConflictCall:  repositorySQLIsOnConflictDoUpdateCall,
		conflictFragmentName: "DO UPDATE",
		dialectPackageNames:  repositorySQLDialectPackageNames(fileAST),
	}
	for _, decl := range fileAST.Decls {
		scanner.scanDecl(decl)
	}
	return uniqueStrings(scanner.violations)
}

type repositorySQLDoNothingUpsertScanner struct {
	fset                 *token.FileSet
	packageConstants     map[string]string
	includePositions     bool
	rawPattern           *regexp.Regexp
	allowedConflictCall  func(*ast.CallExpr, map[string]struct{}, map[string]struct{}, map[string]struct{}) bool
	conflictFragmentName string
	dialectPackageNames  map[string]struct{}
	dialectIdentifiers   map[string]struct{}
	dbIdentifiers        map[string]struct{}
	repositoryReceivers  map[string]struct{}
	violations           []string
}

func (s *repositorySQLDoNothingUpsertScanner) scanDecl(decl ast.Decl) {
	switch node := decl.(type) {
	case *ast.GenDecl:
		s.scanGenDecl(node, repositorySQLCopyStringMap(s.packageConstants))
	case *ast.FuncDecl:
		previousDialectIdentifiers := s.dialectIdentifiers
		previousDBIdentifiers := s.dbIdentifiers
		previousRepositoryReceivers := s.repositoryReceivers
		s.dialectIdentifiers = repositorySQLDialectIdentifiers(node, s.dialectPackageNames)
		s.dbIdentifiers = repositorySQLDBIdentifiers(node)
		s.repositoryReceivers = repositorySQLRepositoryReceiverIdentifiers(node)
		defer func() {
			s.dialectIdentifiers = previousDialectIdentifiers
			s.dbIdentifiers = previousDBIdentifiers
			s.repositoryReceivers = previousRepositoryReceivers
		}()
		s.scanBlock(node.Body, repositorySQLCopyStringMap(s.packageConstants))
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanGenDecl(decl *ast.GenDecl, constants map[string]string) {
	if decl == nil {
		return
	}
	var previousValues []ast.Expr
	for _, specNode := range decl.Specs {
		spec, ok := specNode.(*ast.ValueSpec)
		if !ok {
			continue
		}
		specValues := spec.Values
		if decl.Tok == token.CONST {
			if len(specValues) == 0 {
				specValues = previousValues
			} else {
				previousValues = spec.Values
			}
		}
		for _, value := range specValues {
			s.scanExpr(value, constants)
		}
		repositorySQLApplyDialectValueSpec(spec, s.dialectIdentifiers, s.dialectPackageNames)
		repositorySQLApplyDBValueSpec(spec, s.dbIdentifiers)
		for i, name := range spec.Names {
			if name.Name == "_" || i >= len(specValues) {
				continue
			}
			if value, ok := repositorySQLConstStringValue(specValues[i], constants); ok {
				constants[name.Name] = value
			} else {
				delete(constants, name.Name)
			}
		}
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanBlock(block *ast.BlockStmt, constants map[string]string) {
	if block == nil {
		return
	}
	previousDialectIdentifiers := s.dialectIdentifiers
	previousDBIdentifiers := s.dbIdentifiers
	s.dialectIdentifiers = repositorySQLCopyStringSet(previousDialectIdentifiers)
	s.dbIdentifiers = repositorySQLCopyStringSet(previousDBIdentifiers)
	beforeConstants := repositorySQLCopyStringMap(constants)
	declaredNames := repositorySQLBlockDeclaredIdents(block)
	for _, stmt := range block.List {
		s.scanStmt(stmt, constants)
	}
	restoreRepositorySQLDeclaredIdents(constants, beforeConstants, declaredNames)
	s.dialectIdentifiers = previousDialectIdentifiers
	s.dbIdentifiers = previousDBIdentifiers
}

func (s *repositorySQLDoNothingUpsertScanner) scanStmt(stmt ast.Stmt, constants map[string]string) {
	switch node := stmt.(type) {
	case nil:
	case *ast.BlockStmt:
		s.scanBlock(node, constants)
	case *ast.AssignStmt:
		for _, expr := range node.Rhs {
			s.scanExpr(expr, constants)
		}
		applyRepositorySQLAssignments(node.Tok, node.Lhs, node.Rhs, constants)
		repositorySQLApplyDialectAssignment(node.Tok, node.Lhs, s.dialectIdentifiers)
		repositorySQLApplyDBAssignment(node.Tok, node.Lhs, s.dbIdentifiers)
		if node.Tok == token.ADD_ASSIGN {
			s.scanAssignedConstants(node.Lhs, constants)
		}
	case *ast.DeclStmt:
		s.scanDeclStmt(node, constants)
	case *ast.ExprStmt:
		s.scanExpr(node.X, constants)
	case *ast.ReturnStmt:
		for _, expr := range node.Results {
			s.scanExpr(expr, constants)
		}
	case *ast.IfStmt:
		branchConstants, scopedNames, restoreDialectIdentifiers := s.scanControlInit(node.Init, constants)
		s.scanExpr(node.Cond, branchConstants)
		bodyConstants := repositorySQLCopyStringMap(branchConstants)
		s.scanBlock(node.Body, bodyConstants)
		restoreRepositorySQLDeclaredIdents(bodyConstants, constants, scopedNames)
		mergeRepositorySQLUpsertConstants(constants, bodyConstants, s.rawPattern)
		if node.Else != nil {
			elseConstants := repositorySQLCopyStringMap(branchConstants)
			s.scanStmt(node.Else, elseConstants)
			restoreRepositorySQLDeclaredIdents(elseConstants, constants, scopedNames)
			mergeRepositorySQLUpsertConstants(constants, elseConstants, s.rawPattern)
		}
		restoreDialectIdentifiers()
	case *ast.ForStmt:
		loopConstants, _, restoreDialectIdentifiers := s.scanControlInit(node.Init, constants)
		s.scanExpr(node.Cond, loopConstants)
		s.scanBlock(node.Body, loopConstants)
		s.scanStmt(node.Post, loopConstants)
		restoreDialectIdentifiers()
	case *ast.RangeStmt:
		s.scanExpr(node.X, constants)
		bodyConstants := repositorySQLCopyStringMap(constants)
		clearRepositorySQLAssignedIdent(node.Key, bodyConstants)
		clearRepositorySQLAssignedIdent(node.Value, bodyConstants)
		s.scanBlock(node.Body, bodyConstants)
	case *ast.SwitchStmt:
		switchConstants, scopedNames, restoreDialectIdentifiers := s.scanControlInit(node.Init, constants)
		s.scanExpr(node.Tag, switchConstants)
		if node.Body == nil {
			restoreDialectIdentifiers()
			return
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
			restoreRepositorySQLDeclaredIdents(clauseConstants, constants, scopedNames)
			mergeRepositorySQLUpsertConstants(constants, clauseConstants, s.rawPattern)
		}
		restoreDialectIdentifiers()
	case *ast.TypeSwitchStmt:
		switchConstants, scopedNames, restoreDialectIdentifiers := s.scanControlInit(node.Init, constants)
		s.scanStmt(node.Assign, switchConstants)
		if node.Body == nil {
			restoreDialectIdentifiers()
			return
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
			restoreRepositorySQLDeclaredIdents(clauseConstants, constants, scopedNames)
			mergeRepositorySQLUpsertConstants(constants, clauseConstants, s.rawPattern)
		}
		restoreDialectIdentifiers()
	case *ast.SelectStmt:
		if node.Body == nil {
			return
		}
		for _, stmt := range node.Body.List {
			clause, ok := stmt.(*ast.CommClause)
			if !ok {
				continue
			}
			clauseConstants := repositorySQLCopyStringMap(constants)
			s.scanStmt(clause.Comm, clauseConstants)
			for _, bodyStmt := range clause.Body {
				s.scanStmt(bodyStmt, clauseConstants)
			}
			mergeRepositorySQLUpsertConstants(constants, clauseConstants, s.rawPattern)
		}
	case *ast.GoStmt:
		s.scanExpr(node.Call, constants)
	case *ast.DeferStmt:
		s.scanExpr(node.Call, constants)
	case *ast.SendStmt:
		s.scanExpr(node.Chan, constants)
		s.scanExpr(node.Value, constants)
	case *ast.LabeledStmt:
		s.scanStmt(node.Stmt, constants)
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanControlInit(
	stmt ast.Stmt,
	constants map[string]string,
) (map[string]string, map[string]struct{}, func()) {
	if assign, ok := stmt.(*ast.AssignStmt); ok && assign.Tok == token.DEFINE {
		scopedConstants := repositorySQLCopyStringMap(constants)
		previousDialectIdentifiers := s.dialectIdentifiers
		previousDBIdentifiers := s.dbIdentifiers
		s.dialectIdentifiers = repositorySQLCopyStringSet(previousDialectIdentifiers)
		s.dbIdentifiers = repositorySQLCopyStringSet(previousDBIdentifiers)
		s.scanStmt(assign, scopedConstants)
		return scopedConstants, repositorySQLAssignedIdentsInAssign(assign), func() {
			s.dialectIdentifiers = previousDialectIdentifiers
			s.dbIdentifiers = previousDBIdentifiers
		}
	}
	s.scanStmt(stmt, constants)
	return constants, nil, func() {}
}

func (s *repositorySQLDoNothingUpsertScanner) scanDeclStmt(stmt *ast.DeclStmt, constants map[string]string) {
	gen, ok := stmt.Decl.(*ast.GenDecl)
	if !ok {
		return
	}
	s.scanGenDecl(gen, constants)
}

func (s *repositorySQLDoNothingUpsertScanner) scanAssignedConstants(lhs []ast.Expr, constants map[string]string) {
	for _, left := range lhs {
		ident, ok := left.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		if value, ok := constants[ident.Name]; ok {
			s.recordRawValue(ident.Pos(), value)
		}
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanExpr(expr ast.Expr, constants map[string]string) {
	if expr == nil {
		return
	}
	if call, ok := expr.(*ast.CallExpr); ok && s.allowedConflictCall != nil &&
		s.allowedConflictCall(call, s.dialectIdentifiers, s.dbIdentifiers, s.repositoryReceivers) {
		for _, arg := range call.Args {
			s.scanExpr(arg, constants)
		}
		return
	}
	if value, ok := repositorySQLConstStringValue(expr, constants); ok && s.recordRawValue(expr.Pos(), value) {
		return
	}

	switch node := expr.(type) {
	case *ast.BinaryExpr:
		s.scanExpr(node.X, constants)
		s.scanExpr(node.Y, constants)
	case *ast.CallExpr:
		s.scanExpr(node.Fun, constants)
		for _, arg := range node.Args {
			s.scanExpr(arg, constants)
		}
	case *ast.CompositeLit:
		for _, elt := range node.Elts {
			s.scanExpr(elt, constants)
		}
	case *ast.FuncLit:
		s.scanFuncLit(node, constants)
	case *ast.IndexExpr:
		s.scanExpr(node.X, constants)
		s.scanExpr(node.Index, constants)
	case *ast.IndexListExpr:
		s.scanExpr(node.X, constants)
		for _, index := range node.Indices {
			s.scanExpr(index, constants)
		}
	case *ast.KeyValueExpr:
		s.scanExpr(node.Key, constants)
		s.scanExpr(node.Value, constants)
	case *ast.ParenExpr:
		s.scanExpr(node.X, constants)
	case *ast.SelectorExpr:
		s.scanExpr(node.X, constants)
	case *ast.SliceExpr:
		s.scanExpr(node.X, constants)
		s.scanExpr(node.Low, constants)
		s.scanExpr(node.High, constants)
		s.scanExpr(node.Max, constants)
	case *ast.StarExpr:
		s.scanExpr(node.X, constants)
	case *ast.UnaryExpr:
		s.scanExpr(node.X, constants)
	}
}

func (s *repositorySQLDoNothingUpsertScanner) scanFuncLit(node *ast.FuncLit, constants map[string]string) {
	if node == nil {
		return
	}
	previousDialectIdentifiers := s.dialectIdentifiers
	previousDBIdentifiers := s.dbIdentifiers
	s.dialectIdentifiers = repositorySQLScopedDialectIdentifiers(
		previousDialectIdentifiers,
		node.Type.Params,
		s.dialectPackageNames,
	)
	s.dbIdentifiers = repositorySQLScopedDBIdentifiers(previousDBIdentifiers, node.Type.Params)
	s.scanBlock(node.Body, repositorySQLCopyStringMap(constants))
	s.dialectIdentifiers = previousDialectIdentifiers
	s.dbIdentifiers = previousDBIdentifiers
}

func (s *repositorySQLDoNothingUpsertScanner) recordRawValue(pos token.Pos, value string) bool {
	if s.rawPattern == nil || !s.rawPattern.MatchString(value) {
		return false
	}
	message := "raw " + s.conflictFragmentName + " upsert fragment: " + strconv.Quote(firstLine(value))
	if s.includePositions {
		position := s.fset.Position(pos)
		message = position.String() + ": " + message
	}
	s.violations = append(s.violations, message)
	return true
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
	fset                *token.FileSet
	includePositions    bool
	dbIdentifiers       map[string]struct{}
	repositoryReceivers map[string]struct{}
	violations          []string
}

func (s *repositorySQLPlaceholderCallScanner) scanBlock(block *ast.BlockStmt, constants map[string]string) {
	previousDBIdentifiers := s.dbIdentifiers
	s.dbIdentifiers = repositorySQLCopyStringSet(previousDBIdentifiers)
	beforeConstants := repositorySQLCopyStringMap(constants)
	declaredNames := repositorySQLBlockDeclaredIdents(block)
	for _, stmt := range block.List {
		s.scanStmt(stmt, constants)
	}
	restoreRepositorySQLDeclaredIdents(constants, beforeConstants, declaredNames)
	s.dbIdentifiers = previousDBIdentifiers
}

func (s *repositorySQLPlaceholderCallScanner) scanStmt(stmt ast.Stmt, constants map[string]string) {
	switch node := stmt.(type) {
	case *ast.AssignStmt:
		for _, expr := range node.Rhs {
			s.scanExpr(expr, constants)
		}
		applyRepositorySQLAssignments(node.Tok, node.Lhs, node.Rhs, constants)
		repositorySQLApplyDBAssignment(node.Tok, node.Lhs, s.dbIdentifiers)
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
		scopedNames := map[string]struct{}{}
		restoreDBIdentifiers := func() {}
		if node.Init != nil {
			branchConstants, scopedNames, restoreDBIdentifiers = s.scanControlInit(node.Init, constants)
		}
		if node.Cond != nil {
			s.scanExpr(node.Cond, branchConstants)
		}
		bodyConstants := repositorySQLCopyStringMap(branchConstants)
		s.scanBlock(node.Body, bodyConstants)
		restoreRepositorySQLDeclaredIdents(bodyConstants, constants, scopedNames)
		mergeRepositorySQLRawConstants(constants, bodyConstants)
		if node.Else != nil {
			elseConstants := repositorySQLCopyStringMap(branchConstants)
			s.scanStmt(node.Else, elseConstants)
			restoreRepositorySQLDeclaredIdents(elseConstants, constants, scopedNames)
			mergeRepositorySQLRawConstants(constants, elseConstants)
		}
		restoreDBIdentifiers()
	case *ast.ForStmt:
		loopConstants := constants
		restoreDBIdentifiers := func() {}
		if node.Init != nil {
			loopConstants, _, restoreDBIdentifiers = s.scanControlInit(node.Init, constants)
		}
		if node.Cond != nil {
			s.scanExpr(node.Cond, loopConstants)
		}
		s.scanBlock(node.Body, repositorySQLCopyStringMap(loopConstants))
		if node.Post != nil {
			s.scanStmt(node.Post, repositorySQLCopyStringMap(loopConstants))
		}
		restoreDBIdentifiers()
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
		scopedNames := map[string]struct{}{}
		restoreDBIdentifiers := func() {}
		if node.Init != nil {
			switchConstants, scopedNames, restoreDBIdentifiers = s.scanControlInit(node.Init, constants)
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
			restoreRepositorySQLDeclaredIdents(clauseConstants, constants, scopedNames)
			mergeRepositorySQLRawConstants(constants, clauseConstants)
		}
		restoreDBIdentifiers()
	case *ast.TypeSwitchStmt:
		switchConstants := constants
		scopedNames := map[string]struct{}{}
		restoreDBIdentifiers := func() {}
		if node.Init != nil {
			switchConstants, scopedNames, restoreDBIdentifiers = s.scanControlInit(node.Init, constants)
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
			restoreRepositorySQLDeclaredIdents(clauseConstants, constants, scopedNames)
			mergeRepositorySQLRawConstants(constants, clauseConstants)
		}
		restoreDBIdentifiers()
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

func (s *repositorySQLPlaceholderCallScanner) scanControlInit(
	stmt ast.Stmt,
	constants map[string]string,
) (map[string]string, map[string]struct{}, func()) {
	if assign, ok := stmt.(*ast.AssignStmt); ok && assign.Tok == token.DEFINE {
		scopedConstants := repositorySQLCopyStringMap(constants)
		previousDBIdentifiers := s.dbIdentifiers
		s.dbIdentifiers = repositorySQLCopyStringSet(previousDBIdentifiers)
		s.scanStmt(assign, scopedConstants)
		return scopedConstants, repositorySQLAssignedIdentsInAssign(assign), func() {
			s.dbIdentifiers = previousDBIdentifiers
		}
	}
	s.scanStmt(stmt, constants)
	return constants, nil, func() {}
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
		repositorySQLApplyDBValueSpec(spec, s.dbIdentifiers)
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
		if repositorySQLIsDialectRewriteCall(queryArg, s.dbIdentifiers, s.repositoryReceivers) {
			return true
		}

		fragments := repositorySQLBindablePlaceholderFragments(
			queryArg,
			constants,
			s.dbIdentifiers,
			s.repositoryReceivers,
		)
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

func mergeRepositorySQLUpsertConstants(dst, src map[string]string, rawPattern *regexp.Regexp) {
	for name, value := range src {
		if existing, ok := dst[name]; ok && rawPattern != nil &&
			rawPattern.MatchString(existing) && !rawPattern.MatchString(value) {
			continue
		}
		dst[name] = value
	}
}

func clearRepositorySQLAssignedIdent(expr ast.Expr, constants map[string]string) {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name == "_" {
		return
	}
	delete(constants, ident.Name)
}

func clearRepositorySQLAssignedIdents(constants map[string]string, assigned map[string]struct{}) {
	for name := range assigned {
		delete(constants, name)
	}
}

func collectRepositorySQLAssignedIdent(expr ast.Expr, assigned map[string]struct{}) {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name == "_" {
		return
	}
	assigned[ident.Name] = struct{}{}
}

func repositorySQLAssignedIdentsInAssign(assign *ast.AssignStmt) map[string]struct{} {
	assigned := make(map[string]struct{})
	if assign == nil {
		return assigned
	}
	for _, expr := range assign.Lhs {
		collectRepositorySQLAssignedIdent(expr, assigned)
	}
	return assigned
}

func repositorySQLMutatedTrackedIdentsInStmt(stmt ast.Stmt, trackedConstants map[string]string) map[string]struct{} {
	tracked := make(map[string]struct{}, len(trackedConstants))
	for name := range trackedConstants {
		tracked[name] = struct{}{}
	}
	return repositorySQLMutatedTrackedIdentsInStmtWithScope(stmt, tracked)
}

func repositorySQLMutatedTrackedIdentsInStmtWithScope(stmt ast.Stmt, tracked map[string]struct{}) map[string]struct{} {
	mutated := make(map[string]struct{})
	switch node := stmt.(type) {
	case nil:
	case *ast.BlockStmt:
		scopedTracked := repositorySQLCopyStringSet(tracked)
		clearRepositorySQLStringSet(scopedTracked, repositorySQLBlockDeclaredIdents(node))
		for _, child := range node.List {
			mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(child, scopedTracked))
		}
	case *ast.AssignStmt:
		if node.Tok != token.DEFINE {
			for _, expr := range node.Lhs {
				collectRepositorySQLTrackedIdent(expr, tracked, mutated)
			}
		}
	case *ast.IncDecStmt:
		collectRepositorySQLTrackedIdent(node.X, tracked, mutated)
	case *ast.IfStmt:
		scopedTracked := repositorySQLCopyStringSet(tracked)
		if initAssign, ok := node.Init.(*ast.AssignStmt); ok && initAssign.Tok == token.DEFINE {
			clearRepositorySQLStringSet(scopedTracked, repositorySQLAssignedIdentsInAssign(initAssign))
		} else {
			mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Init, scopedTracked))
		}
		mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Body, scopedTracked))
		mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Else, scopedTracked))
	case *ast.ForStmt:
		scopedTracked := repositorySQLCopyStringSet(tracked)
		if initAssign, ok := node.Init.(*ast.AssignStmt); ok && initAssign.Tok == token.DEFINE {
			clearRepositorySQLStringSet(scopedTracked, repositorySQLAssignedIdentsInAssign(initAssign))
		} else {
			mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Init, scopedTracked))
		}
		mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Body, scopedTracked))
		mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Post, scopedTracked))
	case *ast.RangeStmt:
		scopedTracked := repositorySQLCopyStringSet(tracked)
		if node.Tok == token.DEFINE {
			declared := make(map[string]struct{})
			collectRepositorySQLAssignedIdent(node.Key, declared)
			collectRepositorySQLAssignedIdent(node.Value, declared)
			clearRepositorySQLStringSet(scopedTracked, declared)
		} else if node.Tok == token.ASSIGN {
			collectRepositorySQLTrackedIdent(node.Key, scopedTracked, mutated)
			collectRepositorySQLTrackedIdent(node.Value, scopedTracked, mutated)
		}
		mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Body, scopedTracked))
	case *ast.SwitchStmt:
		scopedTracked := repositorySQLCopyStringSet(tracked)
		if initAssign, ok := node.Init.(*ast.AssignStmt); ok && initAssign.Tok == token.DEFINE {
			clearRepositorySQLStringSet(scopedTracked, repositorySQLAssignedIdentsInAssign(initAssign))
		} else {
			mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Init, scopedTracked))
		}
		mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInCaseBlock(node.Body, scopedTracked))
	case *ast.TypeSwitchStmt:
		scopedTracked := repositorySQLCopyStringSet(tracked)
		if initAssign, ok := node.Init.(*ast.AssignStmt); ok && initAssign.Tok == token.DEFINE {
			clearRepositorySQLStringSet(scopedTracked, repositorySQLAssignedIdentsInAssign(initAssign))
		} else {
			mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Init, scopedTracked))
		}
		mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInCaseBlock(node.Body, scopedTracked))
	case *ast.SelectStmt:
		if node.Body != nil {
			for _, child := range node.Body.List {
				clause, ok := child.(*ast.CommClause)
				if !ok {
					continue
				}
				scopedTracked := repositorySQLCopyStringSet(tracked)
				mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(clause.Comm, scopedTracked))
				for _, bodyStmt := range clause.Body {
					mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(bodyStmt, scopedTracked))
				}
			}
		}
	case *ast.LabeledStmt:
		mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(node.Stmt, tracked))
	}
	return mutated
}

func repositorySQLMutatedTrackedIdentsInCaseBlock(block *ast.BlockStmt, tracked map[string]struct{}) map[string]struct{} {
	mutated := make(map[string]struct{})
	if block == nil {
		return mutated
	}
	for _, child := range block.List {
		clause, ok := child.(*ast.CaseClause)
		if !ok {
			continue
		}
		scopedTracked := repositorySQLCopyStringSet(tracked)
		for _, stmt := range clause.Body {
			mergeRepositorySQLStringSet(mutated, repositorySQLMutatedTrackedIdentsInStmtWithScope(stmt, scopedTracked))
		}
	}
	return mutated
}

func collectRepositorySQLTrackedIdent(expr ast.Expr, tracked, out map[string]struct{}) {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name == "_" {
		return
	}
	if _, ok := tracked[ident.Name]; ok {
		out[ident.Name] = struct{}{}
	}
}

func repositorySQLBlockDeclaredIdents(block *ast.BlockStmt) map[string]struct{} {
	declared := make(map[string]struct{})
	if block == nil {
		return declared
	}
	for _, stmt := range block.List {
		switch node := stmt.(type) {
		case *ast.AssignStmt:
			if node.Tok == token.DEFINE {
				for _, expr := range node.Lhs {
					collectRepositorySQLAssignedIdent(expr, declared)
				}
			}
		case *ast.DeclStmt:
			gen, ok := node.Decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, specNode := range gen.Specs {
				spec, ok := specNode.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, name := range spec.Names {
					if name.Name != "_" {
						declared[name.Name] = struct{}{}
					}
				}
			}
		}
	}
	return declared
}

func restoreRepositorySQLDeclaredIdents(constants, before map[string]string, declared map[string]struct{}) {
	for name := range declared {
		if value, ok := before[name]; ok {
			constants[name] = value
		} else {
			delete(constants, name)
		}
	}
}

func repositorySQLIntersectStringMaps(left, right map[string]string) map[string]string {
	out := make(map[string]string)
	for name, leftValue := range left {
		if rightValue, ok := right[name]; ok && rightValue == leftValue {
			out[name] = leftValue
		}
	}
	return out
}

func replaceRepositorySQLStringMap(dst, src map[string]string) {
	for name := range dst {
		delete(dst, name)
	}
	for name, value := range src {
		dst[name] = value
	}
}

func repositorySQLCopyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func repositorySQLCopyStringSet(in map[string]struct{}) map[string]struct{} {
	out := make(map[string]struct{}, len(in))
	for key := range in {
		out[key] = struct{}{}
	}
	return out
}

func mergeRepositorySQLStringSet(dst, src map[string]struct{}) {
	for key := range src {
		dst[key] = struct{}{}
	}
}

func clearRepositorySQLStringSet(dst, src map[string]struct{}) {
	for key := range src {
		delete(dst, key)
	}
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

func repositorySQLIsDialectRewriteCall(
	expr ast.Expr,
	dbIdentifiers map[string]struct{},
	repositoryReceivers map[string]struct{},
) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if sel.Sel.Name == "RewritePlaceholders" {
		return repositorySQLIsDBDialectMethodCall(sel.X, dbIdentifiers, repositoryReceivers)
	}
	if sel.Sel.Name != "rewrite" {
		return false
	}
	receiver, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = repositoryReceivers[receiver.Name]
	return ok
}

func repositorySQLIsOnConflictDoNothingCall(
	call *ast.CallExpr,
	dialectIdentifiers map[string]struct{},
	dbIdentifiers map[string]struct{},
	repositoryReceivers map[string]struct{},
) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "OnConflictDoNothing" &&
		repositorySQLIsDialectLikeReceiver(sel.X, dialectIdentifiers, dbIdentifiers, repositoryReceivers)
}

func repositorySQLIsOnConflictDoUpdateCall(
	call *ast.CallExpr,
	dialectIdentifiers map[string]struct{},
	dbIdentifiers map[string]struct{},
	repositoryReceivers map[string]struct{},
) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "OnConflictDoUpdate" &&
		repositorySQLIsDialectLikeReceiver(sel.X, dialectIdentifiers, dbIdentifiers, repositoryReceivers)
}

func repositorySQLIsDialectLikeReceiver(
	expr ast.Expr,
	dialectIdentifiers map[string]struct{},
	dbIdentifiers map[string]struct{},
	repositoryReceivers map[string]struct{},
) bool {
	if repositorySQLIsDBDialectMethodCall(expr, dbIdentifiers, repositoryReceivers) {
		return true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = dialectIdentifiers[ident.Name]
	return ok
}

func repositorySQLIsDBDialectMethodCall(
	expr ast.Expr,
	dbIdentifiers map[string]struct{},
	repositoryReceivers map[string]struct{},
) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Dialect" &&
		repositorySQLIsDBLikeReceiver(sel.X, dbIdentifiers, repositoryReceivers)
}

func repositorySQLIsDBLikeReceiver(
	expr ast.Expr,
	dbIdentifiers map[string]struct{},
	repositoryReceivers map[string]struct{},
) bool {
	switch node := expr.(type) {
	case *ast.Ident:
		_, ok := dbIdentifiers[node.Name]
		return ok
	case *ast.SelectorExpr:
		if node.Sel.Name != "db" {
			return false
		}
		receiver, ok := node.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, ok = repositoryReceivers[receiver.Name]
		return ok
	default:
		return false
	}
}

func repositorySQLDialectIdentifiers(
	fn *ast.FuncDecl,
	dialectPackageNames map[string]struct{},
) map[string]struct{} {
	if fn == nil || fn.Type == nil {
		return make(map[string]struct{})
	}
	return repositorySQLScopedDialectIdentifiers(nil, fn.Type.Params, dialectPackageNames)
}

func repositorySQLDBIdentifiers(fn *ast.FuncDecl) map[string]struct{} {
	if fn == nil || fn.Type == nil {
		return make(map[string]struct{})
	}
	return repositorySQLScopedDBIdentifiers(nil, fn.Type.Params)
}

func repositorySQLRepositoryReceiverIdentifiers(fn *ast.FuncDecl) map[string]struct{} {
	identifiers := make(map[string]struct{})
	if fn == nil || fn.Recv == nil {
		return identifiers
	}
	for _, field := range fn.Recv.List {
		if !repositorySQLIsRepositoryType(field.Type) {
			continue
		}
		for _, name := range field.Names {
			if name.Name != "_" {
				identifiers[name.Name] = struct{}{}
			}
		}
	}
	return identifiers
}

func repositorySQLScopedDialectIdentifiers(
	base map[string]struct{},
	fields *ast.FieldList,
	dialectPackageNames map[string]struct{},
) map[string]struct{} {
	identifiers := repositorySQLCopyStringSet(base)
	if fields == nil {
		return identifiers
	}
	for _, field := range fields.List {
		isDialect := repositorySQLIsDialectType(field.Type, dialectPackageNames)
		for _, name := range field.Names {
			if name.Name == "_" {
				continue
			}
			delete(identifiers, name.Name)
			if isDialect {
				identifiers[name.Name] = struct{}{}
			}
		}
	}
	return identifiers
}

func repositorySQLScopedDBIdentifiers(
	base map[string]struct{},
	fields *ast.FieldList,
) map[string]struct{} {
	identifiers := repositorySQLCopyStringSet(base)
	if fields == nil {
		return identifiers
	}
	for _, field := range fields.List {
		isDB := repositorySQLIsDBType(field.Type)
		for _, name := range field.Names {
			if name.Name == "_" {
				continue
			}
			delete(identifiers, name.Name)
			if isDB {
				identifiers[name.Name] = struct{}{}
			}
		}
	}
	return identifiers
}

func repositorySQLApplyDialectValueSpec(
	spec *ast.ValueSpec,
	dialectIdentifiers map[string]struct{},
	dialectPackageNames map[string]struct{},
) {
	if spec == nil || dialectIdentifiers == nil {
		return
	}
	isDialect := repositorySQLIsDialectType(spec.Type, dialectPackageNames)
	for _, name := range spec.Names {
		if name.Name == "_" {
			continue
		}
		delete(dialectIdentifiers, name.Name)
		if isDialect {
			dialectIdentifiers[name.Name] = struct{}{}
		}
	}
}

func repositorySQLApplyDBValueSpec(spec *ast.ValueSpec, dbIdentifiers map[string]struct{}) {
	if spec == nil || dbIdentifiers == nil {
		return
	}
	isDB := repositorySQLIsDBType(spec.Type)
	for _, name := range spec.Names {
		if name.Name == "_" {
			continue
		}
		delete(dbIdentifiers, name.Name)
		if isDB {
			dbIdentifiers[name.Name] = struct{}{}
		}
	}
}

func repositorySQLApplyDialectAssignment(tok token.Token, lhs []ast.Expr, dialectIdentifiers map[string]struct{}) {
	if tok != token.DEFINE || dialectIdentifiers == nil {
		return
	}
	for _, expr := range lhs {
		ident, ok := expr.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		delete(dialectIdentifiers, ident.Name)
	}
}

func repositorySQLApplyDBAssignment(tok token.Token, lhs []ast.Expr, dbIdentifiers map[string]struct{}) {
	if tok != token.DEFINE || dbIdentifiers == nil {
		return
	}
	for _, expr := range lhs {
		ident, ok := expr.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		delete(dbIdentifiers, ident.Name)
	}
}

func repositorySQLDialectPackageNames(fileAST *ast.File) map[string]struct{} {
	names := make(map[string]struct{})
	if fileAST == nil {
		return names
	}
	for _, importSpec := range fileAST.Imports {
		path, err := strconv.Unquote(importSpec.Path.Value)
		if err != nil || path != "github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect" {
			continue
		}
		if importSpec.Name == nil {
			names["dialect"] = struct{}{}
			continue
		}
		switch importSpec.Name.Name {
		case ".", "_":
		default:
			names[importSpec.Name.Name] = struct{}{}
		}
	}
	return names
}

func repositorySQLIsDBType(expr ast.Expr) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "DB"
}

func repositorySQLIsRepositoryType(expr ast.Expr) bool {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	ident, ok := expr.(*ast.Ident)
	return ok && strings.HasSuffix(ident.Name, "Repository")
}

func repositorySQLIsDialectType(expr ast.Expr, dialectPackageNames map[string]struct{}) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Dialect" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	_, ok = dialectPackageNames[pkg.Name]
	return ok
}

func repositorySQLBindablePlaceholderFragments(
	expr ast.Expr,
	constants map[string]string,
	dbIdentifiers map[string]struct{},
	repositoryReceivers map[string]struct{},
) []string {
	var fragments []string
	ast.Inspect(expr, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.CallExpr:
			if repositorySQLIsDialectRewriteCall(node, dbIdentifiers, repositoryReceivers) {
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
			name: "fake dialect rewrite placeholders rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, fake fakeDB) {
	_, _ = tx.ExecContext(ctx, fake.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?"), 1)
}`,
			want: 1,
		},
		{
			name: "repository rewrite helper direct call allowed",
			src: `package db
func (r *BookRepository) f(ctx context.Context, tx *sql.Tx) {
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
			name: "nested verified rewrite fragments allowed",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, database *DB) {
	_, _ = tx.ExecContext(ctx, "WITH deleted AS (" + database.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?") + ") SELECT 1", 1)
}`,
		},
		{
			name: "nested fake rewrite fragments rejected",
			src: `package db
func f(ctx context.Context, tx *sql.Tx, fake fakeDB) {
	_, _ = tx.ExecContext(ctx, "WITH deleted AS (" + fake.Dialect().RewritePlaceholders("DELETE FROM books WHERE id = ?") + ") SELECT 1", 1)
}`,
			want: 1,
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
			name: "raw loop body post split conflict",
			src: `package db
func f() {
	query := ` + "`" + `INSERT INTO t (id) VALUES (?)` + "`" + `
	for ; false; query += " (id) DO NOTHING" {
		query += " ON CONFLICT"
	}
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
			name: "raw helper argument rejected",
			src: `package db
const rawDoNothingTarget = " ON CONFLICT(id) DO NOTHING"
func f(database *DB) string {
	return database.Dialect().OnConflictDoNothing(rawDoNothingTarget)
}`,
			want: 1,
		},
		{
			name: "raw fake d helper argument rejected",
			src: `package db
type fakeDialect struct{}
const rawDoNothingTarget = " ON CONFLICT(id) DO NOTHING"
func f(d fakeDialect) string {
	return d.OnConflictDoNothing(rawDoNothingTarget)
}`,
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

func TestRepositorySQLRawDoUpdateUpsertDetectorSmoke(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		src              string
		packageConstants map[string]string
		want             int
	}{
		{
			name: "raw do update literal",
			src: `package db
const q = ` + "`" + `INSERT INTO t (id) VALUES (?)
ON CONFLICT(id) DO UPDATE SET id = excluded.id` + "`" + `
`,
			want: 1,
		},
		{
			name: "rewritten placeholders still raw conflict",
			src: `package db
func f(database *DB) string {
	return database.Dialect().RewritePlaceholders(` + "`" + `INSERT INTO t (id) VALUES (?)
ON CONFLICT(id) DO UPDATE SET id = excluded.id` + "`" + `)
}`,
			want: 1,
		},
		{
			name: "raw concatenated conflict",
			src: `package db
func f() string {
	return ` + "`" + `INSERT INTO t (id) VALUES (?)` + "`" + ` + " ON CONFLICT" + "(id) DO UPDATE SET id = excluded.id"
}`,
			want: 1,
		},
		{
			name: "raw incrementally assembled local conflict",
			src: `package db
func f() {
	query := ` + "`" + `INSERT INTO t (id) VALUES (?)` + "`" + `
	query += " ON CONFLICT"
	query += " (id) DO UPDATE SET id = excluded.id"
}`,
			want: 1,
		},
		{
			name: "raw loop body post split conflict",
			src: `package db
func f() {
	query := ` + "`" + `INSERT INTO t (id) VALUES (?)` + "`" + `
	for ; false; query += " (id) DO UPDATE SET id = excluded.id" {
		query += " ON CONFLICT"
	}
}`,
			want: 1,
		},
		{
			name: "raw conflict const from another file",
			src: `package db
func f() string {
	return rawDoUpdateFromAnotherFile
}`,
			packageConstants: map[string]string{
				"rawDoUpdateFromAnotherFile": `INSERT INTO t (id) VALUES (?)
ON CONFLICT(id) DO UPDATE SET id = excluded.id`,
			},
			want: 1,
		},
		{
			name: "raw helper argument rejected",
			src: `package db
const rawDoUpdateTarget = " ON CONFLICT(id) DO UPDATE SET id = excluded.id"
func f(database *DB) string {
	return database.Dialect().OnConflictDoUpdate(rawDoUpdateTarget, "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "raw fake d helper argument rejected",
			src: `package db
type fakeDialect struct{}
const rawDoUpdateTarget = " ON CONFLICT(id) DO UPDATE SET id = excluded.id"
func f(d fakeDialect) string {
	return d.OnConflictDoUpdate(rawDoUpdateTarget, "id = excluded.id")
}`,
			want: 1,
		},
		{
			name: "dialect helper allowed",
			src: `package db
func f(database *DB) string {
	return ` + "`" + `INSERT INTO t (id) VALUES (?)` + "`" + ` + database.Dialect().OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
		},
		{
			name: "dialect parameter helper allowed",
			src: `package db
import "github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
func f(d dialect.Dialect) string {
	return ` + "`" + `INSERT INTO t (id) VALUES (?)` + "`" + ` + d.OnConflictDoUpdate(" (id)", "id = excluded.id")
}`,
		},
		{
			name: "do nothing not this contract",
			src: `package db
const q = ` + "`" + `INSERT INTO t (id) VALUES (?)
ON CONFLICT(id) DO NOTHING` + "`" + `
`,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "contract_smoke.go")
			got := len(repositorySQLRawDoUpdateUpsertViolationsFromSource(t, path, tc.src, tc.packageConstants))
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

func TestRepositorySQLRawDoUpdateUpsertDetectorPackageConstantsSmoke(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	constPath := filepath.Join(dir, "constants.go")
	usePath := filepath.Join(dir, "use.go")
	mustWriteRepositorySQLSmokeFile(t, constPath, `package db
const crossFileUpdateConflictHead = " ON CONFLICT"
const crossFileUpdateConflictTail = "(id) DO UPDATE SET id = excluded.id"
const rawDoUpdateFromAnotherFile = `+"`"+`INSERT INTO t (id) VALUES (?)`+"`"+` + crossFileUpdateConflictHead + crossFileUpdateConflictTail
`)
	mustWriteRepositorySQLSmokeFile(t, usePath, `package db
func f() string {
	return rawDoUpdateFromAnotherFile
}
`)

	constants := repositorySQLPackageStringConstants(t, []string{constPath, usePath})
	violations := repositorySQLRawDoUpdateUpsertViolations(t, usePath, constants)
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
		{
			name: "fake db selector rejected",
			src: `package db
func (r *BookRepository) rewrite(query string) string {
	return r.fake.Dialect().RewritePlaceholders(query)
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

func repositorySQLRawDoUpdateUpsertViolationsFromSource(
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
	return repositorySQLRawDoUpdateUpsertViolationsFromAST(fset, fileAST, constants, false)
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

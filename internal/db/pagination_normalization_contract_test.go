package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

var (
	paginationSQLLimitPattern  = regexp.MustCompile(`(?i)\bLIMIT\b`)
	paginationSQLOffsetPattern = regexp.MustCompile(`(?i)\bOFFSET\b`)
)

func TestDBRepositoriesUseSharedPaginationNormalization(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	dbRoot := filepath.Dir(thisFile)

	// paginationNormalizerExemptions are the canonical shared normalizers whose
	// bodies legitimately contain the inline clamp shapes this contract forbids
	// everywhere else. They are exempted by (file, function) — NOT by skipping
	// the whole pagination.go file — so every OTHER function in pagination.go
	// (today or future) stays subject to the rule. A rename of either normalizer
	// is self-correcting: the renamed body is no longer exempt, so its clamps
	// trip the contract until the key here is updated. Mirrors the function-level
	// exemption in stat_before_open_contract_test.go.
	//
	// Keyed by forward-slash path relative to dbRoot (not the bare base name):
	// WalkGoSourceFiles recurses into internal/db/dialect and
	// internal/db/migrations, so a future <subdir>/pagination.go must NOT inherit
	// this carve-out. The same full-path keying is why stat_before_open keys on
	// "internal/db/db.go" rather than "db.go".
	paginationNormalizerExemptions := map[string]map[string]bool{
		"pagination.go": {
			"normalizePagination":          true,
			"normalizeUnboundedPagination": true,
		},
	}

	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{})
	var violations []string
	for _, path := range files {
		rel, err := filepath.Rel(dbRoot, path)
		if err != nil {
			t.Fatalf("filepath.Rel(%q, %q): %v", dbRoot, path, err)
		}
		relSlash := filepath.ToSlash(rel)

		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Errorf("parser.ParseFile(%q): %v", path, err)
			continue
		}
		violations = append(violations,
			inlinePaginationNormalizationViolations(fset, fileAST, paginationNormalizerExemptions[relSlash])...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"inline DB pagination normalization detected:\n%s\n\nFix: call normalizePagination or normalizeUnboundedPagination so repository defaults, caps, and offset clamping cannot drift.",
			strings.Join(violations, "\n"),
		)
	}
}

// inlinePaginationNormalizationViolations is the per-file detection seam for
// TestDBRepositoriesUseSharedPaginationNormalization. It reports every inline
// limit/offset clamp `if` in fileAST EXCEPT those inside a function named in
// exempt (the (file,func) carve-out for the shared normalizers). Keeping it a
// standalone helper lets the exemption be unit-tested directly, so a refactor
// cannot silently widen the carve-out back to a whole-file skip.
func inlinePaginationNormalizationViolations(fset *token.FileSet, fileAST *ast.File, exempt map[string]bool) []string {
	var violations []string
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || exempt[fn.Name.Name] {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			ifStmt, ok := n.(*ast.IfStmt)
			if !ok {
				return true
			}
			if !isInlinePaginationNormalization(ifStmt) {
				return true
			}
			violations = append(violations, fset.Position(ifStmt.Pos()).String())
			return true
		})
	}
	return violations
}

// TestInlinePaginationExemptionIsFunctionScoped proves the carve-out replacing
// the old whole-file pagination.go skip is function-scoped: an exempt normalizer
// is not flagged, but a NON-normalizer function carrying the same inline clamp —
// living in the very same file — still trips the contract. This is the
// regression guard for the narrowed exemption.
func TestInlinePaginationExemptionIsFunctionScoped(t *testing.T) {
	t.Parallel()

	const src = `package db

func normalizePagination(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = defaultPaginationLimit
	}
	return limit, offset
}

func ListThings(limit, offset int) {
	if limit <= 0 {
		limit = defaultPaginationLimit
	}
	_ = offset
}
`
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "pagination.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parser.ParseFile() returned unexpected error: %v", err)
	}

	exempt := map[string]bool{
		"normalizePagination":          true,
		"normalizeUnboundedPagination": true,
	}
	got := inlinePaginationNormalizationViolations(fset, fileAST, exempt)
	if len(got) != 1 {
		t.Fatalf("inlinePaginationNormalizationViolations() = %d violations, want 1 (ListThings only): %#v", len(got), got)
	}
	if !strings.Contains(got[0], "pagination.go") {
		t.Fatalf("violation should reference pagination.go, got %q", got[0])
	}
}

func TestDBLimitOffsetSQLRequiresSharedPaginationNormalization(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	dbRoot := filepath.Dir(thisFile)

	// pagination.go is scanned, not skipped: the SQL-use detector
	// (paginationSQLNormalizationViolations) only flags a limit/offset function
	// that actually builds or passes pagination SQL before normalizing, and the
	// shared normalizers do neither (they clamp and return), so they are
	// correctly not flagged without a file- or function-level carve-out.
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{})
	var violations []string
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Errorf("parser.ParseFile(%q): %v", path, err)
			continue
		}

		violations = append(violations, paginationSQLNormalizationViolations(fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"DB limit/offset SQL paths without shared pagination normalization:\n%s\n\nFix: call normalizePagination or normalizeUnboundedPagination before building/passing SQL pagination args.",
			strings.Join(violations, "\n"),
		)
	}
}

func TestDBLimitOffsetSQLNormalizationDetectorSmoke(t *testing.T) {
	t.Parallel()

	const source = `package db

func raw(limit, offset int) {
	query := "SELECT id FROM books ORDER BY id ASC LIMIT ? OFFSET ?"
	_ = query
	_ = []any{limit, offset}
}

func normalized(limit, offset int) {
	limit, offset = normalizePagination(limit, offset)
	query := "SELECT id FROM books ORDER BY id ASC LIMIT ? OFFSET ?"
	_ = query
	_ = []any{limit, offset}
}

func late(limit, offset int) {
	query := "SELECT id FROM books ORDER BY id ASC LIMIT ? OFFSET ?"
	limit, offset = normalizePagination(limit, offset)
	_ = query
	_ = []any{limit, offset}
}
`
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "pagination_detector_smoke.go", source, parser.ParseComments)
	if err != nil {
		t.Fatalf("parser.ParseFile() returned unexpected error: %v", err)
	}

	violations := paginationSQLNormalizationViolations(fset, fileAST)
	if len(violations) != 2 {
		t.Fatalf("paginationSQLNormalizationViolations() returned %d violations, want 2: %#v", len(violations), violations)
	}
	joined := strings.Join(violations, "\n")
	for _, want := range []string{"raw", "late"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("paginationSQLNormalizationViolations() missing %q violation: %#v", want, violations)
		}
	}
	if strings.Contains(joined, "normalized") {
		t.Fatalf("paginationSQLNormalizationViolations() reported normalized fixture: %#v", violations)
	}
}

func paginationSQLNormalizationViolations(fset *token.FileSet, fileAST *ast.File) []string {
	var violations []string
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !funcHasLimitOffsetParams(fn) {
			continue
		}

		usePos, ok := firstPaginationSQLUse(fn.Body)
		if !ok {
			continue
		}
		normalizerPos, ok := firstSharedPaginationNormalizerCall(fn.Body)
		if !ok || normalizerPos > usePos {
			pos := fset.Position(usePos)
			violations = append(violations, pos.String()+" in "+fn.Name.Name)
		}
	}
	return violations
}

func funcHasLimitOffsetParams(fn *ast.FuncDecl) bool {
	if fn.Type == nil || fn.Type.Params == nil {
		return false
	}
	var hasLimit, hasOffset bool
	for _, field := range fn.Type.Params.List {
		for _, name := range field.Names {
			switch name.Name {
			case "limit":
				hasLimit = true
			case "offset":
				hasOffset = true
			}
		}
	}
	return hasLimit && hasOffset
}

func firstPaginationSQLUse(body *ast.BlockStmt) (token.Pos, bool) {
	var first token.Pos
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return true
		}

		switch node := n.(type) {
		case *ast.BasicLit:
			if node.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(node.Value)
			if err != nil {
				return true
			}
			if paginationSQLLimitPattern.MatchString(value) && paginationSQLOffsetPattern.MatchString(value) {
				first = earlierPos(first, node.Pos())
			}
		case *ast.CallExpr:
			if isAppendPaginationArgs(node) || isSQLCallWithPaginationArgs(node) {
				first = earlierPos(first, node.Pos())
			}
		case *ast.CompositeLit:
			if exprReferencesIdent(node, "limit") && exprReferencesIdent(node, "offset") {
				first = earlierPos(first, node.Pos())
			}
		}
		return true
	})
	return first, first.IsValid()
}

func firstSharedPaginationNormalizerCall(body *ast.BlockStmt) (token.Pos, bool) {
	var first token.Pos
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !isSharedPaginationNormalizerCall(call) {
			return true
		}
		first = earlierPos(first, call.Pos())
		return true
	})
	return first, first.IsValid()
}

func isSharedPaginationNormalizerCall(call *ast.CallExpr) bool {
	ident, ok := call.Fun.(*ast.Ident)
	if !ok {
		return false
	}
	return ident.Name == "normalizePagination" || ident.Name == "normalizeUnboundedPagination"
}

func isAppendPaginationArgs(call *ast.CallExpr) bool {
	ident, ok := call.Fun.(*ast.Ident)
	if !ok || ident.Name != "append" {
		return false
	}
	return exprsReferenceLimitOffset(call.Args)
}

func isSQLCallWithPaginationArgs(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch selector.Sel.Name {
	case "QueryContext", "QueryRowContext", "ExecContext", "PrepareContext":
		return exprsReferenceLimitOffset(call.Args)
	default:
		return false
	}
}

func exprsReferenceLimitOffset(exprs []ast.Expr) bool {
	var hasLimit, hasOffset bool
	for _, expr := range exprs {
		hasLimit = hasLimit || exprReferencesIdent(expr, "limit")
		hasOffset = hasOffset || exprReferencesIdent(expr, "offset")
	}
	return hasLimit && hasOffset
}

func exprReferencesIdent(expr ast.Expr, name string) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if found {
			return false
		}
		ident, ok := n.(*ast.Ident)
		if ok && ident.Name == name {
			found = true
			return false
		}
		return true
	})
	return found
}

func earlierPos(current, candidate token.Pos) token.Pos {
	if !candidate.IsValid() {
		return current
	}
	if !current.IsValid() || candidate < current {
		return candidate
	}
	return current
}

func isInlinePaginationNormalization(ifStmt *ast.IfStmt) bool {
	identName, op, value, ok := paginationCondition(ifStmt.Cond)
	if !ok {
		return false
	}
	if !paginationAssignment(ifStmt.Body, identName) {
		return false
	}

	switch identName {
	case "limit":
		return (op == token.LEQ && value == 0) || (op == token.GTR && value == maxPaginationLimit)
	case "offset":
		return op == token.LSS && value == 0
	default:
		return false
	}
}

func paginationCondition(expr ast.Expr) (string, token.Token, int, bool) {
	binary, ok := expr.(*ast.BinaryExpr)
	if !ok {
		return "", token.ILLEGAL, 0, false
	}
	if ident, ok := binary.X.(*ast.Ident); ok {
		value, ok := paginationBoundValue(binary.Y)
		if ok {
			return ident.Name, binary.Op, value, true
		}
	}
	if ident, ok := binary.Y.(*ast.Ident); ok {
		value, ok := paginationBoundValue(binary.X)
		if ok {
			return ident.Name, reverseComparisonOp(binary.Op), value, true
		}
	}
	return "", token.ILLEGAL, 0, false
}

func paginationAssignment(block *ast.BlockStmt, identName string) bool {
	if block == nil {
		return false
	}
	for _, stmt := range block.List {
		assign, ok := stmt.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
			continue
		}
		ident, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || ident.Name != identName {
			continue
		}
		return true
	}
	return false
}

func paginationBoundValue(expr ast.Expr) (int, bool) {
	if ident, ok := expr.(*ast.Ident); ok && ident.Name == "maxPaginationLimit" {
		return maxPaginationLimit, true
	}
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.INT {
		value, err := strconv.Atoi(lit.Value)
		if err != nil {
			return 0, false
		}
		return value, true
	}
	return 0, false
}

func reverseComparisonOp(op token.Token) token.Token {
	switch op {
	case token.LSS:
		return token.GTR
	case token.GTR:
		return token.LSS
	case token.LEQ:
		return token.GEQ
	case token.GEQ:
		return token.LEQ
	default:
		return op
	}
}

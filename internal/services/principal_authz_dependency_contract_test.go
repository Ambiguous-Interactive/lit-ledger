package services

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestPrincipalAuthorizationDependenciesFailClosedBeforeRepositoryAccess(t *testing.T) {
	t.Parallel()

	methods, fset := parseServiceMethods(t)

	var violations []string
	principalBookService := requireServiceMethod(t, methods, "LoanService.principalBookService")
	if !methodHasNilFieldFailClosedGuard(principalBookService.fn, principalBookService.receiverName, "bookSvc") {
		violations = append(violations, fmt.Sprintf(
			"%s: LoanService.principalBookService must return ErrForbidden when bookSvc is nil",
			positionString(fset, principalBookService.fn.Name.Pos()),
		))
	}

	principalBookEditService := requireServiceMethod(t, methods, "LoanService.principalBookEditService")
	violations = append(violations, loanPrincipalBookEditServiceViolations(fset, principalBookEditService)...)

	for _, key := range []string{
		"LoanService.requireBookVisibleForPrincipal",
		"LoanService.requireBookEditForPrincipal",
		"LoanService.requireBookInstanceEditForPrincipal",
		"LoanService.requireLoanEditForPrincipal",
	} {
		method := requireServiceMethod(t, methods, key)
		violations = append(violations, loanBookServiceRepoOrderingViolations(fset, method)...)
	}

	bookEdit := requireServiceMethod(t, methods, "BookService.RequireBookEditForPrincipal")
	violations = append(violations, bookEditDependencyOrderingViolations(fset, bookEdit)...)

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"principal authorization dependency ordering violations:\n%s\n\nFix: fail closed on nil principal-aware authorization dependencies before repository or parent-resource lookups.",
			strings.Join(violations, "\n"),
		)
	}
}

type serviceMethod struct {
	fn           *ast.FuncDecl
	receiverName string
}

func parseServiceMethods(t *testing.T) (map[string]serviceMethod, *token.FileSet) {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(thisFile)
	fset := token.NewFileSet()
	methods := make(map[string]serviceMethod)
	files := testutil.WalkGoSourceFiles(t, []string{dir}, testutil.WalkOptions{})
	for _, sourcePath := range files {
		file, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", sourcePath, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv == nil {
				continue
			}
			receiverName, receiverType, ok := serviceMethodReceiver(fn)
			if !ok {
				continue
			}
			methods[receiverType+"."+fn.Name.Name] = serviceMethod{
				fn:           fn,
				receiverName: receiverName,
			}
		}
	}
	return methods, fset
}

func requireServiceMethod(t *testing.T, methods map[string]serviceMethod, key string) serviceMethod {
	t.Helper()
	method, ok := methods[key]
	if !ok {
		t.Fatalf("service method %s not found; cannot enforce authorization dependency ordering", key)
	}
	return method
}

func TestLoanPrincipalBookEditServiceContractRequiresLocalMembershipGuard(t *testing.T) {
	t.Parallel()

	const source = `package services
type BookService struct{ membershipRepo any }
type LoanService struct{ bookSvc *BookService }
type AuthPrincipal struct{}
func (s *LoanService) principalBookService() (*BookService, error) { return s.bookSvc, nil }
func (s *LoanService) principalBookEditService(principal *AuthPrincipal) (*BookService, error) {
	bookSvc, err := s.principalBookService()
	if err != nil {
		return nil, err
	}
	return bookSvc, nil
}`

	method, fset := parseServiceMethodFixture(t, source, "LoanService.principalBookEditService")
	if got := loanPrincipalBookEditServiceViolations(fset, method); len(got) == 0 {
		t.Fatal("loanPrincipalBookEditServiceViolations returned no violations for missing membershipRepo guard")
	}
}

func TestLoanPrincipalBookEditServiceContractAcceptsLocalMembershipGuard(t *testing.T) {
	t.Parallel()

	const source = `package services
type BookService struct{ membershipRepo any }
type LoanService struct{ bookSvc *BookService }
type AuthPrincipal struct{}
var ErrForbidden error
func catalogScopeForPrincipal(*AuthPrincipal) (int64, bool, error) { return 0, false, nil }
func (s *LoanService) principalBookService() (*BookService, error) { return s.bookSvc, nil }
func (s *LoanService) principalBookEditService(principal *AuthPrincipal) (*BookService, error) {
	bookSvc, err := s.principalBookService()
	if err != nil {
		return nil, err
	}
	_, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if !unrestricted && bookSvc.membershipRepo == nil {
		return nil, ErrForbidden
	}
	return bookSvc, nil
}`

	method, fset := parseServiceMethodFixture(t, source, "LoanService.principalBookEditService")
	if got := loanPrincipalBookEditServiceViolations(fset, method); len(got) > 0 {
		t.Fatalf("loanPrincipalBookEditServiceViolations returned violations for valid guard:\n%s", strings.Join(got, "\n"))
	}
}

func TestLoanPrincipalBookEditServiceContractRejectsBranchLocalMembershipGuard(t *testing.T) {
	t.Parallel()

	const source = `package services
type BookService struct{ membershipRepo any }
type LoanService struct{ bookSvc *BookService }
type AuthPrincipal struct{}
var ErrForbidden error
func (s *LoanService) principalBookService() (*BookService, error) { return s.bookSvc, nil }
func (s *LoanService) principalBookEditService(principal *AuthPrincipal) (*BookService, error) {
	bookSvc, err := s.principalBookService()
	if err != nil {
		return nil, err
	}
	if principal == nil {
		if bookSvc.membershipRepo == nil {
			return nil, ErrForbidden
		}
	}
	return bookSvc, nil
}`

	method, fset := parseServiceMethodFixture(t, source, "LoanService.principalBookEditService")
	if got := loanPrincipalBookEditServiceViolations(fset, method); len(got) == 0 {
		t.Fatal("loanPrincipalBookEditServiceViolations returned no violations for branch-local membershipRepo guard")
	}
}

func TestLoanBookServiceRepoOrderingContractRejectsBranchLocalGuard(t *testing.T) {
	t.Parallel()

	const source = `package services
type Repo struct{}
type LoanService struct{ repo *Repo; bookSvc any }
type AuthPrincipal struct{}
var ErrForbidden error
func (*Repo) GetBookIDByLoanID(int64) (int64, error) { return 0, nil }
func (s *LoanService) requireLoanEditForPrincipal(principal *AuthPrincipal, loanID int64) error {
	if loanID < 0 {
		if s.bookSvc == nil {
			return ErrForbidden
		}
	}
	_, err := s.repo.GetBookIDByLoanID(loanID)
	return err
}`

	method, fset := parseServiceMethodFixture(t, source, "LoanService.requireLoanEditForPrincipal")
	if got := loanBookServiceRepoOrderingViolations(fset, method); len(got) == 0 {
		t.Fatal("loanBookServiceRepoOrderingViolations returned no violations for branch-local bookSvc guard")
	}
}

func TestLoanBookServiceRepoOrderingContractRejectsIgnoredHelperError(t *testing.T) {
	t.Parallel()

	const source = `package services
type Repo struct{}
type LoanService struct{ repo *Repo }
type AuthPrincipal struct{}
func (*Repo) GetBookIDByLoanID(int64) (int64, error) { return 0, nil }
func (s *LoanService) principalBookEditService(*AuthPrincipal) (any, error) { return nil, nil }
func (s *LoanService) requireLoanEditForPrincipal(principal *AuthPrincipal, loanID int64) error {
	s.principalBookEditService(principal)
	_, err := s.repo.GetBookIDByLoanID(loanID)
	return err
}`

	method, fset := parseServiceMethodFixture(t, source, "LoanService.requireLoanEditForPrincipal")
	if got := loanBookServiceRepoOrderingViolations(fset, method); len(got) == 0 {
		t.Fatal("loanBookServiceRepoOrderingViolations returned no violations for ignored helper error")
	}
}

func TestFailClosedGuardContractRejectsConditionalReturn(t *testing.T) {
	t.Parallel()

	const source = `package services
type LoanService struct{ bookSvc any }
var ErrForbidden error
func (s *LoanService) principalBookService() (any, error) {
	if s.bookSvc == nil {
		if true {
			return nil, ErrForbidden
		}
	}
	return s.bookSvc, nil
}`

	method, _ := parseServiceMethodFixture(t, source, "LoanService.principalBookService")
	if methodHasNilFieldFailClosedGuard(method.fn, method.receiverName, "bookSvc") {
		t.Fatal("methodHasNilFieldFailClosedGuard accepted a conditional ErrForbidden return")
	}
}

func TestFailClosedGuardContractRejectsGatedNilCondition(t *testing.T) {
	t.Parallel()

	const source = `package services
type LoanService struct{ bookSvc any }
var ErrForbidden error
func (s *LoanService) principalBookService(other bool) (any, error) {
	if other && s.bookSvc == nil {
		return nil, ErrForbidden
	}
	return s.bookSvc, nil
}`

	method, _ := parseServiceMethodFixture(t, source, "LoanService.principalBookService")
	if methodHasNilFieldFailClosedGuard(method.fn, method.receiverName, "bookSvc") {
		t.Fatal("methodHasNilFieldFailClosedGuard accepted an unrelated gated nil check")
	}
}

func TestMembershipGuardContractRejectsWrongUnrestrictedPolarity(t *testing.T) {
	t.Parallel()

	const source = `package services
type BookService struct{ membershipRepo any }
type LoanService struct{ bookSvc *BookService }
type AuthPrincipal struct{}
var ErrForbidden error
func catalogScopeForPrincipal(*AuthPrincipal) (int64, bool, error) { return 0, false, nil }
func (s *LoanService) principalBookService() (*BookService, error) { return s.bookSvc, nil }
func (s *LoanService) principalBookEditService(principal *AuthPrincipal) (*BookService, error) {
	bookSvc, err := s.principalBookService()
	if err != nil {
		return nil, err
	}
	_, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if unrestricted && bookSvc.membershipRepo == nil {
		return nil, ErrForbidden
	}
	return bookSvc, nil
}`

	method, fset := parseServiceMethodFixture(t, source, "LoanService.principalBookEditService")
	if got := loanPrincipalBookEditServiceViolations(fset, method); len(got) == 0 {
		t.Fatal("loanPrincipalBookEditServiceViolations returned no violations for wrong unrestricted polarity")
	}
}

func TestLoanBookServiceRepoOrderingContractRejectsOverwrittenHelperError(t *testing.T) {
	t.Parallel()

	const source = `package services
type Repo struct{}
type LoanService struct{ repo *Repo }
type AuthPrincipal struct{}
func (*Repo) GetBookIDByLoanID(int64) (int64, error) { return 0, nil }
func (s *LoanService) principalBookEditService(*AuthPrincipal) (any, error) { return nil, nil }
func (s *LoanService) requireLoanEditForPrincipal(principal *AuthPrincipal, loanID int64) error {
	_, err := s.principalBookEditService(principal)
	err = nil
	if err != nil {
		return err
	}
	_, err = s.repo.GetBookIDByLoanID(loanID)
	return err
}`

	method, fset := parseServiceMethodFixture(t, source, "LoanService.requireLoanEditForPrincipal")
	if got := loanBookServiceRepoOrderingViolations(fset, method); len(got) == 0 {
		t.Fatal("loanBookServiceRepoOrderingViolations returned no violations for overwritten helper error")
	}
}

func TestBookEditDependencyOrderingContractRejectsBranchLocalGuard(t *testing.T) {
	t.Parallel()

	const source = `package services
type Repo struct{}
type BookService struct{ repo *Repo; membershipRepo any }
type AuthPrincipal struct{}
var ErrForbidden error
func (*Repo) GetByID(int64) error { return nil }
func (s *BookService) RequireBookEditForPrincipal(principal *AuthPrincipal, id int64) error {
	if id < 0 {
		if s.membershipRepo == nil {
			return ErrForbidden
		}
	}
	return s.repo.GetByID(id)
}`

	method, fset := parseServiceMethodFixture(t, source, "BookService.RequireBookEditForPrincipal")
	if got := bookEditDependencyOrderingViolations(fset, method); len(got) == 0 {
		t.Fatal("bookEditDependencyOrderingViolations returned no violations for branch-local membershipRepo guard")
	}
}

func parseServiceMethodFixture(t *testing.T, source, key string) (serviceMethod, *token.FileSet) {
	t.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("ParseFile fixture: %v", err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv == nil {
			continue
		}
		receiverName, receiverType, ok := serviceMethodReceiver(fn)
		if !ok {
			continue
		}
		if receiverType+"."+fn.Name.Name == key {
			return serviceMethod{fn: fn, receiverName: receiverName}, fset
		}
	}
	t.Fatalf("fixture service method %s not found", key)
	return serviceMethod{}, fset
}

func loanBookServiceRepoOrderingViolations(fset *token.FileSet, method serviceMethod) []string {
	receiverNames := collectReceiverAliases(method.fn.Body, method.receiverName)
	bookServiceChecked := false
	pendingErrName := ""
	var violations []string

	for _, stmt := range method.fn.Body.List {
		if !bookServiceChecked && stmtContainsReceiverField(stmt, receiverNames, "repo") {
			violations = append(violations, fmt.Sprintf(
				"%s: %s must check principalBookService/bookSvc before s.repo access",
				positionString(fset, stmt.Pos()),
				method.fn.Name.Name,
			))
		}
		if topLevelNilFieldFailClosedGuard(stmt, receiverNames, "bookSvc") {
			bookServiceChecked = true
			pendingErrName = ""
			continue
		}
		if pendingErrName != "" && topLevelErrReturnGuard(stmt, pendingErrName) {
			bookServiceChecked = true
			pendingErrName = ""
			continue
		}
		if pendingErrName != "" && stmtAssignsIdent(stmt, pendingErrName) {
			pendingErrName = ""
		}
		if errName, ok := assignedReceiverServiceCallErrName(stmt, receiverNames, "principalBookService", "principalBookEditService"); ok {
			pendingErrName = errName
		}
	}

	return violations
}

func loanPrincipalBookEditServiceViolations(fset *token.FileSet, method serviceMethod) []string {
	receiverNames := collectReceiverAliases(method.fn.Body, method.receiverName)
	bookServiceNames := make(map[string]struct{})
	bookServiceChecked := false
	pendingErrName := ""
	membershipDependencyChecked := false
	var violations []string

	for _, stmt := range method.fn.Body.List {
		switch n := stmt.(type) {
		case *ast.AssignStmt:
			for _, ident := range assignedPrincipalBookServiceNames(n, receiverNames) {
				bookServiceNames[ident] = struct{}{}
			}
		case *ast.ReturnStmt:
			if len(n.Results) == 0 {
				break
			}
			returnsBookService := returnsBookServiceValue(n, receiverNames, bookServiceNames)
			if returnsBookService && !bookServiceChecked {
				violations = append(violations, fmt.Sprintf(
					"%s: LoanService.principalBookEditService must check principalBookService/bookSvc before returning a book service",
					positionString(fset, n.Pos()),
				))
			}
			if returnsBookService && !membershipDependencyChecked {
				violations = append(violations, fmt.Sprintf(
					"%s: LoanService.principalBookEditService must check membershipRepo before returning s.bookSvc for edit authorization",
					positionString(fset, n.Pos()),
				))
			}
		}
		if topLevelNilFieldFailClosedGuard(stmt, receiverNames, "bookSvc") {
			bookServiceChecked = true
			pendingErrName = ""
		} else if pendingErrName != "" && topLevelErrReturnGuard(stmt, pendingErrName) {
			bookServiceChecked = true
			pendingErrName = ""
		} else if pendingErrName != "" && stmtAssignsIdent(stmt, pendingErrName) {
			pendingErrName = ""
		} else if errName, ok := assignedReceiverServiceCallErrName(stmt, receiverNames, "principalBookService"); ok {
			pendingErrName = errName
		}
		if topLevelScopedNilFieldFailClosedGuard(stmt, receiverNames, "unrestricted", "membershipRepo") ||
			topLevelScopedNilFieldFailClosedGuard(stmt, bookServiceNames, "unrestricted", "membershipRepo") {
			membershipDependencyChecked = true
		}
	}

	return violations
}

func bookEditDependencyOrderingViolations(fset *token.FileSet, method serviceMethod) []string {
	receiverNames := collectReceiverAliases(method.fn.Body, method.receiverName)
	membershipDependencyChecked := false
	var violations []string

	for _, stmt := range method.fn.Body.List {
		if !membershipDependencyChecked && stmtContainsReceiverCall(stmt, receiverNames, "GetByIDForPrincipal") {
			violations = append(violations, fmt.Sprintf(
				"%s: BookService.RequireBookEditForPrincipal must check membershipRepo before GetByIDForPrincipal",
				positionString(fset, stmt.Pos()),
			))
		}
		if !membershipDependencyChecked && stmtContainsReceiverField(stmt, receiverNames, "repo") {
			violations = append(violations, fmt.Sprintf(
				"%s: BookService.RequireBookEditForPrincipal must check membershipRepo before s.repo access",
				positionString(fset, stmt.Pos()),
			))
		}
		if topLevelScopedNilFieldFailClosedGuard(stmt, receiverNames, "unrestricted", "membershipRepo") {
			membershipDependencyChecked = true
		}
	}

	return violations
}

func methodHasNilFieldFailClosedGuard(fn *ast.FuncDecl, receiverName, fieldName string) bool {
	receiverNames := collectReceiverAliases(fn.Body, receiverName)
	for _, stmt := range fn.Body.List {
		if topLevelNilFieldFailClosedGuard(stmt, receiverNames, fieldName) {
			return true
		}
	}
	return false
}

func topLevelNilFieldFailClosedGuard(stmt ast.Stmt, receiverNames map[string]struct{}, fieldName string) bool {
	ifStmt, ok := stmt.(*ast.IfStmt)
	return ok && ifStmtHasNilFieldFailClosedGuard(ifStmt, receiverNames, fieldName)
}

func topLevelScopedNilFieldFailClosedGuard(stmt ast.Stmt, receiverNames map[string]struct{}, scopeName, fieldName string) bool {
	ifStmt, ok := stmt.(*ast.IfStmt)
	return ok && ifStmtHasScopedNilFieldFailClosedGuard(ifStmt, receiverNames, scopeName, fieldName)
}

func ifStmtHasNilFieldFailClosedGuard(ifStmt *ast.IfStmt, receiverNames map[string]struct{}, fieldName string) bool {
	return exprIsNilReceiverFieldCheck(ifStmt.Cond, receiverNames, fieldName) &&
		stmtListReturnsDirectIdent(ifStmt.Body.List, "ErrForbidden")
}

func ifStmtHasScopedNilFieldFailClosedGuard(ifStmt *ast.IfStmt, receiverNames map[string]struct{}, scopeName, fieldName string) bool {
	return exprIsScopedNilReceiverFieldCheck(ifStmt.Cond, receiverNames, scopeName, fieldName) &&
		stmtListReturnsDirectIdent(ifStmt.Body.List, "ErrForbidden")
}

func topLevelErrReturnGuard(stmt ast.Stmt, errName string) bool {
	ifStmt, ok := stmt.(*ast.IfStmt)
	return ok && exprIsNilIdentCheck(ifStmt.Cond, errName, "!=") &&
		stmtListReturnsDirectIdent(ifStmt.Body.List, errName)
}

func exprIsNilReceiverFieldCheck(expr ast.Expr, receiverNames map[string]struct{}, fieldName string) bool {
	binary, ok := unparenExpr(expr).(*ast.BinaryExpr)
	if !ok || binary.Op.String() != "==" {
		return false
	}
	return (exprIsNil(binary.X) && exprIsReceiverField(binary.Y, receiverNames, fieldName)) ||
		(exprIsNil(binary.Y) && exprIsReceiverField(binary.X, receiverNames, fieldName))
}

func exprIsScopedNilReceiverFieldCheck(expr ast.Expr, receiverNames map[string]struct{}, scopeName, fieldName string) bool {
	binary, ok := unparenExpr(expr).(*ast.BinaryExpr)
	if !ok || binary.Op != token.LAND {
		return false
	}
	return (exprIsNegatedIdent(binary.X, scopeName) && exprIsNilReceiverFieldCheck(binary.Y, receiverNames, fieldName)) ||
		(exprIsNegatedIdent(binary.Y, scopeName) && exprIsNilReceiverFieldCheck(binary.X, receiverNames, fieldName))
}

func exprIsNilIdentCheck(expr ast.Expr, identName, op string) bool {
	binary, ok := unparenExpr(expr).(*ast.BinaryExpr)
	if !ok || binary.Op.String() != op {
		return false
	}
	return (exprIsNil(binary.X) && exprIsIdent(binary.Y, identName)) ||
		(exprIsNil(binary.Y) && exprIsIdent(binary.X, identName))
}

func stmtListReturnsDirectIdent(stmts []ast.Stmt, identName string) bool {
	if len(stmts) != 1 {
		return false
	}
	ret, ok := stmts[0].(*ast.ReturnStmt)
	if !ok {
		return false
	}
	for _, result := range ret.Results {
		if exprIsIdent(result, identName) {
			return true
		}
	}
	return false
}

func receiverCallName(call *ast.CallExpr, receiverNames map[string]struct{}) string {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	receiver, ok := receiverIdent(selector.X)
	if !ok {
		return ""
	}
	if _, known := receiverNames[receiver.Name]; !known {
		return ""
	}
	return selector.Sel.Name
}

func stmtContainsReceiverCall(stmt ast.Stmt, receiverNames map[string]struct{}, callName string) bool {
	found := false
	ast.Inspect(stmt, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if receiverCallName(call, receiverNames) == callName {
			found = true
			return false
		}
		return true
	})
	return found
}

func receiverFieldName(selector *ast.SelectorExpr, receiverNames map[string]struct{}) string {
	receiver, ok := receiverIdent(selector.X)
	if !ok {
		return ""
	}
	if _, known := receiverNames[receiver.Name]; !known {
		return ""
	}
	return selector.Sel.Name
}

func stmtContainsReceiverField(stmt ast.Stmt, receiverNames map[string]struct{}, fieldName string) bool {
	found := false
	ast.Inspect(stmt, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if receiverFieldName(selector, receiverNames) == fieldName {
			found = true
			return false
		}
		return true
	})
	return found
}

func exprIsReceiverField(expr ast.Expr, receiverNames map[string]struct{}, fieldName string) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	return ok && receiverFieldName(selector, receiverNames) == fieldName
}

func exprIsNil(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "nil"
}

func exprIsIdent(expr ast.Expr, identName string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == identName
}

func exprIsNegatedIdent(expr ast.Expr, identName string) bool {
	unary, ok := unparenExpr(expr).(*ast.UnaryExpr)
	return ok && unary.Op == token.NOT && exprIsIdent(unparenExpr(unary.X), identName)
}

func unparenExpr(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

func stmtAssignsIdent(stmt ast.Stmt, identName string) bool {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok {
		return false
	}
	for _, lhs := range assign.Lhs {
		if exprIsIdent(lhs, identName) {
			return true
		}
	}
	return false
}

func assignedReceiverServiceCallErrName(stmt ast.Stmt, receiverNames map[string]struct{}, callNames ...string) (string, bool) {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok {
		return "", false
	}
	if len(assign.Rhs) == 1 {
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok || !receiverCallNameIn(call, receiverNames, callNames...) || len(assign.Lhs) < 2 {
			return "", false
		}
		ident, ok := assign.Lhs[1].(*ast.Ident)
		if !ok || ident.Name == "_" {
			return "", false
		}
		return ident.Name, true
	}
	if len(assign.Lhs) != len(assign.Rhs) {
		return "", false
	}
	for i, rhs := range assign.Rhs {
		call, ok := rhs.(*ast.CallExpr)
		if !ok || !receiverCallNameIn(call, receiverNames, callNames...) {
			continue
		}
		if i+1 >= len(assign.Lhs) {
			return "", false
		}
		ident, ok := assign.Lhs[i+1].(*ast.Ident)
		if !ok || ident.Name == "_" {
			return "", false
		}
		return ident.Name, true
	}
	return "", false
}

func receiverCallNameIn(call *ast.CallExpr, receiverNames map[string]struct{}, callNames ...string) bool {
	got := receiverCallName(call, receiverNames)
	for _, want := range callNames {
		if got == want {
			return true
		}
	}
	return false
}

func assignedPrincipalBookServiceNames(assign *ast.AssignStmt, receiverNames map[string]struct{}) []string {
	if len(assign.Rhs) == 1 {
		call, ok := assign.Rhs[0].(*ast.CallExpr)
		if !ok || receiverCallName(call, receiverNames) != "principalBookService" || len(assign.Lhs) == 0 {
			return nil
		}
		ident, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || ident.Name == "_" {
			return nil
		}
		return []string{ident.Name}
	}
	if len(assign.Lhs) != len(assign.Rhs) {
		return nil
	}
	var names []string
	for i, rhs := range assign.Rhs {
		call, ok := rhs.(*ast.CallExpr)
		if !ok || receiverCallName(call, receiverNames) != "principalBookService" {
			continue
		}
		ident, ok := assign.Lhs[i].(*ast.Ident)
		if ok && ident.Name != "_" {
			names = append(names, ident.Name)
		}
	}
	return names
}

func returnsBookServiceValue(ret *ast.ReturnStmt, receiverNames map[string]struct{}, bookServiceNames map[string]struct{}) bool {
	for _, result := range ret.Results {
		if exprIsReceiverField(result, receiverNames, "bookSvc") {
			return true
		}
		ident, ok := result.(*ast.Ident)
		if !ok {
			continue
		}
		if _, known := bookServiceNames[ident.Name]; known {
			return true
		}
	}
	return false
}

func positionString(fset *token.FileSet, pos token.Pos) string {
	p := fset.Position(pos)
	return fmt.Sprintf("%s:%d", filepath.ToSlash(p.Filename), p.Line)
}

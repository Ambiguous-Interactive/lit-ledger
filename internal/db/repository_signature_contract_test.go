package db

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestInvitationRepositoryMarkRedeemedSignatureStaysClockOwned(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(dbRepositoryRoot(t), "internal", "db", "identity.go"), nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(identity.go): %v", err)
	}

	fn := findRepositoryMethod(file, "InvitationRepository", "MarkRedeemed")
	if fn == nil || fn.Type.Params == nil {
		t.Fatal("InvitationRepository.MarkRedeemed must exist")
	}

	got := parameterSignatureStrings(t, fset, fn.Type.Params)
	want := []string{
		"ctx context.Context",
		"tokenHash string",
		"redeemedByUserID int64",
	}
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Fatalf("InvitationRepository.MarkRedeemed signature = (%s), want (%s); redemption timestamps must come from the repository trusted clock", strings.Join(got, ", "), strings.Join(want, ", "))
	}
}

func TestRepositoryMethodsDoNotExposeIgnoredParameters(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{})

	fset := token.NewFileSet()
	var violations []string
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !isRepositoryReceiver(fn.Recv) || fn.Type.Params == nil {
				continue
			}
			for _, param := range fn.Type.Params.List {
				if len(param.Names) == 0 {
					pos := fset.Position(param.Pos())
					violations = append(violations, pos.String()+": repository method "+fn.Name.Name+" has an unnamed parameter")
					continue
				}
				for _, name := range param.Names {
					if name.Name != "_" {
						continue
					}
					pos := fset.Position(name.Pos())
					violations = append(violations, pos.String()+": repository method "+fn.Name.Name+" has an ignored parameter")
				}
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("repository method parameters must be meaningful; remove no-op parameters instead of naming them _: \n%s", strings.Join(violations, "\n"))
	}
}

func TestRepositoryUserIDParametersRequirePositiveGuard(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{})

	fset := token.NewFileSet()
	var violations []string
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !isRepositoryReceiver(fn.Recv) || fn.Type.Params == nil {
				continue
			}
			for _, paramName := range int64UserIDParameterNames(fn.Type.Params) {
				if requirePositiveUserIDCallBeforeDBAccess(fn.Body, identExprMatcher(paramName)) {
					continue
				}
				pos := fset.Position(fn.Pos())
				violations = append(violations, pos.String()+": repository method "+fn.Name.Name+" has "+paramName+" int64 but does not call requirePositiveUserID(..., "+paramName+") before DB access")
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("repository methods accepting userID must fail fast on non-positive ids:\n%s", strings.Join(violations, "\n"))
	}
}

func TestBookRepositoryReadingStatusFilterRequiresPositiveUserIDGuard(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(dbRepositoryRoot(t), "internal", "db", "books.go"), nil, 0)
	if err != nil {
		t.Fatalf("ParseFile(books.go): %v", err)
	}

	fn := findRepositoryMethod(file, "BookRepository", "List")
	if fn == nil {
		t.Fatal("BookRepository.List must exist")
	}
	if !requirePositiveUserIDCallBeforeDBAccess(fn.Body, selectorExprMatcher("filter", "UserID")) {
		t.Fatal("BookRepository.List must call requirePositiveUserID(..., filter.UserID) before DB access for the per-user reading status filter")
	}
}

func TestLibraryOwnershipUpdatePathsDoNotApplyCreateDefaults(t *testing.T) {
	t.Parallel()

	dbRoot := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{})

	fset := token.NewFileSet()
	var violations []string
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || !strings.HasPrefix(strings.ToLower(fn.Name.Name), "update") {
				continue
			}
			if !callsCreateTimeOwnershipDefault(fn.Body) {
				continue
			}
			pos := fset.Position(fn.Pos())
			violations = append(violations, pos.String()+": "+fn.Name.Name+" applies create-time ownership/default-source normalization in an update path")
		}
	}
	if len(violations) > 0 {
		t.Fatalf("repository update paths must preserve ownership/scope fields when the in-memory model has unset values; use update-specific helpers and update owner/source columns only for explicit positive or non-empty values:\n%s", strings.Join(violations, "\n"))
	}
}

func TestRepositoryModelUserIDFieldsRequirePositiveGuard(t *testing.T) {
	t.Parallel()

	expectations := []struct {
		file         string
		receiverType string
		methodName   string
		receiver     string
		field        string
	}{
		{
			file:         "identity.go",
			receiverType: "ExternalIdentityRepository",
			methodName:   "Create",
			receiver:     "identity",
			field:        "UserID",
		},
		{
			file:         "identity.go",
			receiverType: "SessionRepository",
			methodName:   "Create",
			receiver:     "session",
			field:        "UserID",
		},
		{
			file:         "identity.go",
			receiverType: "SessionRepository",
			methodName:   "Rotate",
			receiver:     "successor",
			field:        "UserID",
		},
		{
			file:         "identity.go",
			receiverType: "UserRepository",
			methodName:   "UpdateProfileAndPreferences",
			receiver:     "user",
			field:        "ID",
		},
	}

	fset := token.NewFileSet()
	var violations []string
	for _, expectation := range expectations {
		file, err := parser.ParseFile(fset, filepath.Join(dbRepositoryRoot(t), "internal", "db", expectation.file), nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%s): %v", expectation.file, err)
		}
		fn := findRepositoryMethod(file, expectation.receiverType, expectation.methodName)
		if fn == nil {
			t.Fatalf("%s.%s must exist", expectation.receiverType, expectation.methodName)
		}
		if requirePositiveUserIDCallBeforeDBAccess(fn.Body, selectorExprMatcher(expectation.receiver, expectation.field)) {
			continue
		}
		pos := fset.Position(fn.Pos())
		violations = append(violations, pos.String()+": "+expectation.receiverType+"."+expectation.methodName+" must call requirePositiveUserID(..., "+expectation.receiver+"."+expectation.field+") before DB access")
	}
	if len(violations) > 0 {
		t.Fatalf("repository methods persisting model-carried UserID fields must fail fast:\n%s", strings.Join(violations, "\n"))
	}
}

func callsCreateTimeOwnershipDefault(body *ast.BlockStmt) bool {
	if body == nil {
		return false
	}
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		if found {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if ok && (ident.Name == "defaultLibraryIDWhenUnset" || ident.Name == "validateOrDefaultSource") {
			found = true
		}
		return !found
	})
	return found
}

func dbRepositoryRoot(t *testing.T) string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
}

func findRepositoryMethod(file *ast.File, receiverType, methodName string) *ast.FuncDecl {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != methodName {
			continue
		}
		if receiverTypeName(fn.Recv.List[0].Type) == receiverType {
			return fn
		}
	}
	return nil
}

func int64UserIDParameterNames(params *ast.FieldList) []string {
	if params == nil {
		return nil
	}
	var names []string
	for _, param := range params.List {
		if ident, ok := param.Type.(*ast.Ident); !ok || ident.Name != "int64" {
			continue
		}
		for _, paramName := range param.Names {
			if paramName.Name == "userID" || strings.HasSuffix(paramName.Name, "UserID") {
				names = append(names, paramName.Name)
			}
		}
	}
	return names
}

func identExprMatcher(name string) func(ast.Expr) bool {
	return func(expr ast.Expr) bool {
		ident, ok := expr.(*ast.Ident)
		return ok && ident.Name == name
	}
}

func selectorExprMatcher(receiver, field string) func(ast.Expr) bool {
	return func(expr ast.Expr) bool {
		selector, ok := expr.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != field {
			return false
		}
		ident, ok := selector.X.(*ast.Ident)
		return ok && ident.Name == receiver
	}
}

func requirePositiveUserIDCallBeforeDBAccess(body *ast.BlockStmt, argMatches func(ast.Expr) bool) bool {
	guardPos := requirePositiveUserIDCallPos(body, argMatches)
	if !guardPos.IsValid() {
		return false
	}
	dbAccessPos := firstRepositoryDBAccessPos(body)
	return !dbAccessPos.IsValid() || guardPos < dbAccessPos
}

func requirePositiveUserIDCallPos(body *ast.BlockStmt, argMatches func(ast.Expr) bool) token.Pos {
	if body == nil {
		return token.NoPos
	}
	var found token.Pos
	ast.Inspect(body, func(node ast.Node) bool {
		if found.IsValid() {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if !ok || ident.Name != "requirePositiveUserID" {
			return true
		}
		if argMatches(call.Args[1]) {
			found = call.Pos()
		}
		return !found.IsValid()
	})
	return found
}

func firstRepositoryDBAccessPos(body *ast.BlockStmt) token.Pos {
	if body == nil {
		return token.NoPos
	}
	var first token.Pos
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || !isRepositoryDBAccessCall(call) {
			return true
		}
		if !first.IsValid() || call.Pos() < first {
			first = call.Pos()
		}
		return true
	})
	return first
}

func isRepositoryDBAccessCall(call *ast.CallExpr) bool {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	switch selector.Sel.Name {
	case "BeginTx", "ExecContext", "QueryContext", "QueryRowContext":
		return true
	default:
		return false
	}
}

func parameterSignatureStrings(t *testing.T, fset *token.FileSet, params *ast.FieldList) []string {
	t.Helper()

	var signatures []string
	for _, param := range params.List {
		var typeBuffer bytes.Buffer
		if err := printer.Fprint(&typeBuffer, fset, param.Type); err != nil {
			t.Fatalf("printing parameter type: %v", err)
		}
		paramType := typeBuffer.String()
		if len(param.Names) == 0 {
			signatures = append(signatures, paramType)
			continue
		}
		for _, name := range param.Names {
			signatures = append(signatures, name.Name+" "+paramType)
		}
	}
	return signatures
}

func isRepositoryReceiver(fields *ast.FieldList) bool {
	if fields == nil || len(fields.List) == 0 {
		return false
	}
	return strings.HasSuffix(receiverTypeName(fields.List[0].Type), "Repository")
}

func receiverTypeName(expr ast.Expr) string {
	switch typed := expr.(type) {
	case *ast.Ident:
		return typed.Name
	case *ast.StarExpr:
		return receiverTypeName(typed.X)
	default:
		return ""
	}
}

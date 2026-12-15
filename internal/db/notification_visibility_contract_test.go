package db

import (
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

func TestNotificationRepositoryUsesLibraryVisibilityHelpers(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	dbRoot := filepath.Dir(thisFile)
	files := testutil.WalkGoSourceFiles(t, []string{dbRoot}, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatalf("WalkGoSourceFiles(%q) returned no files", dbRoot)
	}

	fset := token.NewFileSet()
	var violations []string
	for _, path := range files {
		fileAST, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		violations = append(violations, notificationRepositoryVisibilityViolations(fset, fileAST)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"notification repository visibility helpers drifted:\n%s\n\nFix: use libraryVisibleToUserCondition and appendLibraryVisibleToUserArgs in NotificationRepository queries so library-scoped visibility code stays clearly named and centralized.",
			strings.Join(violations, "\n"),
		)
	}
}

func TestNotificationRepositoryVisibilityDetector(t *testing.T) {
	t.Parallel()

	const src = `package db

func (r *NotificationRepository) notificationList() {
	_ = bookVisibleToUserCondition("n.library_id")
	args := appendBookVisibleToUserArgs(nil, 1)
	_ = args
	query := ` + "`" + `SELECT 1 FROM library_memberships lm WHERE lm.library_id = n.library_id` + "`" + `
	_ = query
}

func (r *NotificationRepository) notificationListOK() {
	_ = libraryVisibleToUserCondition("n.library_id")
	args := appendLibraryVisibleToUserArgs(nil, 1)
	_ = args
}

func bookRepositoryMayUseBookHelpers() {
	_ = bookVisibleToUserCondition("b.library_id")
	args := appendBookVisibleToUserArgs(nil, 1)
	_ = args
}
`
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, "notifications.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parser.ParseFile() returned unexpected error: %v", err)
	}

	got := notificationRepositoryVisibilityViolations(fset, fileAST)
	if len(got) != 3 {
		t.Fatalf("notificationRepositoryVisibilityViolations() = %d violations, want 3: %#v", len(got), got)
	}
	for _, violation := range got {
		if !strings.Contains(violation, "notifications.go:") {
			t.Fatalf("violation should include source position, got %q", violation)
		}
	}
}

func notificationRepositoryVisibilityViolations(fset *token.FileSet, fileAST *ast.File) []string {
	forbidden := map[string]bool{
		"appendBookVisibleToUserArgs": true,
		"bookVisibleToUserCondition":  true,
	}
	var violations []string
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || !isNotificationRepositoryMethod(fn) {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.CallExpr:
				ident, ok := node.Fun.(*ast.Ident)
				if !ok || !forbidden[ident.Name] {
					return true
				}
				violations = append(violations, fset.Position(node.Lparen).String()+": "+ident.Name)
			case *ast.BasicLit:
				if node.Kind == token.STRING && strings.Contains(node.Value, "library_memberships") {
					violations = append(violations, fset.Position(node.Pos()).String()+": inline library_memberships visibility SQL")
				}
			}
			return true
		})
	}
	return violations
}

func isNotificationRepositoryMethod(fn *ast.FuncDecl) bool {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return false
	}
	switch typ := fn.Recv.List[0].Type.(type) {
	case *ast.Ident:
		return typ.Name == "NotificationRepository"
	case *ast.StarExpr:
		ident, ok := typ.X.(*ast.Ident)
		return ok && ident.Name == "NotificationRepository"
	default:
		return false
	}
}

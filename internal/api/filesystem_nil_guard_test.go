package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

// TestFilesystemHandlerNilGuardContract pins the defensive nil-pointer
// guard in filesystem.go. Browse / Stat / Mkdir all dereference pointer
// values returned by FilesystemService; a surprise-nil would panic and
// surface as an opaque 500 with no audit-log context. The guards check
// for nil after the err check and route through handleError so the log
// trail is preserved.
//
// This is a source-level contract test because FilesystemService is a
// concrete struct (not an interface), so injecting a fake service that
// returns (nil, nil) would require extracting an interface in filesystem.go.
// This contract parses filesystem.go via go/parser and locates the target
// methods through AST declarations, then checks each method body for the
// expected nil-guard + handleError(errors.New(...)) shape.
func TestFilesystemHandlerNilGuardContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	dir := filepath.Dir(thisFile)
	path := filepath.Join(dir, "filesystem.go")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	cases := []struct {
		funcName string
		nilVar   string
		errMsg   string
	}{
		{
			funcName: "Browse",
			nilVar:   "resp",
			errMsg:   "filesystem service returned nil browse response",
		},
		{
			funcName: "Stat",
			nilVar:   "entry",
			errMsg:   "filesystem service returned nil stat entry",
		},
		{
			funcName: "Mkdir",
			nilVar:   "entry",
			errMsg:   "filesystem service returned nil mkdir entry",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.funcName, func(t *testing.T) {
			t.Parallel()

			fn, ok := findFilesystemHandlerMethod(fileAST, tc.funcName)
			if !ok {
				t.Fatalf("filesystem.go: could not locate function (h *FilesystemHandler) %s", tc.funcName)
			}

			body := funcBodySource(fset, src, fn)
			if !methodHasNilGuardWithErrorMessage(fn.Body, tc.nilVar, tc.errMsg) {
				t.Fatalf(
					"%s: missing nil guard `%s == nil` routed through handleError(c, errors.New(%q)); body:\n%s",
					tc.funcName,
					tc.nilVar,
					tc.errMsg,
					body,
				)
			}
		})
	}
}

func findFilesystemHandlerMethod(fileAST *ast.File, methodName string) (*ast.FuncDecl, bool) {
	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Name.Name != methodName {
			continue
		}
		if !isMethodOnType(fn, "FilesystemHandler") {
			continue
		}
		return fn, true
	}

	return nil, false
}

func isMethodOnType(fn *ast.FuncDecl, typeName string) bool {
	if fn == nil || fn.Recv == nil || len(fn.Recv.List) != 1 {
		return false
	}

	return recvTypeName(fn.Recv.List[0].Type) == typeName
}

func recvTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return recvTypeName(t.X)
	case *ast.IndexExpr:
		return recvTypeName(t.X)
	case *ast.IndexListExpr:
		return recvTypeName(t.X)
	default:
		return ""
	}
}

func methodHasNilGuardWithErrorMessage(body *ast.BlockStmt, nilVar, errMsg string) bool {
	if body == nil {
		return false
	}

	for _, stmt := range body.List {
		ifStmt, ok := stmt.(*ast.IfStmt)
		if !ok {
			if statementMayDereferenceVar(stmt, nilVar) {
				return false
			}
			continue
		}
		if !isNilComparison(ifStmt.Cond, nilVar) {
			if statementMayDereferenceVar(stmt, nilVar) {
				return false
			}
			continue
		}
		if ifBlockReturnsHandleErrorErrorsNew(ifStmt.Body, nilVar, errMsg) {
			return true
		}
		if statementMayDereferenceVar(stmt, nilVar) {
			return false
		}
	}

	return false
}

func statementMayDereferenceVar(stmt ast.Stmt, varName string) bool {
	if stmt == nil {
		return false
	}

	found := false
	ast.Inspect(stmt, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.SelectorExpr:
			if isIdentNamed(n.X, varName) {
				found = true
				return false
			}
		case *ast.IndexExpr:
			if isIdentNamed(n.X, varName) {
				found = true
				return false
			}
		case *ast.StarExpr:
			if isIdentNamed(n.X, varName) {
				found = true
				return false
			}
		}

		return true
	})

	return found
}

func isNilComparison(expr ast.Expr, varName string) bool {
	be, ok := expr.(*ast.BinaryExpr)
	if !ok || be.Op != token.EQL {
		return false
	}

	return (isIdentNamed(be.X, varName) && isNilIdent(be.Y)) ||
		(isNilIdent(be.X) && isIdentNamed(be.Y, varName))
}

func ifBlockReturnsHandleErrorErrorsNew(block *ast.BlockStmt, nilVar, errMsg string) bool {
	if block == nil {
		return false
	}

	for _, stmt := range block.List {
		if statementMayDereferenceVar(stmt, nilVar) {
			return false
		}

		ret, ok := stmt.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			continue
		}
		call, ok := ret.Results[0].(*ast.CallExpr)
		if !ok {
			continue
		}
		if isHandleErrorErrorsNewCall(call, errMsg) {
			return true
		}
	}

	return false
}

func isHandleErrorErrorsNewCall(call *ast.CallExpr, errMsg string) bool {
	if call == nil {
		return false
	}

	handleIdent, ok := call.Fun.(*ast.Ident)
	if !ok || handleIdent.Name != "handleError" {
		return false
	}
	if len(call.Args) != 2 {
		return false
	}
	if !isIdentNamed(call.Args[0], "c") {
		return false
	}

	errNewCall, ok := call.Args[1].(*ast.CallExpr)
	if !ok {
		return false
	}
	if !isErrorsNewCall(errNewCall) || len(errNewCall.Args) != 1 {
		return false
	}

	msg, ok := stringLiteralValueFromExpr(errNewCall.Args[0])
	if !ok {
		return false
	}

	return msg == errMsg
}

func isErrorsNewCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || sel.Sel.Name != "New" {
		return false
	}

	return isIdentNamed(sel.X, "errors")
}

func isIdentNamed(expr ast.Expr, name string) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == name
}

func isNilIdent(expr ast.Expr) bool {
	return isIdentNamed(expr, "nil")
}

func stringLiteralValueFromExpr(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}

	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}

	return value, true
}

func funcBodySource(fset *token.FileSet, src []byte, fn *ast.FuncDecl) string {
	if fn == nil || fn.Body == nil {
		return ""
	}

	file := fset.File(fn.Body.Pos())
	if file == nil {
		return ""
	}

	start := file.Offset(fn.Body.Lbrace) + 1
	end := file.Offset(fn.Body.Rbrace)
	if start < 0 || end < 0 || start > end || end > len(src) {
		return ""
	}

	return string(src[start:end])
}

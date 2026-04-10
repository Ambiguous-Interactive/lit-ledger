package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/services"
)

func TestRequireNonNilDependencyPanicsOnTypedNilPointer(t *testing.T) {
	t.Parallel()

	var svc *services.BookService
	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Fatal("expected panic for nil dependency")
		}
		got, ok := recovered.(string)
		if !ok {
			t.Fatalf("panic value has type %T, want string: %v", recovered, recovered)
		}
		want := dependencyPanicMessage("NewBookHandler", "BookService")
		if got != want {
			t.Fatalf("panic message = %q, want %q", got, want)
		}
	}()

	requireNonNilDependency("NewBookHandler", "BookService", svc)
}

func TestRequireNonNilDependencyAllowsNonNilPointer(t *testing.T) {
	t.Parallel()

	requireNonNilDependency("NewBookHandler", "BookService", &services.BookService{})
}

func TestNewHandlerConstructorsGuardPointerDependencies(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	dir := filepath.Dir(thisFile)
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(info fs.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatalf("ParseDir(%q): %v", dir, err)
	}

	if len(pkgs) == 0 {
		t.Fatalf("no non-test packages found in %q", dir)
	}

	pkgNames := make([]string, 0, len(pkgs))
	for pkgName := range pkgs {
		pkgNames = append(pkgNames, pkgName)
	}
	sort.Strings(pkgNames)

	for _, pkgName := range pkgNames {
		pkg := pkgs[pkgName]
		if pkg == nil {
			continue
		}

		fileNames := make([]string, 0, len(pkg.Files))
		for fileName := range pkg.Files {
			fileNames = append(fileNames, fileName)
		}
		sort.Strings(fileNames)

		for _, fileName := range fileNames {
			file := pkg.Files[fileName]
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil || fn.Name == nil || fn.Type == nil || fn.Type.Params == nil || fn.Body == nil {
					continue
				}
				if !strings.HasPrefix(fn.Name.Name, "New") || !strings.HasSuffix(fn.Name.Name, "Handler") {
					continue
				}

				pointerParams := pointerParameterNames(fn.Type.Params)
				if len(pointerParams) == 0 {
					continue
				}
				sort.Strings(pointerParams)

				guardedAtStart := map[string]bool{}
				for _, stmt := range fn.Body.List {
					paramName, ok := guardedParameterFromStatement(stmt, fn.Name.Name)
					if !ok {
						break
					}
					guardedAtStart[paramName] = true
				}

				for _, paramName := range pointerParams {
					if !guardedAtStart[paramName] {
						t.Errorf("%s (%s:%s) must guard pointer dependency %q with requireNonNilDependency", fn.Name.Name, pkgName, filepath.Base(fileName), paramName)
					}
				}
			}
		}
	}
}

func guardedParameterFromStatement(stmt ast.Stmt, constructorName string) (string, bool) {
	exprStmt, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return "", false
	}

	call, ok := exprStmt.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 3 {
		return "", false
	}

	ident, ok := call.Fun.(*ast.Ident)
	if !ok || ident.Name != "requireNonNilDependency" {
		return "", false
	}

	guardedConstructorName, ok := stringLiteralValue(call.Args[0])
	if !ok || guardedConstructorName != constructorName {
		return "", false
	}

	paramRef, ok := call.Args[2].(*ast.Ident)
	if !ok || paramRef.Name == "" {
		return "", false
	}

	return paramRef.Name, true
}

func pointerParameterNames(fields *ast.FieldList) []string {
	if fields == nil {
		return nil
	}

	var names []string
	for _, field := range fields.List {
		if field == nil {
			continue
		}
		if _, ok := field.Type.(*ast.StarExpr); !ok {
			continue
		}
		for _, name := range field.Names {
			if name != nil {
				names = append(names, name.Name)
			}
		}
	}
	return names
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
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

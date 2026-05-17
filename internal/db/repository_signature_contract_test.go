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

	"github.com/wallstop/lit-ledger/internal/testutil"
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

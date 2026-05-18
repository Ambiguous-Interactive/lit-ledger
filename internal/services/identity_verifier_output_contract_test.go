package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/testutil"
)

func TestIdentityServiceOutputsDoNotExposeVerifierModels(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	files := testutil.WalkGoSourceFiles(t, []string{"."}, testutil.WalkOptions{})
	var violations []string
	for _, path := range files {
		if filepath.Base(path) != "auth_service.go" {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q) returned error: %v", path, err)
		}
		for _, decl := range file.Decls {
			switch node := decl.(type) {
			case *ast.GenDecl:
				violations = append(violations, authServiceOutputTypeViolations(fset, node)...)
			case *ast.FuncDecl:
				violations = append(violations, identityServiceReturnViolations(fset, node)...)
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("identity service verifier output contract violations:\n  %s", strings.Join(violations, "\n  "))
	}
}

func authServiceOutputTypeViolations(fset *token.FileSet, decl *ast.GenDecl) []string {
	var violations []string
	for _, spec := range decl.Specs {
		typeSpec, ok := spec.(*ast.TypeSpec)
		if !ok || !typeSpec.Name.IsExported() {
			continue
		}
		structType, ok := typeSpec.Type.(*ast.StructType)
		if !ok {
			continue
		}
		for _, field := range structType.Fields.List {
			if identityVerifierModelType(field.Type) {
				violations = append(violations, fset.Position(field.Pos()).String()+": exported identity service output type "+typeSpec.Name.Name+" exposes models.Session/models.Invitation instead of a verifier-free view")
			}
			for _, name := range field.Names {
				if strings.Contains(strings.ToLower(name.Name), "tokenhash") {
					violations = append(violations, fset.Position(name.Pos()).String()+": exported identity service output type "+typeSpec.Name.Name+" exposes token-hash field "+name.Name)
				}
			}
		}
	}
	return violations
}

func identityServiceReturnViolations(fset *token.FileSet, fn *ast.FuncDecl) []string {
	if fn.Recv == nil || fn.Type.Results == nil || receiverTypeName(fn.Recv) != "IdentityService" {
		return nil
	}
	var violations []string
	for _, result := range fn.Type.Results.List {
		if identityVerifierModelType(result.Type) {
			violations = append(violations, fset.Position(result.Pos()).String()+": IdentityService."+fn.Name.Name+" returns models.Session/models.Invitation instead of a verifier-free view")
		}
	}
	return violations
}

func identityVerifierModelType(expr ast.Expr) bool {
	switch node := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := node.X.(*ast.Ident)
		return ok && pkg.Name == "models" && (node.Sel.Name == "Session" || node.Sel.Name == "Invitation")
	case *ast.StarExpr:
		return identityVerifierModelType(node.X)
	case *ast.ArrayType:
		return identityVerifierModelType(node.Elt)
	}
	return false
}

func receiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	switch node := recv.List[0].Type.(type) {
	case *ast.Ident:
		return node.Name
	case *ast.StarExpr:
		if ident, ok := node.X.(*ast.Ident); ok {
			return ident.Name
		}
	}
	return ""
}

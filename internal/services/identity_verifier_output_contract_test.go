package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

const identityModelsImportPath = "github.com/Ambiguous-Interactive/lit-ledger/internal/models"

// TestIdentityServiceOutputsDoNotExposeVerifierModels enforces rule 35 across
// the ENTIRE services package, not just auth_service.go: no exported,
// caller-facing services output may expose models.Session / models.Invitation
// (the verifier-hash carriers) or a *TokenHash field — outputs must use a
// verifier-free view.
//
// Scanning every services file instead of a single hard-coded filename closes a
// bypass: the old `filepath.Base(path) != "auth_service.go"` gate meant a new
// identity output type or accessor added in any OTHER services file was never
// checked, and a rename of auth_service.go would have silently zeroed out the
// scan (a passing-but-vacuous contract). The empty-result guard below makes a
// vacuous scan fail loudly instead.
func TestIdentityServiceOutputsDoNotExposeVerifierModels(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	files := testutil.WalkGoSourceFiles(t, []string{"."}, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatal("no services Go source files found; the verifier-output scan would be vacuous")
	}
	var violations []string
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q) returned error: %v", path, err)
		}
		violations = append(violations, verifierOutputViolations(fset, file)...)
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("identity verifier output contract violations (rule 35):\n  %s", strings.Join(violations, "\n  "))
	}
}

// verifierOutputViolations is the per-file detection seam shared by the
// repo-wide contract and its unit self-test (TestVerifierOutputDetector). It
// resolves the file-local import name(s) of internal/models via
// testutil.ImportLocalNames (rule 19, so an aliased or dot import is honored —
// an aliased models import must not bypass the type check) and reports both
// exported output-type exposures and exported accessor return exposures.
func verifierOutputViolations(fset *token.FileSet, file *ast.File) []string {
	modelsNames, modelsDot, _ := testutil.ImportLocalNames(file, identityModelsImportPath)
	matcher := verifierModelMatcher{names: modelsNames, dotImported: modelsDot}

	var violations []string
	for _, decl := range file.Decls {
		switch node := decl.(type) {
		case *ast.GenDecl:
			violations = append(violations, matcher.outputTypeViolations(fset, node)...)
		case *ast.FuncDecl:
			violations = append(violations, matcher.returnViolations(fset, node)...)
		}
	}
	return violations
}

// verifierModelMatcher resolves whether an AST type expression denotes
// models.Session / models.Invitation under the file-local import name(s) of
// internal/models (honoring aliased and dot imports).
type verifierModelMatcher struct {
	names       map[string]struct{}
	dotImported bool
}

// isVerifierModel reports whether expr names models.Session / models.Invitation,
// unwrapping pointers and slices so *models.Session and []models.Invitation
// match too.
func (m verifierModelMatcher) isVerifierModel(expr ast.Expr) bool {
	switch node := expr.(type) {
	case *ast.SelectorExpr:
		pkg, ok := node.X.(*ast.Ident)
		if !ok {
			return false
		}
		if _, known := m.names[pkg.Name]; !known {
			return false
		}
		return node.Sel.Name == "Session" || node.Sel.Name == "Invitation"
	case *ast.Ident:
		return m.dotImported && (node.Name == "Session" || node.Name == "Invitation")
	case *ast.StarExpr:
		return m.isVerifierModel(node.X)
	case *ast.ArrayType:
		return m.isVerifierModel(node.Elt)
	}
	return false
}

// outputTypeViolations flags any EXPORTED struct type whose fields expose a
// verifier model or carry a *TokenHash field (the verifier secret). It keys on
// exported-ness + field type/name, never on filename, so it generalizes
// correctly to every services file.
func (m verifierModelMatcher) outputTypeViolations(fset *token.FileSet, decl *ast.GenDecl) []string {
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
			if m.isVerifierModel(field.Type) {
				violations = append(violations, fset.Position(field.Pos()).String()+": exported services output type "+typeSpec.Name.Name+" exposes models.Session/models.Invitation instead of a verifier-free view")
			}
			for _, name := range field.Names {
				if strings.Contains(strings.ToLower(name.Name), "tokenhash") {
					violations = append(violations, fset.Position(name.Pos()).String()+": exported services output type "+typeSpec.Name.Name+" exposes token-hash field "+name.Name)
				}
			}
		}
	}
	return violations
}

// returnViolations flags any EXPORTED function or method whose results expose a
// verifier model. It is no longer scoped to an IdentityService receiver: any
// exported caller-facing accessor that returns models.Session/models.Invitation
// is a leak regardless of receiver (or whether it is a free function).
// Unexported helpers are not caller-facing and stay out of scope.
func (m verifierModelMatcher) returnViolations(fset *token.FileSet, fn *ast.FuncDecl) []string {
	if fn.Name == nil || !fn.Name.IsExported() || fn.Type == nil || fn.Type.Results == nil {
		return nil
	}
	owner := fn.Name.Name
	if recv := receiverTypeName(fn.Recv); recv != "" {
		owner = recv + "." + fn.Name.Name
	}
	var violations []string
	for _, result := range fn.Type.Results.List {
		if m.isVerifierModel(result.Type) {
			violations = append(violations, fset.Position(result.Pos()).String()+": exported "+owner+" returns models.Session/models.Invitation instead of a verifier-free view")
		}
	}
	return violations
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

// TestVerifierOutputDetector exercises the detector predicate over parser-on-
// string fixtures (no real files), per the repo practice that a contract test
// carries its own unit coverage so a future refactor cannot silently disarm it.
// It pins the positive shapes (exported field/return exposures across in-package,
// pointer, slice, aliased-import, free-function, and non-IdentityService-receiver
// forms) and the negative shapes (unexported type/func, a verifier model passed
// as a PARAM rather than returned, and a view-returning accessor).
func TestVerifierOutputDetector(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "exported struct field typed models.Session IS flagged",
			src: `package services
import "github.com/Ambiguous-Interactive/lit-ledger/internal/models"
type Out struct{ S models.Session }`,
			want: 1,
		},
		{
			name: "exported struct field typed *models.Invitation IS flagged",
			src: `package services
import "github.com/Ambiguous-Interactive/lit-ledger/internal/models"
type Out struct{ I *models.Invitation }`,
			want: 1,
		},
		{
			name: "exported struct TokenHash field IS flagged",
			src: `package services
type Out struct{ TokenHash string }`,
			want: 1,
		},
		{
			name: "exported method returning *models.Session on a non-IdentityService receiver IS flagged",
			src: `package services
import "github.com/Ambiguous-Interactive/lit-ledger/internal/models"
type SessionService struct{}
func (s *SessionService) Latest() *models.Session { return nil }`,
			want: 1,
		},
		{
			name: "exported free function returning []models.Invitation IS flagged",
			src: `package services
import "github.com/Ambiguous-Interactive/lit-ledger/internal/models"
func FetchInvitations() []models.Invitation { return nil }`,
			want: 1,
		},
		{
			name: "aliased models import is still resolved",
			src: `package services
import m "github.com/Ambiguous-Interactive/lit-ledger/internal/models"
type Out struct{ S m.Session }`,
			want: 1,
		},
		{
			name: "unexported type with models.Session field is NOT flagged",
			src: `package services
import "github.com/Ambiguous-Interactive/lit-ledger/internal/models"
type out struct{ S models.Session }`,
			want: 0,
		},
		{
			// A verifier model passed as a parameter is outside the return-value contract.
			name: "exported method taking *models.Session as a param is NOT flagged",
			src: `package services
import "github.com/Ambiguous-Interactive/lit-ledger/internal/models"
type IdentityService struct{}
func (s *IdentityService) Principal(session *models.Session) error { return nil }`,
			want: 0,
		},
		{
			name: "unexported function returning *models.Session is NOT flagged",
			src: `package services
import "github.com/Ambiguous-Interactive/lit-ledger/internal/models"
func loadSession() *models.Session { return nil }`,
			want: 0,
		},
		{
			name: "exported accessor returning a verifier-free view is NOT flagged",
			src: `package services
type IdentityService struct{}
type SessionView struct{ ID int64 }
func (s *IdentityService) View() SessionView { return SessionView{} }`,
			want: 0,
		},
		{
			name: "bare Session ident without a models import is NOT flagged",
			src: `package services
type Session struct{}
type Out struct{ S Session }`,
			want: 0,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "fixture.go", tc.src, 0)
			if err != nil {
				t.Fatalf("ParseFile fixture: %v", err)
			}
			got := verifierOutputViolations(fset, file)
			if len(got) != tc.want {
				t.Fatalf("verifierOutputViolations() = %d violations %v, want %d", len(got), got, tc.want)
			}
		})
	}
}

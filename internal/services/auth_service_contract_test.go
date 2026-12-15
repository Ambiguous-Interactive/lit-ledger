package services

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func TestIdentityServiceDoesNotReauthenticateInsidePrincipalAwareMethods(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	var violations []string
	files := testutil.WalkGoSourceFiles(t, []string{"."}, testutil.WalkOptions{})
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile(%q) returned error: %v", path, err)
		}
		violations = append(violations, identityServiceAuthBoundaryViolations(fset, file)...)
	}

	if len(violations) > 0 {
		t.Fatalf("IdentityService methods must consume middleware-provided principals instead of re-authenticating bearer tokens:\n%s", strings.Join(violations, "\n"))
	}
}

func TestIdentityServiceAuthBoundaryContractDetectsEvasions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		source    string
		wantParts []string
	}{
		{
			name: "raw token wrapper signature",
			source: `package services
				type IdentityService struct{}
				func (s *IdentityService) Logout(rawToken string) error { return nil }`,
			wantParts: []string{"accepts raw bearer/session token parameter rawToken"},
		},
		{
			name: "generic token wrapper signature",
			source: `package services
				type IdentityService struct{}
				func (s *IdentityService) Logout(token string) error { return nil }`,
			wantParts: []string{"accepts raw bearer/session token parameter token"},
		},
		{
			name: "underscore token wrapper signature",
			source: `package services
				type IdentityService struct{}
				func (s *IdentityService) Logout(raw_token string) error { return nil }`,
			wantParts: []string{"accepts raw bearer/session token parameter raw_token"},
		},
		{
			name: "direct reauthentication",
			source: `package services
				type IdentityService struct{}
				func (s *IdentityService) LogoutPrincipal() error {
					_, _ = s.AuthenticateBearerToken("", "")
					return nil
				}`,
			wantParts: []string{"re-authenticates a bearer token"},
		},
		{
			name: "method expression reauthentication",
			source: `package services
				type IdentityService struct{}
				func (s *IdentityService) LogoutPrincipal() error {
					_ = (*IdentityService).AuthenticateBearerToken
					return nil
				}`,
			wantParts: []string{"re-authenticates a bearer token"},
		},
		{
			name: "authenticator owns raw token verification",
			source: `package services
				type IdentityService struct{}
				func (s *IdentityService) AuthenticateBearerToken(rawToken string) (any, error) {
					return nil, nil
				}`,
		},
		{
			name: "other services ignored",
			source: `package services
				type OtherService struct{}
				func (s *OtherService) Logout(rawToken string) error { return nil }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, tc.name+".go", tc.source, 0)
			if err != nil {
				t.Fatalf("ParseFile() returned error: %v", err)
			}
			violations := strings.Join(identityServiceAuthBoundaryViolations(fset, file), "\n")
			for _, want := range tc.wantParts {
				if !strings.Contains(violations, want) {
					t.Fatalf("violations = %q, want substring %q", violations, want)
				}
			}
			if len(tc.wantParts) == 0 && violations != "" {
				t.Fatalf("violations = %q, want none", violations)
			}
		})
	}
}

func identityServiceAuthBoundaryViolations(fset *token.FileSet, file *ast.File) []string {
	var violations []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name == "AuthenticateBearerToken" {
			continue
		}
		if !isIdentityServiceMethod(fn) {
			continue
		}
		violations = append(violations, rawBearerTokenParameterViolations(fset, fn)...)
		if fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			selector, ok := node.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "AuthenticateBearerToken" {
				return true
			}
			violations = append(violations, fset.Position(selector.Sel.Pos()).String()+": IdentityService."+fn.Name.Name+" re-authenticates a bearer token")
			return true
		})
	}
	return violations
}

func isIdentityServiceMethod(fn *ast.FuncDecl) bool {
	if len(fn.Recv.List) != 1 {
		return false
	}
	star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	receiverType, ok := star.X.(*ast.Ident)
	return ok && receiverType.Name == "IdentityService"
}

func rawBearerTokenParameterViolations(fset *token.FileSet, fn *ast.FuncDecl) []string {
	if fn.Type.Params == nil {
		return nil
	}
	var violations []string
	for _, field := range fn.Type.Params.List {
		ident, ok := field.Type.(*ast.Ident)
		if !ok || ident.Name != "string" {
			continue
		}
		for _, name := range field.Names {
			if rawBearerTokenParamName(name.Name) {
				violations = append(violations, fset.Position(name.Pos()).String()+": IdentityService."+fn.Name.Name+" accepts raw bearer/session token parameter "+name.Name)
			}
		}
	}
	return violations
}

func rawBearerTokenParamName(name string) bool {
	normalized := strings.ToLower(name)
	normalized = strings.ReplaceAll(normalized, "_", "")
	normalized = strings.ReplaceAll(normalized, "-", "")
	switch normalized {
	case "token", "rawtoken", "bearertoken", "rawbearertoken", "sessiontoken", "rawsessiontoken", "authtoken", "authorization", "authorizationheader":
		return true
	default:
		return false
	}
}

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

// notificationForPrincipalScopeSkip lists NotificationService *ForPrincipal
// methods that legitimately do NOT call catalogScopeForPrincipal, each with a
// justification. The scope resolver maps a principal to (userID, unrestricted),
// which is exactly the membership-filter input every notification read/mutator
// repo call needs; a ForPrincipal method that resolves scope a different way
// must be listed here so the contract stays honest rather than silently passing.
var notificationForPrincipalScopeSkip = map[string]string{
	// StreamVisibilityForPrincipal computes the SSE visibility SET itself from
	// principal.InstanceAdmin + membershipRepo.ListByUser (it returns the member
	// library-id set, not a (userID, unrestricted) tuple), so it does not — and
	// should not — route through catalogScopeForPrincipal.
	"StreamVisibilityForPrincipal": "resolves the stream visibility set via principal.InstanceAdmin + membershipRepo.ListByUser, not the (userID, unrestricted) scope tuple",
}

// TestNotificationForPrincipalMethodsResolveCatalogScope statically pins that
// every NotificationService method whose name ends in "ForPrincipal" resolves
// its authorization scope through catalogScopeForPrincipal, EXCEPT the
// explicitly justified entries in notificationForPrincipalScopeSkip. This stops
// a future refactor from dropping the scope resolution on a notification
// read/mutator — which would silently widen a member's visibility to SYSTEM /
// other-library notifications.
//
// It is parser-based (rule 17): it walks via testutil.WalkGoSourceFiles
// (rule 23), parses each services .go file with go/parser, finds every
// *ast.FuncDecl on receiver type NotificationService whose name ends with
// "ForPrincipal", and asserts the body contains a call to the unqualified
// function catalogScopeForPrincipal (it is a package-private function in
// package services, so no import-local resolution is needed; a bare call
// ident is the only shape).
func TestNotificationForPrincipalMethodsResolveCatalogScope(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(thisFile)
	fset := token.NewFileSet()
	files := testutil.WalkGoSourceFiles(t, []string{dir}, testutil.WalkOptions{})

	seen := map[string]struct{}{}
	var violations []string
	for _, sourcePath := range files {
		fileAST, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", sourcePath, err)
		}
		for _, decl := range fileAST.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv == nil {
				continue
			}
			_, receiverType, ok := serviceMethodReceiver(fn)
			if !ok || receiverType != "NotificationService" {
				continue
			}
			if !strings.HasSuffix(fn.Name.Name, "ForPrincipal") {
				continue
			}
			seen[fn.Name.Name] = struct{}{}
			if _, skip := notificationForPrincipalScopeSkip[fn.Name.Name]; skip {
				continue
			}
			if !funcBodyCallsIdent(fn, "catalogScopeForPrincipal") {
				violations = append(violations, fmt.Sprintf(
					"%s: NotificationService.%s must call catalogScopeForPrincipal to resolve (userID, unrestricted) scope (or be added to notificationForPrincipalScopeSkip with a justification)",
					positionString(fset, fn.Name.Pos()),
					fn.Name.Name,
				))
			}
		}
	}

	// Guard against a stale skip list: every skip entry must name a real
	// ForPrincipal method, otherwise a renamed/removed method would leave a
	// dead exemption that could later mask a real regression.
	for name := range notificationForPrincipalScopeSkip {
		if _, ok := seen[name]; !ok {
			violations = append(violations, fmt.Sprintf(
				"notificationForPrincipalScopeSkip entry %q does not match any NotificationService *ForPrincipal method; remove the stale exemption",
				name,
			))
		}
	}

	// Sanity: the scan must have found the known notification ForPrincipal
	// methods, so a walk/parse regression that silently finds nothing fails
	// loudly instead of passing vacuously.
	for _, required := range []string{
		"GetByIDForPrincipal",
		"ListForPrincipal",
		"UnreadCountForPrincipal",
		"MarkAsReadForPrincipal",
		"MarkAllAsReadForPrincipal",
		"DeleteForPrincipal",
		"StreamVisibilityForPrincipal",
	} {
		if _, ok := seen[required]; !ok {
			violations = append(violations, fmt.Sprintf(
				"expected NotificationService.%s to be discovered by the scan but it was not; the walk or receiver match regressed",
				required,
			))
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("notification ForPrincipal scope-resolution contract violations:\n%s", strings.Join(violations, "\n"))
	}
}

// funcBodyCallsIdent reports whether fn's body contains a call whose Fun is the
// bare identifier name (a package-local function call such as
// catalogScopeForPrincipal). It deliberately matches only the *ast.Ident call
// shape — package-qualified or method-call shapes are not this contract's
// target.
func funcBodyCallsIdent(fn *ast.FuncDecl, name string) bool {
	found := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if ok && ident.Name == name {
			found = true
			return false
		}
		return true
	})
	return found
}

// TestNotificationForPrincipalScopeDetectorLogic self-tests funcBodyCallsIdent
// over parser-on-string fixtures (rule 19): a method that calls
// catalogScopeForPrincipal is detected, one that does not is not, and a
// same-named method call (selector shape) is NOT mistaken for the package-local
// function call.
func TestNotificationForPrincipalScopeDetectorLogic(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want bool
	}{
		{
			name: "direct call is detected",
			src: `package services
func (s *NotificationService) ListForPrincipal() {
	_, _, _ = catalogScopeForPrincipal(nil)
}`,
			want: true,
		},
		{
			name: "missing call is not detected",
			src: `package services
func (s *NotificationService) ListForPrincipal() {
	_ = s.repo
}`,
			want: false,
		},
		{
			name: "selector method call with same name is not detected",
			src: `package services
func (s *NotificationService) ListForPrincipal() {
	s.catalogScopeForPrincipal(nil)
}`,
			want: false,
		},
		{
			name: "nested call inside if is detected",
			src: `package services
func (s *NotificationService) ListForPrincipal() {
	if _, u, err := catalogScopeForPrincipal(nil); err != nil {
		_ = u
	}
}`,
			want: true,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			fileAST, err := parser.ParseFile(fset, "fixture.go", tc.src, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("ParseFile fixture: %v", err)
			}
			var fn *ast.FuncDecl
			for _, decl := range fileAST.Decls {
				if d, ok := decl.(*ast.FuncDecl); ok {
					fn = d
					break
				}
			}
			if fn == nil {
				t.Fatal("fixture function not found")
			}
			if got := funcBodyCallsIdent(fn, "catalogScopeForPrincipal"); got != tc.want {
				t.Fatalf("funcBodyCallsIdent = %v, want %v", got, tc.want)
			}
		})
	}
}

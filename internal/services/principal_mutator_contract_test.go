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

	"github.com/wallstop/lit-ledger/internal/testutil"
)

var principalMutatorPublicDelegationAllowlist = map[string]map[string]string{
	"BookService.CreateForPrincipal": {
		"Create": "CreateForPrincipal only adds library authorization/defaulting; Create remains the validation and event boundary.",
	},
	"BookService.UpdateForPrincipal": {
		"Update": "UpdateForPrincipal authorizes the current library and preserves immutable scope fields before Update performs shared validation/publish.",
	},
	"BookService.DeleteForPrincipal": {
		"Delete": "Delete has no duplicate validation; it owns the repository delete and realtime event publication after authorization.",
	},
	"BookService.SetBookRelationshipsForPrincipal": {
		"SetBookRelationships": "SetBookRelationships has no duplicate validation; it owns the repository relationship replacement and realtime event publication after authorization.",
	},
	"LoanService.ReturnForPrincipal": {
		"Return": "Return has no duplicate validation; it owns repository return sentinels and realtime event publication after authorization.",
	},
}

var principalMutatorPrefixes = []string{
	"Archive",
	"Create",
	"Delete",
	"Dismiss",
	"Generate",
	"Invite",
	"Mark",
	"Recommend",
	"Redeem",
	"Refresh",
	"Return",
	"Set",
	"Start",
	"Stop",
	"Update",
}

// TestPrincipalMutatorsDoNotRepeatPublicValidation keeps principal-aware write
// paths from validating and authorizing, then delegating to public methods that
// repeat the same validation or parent existence reads.
func TestPrincipalMutatorsDoNotRepeatPublicValidation(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(thisFile)

	fset := token.NewFileSet()
	var violations []string
	files := testutil.WalkGoSourceFiles(t, []string{dir}, testutil.WalkOptions{})
	for _, sourcePath := range files {
		file, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", sourcePath, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Recv == nil || len(fn.Recv.List) != 1 {
				continue
			}
			receiverName, receiverType, ok := serviceMethodReceiver(fn)
			if !ok {
				continue
			}
			key := receiverType + "." + fn.Name.Name
			if !isMutatingPrincipalMethod(fn.Name.Name) {
				continue
			}
			receiverNames := collectReceiverAliases(fn.Body, receiverName)
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				receiver, ok := receiverIdent(selector.X)
				if !ok {
					return true
				}
				if _, known := receiverNames[receiver.Name]; !known {
					return true
				}
				callee := selector.Sel.Name
				if !ast.IsExported(callee) || strings.HasSuffix(callee, "ForPrincipal") {
					return true
				}
				if allowed, ok := principalMutatorPublicDelegationAllowlist[key][callee]; ok && allowed != "" {
					return true
				}
				pos := fset.Position(selector.Pos())
				violations = append(violations, fmt.Sprintf(
					"%s:%d: %s delegates to public %s; use a private prevalidated helper, or add an allowlist rationale when the public method is the intended validation/event boundary",
					filepath.ToSlash(pos.Filename),
					pos.Line,
					key,
					callee,
				))
				return true
			})
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"principal mutator validation contract violations:\n%s\n\nFix: keep public methods as validation boundaries, and route already-authorized principal methods through private validated helpers.",
			strings.Join(violations, "\n"),
		)
	}
}

func isMutatingPrincipalMethod(name string) bool {
	if !strings.HasSuffix(name, "ForPrincipal") {
		return false
	}
	for _, prefix := range principalMutatorPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func collectReceiverAliases(body *ast.BlockStmt, receiverName string) map[string]struct{} {
	aliases := map[string]struct{}{receiverName: {}}
	changed := true
	for changed {
		changed = false
		ast.Inspect(body, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.AssignStmt:
				if len(n.Lhs) != len(n.Rhs) {
					return true
				}
				for i, lhs := range n.Lhs {
					addReceiverAlias(aliases, lhs, n.Rhs[i], &changed)
				}
			case *ast.ValueSpec:
				if len(n.Values) == 0 {
					return true
				}
				for i, name := range n.Names {
					if i >= len(n.Values) {
						break
					}
					addReceiverAlias(aliases, name, n.Values[i], &changed)
				}
			}
			return true
		})
	}
	return aliases
}

func addReceiverAlias(aliases map[string]struct{}, lhs ast.Expr, rhs ast.Expr, changed *bool) {
	lhsIdent, ok := lhs.(*ast.Ident)
	if !ok {
		return
	}
	rhsIdent, ok := receiverIdent(rhs)
	if !ok {
		return
	}
	if _, known := aliases[rhsIdent.Name]; !known {
		return
	}
	if _, alreadyKnown := aliases[lhsIdent.Name]; alreadyKnown {
		return
	}
	aliases[lhsIdent.Name] = struct{}{}
	*changed = true
}

func receiverIdent(expr ast.Expr) (*ast.Ident, bool) {
	for {
		switch e := expr.(type) {
		case *ast.Ident:
			return e, true
		case *ast.ParenExpr:
			expr = e.X
		default:
			return nil, false
		}
	}
}

func TestCollectReceiverAliasesIncludesValueSpecs(t *testing.T) {
	t.Parallel()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", `package services
type ExampleService struct{}
func (s *ExampleService) CreateForPrincipal() {
	var first = s
	var second *ExampleService = first
	third := second
	_ = third
}`, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	var target *ast.FuncDecl
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == "CreateForPrincipal" {
			target = fn
			break
		}
	}
	if target == nil {
		t.Fatal("fixture CreateForPrincipal method not found")
	}
	aliases := collectReceiverAliases(target.Body, "s")
	for _, want := range []string{"s", "first", "second", "third"} {
		if _, ok := aliases[want]; !ok {
			t.Fatalf("alias %q missing from %v", want, aliases)
		}
	}
}

func TestPrincipalMutatorClassificationIncludesEveryForPrincipalVerb(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(thisFile)
	fset := token.NewFileSet()
	files := testutil.WalkGoSourceFiles(t, []string{dir}, testutil.WalkOptions{})

	unknown := map[string]token.Position{}
	for _, sourcePath := range files {
		file, err := parser.ParseFile(fset, sourcePath, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", sourcePath, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !ast.IsExported(fn.Name.Name) || !strings.HasSuffix(fn.Name.Name, "ForPrincipal") {
				continue
			}
			verb := strings.TrimSuffix(fn.Name.Name, "ForPrincipal")
			for i, r := range verb {
				if i > 0 && r >= 'A' && r <= 'Z' {
					verb = verb[:i]
					break
				}
			}
			if hasPrincipalMutatorPrefix(fn.Name.Name) {
				continue
			}
			if containsLaterPrincipalMutatorVerb(strings.TrimSuffix(fn.Name.Name, "ForPrincipal")) {
				unknown[fn.Name.Name] = fset.Position(fn.Name.Pos())
				continue
			}
			switch verb {
			case "Count", "Export", "Get", "List", "Reading", "Require", "Search", "Stream", "Unread":
				continue
			default:
				unknown[fn.Name.Name] = fset.Position(fn.Name.Pos())
			}
		}
	}

	if len(unknown) > 0 {
		var violations []string
		for name, pos := range unknown {
			violations = append(violations, fmt.Sprintf(
				"%s:%d: classify %s as a read method or add its mutating verb to principalMutatorPrefixes",
				filepath.ToSlash(pos.Filename),
				pos.Line,
				name,
			))
		}
		sort.Strings(violations)
		t.Fatalf("unclassified ForPrincipal service methods:\n%s", strings.Join(violations, "\n"))
	}
}

func hasPrincipalMutatorPrefix(name string) bool {
	for _, prefix := range principalMutatorPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func containsLaterPrincipalMutatorVerb(name string) bool {
	tokens := camelCaseTokens(name)
	if len(tokens) < 2 {
		return false
	}
	for _, token := range tokens[1:] {
		for _, prefix := range principalMutatorPrefixes {
			if token == prefix {
				return true
			}
		}
	}
	return false
}

func camelCaseTokens(name string) []string {
	var tokens []string
	start := 0
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			tokens = append(tokens, name[start:i])
			start = i
		}
	}
	if name[start:] != "" {
		tokens = append(tokens, name[start:])
	}
	return tokens
}

func TestContainsLaterPrincipalMutatorVerb(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		want bool
	}{
		{name: "GetOrCreate", want: true},
		{name: "ListRecentRecommendations", want: false},
		{name: "GetPersonalRecommendation", want: false},
		{name: "ReadingStatusCounts", want: false},
		{name: "SearchAndDelete", want: true},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := containsLaterPrincipalMutatorVerb(tc.name); got != tc.want {
				t.Fatalf("containsLaterPrincipalMutatorVerb(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func serviceMethodReceiver(fn *ast.FuncDecl) (string, string, bool) {
	if fn.Recv == nil || len(fn.Recv.List) != 1 {
		return "", "", false
	}
	recv := fn.Recv.List[0]
	if len(recv.Names) != 1 {
		return "", "", false
	}
	serviceName := ""
	switch typ := recv.Type.(type) {
	case *ast.StarExpr:
		if ident, ok := typ.X.(*ast.Ident); ok {
			serviceName = ident.Name
		}
	case *ast.Ident:
		serviceName = typ.Name
	}
	if !strings.HasSuffix(serviceName, "Service") {
		return "", "", false
	}
	return recv.Names[0].Name, serviceName, true
}

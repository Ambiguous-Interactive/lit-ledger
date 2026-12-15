package supervisor_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestSupervisorRPCContract is the forever-enforcement layer for the
// supervisor RPC surface. Per the security design (plan / Phase 4):
//
//   - The Request struct in internal/supervisor/proto/proto.go MUST have
//     EXACTLY the two fields {Action, DepID}. Adding a field widens the
//     attack surface by introducing additional caller-controlled bytes.
//   - AllActions MUST enumerate every Action constant declared in the
//     proto package — drift between the constants and the allowlist is a
//     classic "added a verb, forgot to enforce it" footgun.
//   - The handler in server.go MUST dispatch only the four canonical
//     Actions; an unhandled fifth would silently fall through and surface
//     as a runtime "method not allowed" rather than a contract violation.
//
// The test is AST-based per rule #17 (no lexical brace scanning) and uses
// testutil.WalkGoSourceFiles per rule #23 (canonical skip list). Pattern
// follows internal/settings/registry_contract_test.go.
//
// To intentionally widen the surface, append the new field name to
// approvedExtraRequestFields below WITH a rationale comment, AND update
// CHANGELOG.md, AND add a security-review checklist sign-off.
func TestSupervisorRPCContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	protoDir := filepath.Join(repoRoot, "internal", "supervisor", "proto")
	serverFile := filepath.Join(repoRoot, "internal", "supervisor", "server.go")

	files := testutil.WalkGoSourceFiles(t, []string{protoDir}, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatalf("no Go files found under %q", protoDir)
	}

	t.Run("Request struct has only approved fields", func(t *testing.T) {
		fields := requestStructFields(t, files)
		if len(fields) == 0 {
			t.Fatal("Request struct not found in proto package")
		}

		// The two canonical fields, period.
		canonical := map[string]struct{}{
			"Action": {},
			"DepID":  {},
		}

		// approvedExtraRequestFields is the explicit, audited extension
		// allowlist. Empty by default. Adding a field here is the gate
		// that requires CHANGELOG + security review per the skill.
		approvedExtraRequestFields := map[string]string{
			// "FieldName": "rationale: why this widening was approved",
		}

		var violations []string
		for _, name := range fields {
			if _, ok := canonical[name]; ok {
				continue
			}
			if _, ok := approvedExtraRequestFields[name]; ok {
				continue
			}
			violations = append(violations,
				"Request field "+strconv.Quote(name)+" is not in the canonical {Action, DepID} set. "+
					"Adding a field to proto.Request widens the supervisor RPC surface. "+
					"Required steps before merging: (1) update CHANGELOG; (2) extend allowlist "+
					"in this contract test with a rationale; (3) security review.",
			)
		}
		if len(violations) > 0 {
			t.Fatalf("supervisor Request widened:\n  - %s", strings.Join(violations, "\n  - "))
		}

		// Symmetrically: every canonical field MUST still be present.
		present := make(map[string]struct{}, len(fields))
		for _, name := range fields {
			present[name] = struct{}{}
		}
		for name := range canonical {
			if _, ok := present[name]; !ok {
				t.Errorf("Request is missing canonical field %q", name)
			}
		}
	})

	t.Run("AllActions matches Action constant block", func(t *testing.T) {
		actionConsts, allActionsLiterals := parseActionConstants(t, files)

		sort.Strings(actionConsts)
		sort.Strings(allActionsLiterals)

		if !equalStringSlices(actionConsts, allActionsLiterals) {
			t.Fatalf("AllActions and Action consts disagree:\n  consts:    %v\n  AllActions: %v\n"+
				"Adding an Action requires appending the constant AND extending AllActions.",
				actionConsts, allActionsLiterals)
		}
	})

	t.Run("server.go dispatches only canonical Actions", func(t *testing.T) {
		fset := token.NewFileSet()
		serverAST, err := parser.ParseFile(fset, serverFile, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", serverFile, err)
		}

		protoNames, _, imported := testutil.ImportLocalNames(serverAST, "github.com/Ambiguous-Interactive/lit-ledger/internal/supervisor/proto")
		if !imported {
			t.Fatalf("server.go does not import the proto package; cannot validate dispatch")
		}

		dispatched := dispatchedActions(serverAST, protoNames)
		expected := []string{
			"ActionEnsure",
			"ActionRestart",
			"ActionStatus",
			"ActionStop",
		}
		sort.Strings(dispatched)
		if !equalStringSlices(dispatched, expected) {
			t.Fatalf("server.go switch does not match canonical Actions:\n  dispatched: %v\n  expected:   %v\n"+
				"The supervisor handler must cover exactly the four Actions.",
				dispatched, expected)
		}
	})

	// B3: DisallowUnknownFields is the JSON-decoder layer of the supervisor
	// security boundary; deleting it would let an attacker smuggle extra
	// fields (e.g. "imagePath": "/etc/shadow") past the static contract
	// checks. The Decode call lives inside handleRPC; we walk that
	// function's body for a *.DisallowUnknownFields() call.
	t.Run("handleRPC enforces DisallowUnknownFields", func(t *testing.T) {
		fset := token.NewFileSet()
		serverAST, err := parser.ParseFile(fset, serverFile, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", serverFile, err)
		}

		var found bool
		ast.Inspect(serverAST, func(n ast.Node) bool {
			fn, ok := n.(*ast.FuncDecl)
			if !ok || fn.Name == nil || fn.Name.Name != "handleRPC" || fn.Body == nil {
				return true
			}
			ast.Inspect(fn.Body, func(inner ast.Node) bool {
				call, ok := inner.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if sel.Sel != nil && sel.Sel.Name == "DisallowUnknownFields" {
					found = true
					return false
				}
				return true
			})
			return false
		})
		if !found {
			t.Fatal("handleRPC must invoke dec.DisallowUnknownFields(); without it, smuggled JSON fields are silently accepted, breaking the supervisor security boundary")
		}
	})
}

// requestStructFields walks the proto package looking for `type Request
// struct { ... }` and returns its field names in declaration order.
//
// Embedded fields (where the AST Field has zero Names — Go's syntax for
// `type Request struct { SomeOtherStruct }`) are reported with a synthetic
// "embedded:<typename>" prefix so the contract check treats them as
// violations. Embedding widens the struct's wire shape with whatever
// JSON-tagged fields the embedded type carries — exactly the kind of
// silent surface widening the contract test exists to catch.
func requestStructFields(t *testing.T, files []string) []string {
	t.Helper()

	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		var fields []string
		ast.Inspect(fileAST, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok || ts.Name == nil || ts.Name.Name != "Request" {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok || st.Fields == nil {
				return false
			}
			for _, f := range st.Fields.List {
				if len(f.Names) == 0 {
					// Embedded field. Capture the type expression as a
					// synthetic "embedded:<type>" name so callers can
					// detect and reject it. Pointer-embedded types
					// (`*Foo`) and selector-embedded types (`pkg.Foo`)
					// are both handled best-effort.
					fields = append(fields, "embedded:"+exprName(f.Type))
					continue
				}
				for _, name := range f.Names {
					fields = append(fields, name.Name)
				}
			}
			return false
		})
		if len(fields) > 0 {
			return fields
		}
	}
	return nil
}

// exprName best-effort renders an embedded-field type expression as a
// string. Anonymous-struct embedding doesn't compile in Go, so we only
// need to handle Ident, *Ident, SelectorExpr, *SelectorExpr.
func exprName(expr ast.Expr) string {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.StarExpr:
		return "*" + exprName(v.X)
	case *ast.SelectorExpr:
		return exprName(v.X) + "." + v.Sel.Name
	default:
		return "<unknown>"
	}
}

// parseActionConstants returns:
//
//   - actionConsts: the names of every `const Foo Action = "..."` (including
//     within `const ( ... )` blocks) declared in the proto package.
//   - allActionsLiterals: the names referenced inside the AllActions slice
//     literal — any constant ident enumerated there.
//
// The contract is that these two slices are equal as sets.
func parseActionConstants(t *testing.T, files []string) (actionConsts, allActionsLiterals []string) {
	t.Helper()

	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}

		for _, decl := range fileAST.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			if gen.Tok == token.CONST {
				for _, spec := range gen.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					if !isActionType(vs.Type) {
						continue
					}
					for _, ident := range vs.Names {
						actionConsts = append(actionConsts, ident.Name)
					}
				}
			}
			if gen.Tok == token.VAR {
				for _, spec := range gen.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, ident := range vs.Names {
						if ident.Name != "AllActions" {
							continue
						}
						if i >= len(vs.Values) {
							continue
						}
						composite, ok := vs.Values[i].(*ast.CompositeLit)
						if !ok {
							continue
						}
						for _, elt := range composite.Elts {
							if id, ok := elt.(*ast.Ident); ok {
								allActionsLiterals = append(allActionsLiterals, id.Name)
							}
						}
					}
				}
			}
		}
	}
	return actionConsts, allActionsLiterals
}

// isActionType reports whether expr is a bare `Action` ident (the proto
// package's typed Action). The const block is allowed to elide repeated
// types via iota-style implicit propagation, so this is best-effort and
// only counts decls where the type is explicitly written. The proto file
// is hand-authored to always specify it.
func isActionType(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	id, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	return id.Name == "Action"
}

// dispatchedActions walks server.go's AST for `case proto.ActionFoo:` arms
// (or arms for any local alias of the proto package) and returns the
// canonical constant names found.
func dispatchedActions(file *ast.File, protoNames map[string]struct{}) []string {
	seen := map[string]struct{}{}
	ast.Inspect(file, func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok || sw.Body == nil {
			return true
		}
		for _, stmt := range sw.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			for _, expr := range cc.List {
				sel, ok := expr.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				baseIdent, ok := sel.X.(*ast.Ident)
				if !ok {
					continue
				}
				if _, isProto := protoNames[baseIdent.Name]; !isProto {
					continue
				}
				if !strings.HasPrefix(sel.Sel.Name, "Action") {
					continue
				}
				seen[sel.Sel.Name] = struct{}{}
			}
		}
		return true
	})
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	return out
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

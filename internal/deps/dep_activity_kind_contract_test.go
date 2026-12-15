// Package deps dep_activity_kind_contract_test.go pins the
// cross-package "dep" literal that names the dep activity sub-resource.
//
// Three production sites must agree on the literal "dep":
//
//   - internal/services/activity_service.go declares
//     `depActivitySubResource = "dep"` (unexported); the [eventbus.Resource.Type]
//     value the activity feed projects for in-flight deps.
//   - internal/deps/reconciler.go declares `activityKind = "dep"`
//     (unexported); the value the per-dep ctx wrap stamps via
//     [observability.WithActivity], which is what the OTel ring buffer
//     records carry on every reconciler-emitted log/span.
//   - internal/api/otel.go has a `case "enrichment_job", "calibre_sync",
//     "mega_backup", "dep", "schedule":` in `eventActivityAttributes`
//     that allowlists the activity-shaped resource types whose
//     (ResourceType, ResourceID) tuple is surfaced as
//     `lit_ledger.activity.{kind,id}` Attributes on the wire so the
//     drill-down filter can join.
//
// If any of the three diverge — e.g. someone renames the constant to
// "dependency" but only updates one site — the dep drill-down breaks
// silently: events would be filed under one kind and the filter would
// look for another. This contract test reads each constant / case
// literal from source via AST and asserts they all equal "dep".
//
// Per `.llm/context.md` rule 23 the file walk uses
// [testutil.WalkGoSourceFiles] (canonical skip list); the AST extraction
// runs against the discovered files instead of arbitrary `os.ReadFile`.
package deps

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// expectedDepLiteral is the source-of-truth value pinned by every
// production site listed in the package doc above. If you intentionally
// rename the dep activity sub-resource, change this constant AND update
// all three production sites in the same commit.
const expectedDepLiteral = "dep"

// constLiteralLocation describes one site we expect to find the literal
// value at. matchKind chooses the AST extraction strategy.
type constLiteralLocation struct {
	// relPath is the file's path relative to the repo root, used for
	// failure messages.
	relPath string
	// matchKind selects the extraction:
	//   "const" — find a top-level `const <name> = "..."` declaration
	//             whose Name matches identName, return the literal.
	//   "switch-case" — find a switch case statement inside funcName
	//                   that contains a string literal == expected.
	matchKind string
	// identName is the const declaration name (matchKind="const") or the
	// function name (matchKind="switch-case") to look inside.
	identName string
	// funcName is only used for matchKind="switch-case".
	funcName string
}

// TestDepActivityKindLiteralIsConsistentAcrossPackages walks the three
// production files that hardcode "dep" and asserts they all use the
// same literal. Failure mode (any divergence) is what the test guards:
// rename one but not another and the dep drill-down silently de-syncs.
func TestDepActivityKindLiteralIsConsistentAcrossPackages(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	// Walk the three packages of interest using the canonical skip list.
	// We don't actually need the WALK to find these specific three files
	// (we know their paths), but routing through WalkGoSourceFiles
	// satisfies rule 23 by having the discovery be uniform: any file
	// inside vendor/, web/, etc. that someone added a "dep" constant to
	// would be excluded from the contract scope, which is correct.
	roots := []string{
		filepath.Join(repoRoot, "internal", "services"),
		filepath.Join(repoRoot, "internal", "deps"),
		filepath.Join(repoRoot, "internal", "api"),
	}
	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatal("WalkGoSourceFiles returned no files; production source missing?")
	}
	indexed := make(map[string]string, len(files))
	for _, abs := range files {
		rel, err := filepath.Rel(repoRoot, abs)
		if err != nil {
			t.Fatalf("filepath.Rel(%q): %v", abs, err)
		}
		indexed[filepath.ToSlash(rel)] = abs
	}

	locations := []constLiteralLocation{
		{
			relPath:   "internal/services/activity_service.go",
			matchKind: "const",
			identName: "depActivitySubResource",
		},
		{
			relPath:   "internal/deps/reconciler.go",
			matchKind: "const",
			identName: "activityKind",
		},
		{
			relPath:   "internal/api/otel.go",
			matchKind: "switch-case",
			funcName:  "eventActivityAttributes",
		},
	}

	for _, loc := range locations {
		abs, ok := indexed[loc.relPath]
		if !ok {
			t.Errorf("expected file %q not discovered by WalkGoSourceFiles", loc.relPath)
			continue
		}

		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, abs, nil, parser.ParseComments)
		if err != nil {
			t.Errorf("ParseFile(%q): %v", loc.relPath, err)
			continue
		}

		switch loc.matchKind {
		case "const":
			got, found := extractConstStringValue(parsed, loc.identName)
			if !found {
				t.Errorf("%s: const %q not found", loc.relPath, loc.identName)
				continue
			}
			if got != expectedDepLiteral {
				t.Errorf("%s: const %s = %q, want %q (cross-package dep activity kind drift; update all sites in lockstep)",
					loc.relPath, loc.identName, got, expectedDepLiteral)
			}

		case "switch-case":
			cases, found := extractSwitchCaseStringLiterals(parsed, loc.funcName)
			if !found {
				t.Errorf("%s: function %q not found", loc.relPath, loc.funcName)
				continue
			}
			if !containsString(cases, expectedDepLiteral) {
				t.Errorf("%s: switch in %s does not list %q as a case (got %v); the dep activity kind allowlist must include %q to surface activity Attributes on the wire",
					loc.relPath, loc.funcName, expectedDepLiteral, cases, expectedDepLiteral)
			}

		default:
			t.Fatalf("unknown matchKind %q for %s", loc.matchKind, loc.relPath)
		}
	}
}

// extractConstStringValue scans top-level const declarations in file
// and returns the string-literal value for the constant named ident.
// Returns ("", false) when no matching const is found, when the
// declaration is not a string literal, or when the literal is malformed.
func extractConstStringValue(file *ast.File, ident string) (string, bool) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if name.Name != ident {
					continue
				}
				if i >= len(vs.Values) {
					return "", false
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return "", false
				}
				unq, err := strconv.Unquote(lit.Value)
				if err != nil {
					return "", false
				}
				return unq, true
			}
		}
	}
	return "", false
}

// extractSwitchCaseStringLiterals walks the body of the named function
// looking for switch statements and returns the (deduplicated) set of
// string literal case values seen across them. Returns (nil, false)
// when the function is not found in file.
func extractSwitchCaseStringLiterals(file *ast.File, funcName string) ([]string, bool) {
	var fn *ast.FuncDecl
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if f.Name != nil && f.Name.Name == funcName {
			fn = f
			break
		}
	}
	if fn == nil || fn.Body == nil {
		return nil, false
	}
	seen := make(map[string]struct{})
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		sw, ok := n.(*ast.SwitchStmt)
		if !ok {
			return true
		}
		for _, stmt := range sw.Body.List {
			cc, ok := stmt.(*ast.CaseClause)
			if !ok {
				continue
			}
			for _, expr := range cc.List {
				lit, ok := expr.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				unq, err := strconv.Unquote(lit.Value)
				if err != nil {
					continue
				}
				seen[unq] = struct{}{}
			}
		}
		return true
	})
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	// Stable order for failure diff readability.
	out = sortedStrings(out)
	return out, true
}

// containsString returns true if needle is in haystack.
func containsString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}

// sortedStrings returns in sorted in lexical order. Helper kept local
// to this file so we don't drag in sort.Strings for one call site.
func sortedStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && strings.Compare(out[j-1], out[j]) > 0; j-- {
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

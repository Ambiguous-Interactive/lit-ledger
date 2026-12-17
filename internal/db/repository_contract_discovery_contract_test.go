package db

import (
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// repositoryContractHelperName is the package-local helper whose callers
// define the canonical "Postgres repository contract" test set that
// cmd/generate-postgres-contract-step discovers and splices into the
// ci.yml run-block regex. Keep it in sync with that generator's
// repositoryContractHelper constant.
const repositoryContractHelperName = "runRepositoryContract"

// TestRepositoryContractHelperHasNoIndirection makes helper-indirection a
// TEST FAILURE rather than silent CI-coverage loss.
//
// cmd/generate-postgres-contract-step discovers the canonical Postgres
// contract set by finding top-level `func TestXxx(t *testing.T)` functions
// in package db whose body directly calls runRepositoryContract. If a
// non-Test wrapper (a helper that itself runs the contract, called by a
// Test) called runRepositoryContract, the generator would miss the real
// Test name and that test would get ZERO Postgres coverage in CI without
// any visible error — exactly the drift class this whole effort kills.
//
// This contract asserts that EVERY call to the bare-identifier
// runRepositoryContract in internal/db/*_test.go sits directly inside a
// top-level, non-generic `func Test...(t *testing.T)` in package db (no
// wrapper/helper indirection, no db_test black-box usage). It uses
// go/parser AST and token positions (repo Rules 17/23), never a lexical
// scan. The single exception is the helper's own definition.
//
// Scope: top-level internal/db only (non-recursive), matching the
// generator's os.ReadDir-based discovery — contract tests must live
// directly in internal/db, not a subpackage.
func TestRepositoryContractHelperHasNoIndirection(t *testing.T) {
	t.Parallel()

	dbDir := filepath.Join(dbRepositoryRoot(t), "internal", "db")
	entries, err := os.ReadDir(dbDir)
	if err != nil {
		t.Fatalf("reading internal/db: %v", err)
	}

	testFiles := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		testFiles = append(testFiles, filepath.Join(dbDir, entry.Name()))
	}
	sort.Strings(testFiles)

	fset := token.NewFileSet()
	var violations []string
	sawHelperCall := false

	for _, path := range testFiles {
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}

		// Reject any runRepositoryContract reference from a db_test
		// black-box file: such a file cannot legitimately call the
		// unexported helper, and if it somehow did the generator (which
		// only parses package db) would never see it.
		if file.Name != nil && file.Name.Name != "db" {
			if fileReferencesIdent(file, repositoryContractHelperName) {
				pos := fset.Position(file.Pos())
				violations = append(violations, pos.String()+": package "+file.Name.Name+" must not reference "+repositoryContractHelperName+" (only package db is discovered by the generator)")
			}
			continue
		}

		// Index the top-level Test functions so each helper call can be
		// attributed to its enclosing top-level declaration.
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			isTopLevelTest := isDiscoverableContractTestFunc(fn)
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				ident, ok := call.Fun.(*ast.Ident)
				if !ok || ident.Name != repositoryContractHelperName {
					return true
				}
				sawHelperCall = true
				if !isTopLevelTest {
					pos := fset.Position(call.Pos())
					violations = append(violations, pos.String()+": "+repositoryContractHelperName+" is called from "+describeEnclosingFunc(fn)+", but the generator only discovers callers that are top-level `func Test...(t *testing.T)` in package db — inline this into a Test or it will get ZERO Postgres CI coverage")
				}
				return true
			})
		}
	}

	if !sawHelperCall {
		t.Fatalf("expected at least one %s call in internal/db/*_test.go; the discovery contract is no longer protecting anything (was the helper renamed?)", repositoryContractHelperName)
	}
	if len(violations) > 0 {
		t.Fatalf("%s must only be called from discoverable top-level contract tests:\n%s", repositoryContractHelperName, strings.Join(violations, "\n"))
	}
}

// ciWorkflowRelPath is the workflow file (relative to the repo root) whose
// repository_contracts regex must name every discoverable contract test.
const ciWorkflowRelPath = ".github/workflows/ci.yml"

// repositoryContractsRegexLine matches the generator-owned shell assignment
// `repository_contracts='^(Name1|Name2|...)$'` inside ci.yml's protected
// step. The capture group is the `|`-joined alternation body. This reads
// ci.yml as the independent source of truth (it is NOT Go source, so a
// targeted line match — not go/parser — is the correct tool here), exactly
// as a reviewer would, to cross-check the live db test set against what CI
// actually runs.
var repositoryContractsRegexLine = regexp.MustCompile(`(?m)^\s*repository_contracts='\^\((.+)\)\$'\s*$`)

// TestEveryDiscoverableContractTestIsInCIRegex is the LOUD guard against
// silent CI-coverage loss: it FAILS if any top-level
// `func Test...(t *testing.T)` in package db that calls runRepositoryContract
// — and is NOT excluded by a build constraint under the fixed CI build
// context — is missing from ci.yml's repository_contracts regex.
//
// Why this exists: cmd/generate-postgres-contract-step's ciBuildTagSatisfied
// fail-safes toward EXCLUSION for any build tag it does not model, so a
// future contract test gated on an unmodeled tag could be silently dropped
// from the regex with nothing catching it. This test makes any such drop a
// TEST FAILURE rather than invisible coverage loss. It reads ci.yml
// independently (the file is the artifact under audit, not the test's own
// source of truth) and discovers callers via go/parser AST + token positions
// (repo Rules 17/23), never a lexical scan.
//
// Build-constraint handling: a discoverable caller in a file whose
// //go:build (or legacy // +build) constraint is NOT satisfied by the fixed
// CI build context (GOOS=linux, GOARCH=amd64, tags fts5+cgo) is itself
// excluded from the required set — it would not compile/run in the
// postgres-migrations job, so the generator correctly omits it and so must
// this guard. This mirrors the generator's context exactly; the duplication
// is deliberate (the test cannot import the cmd's internals) and is the
// point: it is an INDEPENDENT cross-check, not a call into the generator.
// No internal/db file carries a build constraint today, so the live tree
// exercises the unconstrained path; the constraint logic guards the future.
func TestEveryDiscoverableContractTestIsInCIRegex(t *testing.T) {
	t.Parallel()

	root := dbRepositoryRoot(t)
	dbDir := filepath.Join(root, "internal", "db")

	inRegex := loadCIRepositoryContractsNames(t, filepath.Join(root, ciWorkflowRelPath))

	entries, err := os.ReadDir(dbDir)
	if err != nil {
		t.Fatalf("reading internal/db: %v", err)
	}
	testFiles := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		testFiles = append(testFiles, filepath.Join(dbDir, entry.Name()))
	}
	sort.Strings(testFiles)

	fset := token.NewFileSet()
	var discovered []string
	for _, path := range testFiles {
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		if file.Name == nil || file.Name.Name != "db" {
			continue
		}
		// A file CI would not compile contributes no required names: a caller
		// behind an unsatisfied constraint is correctly absent from the regex.
		if !fileSatisfiesFixedCIContext(file) {
			continue
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if !isDiscoverableContractTestFunc(fn) {
				continue
			}
			if funcBodyCallsBareIdent(fn, repositoryContractHelperName) {
				discovered = append(discovered, fn.Name.Name)
			}
		}
	}

	if len(discovered) == 0 {
		t.Fatalf("found no discoverable %s callers in internal/db; the regex guard is protecting nothing (was the helper renamed?)", repositoryContractHelperName)
	}

	var missing []string
	for _, name := range discovered {
		if _, ok := inRegex[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("%d discoverable contract test(s) are MISSING from %s's repository_contracts regex and would get ZERO Postgres CI coverage:\n  %s\nrun `make generate-postgres-contract-step` to heal ci.yml",
			len(missing), ciWorkflowRelPath, strings.Join(missing, "\n  "))
	}
}

// loadCIRepositoryContractsNames reads the workflow file and returns the set
// of test names listed in the repository_contracts regex alternation. It
// fails the test (rather than returning empty) if the line is missing or
// malformed, so a generator change that broke the regex shape is caught here
// too.
func loadCIRepositoryContractsNames(t *testing.T, workflowPath string) map[string]struct{} {
	t.Helper()

	raw, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("reading %q: %v", workflowPath, err)
	}
	m := repositoryContractsRegexLine.FindSubmatch(raw)
	if m == nil {
		t.Fatalf("could not find the repository_contracts='^(...)$' assignment in %q; the generator's run-block shape changed", workflowPath)
	}
	names := map[string]struct{}{}
	for _, name := range strings.Split(string(m[1]), "|") {
		name = strings.TrimSpace(name)
		if name == "" {
			t.Fatalf("repository_contracts regex in %q contains an empty alternation entry", workflowPath)
		}
		names[name] = struct{}{}
	}
	return names
}

// fileSatisfiesFixedCIContext reports whether file would be compiled by the
// fixed CI build context the postgres-migrations job runs: GOOS=linux,
// GOARCH=amd64, with build tags fts5 and cgo (cgo because that job does not
// pin CGO_ENABLED and inherits the ubuntu-latest default of 1). A file with
// no build constraint is always included. This intentionally mirrors
// cmd/generate-postgres-contract-step's satisfiesCIBuildConstraints; keep
// the two in sync — a tag modeled there but not here (or vice versa) would
// let this guard and the generator disagree.
func fileSatisfiesFixedCIContext(file *ast.File) bool {
	expr, ok := fixedCIBuildConstraint(file)
	if !ok {
		return true
	}
	return expr.Eval(fixedCITagSatisfied)
}

// fixedCIBuildConstraint returns the effective build constraint for file,
// honoring Go's precedence: a //go:build line (if present) is authoritative
// and unique; otherwise all legacy // +build lines are AND-ed together.
// Mirrors the generator's buildConstraint.
func fixedCIBuildConstraint(file *ast.File) (constraint.Expr, bool) {
	var plusBuild []constraint.Expr
	for _, group := range file.Comments {
		if group.Pos() >= file.Package {
			break
		}
		for _, comment := range group.List {
			expr, err := constraint.Parse(comment.Text)
			if err != nil {
				continue
			}
			if constraint.IsGoBuild(comment.Text) {
				return expr, true
			}
			plusBuild = append(plusBuild, expr)
		}
	}
	switch len(plusBuild) {
	case 0:
		return nil, false
	case 1:
		return plusBuild[0], true
	default:
		combined := plusBuild[0]
		for _, expr := range plusBuild[1:] {
			combined = &constraint.AndExpr{X: combined, Y: expr}
		}
		return combined, true
	}
}

// fixedCITagSatisfied resolves a single build tag against the fixed CI
// context (linux, amd64, fts5, cgo, and the unix meta-tag). Every other tag
// is unsatisfied. Mirrors the generator's ciBuildTagSatisfied.
func fixedCITagSatisfied(tag string) bool {
	switch tag {
	case "linux", "amd64", "unix", "fts5", "cgo":
		return true
	default:
		return false
	}
}

// funcBodyCallsBareIdent reports whether fn's body contains a CallExpr whose
// Fun is a bare *ast.Ident with the given name (a package-local call), never
// a SelectorExpr. Matches the generator's funcCallsHelper shape so this guard
// and the generator agree on what "calls the helper" means.
func funcBodyCallsBareIdent(fn *ast.FuncDecl, name string) bool {
	found := false
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if found {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == name {
			found = true
			return false
		}
		return true
	})
	return found
}

// isDiscoverableContractTestFunc mirrors the generator's
// isTopLevelTestFunc: a package-level, non-method, non-generic function
// named Test... whose single parameter is *testing.T. The generator's
// regex names exactly these, so any helper call outside one is invisible
// to discovery.
func isDiscoverableContractTestFunc(fn *ast.FuncDecl) bool {
	if fn.Recv != nil {
		return false
	}
	if fn.Name == nil || !strings.HasPrefix(fn.Name.Name, "Test") {
		return false
	}
	if fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return false
	}
	if fn.Type.TypeParams != nil && len(fn.Type.TypeParams.List) > 0 {
		return false
	}
	star, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return pkg.Name == "testing" && sel.Sel != nil && sel.Sel.Name == "T"
}

// describeEnclosingFunc renders the offending function for a violation
// message. A discoverable contract test is always a top-level function, so
// any caller this reaches is a non-Test wrapper, a method, or a
// wrong-signature function.
func describeEnclosingFunc(fn *ast.FuncDecl) string {
	if fn.Name == nil {
		return "an anonymous function"
	}
	if fn.Recv != nil {
		return "method " + fn.Name.Name
	}
	return "function " + fn.Name.Name
}

// fileReferencesIdent reports whether file contains any *ast.Ident with
// the given name (used to flag a forbidden reference from a non-db
// package). It is a presence check, not a call-shape check, because a
// black-box file should not mention the unexported helper at all.
func fileReferencesIdent(file *ast.File, name string) bool {
	found := false
	ast.Inspect(file, func(node ast.Node) bool {
		if found {
			return false
		}
		if ident, ok := node.(*ast.Ident); ok && ident.Name == name {
			found = true
			return false
		}
		return true
	})
	return found
}

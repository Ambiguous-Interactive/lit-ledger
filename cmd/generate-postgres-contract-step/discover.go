package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// repositoryContractHelper is the package-local function whose callers
// define the canonical "Postgres repository contract" test set (Set A).
// A top-level Test function in package db whose body calls this helper
// runs an sqlite subtest unconditionally and a postgres subtest gated on
// LIT_LEDGER_TEST_POSTGRES_DSN, so it must be included in the CI
// allowlist to get any Postgres coverage at all.
const repositoryContractHelper = "runRepositoryContract"

// postgresContractMarker is the opt-in doc-comment marker (Set B) for a
// Postgres-requiring contract test that does NOT route through
// runRepositoryContract — currently only TestPostgresMigrationUpWithDSN,
// which talks to Postgres directly. The marker must sit on its own line
// in the function's immediately-preceding comment group.
const postgresContractMarker = "//ci:postgres-contract"

// dbTestPackageName is the Go package the discovery walk requires. The
// canonical set is defined relative to the helper and marker as they
// appear in package db; parsing a file in a different package (or a
// non-test file) would silently broaden the set.
const dbTestPackageName = "db"

// setBOrder is the deterministic, documented emission order for Set B
// (the marker/special tests). Set B is emitted FIRST, in this order, so
// the always-present TestPostgresMigrationUpWithDSN stays the regex
// anchor (it is also the migration-up coverage). New marker tests are
// appended here, never inserted, to keep the generated diff predictable.
// A marker test not listed here is rejected by discoverContractTests so
// the order stays explicit rather than implicit.
var setBOrder = []string{
	"TestPostgresMigrationUpWithDSN",
	"TestPostgresMigrationsWaitForTheMigrationAdvisoryLock",
	"TestPostgresMigrationsRunOnASingleConnectionWriterPool",
}

// discoverContractTests parses every `*_test.go` file in dir (package
// db) and returns the canonical ordered list of Postgres repository
// contract test names.
//
// Ordering rule (documented and deterministic):
//   - Set B (functions carrying the //ci:postgres-contract marker) is
//     emitted FIRST, in the fixed setBOrder. Every discovered marker
//     test must appear in setBOrder, else this is an error (so a new
//     marker test forces an explicit ordering decision).
//   - Set A (callers of runRepositoryContract) follows, sorted
//     lexicographically via sort.Strings.
//   - A test in both sets is emitted once, in its Set B position.
//
// Discovery uses go/parser AST exclusively (repo Rule 17): it matches a
// CallExpr whose Fun is an *ast.Ident named runRepositoryContract, never
// a lexical/grep scan, and resolves the marker from token-positioned
// comment groups.
func discoverContractTests(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading test dir %q: %w", dir, err)
	}

	setA := map[string]struct{}{}
	setB := map[string]struct{}{}

	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, "_test.go") {
			continue
		}
		files = append(files, filepath.Join(dir, name))
	}
	// Sort the file list so parse errors (and any future order-sensitive
	// logic) are deterministic regardless of the OS readdir order.
	sort.Strings(files)

	fset := token.NewFileSet()
	parsedDBFiles := 0
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("parsing %q: %w", path, err)
		}
		// Skip any file CI would NOT compile. The canonical regex must name
		// only tests that actually run under `go test -tags fts5
		// ./internal/db` on the ubuntu-latest runner; a file behind an
		// unsatisfied //go:build constraint is never compiled there, so
		// naming it would silently diverge coverage from the regex — the
		// exact drift class this generator kills. Crucially this is
		// evaluated against a FIXED CI build context (GOOS=linux,
		// GOARCH=amd64, tags fts5+cgo — the postgres-migrations job does
		// not pin CGO_ENABLED, so it inherits the runner default of
		// CGO_ENABLED=1), NOT the host the generator runs on, so generation
		// is byte-identical across developer platforms.
		if !satisfiesCIBuildConstraints(file) {
			continue
		}
		// runRepositoryContract is unexported, so every Set A caller — and
		// the single Set B marker test — lives in package db. External
		// `db_test` files (black-box tests in the same directory) cannot
		// reference the helper and are skipped, not an error: failing on
		// them would couple this generator to the directory's package mix.
		if fileName(file) != dbTestPackageName {
			continue
		}
		parsedDBFiles++

		cmap := ast.NewCommentMap(fset, file, file.Comments)
		collectContractTests(file, cmap, setA, setB)
	}

	if parsedDBFiles == 0 {
		return nil, fmt.Errorf("no package %q test files found under %q; cannot discover the canonical Postgres contract set", dbTestPackageName, dir)
	}

	return orderContractTests(setA, setB)
}

func fileName(file *ast.File) string {
	if file == nil || file.Name == nil {
		return ""
	}
	return file.Name.Name
}

// collectContractTests scans the top-level declarations of one parsed
// file, adding qualifying test function names to setA (helper callers)
// and setB (marker carriers).
func collectContractTests(file *ast.File, cmap ast.CommentMap, setA, setB map[string]struct{}) {
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			continue
		}
		if !isTopLevelTestFunc(fn) {
			continue
		}
		name := fn.Name.Name

		if funcHasMarker(fn, cmap) {
			setB[name] = struct{}{}
		}
		if funcCallsHelper(fn) {
			setA[name] = struct{}{}
		}
	}
}

// isTopLevelTestFunc reports whether fn is a `func TestXxx(t *testing.T)`
// — a package-level, non-method function whose name starts with "Test"
// and whose single parameter is `*testing.T`. This matches `go test`'s
// own discovery shape so the generated allowlist only ever names runnable
// top-level tests.
func isTopLevelTestFunc(fn *ast.FuncDecl) bool {
	if fn.Recv != nil {
		return false
	}
	if fn.Name == nil || !strings.HasPrefix(fn.Name.Name, "Test") {
		return false
	}
	if fn.Type == nil || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
		return false
	}
	// Reject generic test functions (`func TestX[T any](t *testing.T)`):
	// `go test` does not run a parameterized function as a test, so naming
	// one in the regex would never match a real CI test. fn.Type.TypeParams
	// is non-nil only for a generic declaration.
	if fn.Type.TypeParams != nil && len(fn.Type.TypeParams.List) > 0 {
		return false
	}
	param := fn.Type.Params.List[0]
	star, ok := param.Type.(*ast.StarExpr)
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

// funcCallsHelper reports whether fn's body contains a direct call to the
// package-local runRepositoryContract identifier. It matches a CallExpr
// whose Fun is an *ast.Ident named runRepositoryContract (Rule 19: the
// helper is package-local, not an imported selector, so no import-local
// resolution is needed — but we deliberately do NOT match a
// SelectorExpr, so `other.runRepositoryContract(...)` would not count).
func funcCallsHelper(fn *ast.FuncDecl) bool {
	if fn.Body == nil {
		return false
	}
	found := false
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		ident, ok := call.Fun.(*ast.Ident)
		if ok && ident.Name == repositoryContractHelper {
			found = true
			return false
		}
		return true
	})
	return found
}

// funcHasMarker reports whether the comment group immediately preceding
// fn carries the //ci:postgres-contract marker on its own line. The
// CommentMap (token-position aware) is the source of truth so the marker
// is matched structurally, not by lexical proximity. fn.Doc covers the
// gofmt-canonical doc-comment case; the CommentMap fallback also accepts
// a non-doc comment group attached to the decl.
func funcHasMarker(fn *ast.FuncDecl, cmap ast.CommentMap) bool {
	groups := []*ast.CommentGroup{}
	if fn.Doc != nil {
		groups = append(groups, fn.Doc)
	}
	groups = append(groups, cmap[fn]...)
	for _, group := range groups {
		if group == nil {
			continue
		}
		for _, comment := range group.List {
			if commentLineIsMarker(comment.Text) {
				return true
			}
		}
	}
	return false
}

// commentLineIsMarker reports whether a single comment's text is exactly
// the marker (ignoring surrounding whitespace). We require an exact
// line-comment match so a marker mentioned inside prose (e.g.
// "see //ci:postgres-contract") in a // comment does not opt a test in:
// each *ast.Comment is one physical comment, so trimming and comparing
// the whole token is precise.
func commentLineIsMarker(text string) bool {
	return strings.TrimSpace(text) == postgresContractMarker
}

// orderContractTests applies the documented ordering rule to the
// discovered sets and returns the final ordered, de-duplicated list.
func orderContractTests(setA, setB map[string]struct{}) ([]string, error) {
	// Every discovered marker test must be in the fixed setBOrder so the
	// emission order stays an explicit decision.
	allowed := map[string]struct{}{}
	for _, name := range setBOrder {
		allowed[name] = struct{}{}
	}
	for name := range setB {
		if _, ok := allowed[name]; !ok {
			return nil, fmt.Errorf("test %q carries the %s marker but is not listed in setBOrder; append it to setBOrder in cmd/generate-postgres-contract-step/discover.go to fix its deterministic position", name, postgresContractMarker)
		}
	}

	ordered := make([]string, 0, len(setA)+len(setB))
	emitted := map[string]struct{}{}
	for _, name := range setBOrder {
		if _, ok := setB[name]; !ok {
			continue
		}
		ordered = append(ordered, name)
		emitted[name] = struct{}{}
	}

	setASorted := make([]string, 0, len(setA))
	for name := range setA {
		if _, ok := emitted[name]; ok {
			continue
		}
		setASorted = append(setASorted, name)
	}
	sort.Strings(setASorted)
	ordered = append(ordered, setASorted...)

	if len(ordered) == 0 {
		return nil, fmt.Errorf("no Postgres repository contract tests discovered; expected at least the %s marker on TestPostgresMigrationUpWithDSN plus runRepositoryContract callers", postgresContractMarker)
	}
	return ordered, nil
}

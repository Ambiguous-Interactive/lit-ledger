package db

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

// TestStatLocalDBPathPrecedesSQLOpenWithBuildFileURI is a source-level
// contract: any function that builds a SQLite DSN via BuildFileURI and
// then hands it to sql.Open MUST first validate the input path via
// StatLocalDBPath (or the unexported statLocalDBPath within this package).
//
// Rationale: modernc.org/sqlite silently creates a 0-byte file even when
// opened with mode=ro. Calling sql.Open without an up-front stat masks
// missing-file bugs and leaves orphaned empty databases on disk. The
// ordering also means a caller that supplies a `file:` URI hits the
// resolveLocalDBPath branch and thus works end-to-end (os.Stat would
// fail on a raw URI).
//
// Scope: the scanner walks every non-vendor, non-generated Go file under
// the repo root via testutil.WalkGoSourceFiles so any new production
// package is automatically subject to the contract without an allowlist
// update. This turns the contract into a genuine repo-wide invariant —
// a new `internal/sources/foo/db.go` that pairs BuildFileURI with
// sql.Open without the stat guard is blocked at CI time.
//
// Exemptions (function-level, keyed on (relative-path, function-name)):
//   - internal/db/db.go :: NewDB — intentionally creates the database
//     file on first open. It is the DB bootstrap, not a read-only load,
//     and pairs sql.Open with os.MkdirAll on the parent directory rather
//     than os.Stat. NewDB is NOT a stat-before-open helper; every other
//     function in db.go (OpenReadOnly today, any future helper tomorrow)
//     is still subject to the rule.
//
// The exemption is function-level — not file-wide — so future helpers
// added next to NewDB do not silently inherit the carve-out. If a future
// function needs the exemption, it must be added here explicitly with
// justification.
//
// Enforced by rule #18 in .llm/context.md.
func TestStatLocalDBPathPrecedesSQLOpenWithBuildFileURI(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	// exemptedFuncs carries (relative-path, function-name) pairs that are
	// exempt from the stat-before-open rule. See the function doc for the
	// rationale attached to each entry. Paths are relative to repoRoot and
	// use forward slashes so the key matches on every OS.
	exemptedFuncs := map[string]map[string]bool{
		"internal/db/db.go": {
			"NewDB": true,
		},
	}

	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatal("no Go files found for stat-before-open contract scan")
	}

	violations := make([]string, 0)
	for _, path := range files {
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			t.Fatalf("filepath.Rel(%q, %q): %v", repoRoot, path, err)
		}
		relSlash := filepath.ToSlash(rel)
		fileExempts := exemptedFuncs[relSlash]
		violations = append(violations, statBeforeOpenViolations(t, path, relSlash, fileExempts)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"stat-before-open contract violations (rule #18):\n%s\n\nFix: call dbpkg.StatLocalDBPath(dbPath) (or statLocalDBPath within internal/db) before sql.Open when the DSN is built via dbpkg.BuildFileURI.",
			strings.Join(violations, "\n"),
		)
	}
}

// statBeforeOpenViolations parses path and reports functions that pair
// BuildFileURI + sql.Open without a preceding StatLocalDBPath /
// statLocalDBPath call. Call ordering is decided by AST token positions,
// per the repo-wide rule that source-level contract tests must use AST
// positions rather than lexical brace scanning.
//
// relPath is the forward-slash repo-relative path used for error output
// and exemption-map lookup. exempts is the set of function names in this
// file that are exempt (may be nil if no functions are exempt).
func statBeforeOpenViolations(t *testing.T, path, relPath string, exempts map[string]bool) []string {
	t.Helper()

	fset := token.NewFileSet()
	fileAST, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parser.ParseFile(%q): %v", path, err)
	}

	violations := make([]string, 0)

	for _, decl := range fileAST.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}

		if exempts[fn.Name.Name] {
			continue
		}

		var buildFileURIPos, sqlOpenPos, statPos token.Pos
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch {
			case isCallOf(call, "BuildFileURI", "dbpkg"),
				isCallOf(call, "BuildFileURI", ""),
				isCallOf(call, "buildFileURI", ""):
				if !buildFileURIPos.IsValid() {
					buildFileURIPos = call.Pos()
				}
			case isCallOf(call, "Open", "sql"):
				if !sqlOpenPos.IsValid() {
					sqlOpenPos = call.Pos()
				}
			case isCallOf(call, "StatLocalDBPath", "dbpkg"),
				isCallOf(call, "StatLocalDBPath", ""),
				isCallOf(call, "statLocalDBPath", ""):
				if !statPos.IsValid() {
					statPos = call.Pos()
				}
			}
			return true
		})

		if !buildFileURIPos.IsValid() || !sqlOpenPos.IsValid() {
			// Not a DSN-build-and-open function — informational helpers
			// that only compute a DSN string are out of scope.
			continue
		}
		if statPos.IsValid() && statPos < sqlOpenPos {
			continue
		}
		pos := fset.Position(fn.Pos())
		violations = append(
			violations,
			fmt.Sprintf("%s:%d: function %q calls BuildFileURI and sql.Open but does not call StatLocalDBPath / statLocalDBPath beforehand",
				relPath, pos.Line, fn.Name.Name),
		)
	}

	return violations
}

// isCallOf reports whether call targets a function named funcName. If
// receiver is non-empty, the call must be receiver.funcName; otherwise
// the call must be an unqualified funcName identifier OR any selector
// whose final selector matches. An empty funcName never matches.
func isCallOf(call *ast.CallExpr, funcName, receiver string) bool {
	if funcName == "" {
		return false
	}
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return receiver == "" && fn.Name == funcName
	case *ast.SelectorExpr:
		if fn.Sel == nil || fn.Sel.Name != funcName {
			return false
		}
		if receiver == "" {
			return true
		}
		recvIdent, ok := fn.X.(*ast.Ident)
		if !ok {
			return false
		}
		return recvIdent.Name == receiver
	}
	return false
}

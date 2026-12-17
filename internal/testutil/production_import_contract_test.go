package testutil_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestNoProductionImportsTestutil is a source-level contract: the
// internal/testutil package may only be imported from *_test.go files.
//
// Rationale: PathDoesNotExist deliberately conflates "missing file" with
// "syntactically invalid path" so tests asserting "no side-effect file
// at P" work uniformly across POSIX and Windows. In production this
// conflation is dangerous — a misconfigured DB path that names an
// invalid filename would be silently treated as "the file just isn't
// there" and the operator would see a benign-looking ENOENT message
// instead of the real "you handed me garbage" diagnostic.
//
// The package doc comment in pathexists.go states the ban; this
// contract test enforces it. Mirrors the AST-walk pattern used by
// internal/db/stat_before_open_contract_test.go (rule #17 — source-
// level contracts use go/parser, never lexical scans).
//
// Scope note: parser.ParseFile does NOT honor build constraints. The
// walker treats every `.go` file under the repo root that does not end
// in `_test.go` as production code, regardless of `//go:build` tags.
// In a repo that introduces build-tagged production-shaped files (e.g.
// `//go:build ignore`), the walker would still flag them — fine for
// this repo today (no such files exist) but worth knowing if one is
// added later.
func TestNoProductionImportsTestutil(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	const bannedImport = "github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"

	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{})

	var violations []string
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, parseErr)
		}
		for _, imp := range fileAST.Imports {
			// imp.Path.Value is the quoted import path (e.g. `"foo/bar"`).
			if strings.Trim(imp.Path.Value, `"`) == bannedImport {
				rel, _ := filepath.Rel(repoRoot, path)
				violations = append(violations,
					filepath.ToSlash(rel)+": imports "+bannedImport+" from production code")
			}
		}
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("internal/testutil must only be imported from *_test.go files:\n%s", strings.Join(violations, "\n"))
	}
}

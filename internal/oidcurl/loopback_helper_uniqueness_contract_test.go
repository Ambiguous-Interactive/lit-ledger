package oidcurl_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/pathutil"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestIsLoopbackOIDCHostHelperLivesOnlyInOIDCURLPackage walks every
// non-test Go file under internal/ and rejects any top-level function
// named `isLoopbackOIDCHost` that lives outside this package. The
// helper was duplicated in internal/config and internal/services
// before this refactor; deleting both copies in favor of
// oidcurl.IsLoopbackHost MUST stay deleted — a future reintroduction
// of the helper-by-name (e.g. via a paste-from-blame) would silently
// re-fork the loopback semantics.
//
// The walker uses go/parser (rule 17) and testutil.WalkGoSourceFiles
// (rule 23). Only top-level *ast.FuncDecls are inspected so a future
// addition of `isLoopbackOIDCHost` as a method (with a receiver) does
// not trip the contract.
func TestIsLoopbackOIDCHostHelperLivesOnlyInOIDCURLPackage(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	// internal/oidcurl/<this file>; ascend twice for internal/.
	internalDir := filepath.Dir(filepath.Dir(thisFile))
	oidcurlDir := filepath.Dir(thisFile)

	files := testutil.WalkGoSourceFiles(t, []string{internalDir}, testutil.WalkOptions{})
	fset := token.NewFileSet()
	var violations []string
	for _, path := range files {
		node, err := parser.ParseFile(fset, path, nil, parser.AllErrors)
		if err != nil {
			t.Fatalf("ParseFile(%q): %v", path, err)
		}
		violations = append(violations, loopbackHelperViolations(fset, node, path, oidcurlDir)...)
	}

	if len(violations) > 0 {
		t.Fatalf(
			"isLoopbackOIDCHost MUST live only in internal/oidcurl (use oidcurl.IsLoopbackHost); found re-introductions at:\n%s",
			strings.Join(violations, "\n"),
		)
	}
}

// loopbackHelperViolations reports any top-level function named
// isLoopbackOIDCHost declared in file unless file lives inside
// oidcurlDir (the canonical package, whose own helper is named
// IsLoopbackHost — the prefix skip is belt-and-braces in case a future
// helper variant lands here). Methods (decls with a receiver) are
// ignored so a future isLoopbackOIDCHost method does not trip the
// contract. The matcher is package-internal but visible to the
// package-level test scope so the companion unit test in
// loopback_helper_uniqueness_contract_unit_test.go can drive it on
// synthetic sources without reading the live tree.
func loopbackHelperViolations(fset *token.FileSet, file *ast.File, path, oidcurlDir string) []string {
	// Allow the canonical helper that lives in this package — but our
	// helper is named IsLoopbackHost, not isLoopbackOIDCHost. Still,
	// skip files inside this package as a belt-and-braces measure in
	// case a future helper variant lands here.
	if pathutil.HasPathPrefix(path, oidcurlDir) {
		return nil
	}
	var violations []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		if fn.Name != nil && fn.Name.Name == "isLoopbackOIDCHost" {
			violations = append(violations, fset.Position(fn.Pos()).String())
		}
	}
	return violations
}

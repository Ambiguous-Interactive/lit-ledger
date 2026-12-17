package api

import (
	"fmt"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// TestRuntimeAPIDisallowsStdlibLogImport enforces that runtime API code in
// internal/api uses Echo or injected loggers instead of the stdlib log
// package.
//
// Scope: scans only internal/api/*.go non-test files. It intentionally does
// not scan cmd/* or other internal/* packages.
//
// Complementary shell enforcement: scripts/api-logger-usage.test.sh
// (pre-commit Step 3e and early agent preflight).
func TestRuntimeAPIDisallowsStdlibLogImport(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	dir := filepath.Dir(thisFile)
	fset, pkgs := parsePackagesByFileName(t, dir, func(name string) bool {
		return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
	})

	violations := make([]string, 0)
	for _, pkgFiles := range pkgs {
		for path, fileAST := range pkgFiles {
			for _, imp := range fileAST.Imports {
				if imp.Path == nil || imp.Path.Value != `"log"` {
					continue
				}
				pos := fset.Position(imp.Pos())
				if pos.Line == 0 {
					pos = token.Position{Filename: path, Line: 1}
				}
				violations = append(violations, fmt.Sprintf("%s:%d: stdlib log import is disallowed in internal/api runtime code", filepath.ToSlash(path), pos.Line))
			}
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"API logger usage contract violations:\n%s\n\nFix: remove stdlib log imports and use c.Logger() or an injected *slog.Logger",
			strings.Join(violations, "\n"),
		)
	}
}

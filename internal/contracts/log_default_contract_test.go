// Package contracts hosts repo-wide source-level contract tests that
// have no production code dependency of their own. Keeping the package
// as a test-only leaf means the "package has no test files" lints do
// not apply, and the contract tests do not bleed compile-time deps
// into production callers.
package contracts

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

// TestForbiddenLogPackageCallsContract enforces Phase 1's "no global
// logger" discipline: every production code path must use the
// constructor-injected *slog.Logger threaded through services.WithLogger
// (or the OTEL-bridged logger from observability.Init), never the
// stdlib `log` package's package-scoped functions or `slog.Default`.
//
// The forbidden surface comprises:
//
//   - log.Printf / log.Println / log.Print            (writes to stderr)
//   - log.Fatal / log.Fatalf / log.Fatalln           (writes + os.Exit)
//   - log.Panic / log.Panicf / log.Panicln            (writes + panic)
//   - log.Output                                      (raw line emit)
//   - log.Default                                     (returns the
//     package's global
//     *log.Logger)
//   - slog.Default                                    (returns the
//     package's global
//     *slog.Logger)
//
// Detection is AST-based per project rule 17 and resolves import-local
// names via testutil.ImportLocalNames per rule 19, so aliased imports
// (`l "log"`, `slogpkg "log/slog"`) and dot imports cannot bypass the
// rule.
//
// Allowlist:
//
//   - cmd/supervisor/main.go               — its own minimal bootstrap
//     writes to stderr before
//     any service is wired.
//   - internal/observability/otel.go       — the OTEL init file may
//     reference these symbols
//     when wiring the bridged
//     logger.
//   - *_contract_test.go (any file)        — contract tests
//     legitimately contain
//     literal forbidden tokens
//     as test fixtures.
//   - This file itself                     — it names the forbidden
//     functions in its rule
//     enforcement.
//
// WalkGoSourceFiles defaults to IncludeTests=false, so production code
// is the natural scope and the test-fixture allowlist is a defensive
// belt-and-suspenders layer.
func TestForbiddenLogPackageCallsContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	roots := []string{
		filepath.Join(repoRoot, "internal"),
		filepath.Join(repoRoot, "cmd"),
	}

	allow := map[string]struct{}{
		filepath.Join(repoRoot, "cmd", "supervisor", "main.go"):                          {},
		filepath.Join(repoRoot, "internal", "observability", "otel.go"):                  {},
		filepath.Join(repoRoot, "internal", "contracts", "log_default_contract_test.go"): {},
	}
	thisFileAbs, err := filepath.Abs(thisFile)
	if err != nil {
		t.Fatalf("filepath.Abs(%q): %v", thisFile, err)
	}
	allow[thisFileAbs] = struct{}{}

	files := testutil.WalkGoSourceFiles(t, roots, testutil.WalkOptions{
		IncludeTests: false,
	})

	// forbiddenLogFns enumerates every package-level function on the
	// stdlib "log" package whose presence is a symptom of bypassing the
	// constructor-injected logger.
	forbiddenLogFns := map[string]struct{}{
		"Printf":  {},
		"Println": {},
		"Print":   {},
		"Fatal":   {},
		"Fatalf":  {},
		"Fatalln": {},
		"Panic":   {},
		"Panicf":  {},
		"Panicln": {},
		"Output":  {},
		"Default": {},
	}
	// forbiddenSlogFns enumerates every package-level function on
	// "log/slog" that returns process-global mutable state.
	forbiddenSlogFns := map[string]struct{}{
		"Default": {},
	}

	var violations []string
	fset := token.NewFileSet()
	for _, path := range files {
		// Defensive belt-and-suspenders: even when IncludeTests=true is
		// flipped on accidentally, contract-test fixtures cannot trip
		// the contract.
		if strings.HasSuffix(path, "_contract_test.go") {
			continue
		}
		if _, ok := allow[path]; ok {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		violations = append(violations, forbiddenLogCalls(path, fset, file, forbiddenLogFns, forbiddenSlogFns)...)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"forbidden log/slog package-level call(s):\n  %s\n\n"+
				"Fix: thread the constructor-injected *slog.Logger via services.WithLogger(...) or accept it as a *slog.Logger parameter; never reach for log.Printf/log.Default/slog.Default.",
			strings.Join(violations, "\n  "),
		)
	}
}

// forbiddenLogCalls flags every call expression whose qualified name
// resolves to a forbidden function on the stdlib "log" or "log/slog"
// package, honoring aliased and dot-imports per rule 19.
func forbiddenLogCalls(path string, fset *token.FileSet, file *ast.File, logFns, slogFns map[string]struct{}) []string {
	logNames, logDot, logImported := testutil.ImportLocalNames(file, "log")
	slogNames, slogDot, slogImported := testutil.ImportLocalNames(file, "log/slog")
	if !logImported && !slogImported {
		return nil
	}

	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if logImported {
			if name, ok := matchPackageCall(call, logNames, logDot); ok {
				if _, forbidden := logFns[name]; forbidden {
					pos := fset.Position(call.Pos())
					out = append(out, fmt.Sprintf(
						"%s: forbidden call log.%s — use the constructor-injected *slog.Logger via services.WithLogger(...)",
						pos.String(), name,
					))
				}
			}
		}
		if slogImported {
			if name, ok := matchPackageCall(call, slogNames, slogDot); ok {
				if _, forbidden := slogFns[name]; forbidden {
					pos := fset.Position(call.Pos())
					out = append(out, fmt.Sprintf(
						"%s: forbidden call slog.%s — use the constructor-injected *slog.Logger via services.WithLogger(...)",
						pos.String(), name,
					))
				}
			}
		}
		return true
	})
	return out
}

// matchPackageCall returns (selectorName, true) when call dispatches to
// <pkg>.<name> where <pkg> is one of the local names bound to the
// target import, OR when call is a bare ident <name> in a file that
// dot-imports the target package. Returns ("", false) otherwise.
func matchPackageCall(call *ast.CallExpr, names map[string]struct{}, dotImported bool) (string, bool) {
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		if !ok || fn.Sel == nil {
			return "", false
		}
		if _, bound := names[pkg.Name]; !bound {
			return "", false
		}
		return fn.Sel.Name, true
	case *ast.Ident:
		if !dotImported {
			return "", false
		}
		return fn.Name, true
	}
	return "", false
}

package api

import (
	"go/ast"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestStreamTestsDoNotSleepForReadiness is a source-level contract for stream
// tests: synchronize on a wire-visible readiness signal, such as the initial
// SSE keepalive, instead of sleeping and hoping the subscription is registered.
func TestStreamTestsDoNotSleepForReadiness(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	apiDir := filepath.Dir(thisFile)
	repoRoot := filepath.Clean(filepath.Join(apiDir, "..", ".."))
	scanTargets := []streamSleepScanTarget{
		{
			dir: apiDir,
			include: func(name string) bool {
				return strings.HasSuffix(name, "_test.go")
			},
		},
		{
			dir: filepath.Join(repoRoot, "internal", "contracts"),
			include: func(name string) bool {
				return strings.HasSuffix(name, "_test.go")
			},
		},
		{
			dir: filepath.Join(repoRoot, "internal", "services"),
			include: func(name string) bool {
				return name == "activity_service_test.go"
			},
			scanFunc: func(_ string, fn *ast.FuncDecl) bool {
				return strings.Contains(fn.Name.Name, "Subscribe")
			},
		},
	}

	var violations []string
	for _, target := range scanTargets {
		fset, pkgs := parsePackagesByFileName(t, target.dir, target.include)
		for _, files := range pkgs {
			for path, file := range files {
				timeNames, timeDotImported, timeImported := testutil.ImportLocalNames(file, "time")
				if !timeImported {
					continue
				}
				testutilNames, testutilDotImported, testutilImported := testutil.ImportLocalNames(file, "github.com/Ambiguous-Interactive/lit-ledger/internal/testutil")
				scanWholeFile := strings.Contains(strings.ToLower(filepath.Base(path)), "stream")
				for _, decl := range file.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Body == nil {
						continue
					}
					if !scanWholeFile &&
						!strings.Contains(fn.Name.Name, "Stream") &&
						(target.scanFunc == nil || !target.scanFunc(path, fn)) &&
						!(testutilImported && callsTestutilSSEHelper(fn.Body, testutilNames, testutilDotImported)) {
						continue
					}
					ast.Inspect(fn.Body, func(n ast.Node) bool {
						call, ok := n.(*ast.CallExpr)
						if !ok || !isTimeSleepCall(call, timeNames, timeDotImported) {
							return true
						}
						pos := fset.Position(call.Pos())
						rel, _ := filepath.Rel(repoRoot, pos.Filename)
						violations = append(violations, filepath.ToSlash(rel)+":"+strconv.Itoa(pos.Line)+
							" uses time.Sleep in a stream test; wait for the initial SSE keepalive or another deterministic readiness signal")
						return true
					})
				}
			}
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("stream tests must not sleep for subscription readiness:\n%s", strings.Join(violations, "\n"))
	}
}

type streamSleepScanTarget struct {
	dir      string
	include  func(name string) bool
	scanFunc func(path string, fn *ast.FuncDecl) bool
}

func callsTestutilSSEHelper(body *ast.BlockStmt, testutilNames map[string]struct{}, testutilDotImported bool) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if isTestutilSSEHelperCall(call, testutilNames, testutilDotImported) {
			found = true
			return false
		}
		return true
	})
	return found
}

func isTestutilSSEHelperCall(call *ast.CallExpr, testutilNames map[string]struct{}, testutilDotImported bool) bool {
	sseHelpers := map[string]struct{}{
		"OpenSSEStream":             {},
		"ReadSSEFrame":              {},
		"StreamSSEFrames":           {},
		"WaitForSSEFrameContaining": {},
	}
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		if _, ok := sseHelpers[fun.Sel.Name]; !ok {
			return false
		}
		ident, ok := fun.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, ok = testutilNames[ident.Name]
		return ok
	case *ast.Ident:
		_, ok := sseHelpers[fun.Name]
		return ok && testutilDotImported
	default:
		return false
	}
}

func isTimeSleepCall(call *ast.CallExpr, timeNames map[string]struct{}, timeDotImported bool) bool {
	switch fun := call.Fun.(type) {
	case *ast.SelectorExpr:
		if fun.Sel.Name != "Sleep" {
			return false
		}
		ident, ok := fun.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, ok = timeNames[ident.Name]
		return ok
	case *ast.Ident:
		return timeDotImported && fun.Name == "Sleep"
	default:
		return false
	}
}

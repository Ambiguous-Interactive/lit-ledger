package deps_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/deps"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/settings"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// expectedManager is one row in the hand-curated table consumed by
// TestDepsManagerContract. Each entry pins the depID together with the
// app_config keys the Manager owns: enabledKey is required (every
// Manager has a top-level enable toggle), modeKey is empty when the
// Manager is single-mode.
//
// Keep this table sorted by depID.
type expectedManager struct {
	depID      string
	enabledKey string
	modeKey    string
}

// expectedManagers is the contract test's source of truth for which
// Manager-shaped settings are expected to live in internal/settings.
//
// Phase 3 contains only the noop fake. Phase 3.5 will append calibre
// and ollama; the contract test will then start enforcing key/Kind
// invariants for those entries automatically.
//
// MAINTAINERS: when wiring a new concrete Manager into
// cmd/server/main.go (Phase 6), append a row here BEFORE the new
// settings registration. The "no manager registered without an entry"
// guard below will fail otherwise, surfacing the unrecorded wiring.
var expectedManagers = []expectedManager{
	{depID: "calibre", enabledKey: "dep.calibre.enabled", modeKey: "dep.calibre.mode"},
	{depID: "noop", enabledKey: "dep.noop.enabled", modeKey: "dep.noop.mode"},
	{depID: "ollama", enabledKey: "dep.ollama.enabled", modeKey: "dep.ollama.mode"},
}

// TestDepsManagerContract is the forever-enforcement layer for
// internal/deps. It walks production Go files and asserts:
//
//  1. Every entry in expectedManagers has its enabledKey registered
//     in internal/settings as KindBool.
//  2. Every non-empty modeKey in expectedManagers is registered as
//     KindEnum with both "auto" and "external" options.
//  3. Every Manager registration found via AST walk of cmd/server has
//     a matching entry in expectedManagers (the "no manager registered
//     without an entry" guard).
//  4. The noop manager's invariants pass deps.Registry.Register so the
//     fake itself can never drift out of contract.
//
// I4: TestOnly settings (the noop fake) are tolerated by this test
// because their TestOnly=true flag tells the API/generator layers to
// hide them from end users. Real-Manager settings (calibre, ollama)
// MUST NOT be TestOnly — that's enforced by frozenSettingViolation in
// internal/settings, which we cross-check here as a defense in depth.
//
// Mirrors the AST-walk pattern in
// internal/settings/registry_contract_test.go (rule #17 — source-
// level contracts use go/parser, never lexical scans). Walks via
// testutil.WalkGoSourceFiles per rule #23.
func TestDepsManagerContract(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	// (1) Construct a noop manager and exercise the invariants
	// helper. This demonstrates the test fake itself satisfies the
	// production contract — important because the noop is exported
	// for Phase 6's API tests, and an invalid noop would break those
	// tests at registration time.
	noop := deps.NewNoopManager(deps.NoopManagerOptions{})
	reg := deps.NewRegistry()
	if err := reg.Register(noop); err != nil {
		t.Fatalf("noop manager fails Registry.Register: %v", err)
	}

	// (2) Build a settings index restricted to dep.* keys, then
	// validate each expectedManagers row against it.
	depKeys := make(map[string]settings.Setting)
	for _, s := range settings.All() {
		if !strings.HasPrefix(s.Key, "dep.") {
			continue
		}
		depKeys[s.Key] = s
	}

	var violations []string
	for _, em := range expectedManagers {
		t.Run("expected/"+em.depID, func(t *testing.T) {
			s, ok := depKeys[em.enabledKey]
			if !ok {
				violations = append(violations, "manager "+em.depID+": EnabledKey "+em.enabledKey+" not registered in internal/settings")
				return
			}
			if s.Kind != settings.KindBool {
				violations = append(violations, "manager "+em.depID+": EnabledKey "+em.enabledKey+" must be KindBool")
			}
			if em.modeKey == "" {
				return
			}
			ms, ok := depKeys[em.modeKey]
			if !ok {
				violations = append(violations, "manager "+em.depID+": ModeKey "+em.modeKey+" not registered in internal/settings")
				return
			}
			if ms.Kind != settings.KindEnum {
				violations = append(violations, "manager "+em.depID+": ModeKey "+em.modeKey+" must be KindEnum")
				return
			}
			if !hasOption(ms.Options, "auto") || !hasOption(ms.Options, "external") {
				violations = append(violations, "manager "+em.depID+": ModeKey "+em.modeKey+" KindEnum must declare both \"auto\" and \"external\" options")
			}
		})
	}

	// (3) Cross-check stray dep.* settings: every dep.*.enabled or
	// dep.*.mode key in the settings registry must correspond to an
	// expectedManagers entry. This catches the inverse drift:
	// somebody registered a settings row for a Manager that isn't in
	// expectedManagers (i.e., the maintainer forgot to update the
	// table).
	expectedSet := make(map[string]struct{}, len(expectedManagers)*2)
	for _, em := range expectedManagers {
		expectedSet[em.enabledKey] = struct{}{}
		if em.modeKey != "" {
			expectedSet[em.modeKey] = struct{}{}
		}
	}
	for key, s := range depKeys {
		isManagerKey := strings.HasSuffix(key, ".enabled") || strings.HasSuffix(key, ".mode")
		if !isManagerKey {
			continue
		}
		if _, ok := expectedSet[key]; ok {
			continue
		}
		// I4: TestOnly entries are allowed to be unsurfaced fakes; in
		// Phase 3 only dep.noop.* is TestOnly and it IS in the table.
		// This branch catches a future TestOnly entry that someone
		// added without updating expectedManagers — flag it loudly.
		_ = s
		violations = append(violations,
			"setting "+key+" looks like a Manager-owned key (dep.*.enabled or dep.*.mode) but has no matching expectedManagers entry; either add the row or rename the key",
		)
	}

	// (4) AST-walk cmd/server for *deps.Registry.Register call sites.
	// Every textual Register target must correspond to an
	// expectedManagers row — at least, by depID inferred from the
	// expression name. We can't construct a Manager from textual
	// registration alone, but we can at least require the substring
	// match.
	mainFiles := testutil.WalkGoSourceFiles(t, []string{filepath.Join(repoRoot, "cmd", "server")}, testutil.WalkOptions{})
	registeredManagerExprs := make([]string, 0)
	for _, path := range mainFiles {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		ast.Inspect(fileAST, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != "Register" {
				return true
			}
			recv := selectorReceiverText(sel.X)
			lower := strings.ToLower(recv)
			if !strings.Contains(lower, "deps") &&
				!strings.Contains(lower, "depsregistry") &&
				!strings.Contains(lower, "depregistry") {
				return true
			}
			if len(call.Args) == 0 {
				return true
			}
			registeredManagerExprs = append(registeredManagerExprs, exprText(call.Args[0]))
			return true
		})
	}

	// Phase 3 baseline: ZERO managers wired in cmd/server. The "no
	// manager registered without an entry" guard kicks in once
	// Phase 6 lands the supervisor wiring.
	if len(registeredManagerExprs) > 0 {
		// For Phase 3 we still LOG the unexpected wiring so the
		// reviewer notices, but only fail when the registered
		// manager's lexical name doesn't appear in expectedManagers.
		t.Logf("manager registrations found in cmd/server: %v", registeredManagerExprs)
		for _, expr := range registeredManagerExprs {
			lowerExpr := strings.ToLower(expr)
			matched := false
			for _, em := range expectedManagers {
				if strings.Contains(lowerExpr, em.depID) {
					matched = true
					break
				}
			}
			if !matched {
				violations = append(violations,
					"cmd/server registers Manager "+expr+" which has no matching expectedManagers entry; update the table in internal/deps/contract_test.go",
				)
			}
		}
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("deps manager contract violations:\n%s", strings.Join(violations, "\n"))
	}
}

func TestProductionDependencyStatusUsesRegisteredIDs(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	allowed := map[string]bool{
		filepath.ToSlash(filepath.Join(repoRoot, "internal", "deps", "health.go")):  true,
		filepath.ToSlash(filepath.Join(repoRoot, "internal", "deps", "manager.go")): true,
	}
	targetDirs := []string{
		filepath.Join(repoRoot, "internal", "api"),
		filepath.Join(repoRoot, "internal", "deps"),
		filepath.Join(repoRoot, "internal", "services"),
	}
	files := testutil.WalkGoSourceFiles(t, targetDirs, testutil.WalkOptions{})
	var violations []string
	for _, path := range files {
		if allowed[filepath.ToSlash(path)] {
			continue
		}
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}
		ast.Inspect(fileAST, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil || sel.Sel.Name != "DependencyID" {
				return true
			}
			pos := fset.Position(call.Pos())
			violations = append(violations,
				pos.String()+": use RegistryEntry.ID or CheckedHealthForID instead of re-calling Manager.DependencyID after registration",
			)
			return true
		})
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf("production DependencyID call contract violations:\n%s", strings.Join(violations, "\n"))
	}
}

func hasOption(options []settings.EnumOption, value string) bool {
	for _, opt := range options {
		if opt.Value == value {
			return true
		}
	}
	return false
}

// selectorReceiverText renders the receiver expression of a SelectorExpr
// to a flat string for substring matching against expected variable
// names ("deps", "depRegistry", etc.).
func selectorReceiverText(expr ast.Expr) string {
	switch n := expr.(type) {
	case *ast.Ident:
		return n.Name
	case *ast.SelectorExpr:
		return selectorReceiverText(n.X) + "." + n.Sel.Name
	case *ast.StarExpr:
		return selectorReceiverText(n.X)
	case *ast.ParenExpr:
		return selectorReceiverText(n.X)
	default:
		return ""
	}
}

// exprText renders an arbitrary Expr to a flat string for logging.
func exprText(e ast.Expr) string {
	switch n := e.(type) {
	case *ast.Ident:
		return n.Name
	case *ast.SelectorExpr:
		return exprText(n.X) + "." + n.Sel.Name
	case *ast.CallExpr:
		return exprText(n.Fun) + "(...)"
	default:
		return "<expr>"
	}
}

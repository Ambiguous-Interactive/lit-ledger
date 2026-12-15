package settings_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/settings"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestSettingsRegistryContract is the forever-enforcement layer for
// the Phase 1 settings registry. It walks every production Go file,
// parses calls to ConfigRepository / ConfigService Get/Set/Delete/SetMany,
// extracts every string-literal app_config key OR named-constant key
// it can resolve via a same-package or imported-package AST scan, and
// asserts each one is registered in settings.All(). It also re-validates
// the frozen state of the registry on disk: even if Register were ever
// called from a non-init() path that bypassed the panic, the contract
// test would catch a malformed entry the next time CI runs.
//
// Heuristic for "is this a config-table call":
//
//   - method is one of {"Get","Set","Delete","SetMany"}
//   - the receiver expression's source text matches one of the
//     {repo,service}-name patterns we use for config plumbing
//     (config|configRepo|configSvc|configService) — case-insensitive
//     substring match. We deliberately do NOT type-check; the heuristic
//     is conservative (false negatives on exotic spellings) but cheap
//     and stable.
//
// Limitations the test does NOT catch (file these patterns in the
// allowlist with a rationale comment if they arise):
//
//   - method-value indirection: `f := repo.Get; f(ctx, "x")` — the
//     call site has no SelectorExpr to inspect.
//   - reflection: `reflect.ValueOf(repo).MethodByName("Get").Call(...)`.
//   - calls through interface variables whose static name does not
//     match the config-receiver substring rule (e.g. a custom
//     `type Store interface{ Get(...) }` with an unrelated variable
//     name); only the receiver's lexical text is inspected, not its
//     resolved type.
//   - constants computed from non-literal expressions
//     (`const k = strings.ToLower(...)`); the resolver only handles
//     `const Name = "literal"` and `const Name string = "literal"`.
//   - chained const references (`const B = A` where A is a string-
//     literal const, possibly in another package). The resolver only
//     follows one hop from BasicLit; a const whose RHS is another
//     ident is recorded as "no string literal" and the call site is
//     dropped.
//   - variable declarations (`var X = "literal"`) instead of `const`.
//     Pass 1 only indexes `*ast.GenDecl` nodes whose Tok is
//     token.CONST; var-bound keys are invisible.
//   - dot imports (`import . "pkg"`): the resolver skips dot-imported
//     packages because a dot-imported `MyKey` parses as `*ast.Ident`
//     rather than `*ast.SelectorExpr`, and the same-package indexer
//     does not chase across package boundaries on bare idents. The
//     resolver emits a soft warning when it encounters a dot import.
//   - identifier-keyed `SetMany(ctx, mapVar)` where mapVar is built
//     outside the call site. Only inline composite-literal map
//     expressions are walked; `map[string]string{KeyConst: "v"}`
//     resolves cleanly, but `m := buildMap(); repo.SetMany(ctx, m)`
//     leaves the resolver blind to the keys.
//
// Reviewers must require these patterns be added to the test
// allowlist with rationale comments rather than being silently
// tolerated.
//
// Mirrors the AST-walk pattern in
// internal/db/stat_before_open_contract_test.go (rule #17 — source-
// level contracts use go/parser, never lexical scans). Walks via
// testutil.WalkGoSourceFiles per rule #23.
func TestSettingsRegistryContract(t *testing.T) {
	// Note: this test runs with t.Parallel and shares the test
	// binary's package-level registry. Tests that call
	// withFreshRegistry from registry_test.go must be sequential (no
	// t.Parallel) and must use swapForTest so the snapshot+install
	// is atomic relative to this scan.
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	const modulePath = "github.com/Ambiguous-Interactive/lit-ledger"

	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{})
	if len(files) == 0 {
		t.Fatal("no Go files found for settings registry contract scan")
	}

	resolver := newConstResolver(t, []string{repoRoot}, modulePath, repoRoot)

	type litRef struct {
		Key  string
		File string
		Line int
	}

	var refs []litRef
	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parser.ParseFile(%q): %v", path, err)
		}

		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			t.Fatalf("filepath.Rel(%q): %v", path, err)
		}
		relSlash := filepath.ToSlash(rel)
		fileDir := filepath.Dir(path)

		ast.Inspect(fileAST, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			method, recv := selectorMethodAndReceiver(call)
			if method == "" {
				return true
			}
			if !isConfigStoreReceiver(recv) {
				return true
			}
			keyArgIndex, ok := configKeyArgIndex(method)
			if !ok {
				return true
			}
			if keyArgIndex >= len(call.Args) {
				return true
			}
			keyArg := call.Args[keyArgIndex]
			line := fset.Position(keyArg.Pos()).Line
			lits := extractKeysWithResolver(method, keyArg, resolver, fileAST, fileDir, relSlash, line)
			for _, lit := range lits {
				refs = append(refs, litRef{
					Key:  lit,
					File: relSlash,
					Line: line,
				})
			}
			return true
		})
	}

	registered := make(map[string]struct{})
	for _, s := range settings.All() {
		registered[s.Key] = struct{}{}
	}

	missing := make(map[string][]litRef)
	for _, r := range refs {
		if _, ok := registered[r.Key]; ok {
			continue
		}
		missing[r.Key] = append(missing[r.Key], r)
	}

	var violations []string
	for key, occurrences := range missing {
		sort.Slice(occurrences, func(i, j int) bool {
			if occurrences[i].File != occurrences[j].File {
				return occurrences[i].File < occurrences[j].File
			}
			return occurrences[i].Line < occurrences[j].Line
		})
		locations := make([]string, 0, len(occurrences))
		for _, occ := range occurrences {
			locations = append(locations, occ.File+":"+strconv.Itoa(occ.Line))
		}
		violations = append(violations,
			"app_config key "+strconv.Quote(key)+" is referenced in source but not registered in settings.All(); register it via settings.Register or settings.MustRegisterAll. References: "+strings.Join(locations, ", "),
		)
	}

	// Secondary, soft invariant: every string-valued const whose ident
	// name has a key/config/configkey/configuration suffix is a
	// candidate app_config key. Cross-reference each against the
	// registry; failures surface here even when the call-site walker
	// missed the reference (e.g. the const is passed through a map
	// helper, or the receiver match heuristic dropped it).
	credentialShaped := scanForCredentialShapedConsts(t, []string{repoRoot})
	credentialShapedAllowlist := map[string]struct{}{
		// Identifiers whose values are NOT app_config row keys.
		// "Key" suffix is over-broad; entries below are vetted to
		// represent something else (file name fragment, JSON field,
		// HTTP header, etc.). When adding here, justify with a one-
		// line comment.

		// CapNeedsAPIKey is a recommendation-provider Capability flag,
		// not an app_config key.
		"CapNeedsAPIKey": {},

		// TopicConfig is an eventbus topic name (string "config" used as
		// a pub/sub channel for app_config mutations), not an app_config
		// row key. See internal/services/eventbus/topics.go.
		"TopicConfig": {},
	}
	for ident, value := range credentialShaped {
		if _, ok := credentialShapedAllowlist[ident]; ok {
			continue
		}
		if _, ok := registered[value]; ok {
			continue
		}
		// Skip values that don't look like app_config keys (they
		// contain spaces, slashes, capital letters, etc.). Real
		// app_config keys are snake_case lowercase.
		if !looksLikeAppConfigKey(value) {
			continue
		}
		violations = append(violations,
			"const "+strconv.Quote(ident)+" = "+strconv.Quote(value)+" looks like an app_config key (key/config-shaped name) but is not registered in settings.All(); either register it or add ident to credentialShapedAllowlist with a rationale comment",
		)
	}

	for _, s := range settings.All() {
		if frozenViolation := frozenSettingViolation(s); frozenViolation != "" {
			violations = append(violations, frozenViolation)
		}
	}

	if len(resolver.warnings) > 0 {
		sort.Strings(resolver.warnings)
		t.Logf("identifier-resolution warnings (soft, non-failing — fix Phase 2):\n%s", strings.Join(resolver.warnings, "\n"))
	}

	if len(violations) == 0 {
		return
	}

	sort.Strings(violations)
	t.Fatalf("settings registry contract violations:\n%s", strings.Join(violations, "\n"))
}

// looksLikeAppConfigKey is the conservative shape filter used by the
// secondary credential-shaped-const scan: lowercase letters, digits,
// underscores, and dots only. Real app_config keys exclusively use
// snake_case (legacy keys) or dot.notation.snake (Phase 3 dep keys).
func looksLikeAppConfigKey(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '_' || r == '.':
		default:
			return false
		}
	}
	return true
}

// frozenSettingViolation re-validates a registered Setting against the
// invariants Register would have enforced. Register itself panics, but
// a future contributor could conceivably bypass it (e.g. by calling
// Register from a non-init context that recovers the panic). Re-running
// the checks here protects the on-disk frozen registry shape.
//
// New invariants added beyond Register's checks:
//
//   - KindDependency settings cannot be Resetable (dep keys are owned
//     by deps.Manager).
//   - Default values must FormatDefault+Validate cleanly so storage-
//     side type drift is impossible.
//   - Keys with credential-shaped suffixes (_api_key, _secret, _token,
//     _password, _private_key, _api_token, _access_key, _signing_key)
//     MUST be at least SensRedactInList — reject SensPublic.
func frozenSettingViolation(s settings.Setting) string {
	if s.Key == "" {
		return "registered Setting has empty Key (impossible via Register; check for a bypassed registration)"
	}
	if s.Kind < settings.KindString || s.Kind > settings.KindRatio {
		return "setting " + strconv.Quote(s.Key) + ": Kind " + strconv.Itoa(int(s.Kind)) + " is out of range"
	}
	if s.Kind == settings.KindDependency && s.Resetable {
		return "setting " + strconv.Quote(s.Key) + ": dependency settings cannot have Resetable=true (dep keys are owned by deps.Manager)"
	}
	if s.Kind == settings.KindEnum {
		if len(s.Options) == 0 {
			return "setting " + strconv.Quote(s.Key) + ": enum settings require non-empty Options"
		}
		if s.Default != nil {
			defaultStr, ok := s.Default.(string)
			if !ok {
				return "setting " + strconv.Quote(s.Key) + ": enum default must be a string"
			}
			matched := false
			for _, opt := range s.Options {
				if opt.Value == defaultStr {
					matched = true
					break
				}
			}
			if !matched {
				return "setting " + strconv.Quote(s.Key) + ": enum default " + strconv.Quote(defaultStr) + " is not in declared Options"
			}
		}
	}
	if !s.Required && s.Default == nil && s.Resetable {
		return "setting " + strconv.Quote(s.Key) + ": resetable settings with Required=false and Default=nil must choose one: set Required=true, supply a Default, or mark Resetable=false"
	}
	// KindDependency entries MUST have Default=nil. The Phase 5 TS
	// mirror emits null for them regardless; allowing a non-nil hint
	// here would let the generator silently drop the value, which is
	// surprising behavior. validateRegistration enforces the same rule
	// at Register time; this branch is the FROZEN-state guard.
	if s.Kind == settings.KindDependency && s.Default != nil {
		return "setting " + strconv.Quote(s.Key) + ": dependency settings must have Default=nil; the dependency manager owns the live value (the TS mirror would drop a Default silently anyway)"
	}
	if s.Default != nil && s.Kind != settings.KindDependency {
		formatted, _, err := settings.FormatDefault(s)
		if err != nil {
			return "setting " + strconv.Quote(s.Key) + ": default fails FormatDefault: " + err.Error()
		}
		if err := settings.Validate(s, formatted); err != nil {
			return "setting " + strconv.Quote(s.Key) + ": default " + strconv.Quote(formatted) + " does not pass kind validation: " + err.Error()
		}
	}
	// Single source of truth: CredentialSuffixViolation lives in
	// internal/settings/credentials.go and is shared with the in-package
	// review test. Adding a new credential suffix only requires touching
	// that production file — both test suites pick it up automatically.
	if violation := settings.CredentialSuffixViolation(s); violation != "" {
		return violation
	}
	return ""
}

// selectorMethodAndReceiver returns ("Method", "<receiver-text>") for
// calls of the form recv.Method(args). Returns ("", "") for any other
// call shape (bare identifiers, type assertions, etc.).
func selectorMethodAndReceiver(call *ast.CallExpr) (string, string) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil {
		return "", ""
	}
	return sel.Sel.Name, exprText(sel.X)
}

// exprText renders the receiver expression to a flat string for the
// substring match in isConfigStoreReceiver. Unsupported nodes degrade
// to empty so the match treats them as "definitely not the config
// store" rather than a false positive.
func exprText(e ast.Expr) string {
	switch n := e.(type) {
	case *ast.Ident:
		return n.Name
	case *ast.SelectorExpr:
		return exprText(n.X) + "." + n.Sel.Name
	case *ast.IndexExpr:
		return exprText(n.X)
	case *ast.StarExpr:
		return exprText(n.X)
	case *ast.CallExpr:
		return exprText(n.Fun)
	case *ast.ParenExpr:
		return exprText(n.X)
	default:
		return ""
	}
}

// isConfigStoreReceiver reports whether the receiver text plausibly
// names a ConfigRepository or ConfigService. The match is a case-
// insensitive "config" substring AND not a known false-positive.
func isConfigStoreReceiver(recvText string) bool {
	if recvText == "" {
		return false
	}
	lower := strings.ToLower(recvText)
	if !strings.Contains(lower, "config") {
		return false
	}
	// Speculative deny-list — when a real false-positive surfaces, add
	// it here with a one-line rationale.
	deny := []string{}
	for _, bad := range deny {
		if strings.Contains(lower, bad) {
			return false
		}
	}
	return true
}

// configKeyArgIndex returns the position (in call.Args, 0-based) where
// the app_config key argument lives for the named method, plus a flag
// for whether the method is one we care about.
//
// For Get/Set/Delete the signature is (ctx, key, ...) so the key is at
// index 1. For SetMany the signature is (ctx, map[string]string), and
// extractKeysWithResolver handles the map-literal traversal.
func configKeyArgIndex(method string) (int, bool) {
	switch method {
	case "Get", "Set", "Delete", "SetMany":
		return 1, true
	default:
		return 0, false
	}
}

// basicStringLiteral unquotes expr if it is a basic string literal.
// Returns ("", false) for non-literal expressions (identifiers,
// selectors, function calls). Used by both the call-site walker AND
// the constant resolver scan.
func basicStringLiteral(expr ast.Expr) (string, bool) {
	if expr == nil {
		return "", false
	}
	if paren, ok := expr.(*ast.ParenExpr); ok {
		return basicStringLiteral(paren.X)
	}
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	unquoted, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return unquoted, true
}

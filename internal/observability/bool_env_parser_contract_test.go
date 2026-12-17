package observability

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// TestParseLitLedgerBool_TruthyFalsyContract pins the canonical
// truthy/falsy alias set the in-process parser accepts for every
// LIT_LEDGER_* boolean env var. A divergence between this set and the
// shell wrappers' alias set caused a silent regression where shell
// skipped collector startup on LIT_LEDGER_OTEL_BUNDLED=no but the Go
// runtime fell back to default true and tried to export to a
// never-started collector. The shell side mirrors these slices verbatim
// in scripts/lib/otel-bundled-env.sh; any future expansion MUST land in
// both files in the same PR (the slices below are the source of truth
// for review).
func TestParseLitLedgerBool_TruthyFalsyContract(t *testing.T) {
	t.Parallel()

	wantTruthy := []string{"1", "true", "t", "yes", "y", "on"}
	wantFalsy := []string{"0", "false", "f", "no", "n", "off"}

	if !sliceEq(litLedgerBoolTruthy, wantTruthy) {
		t.Fatalf("litLedgerBoolTruthy drift: have %v want %v", litLedgerBoolTruthy, wantTruthy)
	}
	if !sliceEq(litLedgerBoolFalsy, wantFalsy) {
		t.Fatalf("litLedgerBoolFalsy drift: have %v want %v", litLedgerBoolFalsy, wantFalsy)
	}
}

// TestParseLitLedgerBool_AliasMatrix exercises every alias in the
// truthy/falsy sets (including upper-case, mixed-case, and
// surrounding-whitespace variants) against the shared parser so a
// future refactor that drops case-folding or trim handling trips here
// before it reaches an operator's terminal.
func TestParseLitLedgerBool_AliasMatrix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		raw  string
		want bool
	}{
		// truthy
		{"1", true}, {"true", true}, {"True", true}, {"TRUE", true},
		{"t", true}, {"T", true},
		{"yes", true}, {"Yes", true}, {"YES", true},
		{"y", true}, {"Y", true},
		{"on", true}, {"On", true}, {"ON", true},
		{"  true  ", true}, {"  YES\t", true},
		// falsy
		{"0", false}, {"false", false}, {"False", false}, {"FALSE", false},
		{"f", false}, {"F", false},
		{"no", false}, {"No", false}, {"NO", false},
		{"n", false}, {"N", false},
		{"off", false}, {"Off", false}, {"OFF", false},
		{" false ", false}, {"\nno\n", false},
	}
	for _, tc := range cases {
		// Fallback opposite of expected so a parser that silently
		// returned fallback would surface as a wrong-direction failure.
		fallback := !tc.want
		got := parseLitLedgerBool("TEST_ENV", tc.raw, fallback)
		if got != tc.want {
			t.Errorf("parseLitLedgerBool(%q, fallback=%v) = %v, want %v", tc.raw, fallback, got, tc.want)
		}
	}
}

// TestParseLitLedgerBool_FallbackBehavior pins empty + unknown-input
// behaviour: empty returns fallback unconditionally; unknown returns
// fallback (after a one-shot stderr WARN that is not asserted here).
func TestParseLitLedgerBool_FallbackBehavior(t *testing.T) {
	t.Parallel()

	// Empty string returns fallback in both directions.
	if got := parseLitLedgerBool("TEST_ENV", "", true); got != true {
		t.Errorf("empty + fallback=true returned %v", got)
	}
	if got := parseLitLedgerBool("TEST_ENV", "", false); got != false {
		t.Errorf("empty + fallback=false returned %v", got)
	}

	// Unknown returns fallback in both directions.
	if got := parseLitLedgerBool("TEST_ENV_UNKNOWN_A", "definitely-not-a-bool", true); got != true {
		t.Errorf("unknown + fallback=true returned %v", got)
	}
	if got := parseLitLedgerBool("TEST_ENV_UNKNOWN_B", "still-not-a-bool", false); got != false {
		t.Errorf("unknown + fallback=false returned %v", got)
	}
}

// TestParseLitLedgerBool_ShellSliceParity closes the cross-language
// drift loophole flagged in PR-B1 review: until now both the Go canonical
// slices and the shell lib hard-coded the same alias list, but the
// equivalence was only enforced by reviewers reading two diffs. Any
// future PR that touched only one side would silently re-introduce the
// "shell skips collector / Go exports to nothing" regression.
//
// This test parses the bash array literals in
// scripts/lib/otel-bundled-env.sh and asserts byte-equal (including
// order) with litLedgerBoolTruthy / litLedgerBoolFalsy. If the shell
// lib's array layout changes (renamed variable, different quoting style,
// continuation across lines in a way the regex can't match), the test
// fails fast with an actionable message pointing at the regex.
func TestParseLitLedgerBool_ShellSliceParity(t *testing.T) {
	t.Parallel()

	shellPath := repoFile(t, "scripts/lib/otel-bundled-env.sh")
	raw, err := os.ReadFile(shellPath)
	if err != nil {
		t.Fatalf("read shell lib %s: %v", shellPath, err)
	}

	gotTruthy := parseShellArray(t, raw, "__OTEL_BUNDLED_ENV_TRUTHY")
	gotFalsy := parseShellArray(t, raw, "__OTEL_BUNDLED_ENV_FALSY")

	if !reflect.DeepEqual(gotTruthy, litLedgerBoolTruthy) {
		t.Fatalf(
			"truthy slice drift between shell lib and Go parser:\n"+
				"  shell __OTEL_BUNDLED_ENV_TRUTHY = %q\n"+
				"  Go    litLedgerBoolTruthy       = %q\n"+
				"both files must expand together; see comments in %s",
			gotTruthy, litLedgerBoolTruthy, shellPath,
		)
	}
	if !reflect.DeepEqual(gotFalsy, litLedgerBoolFalsy) {
		t.Fatalf(
			"falsy slice drift between shell lib and Go parser:\n"+
				"  shell __OTEL_BUNDLED_ENV_FALSY = %q\n"+
				"  Go    litLedgerBoolFalsy       = %q\n"+
				"both files must expand together; see comments in %s",
			gotFalsy, litLedgerBoolFalsy, shellPath,
		)
	}
}

// repoFile resolves a repo-relative path by walking up from this test
// file's directory (internal/observability) to the repo root. Using
// runtime.Caller keeps the test independent of the cwd `go test` was
// invoked from.
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("runtime.Caller failed; cannot resolve %s", rel)
	}
	// here = .../internal/observability/bool_env_parser_contract_test.go
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(here), "..", ".."))
	return filepath.Join(repoRoot, filepath.FromSlash(rel))
}

// parseShellArray extracts a bash array literal of the form
//
//	NAME=("a" "b" "c")
//
// or
//
//	NAME=(
//	  "a"
//	  "b"
//	)
//
// returning the elements in source order with quotes and surrounding
// whitespace stripped. The regex deliberately matches across newlines
// (`(?s)`) and accepts any non-`)` content inside the parens so a future
// reformat that splits the array across lines still parses.
func parseShellArray(t *testing.T, raw []byte, name string) []string {
	t.Helper()

	// (?s) so `.` spans newlines; capture group is everything between
	// the first `(` and the matching `)` on the array literal. We don't
	// support nested parens (bash arrays can't contain them as bare
	// tokens anyway).
	pattern := `(?s)` + regexp.QuoteMeta(name) + `=\(([^)]*)\)`
	re := regexp.MustCompile(pattern)
	m := re.FindSubmatch(raw)
	if m == nil {
		t.Fatalf(
			"shell lib format changed; update the regex: could not find "+
				"array literal %s=(...) in scripts/lib/otel-bundled-env.sh "+
				"using pattern %q",
			name, pattern,
		)
	}

	body := string(m[1])
	// Tokenize on whitespace; bash array entries are space-separated
	// and the file uses one-line-per-array today, but this also handles
	// the multi-line form.
	fields := strings.Fields(body)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		// Strip a single matched pair of surrounding double or single
		// quotes; leave bare tokens (e.g. `1`) untouched.
		f = strings.TrimSpace(f)
		if len(f) >= 2 {
			first, last := f[0], f[len(f)-1]
			if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
				f = f[1 : len(f)-1]
			}
		}
		if f == "" {
			continue
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		t.Fatalf(
			"shell lib format changed; update the regex: array %s "+
				"parsed to zero elements (body=%q)",
			name, body,
		)
	}
	return out
}

func sliceEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

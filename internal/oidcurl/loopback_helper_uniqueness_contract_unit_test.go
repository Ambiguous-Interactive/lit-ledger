package oidcurl_test

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestLoopbackHelperContract_DetectsSyntheticViolation drives the shared
// loopbackHelperViolations matcher on synthetic in-memory sources: a
// top-level isLoopbackOIDCHost declaration (must flag), a same-named
// method with a receiver (must NOT flag), and a file inside the
// oidcurl package directory (must NOT flag). The main contract test
// only sees the live tree which, after this refactor, carries no
// re-introductions — so without this synthetic check the matcher could
// regress to a no-op without any visible failure.
func TestLoopbackHelperContract_DetectsSyntheticViolation(t *testing.T) {
	t.Parallel()

	const oidcurlDir = "/repo/internal/oidcurl"

	src := `package other

func isLoopbackOIDCHost(host string) bool {
	_ = host
	return false
}
`

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "synth.go", src, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	got := loopbackHelperViolations(fset, file, "/repo/internal/config/synth.go", oidcurlDir)
	if len(got) != 1 {
		t.Fatalf("violations = %d (%v), want exactly 1 (top-level isLoopbackOIDCHost outside oidcurl)", len(got), got)
	}
	if !strings.Contains(got[0], "synth.go") {
		t.Fatalf("violation = %q, want mention of the synthetic source position", got[0])
	}

	// Belt-and-braces: methods (with receivers) MUST NOT trigger the
	// matcher; the contract only forbids the top-level helper-by-name.
	srcMethod := `package other

type x struct{}

func (x) isLoopbackOIDCHost(host string) bool {
	_ = host
	return false
}
`
	mfile, err := parser.ParseFile(fset, "method.go", srcMethod, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(method): %v", err)
	}
	if got := loopbackHelperViolations(fset, mfile, "/repo/internal/config/method.go", oidcurlDir); len(got) != 0 {
		t.Fatalf("matcher must skip methods, but flagged %v", got)
	}

	// The canonical oidcurl package itself is exempt by path prefix even
	// if it (hypothetically) declared the helper-by-name.
	if got := loopbackHelperViolations(fset, file, oidcurlDir+"/synth.go", oidcurlDir); len(got) != 0 {
		t.Fatalf("matcher must exempt files inside oidcurl, but flagged %v", got)
	}
	if got := loopbackHelperViolations(fset, file, "/repo/internal/oidcurl_extras/synth.go", oidcurlDir); len(got) != 1 {
		t.Fatalf("matcher must not exempt sibling oidcurl_extras directory, got %d violations (%v), want 1", len(got), got)
	}
}

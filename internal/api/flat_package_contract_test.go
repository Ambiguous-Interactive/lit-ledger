package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInternalAPIHasNoSubpackages pins the flat-package invariant of
// internal/api: parsePackagesByFileName only scans the top-level
// directory, so every anti-pattern contract test in this package
// (validation_error_detail_contract_test.go, etc.) silently stops
// covering a handler the moment it moves into a subpackage such as
// internal/api/v2/. Instead of teaching every scanner to recurse, we
// make the invariant loud: if any entry in this directory is itself a
// directory containing Go files, fail.
//
// If a future refactor legitimately introduces a subpackage, update the
// scanners at the same time — either make them recursive or add a new
// sibling test per subpackage — and then remove this test with a note
// in the commit message.
func TestInternalAPIHasNoSubpackages(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir(.): %v", err)
	}

	var offenders []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		// Skip dot-directories (e.g. .git fragments accidentally nested),
		// underscore-prefixed directories (Go's build system ignores these
		// the same way it ignores dot-prefixed ones), and the conventional
		// testdata/ sibling Go ignores.
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" {
			continue
		}

		sub, err := os.ReadDir(filepath.Join(".", name))
		if err != nil {
			t.Fatalf("ReadDir(%q): %v", name, err)
		}
		for _, subEntry := range sub {
			if subEntry.IsDir() {
				continue
			}
			if strings.HasSuffix(subEntry.Name(), ".go") {
				offenders = append(offenders, filepath.Join(name, subEntry.Name()))
			}
		}
	}

	if len(offenders) > 0 {
		t.Fatalf(
			"internal/api must stay a flat package — found Go source in subdirectories:\n%s\n"+
				"Update the AST contract scanners (parsePackagesByFileName) or remove this test "+
				"deliberately if subpackages are now intentional.",
			strings.Join(offenders, "\n"),
		)
	}
}

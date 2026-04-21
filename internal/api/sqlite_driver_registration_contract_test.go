package api

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/testutil"
)

// TestSQLiteDriverRegistrationCentralized enforces that only internal/db/db.go
// may import modernc.org/sqlite. Any import (blank, named, or default) triggers
// driver registration via init(); centralizing it prevents init-order bugs.
//
// Complementary shell enforcement: scripts/sqlite-driver-registration-contract.test.sh
// (pre-commit Step 3i).
func TestSQLiteDriverRegistrationCentralized(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}

	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	const allowedFile = "internal/db/db.go"

	files := testutil.WalkGoSourceFiles(t, []string{repoRoot}, testutil.WalkOptions{
		IncludeTests: true,
	})

	var violations []string
	foundCanonical := false

	for _, path := range files {
		fset := token.NewFileSet()
		fileAST, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Errorf("parser.ParseFile(%q): %v", path, parseErr)
			continue
		}

		rel := filepath.ToSlash(mustRel(repoRoot, path))
		for _, imp := range fileAST.Imports {
			if imp.Path == nil || imp.Path.Value != `"modernc.org/sqlite"` {
				continue
			}
			if rel == allowedFile {
				foundCanonical = true
				continue
			}
			pos := fset.Position(imp.Pos())
			violations = append(violations, pos.String()+": import of modernc.org/sqlite is only allowed in "+allowedFile)
		}
	}

	if !foundCanonical {
		t.Fatalf("missing centralized SQLite driver registration in %s", allowedFile)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"SQLite driver registration contract violations:\n%s\n\nFix: remove the import and use db.NewDB() or the appropriate test helper instead",
			strings.Join(violations, "\n"),
		)
	}
}

func mustRel(base, target string) string {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		panic("filepath.Rel(" + base + ", " + target + "): " + err.Error())
	}
	return rel
}

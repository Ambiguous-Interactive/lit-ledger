package api

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// TestSQLiteDriverRegistrationCentralized enforces that only internal/db/db.go
// may import modernc.org/sqlite. Any import (blank, named, or default) triggers
// driver registration via init(); centralizing it prevents init-order bugs.
//
// Complementary shell enforcement: scripts/sqlite-driver-registration-contract.test.sh
// (pre-commit Step 3i).
func TestSQLiteDriverRegistrationCentralized(t *testing.T) {
	t.Parallel()

	assertDriverImportCentralized(t, `"modernc.org/sqlite"`)
}

// TestPgxDriverRegistrationCentralized mirrors the SQLite contract for the
// pgx Postgres driver. Pinning every flavor of pgx/v5/stdlib import to
// internal/db/db.go keeps the database/sql driver-registration surface
// small and predictable across the codebase.
func TestPgxDriverRegistrationCentralized(t *testing.T) {
	t.Parallel()

	assertDriverImportCentralized(t, `"github.com/jackc/pgx/v5/stdlib"`)
}

// assertDriverImportCentralized walks the repo and fails the test if
// importPath is imported anywhere other than internal/db/db.go. importPath
// is the quoted form as it appears in source (e.g. `"modernc.org/sqlite"`).
func assertDriverImportCentralized(t *testing.T, importPath string) {
	t.Helper()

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
			if imp.Path == nil || imp.Path.Value != importPath {
				continue
			}
			if rel == allowedFile {
				foundCanonical = true
				continue
			}
			pos := fset.Position(imp.Pos())
			violations = append(violations, pos.String()+": import of "+importPath+" is only allowed in "+allowedFile)
		}
	}

	if !foundCanonical {
		t.Fatalf("missing centralized driver registration for %s in %s", importPath, allowedFile)
	}

	if len(violations) > 0 {
		sort.Strings(violations)
		t.Fatalf(
			"driver registration contract violations for %s:\n%s\n\nFix: remove the import and use db.NewDB()/db.NewDBWithDialect() or the appropriate test helper instead",
			importPath,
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

package db

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// TestMigrationNamesInSyncWithFS parses internal/db/migrate_test.go and
// for any []string composite literal whose first element matches a known
// "first migration" anchor (the SQLite or Postgres baseline), asserts the
// slice equals the live migrationFS listing for the corresponding
// directory.
//
// After phase 8 the test file derives those slices at runtime, so this
// contract will most often find no anchor slices at all — that is the
// desired steady state. The check exists to prevent a future author
// from re-introducing the hardcoded-list pattern (which silently rots
// when a new migration ships without a test edit).
//
// AST-based per rule 17.
func TestMigrationNamesInSyncWithFS(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	testFile := filepath.Join(filepath.Dir(thisFile), "migrate_test.go")

	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, testFile, nil, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile(%q): %v", testFile, err)
	}

	wantSQLite, err := migrationNames(migrationFS, "migrations")
	if err != nil {
		t.Fatalf("migrationNames(sqlite): %v", err)
	}
	wantPostgres, err := migrationNames(migrationFS, "migrations/postgres")
	if err != nil {
		t.Fatalf("migrationNames(postgres): %v", err)
	}

	violations := migrationNameSliceViolations(fset, node, wantSQLite, wantPostgres)
	if len(violations) > 0 {
		t.Fatalf("migrate_test.go migration name slices must stay in sync with the embedded FS:\n%s", strings.Join(violations, "\n"))
	}
}

// migrationNameSliceViolations walks file and flags any []string
// composite literal whose first element matches the known SQLite or
// Postgres baseline anchor but whose remaining elements diverge from
// the corresponding want* list. The matcher is package-internal but
// exported to the package-level test scope so the companion unit test
// in migration_names_test_in_sync_contract_unit_test.go can drive it on
// synthetic sources without having to read the live migrate_test.go.
func migrationNameSliceViolations(fset *token.FileSet, file *ast.File, wantSQLite, wantPostgres []string) []string {
	const (
		sqliteAnchor   = "001_initial_schema.sql"
		postgresAnchor = "027_postgres_schema_baseline.sql"
	)

	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		arr, ok := cl.Type.(*ast.ArrayType)
		if !ok {
			return true
		}
		elt, ok := arr.Elt.(*ast.Ident)
		if !ok || elt.Name != "string" {
			return true
		}
		if len(cl.Elts) == 0 {
			return true
		}
		first, ok := basicStringValue(cl.Elts[0])
		if !ok {
			return true
		}
		var dir string
		var want []string
		switch first {
		case sqliteAnchor:
			dir = "migrations"
			want = wantSQLite
		case postgresAnchor:
			dir = "migrations/postgres"
			want = wantPostgres
		default:
			return true
		}

		got := make([]string, 0, len(cl.Elts))
		for _, e := range cl.Elts {
			v, ok := basicStringValue(e)
			if !ok {
				violations = append(violations, fset.Position(e.Pos()).String()+": non-literal element in migration name slice")
				// One diagnostic per malformed slice is sufficient — terminate the element loop.
				return true
			}
			got = append(got, v)
		}
		if !equalStrings(got, want) {
			violations = append(violations,
				fset.Position(cl.Pos()).String()+": hardcoded migration name slice diverges from migrationFS(\""+dir+"\")"+
					"; consider deriving via migrationNames(migrationFS, \""+dir+"\") instead",
			)
		}
		return true
	})
	return violations
}

func basicStringValue(expr ast.Expr) (string, bool) {
	bl, ok := expr.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return "", false
	}
	unq, err := strconv.Unquote(bl.Value)
	if err != nil {
		return "", false
	}
	return unq, true
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

package db

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestMigrationNamesInSyncContract_DetectsSyntheticViolation feeds a
// synthetic Go source through migrationNameSliceViolations and confirms
// the matcher flags an anchored []string literal whose remaining
// elements diverge from a fake "live" want list. The companion
// contract test (TestMigrationNamesInSyncWithFS) only sees migrate_test.go
// which, after phase 8, no longer carries any anchored slices — so
// without this synthetic case the matcher could regress to a no-op
// without any visible failure.
func TestMigrationNamesInSyncContract_DetectsSyntheticViolation(t *testing.T) {
	t.Parallel()

	src := `package db

var sqliteSlice = []string{
	"001_initial_schema.sql",
	"002_seed_categories.sql",
}
`

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "synth.go", src, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	// The synthetic slice claims [001, 002]; the "live" want list says
	// [001, 002, 003], so the matcher must report a divergence.
	wantSQLite := []string{
		"001_initial_schema.sql",
		"002_seed_categories.sql",
		"003_backup_history.sql",
	}
	wantPostgres := []string{"027_postgres_schema_baseline.sql"}

	got := migrationNameSliceViolations(fset, file, wantSQLite, wantPostgres)
	if len(got) != 1 {
		t.Fatalf("violations = %d (%v), want exactly 1 (anchored slice diverges from FS)", len(got), got)
	}
	if !strings.Contains(got[0], "migrations") {
		t.Fatalf("violation = %q, want mention of migrations directory", got[0])
	}
	if !strings.Contains(got[0], "diverges from migrationFS") {
		t.Fatalf("violation = %q, want diagnostic mentioning divergence from migrationFS", got[0])
	}
}

// TestMigrationNamesInSyncContract_DoesNotFlagUnanchoredSlice confirms
// the matcher's per-decl filter — slices whose first element is NOT
// one of the anchor migration filenames must be ignored entirely.
// Without this guard, every []string{"foo", "bar"} literal in
// migrate_test.go would be checked against the FS and flood the test
// with false positives.
func TestMigrationNamesInSyncContract_DoesNotFlagUnanchoredSlice(t *testing.T) {
	t.Parallel()

	src := `package db

var unrelated = []string{
	"foo.sql",
	"bar.sql",
}
`

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "synth.go", src, parser.AllErrors)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	wantSQLite := []string{"001_initial_schema.sql", "002_seed_categories.sql"}
	wantPostgres := []string{"027_postgres_schema_baseline.sql"}

	got := migrationNameSliceViolations(fset, file, wantSQLite, wantPostgres)
	if len(got) != 0 {
		t.Fatalf("violations = %v, want 0 (slice missing 001_initial_schema.sql anchor must be ignored)", got)
	}
}

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeFixture writes a single .go fixture into dir and returns dir.
func writeFixtureDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("writing fixture %q: %v", name, err)
		}
	}
	return dir
}

func TestDiscoverContractTestsOrdering(t *testing.T) {
	dir := writeFixtureDir(t, map[string]string{
		"a_test.go": `package db
import "testing"
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}
func TestZebraRepositoryContract(t *testing.T) { runRepositoryContract(t, "z", nil) }
func TestAlphaRepositoryContract(t *testing.T) { runRepositoryContract(t, "a", nil) }
`,
		"migrate_test.go": `package db
import "testing"

//ci:postgres-contract
func TestPostgresMigrationUpWithDSN(t *testing.T) { _ = t }
`,
	})

	got, err := discoverContractTests(dir)
	if err != nil {
		t.Fatalf("discoverContractTests returned error: %v", err)
	}
	want := []string{
		"TestPostgresMigrationUpWithDSN", // Set B first
		"TestAlphaRepositoryContract",    // Set A sorted
		"TestZebraRepositoryContract",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ordering mismatch\n got: %v\nwant: %v", got, want)
	}
}

func TestDiscoverContractTestsSkipsNonTestFuncsAndMethods(t *testing.T) {
	dir := writeFixtureDir(t, map[string]string{
		"a_test.go": `package db
import "testing"
type harness struct{}
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}
// Method receiver: must NOT be treated as a top-level test.
func (h harness) TestNotReal(t *testing.T) { runRepositoryContract(t, "x", nil) }
// Wrong signature: extra param, must be skipped.
func TestWrongSig(t *testing.T, extra int) { runRepositoryContract(t, "x", nil) }
// Helper that calls the helper but is not a Test func.
func helperCalls(t *testing.T) { runRepositoryContract(t, "x", nil) }
func TestRealRepositoryContract(t *testing.T) { runRepositoryContract(t, "r", nil) }
`,
	})
	got, err := discoverContractTests(dir)
	if err != nil {
		t.Fatalf("discoverContractTests returned error: %v", err)
	}
	want := []string{"TestRealRepositoryContract"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected only the real test func\n got: %v\nwant: %v", got, want)
	}
}

func TestDiscoverContractTestsSkipsGenericTestFuncs(t *testing.T) {
	// A generic test function (`func TestX[T any](t *testing.T)`) is never
	// run as a test by `go test`, so it must not be named in the regex.
	dir := writeFixtureDir(t, map[string]string{
		"a_test.go": `package db
import "testing"
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}
func TestGenericRepositoryContract[T any](t *testing.T) { runRepositoryContract(t, "g", nil) }
func TestRealRepositoryContract(t *testing.T) { runRepositoryContract(t, "r", nil) }
`,
	})
	got, err := discoverContractTests(dir)
	if err != nil {
		t.Fatalf("discoverContractTests returned error: %v", err)
	}
	want := []string{"TestRealRepositoryContract"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("generic test func must be excluded\n got: %v\nwant: %v", got, want)
	}
}

func TestDiscoverContractTestsRespectsCIBuildConstraints(t *testing.T) {
	// Build-constraint evaluation is pinned to the FIXED CI context
	// (GOOS=linux, GOARCH=amd64, -tags fts5), not the host the generator
	// runs on, so generation is byte-identical across developer platforms.
	// These fixtures prove: a `//go:build linux` contract test IS included
	// regardless of host OS; `//go:build fts5` IS included; a `//go:build
	// ignore` (and a not-active tag) contract test is EXCLUDED; and a
	// `//go:build windows` (a non-CI GOOS) test is EXCLUDED.
	dir := writeFixtureDir(t, map[string]string{
		// Untagged file holds the helper and one always-included caller so
		// the discovered set is never empty even if every tagged file were
		// (incorrectly) excluded.
		"base_test.go": `package db
import "testing"
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}
func TestBaseRepositoryContract(t *testing.T) { runRepositoryContract(t, "base", nil) }
`,
		"linux_test.go": `//go:build linux

package db
import "testing"
func TestLinuxRepositoryContract(t *testing.T) { runRepositoryContract(t, "linux", nil) }
`,
		"fts5_test.go": `//go:build fts5

package db
import "testing"
func TestFTS5RepositoryContract(t *testing.T) { runRepositoryContract(t, "fts5", nil) }
`,
		"windows_test.go": `//go:build windows

package db
import "testing"
func TestWindowsRepositoryContract(t *testing.T) { runRepositoryContract(t, "win", nil) }
`,
		"ignore_test.go": `//go:build ignore

package db
import "testing"
func TestIgnoredRepositoryContract(t *testing.T) { runRepositoryContract(t, "ign", nil) }
`,
		"absenttag_test.go": `//go:build sqlite_omit_load_extension

package db
import "testing"
func TestAbsentTagRepositoryContract(t *testing.T) { runRepositoryContract(t, "abs", nil) }
`,
	})
	got, err := discoverContractTests(dir)
	if err != nil {
		t.Fatalf("discoverContractTests returned error: %v", err)
	}
	want := []string{
		"TestBaseRepositoryContract",
		"TestFTS5RepositoryContract",
		"TestLinuxRepositoryContract",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CI build-constraint filtering mismatch\n got: %v\nwant: %v", got, want)
	}
}

func TestDiscoverContractTestsMarkerMustBeOwnLine(t *testing.T) {
	dir := writeFixtureDir(t, map[string]string{
		"a_test.go": `package db
import "testing"
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}
// This prose mentions //ci:postgres-contract inline and must NOT opt in.
func TestProseMention(t *testing.T) { _ = t }
func TestRealRepositoryContract(t *testing.T) { runRepositoryContract(t, "r", nil) }
`,
	})
	got, err := discoverContractTests(dir)
	if err != nil {
		t.Fatalf("discoverContractTests returned error: %v", err)
	}
	want := []string{"TestRealRepositoryContract"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inline prose marker must not opt a test in\n got: %v\nwant: %v", got, want)
	}
}

func TestDiscoverContractTestsSkipsExternalTestPackage(t *testing.T) {
	dir := writeFixtureDir(t, map[string]string{
		"db_test.go": `package db_test
import "testing"
// A black-box test in db_test cannot call the unexported helper; it must
// be skipped, not error.
func TestBlackBox(t *testing.T) { _ = t }
`,
		"a_test.go": `package db
import "testing"
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}
func TestRealRepositoryContract(t *testing.T) { runRepositoryContract(t, "r", nil) }
`,
	})
	got, err := discoverContractTests(dir)
	if err != nil {
		t.Fatalf("discoverContractTests returned error: %v", err)
	}
	want := []string{"TestRealRepositoryContract"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("external test package must be skipped\n got: %v\nwant: %v", got, want)
	}
}

func TestDiscoverContractTestsSelectorCallNotMatched(t *testing.T) {
	// A call to other.runRepositoryContract(...) (a SelectorExpr) must NOT
	// count — only a bare-ident package-local call does.
	dir := writeFixtureDir(t, map[string]string{
		"a_test.go": `package db
import "testing"
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}
var other struct{ runRepositoryContract func(t *testing.T) }
func TestSelectorCall(t *testing.T) { other.runRepositoryContract(t) }
func TestRealRepositoryContract(t *testing.T) { runRepositoryContract(t, "r", nil) }
`,
	})
	got, err := discoverContractTests(dir)
	if err != nil {
		t.Fatalf("discoverContractTests returned error: %v", err)
	}
	want := []string{"TestRealRepositoryContract"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selector call must not count as a helper call\n got: %v\nwant: %v", got, want)
	}
}

func TestDiscoverContractTestsMarkerNotInOrderIsError(t *testing.T) {
	dir := writeFixtureDir(t, map[string]string{
		"a_test.go": `package db
import "testing"

//ci:postgres-contract
func TestUnlistedMarkerTest(t *testing.T) { _ = t }
`,
	})
	_, err := discoverContractTests(dir)
	if err == nil {
		t.Fatal("expected error for a marker test not in setBOrder, got nil")
	}
	if !strings.Contains(err.Error(), "setBOrder") {
		t.Fatalf("expected setBOrder remediation hint, got: %v", err)
	}
}

func TestDiscoverContractTestsDedupesBothSets(t *testing.T) {
	// A test that is BOTH a marker (Set B) and a helper caller (Set A) is
	// emitted once, in its Set B position.
	dir := writeFixtureDir(t, map[string]string{
		"a_test.go": `package db
import "testing"
func runRepositoryContract(t *testing.T, slug string, f func(t *testing.T, d *DB)) {}

//ci:postgres-contract
func TestPostgresMigrationUpWithDSN(t *testing.T) { runRepositoryContract(t, "x", nil) }
func TestAlphaRepositoryContract(t *testing.T) { runRepositoryContract(t, "a", nil) }
`,
	})
	got, err := discoverContractTests(dir)
	if err != nil {
		t.Fatalf("discoverContractTests returned error: %v", err)
	}
	want := []string{"TestPostgresMigrationUpWithDSN", "TestAlphaRepositoryContract"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dedup mismatch\n got: %v\nwant: %v", got, want)
	}
}

func TestDiscoverContractTestsEmptyDirIsError(t *testing.T) {
	dir := t.TempDir()
	if _, err := discoverContractTests(dir); err == nil {
		t.Fatal("expected error for a directory with no db test files, got nil")
	}
}

// TestDiscoverContractTestsAgainstRealPackage exercises the generator
// against the live internal/db package so a refactor that moves the
// helper or marker is caught by `go test ./cmd/...`.
func TestDiscoverContractTestsAgainstRealPackage(t *testing.T) {
	got, err := discoverContractTests(filepath.Join("..", "..", "internal", "db"))
	if err != nil {
		t.Fatalf("discoverContractTests on internal/db returned error: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("expected a non-empty contract set for internal/db")
	}
	if got[0] != "TestPostgresMigrationUpWithDSN" {
		t.Fatalf("Set B anchor must be first, got %q", got[0])
	}
	// The account-erasure test must be discovered (it routes through the
	// helper) — a regression here is exactly the drift that motivated this.
	if !contains(got, "TestPurgeAndTombstoneAccountContract") {
		t.Fatalf("expected TestPurgeAndTombstoneAccountContract in discovered set: %v", got)
	}
}

func contains(s []string, want string) bool {
	for _, v := range s {
		if v == want {
			return true
		}
	}
	return false
}

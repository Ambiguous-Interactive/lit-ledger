package testutil_test

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// buildSampleTree creates a deterministic fixture repo with a mix of
// Go, test, SQL, frontend, and skip-list content so every WalkOptions
// branch has data to exercise.
func buildSampleTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	files := []string{
		"cmd/app/main.go",
		"cmd/app/main_test.go",
		"internal/foo/foo.go",
		"internal/foo/foo_test.go",
		"internal/foo/queries.sql",
		"vendor/github.com/x/y/y.go",
		"node_modules/pkg/index.go",
		"web/src/index.go",
		"testdata/fixture.go",
		"bin/tool.go",
		"dist/build.go",
		".cache/tmp.go",
		"build/out.go",
		"out/gen.go",
		".git/hooks/x.go",
		".github/workflows/w.go",
		".llm/context.go",
		"internal/bar/.hidden/h.go",
		"internal/bar/bar.go",
	}
	for _, rel := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %q: %v", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte("package p\n"), 0o644); err != nil {
			t.Fatalf("write %q: %v", full, err)
		}
	}
	return root
}

func toSlashRel(t *testing.T, root string, paths []string) []string {
	t.Helper()
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			t.Fatalf("filepath.Rel(%q, %q): %v", root, p, err)
		}
		out = append(out, filepath.ToSlash(rel))
	}
	sort.Strings(out)
	return out
}

func TestWalkGoSourceFilesFindsGoFiles(t *testing.T) {
	t.Parallel()

	t.Run("default_excludes_tests", func(t *testing.T) {
		t.Parallel()
		root := buildSampleTree(t)

		got := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{})
		want := []string{
			"cmd/app/main.go",
			"internal/bar/bar.go",
			"internal/foo/foo.go",
		}
		if !reflect.DeepEqual(toSlashRel(t, root, got), want) {
			t.Fatalf("WalkGoSourceFiles: got %v, want %v", toSlashRel(t, root, got), want)
		}
	})

	t.Run("include_tests_keeps_test_files", func(t *testing.T) {
		t.Parallel()
		root := buildSampleTree(t)

		got := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
			IncludeTests: true,
		})
		want := []string{
			"cmd/app/main.go",
			"cmd/app/main_test.go",
			"internal/bar/bar.go",
			"internal/foo/foo.go",
			"internal/foo/foo_test.go",
		}
		if !reflect.DeepEqual(toSlashRel(t, root, got), want) {
			t.Fatalf("WalkGoSourceFiles(IncludeTests): got %v, want %v", toSlashRel(t, root, got), want)
		}
	})
}

func TestWalkGoSourceFilesSkipsCanonicalAndDotfileDirs(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)

	got := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
		IncludeTests: true,
	})
	forbidden := []string{
		"vendor/",
		"node_modules/",
		"web/",
		"testdata/",
		"bin/",
		"dist/",
		".cache/",
		"build/",
		"out/",
		".git/",
		".github/",
		".llm/",
		".hidden/",
	}
	rel := toSlashRel(t, root, got)
	for _, r := range rel {
		for _, bad := range forbidden {
			if strings.Contains("/"+r, "/"+bad) {
				t.Errorf("WalkGoSourceFiles returned %q which is under forbidden dir %q", r, bad)
			}
		}
	}
}

func TestWalkGoSourceFilesAbsentRootTolerated(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)
	missing := filepath.Join(root, "does-not-exist")

	got := testutil.WalkGoSourceFiles(t, []string{root, missing}, testutil.WalkOptions{})
	if len(got) == 0 {
		t.Fatal("WalkGoSourceFiles: expected results from real root even when sibling root is absent")
	}
}

func TestWalkGoSourceFilesTestToggle(t *testing.T) {
	t.Parallel()

	t.Run("default_drops_test_files", func(t *testing.T) {
		t.Parallel()
		root := buildSampleTree(t)

		got := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{})
		rel := toSlashRel(t, root, got)
		for _, r := range rel {
			if strings.HasSuffix(r, "_test.go") {
				t.Errorf("WalkGoSourceFiles(default) returned test file %q", r)
			}
		}
		wantAtLeast := []string{
			"cmd/app/main.go",
			"internal/bar/bar.go",
			"internal/foo/foo.go",
		}
		for _, w := range wantAtLeast {
			found := false
			for _, r := range rel {
				if r == w {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("WalkGoSourceFiles(default) missing expected production file %q", w)
			}
		}
	})

	t.Run("include_tests_true_returns_test_files", func(t *testing.T) {
		t.Parallel()
		root := buildSampleTree(t)

		got := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{IncludeTests: true})
		rel := toSlashRel(t, root, got)
		foundTest := false
		for _, r := range rel {
			if strings.HasSuffix(r, "_test.go") {
				foundTest = true
				break
			}
		}
		if !foundTest {
			t.Errorf("WalkGoSourceFiles(IncludeTests=true) returned no test files: %v", rel)
		}
	})
}

func TestWalkGoSourceFilesExtraSkipDirs(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)

	got := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
		ExtraSkipDirs: []string{"foo", "", "bar"},
	})
	rel := toSlashRel(t, root, got)
	for _, r := range rel {
		if strings.HasPrefix(r, "internal/foo/") || strings.HasPrefix(r, "internal/bar/") {
			t.Errorf("WalkGoSourceFiles(ExtraSkipDirs=foo,bar) returned %q", r)
		}
	}
	// cmd/ is untouched: at least one cmd/ entry must survive the skip.
	if len(rel) == 0 {
		t.Fatal("WalkGoSourceFiles(ExtraSkipDirs=foo,bar) returned empty result; expected cmd/ entries")
	}
	foundCmd := false
	for _, r := range rel {
		if strings.HasPrefix(r, "cmd/") {
			foundCmd = true
			break
		}
	}
	if !foundCmd {
		t.Errorf("WalkGoSourceFiles(ExtraSkipDirs=foo,bar) produced no cmd/ entries: %v", rel)
	}
}

func TestWalkGoSourceFilesSortedAndDeduplicated(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)

	overlapping := []string{root, filepath.Join(root, "internal"), root}
	got := testutil.WalkGoSourceFiles(t, overlapping, testutil.WalkOptions{})

	// Sorted.
	if !sort.StringsAreSorted(got) {
		t.Errorf("WalkGoSourceFiles returned unsorted slice: %v", got)
	}
	// De-duplicated.
	seen := make(map[string]struct{}, len(got))
	for _, p := range got {
		if _, dup := seen[p]; dup {
			t.Errorf("WalkGoSourceFiles returned duplicate path %q", p)
		}
		seen[p] = struct{}{}
	}
}

func TestWalkGoSourceFilesExtensionsFilter(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)

	got := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
		Extensions: []string{".sql"},
	})
	rel := toSlashRel(t, root, got)
	want := []string{"internal/foo/queries.sql"}
	if !reflect.DeepEqual(rel, want) {
		t.Fatalf("WalkGoSourceFiles(.sql): got %v, want %v", rel, want)
	}

	got = testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
		Extensions: []string{".go", ".sql"},
	})
	rel = toSlashRel(t, root, got)
	wantMulti := []string{
		"cmd/app/main.go",
		"internal/bar/bar.go",
		"internal/foo/foo.go",
		"internal/foo/queries.sql",
	}
	if !reflect.DeepEqual(rel, wantMulti) {
		t.Fatalf("WalkGoSourceFiles(.go,.sql): got %v, want %v", rel, wantMulti)
	}
}

func TestWalkGoSourceFilesExtensionsNormalized(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)

	got := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
		Extensions: []string{"go"},
	})
	rel := toSlashRel(t, root, got)
	want := []string{
		"cmd/app/main.go",
		"internal/bar/bar.go",
		"internal/foo/foo.go",
	}
	if !reflect.DeepEqual(rel, want) {
		t.Fatalf("WalkGoSourceFiles(Extensions=\"go\"): got %v, want %v", rel, want)
	}
}

func TestWalkGoSourceFilesRootIsFile(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)
	target := filepath.Join(root, "internal", "foo", "foo.go")

	got := testutil.WalkGoSourceFiles(t, []string{target}, testutil.WalkOptions{})
	if len(got) != 1 || got[0] != target {
		t.Fatalf("WalkGoSourceFiles(file-root): got %v, want [%q]", got, target)
	}

	miss := testutil.WalkGoSourceFiles(t, []string{target}, testutil.WalkOptions{
		Extensions: []string{".sql"},
	})
	if len(miss) != 0 {
		t.Fatalf("WalkGoSourceFiles(file-root, .sql): got %v, want empty", miss)
	}
}

func TestWalkGoSourceFilesRootIsTestFile(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)
	target := filepath.Join(root, "internal", "foo", "foo_test.go")

	excluded := testutil.WalkGoSourceFiles(t, []string{target}, testutil.WalkOptions{})
	if len(excluded) != 0 {
		t.Fatalf("WalkGoSourceFiles(test-file-root, IncludeTests=false): got %v, want empty", excluded)
	}

	included := testutil.WalkGoSourceFiles(t, []string{target}, testutil.WalkOptions{
		IncludeTests: true,
	})
	if len(included) != 1 || included[0] != target {
		t.Fatalf("WalkGoSourceFiles(test-file-root, IncludeTests=true): got %v, want [%q]", included, target)
	}
}

func TestWalkGoSourceFilesExtensionsBareDotFallsBackToDefault(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)

	def := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{})
	bareDot := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
		Extensions: []string{"."},
	})
	if !reflect.DeepEqual(def, bareDot) {
		t.Fatalf("WalkGoSourceFiles(Extensions=[\".\"]) should fall back to default: got %v, want %v", bareDot, def)
	}
}

func TestWalkGoSourceFilesExtensionsDotEquivalentToBare(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)

	bare := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
		Extensions: []string{"go"},
	})
	dotted := testutil.WalkGoSourceFiles(t, []string{root}, testutil.WalkOptions{
		Extensions: []string{".go"},
	})
	if !reflect.DeepEqual(bare, dotted) {
		t.Fatalf("WalkGoSourceFiles: \"go\" vs \".go\" should be identical: bare=%v dotted=%v", bare, dotted)
	}
}

func TestWalkGoSourceFilesRootIsDotfile(t *testing.T) {
	t.Parallel()
	root := buildSampleTree(t)
	dotfileRoot := filepath.Join(root, ".llm")

	got := testutil.WalkGoSourceFiles(t, []string{dotfileRoot}, testutil.WalkOptions{})
	rel := toSlashRel(t, root, got)
	want := []string{".llm/context.go"}
	if !reflect.DeepEqual(rel, want) {
		t.Fatalf("WalkGoSourceFiles(dotfile-root): got %v, want %v", rel, want)
	}
}

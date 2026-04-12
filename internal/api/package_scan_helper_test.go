package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func parsePackagesByFileName(t *testing.T, dir string, includeFile func(name string) bool) (*token.FileSet, map[string]map[string]*ast.File) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	fset := token.NewFileSet()
	pkgs := map[string]map[string]*ast.File{}
	matchedFiles := []string{}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if !includeFile(name) {
			continue
		}

		matchedFiles = append(matchedFiles, name)
		path := filepath.Join(dir, name)
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf(
				"ParseFile(%q): %v (matched files before failure: %s)",
				path,
				err,
				strings.Join(matchedFiles, ", "),
			)
		}

		pkgName := file.Name.Name
		if pkgs[pkgName] == nil {
			pkgs[pkgName] = map[string]*ast.File{}
		}

		pkgs[pkgName][path] = file
	}

	if len(matchedFiles) == 0 {
		availableFiles := []string{}
		for _, entry := range entries {
			if !entry.IsDir() {
				availableFiles = append(availableFiles, entry.Name())
			}
		}

		t.Fatalf(
			"no files matched in %q; available files: %s",
			dir,
			strings.Join(availableFiles, ", "),
		)
	}

	if len(pkgs) == 0 {
		t.Fatalf("no packages parsed from %q; matched files: %s", dir, strings.Join(matchedFiles, ", "))
	}

	return fset, pkgs
}

func TestParsePackagesByFileNameFilterScenarios(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	files := map[string]string{
		"alpha.go":       "package sample\n\nfunc Alpha() {}\n",
		"beta_test.go":   "package sample\n\nfunc TestBeta() {}\n",
		"gamma.go":       "package sample\n\nfunc Gamma() {}\n",
		"README.txt":     "not go code\n",
		"ignored_test.c": "not go code\n",
	}

	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("WriteFile(%q): %v", path, err)
		}
	}

	tests := []struct {
		name     string
		include  func(name string) bool
		wantBase []string
	}{
		{
			name: "includes only non-test Go files",
			include: func(name string) bool {
				return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
			},
			wantBase: []string{"alpha.go", "gamma.go"},
		},
		{
			name: "includes only Go test files",
			include: func(name string) bool {
				return strings.HasSuffix(name, "_test.go")
			},
			wantBase: []string{"beta_test.go"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, pkgs := parsePackagesByFileName(t, dir, tc.include)

			gotBase := []string{}
			for _, pkgFiles := range pkgs {
				for path := range pkgFiles {
					gotBase = append(gotBase, filepath.Base(path))
				}
			}

			sort.Strings(gotBase)
			sort.Strings(tc.wantBase)

			if !reflect.DeepEqual(gotBase, tc.wantBase) {
				t.Fatalf("matched files = %v, want %v", gotBase, tc.wantBase)
			}
		})
	}
}

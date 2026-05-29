package main

import (
	"go/parser"
	"go/token"
	"testing"
)

// parseBuildCtxFixture parses a one-file source string with comments so
// the //go:build line is available to satisfiesCIBuildConstraints.
func parseBuildCtxFixture(t *testing.T, src string) bool {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "x_test.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parsing fixture: %v", err)
	}
	return satisfiesCIBuildConstraints(file)
}

func TestSatisfiesCIBuildConstraints(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{
			name: "no constraint is always included",
			src:  "package db\n",
			want: true,
		},
		{
			name: "linux is included (fixed CI GOOS, not host)",
			src:  "//go:build linux\n\npackage db\n",
			want: true,
		},
		{
			name: "fts5 is included (CI build tag)",
			src:  "//go:build fts5\n\npackage db\n",
			want: true,
		},
		{
			name: "cgo is included (postgres-migrations job inherits CGO_ENABLED=1)",
			src:  "//go:build cgo\n\npackage db\n",
			want: true,
		},
		{
			name: "!cgo is excluded (cgo IS enabled in the CI job)",
			src:  "//go:build !cgo\n\npackage db\n",
			want: false,
		},
		{
			name: "linux && cgo && fts5 is included",
			src:  "//go:build linux && cgo && fts5\n\npackage db\n",
			want: true,
		},
		{
			name: "amd64 is included (fixed CI GOARCH)",
			src:  "//go:build amd64\n\npackage db\n",
			want: true,
		},
		{
			name: "unix meta-tag is included (linux is unix)",
			src:  "//go:build unix\n\npackage db\n",
			want: true,
		},
		{
			name: "linux && fts5 is included",
			src:  "//go:build linux && fts5\n\npackage db\n",
			want: true,
		},
		{
			name: "windows is excluded (non-CI GOOS)",
			src:  "//go:build windows\n\npackage db\n",
			want: false,
		},
		{
			name: "darwin is excluded (non-CI GOOS)",
			src:  "//go:build darwin\n\npackage db\n",
			want: false,
		},
		{
			name: "ignore is excluded",
			src:  "//go:build ignore\n\npackage db\n",
			want: false,
		},
		{
			name: "unknown tag is excluded (fail-safe)",
			src:  "//go:build sqlite_omit_load_extension\n\npackage db\n",
			want: false,
		},
		{
			name: "negated windows is included on linux",
			src:  "//go:build !windows\n\npackage db\n",
			want: true,
		},
		{
			name: "linux && windows is excluded (impossible on the CI runner)",
			src:  "//go:build linux && windows\n\npackage db\n",
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseBuildCtxFixture(t, tc.src); got != tc.want {
				t.Fatalf("satisfiesCIBuildConstraints = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestSatisfiesCIBuildConstraintsOldFormPlusBuild covers the legacy
// `// +build` constraint form. No internal/db file uses it today (gofmt
// under Go 1.26 canonicalizes to //go:build), but a hand-edited or copied
// legacy file could appear, and Go's AND-of-all-lines semantics must be
// honored exactly — honoring only the first line would wrongly include a
// file CI does not compile, the silent divergence this generator prevents.
func TestSatisfiesCIBuildConstraintsOldFormPlusBuild(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{
			name: "single +build linux is included",
			src:  "// +build linux\n\npackage db\n",
			want: true,
		},
		{
			name: "single +build windows is excluded",
			src:  "// +build windows\n\npackage db\n",
			want: false,
		},
		{
			name: "comma within one +build line is AND (linux,windows -> excluded)",
			src:  "// +build linux,windows\n\npackage db\n",
			want: false,
		},
		{
			name: "space within one +build line is OR (linux windows -> linux satisfies)",
			src:  "// +build linux windows\n\npackage db\n",
			want: true,
		},
		{
			name: "two +build lines are AND-ed: both satisfiable -> included",
			src:  "// +build linux\n// +build amd64\n\npackage db\n",
			want: true,
		},
		{
			name: "two +build lines are AND-ed: second unsatisfiable -> excluded",
			src:  "// +build linux\n// +build windows\n\npackage db\n",
			want: false,
		},
		{
			name: "two +build lines are AND-ed: first unsatisfiable -> excluded (proves not first-only)",
			src:  "// +build windows\n// +build linux\n\npackage db\n",
			want: false,
		},
		{
			name: "three +build lines AND-ed: all satisfiable -> included",
			src:  "// +build linux\n// +build amd64\n// +build fts5\n\npackage db\n",
			want: true,
		},
		{
			name: "go:build wins over a contradictory +build line (legacy mixed file)",
			// A file gofmt has migrated keeps the old // +build line below the
			// new //go:build line; Go ignores the legacy line entirely.
			src:  "//go:build linux\n// +build windows\n\npackage db\n",
			want: true,
		},
		{
			name: "go:build wins: go:build excludes even if +build would include",
			src:  "//go:build windows\n// +build linux\n\npackage db\n",
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseBuildCtxFixture(t, tc.src); got != tc.want {
				t.Fatalf("satisfiesCIBuildConstraints = %v, want %v", got, tc.want)
			}
		})
	}
}

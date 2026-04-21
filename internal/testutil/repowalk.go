package testutil

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// canonicalSkipDirSet is the central set of directory basenames excluded
// from source-level contract walks. Build artifacts (bin, dist, build,
// out), dependency vendoring (vendor, node_modules), the frontend tree
// (web), test fixtures (testdata), and dev-time caches (.cache) all live
// here. Dotfile directories below the scan root are excluded by a
// separate rule in WalkGoSourceFiles so new tooling directories
// (.github, .llm, .claude, .devcontainer, …) are skipped automatically
// without editing this list.
var canonicalSkipDirSet = map[string]struct{}{
	"vendor":       {},
	"node_modules": {},
	"web":          {},
	"testdata":     {},
	"bin":          {},
	"dist":         {},
	".cache":       {},
	"build":        {},
	"out":          {},
}

// WalkOptions tunes WalkGoSourceFiles.
type WalkOptions struct {
	// IncludeTests keeps *_test.go files in the result when true. The
	// zero value drops them because most source-level contract tests
	// target production code.
	IncludeTests bool
	// ExtraSkipDirs augments the canonical skip list by basename. Empty
	// strings are ignored. Useful when a caller needs to exclude a
	// directory that does not belong in the canonical set.
	ExtraSkipDirs []string
	// Extensions restricts the returned files by suffix. Entries are
	// normalized so a leading dot is optional ("go" and ".go" both
	// match .go files). A nil or empty slice defaults to
	// []string{".go"} for backward compatibility with Go-only contract
	// walkers. Callers that want both Go and SQL pass []string{".go",
	// ".sql"}.
	Extensions []string
}

// WalkGoSourceFiles walks roots and returns the sorted, de-duplicated
// absolute paths of files matching opts.Extensions (default .go). The
// canonical directory skip list (vendor, node_modules, web, testdata,
// bin, dist, .cache, build, out) plus any dotfile-prefixed directory
// below the scan root is pruned. Missing roots are tolerated silently
// so callers can pass internal/ and cmd/ even from within a worktree
// that lacks one of them.
//
// A root that is itself a file (rather than a directory) is walked
// directly: if the base name matches Extensions it is emitted. A root
// whose base name starts with '.' is always walked — the dotfile-skip
// rule only prunes dotfile directories discovered below the scan root,
// so callers can scan e.g. ".llm/" explicitly when needed.
//
// Despite the name, Extensions is honored so non-Go contract tests
// (e.g. the editions-write walker that also scans .sql) can share the
// skip list without re-implementing the walk. Extension entries
// missing a leading '.' are normalized, so both "go" and ".go" work.
func WalkGoSourceFiles(tb testing.TB, roots []string, opts WalkOptions) []string {
	tb.Helper()

	extensions := normalizeExtensions(opts.Extensions)
	if len(extensions) == 0 {
		extensions = []string{".go"}
	}

	extraSkip := make(map[string]struct{}, len(opts.ExtraSkipDirs))
	for _, name := range opts.ExtraSkipDirs {
		if name == "" {
			continue
		}
		extraSkip[name] = struct{}{}
	}

	seen := make(map[string]struct{})
	for _, root := range roots {
		if root == "" {
			continue
		}
		absRoot, err := filepath.Abs(root)
		if err != nil {
			tb.Fatalf("filepath.Abs(%q): %v", root, err)
		}

		err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				// Missing root: skip the whole subtree without failing
				// the test — callers commonly pass optional roots.
				if path == absRoot {
					return filepath.SkipDir
				}
				return walkErr
			}
			if d.IsDir() {
				name := d.Name()
				if _, skip := canonicalSkipDirSet[name]; skip {
					return filepath.SkipDir
				}
				if _, skip := extraSkip[name]; skip {
					return filepath.SkipDir
				}
				if path != absRoot && strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !hasAnySuffix(d.Name(), extensions) {
				return nil
			}
			if !opts.IncludeTests && strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			seen[path] = struct{}{}
			return nil
		})
		if err != nil {
			tb.Fatalf("filepath.WalkDir(%q): %v", absRoot, err)
		}
	}

	out := make([]string, 0, len(seen))
	for path := range seen {
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

func hasAnySuffix(name string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// normalizeExtensions returns a copy of in with any entry missing a
// leading '.' prefixed with one. Empty entries are dropped so callers
// cannot accidentally enable "match every file" by passing "".
// Extensions entries equal to `.` (after normalization) are dropped
// because they match files ending in a literal '.' and are never what
// a caller meant. If every entry drops the caller sees the default
// behavior upstream (WalkGoSourceFiles falls back to []string{".go"}).
func normalizeExtensions(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, ext := range in {
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		if ext == "." {
			continue
		}
		out = append(out, ext)
	}
	return out
}

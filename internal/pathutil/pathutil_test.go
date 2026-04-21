package pathutil

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// printableSubtestName returns a stable, non-empty label for use as a
// t.Run subtest name. Go's testing package synthesises auto-names like
// "#00" for empty-string rows, and "/" / "." are valid but ambiguous in
// log output. Mapping them to explicit tokens keeps failure output
// diagnosable without affecting test semantics.
func printableSubtestName(in string) string {
	switch in {
	case "":
		return "<empty>"
	case ".":
		return "<dot>"
	case "/":
		return "<slash>"
	case `\\server\share\foo`:
		return "<unc>"
	}
	return in
}

// TestNormalizeKey exercises the public NormalizeKey API on the host GOOS.
// The returned key must always use forward slashes and, on case-insensitive
// filesystems (Windows / Darwin), lower-case. The test is fully
// data-driven — one oracle per row — with the expected string always
// using `/` so the same table passes on every host OS.
//
// wantKey is the expected result on case-SENSITIVE GOOSes. On
// case-INsensitive GOOSes the row passes when the output equals
// strings.ToLower(wantKey). Most rows have no upper-case letters so the
// two oracles coincide; the dedicated case-folding rows explicitly
// exercise the folding branch.
func TestNormalizeKey(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		in      string
		wantKey string
	}{
		{name: "already clean", in: "/foo/bar", wantKey: "/foo/bar"},
		{name: "trailing separator", in: "/foo/bar/", wantKey: "/foo/bar"},
		{name: "double separators", in: "/foo//bar", wantKey: "/foo/bar"},
		{name: "dot segment", in: "/foo/./bar", wantKey: "/foo/bar"},
		{name: "nested dot segments", in: "/foo/./bar/./baz", wantKey: "/foo/bar/baz"},
		{name: "multiple trailing separators", in: "/foo/bar///", wantKey: "/foo/bar"},
		{name: "root only", in: "/", wantKey: "/"},
		{name: "empty becomes dot", in: "", wantKey: "."},
		{name: "bare dot", in: ".", wantKey: "."},
		// Upper-case rows exercise the case-folding branch. On
		// case-sensitive GOOSes the oracle is preserved verbatim; on
		// Windows/Darwin the strings.ToLower adjustment applies.
		{name: "mixed case preserved or folded", in: "/Foo/Bar", wantKey: "/Foo/Bar"},
		{name: "mixed case with cleaning", in: "/Foo/./Bar/", wantKey: "/Foo/Bar"},
		// Windows drive paths: colon is a legal filename character on
		// Unix, so on Linux the input is returned verbatim. On Windows
		// the resulting key has backslashes post-Clean, which ToSlash
		// normalises back to `/`. Either way, with forward-slash input,
		// the expected key is stable across GOOSes.
		{name: "windows drive forward slash", in: "C:/foo/bar", wantKey: "C:/foo/bar"},
		{name: "windows drive mixed case", in: "C:/Foo/Bar", wantKey: "C:/Foo/Bar"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := NormalizeKey(tc.in)
			want := tc.wantKey
			if caseInsensitiveGOOS(runtime.GOOS) {
				want = strings.ToLower(want)
			}
			if got != want {
				// Diagnostics: print GOOS and the raw filepath.Clean
				// output so a Windows-only regression is trivial to
				// diagnose from CI logs.
				rawClean := filepath.Clean(tc.in)
				t.Fatalf("NormalizeKey(%q) = %q, want %q (GOOS=%s, filepath.Clean=%q)",
					tc.in, got, want, runtime.GOOS, rawClean)
			}
		})
	}

	// Windows-native inputs. These cannot live in the cross-platform
	// table above because filepath.Clean's Windows-specific path handling
	// (drive letters, UNC paths) only activates when GOOS=windows — on
	// Linux `filepath.Clean(\`C:\foo\bar\`)` returns the string verbatim,
	// which would fail the oracle. Gating at runtime keeps the GOOS check
	// explicit in the diagnostic output. The subtests are t.Parallel() so
	// they run alongside the cross-platform rows on Windows CI.
	if runtime.GOOS == "windows" {
		t.Run("windows drive path native", func(t *testing.T) {
			t.Parallel()
			got := NormalizeKey(`C:\Foo\Bar`)
			want := "c:/foo/bar" // Windows is case-insensitive: folded.
			if got != want {
				t.Fatalf("NormalizeKey(%q) = %q, want %q (GOOS=%s)",
					`C:\Foo\Bar`, got, want, runtime.GOOS)
			}
		})
		t.Run("windows unc path native", func(t *testing.T) {
			t.Parallel()
			got := NormalizeKey(`\\server\share\Foo`)
			want := "//server/share/foo"
			if got != want {
				t.Fatalf("NormalizeKey(%q) = %q, want %q (GOOS=%s)",
					`\\server\share\Foo`, got, want, runtime.GOOS)
			}
		})
		t.Run("windows unc path lowercase input", func(t *testing.T) {
			t.Parallel()
			// Locks the concrete normalised form for the same input used in
			// TestNormalizeKey_Idempotent's corpus so the fixed-point and
			// the equality oracle are both pinned by dedicated assertions.
			got := NormalizeKey(`\\server\share\foo`)
			want := "//server/share/foo"
			if got != want {
				t.Fatalf("NormalizeKey(%q) = %q, want %q (GOOS=%s)",
					`\\server\share\foo`, got, want, runtime.GOOS)
			}
		})
		t.Run("windows drive root", func(t *testing.T) {
			t.Parallel()
			// HasPathPrefix contract: C:\foo is under C:\.
			if !HasPathPrefix(`C:\foo`, `C:\`) {
				t.Fatalf("HasPathPrefix(C:\\foo, C:\\) = false, want true (GOOS=%s)", runtime.GOOS)
			}
		})
	}
}

// TestNormalizeKey_Idempotent asserts the property
// NormalizeKey(NormalizeKey(x)) == NormalizeKey(x) over a small corpus.
// A non-idempotent normaliser is a latent bug source because callers
// cache and re-normalise keys.
func TestNormalizeKey_Idempotent(t *testing.T) {
	t.Parallel()

	corpus := []string{
		"",
		".",
		"/",
		"/foo",
		"/foo/bar",
		"/foo/bar/",
		"/foo//bar",
		"/foo/./bar",
		"/Foo/./Bar/",
		"C:/foo/bar",
		"C:/Foo/./Bar/",
		"relative/path",
		"./rel",
		// UNC-shaped literal. Idempotence is a within-host property
		// (filepath.Clean is idempotent on any host), so the corpus
		// stays cross-platform — the concrete normalised form differs
		// on Linux vs Windows, but the fixed point holds on both.
		`\\server\share\foo`,
	}
	for _, in := range corpus {
		in := in
		t.Run(printableSubtestName(in), func(t *testing.T) {
			t.Parallel()
			first := NormalizeKey(in)
			second := NormalizeKey(first)
			if first != second {
				t.Fatalf("NormalizeKey not idempotent for %q: first=%q second=%q (GOOS=%s)",
					in, first, second, runtime.GOOS)
			}
		})
	}
}

// TestNormalizeKeyForGOOS exercises the GOOS-parameterised core directly so
// the Windows and Darwin case-folding branches get coverage on Linux CI.
//
// Because normalizeKeyForGOOS applies filepath.ToSlash, its output always
// uses `/` regardless of which host OS the test binary was compiled for.
// That means every `want` in this table uses `/` and the test passes on
// Windows, macOS, and Linux identically — the separator is no longer a
// host-dependent quantity. Only case-folding remains GOOS-dependent, and
// that is exactly what this test covers.
func TestNormalizeKeyForGOOS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		goos string
		in   string
		want string
	}{
		{name: "linux preserves case", goos: "linux", in: "/Foo/Bar", want: "/Foo/Bar"},
		{name: "linux cleans", goos: "linux", in: "/foo//bar/", want: "/foo/bar"},
		{name: "linux mixed clean and case", goos: "linux", in: "/Foo/./Bar/", want: "/Foo/Bar"},
		{name: "darwin lowercases", goos: "darwin", in: "/Foo/Bar", want: "/foo/bar"},
		{name: "darwin cleans and lowercases", goos: "darwin", in: "/Foo//Bar/", want: "/foo/bar"},
		{name: "windows lowercases", goos: "windows", in: "/Foo/Bar", want: "/foo/bar"},
		{name: "windows cleans and lowercases", goos: "windows", in: "/Foo/./Bar/", want: "/foo/bar"},
		{name: "windows drive path", goos: "windows", in: "C:/Foo/Bar", want: "c:/foo/bar"},
		{name: "linux drive-like path preserves", goos: "linux", in: "C:/Foo/Bar", want: "C:/Foo/Bar"},
		{name: "freebsd preserves case", goos: "freebsd", in: "/Foo/Bar", want: "/Foo/Bar"},
		{name: "illumos preserves case", goos: "illumos", in: "/Foo/Bar", want: "/Foo/Bar"},
		{name: "empty", goos: "linux", in: "", want: "."},
		{name: "empty darwin", goos: "darwin", in: "", want: "."},
		{name: "empty windows", goos: "windows", in: "", want: "."},
		{name: "root only linux", goos: "linux", in: "/", want: "/"},
		{name: "root only darwin", goos: "darwin", in: "/", want: "/"},
		{name: "root only windows", goos: "windows", in: "/", want: "/"},
		{name: "upper case root-less linux", goos: "linux", in: "Foo/Bar", want: "Foo/Bar"},
		{name: "upper case root-less darwin", goos: "darwin", in: "Foo/Bar", want: "foo/bar"},
		{name: "upper case root-less windows", goos: "windows", in: "Foo/Bar", want: "foo/bar"},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := normalizeKeyForGOOS(tc.in, tc.goos)
			if got != tc.want {
				rawClean := filepath.Clean(tc.in)
				t.Fatalf("normalizeKeyForGOOS(%q, %q) = %q, want %q (host GOOS=%s, filepath.Clean=%q)",
					tc.in, tc.goos, got, tc.want, runtime.GOOS, rawClean)
			}
		})
	}
}

func TestCaseInsensitiveGOOS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		goos string
		want bool
	}{
		{goos: "windows", want: true},
		{goos: "darwin", want: true},
		{goos: "linux", want: false},
		{goos: "freebsd", want: false},
		{goos: "illumos", want: false},
		{goos: "openbsd", want: false},
		{goos: "", want: false},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.goos, func(t *testing.T) {
			t.Parallel()
			if got := caseInsensitiveGOOS(tc.goos); got != tc.want {
				t.Fatalf("caseInsensitiveGOOS(%q) = %v, want %v", tc.goos, got, tc.want)
			}
		})
	}
}

func TestHasPathPrefix(t *testing.T) {
	t.Parallel()

	// Use filepath.Join + filepath.Separator to construct host-appropriate
	// inputs; HasPathPrefix Abs-resolves internally, so the inputs must be
	// the shape the host filesystem understands. The assertion is on the
	// boolean outcome — separator-agnostic.
	sep := string(filepath.Separator)
	tests := []struct {
		name  string
		child string
		root  string
		want  bool
	}{
		{
			name:  "equal paths",
			child: filepath.Join(sep, "foo", "bar"),
			root:  filepath.Join(sep, "foo", "bar"),
			want:  true,
		},
		{
			name:  "child under root",
			child: filepath.Join(sep, "foo", "bar", "baz"),
			root:  filepath.Join(sep, "foo", "bar"),
			want:  true,
		},
		{
			name:  "unrelated",
			child: filepath.Join(sep, "foo"),
			root:  filepath.Join(sep, "bar"),
			want:  false,
		},
		{
			name:  "prefix one char off",
			child: filepath.Join(sep, "foo-bar"),
			root:  filepath.Join(sep, "foo"),
			want:  false,
		},
		{
			name:  "root with trailing separator",
			child: filepath.Join(sep, "foo", "bar"),
			root:  filepath.Join(sep, "foo") + sep,
			want:  true,
		},
		{
			name:  "root is filesystem root",
			child: filepath.Join(sep, "foo"),
			root:  sep,
			want:  true,
		},
		{
			name:  "deep nesting",
			child: filepath.Join(sep, "a", "b", "c", "d", "e"),
			root:  filepath.Join(sep, "a", "b"),
			want:  true,
		},
		{
			name:  "sibling sharing prefix substring",
			child: filepath.Join(sep, "foobar", "baz"),
			root:  filepath.Join(sep, "foo"),
			want:  false,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := HasPathPrefix(tc.child, tc.root); got != tc.want {
				t.Fatalf("HasPathPrefix(%q, %q) = %v, want %v (GOOS=%s)",
					tc.child, tc.root, got, tc.want, runtime.GOOS)
			}
		})
	}
}

// TestHasPathPrefix_SelfContainment is a property row: every path must
// contain itself. Exercised over a small corpus built from
// filepath.Join so the inputs are host-appropriate.
func TestHasPathPrefix_SelfContainment(t *testing.T) {
	t.Parallel()

	sep := string(filepath.Separator)
	corpus := []string{
		filepath.Join(sep, "foo"),
		filepath.Join(sep, "foo", "bar"),
		filepath.Join(sep, "foo", "bar", "baz"),
		filepath.Join(sep, "Foo", "Bar"),
		sep,
	}
	for _, p := range corpus {
		p := p
		t.Run(printableSubtestName(p), func(t *testing.T) {
			t.Parallel()
			if !HasPathPrefix(p, p) {
				t.Fatalf("HasPathPrefix(%q, %q) = false, want true (self-containment) on GOOS=%s",
					p, p, runtime.GOOS)
			}
		})
	}
}

// TestHasPathPrefixRelativeRootResolvesAgainstCWD asserts that HasPathPrefix
// internally calls filepath.Abs on its inputs, so callers no longer need to
// pre-Abs their arguments. Lives in a dedicated non-parallel test because
// t.Chdir forbids being called from a parallel test (and its subtests).
func TestHasPathPrefixRelativeRootResolvesAgainstCWD(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	child := filepath.Join(cwd, "foo", "bar")
	root := "foo"
	if got := HasPathPrefix(child, root); !got {
		t.Fatalf("HasPathPrefix(%q, %q) = false, want true after CWD=%q", child, root, cwd)
	}
}

package testutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
)

// TestPathDoesNotExist exercises the helper against every error class
// it claims to classify. The Windows-specific errnos are wrapped in
// *fs.PathError values exactly as os.Stat would surface them on
// Windows, with `want` keyed off runtime.GOOS:
//
//   - On POSIX runners, the table cases verify the GOOS gate's NEGATIVE
//     branch — the helper must NOT classify those errno integers as
//     "absent" when the host OS is not Windows. This pins the gate
//     itself and protects against a future regression that drops the
//     GOOS check.
//   - On the Windows runner, the same table cases verify the POSITIVE
//     classification — the helper must classify each Win32 errno as
//     "absent". This pins the actual `errors.Is` matching logic.
//
// Both branches require the Windows runner to be present in the CI
// matrix (it is, per .github/workflows/ci.yml). Without a Windows
// runner the positive-classification logic would be formally untested.
func TestPathDoesNotExist(t *testing.T) {
	t.Parallel()

	wantOnWindows := runtime.GOOS == "windows"
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "fs.ErrNotExist", err: fs.ErrNotExist, want: true},
		{name: "os.ErrNotExist", err: os.ErrNotExist, want: true},
		{name: "wrapped fs.ErrNotExist", err: &fs.PathError{Op: "stat", Path: "x", Err: fs.ErrNotExist}, want: true},
		{name: "syscall.ENOENT", err: syscall.ENOENT, want: true},
		{name: "wrapped syscall.ENOENT", err: &fs.PathError{Op: "stat", Path: "x", Err: syscall.ENOENT}, want: true},
		{name: "unrelated error", err: errors.New("boom"), want: false},
		{name: "permission denied sentinel", err: fs.ErrPermission, want: false},
		{name: "syscall.EACCES", err: syscall.EACCES, want: false},
		// Windows errnos: wrapped in PathError exactly as os.Stat surfaces them.
		// Want=true ONLY on Windows; on POSIX these integer values name
		// unrelated errnos (e.g. 123 is ENOMEDIUM on Linux) and must NOT be
		// classified as "absent" — that asymmetry is the whole point of the
		// GOOS gate in the helper.
		{name: "ERROR_INVALID_NAME wrapped", err: &fs.PathError{Op: "stat", Path: "f:/x", Err: syscall.Errno(123)}, want: wantOnWindows},
		{name: "ERROR_INVALID_DRIVE wrapped", err: &fs.PathError{Op: "stat", Path: "Z:/x", Err: syscall.Errno(15)}, want: wantOnWindows},
		{name: "ERROR_BAD_PATHNAME wrapped", err: &fs.PathError{Op: "stat", Path: "\\\\?\\bad", Err: syscall.Errno(161)}, want: wantOnWindows},
		{name: "ERROR_FILENAME_EXCED_RANGE wrapped", err: &fs.PathError{Op: "stat", Path: "long", Err: syscall.Errno(206)}, want: wantOnWindows},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := PathDoesNotExist(tc.err); got != tc.want {
				t.Fatalf("PathDoesNotExist(%v) = %v, want %v (goos=%s)", tc.err, got, tc.want, runtime.GOOS)
			}
		})
	}
}

// TestPathDoesNotExist_RealStatMissing pins the contract end-to-end:
// statting a path constructed via filepath.Join that does not exist must
// be classified as "does not exist" on every OS in the CI matrix.
func TestPathDoesNotExist_RealStatMissing(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "no-such-file")
	_, err := os.Stat(missing)
	if !PathDoesNotExist(err) {
		t.Fatalf("PathDoesNotExist(stat of missing) = false, err = %v", err)
	}
}

// TestPathDoesNotExist_RealStatURI is the live-fire regression test for
// the original Windows CI failure: statting a `file:///...` URI string.
// On POSIX the stat ENOENTs (helper says absent); on Windows the stat
// returns ERROR_INVALID_NAME (helper says absent). Either way, absent.
func TestPathDoesNotExist_RealStatURI(t *testing.T) {
	t.Parallel()
	uri := "file:///C:/Users/never/exists.db"
	_, err := os.Stat(uri)
	if !PathDoesNotExist(err) {
		t.Fatalf("PathDoesNotExist(stat of URI %q on %s) = false, err = %v", uri, runtime.GOOS, err)
	}
}

func TestLocalFileURI(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		path string
		want string
	}{
		{name: "posix absolute", path: "/tmp/db", want: "file:///tmp/db"},
		{name: "windows drive forward slash", path: "C:/db", want: "file:///C:/db"},
		{name: "windows drive backslash", path: `C:\db`, want: "file:///C:/db"},
		{name: "windows drive bare", path: "C:", want: "file:///C:"},
		{name: "windows drive lowercase", path: "z:/var/db.sqlite", want: "file:///z:/var/db.sqlite"},
		{name: "posix nested", path: "/var/lib/lit-ledger/data.db", want: "file:///var/lib/lit-ledger/data.db"},
		{name: "posix with space (percent-encoded)", path: "/tmp/with space/db", want: "file:///tmp/with%20space/db"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := LocalFileURI(tc.path); got != tc.want {
				t.Fatalf("LocalFileURI(%q) = %q, want %q", tc.path, got, tc.want)
			}
		})
	}
}

// TestLocalFileURIPanicsOnRelative pins the contract: LocalFileURI must
// panic on relative or empty input rather than silently producing a
// useless `file:///relative/path` URI that opens against `<cwd>/...`.
// Panics are the standard Go "must"-style API-misuse signal — they
// produce a clear stack trace in test output AND are unit-testable via
// defer/recover, unlike t.Fatal whose failure cascades to the parent
// test and prevents an `ok-then-pass` assertion.
func TestLocalFileURIPanicsOnRelative(t *testing.T) {
	t.Parallel()
	bad := []struct {
		name string
		path string
	}{
		{name: "empty", path: ""},
		{name: "bare relative", path: "foo/bar"},
		{name: "leading dot", path: "./bar"},
		{name: "leading dot-dot", path: "../bar"},
		{name: "windows drive-relative", path: "C:foo"},
		{name: "lone colon prefix", path: ":foo"},
		{name: "non-letter drive", path: "1:/foo"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if r := recover(); r == nil {
					t.Fatalf("LocalFileURI(%q) did not panic; helper accepted relative input", tc.path)
				}
			}()
			_ = LocalFileURI(tc.path)
		})
	}
}

func TestDirSnapshot(t *testing.T) {
	t.Parallel()

	t.Run("missing dir returns nil", func(t *testing.T) {
		t.Parallel()
		missing := filepath.Join(t.TempDir(), "absent")
		got := DirSnapshot(t, missing)
		if got != nil {
			t.Fatalf("DirSnapshot(missing) = %v, want nil", got)
		}
	})

	t.Run("populated dir returns sorted basenames", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		for _, name := range []string{"c.txt", "a.txt", "b.txt"} {
			if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
				t.Fatalf("WriteFile(%q): %v", name, err)
			}
		}
		got := DirSnapshot(t, dir)
		want := []string{"a.txt", "b.txt", "c.txt"}
		if !slices.Equal(got, want) {
			t.Fatalf("DirSnapshot = %v, want %v", got, want)
		}
	})
}

// TestAssertPathDoesNotExist exercises the success paths only. The
// failure path (helper t.Fatals when the path exists) is implicitly
// covered by every call site that uses the helper for a real probe —
// a regression in the helper that suppressed the fatal would surface
// as a false negative across the suite. We deliberately do NOT try to
// capture the failure with a nested t.Run + ok-check, because a child
// subtest's failure marks the parent failed in testing.T semantics
// (no public mock exists), making the test brittle.
func TestAssertPathDoesNotExist(t *testing.T) {
	t.Parallel()

	t.Run("missing path passes", func(t *testing.T) {
		t.Parallel()
		AssertPathDoesNotExist(t, filepath.Join(t.TempDir(), "absent"), "must be absent")
	})

	t.Run("URI string passes (not a real file)", func(t *testing.T) {
		t.Parallel()
		// The whole point: a `file:///...` string would have falsely
		// fired on Windows under the old !os.IsNotExist pattern. The
		// AssertPathDoesNotExist helper must classify it as absent on
		// every OS in the matrix.
		AssertPathDoesNotExist(t, "file:///C:/Users/never/exists.db", "URI literal must not name an existing file")
	})
}

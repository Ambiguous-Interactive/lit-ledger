// Package testutil holds cross-cutting helpers used by tests in multiple
// internal packages.
//
// PRODUCTION CODE MUST NOT IMPORT THIS PACKAGE. The helpers trade a
// small amount of strictness for portability (PathDoesNotExist conflates
// "missing" and "syntactically invalid" path errors, which is correct
// for negative side-effect assertions in tests but would silently mask
// real configuration bugs in production). The ban is enforced by
// production_import_contract_test.go.
package testutil

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"testing"
)

// Windows error codes that surface from os.Stat / os.Open against
// syntactically or semantically nonsensical path strings (URI literals,
// non-existent drives, paths exceeding MAX_PATH, etc.). None of these
// route through fs.ErrNotExist via Go's standard error mapping — see
// syscall/syscall_windows.go which maps only ERROR_FILE_NOT_FOUND (2),
// _ERROR_BAD_NETPATH, and ERROR_PATH_NOT_FOUND (3) to ENOENT.
//
// For tests that probe "no file was created at this path", every error
// in this set is semantically equivalent to "the path does not (and on
// Windows cannot) name an existing file": Windows refuses to materialize
// a filesystem entry under any of these names, so the assertion holds.
const (
	// ERROR_INVALID_DRIVE — `Z:\foo` where Z: is not a mounted volume.
	winErrorInvalidDrive = syscall.Errno(15)
	// ERROR_INVALID_NAME — the path contains characters illegal in
	// the NT namespace (`:` outside a drive letter, `?`, `*`, `<`,
	// `>`, `|`, `"`, or repeated `/` patterns from a `file:///` URI).
	winErrorInvalidName = syscall.Errno(123)
	// ERROR_BAD_PATHNAME — Windows considers the path well-formed
	// individually but unusable in context (e.g. UNC syntax error).
	winErrorBadPathname = syscall.Errno(161)
	// ERROR_FILENAME_EXCED_RANGE — long URI / path strings exceeding
	// MAX_PATH or per-component limits.
	winErrorFilenameExcedRange = syscall.Errno(206)
)

// PathDoesNotExist reports whether err means the path passed to a stat-
// like syscall does not — and on Windows, cannot — name an existing
// entry. Returns false for a nil error (a successful stat means the
// file exists).
//
// Why this helper exists: errors.Is(err, fs.ErrNotExist) (and its older
// cousin os.IsNotExist) covers POSIX ENOENT but misses several Windows
// errnos that are semantically equivalent for negative side-effect
// assertions: ERROR_INVALID_NAME (123), ERROR_INVALID_DRIVE (15),
// ERROR_BAD_PATHNAME (161), and ERROR_FILENAME_EXCED_RANGE (206). When
// Windows refuses a path string as syntactically invalid — for example
// a `file:///C:/...` URI handed to os.Stat, where the embedded `:` and
// `///` are illegal in the NT namespace — no file with that exact name
// can exist on the filesystem; the assertion "this path does not name
// an existing file" is therefore satisfied.
//
// The asymmetry has bitten tests that probe a side effect by statting
// a string that is not guaranteed to be a valid filename on every OS:
// on POSIX the stat ENOENTs and the probe passes; on Windows the stat
// returns one of the above errnos and the probe falsely fires. Using
// this helper collapses all of them into a single "absent" answer and
// removes the platform skew.
//
// PathDoesNotExist is intentionally NOT exported as production behavior.
// Production code must distinguish "no such file" from "you handed me
// garbage" so a caller passing an unparseable path does not get treated
// as if the file were merely missing — that would mask real
// configuration bugs. Tests asserting "no side-effect file at P" are
// the legitimate use case: there, both errno classes mean the same
// thing.
func PathDoesNotExist(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	// Windows-only errno classifications. Gated on GOOS so that on
	// POSIX the same integer values cannot be misinterpreted: 15 is
	// ENOTBLK and 123 is ENOMEDIUM on Linux, while 161 and 206 are
	// unassigned in the Darwin errno space (which stops at 105). The
	// gate keeps any future POSIX use of those numbers from being
	// silently classified as the Windows "garbage path" classes.
	if runtime.GOOS == "windows" {
		for _, errno := range [...]syscall.Errno{
			winErrorInvalidName,
			winErrorInvalidDrive,
			winErrorBadPathname,
			winErrorFilenameExcedRange,
		} {
			if errors.Is(err, errno) {
				return true
			}
		}
	}
	return false
}

// LocalFileURI returns the canonical `file:///...` URI form for an
// absolute local filesystem path, portably across POSIX and Windows.
//
//   - POSIX path "/tmp/db"   → "file:///tmp/db"
//   - Windows path "C:\db"   → "file:///C:/db"
//
// Both forms produce the RFC 8089 canonical triple-slash representation,
// which is also what modernc.org/sqlite expects for `file:` DSN inputs.
//
// PANICS on relative input or the empty string. This is the standard
// Go "must"-style API misuse signal (see regexp.MustCompile,
// time.MustParse): callers know their inputs at compile time, the
// failure is unambiguous (no recovery possible from a useless
// `file:///relative/path` URI that would open against `<cwd>/...`), and
// a panic produces an immediate, searchable stack trace in test
// output. A `*testing.T`-bearing variant was considered and rejected:
// child-test failures propagate to the parent in Go's testing model,
// making the panic-and-recover pattern the only clean way to UNIT-test
// the misuse path.
//
// POSIX paths must NOT contain literal backslashes — this helper
// unconditionally rewrites `\` to `/` so a Linux CI runner produces
// the same canonical URI as a Windows runner for Windows-shaped inputs
// (a test correctness requirement: filepath.ToSlash is a no-op on
// non-Windows hosts, which would make the URI shape platform-dependent
// and reduce the test to "works on the host it was written for"). The
// trade-off is silent mangling of POSIX filenames containing `\`,
// which is exotic enough in the contexts this helper serves (SQLite
// paths) that the trade is worth it.
//
// Centralizing this idiom in testutil avoids three copy-pasted
// `(&url.URL{Scheme:"file", Path: "/" + filepath.ToSlash(p)}).String()`
// constructions across the test suite, each of which got the leading-
// slash logic subtly wrong (a POSIX path that already starts with `/`
// becomes `file:////tmp/...` — four slashes — when prefixed
// unconditionally; SQLite still accepts it, but it is not canonical).
func LocalFileURI(path string) string {
	if path == "" {
		panic("testutil.LocalFileURI: empty path")
	}
	slashed := strings.ReplaceAll(path, `\`, `/`)
	if !isAbsoluteForURI(slashed) {
		panic(fmt.Sprintf("testutil.LocalFileURI: requires an absolute path, got %q", path))
	}
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

// isAbsoluteForURI reports whether slashed (already backslash-normalized
// to forward slashes) is in a shape this helper accepts as an absolute
// path. Two shapes qualify:
//
//   - POSIX absolute: leading "/".
//   - Windows drive-rooted: "X:" or "X:/..." where X is an ASCII letter.
//
// Drive-relative ("C:foo") and bare relative ("foo/bar") are rejected.
// This validation runs BEFORE the leading-slash prefix in LocalFileURI
// so the helper can make a clean accept/reject decision without that
// transformation muddying the input.
func isAbsoluteForURI(slashed string) bool {
	if strings.HasPrefix(slashed, "/") {
		return true
	}
	// Windows drive shape: `X:` (bare drive root) or `X:/...`.
	if len(slashed) < 2 || slashed[1] != ':' {
		return false
	}
	c := slashed[0]
	if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
		return false
	}
	if len(slashed) == 2 {
		return true
	}
	return slashed[2] == '/'
}

// DirSnapshot returns the sorted list of basenames in dir. Returns nil
// if dir does not exist (per PathDoesNotExist), so callers can use it
// as a "before" snapshot of a directory that may not have been created
// yet. Test-fatals on any other ReadDir error.
func DirSnapshot(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if PathDoesNotExist(err) {
			return nil
		}
		t.Fatalf("os.ReadDir(%q): %v", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// AssertPathDoesNotExist verifies that path does not name an existing
// filesystem entry, treating both POSIX ENOENT and the Windows errno
// classes covered by PathDoesNotExist as "absent". On failure, dumps
// the parent directory's listing and the runtime GOOS so operators can
// see WHICH file showed up and on WHICH platform.
//
// description is a short label describing what the test was probing
// (e.g. "OpenReadOnly must not create the target file on ENOENT").
// Named description, not context, to avoid shadowing the stdlib
// "context" import in test files.
func AssertPathDoesNotExist(t *testing.T, path, description string) {
	t.Helper()
	_, err := os.Stat(path)
	if PathDoesNotExist(err) {
		return
	}
	parent := filepath.Dir(path)
	t.Fatalf("%s: path %q exists or stat returned unexpected error\n  goos=%s\n  stat err=%v\n  parent=%q listing=%v",
		description, path, runtime.GOOS, err, parent, DirSnapshot(t, parent))
}

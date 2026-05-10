package services

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// newTestService builds a FilesystemService with exactly one allowlisted root.
// It bypasses NewFilesystemService to avoid implicit HOME/platform roots,
// which can overlap TempDir on Windows and make outside-allowlist assertions
// flaky.
func newTestService(t *testing.T, root string) *FilesystemService {
	t.Helper()
	canonRoot := canonicalOf(t, root)
	svc := &FilesystemService{
		roots: []fsRoot{{
			original:  canonRoot,
			canonical: canonRoot,
			label:     canonRoot,
		}},
		calibreValidate: nil,
	}
	return svc
}

// canonicalOf is a test helper that fails the test if EvalSymlinks errors.
func canonicalOf(t *testing.T, path string) string {
	t.Helper()
	c, ok := canonicalizePath(path)
	if !ok {
		t.Fatalf("canonicalizePath(%q) failed", path)
	}
	return c
}

func pathEqualForTest(a, b string) bool {
	return pathComparisonKey(a) == pathComparisonKey(b)
}

func expectedHomeRoot(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skipf("user home not resolvable: %v", err)
	}
	canon, ok := canonicalizeExistingDir(home)
	if !ok {
		t.Skipf("user home not canonicalizable as existing directory: %q", home)
	}
	return canon
}

// requireSymlink attempts to create a symlink; skips the test when
// unsupported (typically non-Unix CI without dev privileges).
func requireSymlink(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
}

// skipOnUnsupportedOS guards the few tests that rely on Unix-specific
// behaviour (0o000 permissions, etc.).
func skipOnUnsupportedOS(t *testing.T) {
	t.Helper()
	switch runtime.GOOS {
	case "linux", "darwin":
		return
	default:
		t.Skipf("skipping on %s", runtime.GOOS)
	}
}

// assertValidationError fails the test unless err is a *ValidationError.
func assertValidationError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %T: %v", err, err)
	}
}

// -----------------------------------------------------------------------
// Tier 1 — Positive
// -----------------------------------------------------------------------

func TestBrowseAllowedDir(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	canonRoot := canonicalOf(t, root)
	if err := os.WriteFile(filepath.Join(canonRoot, "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.Mkdir(filepath.Join(canonRoot, "sub"), 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	svc := newTestService(t, canonRoot)

	resp, err := svc.Browse(context.Background(), canonRoot, false)
	if err != nil {
		t.Fatalf("Browse returned error: %v", err)
	}
	if resp.Path != canonRoot {
		t.Fatalf("Browse path = %q, want %q", resp.Path, canonRoot)
	}
	if resp.Parent != "" {
		t.Fatalf("Browse at root must return empty parent, got %q", resp.Parent)
	}
	if len(resp.Entries) != 2 {
		t.Fatalf("Browse entries = %d, want 2", len(resp.Entries))
	}
	if !resp.Entries[0].IsDir {
		t.Fatalf("first entry should be the subdirectory (dirs first)")
	}
	if resp.Truncated {
		t.Fatalf("unexpected truncated=true")
	}
}

func TestStatExistingPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	canonRoot := canonicalOf(t, root)
	f := filepath.Join(canonRoot, "x.txt")
	if err := os.WriteFile(f, []byte("abcd"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	svc := newTestService(t, canonRoot)

	entry, err := svc.Stat(context.Background(), f)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if entry.IsDir {
		t.Fatalf("Stat reported IsDir=true for a file")
	}
	if entry.Size != 4 {
		t.Fatalf("Stat size = %d, want 4", entry.Size)
	}
}

func TestMkdirCreatesAndIsIdempotent(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)

	entry, err := svc.Mkdir(context.Background(), root, "newdir")
	if err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if !entry.IsDir {
		t.Fatalf("Mkdir entry must be a dir")
	}
	if entry.Name != "newdir" {
		t.Fatalf("Mkdir name = %q, want newdir", entry.Name)
	}

	// Idempotent: second call must succeed.
	if _, err := svc.Mkdir(context.Background(), root, "newdir"); err != nil {
		t.Fatalf("second Mkdir returned error: %v", err)
	}
}

func TestRootsListsAllowlist(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)
	roots, err := svc.Roots(context.Background())
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	found := false
	for _, r := range roots {
		if r.Path == root {
			found = true
		}
	}
	if !found {
		t.Fatalf("Roots missing configured root %q: got %+v", root, roots)
	}
}

// -----------------------------------------------------------------------
// Root assembly — HOME / DATA_DIR / platform dedup + ordering
// -----------------------------------------------------------------------

func TestRootsIncludesHomeAutomatically(t *testing.T) {
	home := expectedHomeRoot(t)

	svc := NewFilesystemService(nil, "", nil)
	roots, err := svc.Roots(context.Background())
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}

	var got *RootEntry
	for i := range roots {
		if pathEqualForTest(roots[i].Path, home) {
			got = &roots[i]
			break
		}
	}
	if got == nil {
		t.Fatalf("HOME root %q missing; got %+v", home, roots)
	}
	if got != nil && got.Label != "$HOME" {
		t.Fatalf("HOME label = %q, want $HOME", got.Label)
	}
}

func TestRootsDataDirEqualsHomeDedup(t *testing.T) {
	shared := expectedHomeRoot(t)

	svc := NewFilesystemService(nil, shared, nil)
	roots, _ := svc.Roots(context.Background())

	count := 0
	var seenLabel string
	for _, r := range roots {
		if pathEqualForTest(r.Path, shared) {
			count++
			seenLabel = r.Label
		}
	}
	if count != 1 {
		t.Fatalf("expected shared HOME/DATA_DIR to dedupe to 1 entry, got %d: %+v", count, roots)
	}
	if seenLabel != "$HOME" {
		t.Fatalf("first-seen label should be $HOME, got %q", seenLabel)
	}
}

func TestRootsOrderingIsDeterministic(t *testing.T) {
	home := expectedHomeRoot(t)
	data := canonicalOf(t, t.TempDir())
	a := canonicalOf(t, t.TempDir())
	b := canonicalOf(t, t.TempDir())

	var firstOrder []string
	for i := 0; i < 5; i++ {
		svc := NewFilesystemService([]string{a, b}, data, nil)
		roots, _ := svc.Roots(context.Background())
		paths := make([]string, 0, len(roots))
		for _, r := range roots {
			// Filter out platform-common roots (/mnt, /media, etc.) that
			// may exist on the CI host — we only care about the ones we
			// intentionally configured.
			if pathEqualForTest(r.Path, home) || pathEqualForTest(r.Path, data) || pathEqualForTest(r.Path, a) || pathEqualForTest(r.Path, b) {
				paths = append(paths, r.Path)
			}
		}
		if i == 0 {
			firstOrder = paths
			continue
		}
		if strings.Join(paths, "\x00") != strings.Join(firstOrder, "\x00") {
			t.Fatalf("non-deterministic ordering: %v vs %v", firstOrder, paths)
		}
	}
	if len(firstOrder) != 4 {
		t.Fatalf("expected 4 configured roots, got %d: %v", len(firstOrder), firstOrder)
	}
	want := []string{home, data, a, b}
	for i, p := range want {
		if !pathEqualForTest(firstOrder[i], p) {
			t.Fatalf("ordering mismatch: got %v want %v", firstOrder, want)
		}
	}
}

// -----------------------------------------------------------------------
// Tier 2 — Negative / path traversal
// -----------------------------------------------------------------------

func TestBrowseRejectsTraversalInputs(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)

	longPath := "/" + strings.Repeat("a", MaxFSPathBytes+1)

	cases := []struct {
		name string
		path string
	}{
		{"relative traversal", "../../etc/passwd"},
		{"outside allowlist", "/etc/passwd"},
		{"url encoded traversal", "%2e%2e%2fetc%2fpasswd"},
		{"double encoded", "%252e%252e%252f"},
		{"null byte", "/tmp/foo\x00bar"},
		{"windows-style", `..\..\Windows\System32`},
		{"leading whitespace", "  " + root},
		{"trailing whitespace", root + "  "},
		{"empty string", ""},
		{"only whitespace", "   "},
		{"overlong path", longPath},
		{"relative path", "foo/bar"},
		{"control character", "/tmp/\x01foo"},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := svc.Browse(context.Background(), tc.path, false)
			if err == nil {
				t.Fatalf("Browse(%q) expected an error, got nil", tc.path)
			}
			assertValidationError(t, err)
		})
	}
}

// TestValidatePathWithDotDotSubstring ensures legitimate component names that
// merely CONTAIN the ".." byte-sequence (e.g. "v2..backup") are not rejected
// by the segment-wise ".." check.
func TestValidatePathWithDotDotSubstring(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	// Create a component whose name contains ".." as a substring (not a segment).
	child := filepath.Join(root, "v2..backup")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	svc := newTestService(t, root)

	resp, err := svc.Browse(context.Background(), child, false)
	if err != nil {
		t.Fatalf("Browse(%q) rejected a valid path with '..' substring: %v", child, err)
	}
	if resp.Path != child {
		t.Fatalf("Browse path = %q, want %q", resp.Path, child)
	}

	if err := validateUserPath(child); err != nil {
		t.Fatalf("validateUserPath(%q) must accept non-segment dot-dots: %v", child, err)
	}
}

// TestMatchRootDoubleDotPrefixComponent checks the edge case where
// filepath.Rel returns a string beginning with ".." but without a trailing
// separator, e.g. "..foo". That must NOT be treated as an escape.
func TestMatchRootDoubleDotPrefixComponent(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	child := filepath.Join(root, "..foo")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	svc := newTestService(t, root)
	if !svc.IsAllowed(child) {
		t.Fatalf("child %q with '..foo' name must be allowed under %q", child, root)
	}
	if _, ok := svc.matchRoot(child); !ok {
		t.Fatalf("matchRoot(%q) must accept non-traversal double-dot-prefix component", child)
	}
}

func TestSymlinkEscapeRejected(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	outside := canonicalOf(t, t.TempDir())
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("pw"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	link := filepath.Join(root, "escape")
	requireSymlink(t, outside, link)
	svc := newTestService(t, root)

	_, err := svc.Browse(context.Background(), link, false)
	if err == nil {
		t.Fatalf("browse via escape symlink must reject")
	}
	assertValidationError(t, err)

	// Reaching through the symlink by appending a child segment must also fail.
	_, err = svc.Stat(context.Background(), filepath.Join(link, "secret.txt"))
	if err == nil {
		t.Fatalf("stat via escape symlink must reject")
	}
	assertValidationError(t, err)
}

// TestChainedSymlinkEscapeRejected exercises link1 -> link2 -> /outside.
func TestChainedSymlinkEscapeRejected(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	outside := canonicalOf(t, t.TempDir())

	link2 := filepath.Join(root, "link2")
	requireSymlink(t, outside, link2)
	link1 := filepath.Join(root, "link1")
	requireSymlink(t, link2, link1)

	svc := newTestService(t, root)

	if _, err := svc.Browse(context.Background(), link1, false); err == nil {
		t.Fatalf("chained escape symlink must reject")
	}
}

func TestBrowseReportsSymlinkEscapeEntry(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	outside := canonicalOf(t, t.TempDir())
	link := filepath.Join(root, "esc")
	requireSymlink(t, outside, link)
	svc := newTestService(t, root)

	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	found := false
	for _, e := range resp.Entries {
		if e.Name == "esc" {
			found = true
			if !e.IsSymlink {
				t.Fatalf("esc must be reported as symlink")
			}
			if e.Readable {
				t.Fatalf("esc points outside allowlist; must be Readable=false")
			}
			if e.SymlinkTarget != RedactedSymlinkTarget {
				t.Fatalf("esc must redact target for outside-allowlist link, got %q", e.SymlinkTarget)
			}
		}
	}
	if !found {
		t.Fatalf("symlink entry missing from Browse output")
	}
}

// TestSymlinkInsideAllowlistKeepsTarget verifies redaction applies ONLY to
// escaping symlinks; in-allowlist links keep their raw target so the UI can
// show "-> /allowed/other".
func TestSymlinkInsideAllowlistKeepsTarget(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	inside := filepath.Join(root, "real")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	link := filepath.Join(root, "alias")
	requireSymlink(t, inside, link)
	svc := newTestService(t, root)

	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	for _, e := range resp.Entries {
		if e.Name != "alias" {
			continue
		}
		if !e.IsSymlink {
			t.Fatalf("alias must be reported as symlink")
		}
		if e.SymlinkTarget == RedactedSymlinkTarget {
			t.Fatalf("in-allowlist link target must NOT be redacted")
		}
		return
	}
	t.Fatalf("alias entry missing")
}

// -----------------------------------------------------------------------
// Tier 3 — Error paths
// -----------------------------------------------------------------------

func TestBrowseNonExistentPath(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)
	_, err := svc.Browse(context.Background(), filepath.Join(root, "nope"), false)
	if err == nil {
		t.Fatalf("Browse non-existent expected error")
	}
	assertValidationError(t, err)
}

func TestBrowseRejectsFile(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	file := filepath.Join(root, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	svc := newTestService(t, root)
	_, err := svc.Browse(context.Background(), file, false)
	if err == nil {
		t.Fatalf("Browse on file expected error")
	}
	assertValidationError(t, err)
}

func TestMkdirPermissionDenied(t *testing.T) {
	skipOnUnsupportedOS(t)
	if os.Geteuid() == 0 {
		t.Skip("cannot test permission-denied as root")
	}
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	lockedParent := filepath.Join(root, "locked")
	if err := os.Mkdir(lockedParent, 0o000); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(lockedParent, 0o755) })
	svc := newTestService(t, root)

	_, err := svc.Mkdir(context.Background(), lockedParent, "child")
	if err == nil {
		t.Fatalf("Mkdir into 0o000 dir expected an error")
	}
	// Permission-denied must come back as a structured FSError with
	// Permission kind so the HTTP layer can map it to 403, not 500.
	var fsErr *FSError
	if !errors.As(err, &fsErr) {
		t.Fatalf("expected *FSError for permission-denied, got %T: %v", err, err)
	}
	if fsErr.Kind != FSErrKindPermission {
		t.Fatalf("expected FSErrKindPermission, got %v", fsErr.Kind)
	}
}

func TestMkdirParentOutsideAllowlist(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	outside := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)

	_, err := svc.Mkdir(context.Background(), outside, "child")
	if err == nil {
		t.Fatalf("mkdir with outside-allowlist parent must reject")
	}
	assertValidationError(t, err)
}

func TestMkdirTargetExistsAsFile(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	if err := os.WriteFile(filepath.Join(root, "already"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	svc := newTestService(t, root)

	_, err := svc.Mkdir(context.Background(), root, "already")
	if err == nil {
		t.Fatalf("mkdir where target is a file must reject")
	}
	// Must be a structured error, never a raw 5xx surface.
	var valErr *ValidationError
	var fsErr *FSError
	if !errors.As(err, &valErr) && !errors.As(err, &fsErr) {
		t.Fatalf("expected ValidationError or FSError, got %T: %v", err, err)
	}
}

func TestMkdirNameRejectsPathological(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)

	cases := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"whitespace-only", "   "},
		{"null byte", "foo\x00bar"},
		{"control char", "foo\x01bar"},
		{"double-dot substring", "..foo"},
		{"dotdot", ".."},
		{"dot", "."},
		{"slash", "a/b"},
		{"backslash", `a\b`},
		{"too-long", strings.Repeat("x", 256)},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := svc.Mkdir(context.Background(), root, tc.in)
			if err == nil {
				t.Fatalf("mkdir name=%q expected rejection", tc.in)
			}
			assertValidationError(t, err)
		})
	}
}

func TestBrokenSymlinkHandled(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	link := filepath.Join(root, "broken")
	requireSymlink(t, filepath.Join(root, "missing"), link)
	svc := newTestService(t, root)

	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	// Broken symlink either shows up as unreadable or is silently dropped.
	for _, e := range resp.Entries {
		if e.Name == "broken" {
			if e.Readable {
				t.Fatalf("broken symlink entry reported Readable=true")
			}
		}
	}
}

func TestNonExistentRootPruned(t *testing.T) {
	t.Parallel()
	svc := NewFilesystemService([]string{"/definitely-does-not-exist-xyz"}, "", nil)
	roots, _ := svc.Roots(context.Background())
	for _, r := range roots {
		if strings.Contains(r.Path, "does-not-exist") {
			t.Fatalf("non-existent root was not pruned: %+v", roots)
		}
	}
}

// TestPostStartupRootRemovalGraceful simulates the operator deleting a root
// after the service is constructed. Browse must fail gracefully (validation
// error, not panic, not 500).
func TestPostStartupRootRemovalGraceful(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)

	if err := os.RemoveAll(root); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Browse panicked after root removal: %v", r)
		}
	}()
	_, err := svc.Browse(context.Background(), root, false)
	if err == nil {
		t.Fatalf("expected error after root removal")
	}
}

func TestStatOutsideAllowlistRejected(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	outside := canonicalOf(t, t.TempDir())
	if err := os.WriteFile(filepath.Join(outside, "x"), nil, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	svc := newTestService(t, root)
	_, err := svc.Stat(context.Background(), filepath.Join(outside, "x"))
	if err == nil {
		t.Fatalf("Stat on outside-allowlist path must reject")
	}
	assertValidationError(t, err)
}

// -----------------------------------------------------------------------
// Tier 4 — Edge cases
// -----------------------------------------------------------------------

func TestBrowseEmptyDir(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)
	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(resp.Entries) != 0 {
		t.Fatalf("empty dir entries = %d, want 0", len(resp.Entries))
	}
	if resp.Truncated {
		t.Fatalf("Truncated must be false on empty dir")
	}
}

func TestBrowseHiddenOnlyReturnsEmpty(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	if err := os.WriteFile(filepath.Join(root, ".hidden"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	svc := newTestService(t, root)

	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(resp.Entries) != 0 {
		t.Fatalf("expected empty listing, got %d entries", len(resp.Entries))
	}
	if resp.Truncated {
		t.Fatalf("Truncated must be false")
	}
}

func TestBrowseTruncatesLargeListings(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping large-dir test in -short")
	}
	root := canonicalOf(t, t.TempDir())
	total := MaxFSEntriesPerDir + 25
	for i := 0; i < total; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%05d", i)), nil, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	svc := newTestService(t, root)

	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(resp.Entries) != MaxFSEntriesPerDir {
		t.Fatalf("truncated listing length = %d, want %d", len(resp.Entries), MaxFSEntriesPerDir)
	}
	if !resp.Truncated {
		t.Fatalf("Truncated must be true")
	}
}

func TestBrowseUTF8AndShellMetas(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	names := []string{"файл.txt", "本.epub", "emoji-book.txt", "weird $&.txt", "back`tick.txt", "space name.txt"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(root, n), nil, 0o644); err != nil {
			t.Fatalf("WriteFile %q: %v", n, err)
		}
	}
	svc := newTestService(t, root)
	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	if len(resp.Entries) != len(names) {
		t.Fatalf("entries = %d, want %d", len(resp.Entries), len(names))
	}
}

// -----------------------------------------------------------------------
// Tier 5 — Concurrency
// -----------------------------------------------------------------------

func TestBrowseConcurrent(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	for i := 0; i < 50; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d", i)), nil, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	svc := newTestService(t, root)

	var wg sync.WaitGroup
	var errs atomic.Int64
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			target := root
			if i%2 == 0 {
				target = sub
			}
			if _, err := svc.Browse(context.Background(), target, false); err != nil {
				errs.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if n := errs.Load(); n != 0 {
		t.Fatalf("concurrent Browse had %d errors", n)
	}
}

// -----------------------------------------------------------------------
// Tier 6 — Fuzz
// -----------------------------------------------------------------------

func FuzzBrowsePath(f *testing.F) {
	rootRaw := f.TempDir()
	root, ok := canonicalizePath(rootRaw)
	if !ok {
		f.Fatalf("canonicalizePath(%q) failed", rootRaw)
	}
	if err := os.WriteFile(filepath.Join(root, "seed.txt"), nil, 0o644); err != nil {
		f.Fatalf("WriteFile: %v", err)
	}
	// Keep fuzz semantics deterministic across OSes by pinning a single root.
	svc := &FilesystemService{
		roots:           []fsRoot{{original: root, canonical: root, label: root}},
		calibreValidate: nil,
	}

	seeds := []string{
		"",
		"/",
		root,
		"../../etc/passwd",
		"/etc/passwd",
		"%2e%2e%2f",
		"/tmp/foo\x00bar",
		`..\..\Windows`,
		"   ",
		strings.Repeat("a", MaxFSPathBytes+10),
		filepath.Join(root, "seed.txt"),
		"/srv/v2..backup",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, path string) {
		// Defer panic recovery so a bug in the service fails the test instead
		// of crashing the fuzz runner.
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic in Browse(%q): %v", path, r)
			}
		}()
		for _, err := range []error{
			runAndReturnErr(func() error {
				_, e := svc.Browse(context.Background(), path, false)
				return e
			}),
			runAndReturnErr(func() error {
				_, e := svc.Stat(context.Background(), path)
				return e
			}),
		} {
			if err == nil {
				continue
			}
			if isAcceptableFuzzError(err) {
				continue
			}
			t.Fatalf("unexpected error type for path=%q: %T (%v)", path, err, err)
		}
	})
}

func runAndReturnErr(fn func() error) error { return fn() }

// isAcceptableFuzzError enforces the FuzzBrowsePath post-condition: every
// failure must be a ValidationError, an FSError, or a context cancellation.
// Any other error type indicates a leak in the service's contract.
func isAcceptableFuzzError(err error) bool {
	var ve *ValidationError
	var fe *FSError
	if errors.As(err, &ve) {
		return true
	}
	if errors.As(err, &fe) {
		return true
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return false
}

// -----------------------------------------------------------------------
// Tier 7 — Property-based (seeded random; NOT a true property test)
// -----------------------------------------------------------------------

func TestSeededRandomBrowseStatConsistency(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	// Populate a small tree.
	for i := 0; i < 5; i++ {
		d := filepath.Join(root, fmt.Sprintf("d%d", i))
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatalf("Mkdir: %v", err)
		}
		for j := 0; j < 3; j++ {
			if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("f%d", j)), []byte("xy"), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
		}
	}
	svc := newTestService(t, root)
	//#nosec G404 -- deterministic test fixture seed for reproducible Browse iteration order
	rng := rand.New(rand.NewSource(42))

	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}

	var paths []string
	for _, e := range resp.Entries {
		paths = append(paths, e.Path)
	}

	for i := 0; i < 50 && len(paths) > 0; i++ {
		p := paths[rng.Intn(len(paths))]
		first, err := svc.Stat(context.Background(), p)
		if err != nil {
			t.Fatalf("first Stat(%q): %v", p, err)
		}
		second, err := svc.Stat(context.Background(), p)
		if err != nil {
			t.Fatalf("second Stat(%q): %v", p, err)
		}
		if first.IsDir != second.IsDir {
			t.Fatalf("inconsistent IsDir for %q", p)
		}
		if !first.IsDir && first.Size != second.Size {
			t.Fatalf("inconsistent Size for %q: %d vs %d", p, first.Size, second.Size)
		}
		if first.IsDir {
			sub, err := svc.Browse(context.Background(), p, false)
			if err != nil {
				t.Fatalf("re-Browse(%q): %v", p, err)
			}
			for _, e := range sub.Entries {
				paths = append(paths, e.Path)
			}
		}
	}
}

// -----------------------------------------------------------------------
// Calibre hint integration + symlink boundary
// -----------------------------------------------------------------------

func TestCalibreLibraryHint(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	lib := filepath.Join(root, "MyCalibre")
	if err := os.Mkdir(lib, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(lib, "metadata.db"), []byte("stub"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	svc := newTestService(t, root)

	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	foundHint := false
	for _, e := range resp.Entries {
		if e.Name == "MyCalibre" {
			for _, h := range e.Hints {
				if h == "calibre_library" {
					foundHint = true
				}
			}
		}
	}
	if !foundHint {
		t.Fatalf("calibre_library hint missing from directory entry")
	}
}

// TestCalibreHintSymlinkSuppressed guards the Lstat-instead-of-Stat fix:
// when metadata.db is a symlink (even to an existing file), the hint must
// NOT be emitted — otherwise an attacker could probe arbitrary filesystem
// paths via crafted symlinks.
func TestCalibreHintSymlinkSuppressed(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	lib := filepath.Join(root, "MyCalibre")
	if err := os.Mkdir(lib, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	// metadata.db is a symlink to SOMEWHERE OUTSIDE the allowlist.
	outside := filepath.Join(t.TempDir(), "real.db")
	if err := os.WriteFile(outside, []byte("stub"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	requireSymlink(t, outside, filepath.Join(lib, "metadata.db"))
	svc := newTestService(t, root)

	resp, err := svc.Browse(context.Background(), root, false)
	if err != nil {
		t.Fatalf("Browse: %v", err)
	}
	for _, e := range resp.Entries {
		if e.Name != "MyCalibre" {
			continue
		}
		for _, h := range e.Hints {
			if h == "calibre_library" {
				t.Fatalf("calibre_library hint must NOT be emitted when metadata.db is a symlink")
			}
		}
	}
}

func TestIsAllowedExposed(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)
	if !svc.IsAllowed(root) {
		t.Fatalf("root must be allowed")
	}
	if svc.IsAllowed("/etc/passwd") {
		t.Fatalf("/etc/passwd must not be allowed")
	}
	if svc.IsAllowed("../../etc/passwd") {
		t.Fatalf("relative traversal must not be allowed")
	}
}

// -----------------------------------------------------------------------
// Context cancellation
// -----------------------------------------------------------------------

func TestBrowseHonorsContextCancellation(t *testing.T) {
	t.Parallel()
	root := canonicalOf(t, t.TempDir())
	svc := newTestService(t, root)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := svc.Browse(ctx, root, false)
	if err == nil {
		t.Fatalf("expected cancellation error")
	}
}

// TestFSErrorMessageFallbackDoesNotLeakUnderlyingError pins the
// defense-in-depth behaviour of FSError.Error(): when a future caller
// constructs an FSError with Err set but Message empty, the user-visible
// string must be the safe-default fallback, never the raw syscall text
// from e.Err.Error(). This prevents a server-internals leak through the
// HTTP error path even if a new construction site forgets to set Message.
func TestFSErrorMessageFallbackDoesNotLeakUnderlyingError(t *testing.T) {
	t.Parallel()

	// Underlying error contains text that resembles a host-internal path
	// or syscall message; the fallback must not echo it.
	leakyUnderlying := errors.New("open /etc/shadow: permission denied: secret-host-detail")
	e := &FSError{
		Kind:    FSErrKindPermission,
		Op:      "stat",
		Message: "",
		Err:     leakyUnderlying,
	}

	got := e.Error()
	const want = "filesystem operation failed"
	if got != want {
		t.Fatalf("FSError.Error() with empty Message = %q, want %q (must not echo underlying error)", got, want)
	}

	if strings.Contains(got, "/etc/shadow") || strings.Contains(got, "secret-host-detail") {
		t.Fatalf("FSError.Error() leaked underlying error text: %q", got)
	}

	// Sanity: when Message IS set, that message wins (existing contract).
	e2 := &FSError{Message: "permission denied", Err: leakyUnderlying}
	if got := e2.Error(); got != "permission denied" {
		t.Fatalf("FSError.Error() with Message set = %q, want %q", got, "permission denied")
	}

	// Sanity: nil receiver returns empty string.
	var nilErr *FSError
	if got := nilErr.Error(); got != "" {
		t.Fatalf("nil FSError.Error() = %q, want empty", got)
	}

	// Sanity: errors.Is/As traversal still reaches the underlying error
	// even though the message is hidden.
	if !errors.Is(e, leakyUnderlying) {
		t.Fatalf("errors.Is must still match the wrapped underlying error after fallback fix")
	}
}

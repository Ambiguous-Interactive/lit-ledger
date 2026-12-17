package db

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestResolveLocalDBPath exercises the plain-path pass-through and
// `file:` URI decoding branches of resolveLocalDBPath. Error cases (in-
// memory URIs, non-local hosts, empty path) are pinned so callers get a
// stable contract for what ResolveLocalDBPath rejects.
func TestResolveLocalDBPath(t *testing.T) {
	t.Parallel()

	// Drive-letter strip is Windows-only: on Unix a `/a:/foo` path is a
	// legal POSIX filename (colon is not a separator), so the URI path
	// must pass through unchanged. Two variants of the drive-letter
	// expectations cover both OSes.
	driveLetterUpperWant := "/C:/Users/db.sqlite"
	driveLetterLowerWant := "/c:/Users/db.sqlite"
	if runtime.GOOS == "windows" {
		driveLetterUpperWant = "C:/Users/db.sqlite"
		driveLetterLowerWant = "c:/Users/db.sqlite"
	}

	cases := []struct {
		name      string
		input     string
		want      string
		wantErr   bool
		errSubstr string
	}{
		{name: "plain unix path", input: "/tmp/db.sqlite", want: "/tmp/db.sqlite"},
		{name: "plain windows path forward slash", input: "C:/Users/db.sqlite", want: "C:/Users/db.sqlite"},
		// Backslash paths pass through unchanged — resolveLocalDBPath does
		// no normalization of its own. The caller is expected to either
		// stat via os.Stat (which understands backslashes on Windows) or
		// hand the same string to BuildFileURI which normalizes internally.
		{name: "plain windows path backslash", input: `C:\Users\db.sqlite`, want: `C:\Users\db.sqlite`},
		{name: "file URI unix absolute", input: "file:///tmp/db.sqlite", want: "/tmp/db.sqlite"},
		{name: "file URI with percent-encoded space", input: "file:///tmp/my%20db.sqlite", want: "/tmp/my db.sqlite"},
		{name: "file URI windows drive-letter", input: "file:///C:/Users/db.sqlite", want: driveLetterUpperWant},
		{name: "file URI lowercase windows drive", input: "file:///c:/Users/db.sqlite", want: driveLetterLowerWant},
		{name: "file URI localhost host", input: "file://localhost/tmp/db.sqlite", want: "/tmp/db.sqlite"},
		{name: "file URI mixed-case LOCALHOST", input: "file://LocalHost/tmp/db.sqlite", want: "/tmp/db.sqlite"},
		{name: "file URI with query preserved outside path", input: "file:///tmp/db.sqlite?mode=ro", want: "/tmp/db.sqlite"},
		{name: "file uri memory form", input: "file::memory:", wantErr: true, errSubstr: "in-memory"},
		{name: "file uri opaque", input: "file:mydb", wantErr: true, errSubstr: "in-memory"},
		{name: "file uri non-local host", input: "file://remote.example.com/tmp/db.sqlite", wantErr: true, errSubstr: "non-local"},
		{name: "file uri empty path", input: "file://", wantErr: true, errSubstr: "empty path"},
		// file:?mode=memory parses to Opaque="", Path="", RawQuery="mode=memory".
		// Rejected as an unsupported SHM / in-memory DSN form rather than
		// falling into the generic empty-path branch so the error message
		// names the real problem operators will see in logs.
		{name: "file uri shm memory query", input: "file:?mode=memory", wantErr: true, errSubstr: "SHM/memory"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolveLocalDBPath(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ResolveLocalDBPath(%q) err = nil, want substring %q", tc.input, tc.errSubstr)
				}
				if !strings.Contains(err.Error(), tc.errSubstr) {
					t.Fatalf("ResolveLocalDBPath(%q) err = %q, want substring %q", tc.input, err.Error(), tc.errSubstr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveLocalDBPath(%q) unexpected err: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("ResolveLocalDBPath(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}

	// Explicit OS-dependency pin: `file:///a:/foo.db` on Unix must survive
	// unchanged because `/a:/foo.db` is a legal POSIX path (colon is not
	// a separator on Unix). Only on Windows is the single leading slash
	// stripped to produce the canonical drive-letter form. Without the
	// runtime.GOOS gate in resolveLocalDBPath, the drive-letter strip
	// would misidentify any `/X:/foo` shape as Windows and corrupt the
	// filename silently.
	t.Run("drive-letter strip is OS-dependent", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			got, err := ResolveLocalDBPath("file:///C:/Users/db.sqlite")
			if err != nil {
				t.Fatalf("ResolveLocalDBPath(windows drive URI) err = %v", err)
			}
			if got != "C:/Users/db.sqlite" {
				t.Fatalf("ResolveLocalDBPath(windows drive URI) = %q, want %q", got, "C:/Users/db.sqlite")
			}
			return
		}

		// Non-Windows: colon is a legal POSIX filename character, so
		// the leading slash stays and the path is returned verbatim.
		got, err := ResolveLocalDBPath("file:///a:/foo.db")
		if err != nil {
			t.Fatalf("ResolveLocalDBPath(unix colon URI) err = %v", err)
		}
		if got != "/a:/foo.db" {
			t.Fatalf("ResolveLocalDBPath(unix colon URI) = %q, want %q (Unix path with colon must not be stripped)", got, "/a:/foo.db")
		}
	})
}

// TestStatLocalDBPath exercises the os.Stat + regular-file guard and the
// URI round-trip property: stating via a `file:///<tmpdir>/db` URI must
// succeed against a real file on disk. This is the regression test that
// fails before the resolve+stat refactor and passes after.
func TestStatLocalDBPath(t *testing.T) {
	t.Parallel()

	t.Run("existing regular file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "real.db")
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		local, err := StatLocalDBPath(path)
		if err != nil {
			t.Fatalf("StatLocalDBPath(%q) err = %v", path, err)
		}
		if local != path {
			t.Errorf("StatLocalDBPath local = %q, want %q", local, path)
		}
	})

	t.Run("missing path surfaces does-not-exist", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "missing.db")
		_, err := StatLocalDBPath(path)
		if err == nil {
			t.Fatal("StatLocalDBPath(missing) err = nil, want error")
		}
		if !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("StatLocalDBPath(missing) err = %q, want substring 'does not exist'", err.Error())
		}
	})

	t.Run("directory rejected", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		_, err := StatLocalDBPath(dir)
		if err == nil {
			t.Fatalf("StatLocalDBPath(%q) err = nil, want non-regular-file error", dir)
		}
		if !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("StatLocalDBPath(dir) err = %q, want substring 'not a regular file'", err.Error())
		}
	})

	t.Run("plain path containing space", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		spacedDir := filepath.Join(dir, "db dir")
		if err := os.MkdirAll(spacedDir, 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		path := filepath.Join(spacedDir, "real.db")
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if local, err := StatLocalDBPath(path); err != nil {
			t.Fatalf("StatLocalDBPath(spaced) err = %v", err)
		} else if local != path {
			t.Errorf("StatLocalDBPath(spaced) local = %q, want %q", local, path)
		}
	})

	// The key regression: a `file:` URI pointing at a real file must
	// stat cleanly. Before the resolve+stat refactor this case would
	// fail with `os.Stat` error "no such file or directory" because the
	// URI was handed to os.Stat verbatim.
	t.Run("file URI round-trip with real file", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("file:// URI round-trip uses Unix-style paths")
		}
		dir := t.TempDir()
		path := filepath.Join(dir, "uri-rt.db")
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		uri := "file://" + path
		local, err := StatLocalDBPath(uri)
		if err != nil {
			t.Fatalf("StatLocalDBPath(%q) err = %v", uri, err)
		}
		if local != path {
			t.Errorf("StatLocalDBPath(uri) local = %q, want %q", local, path)
		}
	})

	// Error messages must name the ORIGINAL caller-supplied path, not
	// the resolved local path. Operators grep logs for the value they
	// configured (e.g. `file:///tmp/app.db`), not the post-resolve form
	// (`/tmp/app.db`). This pins that contract.
	t.Run("file URI pointing at missing path", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("file:// URI missing-path test uses Unix-style paths")
		}
		missing := filepath.Join(t.TempDir(), "nope.db")
		uri := "file://" + missing
		_, err := StatLocalDBPath(uri)
		if err == nil {
			t.Fatal("StatLocalDBPath(file://missing) err = nil, want error")
		}
		if !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("err = %q, want substring 'does not exist'", err.Error())
		}
		// Error message must contain the URI the caller passed, NOT the
		// resolved local filesystem path — operators grep for what they
		// configured.
		if !strings.Contains(err.Error(), uri) {
			t.Fatalf("err = %q, want to contain original URI %q", err.Error(), uri)
		}
	})

	t.Run("rejects in-memory URI", func(t *testing.T) {
		t.Parallel()
		_, err := StatLocalDBPath("file::memory:")
		if err == nil {
			t.Fatal("StatLocalDBPath(file::memory:) err = nil, want error")
		}
		if !strings.Contains(err.Error(), "in-memory") {
			t.Fatalf("err = %q, want substring 'in-memory'", err.Error())
		}
	})
}

package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBuildFileURI exercises buildFileURI across Unix, Windows, UNC, and
// relative path shapes. Expected values were verified empirically against
// Go's net/url encoder - in particular, Go's URL encoder percent-escapes
// space, '?', and '#' in the path component but leaves ':' and '/' alone.
func TestBuildFileURI(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		path  string
		query string
		want  string
	}{
		{"simple unix", "/tmp/db.sqlite", "x=1", "file:///tmp/db.sqlite?x=1"},
		{"unix with space", "/tmp/my db.sqlite", "x=1", "file:///tmp/my%20db.sqlite?x=1"},
		{"unix with question mark", "/tmp/db?v=1.sqlite", "x=1", "file:///tmp/db%3Fv=1.sqlite?x=1"},
		{"unix with hash", "/tmp/db#tag.sqlite", "x=1", "file:///tmp/db%23tag.sqlite?x=1"},
		{"windows drive letter forward slash", "C:/Users/db.sqlite", "x=1", "file:///C:/Users/db.sqlite?x=1"},
		{"windows drive letter backslash", `C:\Users\db.sqlite`, "x=1", "file:///C:/Users/db.sqlite?x=1"},
		{"windows path with space", `C:\Users\Admin\my db.sqlite`, "x=1", "file:///C:/Users/Admin/my%20db.sqlite?x=1"},
		{"empty query", "/tmp/db.sqlite", "", "file:///tmp/db.sqlite"},
		// UNC paths produce file:////server/share/... (four slashes). This is
		// a best-effort serialization: the helper does not crash, and the
		// quadruple-slash form is what Go's url.URL emits for paths starting
		// with `//`. SQLite's acceptance on Windows is not guaranteed here;
		// callers needing UNC support should normalize upstream.
		{"unc path", `\\server\share\db.sqlite`, "x=1", "file:////server/share/db.sqlite?x=1"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := buildFileURI(tc.path, tc.query)
			if got != tc.want {
				t.Fatalf("buildFileURI(%q, %q) = %q, want %q", tc.path, tc.query, got, tc.want)
			}
		})
	}
}

// TestBuildDSNWindowsPathProducesCanonicalURI is a regression guard for the
// Windows DSN bug where url.URL{OmitHost: true} produced
// file:C:%5CUsers%5Cdb.sqlite (backslashes percent-encoded, no leading
// slash). A canonical SQLite file URI for a Windows path must contain
// file:///C:/ with forward slashes.
func TestBuildDSNWindowsPathProducesCanonicalURI(t *testing.T) {
	t.Parallel()
	dsn := buildDSN(`C:\Users\db.sqlite`, false)
	if !strings.HasPrefix(dsn, "file:///C:/Users/db.sqlite?") {
		t.Fatalf("buildDSN windows DSN = %q, want prefix file:///C:/Users/db.sqlite?", dsn)
	}
	if strings.Contains(dsn, "%5C") {
		t.Fatalf("buildDSN windows DSN = %q, must not contain URL-encoded backslashes (%%5C)", dsn)
	}
}

// TestBuildDSNRoundTripOpensWithSQLite is the real end-to-end check: the DSN
// produced by buildDSN for a concrete filesystem path must be accepted by
// modernc.org/sqlite. This is the property that actually matters; unit
// tests on the string form are a proxy.
func TestBuildDSNRoundTripOpensWithSQLite(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "round-trip.db")
	database, err := NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB(%q) returned unexpected error: %v", dbPath, err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})
}

// TestBuildFileURIResolvesRelativePath verifies that a relative path is
// resolved to absolute before URI encoding. Otherwise Go's url.URL would
// serialize the first segment as the host (file://data/lit-ledger.db),
// which modernc.org/sqlite rejects with an out-of-memory error.
func TestBuildFileURIResolvesRelativePath(t *testing.T) {
	t.Parallel()
	// A relative path should be resolved to an absolute path before URI
	// encoding, so the serialized form is file:///<abs>/db.sqlite rather
	// than file://db.sqlite (which modernc.org/sqlite rejects).
	got := buildFileURI("some_relative_file.db", "x=1")
	if !strings.HasPrefix(got, "file:///") {
		t.Fatalf("buildFileURI(relative) = %q, want prefix file:///", got)
	}
	if !strings.Contains(got, "some_relative_file.db") {
		t.Fatalf("buildFileURI(relative) = %q, want to contain the filename", got)
	}
	if !strings.HasSuffix(got, "?x=1") {
		t.Fatalf("buildFileURI(relative) = %q, want query suffix ?x=1", got)
	}
}

// TestBuildDSNRoundTripAcceptsRelativePath is the regression that would hit
// default-config startup: NewDB must accept the relative dbPath produced by
// config.Load() (default "data/lit-ledger.db"). This test mutates the
// process working directory and therefore does NOT use t.Parallel().
func TestBuildDSNRoundTripAcceptsRelativePath(t *testing.T) {
	// Change to a writable temp dir so the relative path resolves there.
	tmp := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	database, err := NewDB("rel.db", 1)
	if err != nil {
		t.Fatalf("NewDB with relative path failed: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close returned unexpected error: %v", err)
		}
	})
}

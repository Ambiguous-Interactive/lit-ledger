package db

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

func assertOwnerOnlyDirMode(t *testing.T, dir string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		return
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat(%q) returned error: %v", dir, err)
	}

	perm := info.Mode().Perm()
	if perm&0o077 != 0 {
		t.Fatalf("directory %q mode = %04o, want owner-only permissions", dir, perm)
	}
}

func TestNewDB(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := NewDB(dbPath, 4)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	if database.Writer() == nil {
		t.Error("Writer() returned nil")
	}
	if database.Reader() == nil {
		t.Error("Reader() returned nil")
	}
}

func TestNewDBCreatesMissingParentDirectory(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dbPath := filepath.Join(root, "nested", "deeper", "test.db")
	dbDir := filepath.Dir(dbPath)

	testutil.AssertPathDoesNotExist(t, dbDir, "expected db parent dir to not exist before NewDB")

	database, err := NewDB(dbPath, 2)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	info, err := os.Stat(dbDir)
	if err != nil {
		t.Fatalf("expected db parent %q to exist after NewDB: %v", dbDir, err)
	}
	if !info.IsDir() {
		t.Fatalf("expected %q to be a directory", dbDir)
	}
	assertOwnerOnlyDirMode(t, dbDir)
}

func TestNewDBWriterPoolHasOneConnection(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := NewDB(dbPath, 4)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	stats := database.Writer().Stats()
	if stats.MaxOpenConnections != 1 {
		t.Errorf("writer MaxOpenConnections = %d, want 1", stats.MaxOpenConnections)
	}
}

func TestNewDBReaderPoolSize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		readers int
	}{
		{name: "1 reader", readers: 1},
		{name: "4 readers", readers: 4},
		{name: "8 readers", readers: 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dbPath := filepath.Join(t.TempDir(), "test.db")
			database, err := NewDB(dbPath, tt.readers)
			if err != nil {
				t.Fatalf("NewDB(%d readers) returned unexpected error: %v", tt.readers, err)
			}
			t.Cleanup(func() {
				if err := database.Close(); err != nil {
					t.Errorf("Close() returned unexpected error: %v", err)
				}
			})

			stats := database.Reader().Stats()
			if stats.MaxOpenConnections != tt.readers {
				t.Errorf("reader MaxOpenConnections = %d, want %d", stats.MaxOpenConnections, tt.readers)
			}
		})
	}
}

func TestNewDBPragmasApplied(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := NewDB(dbPath, 2)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned unexpected error: %v", err)
		}
	})

	// Verify WAL journal mode on the reader pool.
	var journalMode string
	if err := database.Reader().QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("querying journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Errorf("journal_mode = %q, want %q", journalMode, "wal")
	}

	// Verify foreign keys are enabled.
	var foreignKeys int
	if err := database.Reader().QueryRow("PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("querying foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Errorf("foreign_keys = %d, want 1", foreignKeys)
	}

	// Verify busy_timeout.
	var busyTimeout int
	if err := database.Reader().QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("querying busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busyTimeout)
	}
}

func TestNewDBRejectsInvalidPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		buildPath     func(t *testing.T) string
		wantFragments []string
	}{
		{
			name: "db path points to existing directory",
			buildPath: func(t *testing.T) string {
				t.Helper()

				dbPath := filepath.Join(t.TempDir(), "db-dir")
				if err := os.Mkdir(dbPath, 0o755); err != nil {
					t.Fatalf("Mkdir(%q): %v", dbPath, err)
				}
				return dbPath
			},
			wantFragments: []string{"pinging writer db"},
		},
		{
			name: "db parent path is a file",
			buildPath: func(t *testing.T) string {
				t.Helper()

				base := t.TempDir()
				blocker := filepath.Join(base, "blocker")
				if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
					t.Fatalf("creating blocker file: %v", err)
				}

				return filepath.Join(blocker, "nested", "test.db")
			},
			wantFragments: []string{"creating database parent directory"},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dbPath := tc.buildPath(t)
			_, err := NewDB(dbPath, 1)
			if err == nil {
				t.Fatalf("NewDB(%q) expected error", dbPath)
			}

			for _, fragment := range tc.wantFragments {
				if !strings.Contains(err.Error(), fragment) {
					t.Fatalf("NewDB(%q) error = %q, want fragment %q", dbPath, err.Error(), fragment)
				}
			}
		})
	}
}

// TestBuildFileURIAcceptsFilePrefix verifies that a `file:`-prefixed input
// is passed through verbatim, with rawQuery appended to any existing query
// string. Without the pass-through guard, filepath.Abs would mangle
// inputs like `file:/foo` into `<cwd>/file:/foo`.
func TestBuildFileURIAcceptsFilePrefix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		input   string
		extra   string
		want    string
		wantSub string
	}{
		{
			name:  "file uri absolute unix preserved",
			input: "file:///tmp/existing.db",
			extra: "mode=ro",
			want:  "file:///tmp/existing.db?mode=ro",
		},
		{
			name:  "file uri with existing query is merged",
			input: "file:///tmp/existing.db?cache=shared",
			extra: "mode=ro",
			want:  "file:///tmp/existing.db?cache=shared&mode=ro",
		},
		{
			name:  "file memory uri preserved",
			input: "file::memory:",
			extra: "mode=ro",
			want:  "file::memory:?mode=ro",
		},
		{
			name:    "uppercase FILE scheme accepted case-insensitively",
			input:   "FILE:///tmp/existing.db",
			extra:   "mode=ro",
			wantSub: "mode=ro",
		},
		{
			name:  "empty extra leaves existing query intact",
			input: "file:///tmp/existing.db?cache=shared",
			extra: "",
			want:  "file:///tmp/existing.db?cache=shared",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := buildFileURI(tc.input, tc.extra)
			if tc.want != "" && got != tc.want {
				t.Fatalf("buildFileURI(%q, %q) = %q, want %q", tc.input, tc.extra, got, tc.want)
			}
			if tc.wantSub != "" && !strings.Contains(got, tc.wantSub) {
				t.Fatalf("buildFileURI(%q, %q) = %q, want substring %q", tc.input, tc.extra, got, tc.wantSub)
			}
			// Non-negotiable: the helper must not mangle a URI by
			// running filepath.Abs on it. No buildFileURI output for
			// a file:-prefixed input may contain the current working
			// directory as a prefix.
			cwd, err := os.Getwd()
			if err == nil && cwd != "" && cwd != "/" && strings.HasPrefix(got, "file://"+cwd) {
				t.Fatalf("buildFileURI(%q) appears to have been run through filepath.Abs: got %q", tc.input, got)
			}
		})
	}
}

// TestBuildFileURIWindowsDriveRelative exercises the drive-relative path
// fix. A Windows path of the form `C:foo` is NOT absolute — only `C:/foo`
// and `C:\foo` are. The helper must route drive-relative inputs through
// filepath.Abs just like any other relative path so the resulting URI is
// well-formed rather than garbage. On non-Windows hosts filepath.Abs
// treats `C:foo` as a plain relative path, which is the correct behavior.
func TestBuildFileURIWindowsDriveRelative(t *testing.T) {
	t.Parallel()

	// On any platform, the drive-relative input must NOT round-trip as
	// file:///C:foo?x=1 (which has no leading slash between the drive
	// letter and the filename and is therefore malformed).
	got := buildFileURI("C:foo", "x=1")
	if strings.HasPrefix(got, "file:///C:foo") {
		t.Fatalf("buildFileURI(%q) = %q, want drive-relative input to be routed through filepath.Abs (not treated as absolute)", "C:foo", got)
	}
	if !strings.HasPrefix(got, "file:///") {
		t.Fatalf("buildFileURI(%q) = %q, want prefix file:///", "C:foo", got)
	}
	if !strings.HasSuffix(got, "?x=1") {
		t.Fatalf("buildFileURI(%q) = %q, want query suffix ?x=1", "C:foo", got)
	}

	// Absolute drive paths (C:/foo and C:\foo) should remain absolute —
	// they are not rewritten by filepath.Abs.
	abs := buildFileURI(`C:\abs\db.sqlite`, "x=1")
	if abs != "file:///C:/abs/db.sqlite?x=1" {
		t.Fatalf("buildFileURI(%q) = %q, want file:///C:/abs/db.sqlite?x=1", `C:\abs\db.sqlite`, abs)
	}

	// Bare `C:` (root of drive) remains absolute.
	bare := buildFileURI("C:", "x=1")
	if bare != "file:///C:?x=1" {
		t.Fatalf("buildFileURI(%q) = %q, want file:///C:?x=1", "C:", bare)
	}
}

// TestOpenReadOnlyRejectsNonExistentPath verifies the stat-guard: callers
// that pass a missing path get a clear error instead of the driver
// silently creating an empty file and returning success.
func TestOpenReadOnlyRejectsNonExistentPath(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "does-not-exist.db")
	_, err := OpenReadOnly(context.Background(), missing)
	if err == nil {
		t.Fatalf("OpenReadOnly(%q) returned nil err; want non-existent-file error", missing)
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("OpenReadOnly(%q) err = %q, want substring %q", missing, err.Error(), "does not exist")
	}

	// And the crucial property: OpenReadOnly must NOT create an empty
	// file at the missing path as a side effect.
	testutil.AssertPathDoesNotExist(t, missing, "OpenReadOnly must not create the target file on ENOENT")
}

// TestOpenReadOnlyRejectsNonRegularFile verifies the non-regular-file
// guard: directories, sockets, and devices must be rejected rather than
// handed to the SQLite driver.
func TestOpenReadOnlyRejectsNonRegularFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	_, err := OpenReadOnly(context.Background(), dir)
	if err == nil {
		t.Fatalf("OpenReadOnly(%q) returned nil err; want non-regular-file error", dir)
	}
	if !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("OpenReadOnly(%q) err = %q, want substring %q", dir, err.Error(), "not a regular file")
	}
}

// TestOpenReadOnlyDoesNotCreateFile is a tighter sibling to
// TestOpenReadOnlyRejectsNonExistentPath: it verifies the precise side
// effect the stat-guard exists to prevent. Prior to the guard, the
// modernc.org/sqlite driver would create an empty file even in mode=ro,
// which masked a missing-file bug and left a 0-byte artifact on disk.
//
// The check is a single before/after directory-listing diff. A diff is
// strictly stronger than a per-suffix stat loop: it catches the target
// path, every sidecar (-wal, -shm, -journal), AND any stray scratch
// file SQLite or future code might add — all without relying on the
// OS-dependent semantics of os.Stat for non-existent paths. (We tried
// pairing the diff with a per-suffix sub-table; the sub-table only ran
// when the diff already proved no new files existed, making it dead
// code in the only failure mode it claimed to diagnose.)
func TestOpenReadOnlyDoesNotCreateFile(t *testing.T) {
	t.Parallel()

	parent := filepath.Join(t.TempDir(), "nested", "subdir")
	if err := os.MkdirAll(parent, ownerOnlyDirPerm); err != nil {
		t.Fatalf("MkdirAll(%q): %v", parent, err)
	}
	// Seed a sentinel so the before/after diff is meaningfully testing
	// inequality in the regression case (an empty before vs empty after
	// is technically equal but says nothing about the comparison). The
	// sentinel's content is also captured below — DirSnapshot lists
	// basenames only, so a regression that opened the sentinel for write
	// (truncating it in place) would slip past the entry-name diff. The
	// content check closes that gap.
	sentinel := filepath.Join(parent, "sentinel.keep")
	sentinelContent := []byte("lit-ledger-test-sentinel")
	if err := os.WriteFile(sentinel, sentinelContent, 0o600); err != nil {
		t.Fatalf("WriteFile(sentinel): %v", err)
	}
	before := testutil.DirSnapshot(t, parent)

	missing := filepath.Join(parent, "still-missing.db")
	_, err := OpenReadOnly(context.Background(), missing)
	if err == nil {
		t.Fatalf("OpenReadOnly(%q) returned nil err; want error", missing)
	}

	after := testutil.DirSnapshot(t, parent)
	if !slices.Equal(before, after) {
		t.Fatalf("OpenReadOnly(%q) mutated parent dir entries; before=%v after=%v err=%v (goos=%s)",
			missing, before, after, err, runtime.GOOS)
	}
	// Pin sentinel content too: a basename-only diff would miss an
	// in-place truncate or rewrite, which is the most plausible shape
	// for a future SQLite-driver regression that opens an existing
	// neighbor by mistake.
	got, readErr := os.ReadFile(sentinel)
	if readErr != nil {
		t.Fatalf("re-reading sentinel after OpenReadOnly: %v", readErr)
	}
	if !slices.Equal(got, sentinelContent) {
		t.Fatalf("OpenReadOnly mutated sentinel content; want=%q got=%q (goos=%s)",
			sentinelContent, got, runtime.GOOS)
	}
}

// TestOpenReadOnlyOpensExistingFile is the positive-case round trip: an
// existing SQLite database file opens cleanly in read-only mode. This is
// the property that would silently break if the stat-guard were too
// aggressive.
func TestOpenReadOnlyOpensExistingFile(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "existing.db")
	// Create a real SQLite DB at the path.
	w, err := NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB(%q) err = %v", dbPath, err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("writer close: %v", err)
	}

	conn, err := OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly(%q) returned unexpected error: %v", dbPath, err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("closing ro conn: %v", err)
		}
	})
}

// TestOpenReadOnlyAcceptsFileURI verifies that OpenReadOnly accepts a
// `file:` URI pointing at a real database file. The previous stat guard
// ran os.Stat on the raw URI and failed. The resolveLocalDBPath refactor
// extracts a plain filesystem path from the URI; the resolved local path
// is then forwarded to BuildFileURI, which re-encodes it as a canonical
// file URI for the DSN. Net effect: user URI → local path → canonical
// file URI, using the normalized path consistently for both the stat
// check and the DSN build.
//
// The "no file was created with the URI as its name" property is
// verified by enumerating the parent directory rather than by statting
// the URI string. Statting a `file:///...` string is OS-dependent:
// POSIX returns ENOENT (caught by os.IsNotExist), Windows returns
// ERROR_INVALID_NAME (not caught — the original failure mode in CI run
// 65284513845). The directory probe is platform-agnostic.
//
// Scope of the probe: it catches a literal-URI filename — the exact
// regression class triggered by handing the URI verbatim to the SQLite
// driver. It does NOT catch a deeper mis-parse (e.g. mkdir of "C:/" on
// POSIX, or directory creation mirroring the URI structure); those
// failure modes would surface as the OpenReadOnly call itself returning
// an error, since the resolved local path would no longer match the
// real file. Combined: this test pins the direct-create regression and
// any deeper regression is caught by the t.Fatalf on the OpenReadOnly
// error return.
func TestOpenReadOnlyAcceptsFileURI(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "uri-ro.db")
	w, err := NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB(%q) err = %v", dbPath, err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("writer close: %v", err)
	}

	// Snapshot the temp dir AFTER NewDB has written its expected files
	// (uri-ro.db and possibly -wal / -shm) so the after-listing diagnostic
	// shows only entries the URI-flavored OpenReadOnly call could have
	// produced.
	before := testutil.DirSnapshot(t, tmp)

	uri := testutil.LocalFileURI(dbPath)
	conn, err := OpenReadOnly(context.Background(), uri)
	if err != nil {
		t.Fatalf("OpenReadOnly(%q) err = %v (resolved local = %q, goos=%s)",
			uri, err, dbPath, runtime.GOOS)
	}
	t.Cleanup(func() { _ = conn.Close() })

	// No file in the temp dir should bear a URI-shaped name. Read-only
	// opens may touch SHM/WAL, so allow the AFTER set to be a superset
	// of BEFORE; what is forbidden is any entry whose basename matches
	// the URI shape — only possible if OpenReadOnly mis-parsed the URI
	// and handed it verbatim to the SQLite driver.
	after := testutil.DirSnapshot(t, tmp)
	for _, name := range after {
		if strings.HasPrefix(name, "file:") || strings.Contains(name, "://") {
			t.Fatalf("OpenReadOnly created a file whose name resembles the URI: %q\n  uri=%q\n  resolved local=%q\n  goos=%s\n  before=%v\n  after=%v",
				name, uri, dbPath, runtime.GOOS, before, after)
		}
	}
}

func TestClose(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	database, err := NewDB(dbPath, 2)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}

	// Ping both pools to ensure connections are established.
	if err := database.Writer().Ping(); err != nil {
		t.Fatalf("Writer().Ping() error: %v", err)
	}
	if err := database.Reader().Ping(); err != nil {
		t.Fatalf("Reader().Ping() error: %v", err)
	}

	if err := database.Close(); err != nil {
		t.Errorf("Close() returned unexpected error: %v", err)
	}
}

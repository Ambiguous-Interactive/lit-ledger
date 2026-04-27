package testutil

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// unixSocketPathBudget keeps test socket paths comfortably below the
// strictest common AF_UNIX path limits seen in CI (macOS is tighter than
// Linux). Tests using TempUnixSocketPath should never hit path-length
// bind failures due to t.TempDir() embedding long test names.
const unixSocketPathBudget = 96

// ShortTempDir returns a cleanup-managed temp dir with a short prefix so
// path-length-sensitive tests can build stable, portable filesystem paths.
func ShortTempDir(tb testing.TB, prefix string) string {
	tb.Helper()
	if prefix == "" {
		prefix = "lltmp-"
	}
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		tb.Fatalf("os.MkdirTemp(%q): %v", prefix, err)
	}
	tb.Cleanup(func() {
		_ = os.RemoveAll(dir)
	})
	return dir
}

// TempUnixSocketPath returns a short unix-socket path and registers cleanup
// for its backing temp directory.
func TempUnixSocketPath(tb testing.TB, socketFile string) string {
	tb.Helper()
	if socketFile == "" {
		socketFile = "sock"
	}
	if filepath.Base(socketFile) != socketFile {
		tb.Fatalf("socketFile must be a base name, got %q", socketFile)
	}
	socketPath := filepath.Join(ShortTempDir(tb, "llsock-"), socketFile)
	if len(socketPath) > unixSocketPathBudget {
		tb.Fatalf("unix socket path too long for portable tests: len=%d budget=%d path=%q goos=%s", len(socketPath), unixSocketPathBudget, socketPath, runtime.GOOS)
	}
	return socketPath
}

// MustListenUnixSocket listens on socketPath and fails the test with rich
// diagnostics on bind failures.
func MustListenUnixSocket(tb testing.TB, socketPath string) net.Listener {
	tb.Helper()
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		tb.Fatalf("net.Listen(\"unix\", %q): %v (goos=%s pathLen=%d)", socketPath, err, runtime.GOOS, len(socketPath))
	}
	return ln
}

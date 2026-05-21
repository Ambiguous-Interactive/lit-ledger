package testutil

import (
	"os"
	"runtime"
	"testing"
)

// RequireSymlink creates a symlink, skipping the test (not failing) when the
// platform cannot create symlinks (notably Windows without the symlink
// privilege/Developer Mode). The skip message includes GOOS and the
// underlying error for diagnostics.
func RequireSymlink(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		t.Skipf("symlinks unsupported on %s: %v", runtime.GOOS, err)
	}
}

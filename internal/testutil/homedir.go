package testutil

import (
	"testing"
)

// SetHomeDir points os.UserHomeDir() at dir for the duration of the test,
// across operating systems: it sets HOME (Unix), USERPROFILE (Windows), and
// home (plan9). Using a single env-var name (e.g. just HOME) is a common
// cross-platform test bug because os.UserHomeDir() consults USERPROFILE on
// Windows.
func SetHomeDir(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("home", dir) // plan9
}

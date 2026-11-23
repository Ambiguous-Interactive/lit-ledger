package calibre

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/wallstop/lit-ledger/internal/pathutil"
)

// ResolveLibraryFile returns the relative and absolute target paths under the
// canonical library root. In-root absolute symlinks are valid Calibre paths.
func ResolveLibraryFile(root, path string) (relative string, target string, err error) {
	safePath, ok := SafeRelativeLibraryPath(path)
	if !ok {
		return "", "", fmt.Errorf("unsafe Calibre file path %q", path)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", err
	}
	target, err = filepath.EvalSymlinks(filepath.Join(resolvedRoot, safePath))
	if err != nil {
		return "", "", err
	}
	if !pathutil.HasPathPrefix(target, resolvedRoot) {
		return "", "", fmt.Errorf("calibre file resolves outside its library root")
	}
	relative, err = filepath.Rel(resolvedRoot, target)
	return relative, target, err
}

// OpenLibraryFile opens a regular file under the pinned library root. A
// contained absolute symlink is opened through its resolved relative target.
func OpenLibraryFile(root *os.Root, path string) (*os.File, error) {
	relative, ok := SafeRelativeLibraryPath(path)
	if !ok {
		return nil, fmt.Errorf("unsafe Calibre file path %q", path)
	}
	info, err := root.Stat(relative)
	if err != nil {
		resolved, _, resolveErr := ResolveLibraryFile(root.Name(), relative)
		if resolveErr != nil {
			return nil, err
		}
		relative = resolved
		info, err = root.Stat(relative)
		if err != nil {
			return nil, err
		}
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("calibre file %q is not a regular file", path)
	}
	return root.Open(relative)
}

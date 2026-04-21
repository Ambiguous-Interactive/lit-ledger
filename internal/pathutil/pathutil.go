// Package pathutil provides shared path-comparison helpers that honour
// the case-insensitive semantics of NTFS (Windows) and APFS (macOS).
package pathutil

import (
	"path/filepath"
	"runtime"
	"strings"
)

// NormalizeKey returns a normalized key for path-equality and containment
// checks. The path is cleaned, then its separators are forced to forward
// slash so the returned key is deterministic across host operating systems
// (filepath.Clean emits `\` on Windows and `/` elsewhere), and finally
// lower-cased on Windows and Darwin where the default filesystems are
// case-insensitive.
//
// The returned value is intended purely for equality/containment comparison
// against other NormalizeKey outputs. It is NOT safe to feed back into
// os.Stat / os.Open on Windows — callers that need a filesystem-addressable
// path must retain the original input.
func NormalizeKey(path string) string {
	return normalizeKeyForGOOS(path, runtime.GOOS)
}

// normalizeKeyForGOOS is the GOOS-parameterised core of NormalizeKey. It is
// extracted so tests running on Linux CI can exercise the Windows and Darwin
// branches of the case-folding decision.
//
// Separator normalisation via filepath.ToSlash removes the host-OS
// dependency of filepath.Clean's separator choice so the key is a stable,
// portable comparison oracle.
func normalizeKeyForGOOS(path, goos string) string {
	key := filepath.ToSlash(filepath.Clean(path))
	if caseInsensitiveGOOS(goos) {
		key = strings.ToLower(key)
	}
	return key
}

// caseInsensitiveGOOS reports whether the given runtime.GOOS value identifies
// an operating system whose default filesystem is case-insensitive.
func caseInsensitiveGOOS(goos string) bool {
	return goos == "windows" || goos == "darwin"
}

// HasPathPrefix reports whether child is the same directory as root or is a
// descendant of root. Both inputs are normalised to absolute, case-comparable
// form before the containment check.
func HasPathPrefix(child, root string) bool {
	absChild, err := filepath.Abs(child)
	if err != nil {
		return false
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	childKey := NormalizeKey(absChild)
	rootKey := NormalizeKey(absRoot)
	if childKey == rootKey {
		return true
	}
	// Both sides of the comparison come from NormalizeKey, which emits
	// `/`-separated keys on every host OS. Use `/` directly here rather
	// than filepath.Separator (which is `\` on Windows) so the boundary
	// check matches the key format.
	rootWithSep := rootKey
	if !strings.HasSuffix(rootWithSep, "/") {
		rootWithSep += "/"
	}
	return strings.HasPrefix(childKey, rootWithSep)
}

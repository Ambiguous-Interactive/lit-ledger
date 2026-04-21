//go:build windows

package services

import "os"

// isReadable reports whether path is readable. Best-effort: opens the file
// (or directory) for reading and immediately closes it. Mirrors the Unix
// behavior in spirit — neither implementation accounts for ACLs.
func isReadable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// isWritable reports whether path looks writable on Windows. This is a
// best-effort UI hint, NOT a security check. We inspect the owner-write
// bit, which Go's os package derives from FILE_ATTRIBUTE_READONLY. Two
// known gaps:
//  1. On directories, FILE_ATTRIBUTE_READONLY is largely cosmetic —
//     Windows allows creating files in "readonly" directories. We'll
//     report writable in that case even when ACLs deny create.
//  2. Neither this nor the Unix side accounts for ACLs (NTFS DACLs,
//     POSIX ACLs). A probe-file approach would be more accurate but
//     carries mtime and audit-log side effects on every Browse listing.
//
// Callers must treat the result as a UI hint; the backend re-checks on
// write.
func isWritable(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().Perm()&0o200 != 0
}

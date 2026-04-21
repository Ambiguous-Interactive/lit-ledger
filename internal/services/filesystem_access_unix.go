//go:build unix

package services

import "golang.org/x/sys/unix"

// isReadable reports whether the calling process can read path. Best-effort:
// unix.Access uses the real (not effective) UID/GID and ignores POSIX ACLs.
func isReadable(path string) bool {
	return unix.Access(path, unix.R_OK) == nil
}

// isWritable reports whether the calling process can write path. Same
// best-effort caveats as isReadable.
func isWritable(path string) bool {
	return unix.Access(path, unix.W_OK) == nil
}

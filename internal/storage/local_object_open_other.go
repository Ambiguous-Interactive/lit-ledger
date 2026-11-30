//go:build !unix

package storage

import "os"

// OpenRootFileReadOnly opens name under root for reading.
// The caller checks the opened handle's file type and closes it.
func OpenRootFileReadOnly(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}

//go:build unix

package storage

import (
	"os"

	"golang.org/x/sys/unix"
)

// OpenRootFileReadOnly opens name under root without waiting for a FIFO writer.
// The caller checks the opened handle's file type and closes it.
func OpenRootFileReadOnly(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK, 0)
}

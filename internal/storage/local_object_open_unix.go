//go:build unix

package storage

import (
	"os"

	"golang.org/x/sys/unix"
)

func openLocalObject(root *os.Root, name string) (*os.File, error) {
	// A FIFO must open before we can reject it by inspecting the opened handle.
	return root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK, 0)
}

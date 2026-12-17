//go:build unix && !aix

package storage

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func tryLockUploadFile(file *os.File) (func() error, error) {
	fd := int(file.Fd())
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrUploadStageBusy
		}
		return nil, fmt.Errorf("storage: locking upload stage: %w", err)
	}
	return func() error { return unix.Flock(fd, unix.LOCK_UN) }, nil
}

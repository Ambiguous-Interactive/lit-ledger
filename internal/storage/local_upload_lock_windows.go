package storage

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func tryLockUploadFile(file *os.File) (func() error, error) {
	handle := windows.Handle(file.Fd())
	var region windows.Overlapped
	err := windows.LockFileEx(handle, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &region)
	if err != nil {
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrUploadStageBusy
		}
		return nil, fmt.Errorf("storage: locking upload stage: %w", err)
	}
	return func() error { return windows.UnlockFileEx(handle, 0, 1, 0, &region) }, nil
}

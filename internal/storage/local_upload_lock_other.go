//go:build (!unix && !windows) || aix

package storage

import (
	"errors"
	"os"
)

func tryLockUploadFile(_ *os.File) (func() error, error) {
	return nil, errors.New("storage: local upload staging locks are unavailable on this platform")
}

package supervisor

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

type noopDriver struct{}

func (noopDriver) Ensure(context.Context, string) (bool, string, string, error) {
	return false, "", "", nil
}

func (noopDriver) Stop(context.Context, string) error {
	return nil
}

func (noopDriver) Restart(context.Context, string) error {
	return nil
}

func (noopDriver) Status(context.Context, string) (bool, string, string, error) {
	return false, "", "", nil
}

func (noopDriver) Ping(context.Context) error {
	return nil
}

func TestListenSocketDirChmodPolicyStrictFailsOnPermissionError(t *testing.T) {
	t.Parallel()

	dir := testutil.ShortTempDir(t, "llpolicy-")
	parent := filepath.Join(dir, "run", "lit-ledger")
	socket := filepath.Join(parent, "supervisor.sock")

	srv := NewServerWithConfig(noopDriver{}, []string{"calibre"}, ServerConfig{
		SocketDirChmodPolicy: SocketDirChmodPolicyStrict,
		chmodFn: func(path string, mode os.FileMode) error {
			if path == parent {
				return fs.ErrPermission
			}
			return os.Chmod(path, mode)
		},
	})

	err := srv.Listen(socket)
	if err == nil {
		t.Fatalf("Listen unexpectedly succeeded")
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("Listen error %v does not wrap permission error", err)
	}
	if !strings.Contains(err.Error(), "chmod socket dir") {
		t.Fatalf("Listen error %q does not mention socket-dir chmod", err)
	}
}

func TestListenSocketDirChmodPolicyRelaxedContinuesOnPermissionError(t *testing.T) {
	t.Parallel()

	dir := testutil.ShortTempDir(t, "llpolicy-")
	parent := filepath.Join(dir, "run", "lit-ledger")
	socket := filepath.Join(parent, "supervisor.sock")

	var logs bytes.Buffer
	srv := NewServerWithConfig(noopDriver{}, []string{"calibre"}, ServerConfig{
		SocketDirChmodPolicy: SocketDirChmodPolicyRelaxed,
		chmodFn: func(path string, mode os.FileMode) error {
			if path == parent {
				return fs.ErrPermission
			}
			return os.Chmod(path, mode)
		},
	})
	srv.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))

	if err := srv.Listen(socket); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("skipping unix socket listen on %s: %v", runtime.GOOS, err)
		}
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			t.Logf("Shutdown: %v", err)
		}
	})

	if _, err := os.Stat(socket); err != nil {
		t.Fatalf("Stat socket: %v", err)
	}
	if !strings.Contains(logs.String(), "continuing after parent socket-dir chmod permission error") {
		t.Fatalf("expected relaxed-mode warning log, got %q", logs.String())
	}
}

func TestListenSocketDirChmodPolicyRelaxedStillFailsSocketChmod(t *testing.T) {
	t.Parallel()

	dir := testutil.ShortTempDir(t, "llpolicy-")
	socket := filepath.Join(dir, "run", "lit-ledger", "supervisor.sock")

	srv := NewServerWithConfig(noopDriver{}, []string{"calibre"}, ServerConfig{
		SocketDirChmodPolicy: SocketDirChmodPolicyRelaxed,
		chmodFn: func(path string, mode os.FileMode) error {
			if path == socket {
				return fs.ErrPermission
			}
			return os.Chmod(path, mode)
		},
	})

	err := srv.Listen(socket)
	if runtime.GOOS == "windows" && err != nil && !errors.Is(err, fs.ErrPermission) {
		t.Skipf("skipping unix socket chmod assertion on %s: Listen failed before socket chmod path: %v", runtime.GOOS, err)
	}
	if err == nil {
		t.Fatalf("Listen unexpectedly succeeded")
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("Listen error %v does not wrap permission error", err)
	}
	if !strings.Contains(err.Error(), "supervisor: chmod ") {
		t.Fatalf("Listen error %q does not mention socket chmod", err)
	}
}

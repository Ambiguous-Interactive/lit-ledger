//go:build unix

package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestLocalProviderRejectsFIFOWithoutWaitingForWriter(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	provider, err := NewLocalProvider(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	const key = "library-asset-48f0df86-9a3b-4ff2-8df4-58fea9858b1a.epub"
	path := filepath.Join(root, key)
	if err := unix.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	result := make(chan error, 1)
	go func() {
		file, _, err := provider.OpenLibraryAsset(ctx, key)
		if file != nil {
			_ = file.Close()
		}
		result <- err
	}()
	select {
	case err := <-result:
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("opening FIFO returned %v, want ErrNotFound", err)
		}
	case <-time.After(time.Second):
		// Supply a writer on the regression path so a blocking open can exit.
		writer, err := os.OpenFile(path, os.O_WRONLY|unix.O_NONBLOCK, 0)
		if err == nil {
			select {
			case openErr := <-result:
				t.Logf("blocked open completed after supplying a FIFO writer: %v", openErr)
			case <-time.After(time.Second):
			}
			_ = writer.Close()
		}
		t.Fatal("opening FIFO blocked without a writer")
	}
}

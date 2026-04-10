package sync

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitForSignal(t *testing.T, ch <-chan struct{}, timeout time.Duration, desc string) {
	t.Helper()
	select {
	case <-ch:
		return
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for %s after %s", desc, timeout)
	}
}

func newTestFolderWatcher(t *testing.T, cfg FolderWatcherConfig, callback FileCallback) *FolderWatcher {
	t.Helper()

	w, err := NewFolderWatcher(cfg, callback)
	if err != nil {
		if strings.Contains(err.Error(), "too many open files") {
			t.Skip("skipping: inotify instances exhausted")
		}
		t.Fatalf("NewFolderWatcher() returned unexpected error: %v", err)
	}

	return w
}

func TestNewFolderWatcher_ValidatesCallback(t *testing.T) {
	t.Parallel()

	cfg := FolderWatcherConfig{
		FolderPath:   t.TempDir(),
		FilePatterns: "*.epub",
	}

	_, err := NewFolderWatcher(cfg, nil)
	if err == nil {
		t.Fatal("NewFolderWatcher() with nil callback should return error")
	}
	if !strings.Contains(err.Error(), "callback must not be nil") {
		t.Fatalf("NewFolderWatcher() nil callback error = %v, want callback must not be nil", err)
	}
}

func TestFolderWatcher_RecoversFromCallbackPanic(t *testing.T) {
	dir := t.TempDir()

	var callCount atomic.Int32
	firstCall := make(chan struct{})
	secondCall := make(chan struct{})

	w := newTestFolderWatcher(t, FolderWatcherConfig{
		FolderPath:   dir,
		FilePatterns: "*.epub",
		Debounce:     50 * time.Millisecond,
	}, func(_ string) {
		count := callCount.Add(1)
		if count == 1 {
			close(firstCall)
			panic("intentional panic")
		}
		if count == 2 {
			close(secondCall)
		}
	})
	t.Cleanup(func() {
		if err := w.Stop(); err != nil {
			t.Errorf("Stop() returned unexpected error during cleanup: %v", err)
		}
	})

	if err := w.Start(); err != nil {
		t.Fatalf("Start() returned unexpected error: %v", err)
	}

	first := filepath.Join(dir, "first.epub")
	if err := os.WriteFile(first, []byte("1"), 0o600); err != nil {
		t.Fatalf("creating first test file: %v", err)
	}

	waitForSignal(t, firstCall, 2*time.Second, "first callback")

	second := filepath.Join(dir, "second.epub")
	if err := os.WriteFile(second, []byte("2"), 0o600); err != nil {
		t.Fatalf("creating second test file: %v", err)
	}

	waitForSignal(t, secondCall, 2*time.Second, "callback after panic")
}

func TestFolderWatcher_DispatchesCallbacksAsynchronously(t *testing.T) {
	dir := t.TempDir()

	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var releaseOnce sync.Once
	releaseBlockingCallback := func() {
		releaseOnce.Do(func() {
			close(releaseFirst)
		})
	}

	w := newTestFolderWatcher(t, FolderWatcherConfig{
		FolderPath:   dir,
		FilePatterns: "*.epub",
		Debounce:     50 * time.Millisecond,
	}, func(filePath string) {
		switch filepath.Base(filePath) {
		case "first.epub":
			close(firstStarted)
			<-releaseFirst
		case "second.epub":
			close(secondStarted)
		}
	})
	t.Cleanup(func() {
		releaseBlockingCallback()
		if err := w.Stop(); err != nil {
			t.Errorf("Stop() returned unexpected error during cleanup: %v", err)
		}
	})

	if err := w.Start(); err != nil {
		t.Fatalf("Start() returned unexpected error: %v", err)
	}

	first := filepath.Join(dir, "first.epub")
	if err := os.WriteFile(first, []byte("1"), 0o600); err != nil {
		t.Fatalf("creating first test file: %v", err)
	}
	waitForSignal(t, firstStarted, 2*time.Second, "first callback start")

	second := filepath.Join(dir, "second.epub")
	if err := os.WriteFile(second, []byte("2"), 0o600); err != nil {
		t.Fatalf("creating second test file: %v", err)
	}

	// The second callback should start even while the first is blocked,
	// proving callback dispatch does not block the watcher event loop.
	waitForSignal(t, secondStarted, 2*time.Second, "second callback start while first is blocked")
	releaseBlockingCallback()
}

func TestFolderWatcher_StopWaitsForInFlightCallbacks(t *testing.T) {
	dir := t.TempDir()

	callbackStarted := make(chan struct{})
	callbackRelease := make(chan struct{})
	callbackFinished := make(chan struct{})

	w := newTestFolderWatcher(t, FolderWatcherConfig{
		FolderPath:   dir,
		FilePatterns: "*.epub",
		Debounce:     50 * time.Millisecond,
	}, func(_ string) {
		close(callbackStarted)
		<-callbackRelease
		close(callbackFinished)
	})
	t.Cleanup(func() {
		select {
		case <-callbackRelease:
		default:
			close(callbackRelease)
		}
		if err := w.Stop(); err != nil {
			t.Errorf("Stop() returned unexpected error during cleanup: %v", err)
		}
	})

	if err := w.Start(); err != nil {
		t.Fatalf("Start() returned unexpected error: %v", err)
	}

	first := filepath.Join(dir, "first.epub")
	if err := os.WriteFile(first, []byte("1"), 0o600); err != nil {
		t.Fatalf("creating first test file: %v", err)
	}
	waitForSignal(t, callbackStarted, 2*time.Second, "callback start")

	stopDone := make(chan error, 1)
	go func() {
		stopDone <- w.Stop()
	}()

	select {
	case err := <-stopDone:
		t.Fatalf("Stop() returned early before callback finished: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	close(callbackRelease)
	waitForSignal(t, callbackFinished, 2*time.Second, "callback finish")

	select {
	case err := <-stopDone:
		if err != nil {
			t.Fatalf("Stop() returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Stop() did not return after callback completed")
	}
}

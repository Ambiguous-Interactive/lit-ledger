package calibre

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func waitForEvent(t *testing.T, ch <-chan struct{}, timeout time.Duration, desc string) {
	t.Helper()
	select {
	case <-ch:
		return
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for %s after %s", desc, timeout)
	}
}

// newTestWatcher creates a watcher for testing and skips the test if the
// system has run out of inotify instances (common in containerized CI).
func newTestWatcher(t *testing.T, dir string, debounce time.Duration, cb ChangeCallback) *Watcher {
	t.Helper()
	w, err := NewWatcher(dir, debounce, cb)
	if err != nil {
		if strings.Contains(err.Error(), "too many open files") {
			t.Skip("skipping: inotify instances exhausted (container limit)")
		}
		t.Fatalf("NewWatcher() returned unexpected error: %v", err)
	}
	return w
}

func TestNewWatcher(t *testing.T) {
	t.Run("valid path", func(t *testing.T) {
		dir := t.TempDir()
		w := newTestWatcher(t, dir, 100*time.Millisecond, func() {})
		if err := w.Stop(); err != nil {
			t.Errorf("Stop() returned unexpected error: %v", err)
		}
	})

	t.Run("invalid path", func(t *testing.T) {
		_, err := NewWatcher("/nonexistent/path/to/library", 100*time.Millisecond, func() {})
		if err == nil {
			t.Fatal("NewWatcher() with invalid path should return error")
		}
	})

	t.Run("non-directory path", func(t *testing.T) {
		dir := t.TempDir()
		filePath := filepath.Join(dir, "notadir.txt")
		if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
			t.Fatalf("creating file: %v", err)
		}

		_, err := NewWatcher(filePath, 100*time.Millisecond, func() {})
		if err == nil {
			t.Fatal("NewWatcher() with file path should return error")
		}
	})

	t.Run("nil callback", func(t *testing.T) {
		dir := t.TempDir()
		_, err := NewWatcher(dir, 100*time.Millisecond, nil)
		if err == nil {
			t.Fatal("NewWatcher() with nil callback should return error")
		}
		if !strings.Contains(err.Error(), "callback must not be nil") {
			t.Fatalf("NewWatcher() nil callback error = %v, want callback must not be nil", err)
		}
	})

	t.Run("zero debounce", func(t *testing.T) {
		dir := t.TempDir()
		_, err := NewWatcher(dir, 0, func() {})
		if err == nil {
			t.Fatal("NewWatcher() with zero debounce should return error")
		}
		if !strings.Contains(err.Error(), "debounce must be > 0") {
			t.Fatalf("NewWatcher() zero debounce error = %v, want debounce validation message", err)
		}
	})

	t.Run("negative debounce", func(t *testing.T) {
		dir := t.TempDir()
		_, err := NewWatcher(dir, -100*time.Millisecond, func() {})
		if err == nil {
			t.Fatal("NewWatcher() with negative debounce should return error")
		}
		if !strings.Contains(err.Error(), "debounce must be > 0") {
			t.Fatalf("NewWatcher() negative debounce error = %v, want debounce validation message", err)
		}
	})
}

func TestWatcher_DetectsChanges(t *testing.T) {
	dir := t.TempDir()

	var callCount atomic.Int32
	events := make(chan struct{}, 8)
	w := newTestWatcher(t, dir, 100*time.Millisecond, func() {
		callCount.Add(1)
		select {
		case events <- struct{}{}:
		default:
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

	metadataPath := filepath.Join(dir, "metadata.db")
	if err := os.WriteFile(metadataPath, []byte("data"), 0o644); err != nil {
		t.Fatalf("writing metadata.db: %v", err)
	}

	waitForEvent(t, events, 2*time.Second, "metadata.db callback")

	if count := callCount.Load(); count == 0 {
		t.Errorf("callback invoked %d times, want >= 1", count)
	}
}

func TestWatcher_IgnoresOtherFiles(t *testing.T) {
	dir := t.TempDir()

	var callCount atomic.Int32
	events := make(chan struct{}, 1)
	w := newTestWatcher(t, dir, 100*time.Millisecond, func() {
		callCount.Add(1)
		select {
		case events <- struct{}{}:
		default:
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

	otherPath := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(otherPath, []byte("data"), 0o644); err != nil {
		t.Fatalf("writing other.txt: %v", err)
	}

	select {
	case <-events:
		t.Fatal("callback fired for non-metadata.db file")
	case <-time.After(400 * time.Millisecond):
	}

	if count := callCount.Load(); count != 0 {
		t.Errorf("callback invoked %d times for non-metadata.db file, want 0", count)
	}
}

func TestWatcher_Debounces(t *testing.T) {
	dir := t.TempDir()

	var callCount atomic.Int32
	events := make(chan struct{}, 8)
	w := newTestWatcher(t, dir, 100*time.Millisecond, func() {
		callCount.Add(1)
		select {
		case events <- struct{}{}:
		default:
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

	metadataPath := filepath.Join(dir, "metadata.db")

	for i := 0; i < 5; i++ {
		if err := os.WriteFile(metadataPath, []byte("data "+string(rune('0'+i))), 0o644); err != nil {
			t.Fatalf("writing metadata.db #%d: %v", i, err)
		}
	}

	waitForEvent(t, events, 2*time.Second, "debounced callback")
	select {
	case <-events:
		t.Fatal("received more than one debounced callback")
	case <-time.After(300 * time.Millisecond):
	}

	count := callCount.Load()
	if count != 1 {
		t.Errorf("callback invoked %d times after rapid writes, want 1 (debounced)", count)
	}
}

func TestWatcher_StartAlreadyStarted(t *testing.T) {
	dir := t.TempDir()

	w := newTestWatcher(t, dir, 100*time.Millisecond, func() {})
	t.Cleanup(func() {
		if err := w.Stop(); err != nil {
			t.Errorf("Stop() returned unexpected error during cleanup: %v", err)
		}
	})

	if err := w.Start(); err != nil {
		t.Fatalf("Start() returned unexpected error: %v", err)
	}

	err := w.Start()
	if err == nil {
		t.Fatal("Start() second call returned nil, want error")
	}
	if !strings.Contains(err.Error(), "already started") {
		t.Fatalf("Start() second call error = %v, want already started", err)
	}
}

func TestWatcher_StartAfterStop(t *testing.T) {
	dir := t.TempDir()

	w := newTestWatcher(t, dir, 100*time.Millisecond, func() {})

	if err := w.Start(); err != nil {
		t.Fatalf("Start() returned unexpected error: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatalf("Stop() returned unexpected error: %v", err)
	}

	err := w.Start()
	if err == nil {
		t.Fatal("Start() after Stop() returned nil, want error")
	}
	if !strings.Contains(err.Error(), "cannot be restarted") {
		t.Fatalf("Start() after Stop() error = %v, want cannot be restarted", err)
	}
}

func TestWatcher_StopIsIdempotent(t *testing.T) {
	dir := t.TempDir()

	w := newTestWatcher(t, dir, 100*time.Millisecond, func() {})

	if err := w.Start(); err != nil {
		t.Fatalf("Start() returned unexpected error: %v", err)
	}

	if err := w.Stop(); err != nil {
		t.Errorf("Stop() first call returned unexpected error: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Errorf("Stop() second call returned unexpected error: %v", err)
	}
}

func TestWatcher_RecoversFromCallbackPanic(t *testing.T) {
	dir := t.TempDir()

	var callCount atomic.Int32
	firstCall := make(chan struct{})
	secondCall := make(chan struct{})

	w := newTestWatcher(t, dir, 100*time.Millisecond, func() {
		count := callCount.Add(1)
		if count == 1 {
			close(firstCall)
			panic("intentional callback panic")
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

	metadataPath := filepath.Join(dir, "metadata.db")
	if err := os.WriteFile(metadataPath, []byte("first"), 0o644); err != nil {
		t.Fatalf("writing metadata.db first time: %v", err)
	}

	waitForEvent(t, firstCall, 2*time.Second, "first callback invocation")

	if err := os.WriteFile(metadataPath, []byte("second"), 0o644); err != nil {
		t.Fatalf("writing metadata.db second time: %v", err)
	}

	waitForEvent(t, secondCall, 2*time.Second, "callback after panic recovery")

	if count := callCount.Load(); count < 2 {
		t.Fatalf("callback invoked %d times, want at least 2", count)
	}
}

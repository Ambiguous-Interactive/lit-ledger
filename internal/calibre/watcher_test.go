package calibre

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func waitForEvent(t *testing.T, ch <-chan struct{}, timeout time.Duration, desc string) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		return
	case <-timer.C:
		t.Fatalf("timed out waiting for %s after %s", desc, timeout)
	}
}

func assertNoEvent(t *testing.T, ch <-chan struct{}, timeout time.Duration, desc string, callCount *atomic.Int32) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		t.Fatalf("received unexpected %s; callback count=%d", desc, callCount.Load())
	case <-timer.C:
	}
}

func stoppedTimer(t *testing.T) *time.Timer {
	t.Helper()
	timer := time.NewTimer(time.Hour)
	t.Cleanup(func() {
		timer.Stop()
	})
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	return timer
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

func newChannelWatcher(t *testing.T, debounce time.Duration, cb ChangeCallback) (*Watcher, chan<- fsnotify.Event) {
	t.Helper()
	events := make(chan fsnotify.Event, 16)
	errors := make(chan error, 1)
	w := &Watcher{
		debounce: debounce,
		callback: cb,
		events:   events,
		errors:   errors,
		closeWatch: func() error {
			close(events)
			close(errors)
			return nil
		},
		done:   make(chan struct{}),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return w, events
}

func TestNewWatcher(t *testing.T) {
	t.Run("valid path", func(t *testing.T) {
		dir := t.TempDir()
		w := newTestWatcher(t, dir, 100*time.Millisecond, func() {})
		if err := w.Stop(); err != nil {
			t.Errorf("Stop() returned unexpected error: %v", err)
		}
	})

	tests := []struct {
		name        string
		path        func(*testing.T) string
		debounce    time.Duration
		callback    ChangeCallback
		assertErr   func(error) bool
		wantErrDesc string
	}{
		{
			name:     "invalid path",
			path:     func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing") },
			debounce: 100 * time.Millisecond,
			callback: func() {},
			assertErr: func(err error) bool {
				return errors.Is(err, os.ErrNotExist)
			},
			wantErrDesc: "wrapped not-exist error",
		},
		{
			name: "non-directory path",
			path: func(t *testing.T) string {
				filePath := filepath.Join(t.TempDir(), "notadir.txt")
				if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
					t.Fatalf("creating file: %v", err)
				}
				return filePath
			},
			debounce: 100 * time.Millisecond,
			callback: func() {},
			assertErr: func(err error) bool {
				return strings.Contains(err.Error(), "is not a directory")
			},
			wantErrDesc: `message containing "is not a directory"`,
		},
		{
			name:     "nil callback",
			path:     func(t *testing.T) string { return t.TempDir() },
			debounce: 100 * time.Millisecond,
			callback: nil,
			assertErr: func(err error) bool {
				return strings.Contains(err.Error(), "callback must not be nil")
			},
			wantErrDesc: `message containing "callback must not be nil"`,
		},
		{
			name:     "zero debounce",
			path:     func(t *testing.T) string { return t.TempDir() },
			debounce: 0,
			callback: func() {},
			assertErr: func(err error) bool {
				return strings.Contains(err.Error(), "debounce must be > 0")
			},
			wantErrDesc: `message containing "debounce must be > 0"`,
		},
		{
			name:     "negative debounce",
			path:     func(t *testing.T) string { return t.TempDir() },
			debounce: -100 * time.Millisecond,
			callback: func() {},
			assertErr: func(err error) bool {
				return strings.Contains(err.Error(), "debounce must be > 0")
			},
			wantErrDesc: `message containing "debounce must be > 0"`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewWatcher(tc.path(t), tc.debounce, tc.callback)
			if err == nil {
				t.Fatal("NewWatcher() returned nil error")
			}
			if !tc.assertErr(err) {
				t.Fatalf("NewWatcher() error = %v, want %s", err, tc.wantErrDesc)
			}
		})
	}
}

func TestIsRelevantEvent(t *testing.T) {
	tests := []struct {
		name  string
		event fsnotify.Event
		want  bool
	}{
		{
			name:  "metadata write",
			event: fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Write},
			want:  true,
		},
		{
			name:  "metadata create",
			event: fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Create},
			want:  true,
		},
		{
			name:  "metadata rename",
			event: fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Rename},
			want:  true,
		},
		{
			name:  "metadata chmod",
			event: fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Chmod},
			want:  false,
		},
		{
			name:  "other file write",
			event: fsnotify.Event{Name: "cover.jpg", Op: fsnotify.Write},
			want:  false,
		},
		{
			name:  "nested metadata write",
			event: fsnotify.Event{Name: filepath.Join("library", metadataDBFilename), Op: fsnotify.Write},
			want:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRelevantEvent(tc.event); got != tc.want {
				t.Fatalf("isRelevantEvent(%+v) = %v, want %v", tc.event, got, tc.want)
			}
		})
	}
}

func TestWatcher_DrainQueuedEvents(t *testing.T) {
	tests := []struct {
		name        string
		events      []fsnotify.Event
		errors      []error
		closeEvents bool
		limit       int
		wantDrained bool
		wantOK      bool
		wantCapped  bool
		wantUnread  bool
	}{
		{
			name:  "relevant events",
			limit: 32,
			events: []fsnotify.Event{
				{Name: metadataDBFilename, Op: fsnotify.Write},
				{Name: "cover.jpg", Op: fsnotify.Write},
				{Name: filepath.Join("nested", metadataDBFilename), Op: fsnotify.Create},
			},
			wantDrained: true,
			wantOK:      true,
		},
		{
			name:  "zero limit does not drain queued events",
			limit: 0,
			events: []fsnotify.Event{
				{Name: metadataDBFilename, Op: fsnotify.Write},
			},
			wantDrained: false,
			wantOK:      true,
			wantCapped:  true,
			wantUnread:  true,
		},
		{
			name:  "negative limit does not drain queued events",
			limit: -1,
			events: []fsnotify.Event{
				{Name: metadataDBFilename, Op: fsnotify.Write},
			},
			wantDrained: false,
			wantOK:      true,
			wantCapped:  true,
			wantUnread:  true,
		},
		{
			name:  "irrelevant events",
			limit: 32,
			events: []fsnotify.Event{
				{Name: "cover.jpg", Op: fsnotify.Write},
				{Name: metadataDBFilename, Op: fsnotify.Chmod},
			},
			wantDrained: false,
			wantOK:      true,
		},
		{
			name:        "errors do not count as relevant events",
			errors:      []error{errors.New("injected watcher error")},
			limit:       32,
			wantDrained: false,
			wantOK:      true,
		},
		{
			name: "irrelevant event stream stops at drain limit",
			events: []fsnotify.Event{
				{Name: "cover-1.jpg", Op: fsnotify.Write},
				{Name: "cover-2.jpg", Op: fsnotify.Write},
				{Name: "cover-3.jpg", Op: fsnotify.Write},
			},
			limit:       2,
			wantDrained: false,
			wantOK:      true,
			wantCapped:  true,
		},
		{
			name:        "closed events stop the loop",
			closeEvents: true,
			limit:       32,
			wantDrained: false,
			wantOK:      false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			events := make(chan fsnotify.Event, len(tc.events))
			for _, event := range tc.events {
				events <- event
			}
			if tc.closeEvents {
				close(events)
			}
			errors := make(chan error, len(tc.errors))
			for _, err := range tc.errors {
				errors <- err
			}

			w := &Watcher{
				events: events,
				errors: errors,
				logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			}
			gotDrained, gotOK, gotCapped := w.drainQueuedEvents(tc.limit)
			if gotDrained != tc.wantDrained || gotOK != tc.wantOK || gotCapped != tc.wantCapped {
				t.Fatalf("drainQueuedEvents() = (%v, %v, %v), want (%v, %v, %v)", gotDrained, gotOK, gotCapped, tc.wantDrained, tc.wantOK, tc.wantCapped)
			}
			if tc.wantUnread {
				select {
				case got, ok := <-events:
					if !ok {
						t.Fatal("events channel closed; want queued event to remain unread")
					}
					if got != tc.events[0] {
						t.Fatalf("queued event = %+v, want %+v", got, tc.events[0])
					}
				default:
					t.Fatal("queued event was read; want it to remain queued")
				}
			}
		})
	}
}

func TestWatcher_Debounces(t *testing.T) {
	debounce := 50 * time.Millisecond
	var callCount atomic.Int32
	callbacks := make(chan struct{}, 8)
	w, events := newChannelWatcher(t, debounce, func() {
		callCount.Add(1)
		select {
		case callbacks <- struct{}{}:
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

	for i := 0; i < 5; i++ {
		events <- fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Write}
	}

	waitForEvent(t, callbacks, 2*time.Second, "debounced callback")
	assertNoEvent(t, callbacks, debounce*3, "second debounced callback", &callCount)

	if count := callCount.Load(); count != 1 {
		t.Errorf("callback invoked %d times after rapid queued writes, want 1 (debounced)", count)
	}
}

func TestWatcher_HandleDebounceElapsedDrainsQueuedRelevantEvents(t *testing.T) {
	var callCount atomic.Int32
	callbacks := make(chan struct{}, 8)
	events := make(chan fsnotify.Event, 1)
	events <- fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Write}
	w := &Watcher{
		debounce: 10 * time.Minute,
		callback: func() {
			callCount.Add(1)
			callbacks <- struct{}{}
		},
		events: events,
		errors: make(chan error),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	timer := stoppedTimer(t)
	timerC := timer.C

	continueDebounce, ok := w.handleDebounceElapsed(timer, &timerC)
	if !ok {
		t.Fatalf("handleDebounceElapsed returned ok=false, want true")
	}
	if !continueDebounce {
		t.Fatalf("handleDebounceElapsed returned continueDebounce=false, want true for queued relevant event")
	}
	if count := callCount.Load(); count != 0 {
		t.Fatalf("callback invoked %d times while queued relevant event should extend debounce", count)
	}
	select {
	case <-callbacks:
		t.Fatalf("callback channel received while queued relevant event should extend debounce")
	default:
	}

	continueDebounce, ok = w.handleDebounceElapsed(timer, &timerC)
	if !ok {
		t.Fatalf("second handleDebounceElapsed returned ok=false, want true")
	}
	if continueDebounce {
		t.Fatalf("second handleDebounceElapsed returned continueDebounce=true, want false with empty queue")
	}
	waitForEvent(t, callbacks, 100*time.Millisecond, "debounce callback after drained queue settles")
	if count := callCount.Load(); count != 1 {
		t.Fatalf("callback invoked %d times after queue settled, want 1", count)
	}
}

func TestWatcher_HandleDebounceElapsedExtendsWhenDrainCapReached(t *testing.T) {
	var callCount atomic.Int32
	callbacks := make(chan struct{}, 2)
	events := make(chan fsnotify.Event, maxQueuedDebounceEvents+1)
	for i := 0; i < maxQueuedDebounceEvents; i++ {
		events <- fsnotify.Event{Name: "cover.jpg", Op: fsnotify.Write}
	}
	events <- fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Write}
	w := &Watcher{
		debounce: 10 * time.Minute,
		callback: func() {
			callCount.Add(1)
			callbacks <- struct{}{}
		},
		events: events,
		errors: make(chan error),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	timer := stoppedTimer(t)
	timerC := timer.C

	continueDebounce, ok := w.handleDebounceElapsed(timer, &timerC)
	if !ok {
		t.Fatalf("handleDebounceElapsed returned ok=false, want true")
	}
	if !continueDebounce {
		t.Fatalf("handleDebounceElapsed returned continueDebounce=false, want true when drain cap is reached")
	}
	if count := callCount.Load(); count != 0 {
		t.Fatalf("callback invoked %d times while drain was capped", count)
	}
	select {
	case <-callbacks:
		t.Fatal("callback channel received while drain cap left queued events unexamined")
	default:
	}

	continueDebounce, ok = w.handleDebounceElapsed(timer, &timerC)
	if !ok {
		t.Fatalf("second handleDebounceElapsed returned ok=false, want true")
	}
	if !continueDebounce {
		t.Fatalf("second handleDebounceElapsed returned continueDebounce=false, want true for relevant event beyond cap")
	}
	if count := callCount.Load(); count != 0 {
		t.Fatalf("callback invoked %d times while relevant event beyond cap should extend debounce", count)
	}

	continueDebounce, ok = w.handleDebounceElapsed(timer, &timerC)
	if !ok {
		t.Fatalf("third handleDebounceElapsed returned ok=false, want true")
	}
	if continueDebounce {
		t.Fatalf("third handleDebounceElapsed returned continueDebounce=true, want false after queue settles")
	}
	waitForEvent(t, callbacks, 100*time.Millisecond, "debounce callback after capped drain settles")
	if count := callCount.Load(); count != 1 {
		t.Fatalf("callback invoked %d times after queue settled, want 1", count)
	}
}

func TestWatcher_RecoversFromCallbackPanic(t *testing.T) {
	var callCount atomic.Int32
	firstCall := make(chan struct{})
	secondCall := make(chan struct{})

	w, events := newChannelWatcher(t, 25*time.Millisecond, func() {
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

	events <- fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Write}
	waitForEvent(t, firstCall, 2*time.Second, "first callback invocation")

	events <- fsnotify.Event{Name: metadataDBFilename, Op: fsnotify.Write}
	waitForEvent(t, secondCall, 2*time.Second, "callback after panic recovery")

	if count := callCount.Load(); count != 2 {
		t.Fatalf("callback invoked %d times, want 2", count)
	}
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
		t.Fatalf("callback fired for non-metadata.db file; callback count=%d", callCount.Load())
	case <-time.After(400 * time.Millisecond):
	}

	if count := callCount.Load(); count != 0 {
		t.Errorf("callback invoked %d times for non-metadata.db file, want 0", count)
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

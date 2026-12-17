package sync

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func waitForSignal(t *testing.T, ch <-chan struct{}, timeout time.Duration, desc string) {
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

func assertNoSignal(t *testing.T, ch <-chan struct{}, timeout time.Duration, desc string, callCount *atomic.Int32) {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
		t.Fatalf("received unexpected %s; callback count=%d", desc, callCount.Load())
	case <-timer.C:
	}
}

func waitForString(t *testing.T, ch <-chan string, timeout time.Duration, desc string) string {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case value := <-ch:
		return value
	case <-timer.C:
		t.Fatalf("timed out waiting for %s after %s", desc, timeout)
	}
	return ""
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

func newChannelFolderWatcher(t *testing.T, cfg FolderWatcherConfig, callback FileCallback) (*FolderWatcher, chan<- fsnotify.Event) {
	t.Helper()
	events := make(chan fsnotify.Event, 16)
	errors := make(chan error, 1)
	w := &FolderWatcher{
		config:   cfg,
		callback: callback,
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

func TestFolderWatcher_RecordPendingFile(t *testing.T) {
	tests := []struct {
		name       string
		event      fsnotify.Event
		patterns   string
		wantRecord bool
	}{
		{
			name:       "matching create",
			event:      fsnotify.Event{Name: filepath.Join("library", "book.epub"), Op: fsnotify.Create},
			patterns:   "*.epub,*.pdf",
			wantRecord: true,
		},
		{
			name:       "matching create with whitespace pattern",
			event:      fsnotify.Event{Name: "book.pdf", Op: fsnotify.Create},
			patterns:   "*.epub, *.pdf",
			wantRecord: true,
		},
		{
			name:       "write is ignored",
			event:      fsnotify.Event{Name: "book.epub", Op: fsnotify.Write},
			patterns:   "*.epub",
			wantRecord: false,
		},
		{
			name:       "nonmatching create is ignored",
			event:      fsnotify.Event{Name: "cover.jpg", Op: fsnotify.Create},
			patterns:   "*.epub",
			wantRecord: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := &FolderWatcher{
				config: FolderWatcherConfig{FilePatterns: tc.patterns},
				logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			}
			var pending []string
			seen := make(map[string]bool)
			got := w.recordPendingFile(tc.event, &pending, seen)
			if got != tc.wantRecord {
				t.Fatalf("recordPendingFile(%+v) = %v, want %v", tc.event, got, tc.wantRecord)
			}
			if tc.wantRecord {
				if len(pending) != 1 || pending[0] != tc.event.Name {
					t.Fatalf("pending = %#v, want only %q", pending, tc.event.Name)
				}
			} else if len(pending) != 0 {
				t.Fatalf("pending = %#v, want empty", pending)
			}
		})
	}
}

func TestFolderWatcher_DrainQueuedEvents(t *testing.T) {
	tests := []struct {
		name        string
		events      []fsnotify.Event
		errors      []error
		closeEvents bool
		limit       int
		wantDrained bool
		wantOK      bool
		wantCapped  bool
		wantPending []string
		wantUnread  bool
	}{
		{
			name:  "matching creates",
			limit: 32,
			events: []fsnotify.Event{
				{Name: "first.epub", Op: fsnotify.Create},
				{Name: "cover.jpg", Op: fsnotify.Create},
				{Name: "second.pdf", Op: fsnotify.Create},
				{Name: "second.pdf", Op: fsnotify.Create},
			},
			wantDrained: true,
			wantOK:      true,
			wantPending: []string{"first.epub", "second.pdf"},
		},
		{
			name:  "zero limit does not drain queued events",
			limit: 0,
			events: []fsnotify.Event{
				{Name: "first.epub", Op: fsnotify.Create},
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
				{Name: "first.epub", Op: fsnotify.Create},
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
				{Name: "first.epub", Op: fsnotify.Write},
				{Name: "cover.jpg", Op: fsnotify.Create},
			},
			wantDrained: false,
			wantOK:      true,
		},
		{
			name:        "errors do not count as matching events",
			errors:      []error{errors.New("injected watcher error")},
			limit:       32,
			wantDrained: false,
			wantOK:      true,
		},
		{
			name: "irrelevant event stream stops at drain limit",
			events: []fsnotify.Event{
				{Name: "first.epub", Op: fsnotify.Write},
				{Name: "cover.jpg", Op: fsnotify.Create},
				{Name: "second.mobi", Op: fsnotify.Create},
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
			w := &FolderWatcher{
				config: FolderWatcherConfig{FilePatterns: "*.epub,*.pdf"},
				events: events,
				errors: errors,
				logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
			}
			var pending []string
			seen := make(map[string]bool)
			gotDrained, gotOK, gotCapped := w.drainQueuedEvents(&pending, seen, tc.limit)
			if gotDrained != tc.wantDrained || gotOK != tc.wantOK || gotCapped != tc.wantCapped {
				t.Fatalf("drainQueuedEvents() = (%v, %v, %v), want (%v, %v, %v)", gotDrained, gotOK, gotCapped, tc.wantDrained, tc.wantOK, tc.wantCapped)
			}
			if strings.Join(pending, "\n") != strings.Join(tc.wantPending, "\n") {
				t.Fatalf("pending = %#v, want %#v", pending, tc.wantPending)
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

func TestFolderWatcher_DebouncesQueuedEvents(t *testing.T) {
	debounce := 50 * time.Millisecond
	var callCount atomic.Int32
	callbacks := make(chan struct{}, 8)
	w, events := newChannelFolderWatcher(t, FolderWatcherConfig{
		FilePatterns: "*.epub",
		Debounce:     debounce,
	}, func(_ string) {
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
		events <- fsnotify.Event{Name: "book.epub", Op: fsnotify.Create}
	}

	waitForSignal(t, callbacks, 2*time.Second, "debounced callback")
	assertNoSignal(t, callbacks, debounce*3, "second debounced callback", &callCount)

	if count := callCount.Load(); count != 1 {
		t.Fatalf("callback invoked %d times after rapid queued creates, want 1 (debounced)", count)
	}
}

func TestFolderWatcher_HandleDebounceElapsedDrainsQueuedMatchingEvents(t *testing.T) {
	callbacks := make(chan string, 4)
	events := make(chan fsnotify.Event, 1)
	events <- fsnotify.Event{Name: "second.epub", Op: fsnotify.Create}
	w := &FolderWatcher{
		config: FolderWatcherConfig{
			FilePatterns: "*.epub",
			Debounce:     10 * time.Minute,
		},
		callback: func(filePath string) {
			callbacks <- filePath
		},
		events: events,
		errors: make(chan error),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	timer := stoppedTimer(t)
	debounceCh := timer.C
	pending := []string{"first.epub"}
	seen := map[string]bool{"first.epub": true}

	continueDebounce, ok := w.handleDebounceElapsed(timer, &debounceCh, &pending, seen)
	if !ok {
		t.Fatalf("handleDebounceElapsed returned ok=false, want true")
	}
	if !continueDebounce {
		t.Fatalf("handleDebounceElapsed returned continueDebounce=false, want true for queued matching event")
	}
	if strings.Join(pending, "\n") != "first.epub\nsecond.epub" {
		t.Fatalf("pending = %#v, want first and drained second file", pending)
	}
	select {
	case filePath := <-callbacks:
		t.Fatalf("callback received %q while queued matching event should extend debounce", filePath)
	default:
	}

	continueDebounce, ok = w.handleDebounceElapsed(timer, &debounceCh, &pending, seen)
	if !ok {
		t.Fatalf("second handleDebounceElapsed returned ok=false, want true")
	}
	if continueDebounce {
		t.Fatalf("second handleDebounceElapsed returned continueDebounce=true, want false with empty queue")
	}
	w.callbackWg.Wait()

	got := []string{
		waitForString(t, callbacks, 100*time.Millisecond, "first debounced callback"),
		waitForString(t, callbacks, 100*time.Millisecond, "second debounced callback"),
	}
	sort.Strings(got)
	if strings.Join(got, "\n") != "first.epub\nsecond.epub" {
		t.Fatalf("callbacks = %#v, want first.epub and second.epub", got)
	}
}

func TestFolderWatcher_HandleDebounceElapsedExtendsWhenDrainCapReached(t *testing.T) {
	callbacks := make(chan string, 4)
	events := make(chan fsnotify.Event, maxQueuedDebounceEvents+1)
	for i := 0; i < maxQueuedDebounceEvents; i++ {
		events <- fsnotify.Event{Name: "cover.jpg", Op: fsnotify.Create}
	}
	events <- fsnotify.Event{Name: "second.epub", Op: fsnotify.Create}
	w := &FolderWatcher{
		config: FolderWatcherConfig{
			FilePatterns: "*.epub",
			Debounce:     10 * time.Minute,
		},
		callback: func(filePath string) {
			callbacks <- filePath
		},
		events: events,
		errors: make(chan error),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	timer := stoppedTimer(t)
	debounceCh := timer.C
	pending := []string{"first.epub"}
	seen := map[string]bool{"first.epub": true}

	continueDebounce, ok := w.handleDebounceElapsed(timer, &debounceCh, &pending, seen)
	if !ok {
		t.Fatalf("handleDebounceElapsed returned ok=false, want true")
	}
	if !continueDebounce {
		t.Fatalf("handleDebounceElapsed returned continueDebounce=false, want true when drain cap is reached")
	}
	if strings.Join(pending, "\n") != "first.epub" {
		t.Fatalf("pending = %#v, want only first.epub before matching event beyond cap is drained", pending)
	}
	select {
	case filePath := <-callbacks:
		t.Fatalf("callback received %q while drain cap left queued events unexamined", filePath)
	default:
	}

	continueDebounce, ok = w.handleDebounceElapsed(timer, &debounceCh, &pending, seen)
	if !ok {
		t.Fatalf("second handleDebounceElapsed returned ok=false, want true")
	}
	if !continueDebounce {
		t.Fatalf("second handleDebounceElapsed returned continueDebounce=false, want true for matching event beyond cap")
	}
	if strings.Join(pending, "\n") != "first.epub\nsecond.epub" {
		t.Fatalf("pending = %#v, want first and second after matching event beyond cap is drained", pending)
	}

	continueDebounce, ok = w.handleDebounceElapsed(timer, &debounceCh, &pending, seen)
	if !ok {
		t.Fatalf("third handleDebounceElapsed returned ok=false, want true")
	}
	if continueDebounce {
		t.Fatalf("third handleDebounceElapsed returned continueDebounce=true, want false after queue settles")
	}
	w.callbackWg.Wait()
	got := []string{
		waitForString(t, callbacks, 100*time.Millisecond, "first debounced callback"),
		waitForString(t, callbacks, 100*time.Millisecond, "second debounced callback"),
	}
	sort.Strings(got)
	if strings.Join(got, "\n") != "first.epub\nsecond.epub" {
		t.Fatalf("callbacks = %#v, want first.epub and second.epub", got)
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

// Package calibre provides integration with Calibre library management.
package calibre

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// metadataDBFilename is the Calibre metadata database filename watched for changes.
const metadataDBFilename = "metadata.db"

const maxQueuedDebounceEvents = 1024

// ChangeCallback is the function signature invoked when a relevant change is
// detected in the Calibre library directory.
type ChangeCallback func()

// Watcher monitors a Calibre library directory for changes to metadata.db and
// invokes a callback after debouncing rapid successive events.
type Watcher struct {
	libraryPath string
	debounce    time.Duration
	callback    ChangeCallback
	events      <-chan fsnotify.Event
	errors      <-chan error
	closeWatch  func() error
	done        chan struct{}
	logger      *slog.Logger
	startMu     sync.Mutex
	started     bool
	stopped     bool
	stopOnce    sync.Once
}

// WatcherOption configures optional Watcher behavior.
type WatcherOption func(*Watcher)

// WithLogger wires a [*slog.Logger] into the Watcher. Nil leaves the
// default no-op logger in place.
func WithLogger(logger *slog.Logger) WatcherOption {
	return func(w *Watcher) {
		if logger != nil {
			w.logger = logger
		}
	}
}

// NewWatcher creates a Watcher that monitors libraryPath for metadata.db
// changes. The callback is invoked after debounce elapses with no new relevant
// events. Returns an error if the library path does not exist.
func NewWatcher(libraryPath string, debounce time.Duration, callback ChangeCallback, opts ...WatcherOption) (*Watcher, error) {
	if callback == nil {
		return nil, fmt.Errorf("calibre watcher: callback must not be nil")
	}
	if debounce <= 0 {
		return nil, fmt.Errorf("calibre watcher: debounce must be > 0, got %s", debounce)
	}

	info, err := os.Stat(libraryPath)
	if err != nil {
		return nil, fmt.Errorf("calibre watcher: library path %q: %w", libraryPath, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("calibre watcher: library path %q is not a directory", libraryPath)
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("calibre watcher: creating fsnotify watcher: %w", err)
	}

	if err := fsw.Add(libraryPath); err != nil {
		if closeErr := fsw.Close(); closeErr != nil {
			return nil, fmt.Errorf("calibre watcher: watching %q: %w (also failed to close watcher: %v)", libraryPath, err, closeErr)
		}
		return nil, fmt.Errorf("calibre watcher: watching %q: %w", libraryPath, err)
	}

	w := &Watcher{
		libraryPath: libraryPath,
		debounce:    debounce,
		callback:    callback,
		events:      fsw.Events,
		errors:      fsw.Errors,
		closeWatch:  fsw.Close,
		done:        make(chan struct{}),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(w)
		}
	}
	return w, nil
}

// Start begins watching for metadata.db changes in a background goroutine. It
// returns immediately. A Watcher is single-use; once stopped, create a new
// Watcher instance instead of calling Start again.
func (w *Watcher) Start() error {
	w.startMu.Lock()
	defer w.startMu.Unlock()
	if w.stopped {
		return fmt.Errorf("calibre watcher: cannot be restarted after stop")
	}

	if w.started {
		return fmt.Errorf("calibre watcher: already started")
	}

	w.started = true
	go w.loop()
	return nil
}

// Stop shuts down the watcher and releases resources. It is safe to call
// multiple times.
func (w *Watcher) Stop() error {
	var err error
	w.stopOnce.Do(func() {
		w.startMu.Lock()
		w.stopped = true
		w.startMu.Unlock()
		close(w.done)
		err = w.closeWatch()
	})
	if err != nil {
		return fmt.Errorf("calibre watcher: closing fsnotify watcher: %w", err)
	}
	return nil
}

// loop reads events from the fsnotify watcher and debounces metadata.db
// changes before invoking the callback.
func (w *Watcher) loop() {
	var debounceTimer *time.Timer
	var timerC <-chan time.Time

	defer func() {
		if debounceTimer != nil {
			debounceTimer.Stop()
		}
	}()

	for {
		select {
		case <-w.done:
			return

		case event, ok := <-w.events:
			if !ok {
				return
			}

			if !isRelevantEvent(event) {
				continue
			}

			w.logger.Debug("calibre watcher: detected event",
				slog.String("op", event.Op.String()),
				slog.String("name", filepath.Base(event.Name)),
			)

			if debounceTimer == nil {
				debounceTimer = time.NewTimer(w.debounce)
				timerC = debounceTimer.C
			} else {
				if !debounceTimer.Stop() {
					select {
					case <-debounceTimer.C:
					default:
					}
				}
				debounceTimer.Reset(w.debounce)
			}

		case <-timerC:
			continueDebounce, ok := w.handleDebounceElapsed(debounceTimer, &timerC)
			if !ok {
				return
			}
			if continueDebounce {
				continue
			}
			debounceTimer = nil
			timerC = nil

		case err, ok := <-w.errors:
			if !ok {
				return
			}
			w.logger.Warn("calibre watcher: error", slog.Any("err", err))
		}
	}
}

func (w *Watcher) handleDebounceElapsed(debounceTimer *time.Timer, timerC *<-chan time.Time) (bool, bool) {
	drained, ok, capped := w.drainQueuedEvents(maxQueuedDebounceEvents)
	if !ok {
		return false, false
	}
	if capped {
		w.logger.Debug("calibre watcher: queued event drain limit reached; extending debounce",
			slog.Int("limit", maxQueuedDebounceEvents),
			slog.Bool("drainedRelevant", drained),
		)
		debounceTimer.Reset(w.debounce)
		*timerC = debounceTimer.C
		return true, true
	}
	if drained {
		debounceTimer.Reset(w.debounce)
		*timerC = debounceTimer.C
		return true, true
	}

	w.logger.Debug("calibre watcher: debounce elapsed, firing callback")
	w.invokeCallbackSafely()
	return false, true
}

func (w *Watcher) drainQueuedEvents(limit int) (bool, bool, bool) {
	if limit <= 0 {
		return false, true, true
	}

	drainedRelevant := false
	for i := 0; i < limit; i++ {
		select {
		case event, ok := <-w.events:
			if !ok {
				return drainedRelevant, false, false
			}
			if !isRelevantEvent(event) {
				continue
			}
			drainedRelevant = true
			w.logger.Debug("calibre watcher: drained queued event before debounce callback",
				slog.String("op", event.Op.String()),
				slog.String("name", filepath.Base(event.Name)),
			)

		case err, ok := <-w.errors:
			if !ok {
				return drainedRelevant, false, false
			}
			w.logger.Warn("calibre watcher: error", slog.Any("err", err))

		default:
			return drainedRelevant, true, false
		}
	}
	return drainedRelevant, true, true
}

func (w *Watcher) invokeCallbackSafely() {
	defer func() {
		if r := recover(); r != nil {
			stack := debug.Stack()
			w.logger.Error("calibre watcher: callback panic recovered",
				slog.Any("panic", r),
				slog.String("stack", string(stack)),
			)
		}
	}()

	w.callback()
}

// isRelevantEvent returns true if the event represents a write, create, or
// rename of the Calibre metadata database file.
func isRelevantEvent(event fsnotify.Event) bool {
	if filepath.Base(event.Name) != metadataDBFilename {
		return false
	}
	return event.Has(fsnotify.Write) || event.Has(fsnotify.Create) || event.Has(fsnotify.Rename)
}

// Package sync provides ebook folder watching and ingestion triggers.
package sync

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// DefaultDebounce is the default debounce duration for file events.
const DefaultDebounce = 2 * time.Second

const maxQueuedDebounceEvents = 1024

// FileCallback is the function signature invoked when a matching ebook file is detected.
type FileCallback func(filePath string)

// FolderWatcherConfig holds the configuration for a folder watcher.
type FolderWatcherConfig struct {
	FolderPath   string
	FilePatterns string // comma-separated, e.g. "*.epub,*.pdf,*.mobi"
	Debounce     time.Duration
}

// FolderWatcher monitors a directory for new ebook files and invokes a callback.
type FolderWatcher struct {
	config     FolderWatcherConfig
	callback   FileCallback
	events     <-chan fsnotify.Event
	errors     <-chan error
	closeWatch func() error
	done       chan struct{}
	logger     *slog.Logger
	stopOnce   sync.Once
	wg         sync.WaitGroup
	callbackWg sync.WaitGroup
}

// FolderWatcherOption configures optional FolderWatcher behavior.
type FolderWatcherOption func(*FolderWatcher)

// WithLogger wires a [*slog.Logger] into the FolderWatcher. Nil leaves
// the default no-op logger in place.
func WithLogger(logger *slog.Logger) FolderWatcherOption {
	return func(w *FolderWatcher) {
		if logger != nil {
			w.logger = logger
		}
	}
}

// NewFolderWatcher creates a FolderWatcher that monitors the configured directory
// for new ebook files. The callback is invoked for each new matching file after
// debouncing. Returns an error if the folder path does not exist.
func NewFolderWatcher(config FolderWatcherConfig, callback FileCallback, opts ...FolderWatcherOption) (*FolderWatcher, error) {
	if config.Debounce == 0 {
		config.Debounce = DefaultDebounce
	}
	if callback == nil {
		return nil, fmt.Errorf("folder watcher: callback must not be nil")
	}

	info, err := os.Stat(config.FolderPath)
	if err != nil {
		return nil, fmt.Errorf("folder watcher: path %q: %w", config.FolderPath, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("folder watcher: path %q is not a directory", config.FolderPath)
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("folder watcher: creating fsnotify watcher: %w", err)
	}

	if err := fsw.Add(config.FolderPath); err != nil {
		closeErr := fsw.Close()
		if closeErr != nil {
			return nil, fmt.Errorf("folder watcher: watching %q: %w (close error: %v)", config.FolderPath, err, closeErr)
		}
		return nil, fmt.Errorf("folder watcher: watching %q: %w", config.FolderPath, err)
	}

	w := &FolderWatcher{
		config:     config,
		callback:   callback,
		events:     fsw.Events,
		errors:     fsw.Errors,
		closeWatch: fsw.Close,
		done:       make(chan struct{}),
		logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(w)
		}
	}
	return w, nil
}

// Start begins watching for new ebook files in a background goroutine.
func (w *FolderWatcher) Start() error {
	w.wg.Add(1)
	go w.loop()
	return nil
}

// Stop shuts down the watcher and releases resources. It is safe to call
// multiple times. Stop waits for the loop goroutine to exit before returning.
func (w *FolderWatcher) Stop() error {
	var err error
	w.stopOnce.Do(func() {
		close(w.done)
		err = w.closeWatch()
	})
	w.wg.Wait()
	w.callbackWg.Wait()
	if err != nil {
		return fmt.Errorf("folder watcher: closing fsnotify watcher: %w", err)
	}
	return nil
}

// loop reads events from the fsnotify watcher and debounces file create events
// before invoking the callback. All state (pending files, timer) lives inside
// this single goroutine to avoid data races.
func (w *FolderWatcher) loop() {
	defer w.wg.Done()

	var pendingFiles []string
	seen := make(map[string]bool)
	var debounceTimer *time.Timer
	var debounceCh <-chan time.Time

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

			if !w.recordPendingFile(event, &pendingFiles, seen) {
				continue
			}

			// Reset debounce timer
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			debounceTimer = time.NewTimer(w.config.Debounce)
			debounceCh = debounceTimer.C

		case <-debounceCh:
			continueDebounce, ok := w.handleDebounceElapsed(debounceTimer, &debounceCh, &pendingFiles, seen)
			if !ok {
				return
			}
			if continueDebounce {
				continue
			}
			pendingFiles = nil
			seen = make(map[string]bool)
			debounceTimer = nil
			debounceCh = nil

		case err, ok := <-w.errors:
			if !ok {
				return
			}
			w.logger.Warn("folder watcher: error", slog.Any("err", err))
		}
	}
}

func (w *FolderWatcher) handleDebounceElapsed(debounceTimer *time.Timer, debounceCh *<-chan time.Time, pendingFiles *[]string, seen map[string]bool) (bool, bool) {
	drained, ok, capped := w.drainQueuedEvents(pendingFiles, seen, maxQueuedDebounceEvents)
	if !ok {
		return false, false
	}
	if capped {
		w.logger.Debug("folder watcher: queued event drain limit reached; extending debounce",
			slog.Int("limit", maxQueuedDebounceEvents),
			slog.Bool("drainedMatching", drained),
		)
		debounceTimer.Reset(w.config.Debounce)
		*debounceCh = debounceTimer.C
		return true, true
	}
	if drained {
		debounceTimer.Reset(w.config.Debounce)
		*debounceCh = debounceTimer.C
		return true, true
	}

	for _, filePath := range *pendingFiles {
		w.logger.Debug("folder watcher: debounce elapsed, processing",
			slog.String("name", filepath.Base(filePath)),
		)
		w.dispatchCallback(filePath)
	}
	return false, true
}

func (w *FolderWatcher) recordPendingFile(event fsnotify.Event, pendingFiles *[]string, seen map[string]bool) bool {
	if !event.Has(fsnotify.Create) {
		return false
	}

	if !w.matchesPattern(event.Name) {
		return false
	}

	w.logger.Debug("folder watcher: detected new file",
		slog.String("name", filepath.Base(event.Name)),
	)

	if !seen[event.Name] {
		seen[event.Name] = true
		*pendingFiles = append(*pendingFiles, event.Name)
	}
	return true
}

func (w *FolderWatcher) drainQueuedEvents(pendingFiles *[]string, seen map[string]bool, limit int) (bool, bool, bool) {
	if limit <= 0 {
		return false, true, true
	}

	drainedMatching := false
	for i := 0; i < limit; i++ {
		select {
		case event, ok := <-w.events:
			if !ok {
				return drainedMatching, false, false
			}
			if !w.recordPendingFile(event, pendingFiles, seen) {
				continue
			}
			drainedMatching = true
			w.logger.Debug("folder watcher: drained queued event before debounce callbacks",
				slog.String("op", event.Op.String()),
				slog.String("name", filepath.Base(event.Name)),
			)

		case err, ok := <-w.errors:
			if !ok {
				return drainedMatching, false, false
			}
			w.logger.Warn("folder watcher: error", slog.Any("err", err))

		default:
			return drainedMatching, true, false
		}
	}
	return drainedMatching, true, true
}

func (w *FolderWatcher) dispatchCallback(filePath string) {
	// Run callbacks asynchronously so expensive ingest work does not block
	// fsnotify event consumption and debounce bookkeeping.
	w.callbackWg.Add(1)
	go w.invokeCallbackSafely(filePath)
}

func (w *FolderWatcher) invokeCallbackSafely(filePath string) {
	start := time.Now()
	defer w.callbackWg.Done()
	defer func() {
		if r := recover(); r != nil {
			stack := debug.Stack()
			w.logger.Error("folder watcher: callback panic recovered",
				slog.String("name", filepath.Base(filePath)),
				slog.Any("panic", r),
				slog.String("stack", string(stack)),
			)
			return
		}

		duration := time.Since(start)
		if duration > 5*time.Second {
			w.logger.Debug("folder watcher: callback completed",
				slog.String("name", filepath.Base(filePath)),
				slog.Duration("duration", duration),
			)
		}
	}()

	w.callback(filePath)
}

// matchesPattern checks if a file name matches any of the configured patterns.
func (w *FolderWatcher) matchesPattern(name string) bool {
	base := filepath.Base(name)
	patterns := strings.Split(w.config.FilePatterns, ",")
	for _, pattern := range patterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		matched, err := filepath.Match(pattern, base)
		if err != nil {
			w.logger.Warn("folder watcher: invalid pattern",
				slog.String("pattern", pattern),
				slog.Any("err", err),
			)
			continue
		}
		if matched {
			return true
		}
	}
	return false
}

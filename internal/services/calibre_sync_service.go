package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/metadata"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
	"github.com/wallstop/lit-ledger/internal/sources"
)

// calibreEditionFormats is the set of edition.format values accepted by the
// DB's CHECK constraint (see migration 001). Any Calibre format outside this
// set falls back to "other" so the edition insert cannot spuriously fail on
// an unfamiliar extension.
var calibreEditionFormats = map[string]struct{}{
	"epub":      {},
	"pdf":       {},
	"mobi":      {},
	"cbz":       {},
	"cbr":       {},
	"djvu":      {},
	"azw3":      {},
	"audiobook": {},
	"other":     {},
}

// mapEditionFormat returns a DB-acceptable editions.format value for the
// given lowercase Calibre format. Unknown formats collapse to "other" so the
// CHECK constraint never blocks an import for a benign reason.
func mapEditionFormat(calibreFormat string) string {
	if _, ok := calibreEditionFormats[calibreFormat]; ok {
		return calibreFormat
	}
	return "other"
}

// ErrSyncAlreadyRunning is returned when a sync is already in progress for the library.
var ErrSyncAlreadyRunning = errors.New("sync already running for this library")

// calibreReader is the minimal read surface CalibreSyncService uses against a
// Calibre metadata.db. The concrete *calibre.Reader satisfies it; tests can
// pass a stub (for example to force a panic mid-iteration) without spinning
// up a real SQLite file.
type calibreReader interface {
	ListBooks(ctx context.Context) ([]calibre.CalibreBook, error)
	GetBookAuthors(ctx context.Context, bookID int64) ([]calibre.CalibreAuthor, error)
	GetBookFormats(ctx context.Context, bookID int64) ([]calibre.CalibreFormat, error)
	GetBookTags(ctx context.Context, bookID int64) ([]string, error)
	GetBookSeries(ctx context.Context, bookID int64) (*calibre.CalibreSeries, error)
	GetBookPublisher(ctx context.Context, bookID int64) (string, error)
	GetBookLanguage(ctx context.Context, bookID int64) (string, error)
	GetBookRating(ctx context.Context, bookID int64) (*float64, error)
	GetBookIdentifiers(ctx context.Context, bookID int64) ([]calibre.CalibreIdentifier, error)
	Close() error
}

// calibreReaderOpener opens a calibreReader rooted at the given Calibre
// library path. Production wiring resolves this to calibre.NewReader against
// libraryPath/metadata.db; tests can inject panics or error sentinels here.
type calibreReaderOpener func(libraryPath string) (calibreReader, error)

// defaultCalibreReaderOpener opens a real read-only calibre.Reader.
func defaultCalibreReaderOpener(libraryPath string) (calibreReader, error) {
	return calibre.NewReader(filepath.Join(libraryPath, "metadata.db"))
}

// SetReaderOpenerForTest replaces the Calibre reader factory on this service.
// It exists solely so tests under internal/services/... can inject fakes that
// panic mid-iteration or return deterministic errors; production code must
// not call it. The function name carries the ForTest suffix to flag misuse
// in review.
func (s *CalibreSyncService) SetReaderOpenerForTest(opener func(libraryPath string) (CalibreReaderForTest, error)) {
	s.readerOpener = func(libraryPath string) (calibreReader, error) {
		r, err := opener(libraryPath)
		if err != nil {
			return nil, err
		}
		return r, nil
	}
}

// CalibreReaderForTest mirrors the internal calibreReader interface so tests
// can build stubs without poking into unexported names. It is exported for
// test use only.
type CalibreReaderForTest interface {
	ListBooks(ctx context.Context) ([]calibre.CalibreBook, error)
	GetBookAuthors(ctx context.Context, bookID int64) ([]calibre.CalibreAuthor, error)
	GetBookFormats(ctx context.Context, bookID int64) ([]calibre.CalibreFormat, error)
	GetBookTags(ctx context.Context, bookID int64) ([]string, error)
	GetBookSeries(ctx context.Context, bookID int64) (*calibre.CalibreSeries, error)
	GetBookPublisher(ctx context.Context, bookID int64) (string, error)
	GetBookLanguage(ctx context.Context, bookID int64) (string, error)
	GetBookRating(ctx context.Context, bookID int64) (*float64, error)
	GetBookIdentifiers(ctx context.Context, bookID int64) ([]calibre.CalibreIdentifier, error)
	Close() error
}

// CalibreSyncService provides business logic for Calibre library management and sync operations.
//
// editionsRepo is REQUIRED: the sync path computes a work key for every
// Calibre book, folds matching rows onto an existing Book (so a Calibre
// ebook + LibraryThing paperback of the same work collapse to one Book +
// two Editions), records the attached edition, and recomputes media_type.
// Post the migration-021 dedup fix, editions writes are the single source
// of truth for the (book, format) fan-out that seeds digital_files; a nil
// editionsRepo would re-introduce the dual-write class of bug the
// migration guards against. Use NewCalibreSyncService, which panics on a
// nil repo.
type CalibreSyncService struct {
	calibreRepo    *db.CalibreRepository
	bookRepo       *db.BookRepository
	authorRepo     *db.AuthorRepository
	tagRepo        *db.TagRepository
	bookFormatRepo *db.BookFormatRepository
	editionsRepo   *db.EditionsRepository
	hasher         *calibre.Hasher
	logger         *slog.Logger

	// bus is optional; when non-nil, sync emits TopicJobs frames at start,
	// on per-book progress ticks, and on completion. Every publish is
	// `s.bus != nil` guarded so a nil-bus test does not panic.
	bus *eventbus.Bus

	// readerOpener is an injection seam for tests. The production value is
	// defaultCalibreReaderOpener; tests override it to inject panics or
	// deterministic fakes.
	readerOpener calibreReaderOpener

	syncMu      sync.Mutex
	syncRunning map[int64]bool
}

// WithEditions wires the editions repository onto the sync service.
// Retained for call-site compatibility; the repo is now also a required
// constructor argument, but existing callers chain `.WithEditions(...)`
// after New*, and keeping the setter lets tests swap in a fake after
// construction. Panics on nil — the service cannot operate without the
// repo (see CalibreSyncService doc).
func (s *CalibreSyncService) WithEditions(repo *db.EditionsRepository) *CalibreSyncService {
	if repo == nil {
		panic("services.CalibreSyncService.WithEditions: repo must not be nil")
	}
	s.editionsRepo = repo
	return s
}

// setLogger implements loggerSetter so [WithLogger] can wire a logger.
func (s *CalibreSyncService) setLogger(logger *slog.Logger) { s.logger = logger }

// setBus implements busSetter so [WithBus] can wire an [eventbus.Bus].
func (s *CalibreSyncService) setBus(bus *eventbus.Bus) { s.bus = bus }

// calibreSyncSubResource is the [eventbus.Resource.Type] value used by the
// calibre sync service so the activity aggregator can disambiguate progress
// streams from other long-running jobs that share TopicJobs.
const calibreSyncSubResource = "calibre_sync"

// calibreSyncInvalidate names the canonical TanStack Query keys consumers
// should re-fetch on a calibre sync state transition.
func calibreSyncInvalidate(libraryID, syncLogID int64) [][]string {
	return [][]string{
		{"jobs", "active"},
		{"calibre", "libraries"},
		{"calibre", "libraries", strconv.FormatInt(libraryID, 10), "sync"},
		{"calibre", "sync", strconv.FormatInt(syncLogID, 10)},
	}
}

// publishSyncEvent emits a TopicJobs frame with the calibre_sync sub-
// resource type. action is one of [eventbus.ActionCreated],
// [eventbus.ActionProgress], [eventbus.ActionStatus]. payload is JSON-
// marshaled inline; nil is allowed.
func (s *CalibreSyncService) publishSyncEvent(ctx context.Context, action string, libraryID, syncLogID int64, payload any) {
	if s == nil || s.bus == nil {
		return
	}
	var raw json.RawMessage
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			s.logger.Warn("calibre sync: marshal bus payload",
				"libraryID", libraryID, "syncLogID", syncLogID, "error", err)
			return
		}
		raw = data
	}
	invalidate := calibreSyncInvalidate(libraryID, syncLogID)
	if action == eventbus.ActionStatus {
		invalidate = append(invalidate, []string{"books"}, []string{"calibre-sync-history"}, []string{"calibre-library"})
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicJobs,
		action,
		eventbus.WithResource(calibreSyncSubResource, strconv.FormatInt(syncLogID, 10)),
		eventbus.WithInvalidate(invalidate...),
		eventbus.WithPayload(raw),
	)
	s.bus.Publish(ctx, evt)
}

// NewCalibreSyncService returns a CalibreSyncService backed by the given
// repositories and hasher. The hasher must be non-nil; passing nil triggers
// an explicit panic at construction time rather than a surprise nil
// dereference during the first sync. The returned service uses a real
// read-only calibre.Reader to access each library's metadata.db.
//
// bookFormatRepo may be nil in tests that do not exercise the format
// persistence path; production callers (cmd/server/main.go, RegisterRoutes)
// always supply a concrete repository. When nil, importBook silently
// skips the Replace call — the sync otherwise proceeds normally.
func NewCalibreSyncService(
	calibreRepo *db.CalibreRepository,
	bookRepo *db.BookRepository,
	authorRepo *db.AuthorRepository,
	tagRepo *db.TagRepository,
	bookFormatRepo *db.BookFormatRepository,
	hasher *calibre.Hasher,
	opts ...Option,
) *CalibreSyncService {
	if hasher == nil {
		panic("services.NewCalibreSyncService: hasher must not be nil")
	}
	svc := &CalibreSyncService{
		calibreRepo:    calibreRepo,
		bookRepo:       bookRepo,
		authorRepo:     authorRepo,
		tagRepo:        tagRepo,
		bookFormatRepo: bookFormatRepo,
		hasher:         hasher,
		logger:         discardLogger(),
		readerOpener:   defaultCalibreReaderOpener,
		syncRunning:    make(map[int64]bool),
	}
	applyOptions(svc, opts)
	return svc
}

// AddLibrary validates the inputs, checks that the library path contains a Calibre
// metadata.db, creates the library record, and returns it.
func (s *CalibreSyncService) AddLibrary(ctx context.Context, name, libraryPath string) (*models.CalibreLibrary, error) {
	if strings.TrimSpace(name) == "" {
		return nil, &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if err := validateLibraryPath(libraryPath); err != nil {
		return nil, err
	}

	lib := &models.CalibreLibrary{
		Name:        name,
		LibraryPath: libraryPath,
		IsActive:    true,
	}

	id, err := s.calibreRepo.CreateLibrary(ctx, lib)
	if err != nil {
		return nil, fmt.Errorf("creating calibre library: %w", err)
	}
	s.publishLibraryEvent(ctx, eventbus.ActionCreated, id)

	return s.calibreRepo.GetLibrary(ctx, id)
}

// GetLibrary retrieves a single Calibre library by ID.
func (s *CalibreSyncService) GetLibrary(ctx context.Context, id int64) (*models.CalibreLibrary, error) {
	library, err := s.calibreRepo.GetLibrary(ctx, id)
	if err != nil {
		return nil, err
	}
	library.CurrentTitleConflicts, err = s.calibreRepo.CurrentTitleConflicts(ctx, id)
	if err != nil {
		return nil, err
	}
	return library, nil
}

// ListLibraries returns all configured Calibre libraries.
func (s *CalibreSyncService) ListLibraries(ctx context.Context) ([]models.CalibreLibrary, error) {
	return s.calibreRepo.ListLibraries(ctx)
}

// UpdateLibrary validates and applies changes to an existing Calibre library.
func (s *CalibreSyncService) UpdateLibrary(ctx context.Context, lib *models.CalibreLibrary) error {
	if strings.TrimSpace(lib.Name) == "" {
		return &ValidationError{Field: "name", Message: "must not be empty"}
	}
	if err := validateLibraryPath(lib.LibraryPath); err != nil {
		return err
	}
	if err := s.calibreRepo.UpdateLibrary(ctx, lib); err != nil {
		return err
	}
	s.publishLibraryEvent(ctx, eventbus.ActionUpdated, lib.ID)
	return nil
}

// DeleteLibrary removes a Calibre library by ID.
func (s *CalibreSyncService) DeleteLibrary(ctx context.Context, id int64) error {
	if err := s.calibreRepo.DeleteLibrary(ctx, id); err != nil {
		return err
	}
	s.publishLibraryEvent(ctx, eventbus.ActionDeleted, id)
	return nil
}

// publishLibraryEvent emits a [eventbus.TopicCalibreLibraries] event for
// a library resource transition. Used by AddLibrary / UpdateLibrary /
// DeleteLibrary so the front-end Calibre Libraries page invalidates its
// `["calibre_libraries"]` query without polling.
func (s *CalibreSyncService) publishLibraryEvent(ctx context.Context, action string, id int64) {
	if s == nil || s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicCalibreLibraries,
		action,
		eventbus.WithResource("calibre_library", idStr),
		eventbus.WithInvalidate(
			[]string{"calibre_libraries"},
			[]string{"calibre", "libraries"},
			[]string{"calibre", "libraries", idStr},
		),
	)
	s.bus.Publish(ctx, evt)
}

// GetSyncHistory returns paginated sync history for a library with total count.
func (s *CalibreSyncService) GetSyncHistory(ctx context.Context, libraryID int64, limit, offset int) ([]models.CalibreSyncLog, int, error) {
	if _, err := s.calibreRepo.GetLibrary(ctx, libraryID); err != nil {
		return nil, 0, fmt.Errorf("getting calibre library %d: %w", libraryID, err)
	}
	return s.calibreRepo.ListSyncLogs(ctx, libraryID, limit, offset)
}

// GetSyncStatus returns the most recent sync log for a library.
func (s *CalibreSyncService) GetSyncStatus(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error) {
	logs, _, err := s.calibreRepo.ListSyncLogs(ctx, libraryID, 1, 0)
	if err != nil {
		return nil, fmt.Errorf("getting sync status: %w", err)
	}
	if len(logs) == 0 {
		return nil, fmt.Errorf("no sync history for library %d: %w", libraryID, db.ErrNotFound)
	}
	return &logs[0], nil
}

// acquireSync attempts to mark a library as syncing. Returns false if already running.
func (s *CalibreSyncService) acquireSync(libraryID int64) bool {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if s.syncRunning[libraryID] {
		return false
	}
	s.syncRunning[libraryID] = true
	return true
}

// releaseSync marks a library as no longer syncing.
func (s *CalibreSyncService) releaseSync(libraryID int64) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	delete(s.syncRunning, libraryID)
}

// SyncAsync starts a sync in a background goroutine and returns the initial sync log
// with status "running" immediately. The caller can poll GetSyncStatus to track progress.
func (s *CalibreSyncService) SyncAsync(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error) {
	lib, err := s.calibreRepo.GetLibrary(ctx, libraryID)
	if err != nil {
		return nil, fmt.Errorf("getting calibre library %d: %w", libraryID, err)
	}

	if !s.acquireSync(libraryID) {
		return nil, ErrSyncAlreadyRunning
	}

	syncLog := &models.CalibreSyncLog{
		LibraryID: libraryID,
		Status:    "running",
		StartedAt: models.Now(),
	}
	if _, err := s.calibreRepo.CreateSyncLog(ctx, syncLog); err != nil {
		s.releaseSync(libraryID)
		return nil, fmt.Errorf("creating sync log: %w", err)
	}

	s.publishSyncEvent(ctx, eventbus.ActionCreated, libraryID, syncLog.ID, map[string]any{
		"libraryId": libraryID,
		"syncLogId": syncLog.ID,
		"status":    "running",
	})

	initialLog := *syncLog
	//#nosec G118 -- fire-and-forget; runSync owns its activity-tagged context built via WithActivity(context.Background(), ...) so the sync survives request return
	go s.runSync(lib, syncLog)

	return &initialLog, nil
}

// runSync executes the sync in the background and updates the sync log when done.
//
// The background ctx is wrapped with [WithActivity] so every log/span
// emitted by [doSync] (and downstream Calibre client calls) is tagged
// with the canonical `lit_ledger.activity.{kind,id}` attributes
// pointing at this sync log row. The Activity drill-down route
// `/activity/calibre_sync/<syncLogID>` filters its log+span tabs by
// these attributes.
func (s *CalibreSyncService) runSync(lib *models.CalibreLibrary, syncLog *models.CalibreSyncLog) {
	defer s.releaseSync(lib.ID)

	ctx := WithActivity(context.Background(), calibreSyncSubResource, strconv.FormatInt(syncLog.ID, 10))
	var syncErr error

	defer func() {
		if r := recover(); r != nil {
			syncErr = fmt.Errorf("panic: %v", r)
			stack := debug.Stack()
			s.logger.Error("calibre sync: recovered panic", "libraryID", lib.ID, "syncLogID", syncLog.ID, "panic", r, "stack", string(stack))
		}

		now := models.Now()
		syncLog.CompletedAt = &now

		if syncErr != nil {
			syncLog.Status = "failed"
			syncLog.ErrorMessage = syncErr.Error()
		} else {
			syncLog.Status = "completed"
		}

		if updateErr := s.calibreRepo.UpdateSyncLog(ctx, syncLog); updateErr != nil {
			s.logger.Error("calibre sync: failed to update sync log", "syncLogID", syncLog.ID, "error", errors.Join(syncErr, updateErr))
			return
		}

		if syncErr == nil {
			if updateErr := s.calibreRepo.UpdateLastSyncAt(ctx, lib.ID, now); updateErr != nil {
				s.logger.Error("calibre sync: failed to update last_sync_at", "libraryID", lib.ID, "error", updateErr)
			}
		}

		// Publish the terminal status frame so subscribers drop the
		// active-sync card and surface success/failure UI.
		errStr := ""
		if syncErr != nil {
			errStr = syncErr.Error()
		}
		s.publishSyncEvent(ctx, eventbus.ActionStatus, lib.ID, syncLog.ID, map[string]any{
			"libraryId":    lib.ID,
			"syncLogId":    syncLog.ID,
			"status":       syncLog.Status,
			"booksAdded":   syncLog.BooksAdded,
			"booksUpdated": syncLog.BooksUpdated,
			"booksSkipped": syncLog.BooksSkipped,
			"error":        errStr,
		})
	}()

	syncErr = s.doSync(ctx, lib, syncLog)
}

// Sync performs a full synchronous import of books from the specified Calibre library.
func (s *CalibreSyncService) Sync(ctx context.Context, libraryID int64) (syncLog *models.CalibreSyncLog, retErr error) {
	lib, err := s.calibreRepo.GetLibrary(ctx, libraryID)
	if err != nil {
		return nil, fmt.Errorf("getting calibre library %d: %w", libraryID, err)
	}

	if !s.acquireSync(libraryID) {
		return nil, ErrSyncAlreadyRunning
	}
	defer s.releaseSync(libraryID)

	syncLog = &models.CalibreSyncLog{
		LibraryID: libraryID,
		Status:    "running",
		StartedAt: models.Now(),
	}
	if _, err := s.calibreRepo.CreateSyncLog(ctx, syncLog); err != nil {
		return nil, fmt.Errorf("creating sync log: %w", err)
	}

	s.publishSyncEvent(ctx, eventbus.ActionCreated, libraryID, syncLog.ID, map[string]any{
		"libraryId": libraryID,
		"syncLogId": syncLog.ID,
		"status":    "running",
	})

	// Outer panic guard. If anything (including a paniccing repo mock)
	// escapes doSync's recover, convert to an error and ensure the sync_log
	// lands with status='failed' before this function returns. The deferred
	// block below uses retErr / syncLog so both paths funnel through the
	// same finalization.
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("panic in Sync: %v\n%s", r, debug.Stack())
			s.logger.Error("calibre sync: recovered outer panic", "libraryID", libraryID, "syncLogID", syncLog.ID, "panic", r)
		}

		now := models.Now()
		syncLog.CompletedAt = &now

		if retErr != nil {
			syncLog.Status = "failed"
			syncLog.ErrorMessage = retErr.Error()
		} else {
			syncLog.Status = "completed"
		}

		if updateErr := s.calibreRepo.UpdateSyncLog(ctx, syncLog); updateErr != nil {
			retErr = fmt.Errorf("updating sync log: %w", errors.Join(retErr, updateErr))
			return
		}

		if retErr == nil {
			if updateErr := s.calibreRepo.UpdateLastSyncAt(ctx, libraryID, now); updateErr != nil {
				retErr = fmt.Errorf("updating library last_sync_at: %w", updateErr)
			}
		}

		errStr := ""
		if retErr != nil {
			errStr = retErr.Error()
		}
		s.publishSyncEvent(ctx, eventbus.ActionStatus, libraryID, syncLog.ID, map[string]any{
			"libraryId":    libraryID,
			"syncLogId":    syncLog.ID,
			"status":       syncLog.Status,
			"booksAdded":   syncLog.BooksAdded,
			"booksUpdated": syncLog.BooksUpdated,
			"booksSkipped": syncLog.BooksSkipped,
			"error":        errStr,
		})
	}()

	retErr = s.doSync(ctx, lib, syncLog)
	return syncLog, retErr
}

// doSync contains the core sync loop that reads from Calibre, imports new
// books, writes presence snapshots, and diffs against the previous completed
// sync to emit / clear tombstones.
//
// Individual book import failures are logged and skipped rather than
// aborting the whole sync. The presence-diff phase is wrapped in
// defer/recover so a panic cannot leave the sync_log stuck in 'running'.
func (s *CalibreSyncService) doSync(ctx context.Context, lib *models.CalibreLibrary, syncLog *models.CalibreSyncLog) (retErr error) {
	defer func() {
		if s.bus != nil && syncLog.BooksUpdated > 0 {
			s.bus.Publish(ctx, eventbus.MustNewEvent(
				eventbus.TopicBooks,
				eventbus.ActionUpdated,
				eventbus.WithInvalidate([]string{"books"}),
			))
		}
	}()
	// Recover from any panic inside the diff / presence phase below so the
	// sync_log transition in the caller always lands. We convert the panic
	// into the returned error; the caller's update writes status=failed.
	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("panic in doSync: %v\n%s", r, debug.Stack())
		}
	}()

	// Defensive: editionsRepo is required post-migration-021. All three
	// production call sites (cmd/server/main.go, internal/api/router.go,
	// and the test helper newSyncService) chain .WithEditions(...) after
	// New; this guard surfaces a misconfiguration as a clear error
	// rather than a segfault deeper in importBook.
	if s.editionsRepo == nil {
		return fmt.Errorf("calibre sync service: editionsRepo is required (wire via WithEditions)")
	}

	reader, err := s.readerOpener(lib.LibraryPath)
	if err != nil {
		return fmt.Errorf("opening calibre database: %w", err)
	}
	defer reader.Close()

	calibreBooks, err := reader.ListBooks(ctx)
	if err != nil {
		return fmt.Errorf("reading calibre library %q: %w", lib.Name, err)
	}

	currentCalibreIDs := make(map[int64]struct{}, len(calibreBooks))
	observedUUIDs := make(map[int64]string, len(calibreBooks))
	for _, book := range calibreBooks {
		currentCalibreIDs[book.ID] = struct{}{}
		observedUUIDs[book.ID] = book.UUID
	}
	stored, err := s.calibreRepo.ListBookMappings(ctx, lib.ID)
	if err != nil {
		return fmt.Errorf("reading mappings for Calibre library %d: %w", lib.ID, err)
	}
	mappings := make(map[int64]*models.CalibreBookMapping, len(stored))
	for i := range stored {
		mapping := &stored[i]
		mappings[mapping.CalibreBookID] = mapping
		if observed, present := observedUUIDs[mapping.CalibreBookID]; (present && observed != mapping.SourceBookUUID) || (!present && mapping.SourceBookUUID != "") {
			// Withdraw unsafe coordinates even if a later per-book write fails.
			if err := s.calibreRepo.WithdrawMappedAssets(ctx, mapping.ID, lib.LibraryPath); err != nil {
				return fmt.Errorf("withdrawing Calibre asset source %d: %w", mapping.ID, err)
			}
		}
	}
	root, err := os.OpenRoot(lib.LibraryPath)
	if err != nil {
		return fmt.Errorf("opening Calibre asset root: %w", err)
	}
	defer func() { _ = root.Close() }()
	sourceRoot, err := db.NormalizeCalibreSourceRoot(lib.LibraryPath)
	if err != nil {
		return err
	}

	// presenceBatch collects rows to write after the per-book loop. Using a
	// single bulk insert keeps the sync transaction hot-path short even for
	// libraries with thousands of books.
	presenceBatch := make([]*models.CalibreBookPresence, 0, len(calibreBooks))

	// progressTickEvery throttles per-book progress events so a 10k-book
	// library does not spam every subscriber with a frame per book. Every
	// 25 books is a reasonable resolution for the activity panel.
	const progressTickEvery = 25
	totalBooks := len(calibreBooks)

	var importErrors []string
	for i := range calibreBooks {
		cb := &calibreBooks[i]

		if s.bus != nil && (i%progressTickEvery == 0 || i == totalBooks-1) {
			s.publishSyncEvent(ctx, eventbus.ActionProgress, lib.ID, syncLog.ID, map[string]any{
				"libraryId":    lib.ID,
				"syncLogId":    syncLog.ID,
				"processed":    i,
				"total":        totalBooks,
				"booksAdded":   syncLog.BooksAdded,
				"booksSkipped": syncLog.BooksSkipped,
				"booksUpdated": syncLog.BooksUpdated,
			})
		}

		mapping := mappings[cb.ID]
		var formatHashes map[string]calibreFormatRecord
		// A matching integer ID provides no permission to read a replacement's files.
		if mapping == nil || mapping.SourceBookUUID == "" || mapping.SourceBookUUID == cb.UUID {
			var err error
			formatHashes, err = s.hashFormatsForBook(ctx, root, cb, reader)
			if err != nil {
				return fmt.Errorf("hashing formats for Calibre book %d: %w", cb.ID, err)
			}
		}

		if mapping != nil {
			sameBook, err := s.refreshMappedBook(ctx, mapping, root, cb, formatHashes, syncLog)
			if err != nil {
				return fmt.Errorf("refreshing mapped Calibre book %d: %w", cb.ID, err)
			}
			if !sameBook {
				delete(currentCalibreIDs, cb.ID)
				continue
			}
		} else {
			importedMapping, importErr := s.importBook(ctx, lib, sourceRoot, cb, reader, formatHashes)
			if importErr != nil {
				errMsg := fmt.Sprintf("calibre book %d (%s): %v", cb.ID, cb.Title, importErr)
				s.logger.Warn("calibre sync: skipping import", "error", errMsg)
				importErrors = append(importErrors, errMsg)
				continue
			}
			mapping = importedMapping
			if cb.UUID != "" {
				cover, formats := mappedAssetPaths(root, cb, formatHashes)
				if _, _, err := s.calibreRepo.RefreshMappedBook(ctx, mapping.ID, root.Name(), cb.Title, cb.UUID, cover, formats); err != nil {
					return fmt.Errorf("recording assets for Calibre book %d: %w", cb.ID, err)
				}
			}
			syncLog.BooksAdded++
		}

		var bookID *int64
		if mapping != nil && mapping.BookID != 0 {
			id := mapping.BookID
			bookID = &id
		}

		canonicalHash := pickCanonicalFormatHash(formatHashes)
		presenceBatch = append(presenceBatch, &models.CalibreBookPresence{
			SyncLogID:     syncLog.ID,
			LibraryID:     lib.ID,
			CalibreBookID: cb.ID,
			BookID:        bookID,
			FileHash:      canonicalHash,
			ObservedAt:    models.Now(),
		})
	}

	if err := s.calibreRepo.BulkCreateBookPresence(ctx, presenceBatch); err != nil {
		return fmt.Errorf("bulk creating presence rows: %w", err)
	}

	if err := s.emitTombstoneDiff(ctx, lib.ID, currentCalibreIDs); err != nil {
		return fmt.Errorf("computing tombstone diff: %w", err)
	}

	if len(importErrors) > 0 {
		return fmt.Errorf("failed to import %d book(s): %s", len(importErrors), strings.Join(importErrors, "; "))
	}

	return nil
}

func (s *CalibreSyncService) refreshMappedBook(ctx context.Context, mapping *models.CalibreBookMapping, root *os.Root, source *calibre.CalibreBook, formats map[string]calibreFormatRecord, syncLog *models.CalibreSyncLog) (bool, error) {
	var title db.CalibreTitleRefresh
	var assetsUpdated bool
	var err error
	if mapping.SourceBookUUID == "" && source.UUID == "" {
		if mapping.SourceTitleBaseline == nil || *mapping.SourceTitleBaseline != source.Title {
			title, err = s.calibreRepo.RefreshMappedTitle(ctx, mapping.ID, source.Title, source.UUID)
		}
	} else {
		var cover string
		var assets []db.CalibreFormatAsset
		if mapping.SourceBookUUID == "" || mapping.SourceBookUUID == source.UUID {
			cover, assets = mappedAssetPaths(root, source, formats)
		}
		title, assetsUpdated, err = s.calibreRepo.RefreshMappedBook(ctx, mapping.ID, root.Name(), source.Title, source.UUID, cover, assets)
	}
	if err != nil {
		return false, err
	}
	if title.Conflict != nil {
		syncLog.TitleConflicts = append(syncLog.TitleConflicts, *title.Conflict)
	}
	switch {
	case title.Updated || (assetsUpdated && (title.Conflict == nil || !title.Conflict.SourceIdentityChanged)):
		syncLog.BooksUpdated++
	case title.Conflict == nil:
		syncLog.BooksSkipped++
	}
	return title.Conflict == nil || !title.Conflict.SourceIdentityChanged, nil
}

func mappedAssetPaths(root *os.Root, source *calibre.CalibreBook, formats map[string]calibreFormatRecord) (string, []db.CalibreFormatAsset) {
	var cover string
	if rel, ok := calibre.SafeRelativeLibraryPath(source.Path); ok && source.HasCover {
		path := filepath.Join(rel, "cover.jpg")
		if file, err := calibre.OpenLibraryFile(root, path); err == nil {
			_ = file.Close()
			cover = path
		}
	}
	var assets []db.CalibreFormatAsset
	for _, format := range slices.Sorted(maps.Keys(formats)) {
		record := formats[format]
		assets = append(assets, db.CalibreFormatAsset{
			Format: format, EditionFormat: mapEditionFormat(format), Path: record.Path, Hash: record.Hash, Size: record.Size,
		})
	}
	return cover, assets
}

// calibreFormatRecord captures a verified relative path and its observed hash.
type calibreFormatRecord struct {
	Path string
	Hash string
	Size int64
}

// pickCanonicalFormatHash deterministically selects one hash from the map of
// per-format records observed during a sync. We sort format keys
// lexicographically and return the first value; the choice does not matter
// for correctness (all hashes still live in digital_files.file_hash), it
// only needs to be stable so re-running sync against an unchanged library
// produces identical presence hashes. Returns nil when no format was
// hashable.
//
// Stable within a library; not guaranteed canonical across libraries that
// share the same logical book with different format sets.
func pickCanonicalFormatHash(formatHashes map[string]calibreFormatRecord) *string {
	if len(formatHashes) == 0 {
		return nil
	}
	formats := make([]string, 0, len(formatHashes))
	for f := range formatHashes {
		formats = append(formats, f)
	}
	sort.Strings(formats)
	h := formatHashes[formats[0]].Hash
	return &h
}

// hashFormatsForBook records readable formats by lowercase extension. Files
// that cannot be verified under the library root are omitted.
func (s *CalibreSyncService) hashFormatsForBook(
	ctx context.Context,
	libraryRoot *os.Root,
	cb *calibre.CalibreBook,
	reader calibreReader,
) (map[string]calibreFormatRecord, error) {
	if cb == nil {
		return nil, nil
	}
	formats, err := reader.GetBookFormats(ctx, cb.ID)
	if err != nil {
		return nil, fmt.Errorf("listing formats: %w", err)
	}
	if len(formats) == 0 {
		return nil, nil
	}

	relBookPath, ok := calibre.SafeRelativeLibraryPath(cb.Path)
	if !ok {
		s.logger.Warn("calibre sync: rejecting unsafe relative path", "path", cb.Path, "calibreBookID", cb.ID)
		return nil, nil
	}

	out := make(map[string]calibreFormatRecord, len(formats))
	for i := range formats {
		f := &formats[i]
		lowerFmt := calibre.MapCalibreFormat(f)
		if lowerFmt == "" || f.Name == "" {
			continue
		}
		// CRITICAL-2 (PR-C2): Calibre's data.name column is untrusted —
		// a poisoned metadata.db can carry "../etc/passwd" or a Windows
		// reserved device name. Validate it as a single path segment
		// BEFORE filepath.Join so the on-disk hash + the digital_files
		// rel-path written downstream cannot escape bookDir / libraryRoot.
		// Skip with a Warn (the surrounding loop logs and continues for
		// per-format failures; surfacing an error here would abort the
		// whole sync over one bad row).
		if err := calibre.SafeFilenameSegment(f.Name); err != nil {
			s.logger.Warn("calibre sync: rejecting unsafe format filename segment",
				"path", cb.Path, "calibreBookID", cb.ID, "format", lowerFmt, "name", f.Name, "error", err)
			continue
		}
		relPath := filepath.Join(relBookPath, f.Name+"."+lowerFmt)
		hash, err := s.hasher.HashLibraryFile(ctx, libraryRoot, relPath)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			s.logger.Warn("calibre sync: cannot hash format file",
				"path", relPath, "calibreBookID", cb.ID, "format", lowerFmt, "error", err)
			continue
		}
		out[lowerFmt] = calibreFormatRecord{Path: relPath, Hash: hash, Size: f.UncompressedSize}
	}
	return out, nil
}

// emitTombstoneDiff reads the previous completed sync's presence rows for
// libraryID, computes the set difference against currentCalibreIDs, and
// upserts tombstones for disappeared books. For re-appearances (present in
// current AND have a tombstone with removed_at != NULL) it calls
// ClearTombstone.
func (s *CalibreSyncService) emitTombstoneDiff(
	ctx context.Context,
	libraryID int64,
	currentCalibreIDs map[int64]struct{},
) error {
	prev, err := s.calibreRepo.ListPresenceForLastCompletedSync(ctx, libraryID)
	if err != nil {
		return fmt.Errorf("loading last completed sync presence: %w", err)
	}

	now := models.Now()

	// Cache existing tombstones so we can pick the correct first_seen_at
	// when re-tombstoning a previously-cleared row (preserve the original)
	// without a per-book lookup.
	activeTombstones, err := s.calibreRepo.ListActiveTombstones(ctx, libraryID)
	if err != nil {
		return fmt.Errorf("listing active tombstones: %w", err)
	}
	activeTombstoneIDs := make(map[int64]struct{}, len(activeTombstones))
	for i := range activeTombstones {
		activeTombstoneIDs[activeTombstones[i].CalibreBookID] = struct{}{}
	}

	for i := range prev {
		p := &prev[i]
		if _, stillPresent := currentCalibreIDs[p.CalibreBookID]; stillPresent {
			continue
		}
		// Pin first_seen_at to the earliest presence observation across
		// ALL prior syncs, not just the previous one. For a brand-new
		// tombstone this is the canonical value; for a re-tombstone the
		// UpsertTombstone ON CONFLICT clause preserves the original.
		firstSeenAt := p.ObservedAt
		if earliest, err := s.calibreRepo.GetFirstSeenForCalibreBook(ctx, libraryID, p.CalibreBookID); err == nil {
			firstSeenAt = earliest
		} else if !errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("computing first_seen_at for calibre_book_id %d: %w", p.CalibreBookID, err)
		}
		t := &models.CalibreBookTombstone{
			LibraryID:     libraryID,
			CalibreBookID: p.CalibreBookID,
			BookID:        p.BookID,
			LastHash:      p.FileHash,
			FirstSeenAt:   firstSeenAt,
			LastSeenAt:    p.ObservedAt,
			RemovedAt:     &now,
		}
		if err := s.calibreRepo.UpsertTombstone(ctx, t); err != nil {
			return fmt.Errorf("upserting tombstone for calibre_book_id %d: %w", p.CalibreBookID, err)
		}
	}

	// Re-appearances: intersect the set of active tombstones (removed_at !=
	// NULL) with currently-present calibre_book_ids and clear the
	// intersection. Avoids an O(N) GetTombstone loop across every book in
	// the library.
	for cbID := range currentCalibreIDs {
		if _, tombstoned := activeTombstoneIDs[cbID]; !tombstoned {
			continue
		}
		if err := s.calibreRepo.ClearTombstone(ctx, libraryID, cbID, now); err != nil {
			return fmt.Errorf("clearing tombstone for calibre_book_id %d: %w", cbID, err)
		}
	}

	return nil
}

type calibreImportLookup struct {
	workKey  string
	isbns    []string
	fileHash string
}

func calibreImportISBNs(identifiers []calibre.CalibreIdentifier) (string, []string) {
	var canonical, original10 string
	for _, identifier := range identifiers {
		if !strings.EqualFold(strings.TrimSpace(identifier.Type), "isbn") {
			continue
		}
		original := strings.TrimSpace(identifier.Value)
		isbn := metadata.CanonicalISBN13(original)
		if isbn == "" {
			continue
		}
		if canonical != "" && isbn != canonical {
			return "", nil
		}
		canonical = isbn
		compact := strings.ReplaceAll(strings.ReplaceAll(original, "-", ""), " ", "")
		if len(compact) == 10 {
			original10 = strings.ToUpper(compact)
		}
	}
	if canonical == "" {
		return "", nil
	}
	isbns := []string{canonical}
	if original10 != "" {
		isbns = append(isbns, original10)
	}
	return canonical, isbns
}

func calibreImportPublicationYear(date string) int {
	date = strings.TrimSpace(date)
	// Calibre uses 0101-01-01 (and earlier dates) for an undefined date.
	undefined := time.Date(101, time.January, 1, 0, 0, 0, 0, time.UTC)
	for _, layout := range []string{"2006", "2006-01", time.DateOnly} {
		if len(date) == len(layout) {
			if parsed, err := time.Parse(layout, date); err == nil && parsed.After(undefined) {
				return parsed.Year()
			}
		}
	}
	return 0
}

func calibreImportYearsConflict(existing, incoming *models.Book) bool {
	existingYear := calibreImportPublicationYear(existing.PublicationDate)
	incomingYear := calibreImportPublicationYear(incoming.PublicationDate)
	return existingYear > 0 && incomingYear > 0 && existingYear != incomingYear
}

func calibreSourceWorkKey(root string, cb *calibre.CalibreBook, authors []calibre.CalibreAuthor, publicationDate string) string {
	if cb.UUID != "" {
		return db.CalibreSourceKey(root, cb.ID, cb.UUID)
	}
	// A legacy row ID can be reused at the same root after re-registration.
	normalize := func(value string) string {
		return strings.ToLower(strings.Join(strings.Fields(value), " "))
	}
	credits := make([]string, 0, len(authors))
	for _, author := range authors {
		credits = append(credits, normalize(author.Name))
	}
	slices.Sort(credits)
	if calibreImportPublicationYear(publicationDate) == 0 {
		publicationDate = ""
	}
	legacyFields := append([]string{normalize(cb.Title), publicationDate}, credits...)
	return db.CalibreSourceKey(root, cb.ID, "", legacyFields...)
}

func (s *CalibreSyncService) findCalibreImportBook(ctx context.Context, ownerLibraryID int64, lookup calibreImportLookup) (*models.Book, error) {
	existing, err := FindExistingBook(ctx, s.bookRepo, ExistingBookLookup{LibraryID: ownerLibraryID, WorkKey: lookup.workKey})
	if err != nil || existing != nil {
		return existing, err
	}
	// Search legacy identifiers without stamping work keys before validating
	// the candidate. Past title matches may have carried the wrong ISBN.
	if len(lookup.isbns) > 0 {
		return FindExistingBook(ctx, s.bookRepo, ExistingBookLookup{LibraryID: ownerLibraryID, ISBNs: lookup.isbns})
	}
	if lookup.fileHash == "" {
		return nil, nil
	}
	bookID, err := s.calibreRepo.FindUnambiguousBookIDByCompletedFileHash(ctx, ownerLibraryID, lookup.fileHash)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	existing, err = s.bookRepo.GetByID(ctx, bookID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if existing.LibraryID != ownerLibraryID {
		return nil, nil
	}
	return existing, nil
}

func (s *CalibreSyncService) bindCalibreImportBook(ctx context.Context, existing *models.Book, sourceKey string, authorIDs, tagIDs []int64) (*models.Book, bool, error) {
	inserted, err := s.bookRepo.BindCalibreSourceKey(ctx, existing.LibraryID, existing.ID, sourceKey, authorIDs, tagIDs)
	if err != nil {
		return nil, false, err
	}
	if inserted {
		return existing, true, nil
	}
	bound, err := s.bookRepo.FindByCalibreSourceKey(ctx, existing.LibraryID, sourceKey)
	return bound, false, err
}

// findOrCreateCalibreImportBook permits blank-fill only for the caller that
// attached a new source key to an existing book through ISBN or file evidence.
func (s *CalibreSyncService) findOrCreateCalibreImportBook(
	ctx context.Context,
	incoming *models.Book,
	sourceKey string,
	lookups []calibreImportLookup,
	initialLinks func() (authorIDs, tagIDs []int64, err error),
) (*models.Book, bool, error) {
	existing, err := s.bookRepo.FindByCalibreSourceKey(ctx, incoming.LibraryID, sourceKey)
	if !errors.Is(err, db.ErrNotFound) {
		return existing, false, err
	}

	// A rejected match makes its key unsafe. A miss can reserve the key
	// so independent sources with the same evidence converge on import.
	availableKeys := make([]string, 0, len(lookups)+1)
	for _, lookup := range lookups {
		existing, err := s.findCalibreImportBook(ctx, incoming.LibraryID, lookup)
		if err != nil {
			return nil, false, err
		}
		if existing == nil {
			availableKeys = append(availableKeys, lookup.workKey)
		} else if !calibreImportYearsConflict(existing, incoming) {
			authorIDs, tagIDs, err := initialLinks()
			if err != nil {
				return nil, false, err
			}
			return s.bindCalibreImportBook(ctx, existing, sourceKey, authorIDs, tagIDs)
		}
	}

	authorIDs, tagIDs, err := initialLinks()
	if err != nil {
		return nil, false, err
	}
	availableKeys = append(availableKeys, sourceKey)
	for _, workKey := range availableKeys {
		created, err := s.bookRepo.CreateCalibreImport(ctx, incoming, workKey, sourceKey, authorIDs, tagIDs)
		if err == nil {
			return created, false, nil
		}
		if !errors.Is(err, db.ErrDuplicate) {
			return nil, false, err
		}
		// A competing import may have won either the source key or the
		// shared work key while this import was creating the book.
		existing, err := s.bookRepo.FindByCalibreSourceKey(ctx, incoming.LibraryID, sourceKey)
		if !errors.Is(err, db.ErrNotFound) {
			return existing, false, err
		}
		existing, err = s.bookRepo.FindByWorkKeyInLibrary(ctx, incoming.LibraryID, workKey)
		if errors.Is(err, db.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		if workKey == sourceKey || !calibreImportYearsConflict(existing, incoming) {
			return s.bindCalibreImportBook(ctx, existing, sourceKey, authorIDs, tagIDs)
		}
	}
	return nil, false, errors.New("calibre import could not reserve a book identity")
}

func (s *CalibreSyncService) calibreImportLinks(ctx context.Context, reader calibreReader, calibreBookID int64, authors []calibre.CalibreAuthor) ([]int64, []int64, error) {
	tags, err := reader.GetBookTags(ctx, calibreBookID)
	if err != nil {
		return nil, nil, fmt.Errorf("getting Calibre tags: %w", err)
	}
	authorIDs := make([]int64, 0, len(authors))
	for i := range authors {
		id, err := s.findOrCreateAuthor(ctx, &authors[i])
		if err != nil {
			return nil, nil, fmt.Errorf("finding or creating author %q: %w", authors[i].Name, err)
		}
		authorIDs = append(authorIDs, id)
	}
	tagIDs, err := s.findOrCreateTags(ctx, tags)
	if err != nil {
		return nil, nil, fmt.Errorf("resolving tag ids: %w", err)
	}
	return authorIDs, tagIDs, nil
}

// importBook creates a new book in our database from a Calibre book, links
// its authors + tags, upserts its publisher / series, populates digital_files
// rows with file_hash for each observed format, and records the mapping.
// Returns the created book mapping so the caller can attach it to the
// presence snapshot.
//
// Wave-3 enrichment: before MapBook, we enrich cb with Language, Publisher,
// Series, and Rating by issuing per-book reader calls. The mapper then has
// every Calibre-side column it needs to produce a faithful domain Book in
// one pass. PublisherID / SeriesID cannot be set at mapping time (they are
// lit-ledger-side FK ids, not Calibre data); the sync service resolves them
// via UpsertPublisher / UpsertSeries immediately before Create so the book
// row lands with its FKs populated in a single INSERT.
func (s *CalibreSyncService) importBook(
	ctx context.Context,
	library *models.CalibreLibrary,
	sourceRoot string,
	cb *calibre.CalibreBook,
	reader calibreReader,
	formatHashes map[string]calibreFormatRecord,
) (*models.CalibreBookMapping, error) {
	// Enrich cb with sidecar fields the mapper needs. Errors here are fatal
	// for the book — a partial enrichment would silently drop fields the
	// book-detail page is supposed to render.
	if cb.Language == "" {
		lang, err := reader.GetBookLanguage(ctx, cb.ID)
		if err != nil {
			return nil, fmt.Errorf("reading calibre book language: %w", err)
		}
		cb.Language = lang
	}
	if cb.Rating == nil {
		rating, err := reader.GetBookRating(ctx, cb.ID)
		if err != nil {
			return nil, fmt.Errorf("reading calibre book rating: %w", err)
		}
		cb.Rating = rating
	}
	if cb.Publisher == "" {
		publisher, err := reader.GetBookPublisher(ctx, cb.ID)
		if err != nil {
			return nil, fmt.Errorf("reading calibre book publisher: %w", err)
		}
		cb.Publisher = publisher
	}
	if cb.Series == nil {
		series, err := reader.GetBookSeries(ctx, cb.ID)
		if err != nil {
			return nil, fmt.Errorf("reading calibre book series: %w", err)
		}
		cb.Series = series
	}

	calibreIdentifiers, err := reader.GetBookIdentifiers(ctx, cb.ID)
	if err != nil {
		// The source binding remains stable when ISBNs become readable again.
		s.logger.Warn("calibre sync: reading identifiers", "calibreBookID", cb.ID, "error", err)
		calibreIdentifiers = nil
	}
	calibreAuthors, err := reader.GetBookAuthors(ctx, cb.ID)
	if err != nil {
		return nil, fmt.Errorf("getting calibre authors: %w", err)
	}

	book := calibre.MapBook(cb)
	book.LibraryID = library.OwnerLibraryID

	// Pre-compute the per-book format set so we can stamp `media_type`
	// onto the Book before Create rather than PATCHing it in afterwards.
	// A failure here is non-fatal (mirrors the post-Create fallback below):
	// we log and let media_type default to unknown, and the format set
	// is also not written. The next sync gets another chance to fix it.
	var preBookFormats []models.BookFormat
	if s.bookFormatRepo != nil {
		var bfErr error
		preBookFormats, bfErr = s.buildBookFormatRows(ctx, 0, cb, reader)
		if bfErr != nil {
			s.logger.Warn("calibre sync: building book_formats",
				"calibreBookID", cb.ID, "error", bfErr)
			preBookFormats = nil
		}
	}
	// DeriveMediaType uses formats as the primary signal, so the
	// source id is informational for Calibre's case. We pass the
	// registry constant rather than a string literal so a rename of
	// the Calibre source id is a compiler-guided refactor.
	book.MediaType = DeriveMediaType(preBookFormats, sources.CalibreID)

	// These idempotent source lookups resolve publisher and series foreign
	// keys for either a new book or the blank-fill on a first attachment.
	if cb.Publisher != "" {
		publisherID, err := s.bookRepo.UpsertPublisher(ctx, nil, cb.Publisher)
		if err != nil {
			return nil, fmt.Errorf("upserting publisher %q: %w", cb.Publisher, err)
		}
		book.PublisherID = &publisherID
	}
	if cb.Series != nil && strings.TrimSpace(cb.Series.Name) != "" {
		seriesID, err := s.bookRepo.UpsertSeries(ctx, nil, cb.Series.Name, cb.Series.Sort)
		if err != nil {
			return nil, fmt.Errorf("upserting series %q: %w", cb.Series.Name, err)
		}
		book.SeriesID = &seriesID
		// Persist the position whenever the book belongs to a series —
		// including 0.0, which is a legitimate "prequel" marker in Calibre.
		// The earlier `cb.SeriesIndex != 0` guard silently dropped
		// prequels; treating membership in a series (cb.Series != nil)
		// as the signal instead fixes that.
		pos := cb.SeriesIndex
		book.SeriesPosition = &pos
	}

	// Titles and author credits alone cannot identify a Calibre work.
	// Source coordinates let a retry find its own book without folding
	// unrelated rows or depending on a reusable registration ID.
	sourceKey := calibreSourceWorkKey(sourceRoot, cb, calibreAuthors, book.PublicationDate)
	lookups := make([]calibreImportLookup, 0, 2)
	if isbn, forms := calibreImportISBNs(calibreIdentifiers); isbn != "" {
		lookups = append(lookups, calibreImportLookup{workKey: "isbn:" + isbn, isbns: forms})
	}
	if hash := pickCanonicalFormatHash(formatHashes); hash != nil {
		lookups = append(lookups, calibreImportLookup{workKey: "calibre-file:" + *hash, fileHash: *hash})
	}

	stored, shouldMerge, err := s.findOrCreateCalibreImportBook(ctx, book, sourceKey, lookups, func() ([]int64, []int64, error) {
		return s.calibreImportLinks(ctx, reader, cb.ID, calibreAuthors)
	})
	if err != nil {
		return nil, fmt.Errorf("finding or creating Calibre book %d: %w", cb.ID, err)
	}
	bookID := stored.ID
	if shouldMerge {
		if err := mergeAndUpdateBook(ctx, s.bookRepo, stored, book); err != nil {
			s.logger.Warn("calibre sync: merging metadata", "bookID", bookID, "error", err)
		}
	}

	// Persist the book_formats set so the book-detail page can render the
	// "Editions & Copies" list without round-tripping Calibre. Reuse the
	// preBookFormats slice computed above for the media_type derivation —
	// it was produced from the exact same `reader.GetBookFormats` call,
	// so re-fetching here would be a wasted round-trip. Stamp BookID on
	// each row now that we have the real id. Failures are logged but not
	// fatal for the same reason as digital_files: the book mapping is
	// still useful and the next sync replaces the set.
	if s.bookFormatRepo != nil && len(preBookFormats) > 0 {
		for i := range preBookFormats {
			preBookFormats[i].BookID = bookID
		}
		persistFormats := s.bookFormatRepo.Replace
		if cb.UUID != "" {
			persistFormats = s.bookFormatRepo.Merge
		}
		if err := persistFormats(ctx, bookID, preBookFormats); err != nil {
			s.logger.Warn("calibre sync: recording book_formats",
				"calibreBookID", cb.ID, "bookID", bookID, "error", err)
		}
	}

	// PR-4 Workstream 4c: materialize one digital edition per Calibre
	// format and recompute media_type from the full set. Idempotent via
	// the editions_unique_bst partial UNIQUE index: re-running a sync on
	// the same library produces zero changes.
	//
	// Edition writes MUST happen BEFORE writeDigitalFilesForFormats: the
	// digital_files chain FKs into editions(id), and — since the
	// migration-021 dedup fix — calibre.InsertDigitalFileForEdition no
	// longer creates edition rows of its own. We collect a map from the
	// Calibre format key (lowercase extension, e.g. "epub", "txt") to the
	// upserted edition id so each subsequent digital_files write can
	// attach to the correct edition without another lookup. The map is
	// keyed by the Calibre format rather than the whitelisted editions
	// format because the whitelist mapping is non-injective (both "txt"
	// and "rtf" collapse to "other"): keying by the mapped value would
	// make two digital_files writes for different Calibre formats land
	// on the same edition, which then leaks one file into the wrong row
	// on a subsequent update.
	editionIDByFormat := make(map[string]int64, len(preBookFormats))
	{
		externalID := fmt.Sprintf("%d", cb.ID)
		for i := range preBookFormats {
			edition := &models.Edition{
				BookID:     bookID,
				SourceID:   sources.CalibreID,
				IsPhysical: false,
				Format:     mapEditionFormat(preBookFormats[i].Format),
				ExternalID: externalID,
			}
			editionID, err := s.editionsRepo.UpsertByBookSourceFormat(ctx, edition)
			if err != nil {
				s.logger.Warn("calibre sync: upserting edition",
					"bookID", bookID, "format", preBookFormats[i].Format, "error", err)
				continue
			}
			// preBookFormats[i].Format is already lowercase per
			// buildBookFormatRows (it funnels through MapCalibreFormat
			// which lowercases). formatHashes is keyed by the same
			// MapCalibreFormat output, so the two agree.
			editionIDByFormat[preBookFormats[i].Format] = editionID
		}
		// Even when preBookFormats is empty (a format-less Calibre book
		// is rare but possible — e.g. a Calibre-side data-table row
		// survived without a corresponding book_formats entry, or the
		// bookFormatRepo is unwired in a test), attach a catch-all
		// digital edition so the book still carries a source=calibre
		// row and the merged media_type reflects its digital nature.
		//
		// Contract: formatHashes may still be non-empty in this branch
		// (hashFormatsForBook reads from Calibre's data table directly,
		// bypassing buildBookFormatRows). If it is, every format key
		// must still resolve to an edition id so writeDigitalFilesForFormats
		// can attach the digital_files rows. We point every hash's key
		// at the one catch-all edition — the digital_files table allows
		// multiple files per edition_id (no UNIQUE on that column), so
		// several Calibre formats fanning into a single 'other' edition
		// is safe.
		if len(preBookFormats) == 0 {
			edition := &models.Edition{
				BookID:     bookID,
				SourceID:   sources.CalibreID,
				IsPhysical: false,
				Format:     "other",
				ExternalID: externalID,
			}
			catchAllID, err := s.editionsRepo.UpsertByBookSourceFormat(ctx, edition)
			if err != nil {
				s.logger.Warn("calibre sync: upserting catch-all edition", "bookID", bookID, "error", err)
			} else {
				for formatKey := range formatHashes {
					editionIDByFormat[formatKey] = catchAllID
				}
			}
		}
	}

	if cb.UUID == "" {
		if err := s.writeDigitalFilesForFormats(ctx, bookID, cb, formatHashes, editionIDByFormat); err != nil {
			// Digital-file write failures are logged but not fatal: the book
			// mapping and presence snapshot are still useful, and a subsequent
			// sync can fill the hash in.
			s.logger.Warn("calibre sync: writing digital_files",
				"calibreBookID", cb.ID, "bookID", bookID, "error", err)
		}

	}

	if err := s.bookRepo.RecomputeMediaTypeFromEditions(ctx, bookID); err != nil {
		s.logger.Warn("calibre sync: recomputing media_type", "bookID", bookID, "error", err)
	}

	mapping := &models.CalibreBookMapping{
		LibraryID:           library.ID,
		CalibreBookID:       cb.ID,
		BookID:              bookID,
		LastSyncAt:          models.Now(),
		SourceTitleBaseline: &cb.Title,
		SourceBookUUID:      cb.UUID,
	}
	if _, err := s.calibreRepo.CreateBookMapping(ctx, mapping); err != nil {
		return nil, fmt.Errorf("creating book mapping: %w", err)
	}

	return mapping, nil
}

// findOrCreateTags resolves tag names into lit-ledger tag ids, creating
// missing rows as it goes. Empty or whitespace-only names are skipped. The
// returned slice is ordered to match the input; duplicates (case-sensitive)
// are collapsed.
func (s *CalibreSyncService) findOrCreateTags(ctx context.Context, names []string) ([]int64, error) {
	ids := make([]int64, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		existing, err := s.tagRepo.GetByName(ctx, name)
		switch {
		case err == nil:
			ids = append(ids, existing.ID)
		case errors.Is(err, db.ErrNotFound):
			id, cErr := s.tagRepo.Create(ctx, &models.Tag{Name: name})
			if cErr != nil {
				return nil, fmt.Errorf("creating tag %q: %w", name, cErr)
			}
			ids = append(ids, id)
		default:
			return nil, fmt.Errorf("looking up tag %q: %w", name, err)
		}
	}
	return ids, nil
}

// writeDigitalFilesForFormats writes one digital_files row per observed
// format against the pre-upserted edition id for that format. The caller
// (importBook) is responsible for upserting the edition row via
// EditionsRepository.UpsertByBookSourceFormat BEFORE this method runs, so
// every digital_files write attaches to a canonical source='calibre' edition
// rather than inserting a fresh NULL-source duplicate per call.
//
// editionIDByFormat keys on the lowercase Calibre format (the output of
// calibre.MapCalibreFormat) — the same key used to build formatHashes — so
// lookups are direct. Formats without a resolved edition id are skipped
// with a warning; the upsert failure was already logged by the caller.
func (s *CalibreSyncService) writeDigitalFilesForFormats(
	ctx context.Context,
	bookID int64,
	cb *calibre.CalibreBook,
	formatHashes map[string]calibreFormatRecord,
	editionIDByFormat map[string]int64,
) error {
	if len(formatHashes) == 0 {
		return nil
	}

	// Deterministic iteration order so test assertions can rely on it.
	formats := make([]string, 0, len(formatHashes))
	for f := range formatHashes {
		formats = append(formats, f)
	}
	sort.Strings(formats)

	for _, formatKey := range formats {
		rec := formatHashes[formatKey]
		editionID, ok := editionIDByFormat[formatKey]
		if !ok || editionID <= 0 {
			// Either editionsRepo is unwired or the earlier upsert
			// failed — either way, skipping here is safer than
			// falling back to a legacy NULL-source insert that
			// would re-seed the dedup bug migration 021 guards
			// against.
			s.logger.Warn("calibre sync: skipping digital_files write (no resolved edition id)",
				"calibreBookID", cb.ID, "format", formatKey)
			continue
		}
		if _, err := s.calibreRepo.InsertDigitalFileForEdition(
			ctx, editionID, rec.Path, rec.Hash, cb.ID,
		); err != nil {
			return fmt.Errorf("inserting digital_file for format %s: %w", formatKey, err)
		}
	}
	return nil
}

// buildBookFormatRows reads the full Calibre format set for cb and maps each
// row into a models.BookFormat suitable for BookFormatRepository.Replace.
// Every Calibre format surfaces regardless of whether the underlying file
// was successfully hashed — the UI cares about the format being present,
// not whether a hash exists. The relative_path uses the same safe-join
// rules as digital_files so a traversal in Calibre's books.path can never
// land in book_formats. Duplicate formats (same lowercase extension) are
// collapsed; Calibre's schema permits only one data row per (book, format)
// in practice but the map dedupe keeps the Replace call safe.
func (s *CalibreSyncService) buildBookFormatRows(
	ctx context.Context,
	bookID int64,
	cb *calibre.CalibreBook,
	reader calibreReader,
) ([]models.BookFormat, error) {
	formats, err := reader.GetBookFormats(ctx, cb.ID)
	if err != nil {
		return nil, fmt.Errorf("listing formats: %w", err)
	}
	if len(formats) == 0 {
		return nil, nil
	}

	relBookPath, ok := calibre.SafeRelativeLibraryPath(cb.Path)
	if !ok {
		// An unsafe path in Calibre is not a reason to drop format
		// metadata — we persist the format + size, but leave
		// relative_path NULL so the download endpoint refuses to serve
		// the file. The detail page can still render the list.
		relBookPath = ""
	}

	seen := make(map[string]struct{}, len(formats))
	out := make([]models.BookFormat, 0, len(formats))
	for i := range formats {
		f := &formats[i]
		lowerFmt := calibre.MapCalibreFormat(f)
		if lowerFmt == "" {
			continue
		}
		if _, dup := seen[lowerFmt]; dup {
			continue
		}
		seen[lowerFmt] = struct{}{}

		var relPath string
		if relBookPath != "" && f.Name != "" {
			// CRITICAL-2 (PR-C2): same chokepoint as hashFormatsForBook —
			// reject f.Name shapes that would escape relBookPath when
			// joined. On rejection leave relPath empty (the download
			// endpoint refuses to serve empty-relpath rows).
			if err := calibre.SafeFilenameSegment(f.Name); err != nil {
				s.logger.Warn("calibre sync: rejecting unsafe format filename segment in book_formats",
					"calibreBookID", cb.ID, "format", lowerFmt, "name", f.Name, "error", err)
			} else {
				relPath = filepath.Join(relBookPath, f.Name+"."+lowerFmt)
			}
		}
		out = append(out, models.BookFormat{
			BookID:       bookID,
			Format:       lowerFmt,
			RelativePath: relPath,
			SizeBytes:    f.UncompressedSize,
		})
	}
	return out, nil
}

// findOrCreateAuthor looks up an author by name; if not found, creates a new one.
func (s *CalibreSyncService) findOrCreateAuthor(ctx context.Context, ca *calibre.CalibreAuthor) (int64, error) {
	existing, err := s.authorRepo.GetByName(ctx, ca.Name)
	if err == nil {
		return existing.ID, nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return 0, fmt.Errorf("looking up author: %w", err)
	}

	author := calibre.MapAuthor(ca)
	id, err := s.authorRepo.Create(ctx, author)
	if err != nil {
		return 0, fmt.Errorf("creating author: %w", err)
	}
	return id, nil
}

// validateLibraryPath checks that the path is non-empty, exists, is a directory,
// and contains a Calibre metadata.db file.
func validateLibraryPath(libraryPath string) error {
	if strings.TrimSpace(libraryPath) == "" {
		return &ValidationError{Field: "libraryPath", Message: "must not be empty"}
	}

	info, err := os.Stat(libraryPath)
	if err != nil {
		return &ValidationError{Field: "libraryPath", Message: "path does not exist or is not accessible"}
	}
	if !info.IsDir() {
		return &ValidationError{Field: "libraryPath", Message: "path is not a directory"}
	}

	metadataPath := filepath.Join(libraryPath, "metadata.db")
	if _, err := os.Stat(metadataPath); err != nil {
		return &ValidationError{Field: "libraryPath", Message: "directory does not contain metadata.db"}
	}

	return nil
}

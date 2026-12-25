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

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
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
	ListBooksForSync(ctx context.Context, includeFormats func(*calibre.CalibreBook) bool, observe func(*calibre.CalibreBook)) ([]calibre.CalibreBook, error)
	GetBookForSync(ctx context.Context, bookID int64) (*calibre.CalibreBook, error)
	GetBookAuthors(ctx context.Context, bookID int64) ([]calibre.CalibreAuthor, error)
	GetBookFormats(ctx context.Context, bookID int64) ([]calibre.CalibreFormat, error)
	GetBookTags(ctx context.Context, bookID int64) ([]string, error)
	GetBookSeries(ctx context.Context, bookID int64) (*calibre.CalibreSeries, error)
	GetBookPublisher(ctx context.Context, bookID int64) (string, error)
	GetBookLanguage(ctx context.Context, bookID int64) (string, error)
	GetBookRating(ctx context.Context, bookID int64) (*float64, error)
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
	ListBooksForSync(ctx context.Context, includeFormats func(*calibre.CalibreBook) bool, observe func(*calibre.CalibreBook)) ([]calibre.CalibreBook, error)
	GetBookForSync(ctx context.Context, bookID int64) (*calibre.CalibreBook, error)
	GetBookAuthors(ctx context.Context, bookID int64) ([]calibre.CalibreAuthor, error)
	GetBookFormats(ctx context.Context, bookID int64) ([]calibre.CalibreFormat, error)
	GetBookTags(ctx context.Context, bookID int64) ([]string, error)
	GetBookSeries(ctx context.Context, bookID int64) (*calibre.CalibreSeries, error)
	GetBookPublisher(ctx context.Context, bookID int64) (string, error)
	GetBookLanguage(ctx context.Context, bookID int64) (string, error)
	GetBookRating(ctx context.Context, bookID int64) (*float64, error)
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

	scheduler *SchedulerService

	syncMu        sync.Mutex
	registrations map[int64]*calibreRegistration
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

// WithScheduler wires schedule timer retirement into registration removal.
func (s *CalibreSyncService) WithScheduler(scheduler *SchedulerService) *CalibreSyncService {
	s.scheduler = scheduler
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
// [eventbus.ActionProgress], [eventbus.ActionStatus], or
// [eventbus.ActionDeleted]. The payload is JSON-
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
		registrations:  make(map[int64]*calibreRegistration),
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
	library.CurrentFieldConflicts, err = s.calibreRepo.CurrentFieldConflicts(ctx, id)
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
	if err := validateCalibreLibrarySettings(lib.Name, lib.LibraryPath); err != nil {
		return err
	}
	registration := s.retainCalibreRegistration(lib.ID)
	defer s.releaseCalibreRegistration(lib.ID, registration)
	registration.mu.Lock()
	defer registration.mu.Unlock()
	if _, err := s.updateCalibreRegistration(ctx, registration, lib.ID, func(*models.CalibreLibrary) *models.CalibreLibrary { return lib }); err != nil {
		return err
	}
	s.publishLibraryEvent(ctx, eventbus.ActionUpdated, lib.ID)
	return nil
}

// UpdateLibrarySettings changes the settings exposed by the Calibre library API.
func (s *CalibreSyncService) UpdateLibrarySettings(ctx context.Context, id int64, name, path string, active *bool) (*models.CalibreLibrary, error) {
	if err := validateCalibreLibrarySettings(name, path); err != nil {
		return nil, err
	}
	registration := s.retainCalibreRegistration(id)
	defer s.releaseCalibreRegistration(id, registration)
	registration.mu.Lock()
	defer registration.mu.Unlock()
	library, err := s.updateCalibreRegistration(ctx, registration, id, func(current *models.CalibreLibrary) *models.CalibreLibrary {
		current.Name = name
		current.LibraryPath = path
		if active != nil {
			current.IsActive = *active
		}
		return current
	})
	if err != nil {
		return nil, err
	}
	s.publishLibraryEvent(ctx, eventbus.ActionUpdated, id)
	library.CurrentTitleConflicts, err = s.calibreRepo.CurrentTitleConflicts(ctx, id)
	if err != nil {
		return nil, err
	}
	library.CurrentFieldConflicts, err = s.calibreRepo.CurrentFieldConflicts(ctx, id)
	if err != nil {
		return nil, err
	}
	return library, nil
}

func validateCalibreLibrarySettings(name, path string) error {
	if strings.TrimSpace(name) == "" {
		return &ValidationError{Field: "name", Message: "must not be empty"}
	}
	return validateLibraryPath(path)
}

// DeleteLibrary removes a Calibre library by ID.
func (s *CalibreSyncService) DeleteLibrary(ctx context.Context, id int64) error {
	remove := s.removeCalibreRegistration
	var err error
	if s.scheduler != nil {
		err = s.scheduler.removeCalibreRegistration(ctx, id, remove)
	} else {
		err = remove(ctx, id)
	}
	if err != nil {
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

// SyncAsync starts a background sync and returns its initial log immediately.
func (s *CalibreSyncService) SyncAsync(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error) {
	run, err := s.beginCalibreSync(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	initialLog := *run.log
	//#nosec G118 -- the background sync deliberately survives the request
	go func() {
		ctx := WithActivity(context.Background(), calibreSyncSubResource, strconv.FormatInt(run.log.ID, 10))
		if err := s.runCalibreSync(ctx, run); err != nil {
			s.logger.Warn("calibre sync failed", "libraryID", libraryID, "syncLogID", run.log.ID, "error", err)
		}
	}()
	return &initialLog, nil
}

// Sync performs a full synchronous import of books from the specified Calibre library.
func (s *CalibreSyncService) Sync(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error) {
	run, err := s.beginCalibreSync(ctx, libraryID)
	if err != nil {
		return nil, err
	}
	return run.log, s.runCalibreSync(ctx, run)
}

func (s *CalibreSyncService) publishCalibreSyncStarted(ctx context.Context, log *models.CalibreSyncLog) {
	s.publishSyncEvent(ctx, eventbus.ActionCreated, log.LibraryID, log.ID, map[string]any{
		"libraryId": log.LibraryID,
		"syncLogId": log.ID,
		"status":    "running",
	})
}

func (s *CalibreSyncService) runCalibreSync(ctx context.Context, run *calibreSyncRun) (retErr error) {
	var snapshot *calibreSyncSnapshot
	registration := run.registration
	defer s.releaseCalibreRegistration(run.library.ID, registration)
	defer func() {
		if recovered := recover(); recovered != nil {
			retErr = fmt.Errorf("panic in Calibre sync: %v\n%s", recovered, debug.Stack())
		}
		registration.mu.Lock()
		defer registration.mu.Unlock()
		defer run.stopFileMatchingLocked()
		defer func() {
			if registration.run == run {
				registration.run = nil
			}
		}()
		retErr = s.finishCalibreSync(ctx, run, snapshot, retErr)
	}()
	snapshot, retErr = s.doSync(ctx, run)
	return retErr
}

func (s *CalibreSyncService) finishCalibreSync(ctx context.Context, run *calibreSyncRun, snapshot *calibreSyncSnapshot, syncErr error) error {
	log := run.log
	if run.invalidated != nil {
		if !errors.Is(syncErr, run.invalidated) {
			syncErr = errors.Join(run.invalidated, syncErr)
		}
	} else if snapshot != nil {
		if err := s.publishCalibreSnapshot(ctx, log.LibraryID, snapshot); err != nil {
			syncErr = err
		}
	}
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(syncErr, ctxErr) {
		syncErr = errors.Join(syncErr, ctxErr)
	}

	now := models.Now()
	log.CompletedAt = &now
	log.Status = "completed"
	if syncErr != nil {
		log.Status = "failed"
		log.ErrorMessage = syncErr.Error()
	}
	// Removal cascades to the old log. SQLite can reuse the ID.
	if run.invalidated == errCalibreRegistrationRemoved {
		return syncErr
	}

	logCtx := ctx
	if syncErr != nil {
		// A failed sync still needs a terminal status after cancellation.
		var cancel context.CancelFunc
		logCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
	}
	if err := s.calibreRepo.UpdateSyncLog(logCtx, log); err != nil {
		syncErr = fmt.Errorf("updating sync log: %w", errors.Join(syncErr, err))
		if log.Status == "failed" {
			return syncErr
		}
		recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		failed := *log
		failed.Status = "failed"
		failed.ErrorMessage = syncErr.Error()
		updated, recoveryErr := s.calibreRepo.FailRunningSyncLog(recoveryCtx, &failed)
		if recoveryErr != nil || !updated {
			return errors.Join(syncErr, recoveryErr)
		}
		*log = failed
		logCtx = recoveryCtx
	}
	if syncErr == nil {
		// The completed result and its verified keys are committed at this point.
		timestampCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.calibreRepo.UpdateLastSyncAt(timestampCtx, log.LibraryID, now); err != nil {
			syncErr = fmt.Errorf("updating library last_sync_at: %w", err)
		}
	}

	s.publishSyncEvent(logCtx, eventbus.ActionStatus, log.LibraryID, log.ID, map[string]any{
		"libraryId":    log.LibraryID,
		"syncLogId":    log.ID,
		"status":       log.Status,
		"booksAdded":   log.BooksAdded,
		"booksUpdated": log.BooksUpdated,
		"booksSkipped": log.BooksSkipped,
		"error":        log.ErrorMessage,
	})
	return syncErr
}

type calibreSyncSnapshot struct {
	presence          []*models.CalibreBookPresence
	currentCalibreIDs map[int64]struct{}
}

func (s *CalibreSyncService) publishCalibreSnapshot(ctx context.Context, libraryID int64, snapshot *calibreSyncSnapshot) (retErr error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			retErr = fmt.Errorf("panic publishing Calibre sync snapshot: %v\n%s", recovered, debug.Stack())
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.calibreRepo.BulkCreateBookPresence(ctx, snapshot.presence); err != nil {
		return fmt.Errorf("bulk creating presence rows: %w", err)
	}
	if err := s.emitTombstoneDiff(ctx, libraryID, snapshot.currentCalibreIDs); err != nil {
		return fmt.Errorf("computing tombstone diff: %w", err)
	}
	return nil
}

// doSync reads Calibre, imports or updates books, and collects the presence
// snapshot that finalization publishes with the sync outcome.
//
// Individual book import failures are logged and skipped rather than
// aborting the whole sync. Publication is coordinated with registration edits.
func (s *CalibreSyncService) doSync(ctx context.Context, run *calibreSyncRun) (*calibreSyncSnapshot, error) {
	lib, syncLog := run.library, run.log
	defer func() {
		if s.bus != nil && syncLog.BooksUpdated > 0 {
			s.bus.Publish(ctx, eventbus.MustNewEvent(
				eventbus.TopicBooks,
				eventbus.ActionUpdated,
				eventbus.WithInvalidate([]string{"books"}),
			))
		}
	}()
	// Defensive: editionsRepo is required post-migration-021. All three
	// production call sites (cmd/server/main.go, internal/api/router.go,
	// and the test helper newSyncService) chain .WithEditions(...) after
	// New; this guard surfaces a misconfiguration as a clear error
	// rather than a segfault deeper in importBook.
	if s.editionsRepo == nil {
		return nil, fmt.Errorf("calibre sync service: editionsRepo is required (wire via WithEditions)")
	}

	reader, err := s.readerOpener(lib.LibraryPath)
	if err != nil {
		return nil, fmt.Errorf("opening calibre database: %w", err)
	}
	defer reader.Close()

	root, err := os.OpenRoot(lib.LibraryPath)
	if err != nil {
		return nil, fmt.Errorf("opening Calibre asset root: %w", err)
	}
	defer func() { _ = root.Close() }()

	var stored []models.CalibreBookMapping
	if err := run.publish(ctx, func() error {
		var err error
		stored, err = s.calibreRepo.ListBookMappings(ctx, lib.ID)
		if err != nil {
			return fmt.Errorf("reading mappings for Calibre library %d: %w", lib.ID, err)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	mappings := make(map[int64]*models.CalibreBookMapping, len(stored))
	for i := range stored {
		mappings[stored[i].CalibreBookID] = &stored[i]
	}

	isbnFiles := make(map[int64]map[string]os.FileInfo)
	calibreBooks, err := reader.ListBooksForSync(ctx, func(book *calibre.CalibreBook) bool {
		if !canObserveCalibreFormats(mappings[book.ID], book.UUID) {
			return false
		}
		isbn, _ := calibreImportISBNs(book.ISBNs)
		return isbn != ""
	}, func(book *calibre.CalibreBook) {
		isbnFiles[book.ID] = sampleCalibreFormatFiles(root, book.Path, book.Formats)
	})
	if err != nil {
		err = fmt.Errorf("reading calibre library %q: %w", lib.Name, err)
		if calibreBooks == nil {
			return nil, err
		}
	}

	currentCalibreIDs := make(map[int64]struct{}, len(calibreBooks))
	observedUUIDs := make(map[int64]string, len(calibreBooks))
	for _, book := range calibreBooks {
		currentCalibreIDs[book.ID] = struct{}{}
		observedUUIDs[book.ID] = book.UUID
	}
	if err := run.publish(ctx, func() error {
		for i := range stored {
			mapping := &stored[i]
			if observed, present := observedUUIDs[mapping.CalibreBookID]; (present && observed != mapping.SourceBookUUID) || (!present && mapping.SourceBookUUID != "") {
				// Withdraw unsafe coordinates even if a later per-book write fails.
				if err := s.calibreRepo.WithdrawMappedAssets(ctx, mapping.ID, lib.LibraryPath); err != nil {
					return fmt.Errorf("withdrawing Calibre asset source %d: %w", mapping.ID, err)
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	sourceRoot, err := db.NormalizeCalibreSourceRoot(lib.LibraryPath)
	if err != nil {
		return nil, err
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

		mapping := mappings[cb.ID]
		newSource := mapping == nil
		verifiedMappedSource := !newSource && cb.UUID != "" && mapping.SourceBookUUID == cb.UUID
		mayBindUUID := !newSource && cb.UUID != "" && mapping.SourceBookUUID == ""
		var formats []calibre.CalibreFormat
		var formatHashes map[string]calibreFormatRecord
		var cover string
		var assets []db.CalibreFormatAsset
		initialFiles, sampledForISBN := isbnFiles[cb.ID]
		canObserveFormats := canObserveCalibreFormats(mapping, cb.UUID)
		if canObserveFormats {
			formats = cb.Formats
			var err error
			if !sampledForISBN {
				formats, err = reader.GetBookFormats(ctx, cb.ID)
				if err != nil {
					return nil, fmt.Errorf("listing formats for Calibre book %d: %w", cb.ID, err)
				}
				initialFiles = sampleCalibreFormatFiles(root, cb.Path, formats)
			}
			formatHashes, err = s.hashFormatsForBook(ctx, root, cb, formats)
			if err != nil {
				return nil, fmt.Errorf("hashing formats for Calibre book %d: %w", cb.ID, err)
			}
			if cb.UUID != "" {
				cover, assets = mappedAssetPaths(root, cb, formatHashes)
			}
		}

		var observation calibreImportObservation
		var importErr error
		var isbn, sourceKey string
		var mappedFields db.CalibreSourceFields
		if mapping == nil {
			observation, importErr = s.observeCalibreImport(ctx, cb, reader, formats)
			isbn = observation.isbn
			sourceKey = calibreSourceWorkKey(sourceRoot, cb, observation.authors, cb.PubDate.Format(time.DateOnly))
		} else if canObserveFormats {
			isbn, _ = calibreImportISBNs(cb.ISBNs)
			switch {
			case cb.UUID != "" && isbn != "":
				sourceKey = db.CalibreSourceKey(sourceRoot, cb.ID, cb.UUID)
			case cb.UUID == "" && (isbn != "" || len(formatHashes) > 0):
				if authors, err := reader.GetBookAuthors(ctx, cb.ID); err == nil {
					sourceKey = calibreSourceWorkKey(sourceRoot, cb, authors, cb.PubDate.Format(time.DateOnly))
				}
			}
			// The same sidecar enrichment an import observes feeds field
			// ownership: a mapped book whose fields the curator never touched
			// follows the source, and the rest record conflicts.
			if mappedObservation, mappedErr := s.observeCalibreImport(ctx, cb, reader, formats); mappedErr != nil {
				s.logger.Warn("calibre sync: field ownership skipped without a readable source", "calibreBookID", cb.ID, "error", mappedErr)
			} else {
				mappedFields = s.calibreSourceFields(cb, mappedObservation)
			}
		}
		canonicalHash, additional := calibreFileMatchHashes(formatHashes)
		if isbn != "" && len(formatHashes) != len(formats) {
			// A partial format set can change which digest would identify this copy.
			canonicalHash = nil
			additional = nil
		}
		if cb.UUID != "" {
			observation.additionalFileHashes = additional
		}
		if !newSource && cb.UUID == "" && sourceKey != "" && mapping.BookID != 0 && canonicalHash != nil {
			// A legacy row can contribute its original reserved bytes on a
			// retry. A reused row or a different file has a different key.
			var err error
			verifiedMappedSource, err = s.calibreFileReservationMatches(ctx, lib.OwnerLibraryID, mapping.BookID, *canonicalHash, sourceKey)
			if err != nil {
				return nil, err
			}
		}
		if importErr == nil && canonicalHash != nil && (newSource || verifiedMappedSource || mayBindUUID) {
			// A peer may need evidence from a new source or a verified
			// retry. Recheck the source below after any wait.
			if err := run.acquireFileMatching(ctx, s.calibreRepo); err != nil {
				return nil, err
			}
		}
		if isbn != "" || canonicalHash != nil || (cb.UUID != "" && len(formatHashes) > 0) {
			current, err := reader.GetBookForSync(ctx, cb.ID)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			coordinatesChanged := current != nil &&
				(current.UUID != cb.UUID || current.Path != cb.Path || !slices.Equal(formats, current.Formats))
			filesChanged := !calibreFormatFilesUnchanged(root, initialFiles, formatHashes)
			if err != nil || current == nil || coordinatesChanged || filesChanged || !sameCalibreImportMetadata(cb, current) {
				if mapping != nil && mapping.SourceBookUUID != "" &&
					(errors.Is(err, calibre.ErrBookNotFound) || coordinatesChanged || filesChanged) {
					if withdrawErr := run.publish(ctx, func() error {
						return s.calibreRepo.WithdrawMappedAssets(ctx, mapping.ID, lib.LibraryPath)
					}); withdrawErr != nil {
						return nil, fmt.Errorf("withdrawing changed Calibre asset source %d: %w", mapping.ID, withdrawErr)
					}
				}
				// Preserve the listed row in presence history without publishing
				// a potentially mixed file hash or catalog association.
				presence := &models.CalibreBookPresence{
					SyncLogID: syncLog.ID, LibraryID: lib.ID, CalibreBookID: cb.ID, ObservedAt: models.Now(),
				}
				if err == nil && current != nil && mapping != nil && current.UUID != "" && current.UUID == mapping.SourceBookUUID {
					presence.BookID = &mapping.BookID
				}
				presenceBatch = append(presenceBatch, presence)
				s.logger.Warn("calibre sync: skipping unverified import observation", "calibreBookID", cb.ID, "error", err)
				continue
			}
		}
		sameBook := true
		verifiedFileSource := verifiedMappedSource
		if err := run.publish(ctx, func() error {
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
			if mapping != nil {
				refresh, err := s.refreshMappedBook(ctx, mapping, root.Name(), cb, cover, assets, mappedFields)
				if err != nil {
					return fmt.Errorf("refreshing mapped Calibre book %d: %w", cb.ID, err)
				}
				if refresh.title.Conflict != nil {
					syncLog.TitleConflicts = append(syncLog.TitleConflicts, *refresh.title.Conflict)
				}
				syncLog.FieldConflicts = append(syncLog.FieldConflicts, refresh.fieldConflicts...)
				sameBook = refresh.title.Conflict == nil || !refresh.title.Conflict.SourceIdentityChanged
				verifiedFileSource = verifiedFileSource || (mayBindUUID && sameBook)
				var isbnAdded bool
				if sameBook && isbn != "" {
					var isbnObservation db.CalibreISBNObservation
					isbnObservation, err = s.calibreISBNObservation(ctx, mapping.BookID, root.Name(), cb, isbn, sourceKey, canonicalHash)
					if err == nil && isbnObservation.ISBN13 != "" {
						isbnAdded, err = s.calibreRepo.FillMappedISBN(ctx, mapping.ID, isbnObservation)
					}
				}
				switch {
				case refresh.title.Updated || refresh.fieldsUpdated || (sameBook && refresh.assetsUpdated) || isbnAdded:
					syncLog.BooksUpdated++
				case refresh.title.Conflict == nil && err == nil:
					syncLog.BooksSkipped++
				}
				return err
			}
			if importErr != nil {
				return nil
			}
			mapping, verifiedFileSource, importErr = s.importBook(ctx, run, root.Name(), sourceKey, cb, observation, formatHashes, canonicalHash)
			if importErr != nil {
				return nil
			}
			if cb.UUID != "" {
				if _, _, _, _, err := s.calibreRepo.RefreshMappedBook(ctx, mapping.ID, root.Name(), cb.Title, cb.UUID, cover, assets, mappedFields); err != nil {
					return fmt.Errorf("recording assets for Calibre book %d: %w", cb.ID, err)
				}
			}
			syncLog.BooksAdded++
			return nil
		}); err != nil {
			return nil, err
		}
		if importErr != nil {
			errMsg := fmt.Sprintf("calibre book %d (%s): %v", cb.ID, cb.Title, importErr)
			s.logger.Warn("calibre sync: skipping import", "error", errMsg)
			importErrors = append(importErrors, errMsg)
			continue
		}
		if !sameBook {
			delete(currentCalibreIDs, cb.ID)
			continue
		}

		var bookID *int64
		if mapping != nil && mapping.BookID != 0 {
			id := mapping.BookID
			bookID = &id
		}

		var matchingHashes []string
		if verifiedFileSource && bookID != nil && canonicalHash != nil {
			matchingHashes = append([]string{*canonicalHash}, observation.additionalFileHashes...)
			if run.fileMatches == nil {
				run.fileMatches = make(calibreSyncFileMatches)
			}
			run.fileMatches.record(*bookID, matchingHashes)
		}

		presenceBatch = append(presenceBatch, &models.CalibreBookPresence{
			SyncLogID:          syncLog.ID,
			LibraryID:          lib.ID,
			CalibreBookID:      cb.ID,
			BookID:             bookID,
			FileHash:           canonicalHash,
			ObservedAt:         models.Now(),
			MatchingFileHashes: matchingHashes,
		})
	}

	snapshot := &calibreSyncSnapshot{presence: presenceBatch, currentCalibreIDs: currentCalibreIDs}
	if len(importErrors) > 0 {
		return snapshot, fmt.Errorf("failed to import %d book(s): %s", len(importErrors), strings.Join(importErrors, "; "))
	}
	return snapshot, nil
}

// calibreMappedRefresh carries one mapped-book refresh's outcomes into the
// sync log accounting.
type calibreMappedRefresh struct {
	title          db.CalibreTitleRefresh
	fieldConflicts []models.CalibreFieldConflict
	fieldsUpdated  bool
	assetsUpdated  bool
}

// calibreSourceFields reads the ownership-comparable source fields off an
// observed Calibre book and its sidecar enrichment.
func (s *CalibreSyncService) calibreSourceFields(cb *calibre.CalibreBook, observation calibreImportObservation) db.CalibreSourceFields {
	fields := db.CalibreSourceFields{
		Observed:    true,
		Description: cb.Description,
		Language:    cb.Language,
		Publisher:   cb.Publisher,
		Authors:     make([]db.CalibreSourceAuthor, 0, len(observation.authors)),
	}
	for _, author := range observation.authors {
		fields.Authors = append(fields.Authors, db.CalibreSourceAuthor{Name: author.Name, Sort: author.Sort})
	}
	if observation.tagErr != nil {
		// A failed tags read is not an empty source set: leave Tags nil so
		// this sync skips tag ownership instead of treating every tag as
		// removed. Imports fail hard on the same error; a refresh must not
		// delete links on a transient sidecar failure.
		s.logger.Warn("calibre sync: tag ownership skipped without a readable source", "calibreBookID", cb.ID, "error", observation.tagErr)
	} else {
		fields.Tags = normalizeCalibreTagNames(observation.tags)
	}
	if cb.Rating != nil {
		rating := *cb.Rating
		fields.Rating = &rating
	}
	if cb.Series != nil && strings.TrimSpace(cb.Series.Name) != "" {
		fields.Series = cb.Series.Name
		fields.SeriesSort = cb.Series.Sort
		position := cb.SeriesIndex
		fields.SeriesPosition = &position
	}
	return fields
}

func (s *CalibreSyncService) refreshMappedBook(ctx context.Context, mapping *models.CalibreBookMapping, root string, source *calibre.CalibreBook, cover string, assets []db.CalibreFormatAsset, fields db.CalibreSourceFields) (calibreMappedRefresh, error) {
	if mapping.SourceBookUUID != "" || source.UUID != "" {
		title, fieldConflicts, fieldsUpdated, assetsUpdated, err := s.calibreRepo.RefreshMappedBook(ctx, mapping.ID, root, source.Title, source.UUID, cover, assets, fields)
		return calibreMappedRefresh{title: title, fieldConflicts: fieldConflicts, fieldsUpdated: fieldsUpdated, assetsUpdated: assetsUpdated}, err
	}
	// A mapping without a source UUID cannot confirm identity, so fields
	// adopt equal values and report drift without ever writing on that path.
	title, fieldConflicts, fieldsUpdated, err := s.calibreRepo.RefreshMappedTitle(ctx, mapping.ID, source.Title, source.UUID, fields)
	return calibreMappedRefresh{title: title, fieldConflicts: fieldConflicts, fieldsUpdated: fieldsUpdated}, err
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
	return cover, calibreFormatAssets(formats, nil)
}

func calibreFormatAssets(formats map[string]calibreFormatRecord, verifiedHashes map[string]struct{}) []db.CalibreFormatAsset {
	var assets []db.CalibreFormatAsset
	for _, format := range slices.Sorted(maps.Keys(formats)) {
		record := formats[format]
		if verifiedHashes != nil {
			if _, verified := verifiedHashes[record.Hash]; !verified {
				continue
			}
		}
		assets = append(assets, db.CalibreFormatAsset{
			Format: format, EditionFormat: mapEditionFormat(format), Path: record.Path, Hash: record.Hash, Size: record.Size,
		})
	}
	return assets
}

// A matching integer ID provides no permission to read a replacement's files.
func canObserveCalibreFormats(mapping *models.CalibreBookMapping, uuid string) bool {
	return mapping == nil || mapping.SourceBookUUID == "" || mapping.SourceBookUUID == uuid
}

// calibreFormatRecord ties a digest to the opened file and Calibre's metadata.
type calibreFormatRecord struct {
	Path string
	Hash string
	Size int64
	Info os.FileInfo
}

func sampleCalibreFormatFiles(root *os.Root, bookPath string, formats []calibre.CalibreFormat) map[string]os.FileInfo {
	dir, ok := calibre.SafeRelativeLibraryPath(bookPath)
	if !ok {
		return nil
	}
	files := make(map[string]os.FileInfo, len(formats))
	for i := range formats {
		_, path, err := calibreFormatPath(dir, &formats[i])
		if err == nil && path != "" {
			// Record a missing file too, so a later appearance is detected.
			files[path], _ = calibre.StatLibraryFile(root, path)
		}
	}
	return files
}

func calibreFormatFilesUnchanged(root *os.Root, initial map[string]os.FileInfo, hashed map[string]calibreFormatRecord) bool {
	for _, format := range hashed {
		if !sameCalibreFile(initial[format.Path], format.Info) {
			return false
		}
	}
	for path, previous := range initial {
		current, _ := calibre.StatLibraryFile(root, path)
		if !sameCalibreFile(previous, current) {
			return false
		}
	}
	return true
}

func sameCalibreFile(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func calibreFormatPath(dir string, format *calibre.CalibreFormat) (extension, path string, err error) {
	extension = calibre.MapCalibreFormat(format)
	if extension == "" || format.Name == "" {
		return extension, "", nil
	}
	// Validate the source filename before joining it to the book directory.
	if err := calibre.SafeFilenameSegment(format.Name); err != nil {
		return extension, "", err
	}
	return extension, filepath.Join(dir, format.Name+"."+extension), nil
}

// The first nonempty format in extension order keeps the representative
// stable across syncs. Empty sidecars cannot distinguish catalog books.
func calibreFileMatchHashes(formats map[string]calibreFormatRecord) (*string, []string) {
	var representative *string
	var additional []string
	for _, extension := range slices.Sorted(maps.Keys(formats)) {
		format := formats[extension]
		if format.Info.Size() == 0 {
			continue
		}
		if representative == nil {
			representative = &format.Hash
		} else if format.Hash != *representative {
			additional = append(additional, format.Hash)
		}
	}
	slices.Sort(additional)
	return representative, slices.Compact(additional)
}

// hashFormatsForBook records readable formats by lowercase extension. Files
// that cannot be verified under the library root are omitted.
func (s *CalibreSyncService) hashFormatsForBook(
	ctx context.Context,
	libraryRoot *os.Root,
	cb *calibre.CalibreBook,
	formats []calibre.CalibreFormat,
) (map[string]calibreFormatRecord, error) {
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
		lowerFmt, relPath, err := calibreFormatPath(relBookPath, f)
		if err != nil {
			s.logger.Warn("calibre sync: rejecting unsafe format filename segment",
				"path", cb.Path, "calibreBookID", cb.ID, "format", lowerFmt, "name", f.Name, "error", err)
			continue
		}
		if relPath == "" {
			continue
		}
		hash, info, err := s.hasher.HashLibraryFileWithInfo(ctx, libraryRoot, relPath)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			s.logger.Warn("calibre sync: cannot hash format file",
				"path", relPath, "calibreBookID", cb.ID, "format", lowerFmt, "error", err)
			continue
		}
		out[lowerFmt] = calibreFormatRecord{Path: relPath, Hash: hash, Size: f.UncompressedSize, Info: info}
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
	workKey              string
	isbns                []string
	fileHash             string
	additionalFileHashes []string
	runFileMatch         int64
}

func sameCalibreImportMetadata(observed, current *calibre.CalibreBook) bool {
	if observed.Title != current.Title ||
		observed.AuthorSort != current.AuthorSort || !observed.PubDate.Equal(current.PubDate) ||
		!observed.LastModified.Equal(current.LastModified) || !observed.Timestamp.Equal(current.Timestamp) {
		return false
	}
	slices.Sort(observed.ISBNs)
	slices.Sort(current.ISBNs)
	return slices.Equal(observed.ISBNs, current.ISBNs)
}

func calibreImportISBNs(values []string) (string, []string) {
	var canonical, original10 string
	for _, value := range values {
		original := strings.TrimSpace(value)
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

func (s *CalibreSyncService) lookupCalibreImportBook(ctx context.Context, ownerLibraryID int64, lookup calibreImportLookup) (*models.Book, bool, error) {
	if lookup.fileHash != "" {
		bookID, ambiguous, err := s.calibreRepo.FindCalibreFileMatch(ctx, ownerLibraryID, lookup.fileHash, lookup.additionalFileHashes)
		if err != nil || ambiguous {
			return nil, ambiguous, err
		}
		switch bookID = combineCalibreFileMatches(bookID, lookup.runFileMatch); bookID {
		case ambiguousCalibreFileMatch:
			return nil, true, nil
		case 0:
			return nil, false, nil
		}
		existing, err := s.bookRepo.GetByID(ctx, bookID)
		if errors.Is(err, db.ErrNotFound) || (err == nil && existing.LibraryID != ownerLibraryID) {
			return nil, false, nil
		}
		return existing, false, err
	}

	existing, err := FindExistingBook(ctx, s.bookRepo, ExistingBookLookup{LibraryID: ownerLibraryID, WorkKey: lookup.workKey})
	if err != nil || existing != nil {
		return existing, false, err
	}
	// Search legacy identifiers without stamping work keys before validating
	// the candidate. Past title matches may have carried the wrong ISBN.
	existing, err = FindExistingBook(ctx, s.bookRepo, ExistingBookLookup{LibraryID: ownerLibraryID, ISBNs: lookup.isbns})
	return existing, false, err
}

func (s *CalibreSyncService) matchCalibreImportBook(ctx context.Context, incoming *models.Book, lookups []calibreImportLookup) (*models.Book, []string, error) {
	var matched *models.Book
	available := make([]string, 0, len(lookups)+1)
	for _, lookup := range lookups {
		candidate, ambiguous, err := s.lookupCalibreImportBook(ctx, incoming.LibraryID, lookup)
		if err != nil {
			return nil, nil, err
		}
		if ambiguous || (candidate != nil && matched != nil && candidate.ID != matched.ID) {
			// Reserving another shared key would make this conflict available for future matches.
			return nil, nil, nil
		}
		if candidate == nil {
			available = append(available, lookup.workKey)
		} else {
			matched = candidate
		}
	}
	if matched != nil && calibreImportYearsConflict(matched, incoming) {
		matched = nil
	}
	return matched, available, nil
}

type calibreImportBook struct {
	book           *models.Book
	mergeMetadata  bool
	existingSource bool
}

func (s *CalibreSyncService) calibreFileReservationMatches(ctx context.Context, ownerID, bookID int64, hash, sourceKey string) (bool, error) {
	reservation := db.PendingCalibreFileWorkKey(hash, sourceKey)
	reserved, err := s.bookRepo.FindByWorkKeyInLibrary(ctx, ownerID, reservation)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return false, fmt.Errorf("checking legacy Calibre file reservation: %w", err)
	}
	return reserved != nil && reserved.ID == bookID, nil
}

func (s *CalibreSyncService) verifyRecoveredCalibreRepresentative(ctx context.Context, ownerID, bookID int64, hash, sourceKey string) (bool, error) {
	reserved, err := s.calibreFileReservationMatches(ctx, ownerID, bookID, hash, sourceKey)
	if err != nil || reserved {
		return reserved, err
	}
	candidateID, ambiguous, err := s.calibreRepo.FindCalibreFileMatch(ctx, ownerID, hash, nil)
	return !ambiguous && candidateID == bookID, err
}

func (s *CalibreSyncService) bindCalibreImportBook(ctx context.Context, existing *models.Book, sourceKey string, authorIDs, tagIDs []int64) (calibreImportBook, error) {
	inserted, err := s.bookRepo.BindCalibreSourceKey(ctx, existing.LibraryID, existing.ID, sourceKey, authorIDs, tagIDs)
	if err != nil {
		return calibreImportBook{}, err
	}
	if inserted {
		return calibreImportBook{book: existing, mergeMetadata: true}, nil
	}
	bound, err := s.bookRepo.FindByCalibreSourceKey(ctx, existing.LibraryID, sourceKey)
	return calibreImportBook{book: bound, existingSource: true}, err
}

// findOrCreateCalibreImportBook permits blank-fill only for the caller that
// attached a new source key to an existing book through ISBN or file evidence.
func (s *CalibreSyncService) findOrCreateCalibreImportBook(
	ctx context.Context,
	incoming *models.Book,
	sourceKey string,
	lookups []calibreImportLookup,
	initialLinks func() (authorIDs, tagIDs []int64, err error),
) (calibreImportBook, error) {
	existing, err := s.bookRepo.FindByCalibreSourceKey(ctx, incoming.LibraryID, sourceKey)
	if !errors.Is(err, db.ErrNotFound) {
		return calibreImportBook{book: existing, existingSource: true}, err
	}

	existing, available, err := s.matchCalibreImportBook(ctx, incoming, lookups)
	if err != nil {
		return calibreImportBook{}, err
	}
	authorIDs, tagIDs, err := initialLinks()
	if err != nil {
		return calibreImportBook{}, err
	}
	if existing != nil {
		return s.bindCalibreImportBook(ctx, existing, sourceKey, authorIDs, tagIDs)
	}

	for _, workKey := range append(available, sourceKey) {
		if workKey != sourceKey && !slices.Contains(available, workKey) {
			continue
		}
		created, err := s.bookRepo.CreateCalibreImport(ctx, incoming, workKey, sourceKey, authorIDs, tagIDs)
		if err == nil {
			return calibreImportBook{book: created}, nil
		}
		if !errors.Is(err, db.ErrDuplicate) {
			return calibreImportBook{}, err
		}
		// A competing import may have won either the source key or the
		// shared work key while this import was creating the book.
		existing, err := s.bookRepo.FindByCalibreSourceKey(ctx, incoming.LibraryID, sourceKey)
		if !errors.Is(err, db.ErrNotFound) {
			return calibreImportBook{book: existing, existingSource: true}, err
		}
		if workKey == sourceKey {
			existing, err = FindExistingBook(ctx, s.bookRepo, ExistingBookLookup{LibraryID: incoming.LibraryID, WorkKey: sourceKey})
		} else {
			existing, available, err = s.matchCalibreImportBook(ctx, incoming, lookups)
		}
		if err != nil {
			return calibreImportBook{}, err
		}
		if existing != nil {
			result, err := s.bindCalibreImportBook(ctx, existing, sourceKey, authorIDs, tagIDs)
			result.existingSource = result.existingSource || workKey == sourceKey
			return result, err
		}
	}
	return calibreImportBook{}, errors.New("calibre import could not reserve a book identity")
}

func (s *CalibreSyncService) calibreImportLinks(ctx context.Context, authors []calibre.CalibreAuthor, tags []string) ([]int64, []int64, error) {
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

func (s *CalibreSyncService) calibreISBNObservation(ctx context.Context, bookID int64, root string, source *calibre.CalibreBook, isbn, sourceKey string, fileHash *string) (db.CalibreISBNObservation, error) {
	if isbn == "" {
		return db.CalibreISBNObservation{}, nil
	}
	book, err := s.bookRepo.GetByID(ctx, bookID)
	if err != nil {
		return db.CalibreISBNObservation{}, fmt.Errorf("reading catalog book for Calibre ISBN: %w", err)
	}
	catalogYear := calibreImportPublicationYear(book.PublicationDate)
	sourceYear := calibreImportPublicationYear(source.PubDate.Format(time.DateOnly))
	if catalogYear > 0 && sourceYear > 0 && catalogYear != sourceYear {
		return db.CalibreISBNObservation{}, nil
	}
	return db.CalibreISBNObservation{
		Root: root, UUID: source.UUID, SourceKey: sourceKey, SourceTitle: source.Title,
		CatalogDate: book.PublicationDate, ISBN13: isbn, FileHash: fileHash,
		SameKnownYear: catalogYear > 0 && catalogYear == sourceYear,
	}, nil
}

type calibreImportObservation struct {
	isbn                 string
	isbnForms            []string
	authors              []calibre.CalibreAuthor
	formats              []models.BookFormat
	tags                 []string
	tagErr               error
	additionalFileHashes []string
}

// Collect source metadata ahead of the catalog write so a registration edit
// can proceed even if the Calibre reader stalls on a sidecar query.
func (s *CalibreSyncService) observeCalibreImport(ctx context.Context, cb *calibre.CalibreBook, reader calibreReader, formats []calibre.CalibreFormat) (calibreImportObservation, error) {
	// Enrich cb with sidecar fields the mapper needs. Errors here are fatal
	// for the book — a partial enrichment would silently drop fields the
	// book-detail page is supposed to render.
	if cb.Language == "" {
		lang, err := reader.GetBookLanguage(ctx, cb.ID)
		if err != nil {
			return calibreImportObservation{}, fmt.Errorf("reading calibre book language: %w", err)
		}
		cb.Language = lang
	}
	if cb.Rating == nil {
		rating, err := reader.GetBookRating(ctx, cb.ID)
		if err != nil {
			return calibreImportObservation{}, fmt.Errorf("reading calibre book rating: %w", err)
		}
		cb.Rating = rating
	}
	if cb.Publisher == "" {
		publisher, err := reader.GetBookPublisher(ctx, cb.ID)
		if err != nil {
			return calibreImportObservation{}, fmt.Errorf("reading calibre book publisher: %w", err)
		}
		cb.Publisher = publisher
	}
	if cb.Series == nil {
		series, err := reader.GetBookSeries(ctx, cb.ID)
		if err != nil {
			return calibreImportObservation{}, fmt.Errorf("reading calibre book series: %w", err)
		}
		cb.Series = series
	}

	isbn, isbnForms := calibreImportISBNs(cb.ISBNs)
	calibreAuthors, err := reader.GetBookAuthors(ctx, cb.ID)
	if err != nil {
		return calibreImportObservation{}, fmt.Errorf("getting calibre authors: %w", err)
	}

	var preBookFormats []models.BookFormat
	if s.bookFormatRepo != nil {
		preBookFormats = s.buildBookFormatRows(cb, formats)
	}
	tags, tagErr := reader.GetBookTags(ctx, cb.ID)
	return calibreImportObservation{
		isbn: isbn, isbnForms: isbnForms, authors: calibreAuthors, formats: preBookFormats,
		tags: tags, tagErr: tagErr,
	}, nil
}

// importBook publishes a catalog book, its editions and its source mapping.
func (s *CalibreSyncService) importBook(
	ctx context.Context,
	run *calibreSyncRun,
	root, sourceKey string,
	cb *calibre.CalibreBook,
	observation calibreImportObservation,
	formatHashes map[string]calibreFormatRecord,
	canonicalHash *string,
) (*models.CalibreBookMapping, bool, error) {
	library := run.library
	book := calibre.MapBook(cb)
	book.LibraryID = library.OwnerLibraryID
	preBookFormats := observation.formats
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
			return nil, false, fmt.Errorf("upserting publisher %q: %w", cb.Publisher, err)
		}
		book.PublisherID = &publisherID
	}
	if cb.Series != nil && strings.TrimSpace(cb.Series.Name) != "" {
		seriesID, err := s.bookRepo.UpsertSeries(ctx, nil, cb.Series.Name, cb.Series.Sort)
		if err != nil {
			return nil, false, fmt.Errorf("upserting series %q: %w", cb.Series.Name, err)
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
	lookups := make([]calibreImportLookup, 0, 2)
	if observation.isbn != "" {
		lookups = append(lookups, calibreImportLookup{workKey: "isbn:" + observation.isbn, isbns: observation.isbnForms})
	}
	if canonicalHash != nil {
		lookups = append(lookups, calibreImportLookup{
			workKey: db.PendingCalibreFileWorkKey(*canonicalHash, sourceKey), fileHash: *canonicalHash, additionalFileHashes: observation.additionalFileHashes,
			runFileMatch: run.fileMatches.match(*canonicalHash, observation.additionalFileHashes),
		})
	}

	result, err := s.findOrCreateCalibreImportBook(ctx, book, sourceKey, lookups, func() ([]int64, []int64, error) {
		if observation.tagErr != nil {
			return nil, nil, fmt.Errorf("getting Calibre tags: %w", observation.tagErr)
		}
		return s.calibreImportLinks(ctx, observation.authors, observation.tags)
	})
	if err != nil {
		return nil, false, fmt.Errorf("finding or creating Calibre book %d: %w", cb.ID, err)
	}
	bookID := result.book.ID
	if result.mergeMetadata && !result.existingSource {
		if err := mergeAndUpdateBook(ctx, s.bookRepo, result.book, book); err != nil {
			s.logger.Warn("calibre sync: merging metadata", "bookID", bookID, "error", err)
		}
	}

	mapping := &models.CalibreBookMapping{
		LibraryID:           library.ID,
		CalibreBookID:       cb.ID,
		BookID:              bookID,
		LastSyncAt:          models.Now(),
		SourceTitleBaseline: &cb.Title,
		SourceBookUUID:      cb.UUID,
	}
	// Seeding the field baseline at import gives every imported book field
	// ownership from day one: the first re-sync refreshes or conflicts against
	// real observed values instead of adopting blindly.
	if baseline, err := db.MarshalCalibreFieldsBaseline(s.calibreSourceFields(cb, observation)); err == nil {
		mapping.SourceFieldsBaseline = &baseline
	} else {
		s.logger.Warn("calibre sync: field baseline not seeded", "calibreBookID", cb.ID, "error", err)
	}
	if cb.UUID == "" && result.existingSource {
		// An archived legacy key can recover its catalog mapping after ID
		// reuse. Preserve the original assets and publish only byte evidence
		// that independently belongs to this book.
		verified := false
		var restored []db.CalibreFormatAsset
		if len(formatHashes) > 0 {
			hashes, err := s.calibreRepo.RecordedLegacySourceFileHashes(ctx, library.ID, cb.ID, bookID)
			if err != nil {
				return nil, false, err
			}
			if canonicalHash != nil {
				_, verified = hashes[*canonicalHash]
				if !verified {
					verified, err = s.verifyRecoveredCalibreRepresentative(ctx, library.OwnerLibraryID, bookID, *canonicalHash, sourceKey)
					if err != nil {
						return nil, false, err
					}
				}
				if verified {
					hashes[*canonicalHash] = struct{}{}
				}
			}
			restored = calibreFormatAssets(formatHashes, hashes)
		}
		isbnObservation, err := s.calibreISBNObservation(ctx, bookID, root, cb, observation.isbn, sourceKey, canonicalHash)
		if err != nil {
			return nil, false, err
		}
		if err := s.calibreRepo.CreateRecoveredLegacyBookMapping(ctx, mapping, isbnObservation, root, restored); err != nil {
			return nil, false, fmt.Errorf("recovering legacy Calibre book mapping: %w", err)
		}
		return mapping, verified, nil
	}

	// Book Detail uses these format rows without querying Calibre. A write
	// failure still leaves a usable book mapping, and the next sync can retry.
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
		// The hash set can still be populated when book_formats storage is
		// unwired. Point those hashes at the catch-all edition, since
		// the digital_files table allows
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

	isbnObservation, err := s.calibreISBNObservation(ctx, bookID, root, cb, observation.isbn, sourceKey, canonicalHash)
	if err != nil {
		return nil, false, err
	}
	if err := s.calibreRepo.CreateBookMappingWithISBN(ctx, mapping, isbnObservation); err != nil {
		return nil, false, fmt.Errorf("creating book mapping: %w", err)
	}

	return mapping, true, nil
}

// normalizeCalibreTagNames applies the import path's tag rules — trim each
// name, drop empty results, collapse duplicates (case-sensitive) — to the
// observed source set, so the field-ownership baseline, the refreshed links,
// and the catalog compare all see the same tag identities.
func normalizeCalibreTagNames(names []string) []string {
	normalized := make([]string, 0, len(names))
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
		normalized = append(normalized, name)
	}
	return normalized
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

// buildBookFormatRows maps the observed Calibre format set into catalog rows.
// Every Calibre format surfaces regardless of whether the underlying file
// was successfully hashed — the UI cares about the format being present,
// not whether a hash exists. The relative_path uses the same safe-join
// rules as digital_files so a traversal in Calibre's books.path can never
// land in book_formats. Duplicate formats (same lowercase extension) are
// collapsed; Calibre's schema permits only one data row per (book, format)
// in practice but the map dedupe keeps the Replace call safe.
func (s *CalibreSyncService) buildBookFormatRows(cb *calibre.CalibreBook, formats []calibre.CalibreFormat) []models.BookFormat {
	if len(formats) == 0 {
		return nil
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
			Format:       lowerFmt,
			RelativePath: relPath,
			SizeBytes:    f.UncompressedSize,
		})
	}
	return out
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

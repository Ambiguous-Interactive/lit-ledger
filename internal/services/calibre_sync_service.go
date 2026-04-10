package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/wallstop/lit-ledger/internal/calibre"
	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// ErrSyncAlreadyRunning is returned when a sync is already in progress for the library.
var ErrSyncAlreadyRunning = errors.New("sync already running for this library")

// CalibreSyncService provides business logic for Calibre library management and sync operations.
type CalibreSyncService struct {
	calibreRepo *db.CalibreRepository
	bookRepo    *db.BookRepository
	authorRepo  *db.AuthorRepository

	syncMu      sync.Mutex
	syncRunning map[int64]bool
}

// NewCalibreSyncService returns a CalibreSyncService backed by the given repositories.
func NewCalibreSyncService(calibreRepo *db.CalibreRepository, bookRepo *db.BookRepository, authorRepo *db.AuthorRepository) *CalibreSyncService {
	return &CalibreSyncService{
		calibreRepo: calibreRepo,
		bookRepo:    bookRepo,
		authorRepo:  authorRepo,
		syncRunning: make(map[int64]bool),
	}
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

	return s.calibreRepo.GetLibrary(ctx, id)
}

// GetLibrary retrieves a single Calibre library by ID.
func (s *CalibreSyncService) GetLibrary(ctx context.Context, id int64) (*models.CalibreLibrary, error) {
	return s.calibreRepo.GetLibrary(ctx, id)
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
	return s.calibreRepo.UpdateLibrary(ctx, lib)
}

// DeleteLibrary removes a Calibre library by ID.
func (s *CalibreSyncService) DeleteLibrary(ctx context.Context, id int64) error {
	return s.calibreRepo.DeleteLibrary(ctx, id)
}

// GetSyncHistory returns paginated sync history for a library with total count.
func (s *CalibreSyncService) GetSyncHistory(ctx context.Context, libraryID int64, limit, offset int) ([]models.CalibreSyncLog, int, error) {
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

	go s.runSync(lib, syncLog)

	return syncLog, nil
}

// runSync executes the sync in the background and updates the sync log when done.
func (s *CalibreSyncService) runSync(lib *models.CalibreLibrary, syncLog *models.CalibreSyncLog) {
	defer s.releaseSync(lib.ID)

	ctx := context.Background()
	var syncErr error

	defer func() {
		if r := recover(); r != nil {
			syncErr = fmt.Errorf("panic: %v", r)
			log.Printf("calibre sync: recovered panic for library %d sync log %d: %v\n%s", lib.ID, syncLog.ID, r, debug.Stack())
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
			log.Printf("failed to update sync log %d: %v", syncLog.ID, errors.Join(syncErr, updateErr))
			return
		}

		if syncErr == nil {
			if updateErr := s.calibreRepo.UpdateLastSyncAt(ctx, lib.ID, now); updateErr != nil {
				log.Printf("failed to update library %d last_sync_at: %v", lib.ID, updateErr)
			}
		}
	}()

	syncErr = s.doSync(ctx, lib, syncLog)
}

// Sync performs a full synchronous import of books from the specified Calibre library.
func (s *CalibreSyncService) Sync(ctx context.Context, libraryID int64) (*models.CalibreSyncLog, error) {
	lib, err := s.calibreRepo.GetLibrary(ctx, libraryID)
	if err != nil {
		return nil, fmt.Errorf("getting calibre library %d: %w", libraryID, err)
	}

	if !s.acquireSync(libraryID) {
		return nil, ErrSyncAlreadyRunning
	}
	defer s.releaseSync(libraryID)

	syncLog := &models.CalibreSyncLog{
		LibraryID: libraryID,
		Status:    "running",
		StartedAt: models.Now(),
	}
	if _, err := s.calibreRepo.CreateSyncLog(ctx, syncLog); err != nil {
		return nil, fmt.Errorf("creating sync log: %w", err)
	}

	syncErr := s.doSync(ctx, lib, syncLog)

	now := models.Now()
	syncLog.CompletedAt = &now

	if syncErr != nil {
		syncLog.Status = "failed"
		syncLog.ErrorMessage = syncErr.Error()
	} else {
		syncLog.Status = "completed"
	}

	if updateErr := s.calibreRepo.UpdateSyncLog(ctx, syncLog); updateErr != nil {
		return syncLog, fmt.Errorf("updating sync log: %w", errors.Join(syncErr, updateErr))
	}

	if syncErr == nil {
		if updateErr := s.calibreRepo.UpdateLastSyncAt(ctx, libraryID, now); updateErr != nil {
			return syncLog, fmt.Errorf("updating library last_sync_at: %w", updateErr)
		}
	}

	return syncLog, syncErr
}

// doSync contains the core sync loop that reads from Calibre and imports books.
// Individual book import failures are logged and skipped rather than aborting the sync.
func (s *CalibreSyncService) doSync(ctx context.Context, lib *models.CalibreLibrary, syncLog *models.CalibreSyncLog) error {
	metadataPath := filepath.Join(lib.LibraryPath, "metadata.db")
	reader, err := calibre.NewReader(metadataPath)
	if err != nil {
		return fmt.Errorf("opening calibre database: %w", err)
	}
	defer reader.Close()

	calibreBooks, err := reader.ListBooks(ctx)
	if err != nil {
		return fmt.Errorf("listing calibre books: %w", err)
	}

	var importErrors []string
	for i := range calibreBooks {
		cb := &calibreBooks[i]

		_, err := s.calibreRepo.GetBookMappingByCalibreID(ctx, lib.ID, cb.ID)
		if err == nil {
			syncLog.BooksSkipped++
			continue
		}
		if !errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("checking book mapping for calibre book %d: %w", cb.ID, err)
		}

		if err := s.importBook(ctx, lib.ID, cb, reader); err != nil {
			errMsg := fmt.Sprintf("calibre book %d (%s): %v", cb.ID, cb.Title, err)
			log.Printf("sync: skipping import: %s", errMsg)
			importErrors = append(importErrors, errMsg)
			continue
		}
		syncLog.BooksAdded++
	}

	if len(importErrors) > 0 {
		return fmt.Errorf("failed to import %d book(s): %s", len(importErrors), strings.Join(importErrors, "; "))
	}

	return nil
}

// importBook creates a new book in our database from a Calibre book, links its
// authors, and records the mapping.
func (s *CalibreSyncService) importBook(ctx context.Context, libraryID int64, cb *calibre.CalibreBook, reader *calibre.Reader) error {
	book := calibre.MapBook(cb)
	bookID, err := s.bookRepo.Create(ctx, book)
	if err != nil {
		return fmt.Errorf("creating book: %w", err)
	}

	calibreAuthors, err := reader.GetBookAuthors(ctx, cb.ID)
	if err != nil {
		return fmt.Errorf("getting calibre authors: %w", err)
	}

	var authorIDs []int64
	for j := range calibreAuthors {
		authorID, err := s.findOrCreateAuthor(ctx, &calibreAuthors[j])
		if err != nil {
			return fmt.Errorf("finding or creating author %q: %w", calibreAuthors[j].Name, err)
		}
		authorIDs = append(authorIDs, authorID)
	}

	if len(authorIDs) > 0 {
		if err := s.bookRepo.SetBookAuthors(ctx, bookID, authorIDs); err != nil {
			return fmt.Errorf("setting book authors: %w", err)
		}
	}

	mapping := &models.CalibreBookMapping{
		LibraryID:     libraryID,
		CalibreBookID: cb.ID,
		BookID:        bookID,
		LastSyncAt:    models.Now(),
	}
	if _, err := s.calibreRepo.CreateBookMapping(ctx, mapping); err != nil {
		return fmt.Errorf("creating book mapping: %w", err)
	}

	return nil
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

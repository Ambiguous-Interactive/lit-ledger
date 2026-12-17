package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

// IngestMetadata contains optional metadata for a file being ingested.
type IngestMetadata struct {
	Title  string
	Author string
}

// IngestService provides a common ingestion pipeline for ebooks from multiple sources.
type IngestService struct {
	syncRepo   *db.SyncRepository
	bookRepo   *db.BookRepository
	authorRepo *db.AuthorRepository
	logger     *slog.Logger

	// bus is optional; when non-nil, ingestBook publishes a
	// [eventbus.TopicBooks] create event after a successful book write
	// and an [eventbus.TopicEbookSync] status event after the sync event
	// transitions. Every publish is `s.bus != nil` guarded so nil-bus
	// tests do not panic.
	bus *eventbus.Bus
}

// setLogger implements loggerSetter so [WithLogger] can wire a logger.
func (s *IngestService) setLogger(logger *slog.Logger) { s.logger = logger }

// setBus implements busSetter so [WithBus] can wire an [eventbus.Bus].
func (s *IngestService) setBus(bus *eventbus.Bus) { s.bus = bus }

// publishBookCreated emits a [eventbus.TopicBooks] create event after a
// successful webhook / file ingest book insert. Mirrors the shape used
// by [BookService.publishBookEvent] so consumers do not need to special-
// case the ingest path.
func (s *IngestService) publishBookCreated(ctx context.Context, bookID int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(bookID, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionCreated,
		eventbus.WithResource("book", idStr),
		eventbus.WithInvalidate(
			[]string{"books"},
			[]string{"books", idStr},
			[]string{"readingStatus"},
		),
	)
	s.bus.Publish(ctx, evt)
}

// publishSyncEventStatus emits a [eventbus.TopicEbookSync] status event
// after the sync event row transitions (e.g. processing → completed /
// failed). The payload carries the sync event id so consumers can target
// /api/sync/events/:id queries directly.
func (s *IngestService) publishSyncEventStatus(ctx context.Context, evt *models.EbookSyncEvent) {
	if s.bus == nil || evt == nil {
		return
	}
	idStr := strconv.FormatInt(evt.ID, 10)
	busEvt := eventbus.MustNewEvent(
		eventbus.TopicEbookSync,
		eventbus.ActionStatus,
		eventbus.WithResource("sync_event", idStr),
		eventbus.WithInvalidate(
			[]string{"ebook_sync", "events"},
			[]string{"ebook_sync", "events", idStr},
		),
		eventbus.WithPayload(map[string]any{
			"id":     evt.ID,
			"status": evt.Status,
		}),
	)
	s.bus.Publish(ctx, busEvt)
}

// NewIngestService returns an IngestService backed by the given repositories.
func NewIngestService(syncRepo *db.SyncRepository, bookRepo *db.BookRepository, authorRepo *db.AuthorRepository, opts ...Option) *IngestService {
	svc := &IngestService{
		syncRepo:   syncRepo,
		bookRepo:   bookRepo,
		authorRepo: authorRepo,
		logger:     discardLogger(),
	}
	applyOptions(svc, opts)
	return svc
}

// IngestFile creates a book record and sync event for the given file path.
func (s *IngestService) IngestFile(ctx context.Context, filePath string, meta *IngestMetadata, configID int64, source string) (*models.EbookSyncEvent, error) {
	if strings.TrimSpace(filePath) == "" {
		return nil, &ValidationError{Field: "filePath", Message: "must not be empty"}
	}

	cleanPath := filepath.Clean(filePath)
	if strings.Contains(cleanPath, "..") {
		return nil, &ValidationError{Field: "filePath", Message: "must not contain path traversal"}
	}

	fileName := filepath.Base(cleanPath)
	ext := strings.TrimPrefix(filepath.Ext(fileName), ".")
	if ext == "" {
		return nil, &ValidationError{Field: "filePath", Message: "file has no extension"}
	}

	title := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	if meta != nil && meta.Title != "" {
		title = meta.Title
	}

	author := ""
	if meta != nil {
		author = meta.Author
	}

	var cfgID *int64
	if configID != 0 {
		cfgID = &configID
	}

	evt := &models.EbookSyncEvent{
		ConfigID: cfgID,
		Source:   source,
		FilePath: cleanPath,
		FileName: fileName,
		Format:   strings.ToLower(ext),
		Status:   "processing",
	}

	evtID, err := s.syncRepo.CreateEvent(ctx, evt)
	if err != nil {
		return nil, fmt.Errorf("creating sync event: %w", err)
	}
	evt.ID = evtID
	s.publishSyncEventStatus(ctx, evt)

	return s.ingestBook(ctx, evt, title, author)
}

// ProcessWebhook handles an ebook-ready webhook payload.
func (s *IngestService) ProcessWebhook(ctx context.Context, configID int64, title, author, format, filePath string) (*models.EbookSyncEvent, error) {
	if strings.TrimSpace(title) == "" {
		return nil, &ValidationError{Field: "title", Message: "must not be empty"}
	}
	if strings.TrimSpace(format) == "" {
		return nil, &ValidationError{Field: "format", Message: "must not be empty"}
	}

	if filePath != "" {
		cleanPath := filepath.Clean(filePath)
		if strings.Contains(cleanPath, "..") {
			return nil, &ValidationError{Field: "filePath", Message: "must not contain path traversal"}
		}
		filePath = cleanPath
	}

	fileName := title + "." + strings.ToLower(format)
	if filePath != "" {
		fileName = filepath.Base(filePath)
	}

	if filePath == "" {
		filePath = fileName
	}

	var cfgID *int64
	if configID != 0 {
		cfgID = &configID
	}

	evt := &models.EbookSyncEvent{
		ConfigID: cfgID,
		Source:   "webhook",
		FilePath: filePath,
		FileName: fileName,
		Format:   strings.ToLower(format),
		Status:   "processing",
	}

	evtID, err := s.syncRepo.CreateEvent(ctx, evt)
	if err != nil {
		return nil, fmt.Errorf("creating sync event: %w", err)
	}
	evt.ID = evtID
	s.publishSyncEventStatus(ctx, evt)

	return s.ingestBook(ctx, evt, title, author)
}

// ingestBook creates a book record, optionally links an author, and updates the
// sync event to reflect completion or failure. Both IngestFile and ProcessWebhook
// delegate to this method after setting up the event.
func (s *IngestService) ingestBook(ctx context.Context, evt *models.EbookSyncEvent, title, author string) (*models.EbookSyncEvent, error) {
	book := &models.Book{
		LibraryID: evt.LibraryID,
		Title:     title,
		Source:    "ebook_sync",
	}

	var bookID int64
	var completedAt models.UnixTime
	err := s.bookRepo.WithTxWriter(ctx, func(tx *sql.Tx) error {
		id, err := s.bookRepo.CreateInTx(ctx, tx, book)
		if err != nil {
			return fmt.Errorf("creating book: %w", err)
		}
		bookID = id
		completedAt = models.Now()
		return s.syncRepo.CompleteBookIngestInTx(ctx, tx, evt.ID, bookID, completedAt)
	})
	if err != nil {
		if err := s.resolveIngestFailure(ctx, evt, bookID, err); err != nil {
			return evt, err
		}
	}

	if author != "" {
		authorModel := &models.Author{Name: author}
		authorID, authorErr := s.authorRepo.Create(ctx, authorModel)
		if authorErr != nil {
			s.logger.Warn("ingest: creating author", slog.Any("err", authorErr))
		} else {
			linkErr := s.bookRepo.SetBookAuthors(ctx, bookID, []int64{authorID})
			if linkErr != nil {
				s.logger.Warn("ingest: linking author to book", slog.Any("err", linkErr))
			}
		}
	}

	evt.BookID = &bookID
	evt.Status = "completed"
	evt.CompletedAt = &completedAt
	s.publishBookCreated(ctx, bookID)
	s.publishSyncEventStatus(ctx, evt)

	return evt, nil
}

func (s *IngestService) resolveIngestFailure(ctx context.Context, evt *models.EbookSyncEvent, bookID int64, ingestErr error) error {
	const message = "Could not finish importing this ebook."
	// Give the failure write a chance to finish after a caller disconnects.
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	failedAt := models.Now()
	updateErr := s.syncRepo.FailBookIngest(cleanupCtx, evt.ID, message, failedAt)
	if updateErr == nil {
		evt.Status = "failed"
		evt.ErrorMessage = message
		evt.CompletedAt = &failedAt
		s.publishSyncEventStatus(cleanupCtx, evt)
		return ingestErr
	}

	// A lost commit response can leave the book and its completion already visible.
	if bookID > 0 && errors.Is(updateErr, db.ErrNotFound) {
		stored, err := s.syncRepo.GetEvent(cleanupCtx, evt.ID)
		if err != nil {
			return fmt.Errorf("%w (checking ebook sync completion: %v)", ingestErr, err)
		}
		if stored.Status == "completed" && stored.BookID != nil && *stored.BookID == bookID {
			return nil
		}
	}
	return fmt.Errorf("%w (also failed to record ebook sync failure: %v)", ingestErr, updateErr)
}

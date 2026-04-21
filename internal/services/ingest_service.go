package services

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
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
}

// NewIngestService returns an IngestService backed by the given repositories.
func NewIngestService(syncRepo *db.SyncRepository, bookRepo *db.BookRepository, authorRepo *db.AuthorRepository) *IngestService {
	return &IngestService{
		syncRepo:   syncRepo,
		bookRepo:   bookRepo,
		authorRepo: authorRepo,
	}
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

	return s.ingestBook(ctx, evt, title, author)
}

// ingestBook creates a book record, optionally links an author, and updates the
// sync event to reflect completion or failure. Both IngestFile and ProcessWebhook
// delegate to this method after setting up the event.
func (s *IngestService) ingestBook(ctx context.Context, evt *models.EbookSyncEvent, title, author string) (*models.EbookSyncEvent, error) {
	book := &models.Book{
		Title:  title,
		Source: "ebook_sync",
	}

	bookID, err := s.bookRepo.Create(ctx, book)
	if err != nil {
		evt.Status = "failed"
		evt.ErrorMessage = fmt.Sprintf("creating book: %v", err)
		updateErr := s.syncRepo.UpdateEvent(ctx, evt)
		if updateErr != nil {
			return evt, fmt.Errorf("creating book: %w (also failed to update event: %v)", err, updateErr)
		}
		return evt, fmt.Errorf("creating book: %w", err)
	}

	if author != "" {
		authorModel := &models.Author{Name: author}
		authorID, authorErr := s.authorRepo.Create(ctx, authorModel)
		if authorErr != nil {
			log.Printf("warning: creating author: %v", authorErr)
		} else {
			linkErr := s.bookRepo.SetBookAuthors(ctx, bookID, []int64{authorID})
			if linkErr != nil {
				log.Printf("warning: failed to link author to book: %v", linkErr)
			}
		}
	}

	evt.BookID = &bookID
	evt.Status = "completed"
	now := models.Now()
	evt.CompletedAt = &now

	err = s.syncRepo.UpdateEvent(ctx, evt)
	if err != nil {
		return evt, fmt.Errorf("updating sync event: %w", err)
	}

	return evt, nil
}

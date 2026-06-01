package services

import (
	"context"
	"strconv"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/services/eventbus"
	"github.com/wallstop/lit-ledger/internal/sources"
)

// BookService provides business logic for book operations.
type BookService struct {
	repo *db.BookRepository
	// bus is optional; when non-nil, mutating methods publish a generic
	// event on [eventbus.TopicBooks] so the universal /api/events SSE
	// endpoint and the realtime invalidation hooks pick the change up.
	bus *eventbus.Bus
}

// NewBookService returns a BookService backed by the given repository.
// Optional functional options (currently [WithBus]) wire the in-process
// event bus so create/update/delete emit realtime events.
func NewBookService(repo *db.BookRepository, opts ...Option) *BookService {
	svc := &BookService{repo: repo}
	applyOptions(svc, opts)
	return svc
}

// setBus implements busSetter so [WithBus] can attach an event bus.
func (s *BookService) setBus(bus *eventbus.Bus) { s.bus = bus }

// Create validates the book and inserts it, returning the new ID.
func (s *BookService) Create(ctx context.Context, book *models.Book) (int64, error) {
	if strings.TrimSpace(book.Title) == "" {
		return 0, &ValidationError{Field: "title", Message: "must not be empty"}
	}
	if err := validateBookSource(book); err != nil {
		return 0, err
	}
	id, err := s.repo.Create(ctx, book)
	if err != nil {
		return 0, err
	}
	s.publishBookEvent(ctx, eventbus.ActionCreated, id)
	return id, nil
}

// GetByID retrieves a single book by ID.
func (s *BookService) GetByID(ctx context.Context, id int64) (*models.Book, error) {
	return s.repo.GetByID(ctx, id)
}

// GetPublisherByID resolves a publisher id to its display record. Intended for
// the GET /api/books/{id} DTO enrichment path only; callers outside that path
// should prefer a dedicated PublisherRepository once it exists.
func (s *BookService) GetPublisherByID(ctx context.Context, id int64) (*models.Publisher, error) {
	return s.repo.GetPublisherByID(ctx, id)
}

// GetSeriesByID resolves a series id to its display record (id, name,
// sort_name). Scope mirrors GetPublisherByID.
func (s *BookService) GetSeriesByID(ctx context.Context, id int64) (*models.Series, error) {
	return s.repo.GetSeriesByID(ctx, id)
}

// List retrieves books with pagination and optional filters. Returns the books and total count.
func (s *BookService) List(ctx context.Context, limit, offset int, filter db.BookFilter) ([]models.Book, int, error) {
	return s.repo.List(ctx, limit, offset, filter)
}

// Update validates the book and applies the changes.
func (s *BookService) Update(ctx context.Context, book *models.Book) error {
	if strings.TrimSpace(book.Title) == "" {
		return &ValidationError{Field: "title", Message: "must not be empty"}
	}
	if err := validateBookSource(book); err != nil {
		return err
	}
	if err := s.repo.Update(ctx, book); err != nil {
		return err
	}
	s.publishBookEvent(ctx, eventbus.ActionUpdated, book.ID)
	return nil
}

// validateBookSource enforces that any non-empty Source on the incoming book
// matches a registered source ID. Empty is allowed: create paths default to
// the registry default, while updates preserve the row's current source.
// Whitespace is trimmed in place so the persisted value is canonical.
func validateBookSource(book *models.Book) error {
	trimmed := strings.TrimSpace(book.Source)
	if trimmed == "" {
		book.Source = ""
		return nil
	}
	if !sources.Valid(trimmed) {
		return &ValidationError{Field: "source", Message: "must be a registered source id"}
	}
	book.Source = trimmed
	return nil
}

// Delete removes a book by ID.
func (s *BookService) Delete(ctx context.Context, id int64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.publishBookEvent(ctx, eventbus.ActionDeleted, id)
	return nil
}

// Search performs full-text search for books matching the given query.
func (s *BookService) Search(ctx context.Context, query string, limit, offset int) ([]models.Book, error) {
	if strings.TrimSpace(query) == "" {
		return nil, &ValidationError{Field: "query", Message: "must not be empty"}
	}
	return s.repo.Search(ctx, query, limit, offset)
}

// GetBookAuthors returns all authors linked to a book.
func (s *BookService) GetBookAuthors(ctx context.Context, bookID int64) ([]models.BookAuthor, error) {
	return s.repo.GetBookAuthors(ctx, bookID)
}

// SetBookAuthors replaces all author links for a book.
func (s *BookService) SetBookAuthors(ctx context.Context, bookID int64, authorIDs []int64) error {
	if err := s.repo.SetBookAuthors(ctx, bookID, authorIDs); err != nil {
		return err
	}
	s.publishBookEvent(ctx, eventbus.ActionUpdated, bookID)
	return nil
}

// GetBookCategories returns all category IDs linked to a book.
func (s *BookService) GetBookCategories(ctx context.Context, bookID int64) ([]int64, error) {
	return s.repo.GetBookCategories(ctx, bookID)
}

// SetBookCategories replaces all category links for a book.
func (s *BookService) SetBookCategories(ctx context.Context, bookID int64, categoryIDs []int64) error {
	if err := s.repo.SetBookCategories(ctx, bookID, categoryIDs); err != nil {
		return err
	}
	s.publishBookEvent(ctx, eventbus.ActionUpdated, bookID)
	return nil
}

// GetBookTags returns all tag IDs linked to a book.
func (s *BookService) GetBookTags(ctx context.Context, bookID int64) ([]int64, error) {
	return s.repo.GetBookTags(ctx, bookID)
}

// SetBookTags replaces all tag links for a book.
func (s *BookService) SetBookTags(ctx context.Context, bookID int64, tagIDs []int64) error {
	if err := s.repo.SetBookTags(ctx, bookID, tagIDs); err != nil {
		return err
	}
	s.publishBookEvent(ctx, eventbus.ActionUpdated, bookID)
	return nil
}

// SetBookRelationships atomically replaces all relationships for a book.
func (s *BookService) SetBookRelationships(ctx context.Context, bookID int64, authorIDs, categoryIDs, tagIDs []int64) error {
	if err := s.repo.SetBookRelationships(ctx, bookID, authorIDs, categoryIDs, tagIDs); err != nil {
		return err
	}
	s.publishBookEvent(ctx, eventbus.ActionUpdated, bookID)
	return nil
}

// CountBySource returns the number of books per registered source.
func (s *BookService) CountBySource(ctx context.Context) (map[string]int, error) {
	return s.repo.CountBySource(ctx)
}

// CountTotal returns the total number of books across all sources.
func (s *BookService) CountTotal(ctx context.Context) (int, error) {
	return s.repo.CountTotal(ctx)
}

// CountByMediaType returns the number of books per media_type value.
func (s *BookService) CountByMediaType(ctx context.Context) (map[string]int, error) {
	return s.repo.CountByMediaType(ctx)
}

// ReattributeManualSource rewrites `source` from 'manual' to target for books
// created within [fromMs, toMs]. Returns the number of rows flipped. Intended
// for the operator admin endpoint; callers outside the API layer should prefer
// the migration path.
func (s *BookService) ReattributeManualSource(ctx context.Context, target string, fromMs, toMs int64) (int64, error) {
	target = strings.TrimSpace(target)
	if !sources.Valid(target) {
		return 0, &ValidationError{Field: "source", Message: "must be a registered source id"}
	}
	if target == "manual" {
		return 0, &ValidationError{Field: "source", Message: "target must not be 'manual'"}
	}
	if fromMs > toMs {
		return 0, &ValidationError{Field: "range", Message: "fromDate must be <= toDate"}
	}
	rows, err := s.repo.ReattributeManualSource(ctx, target, fromMs, toMs)
	if err != nil {
		return 0, err
	}
	if rows > 0 {
		// Bulk reattribution is a list-level mutation; emit a list-only
		// invalidate without a specific resource id so consumers refresh
		// the books index. Detail caches stay valid (per-row content
		// outside the source field is unchanged).
		s.publishBookListEvent(ctx, eventbus.ActionUpdated)
	}
	return rows, nil
}

// publishBookEvent emits a per-resource book event with both list and
// detail TanStack Query cache keys for invalidation. The bus pointer is
// nil-checked so tests that construct the service without [WithBus]
// continue to work.
func (s *BookService) publishBookEvent(ctx context.Context, action string, id int64) {
	if s.bus == nil {
		return
	}
	idStr := strconv.FormatInt(id, 10)
	evt := eventbus.MustNewEvent(
		eventbus.TopicBooks,
		action,
		eventbus.WithResource("book", idStr),
		eventbus.WithInvalidate(
			[]string{"books"},
			[]string{"books", idStr},
			// Dashboard reads from ["readingStatus","counts"]; partial-key
			// matching against ["readingStatus"] invalidates that branch
			// whenever a book is created / updated / deleted, so the
			// reading-status dashboard card stays fresh without polling.
			[]string{"readingStatus"},
		),
	)
	s.bus.Publish(ctx, evt)
}

// publishBookListEvent emits a list-only book event (no resource and no
// detail key) used by bulk operations such as
// [BookService.ReattributeManualSource].
func (s *BookService) publishBookListEvent(ctx context.Context, action string) {
	if s.bus == nil {
		return
	}
	evt := eventbus.MustNewEvent(
		eventbus.TopicBooks,
		action,
		eventbus.WithInvalidate(
			[]string{"books"},
			[]string{"readingStatus"},
		),
	)
	s.bus.Publish(ctx, evt)
}

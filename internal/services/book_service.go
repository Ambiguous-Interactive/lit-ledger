package services

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

// BookService provides business logic for book operations.
type BookService struct {
	repo           *db.BookRepository
	membershipRepo *db.LibraryMembershipRepository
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

// WithLibraryMemberships wires library role checks for principal-aware
// mutating methods.
func (s *BookService) WithLibraryMemberships(repo *db.LibraryMembershipRepository) *BookService {
	s.membershipRepo = repo
	return s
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

// CreateForPrincipal validates and inserts a book in a library the principal
// may edit. Instance admins keep the legacy default-library behavior when no
// library id is supplied; non-admin contributors/admins must target a specific
// library.
func (s *BookService) CreateForPrincipal(ctx context.Context, principal *AuthPrincipal, book *models.Book) (int64, error) {
	_, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return 0, err
	}
	if !unrestricted {
		if book == nil || book.LibraryID <= 0 {
			return 0, &ValidationError{Field: "libraryId", Message: "must be a positive integer"}
		}
		if err := s.requireLibraryEdit(ctx, principal, book.LibraryID); err != nil {
			return 0, err
		}
	}
	return s.Create(ctx, book)
}

// GetByID retrieves a single book by ID.
func (s *BookService) GetByID(ctx context.Context, id int64) (*models.Book, error) {
	return s.repo.GetByID(ctx, id)
}

// GetByIDForPrincipal retrieves one book visible to the authenticated
// principal. Instance admins retain global catalog visibility; other users
// must have an active membership in the book's owning library.
func (s *BookService) GetByIDForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) (*models.Book, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if unrestricted {
		return s.repo.GetByID(ctx, id)
	}
	return s.repo.GetByIDVisibleToUser(ctx, id, userID)
}

// RequireBookEditForPrincipal retrieves a visible book and verifies the
// principal can edit metadata in the owning library.
func (s *BookService) RequireBookEditForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) (*models.Book, error) {
	_, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if !unrestricted && s.membershipRepo == nil {
		return nil, ErrForbidden
	}
	book, err := s.GetByIDForPrincipal(ctx, principal, id)
	if err != nil {
		return nil, err
	}
	if err := s.requireLibraryEdit(ctx, principal, book.LibraryID); err != nil {
		return nil, err
	}
	return book, nil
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

// catalogScopeForLibrary authorizes a request that names one library's
// catalog: instance admins may browse every shared library, and any other
// principal must hold an active membership there. A revoked or missing
// membership answers ErrForbidden, which the wire contract renders as 403,
// so a client holding a stale library selection learns its access ended
// instead of silently seeing an empty shelf.
func catalogScopeForLibrary(principal *AuthPrincipal, libraryID int64) error {
	if principal == nil || principal.User.ID <= 0 {
		return ErrUnauthenticated
	}
	if principal.InstanceAdmin {
		return nil
	}
	if _, ok := principal.LibraryRole(libraryID); !ok {
		return ErrForbidden
	}
	return nil
}

// ListForPrincipal retrieves books visible to the authenticated principal with
// SQL-level membership filtering for non-admin users.
func (s *BookService) ListForPrincipal(ctx context.Context, principal *AuthPrincipal, limit, offset int, filter db.BookFilter) ([]models.Book, int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	if filter.LibraryID != nil {
		if err := catalogScopeForLibrary(principal, *filter.LibraryID); err != nil {
			return nil, 0, err
		}
	}
	if filter.ReadingStatus != "" {
		filter.UserID = userID
	}
	if unrestricted {
		filter.VisibleToUserID = 0
	} else {
		filter.VisibleToUserID = userID
	}
	return s.repo.List(ctx, limit, offset, filter)
}

// Update validates the book and applies the changes.
func (s *BookService) Update(ctx context.Context, book *models.Book) error {
	return s.update(ctx, book, true)
}

func (s *BookService) update(ctx context.Context, book *models.Book, updateCover bool) error {
	if strings.TrimSpace(book.Title) == "" {
		return &ValidationError{Field: "title", Message: "must not be empty"}
	}
	if err := validateBookSource(book); err != nil {
		return err
	}
	write := s.repo.UpdateMetadata
	if updateCover {
		write = s.repo.Update
	}
	if err := write(ctx, book); err != nil {
		return err
	}
	s.publishBookEvent(ctx, eventbus.ActionUpdated, book.ID)
	return nil
}

// UpdateForPrincipal applies book updates only when the principal may edit
// the book's owning library.
func (s *BookService) UpdateForPrincipal(ctx context.Context, principal *AuthPrincipal, book *models.Book) error {
	return s.updateForPrincipal(ctx, principal, book, true)
}

// UpdateMetadataForPrincipal applies authorized book updates while preserving the cover.
func (s *BookService) UpdateMetadataForPrincipal(ctx context.Context, principal *AuthPrincipal, book *models.Book) error {
	return s.updateForPrincipal(ctx, principal, book, false)
}

func (s *BookService) updateForPrincipal(ctx context.Context, principal *AuthPrincipal, book *models.Book, updateCover bool) error {
	current, err := s.RequireBookEditForPrincipal(ctx, principal, book.ID)
	if err != nil {
		return err
	}
	if book.LibraryID == 0 {
		book.LibraryID = current.LibraryID
	} else if book.LibraryID != current.LibraryID {
		return &ValidationError{Field: "libraryId", Message: "cannot be changed here"}
	}
	return s.update(ctx, book, updateCover)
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

// DeleteForPrincipal removes a book only when the principal may edit its
// owning library.
func (s *BookService) DeleteForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) error {
	_, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if unrestricted {
		return s.Delete(ctx, id)
	}
	_, err = s.RequireBookEditForPrincipal(ctx, principal, id)
	if err != nil {
		return err
	}
	return s.Delete(ctx, id)
}

// Search performs full-text search for books matching the given query.
func (s *BookService) Search(ctx context.Context, query string, limit, offset int) ([]models.Book, error) {
	if strings.TrimSpace(query) == "" {
		return nil, &ValidationError{Field: "query", Message: "must not be empty"}
	}
	return s.repo.Search(ctx, query, limit, offset)
}

// SearchForPrincipal performs full-text search over the principal's visible
// catalog. Instance admins search globally; other users search only active
// membership libraries.
func (s *BookService) SearchForPrincipal(ctx context.Context, principal *AuthPrincipal, query string, limit, offset int, libraryID *int64) ([]models.Book, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(query) == "" {
		return nil, &ValidationError{Field: "query", Message: "must not be empty"}
	}
	if libraryID != nil {
		if err := catalogScopeForLibrary(principal, *libraryID); err != nil {
			return nil, err
		}
		// The membership check above already bounds the scope, so both
		// admins and members search the named library through the same
		// repository path.
		return s.repo.SearchInLibrary(ctx, *libraryID, query, limit, offset)
	}
	if unrestricted {
		return s.repo.Search(ctx, query, limit, offset)
	}
	return s.repo.SearchVisibleToUser(ctx, query, limit, offset, userID)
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

// SetBookRelationshipsForPrincipal replaces relationships only when the
// principal may edit the book's owning library.
func (s *BookService) SetBookRelationshipsForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64, authorIDs, categoryIDs, tagIDs []int64) error {
	_, err := s.RequireBookEditForPrincipal(ctx, principal, bookID)
	if err != nil {
		return err
	}
	return s.SetBookRelationships(ctx, bookID, authorIDs, categoryIDs, tagIDs)
}

// CountBySource returns the number of books per registered source.
func (s *BookService) CountBySource(ctx context.Context) (map[string]int, error) {
	return s.repo.CountBySource(ctx)
}

// CountBySourceForPrincipal returns per-source counts over the principal's
// visible catalog.
func (s *BookService) CountBySourceForPrincipal(ctx context.Context, principal *AuthPrincipal) (map[string]int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if unrestricted {
		return s.repo.CountBySource(ctx)
	}
	return s.repo.CountBySourceVisibleToUser(ctx, userID)
}

// CountTotal returns the total number of books across all sources.
func (s *BookService) CountTotal(ctx context.Context) (int, error) {
	return s.repo.CountTotal(ctx)
}

// CountTotalForPrincipal returns the number of books visible to the principal.
func (s *BookService) CountTotalForPrincipal(ctx context.Context, principal *AuthPrincipal) (int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return 0, err
	}
	if unrestricted {
		return s.repo.CountTotal(ctx)
	}
	return s.repo.CountTotalVisibleToUser(ctx, userID)
}

// CountByMediaType returns the number of books per media_type value.
func (s *BookService) CountByMediaType(ctx context.Context) (map[string]int, error) {
	return s.repo.CountByMediaType(ctx)
}

// CountByMediaTypeForPrincipal returns per-media-type counts over the
// principal's visible catalog.
func (s *BookService) CountByMediaTypeForPrincipal(ctx context.Context, principal *AuthPrincipal) (map[string]int, error) {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if unrestricted {
		return s.repo.CountByMediaType(ctx)
	}
	return s.repo.CountByMediaTypeVisibleToUser(ctx, userID)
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

func catalogScopeForPrincipal(principal *AuthPrincipal) (userID int64, unrestricted bool, err error) {
	if principal == nil || principal.User.ID <= 0 {
		return 0, false, ErrUnauthenticated
	}
	return principal.User.ID, principal.InstanceAdmin, nil
}

func (s *BookService) requireLibraryEdit(ctx context.Context, principal *AuthPrincipal, libraryID int64) error {
	userID, unrestricted, err := catalogScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if unrestricted {
		return nil
	}
	if s.membershipRepo == nil {
		return ErrForbidden
	}
	membership, err := s.membershipRepo.Get(ctx, libraryID, userID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return ErrForbidden
		}
		return err
	}
	if membership.RevokedAt != nil {
		return ErrForbidden
	}
	switch membership.Role {
	case models.InvitationRoleLibraryAdmin, models.InvitationRoleContributor:
		return nil
	default:
		return ErrForbidden
	}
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

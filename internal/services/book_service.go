package services

import (
	"context"
	"strings"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// BookService provides business logic for book operations.
type BookService struct {
	repo *db.BookRepository
}

// NewBookService returns a BookService backed by the given repository.
func NewBookService(repo *db.BookRepository) *BookService {
	return &BookService{repo: repo}
}

// Create validates the book and inserts it, returning the new ID.
func (s *BookService) Create(ctx context.Context, book *models.Book) (int64, error) {
	if strings.TrimSpace(book.Title) == "" {
		return 0, &ValidationError{Field: "Title", Message: "must not be empty"}
	}
	return s.repo.Create(ctx, book)
}

// GetByID retrieves a single book by ID.
func (s *BookService) GetByID(ctx context.Context, id int64) (*models.Book, error) {
	return s.repo.GetByID(ctx, id)
}

// List retrieves books with pagination and optional filters. Returns the books and total count.
func (s *BookService) List(ctx context.Context, limit, offset int, filter db.BookFilter) ([]models.Book, int, error) {
	return s.repo.List(ctx, limit, offset, filter)
}

// Update validates the book and applies the changes.
func (s *BookService) Update(ctx context.Context, book *models.Book) error {
	if strings.TrimSpace(book.Title) == "" {
		return &ValidationError{Field: "Title", Message: "must not be empty"}
	}
	return s.repo.Update(ctx, book)
}

// Delete removes a book by ID.
func (s *BookService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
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
	return s.repo.SetBookAuthors(ctx, bookID, authorIDs)
}

// GetBookCategories returns all category IDs linked to a book.
func (s *BookService) GetBookCategories(ctx context.Context, bookID int64) ([]int64, error) {
	return s.repo.GetBookCategories(ctx, bookID)
}

// SetBookCategories replaces all category links for a book.
func (s *BookService) SetBookCategories(ctx context.Context, bookID int64, categoryIDs []int64) error {
	return s.repo.SetBookCategories(ctx, bookID, categoryIDs)
}

// GetBookTags returns all tag IDs linked to a book.
func (s *BookService) GetBookTags(ctx context.Context, bookID int64) ([]int64, error) {
	return s.repo.GetBookTags(ctx, bookID)
}

// SetBookTags replaces all tag links for a book.
func (s *BookService) SetBookTags(ctx context.Context, bookID int64, tagIDs []int64) error {
	return s.repo.SetBookTags(ctx, bookID, tagIDs)
}

// SetBookRelationships atomically replaces all relationships for a book.
func (s *BookService) SetBookRelationships(ctx context.Context, bookID int64, authorIDs, categoryIDs, tagIDs []int64) error {
	return s.repo.SetBookRelationships(ctx, bookID, authorIDs, categoryIDs, tagIDs)
}

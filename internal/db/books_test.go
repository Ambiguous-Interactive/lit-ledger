package db

import (
	"context"
	"errors"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

func TestBookRepository_Create(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	book := &models.Book{
		Title:           "The Go Programming Language",
		Subtitle:        "A comprehensive guide",
		Description:     "Learn Go from scratch",
		PageCount:       380,
		Language:        "en",
		PublicationDate: "2015-10-26",
	}

	id, err := repo.Create(ctx, book)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}
	if book.ID != id {
		t.Errorf("book.ID = %d, want %d", book.ID, id)
	}
	if book.CreatedAt.Time.IsZero() {
		t.Error("book.CreatedAt is zero, want non-zero")
	}
	if book.UpdatedAt.Time.IsZero() {
		t.Error("book.UpdatedAt is zero, want non-zero")
	}
}

func TestBookRepository_GetByID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	original := &models.Book{
		Title:           "Effective Go",
		Subtitle:        "Best practices",
		Description:     "Idiomatic Go patterns",
		PageCount:       250,
		Language:        "en",
		PublicationDate: "2020-01-15",
		CoverImagePath:  "/covers/effective-go.jpg",
	}

	id, err := repo.Create(ctx, original)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() returned nil, want non-nil")
	}
	if got.ID != id {
		t.Errorf("got.ID = %d, want %d", got.ID, id)
	}
	if got.Title != original.Title {
		t.Errorf("got.Title = %q, want %q", got.Title, original.Title)
	}
	if got.Subtitle != original.Subtitle {
		t.Errorf("got.Subtitle = %q, want %q", got.Subtitle, original.Subtitle)
	}
	if got.Description != original.Description {
		t.Errorf("got.Description = %q, want %q", got.Description, original.Description)
	}
	if got.PageCount != original.PageCount {
		t.Errorf("got.PageCount = %d, want %d", got.PageCount, original.PageCount)
	}
	if got.Language != original.Language {
		t.Errorf("got.Language = %q, want %q", got.Language, original.Language)
	}
	if got.PublicationDate != original.PublicationDate {
		t.Errorf("got.PublicationDate = %q, want %q", got.PublicationDate, original.PublicationDate)
	}
	if got.CoverImagePath != original.CoverImagePath {
		t.Errorf("got.CoverImagePath = %q, want %q", got.CoverImagePath, original.CoverImagePath)
	}
	if got.CreatedAt.Time.IsZero() {
		t.Error("got.CreatedAt is zero, want non-zero")
	}
	if got.UpdatedAt.Time.IsZero() {
		t.Error("got.UpdatedAt is zero, want non-zero")
	}
}

func TestBookRepository_GetByID_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	got, err := repo.GetByID(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Errorf("GetByID() returned %v, want nil", got)
	}
}

func TestBookRepository_List(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	titles := []string{"Alpha Book", "Beta Book", "Gamma Book"}
	for _, title := range titles {
		_, err := repo.Create(ctx, &models.Book{Title: title})
		if err != nil {
			t.Fatalf("Create(%q) returned unexpected error: %v", title, err)
		}
	}

	tests := []struct {
		name      string
		limit     int
		offset    int
		wantCount int
		wantTotal int
	}{
		{
			name:      "all books",
			limit:     10,
			offset:    0,
			wantCount: 3,
			wantTotal: 3,
		},
		{
			name:      "first page",
			limit:     2,
			offset:    0,
			wantCount: 2,
			wantTotal: 3,
		},
		{
			name:      "second page",
			limit:     2,
			offset:    2,
			wantCount: 1,
			wantTotal: 3,
		},
		{
			name:      "beyond range",
			limit:     10,
			offset:    10,
			wantCount: 0,
			wantTotal: 3,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			books, total, err := repo.List(ctx, tc.limit, tc.offset, BookFilter{})
			if err != nil {
				t.Fatalf("List(%d, %d) returned unexpected error: %v", tc.limit, tc.offset, err)
			}
			if len(books) != tc.wantCount {
				t.Errorf("List(%d, %d) returned %d books, want %d", tc.limit, tc.offset, len(books), tc.wantCount)
			}
			if total != tc.wantTotal {
				t.Errorf("List(%d, %d) total = %d, want %d", tc.limit, tc.offset, total, tc.wantTotal)
			}
		})
	}
}

func TestBookRepository_List_WithFilters(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	bookRepo := NewBookRepository(database)
	categoryRepo := NewCategoryRepository(database)
	tagRepo := NewTagRepository(database)
	readingStatusRepo := NewReadingStatusRepository(database)
	ctx := context.Background()

	categoryID, err := categoryRepo.Create(ctx, &models.Category{Name: "Sci-Fi", Slug: "sci-fi"})
	if err != nil {
		t.Fatalf("Create(category) returned unexpected error: %v", err)
	}

	tagID, err := tagRepo.Create(ctx, &models.Tag{Name: "Classic"})
	if err != nil {
		t.Fatalf("Create(tag) returned unexpected error: %v", err)
	}

	bookA := &models.Book{Title: "Filter A", Language: "en"}
	bookB := &models.Book{Title: "Filter B", Language: "en"}
	bookC := &models.Book{Title: "Filter C", Language: "fr"}

	bookAID, err := bookRepo.Create(ctx, bookA)
	if err != nil {
		t.Fatalf("Create(bookA) returned unexpected error: %v", err)
	}
	bookBID, err := bookRepo.Create(ctx, bookB)
	if err != nil {
		t.Fatalf("Create(bookB) returned unexpected error: %v", err)
	}
	bookCID, err := bookRepo.Create(ctx, bookC)
	if err != nil {
		t.Fatalf("Create(bookC) returned unexpected error: %v", err)
	}

	if err := bookRepo.SetBookCategories(ctx, bookAID, []int64{categoryID}); err != nil {
		t.Fatalf("SetBookCategories(bookA) returned unexpected error: %v", err)
	}
	if err := bookRepo.SetBookCategories(ctx, bookBID, []int64{categoryID}); err != nil {
		t.Fatalf("SetBookCategories(bookB) returned unexpected error: %v", err)
	}

	if err := bookRepo.SetBookTags(ctx, bookBID, []int64{tagID}); err != nil {
		t.Fatalf("SetBookTags(bookB) returned unexpected error: %v", err)
	}
	if err := bookRepo.SetBookTags(ctx, bookCID, []int64{tagID}); err != nil {
		t.Fatalf("SetBookTags(bookC) returned unexpected error: %v", err)
	}

	if err := readingStatusRepo.Upsert(ctx, &models.ReadingStatus{BookID: bookBID, Status: "reading"}); err != nil {
		t.Fatalf("Upsert(reading status) returned unexpected error: %v", err)
	}

	tests := []struct {
		name      string
		filter    BookFilter
		wantCount int
		wantTotal int
	}{
		{
			name:      "category only",
			filter:    BookFilter{CategoryID: &categoryID},
			wantCount: 2,
			wantTotal: 2,
		},
		{
			name:      "tag only",
			filter:    BookFilter{TagID: &tagID},
			wantCount: 2,
			wantTotal: 2,
		},
		{
			name:      "language only",
			filter:    BookFilter{Language: "en"},
			wantCount: 2,
			wantTotal: 2,
		},
		{
			name:      "reading status only",
			filter:    BookFilter{ReadingStatus: "reading"},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "category and tag intersection",
			filter:    BookFilter{CategoryID: &categoryID, TagID: &tagID},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "all filters intersection",
			filter:    BookFilter{CategoryID: &categoryID, TagID: &tagID, Language: "en", ReadingStatus: "reading"},
			wantCount: 1,
			wantTotal: 1,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			books, total, err := bookRepo.List(ctx, 10, 0, tc.filter)
			if err != nil {
				t.Fatalf("List() returned unexpected error: %v", err)
			}
			if len(books) != tc.wantCount {
				t.Errorf("List() returned %d books, want %d", len(books), tc.wantCount)
			}
			if total != tc.wantTotal {
				t.Errorf("List() total = %d, want %d", total, tc.wantTotal)
			}

			emptyPage, pageTotal, err := bookRepo.List(ctx, 10, 10, tc.filter)
			if err != nil {
				t.Fatalf("List() beyond range returned unexpected error: %v", err)
			}
			if len(emptyPage) != 0 {
				t.Errorf("List() beyond range returned %d books, want 0", len(emptyPage))
			}
			if pageTotal != tc.wantTotal {
				t.Errorf("List() beyond range total = %d, want %d", pageTotal, tc.wantTotal)
			}
		})
	}
}

func TestBookRepository_Update(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	book := &models.Book{
		Title:    "Original Title",
		Language: "en",
	}
	id, err := repo.Create(ctx, book)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	book.Title = "Updated Title"
	book.Subtitle = "New Subtitle"
	book.PageCount = 500
	book.Language = "fr"

	if err := repo.Update(ctx, book); err != nil {
		t.Fatalf("Update() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() returned nil, want non-nil")
	}
	if got.Title != "Updated Title" {
		t.Errorf("got.Title = %q, want %q", got.Title, "Updated Title")
	}
	if got.Subtitle != "New Subtitle" {
		t.Errorf("got.Subtitle = %q, want %q", got.Subtitle, "New Subtitle")
	}
	if got.PageCount != 500 {
		t.Errorf("got.PageCount = %d, want %d", got.PageCount, 500)
	}
	if got.Language != "fr" {
		t.Errorf("got.Language = %q, want %q", got.Language, "fr")
	}
}

func TestBookRepository_Delete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	book := &models.Book{Title: "To Be Deleted"}
	id, err := repo.Create(ctx, book)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	if err := repo.Delete(ctx, id); err != nil {
		t.Fatalf("Delete() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID() after delete error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Error("GetByID() returned non-nil after delete, want nil")
	}
}

func TestBookRepository_Delete_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	err := repo.Delete(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete() error = %v, want ErrNotFound", err)
	}
}

func TestBookRepository_Search(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	books := []models.Book{
		{Title: "Learning Python Programming", Description: "A beginner guide to Python"},
		{Title: "Advanced Go Patterns", Description: "Deep dive into Go concurrency"},
		{Title: "Python Data Science", Description: "Using Python for data analysis"},
	}
	for i := range books {
		if _, err := repo.Create(ctx, &books[i]); err != nil {
			t.Fatalf("Create(%q) returned unexpected error: %v", books[i].Title, err)
		}
	}

	tests := []struct {
		name      string
		query     string
		wantCount int
	}{
		{
			name:      "search Python",
			query:     "Python",
			wantCount: 2,
		},
		{
			name:      "search Go",
			query:     "Go",
			wantCount: 1,
		},
		{
			name:      "search concurrency",
			query:     "concurrency",
			wantCount: 1,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			results, err := repo.Search(ctx, tc.query, 10, 0)
			if err != nil {
				t.Fatalf("Search(%q) returned unexpected error: %v", tc.query, err)
			}
			if len(results) != tc.wantCount {
				t.Errorf("Search(%q) returned %d results, want %d", tc.query, len(results), tc.wantCount)
			}
		})
	}
}

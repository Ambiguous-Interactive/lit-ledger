package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestCategoryRepository_Create(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	category := &models.Category{
		Name: "Custom Category",
		Slug: "custom_category",
	}

	id, err := repo.Create(ctx, category)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}
	if category.ID != id {
		t.Errorf("category.ID = %d, want %d", category.ID, id)
	}
}

func TestCategoryRepository_Create_WithParent(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	parent := &models.Category{
		Name: "Parent Category",
		Slug: "parent_cat",
	}
	parentID, err := repo.Create(ctx, parent)
	if err != nil {
		t.Fatalf("Create(parent) returned unexpected error: %v", err)
	}

	child := &models.Category{
		Name:     "Child Category",
		ParentID: &parentID,
		Slug:     "child_cat",
	}
	childID, err := repo.Create(ctx, child)
	if err != nil {
		t.Fatalf("Create(child) returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, childID)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() returned nil, want non-nil")
	}
	if got != nil && got.ParentID == nil {
		t.Fatal("got.ParentID is nil, want non-nil")
	}
	if got != nil && got.ParentID != nil && *got.ParentID != parentID {
		t.Errorf("got.ParentID = %d, want %d", *got.ParentID, parentID)
	}
}

func TestCategoryRepository_GetByID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	// Verify a seeded category (the first seeded category has id=1).
	got, err := repo.GetByID(ctx, 1)
	if err != nil {
		t.Fatalf("GetByID(1) returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID(1) returned nil, want non-nil for seeded category")
	}
	if got != nil && got.Name != "Book" {
		t.Errorf("got.Name = %q, want %q", got.Name, "Book")
	}
	if got != nil && got.Slug != "book" {
		t.Errorf("got.Slug = %q, want %q", got.Slug, "book")
	}
	if got != nil && got.ParentID != nil {
		t.Errorf("got.ParentID = %v, want nil for top-level category", got.ParentID)
	}
}

func TestCategoryRepository_GetByID_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	got, err := repo.GetByID(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Errorf("GetByID() returned %v, want nil", got)
	}
}

func TestCategoryRepository_List(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	categories, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned unexpected error: %v", err)
	}

	// The seed migration creates 8 categories.
	if len(categories) < 8 {
		t.Errorf("List() returned %d categories, want at least 8", len(categories))
	}

	// Verify categories are ordered by name.
	for i := 1; i < len(categories); i++ {
		if categories[i].Name < categories[i-1].Name {
			t.Errorf("categories not sorted by name: %q comes after %q", categories[i].Name, categories[i-1].Name)
		}
	}
}

func TestCategoryRepository_GetBySlug(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	tests := []struct {
		slug     string
		wantName string
	}{
		{slug: "book", wantName: "Book"},
		{slug: "comic", wantName: "Comic"},
		{slug: "graphic_novel", wantName: "Graphic Novel"},
		{slug: "manga", wantName: "Manga"},
		{slug: "audiobook", wantName: "Audiobook"},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.slug, func(t *testing.T) {
			t.Parallel()
			got, err := repo.GetBySlug(ctx, tc.slug)
			if err != nil {
				t.Fatalf("GetBySlug(%q) returned unexpected error: %v", tc.slug, err)
			}
			if got == nil {
				t.Fatalf("GetBySlug(%q) returned nil, want non-nil", tc.slug)
			}
			if got != nil && got.Name != tc.wantName {
				t.Errorf("GetBySlug(%q).Name = %q, want %q", tc.slug, got.Name, tc.wantName)
			}
			if got != nil && got.Slug != tc.slug {
				t.Errorf("GetBySlug(%q).Slug = %q, want %q", tc.slug, got.Slug, tc.slug)
			}
		})
	}
}

func TestCategoryRepository_GetBySlug_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	got, err := repo.GetBySlug(ctx, "nonexistent_slug")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetBySlug() error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Errorf("GetBySlug() returned %v, want nil", got)
	}
}

func TestCategoryRepository_Delete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	category := &models.Category{
		Name: "Delete Me",
		Slug: "delete_me",
	}
	id, err := repo.Create(ctx, category)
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

func TestCategoryRepository_Delete_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewCategoryRepository(database)
	ctx := context.Background()

	err := repo.Delete(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete() error = %v, want ErrNotFound", err)
	}
}

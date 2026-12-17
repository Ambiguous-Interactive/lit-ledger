package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestAuthorRepository_Create(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewAuthorRepository(database)
	ctx := context.Background()

	author := &models.Author{
		Name:     "Brian W. Kernighan",
		SortName: "Kernighan, Brian W.",
		Bio:      "Canadian computer scientist",
	}

	id, err := repo.Create(ctx, author)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}
	if author.ID != id {
		t.Errorf("author.ID = %d, want %d", author.ID, id)
	}
}

func TestAuthorRepository_GetByID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewAuthorRepository(database)
	ctx := context.Background()

	tests := []struct {
		name   string
		author models.Author
	}{
		{
			name: "all fields populated",
			author: models.Author{
				Name:        "Dennis Ritchie",
				SortName:    "Ritchie, Dennis",
				Bio:         "Creator of C",
				ExternalIDs: `{"wikidata":"Q192127"}`,
			},
		},
		{
			name: "only required fields",
			author: models.Author{
				Name: "Anonymous",
			},
		},
		{
			name: "with nullable fields empty",
			author: models.Author{
				Name:     "Jane Doe",
				SortName: "Doe, Jane",
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := tc.author
			id, err := repo.Create(ctx, &a)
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
			if got != nil && got.ID != id {
				t.Errorf("got.ID = %d, want %d", got.ID, id)
			}
			if got != nil && got.Name != tc.author.Name {
				t.Errorf("got.Name = %q, want %q", got.Name, tc.author.Name)
			}
			if got != nil && got.SortName != tc.author.SortName {
				t.Errorf("got.SortName = %q, want %q", got.SortName, tc.author.SortName)
			}
			if got != nil && got.Bio != tc.author.Bio {
				t.Errorf("got.Bio = %q, want %q", got.Bio, tc.author.Bio)
			}
			if got != nil && got.ExternalIDs != tc.author.ExternalIDs {
				t.Errorf("got.ExternalIDs = %q, want %q", got.ExternalIDs, tc.author.ExternalIDs)
			}
		})
	}
}

func TestAuthorRepository_GetByID_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewAuthorRepository(database)
	ctx := context.Background()

	got, err := repo.GetByID(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Errorf("GetByID() returned %v, want nil", got)
	}
}

func TestAuthorRepository_List(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewAuthorRepository(database)
	ctx := context.Background()

	names := []string{"Author Alpha", "Author Beta", "Author Gamma"}
	for _, name := range names {
		_, err := repo.Create(ctx, &models.Author{Name: name})
		if err != nil {
			t.Fatalf("Create(%q) returned unexpected error: %v", name, err)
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
			name:      "all authors",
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
			authors, total, err := repo.List(ctx, tc.limit, tc.offset)
			if err != nil {
				t.Fatalf("List(%d, %d) returned unexpected error: %v", tc.limit, tc.offset, err)
			}
			if len(authors) != tc.wantCount {
				t.Errorf("List(%d, %d) returned %d authors, want %d", tc.limit, tc.offset, len(authors), tc.wantCount)
			}
			if total != tc.wantTotal {
				t.Errorf("List(%d, %d) total = %d, want %d", tc.limit, tc.offset, total, tc.wantTotal)
			}
		})
	}
}

func TestAuthorRepository_Update(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewAuthorRepository(database)
	ctx := context.Background()

	author := &models.Author{
		Name:     "Original Name",
		SortName: "Name, Original",
	}
	id, err := repo.Create(ctx, author)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	author.Name = "Updated Name"
	author.SortName = "Name, Updated"
	author.Bio = "Now has a bio"
	author.ExternalIDs = `{"openlibrary":"OL123A"}`

	if err := repo.Update(ctx, author); err != nil {
		t.Fatalf("Update() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() returned nil, want non-nil")
	}
	if got != nil && got.Name != "Updated Name" {
		t.Errorf("got.Name = %q, want %q", got.Name, "Updated Name")
	}
	if got != nil && got.SortName != "Name, Updated" {
		t.Errorf("got.SortName = %q, want %q", got.SortName, "Name, Updated")
	}
	if got != nil && got.Bio != "Now has a bio" {
		t.Errorf("got.Bio = %q, want %q", got.Bio, "Now has a bio")
	}
	if got != nil && got.ExternalIDs != `{"openlibrary":"OL123A"}` {
		t.Errorf("got.ExternalIDs = %q, want %q", got.ExternalIDs, `{"openlibrary":"OL123A"}`)
	}
}

func TestAuthorRepository_Delete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewAuthorRepository(database)
	ctx := context.Background()

	author := &models.Author{Name: "To Be Deleted"}
	id, err := repo.Create(ctx, author)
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

func TestAuthorRepository_Delete_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewAuthorRepository(database)
	ctx := context.Background()

	err := repo.Delete(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete() error = %v, want ErrNotFound", err)
	}
}

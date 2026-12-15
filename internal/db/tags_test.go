package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestTagRepository_Create(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewTagRepository(database)
	ctx := context.Background()

	tag := &models.Tag{
		Name:  "fiction",
		Color: "#FF5733",
	}

	id, err := repo.Create(ctx, tag)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}
	if tag.ID != id {
		t.Errorf("tag.ID = %d, want %d", tag.ID, id)
	}
}

func TestTagRepository_GetByID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewTagRepository(database)
	ctx := context.Background()

	tests := []struct {
		name string
		tag  models.Tag
	}{
		{
			name: "with color",
			tag: models.Tag{
				Name:  "science-fiction",
				Color: "#00FF00",
			},
		},
		{
			name: "without color",
			tag: models.Tag{
				Name: "mystery",
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tag := tc.tag
			id, err := repo.Create(ctx, &tag)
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
			if got != nil && got.Name != tc.tag.Name {
				t.Errorf("got.Name = %q, want %q", got.Name, tc.tag.Name)
			}
			if got != nil && got.Color != tc.tag.Color {
				t.Errorf("got.Color = %q, want %q", got.Color, tc.tag.Color)
			}
		})
	}
}

func TestTagRepository_GetByID_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewTagRepository(database)
	ctx := context.Background()

	got, err := repo.GetByID(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Errorf("GetByID() returned %v, want nil", got)
	}
}

func TestTagRepository_List(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewTagRepository(database)
	ctx := context.Background()

	names := []string{"alpha-tag", "beta-tag", "gamma-tag"}
	for _, name := range names {
		_, err := repo.Create(ctx, &models.Tag{Name: name})
		if err != nil {
			t.Fatalf("Create(%q) returned unexpected error: %v", name, err)
		}
	}

	tags, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned unexpected error: %v", err)
	}
	if len(tags) != 3 {
		t.Errorf("List() returned %d tags, want 3", len(tags))
	}

	// Verify tags are ordered by name.
	for i := 1; i < len(tags); i++ {
		if tags[i].Name < tags[i-1].Name {
			t.Errorf("tags not sorted by name: %q comes after %q", tags[i].Name, tags[i-1].Name)
		}
	}
}

func TestTagRepository_Update(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewTagRepository(database)
	ctx := context.Background()

	tag := &models.Tag{
		Name:  "original-tag",
		Color: "#000000",
	}
	id, err := repo.Create(ctx, tag)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	tag.Name = "updated-tag"
	tag.Color = "#FFFFFF"

	if err := repo.Update(ctx, tag); err != nil {
		t.Fatalf("Update() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() returned nil, want non-nil")
	}
	if got != nil && got.Name != "updated-tag" {
		t.Errorf("got.Name = %q, want %q", got.Name, "updated-tag")
	}
	if got != nil && got.Color != "#FFFFFF" {
		t.Errorf("got.Color = %q, want %q", got.Color, "#FFFFFF")
	}
}

func TestTagRepository_Update_ClearColor(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewTagRepository(database)
	ctx := context.Background()

	tag := &models.Tag{
		Name:  "colored-tag",
		Color: "#FF0000",
	}
	id, err := repo.Create(ctx, tag)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	// Clear the color.
	tag.Color = ""
	if err := repo.Update(ctx, tag); err != nil {
		t.Fatalf("Update() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() returned nil, want non-nil")
	}
	if got != nil && got.Color != "" {
		t.Errorf("got.Color = %q, want empty string", got.Color)
	}
}

func TestTagRepository_Delete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewTagRepository(database)
	ctx := context.Background()

	tag := &models.Tag{Name: "to-be-deleted"}
	id, err := repo.Create(ctx, tag)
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

func TestTagRepository_Delete_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewTagRepository(database)
	ctx := context.Background()

	err := repo.Delete(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete() error = %v, want ErrNotFound", err)
	}
}

package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestContactRepository_Create(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewContactRepository(database)
	ctx := context.Background()

	contact := &models.Contact{
		Name:    "Alice Smith",
		Email:   "alice@example.com",
		Phone:   "555-1234",
		Address: "123 Main St",
		Notes:   "Frequent borrower",
	}

	id, err := repo.Create(ctx, contact)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}
	if contact.ID != id {
		t.Errorf("contact.ID = %d, want %d", contact.ID, id)
	}
	if contact.CreatedAt.Time.IsZero() {
		t.Error("contact.CreatedAt is zero, want non-zero")
	}
}

func TestContactRepository_GetByID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewContactRepository(database)
	ctx := context.Background()

	original := &models.Contact{
		Name:    "Bob Jones",
		Email:   "bob@example.com",
		Phone:   "555-5678",
		Address: "456 Oak Ave",
		Notes:   "Returns books late",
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
	if got != nil && got.ID != id {
		t.Errorf("got.ID = %d, want %d", got.ID, id)
	}
	if got != nil && got.Name != original.Name {
		t.Errorf("got.Name = %q, want %q", got.Name, original.Name)
	}
	if got != nil && got.Email != original.Email {
		t.Errorf("got.Email = %q, want %q", got.Email, original.Email)
	}
	if got != nil && got.Phone != original.Phone {
		t.Errorf("got.Phone = %q, want %q", got.Phone, original.Phone)
	}
	if got != nil && got.Address != original.Address {
		t.Errorf("got.Address = %q, want %q", got.Address, original.Address)
	}
	if got != nil && got.Notes != original.Notes {
		t.Errorf("got.Notes = %q, want %q", got.Notes, original.Notes)
	}
	if got != nil && got.CreatedAt.Time.IsZero() {
		t.Error("got.CreatedAt is zero, want non-zero")
	}
}

func TestContactRepository_GetByID_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewContactRepository(database)
	ctx := context.Background()

	got, err := repo.GetByID(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Errorf("GetByID() returned %v, want nil", got)
	}
}

func TestContactRepository_List(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewContactRepository(database)
	ctx := context.Background()

	names := []string{"Contact Alpha", "Contact Beta", "Contact Gamma"}
	for _, name := range names {
		_, err := repo.Create(ctx, &models.Contact{Name: name})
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
			name:      "all contacts",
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
			contacts, total, err := repo.List(ctx, tc.limit, tc.offset)
			if err != nil {
				t.Fatalf("List(%d, %d) returned unexpected error: %v", tc.limit, tc.offset, err)
			}
			if len(contacts) != tc.wantCount {
				t.Errorf("List(%d, %d) returned %d contacts, want %d", tc.limit, tc.offset, len(contacts), tc.wantCount)
			}
			if total != tc.wantTotal {
				t.Errorf("List(%d, %d) total = %d, want %d", tc.limit, tc.offset, total, tc.wantTotal)
			}
		})
	}
}

func TestContactRepository_Update(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewContactRepository(database)
	ctx := context.Background()

	contact := &models.Contact{
		Name:  "Original Contact",
		Email: "original@example.com",
	}
	id, err := repo.Create(ctx, contact)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	contact.Name = "Updated Contact"
	contact.Email = "updated@example.com"
	contact.Phone = "555-9999"
	contact.Address = "789 Pine Rd"
	contact.Notes = "Updated notes"

	if err := repo.Update(ctx, contact); err != nil {
		t.Fatalf("Update() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() returned nil, want non-nil")
	}
	if got != nil && got.Name != "Updated Contact" {
		t.Errorf("got.Name = %q, want %q", got.Name, "Updated Contact")
	}
	if got != nil && got.Email != "updated@example.com" {
		t.Errorf("got.Email = %q, want %q", got.Email, "updated@example.com")
	}
	if got != nil && got.Phone != "555-9999" {
		t.Errorf("got.Phone = %q, want %q", got.Phone, "555-9999")
	}
	if got != nil && got.Address != "789 Pine Rd" {
		t.Errorf("got.Address = %q, want %q", got.Address, "789 Pine Rd")
	}
	if got != nil && got.Notes != "Updated notes" {
		t.Errorf("got.Notes = %q, want %q", got.Notes, "Updated notes")
	}
}

func TestContactRepository_Delete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewContactRepository(database)
	ctx := context.Background()

	contact := &models.Contact{Name: "To Be Deleted"}
	id, err := repo.Create(ctx, contact)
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

func TestContactRepository_Delete_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewContactRepository(database)
	ctx := context.Background()

	err := repo.Delete(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete() error = %v, want ErrNotFound", err)
	}
}

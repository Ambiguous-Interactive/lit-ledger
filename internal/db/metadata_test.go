package db

import (
	"context"
	"errors"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// createTestBook inserts a minimal book and returns its ID.
func createTestBook(t *testing.T, ctx context.Context, database *DB) int64 {
	t.Helper()
	bookRepo := NewBookRepository(database)
	id, err := bookRepo.Create(ctx, &models.Book{Title: "Test Book"})
	if err != nil {
		t.Fatalf("creating test book: %v", err)
	}
	return id
}

func TestMetadataRepository_CreateSource(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMetadataRepository(database)
	ctx := context.Background()
	bookID := createTestBook(t, ctx, database)

	src := &models.MetadataSource{
		BookID:     bookID,
		Source:     "openlibrary",
		ExternalID: "OL12345W",
		FetchedAt:  models.Now(),
		RawData:    `{"title":"Test"}`,
	}

	id, err := repo.CreateSource(ctx, src)
	if err != nil {
		t.Fatalf("CreateSource() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("CreateSource() returned id = %d, want > 0", id)
	}
	if src.ID != id {
		t.Errorf("src.ID = %d, want %d", src.ID, id)
	}
}

func TestMetadataRepository_GetSourcesByBookID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMetadataRepository(database)
	ctx := context.Background()
	bookID := createTestBook(t, ctx, database)

	sources := []models.MetadataSource{
		{BookID: bookID, Source: "openlibrary", FetchedAt: models.Now(), RawData: `{"a":1}`},
		{BookID: bookID, Source: "google", FetchedAt: models.Now(), RawData: `{"b":2}`},
	}
	for i := range sources {
		if _, err := repo.CreateSource(ctx, &sources[i]); err != nil {
			t.Fatalf("CreateSource(%d) returned unexpected error: %v", i, err)
		}
	}

	got, err := repo.GetSourcesByBookID(ctx, bookID)
	if err != nil {
		t.Fatalf("GetSourcesByBookID() returned unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("GetSourcesByBookID() returned %d sources, want 2", len(got))
	}
}

func TestMetadataRepository_DeleteSourcesByBookID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMetadataRepository(database)
	ctx := context.Background()
	bookID := createTestBook(t, ctx, database)

	src := &models.MetadataSource{
		BookID:    bookID,
		Source:    "google",
		FetchedAt: models.Now(),
	}
	if _, err := repo.CreateSource(ctx, src); err != nil {
		t.Fatalf("CreateSource() returned unexpected error: %v", err)
	}

	if err := repo.DeleteSourcesByBookID(ctx, bookID); err != nil {
		t.Fatalf("DeleteSourcesByBookID() returned unexpected error: %v", err)
	}

	got, err := repo.GetSourcesByBookID(ctx, bookID)
	if err != nil {
		t.Fatalf("GetSourcesByBookID() after delete returned unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("GetSourcesByBookID() after delete returned %d sources, want 0", len(got))
	}
}

func TestMetadataRepository_CreateIdentifier(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMetadataRepository(database)
	ctx := context.Background()
	bookID := createTestBook(t, ctx, database)

	ident := &models.Identifier{
		BookID: bookID,
		Type:   "isbn13",
		Value:  "9780134190440",
	}

	id, err := repo.CreateIdentifier(ctx, ident)
	if err != nil {
		t.Fatalf("CreateIdentifier() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("CreateIdentifier() returned id = %d, want > 0", id)
	}
	if ident.ID != id {
		t.Errorf("ident.ID = %d, want %d", ident.ID, id)
	}
}

func TestMetadataRepository_GetIdentifiersByBookID(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMetadataRepository(database)
	ctx := context.Background()
	bookID := createTestBook(t, ctx, database)

	identifiers := []models.Identifier{
		{BookID: bookID, Type: "isbn13", Value: "9780134190440"},
		{BookID: bookID, Type: "isbn10", Value: "0134190440"},
	}
	for i := range identifiers {
		if _, err := repo.CreateIdentifier(ctx, &identifiers[i]); err != nil {
			t.Fatalf("CreateIdentifier(%d) returned unexpected error: %v", i, err)
		}
	}

	got, err := repo.GetIdentifiersByBookID(ctx, bookID)
	if err != nil {
		t.Fatalf("GetIdentifiersByBookID() returned unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("GetIdentifiersByBookID() returned %d identifiers, want 2", len(got))
	}
}

func TestMetadataRepository_GetIdentifierByTypeAndValue(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMetadataRepository(database)
	ctx := context.Background()
	bookID := createTestBook(t, ctx, database)

	ident := &models.Identifier{
		BookID: bookID,
		Type:   "isbn13",
		Value:  "9780134190440",
	}
	if _, err := repo.CreateIdentifier(ctx, ident); err != nil {
		t.Fatalf("CreateIdentifier() returned unexpected error: %v", err)
	}

	got, err := repo.GetIdentifierByTypeAndValue(ctx, "isbn13", "9780134190440")
	if err != nil {
		t.Fatalf("GetIdentifierByTypeAndValue() returned unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("GetIdentifierByTypeAndValue() returned nil, want non-nil")
	}
	if got != nil && got.BookID != bookID {
		t.Errorf("got.BookID = %d, want %d", got.BookID, bookID)
	}
	if got != nil && got.Type != "isbn13" {
		t.Errorf("got.Type = %q, want %q", got.Type, "isbn13")
	}
	if got != nil && got.Value != "9780134190440" {
		t.Errorf("got.Value = %q, want %q", got.Value, "9780134190440")
	}
}

func TestMetadataRepository_CreateIdentifier_Duplicate(t *testing.T) {
	t.Parallel()
	database := newTestDBWithMigrations(t)
	repo := NewMetadataRepository(database)
	ctx := context.Background()

	bookRepo := NewBookRepository(database)
	bookID, err := bookRepo.Create(ctx, &models.Book{Title: "Dup Test"})
	if err != nil {
		t.Fatalf("Create book: %v", err)
	}

	ident := &models.Identifier{BookID: bookID, Type: "isbn13", Value: "9780134190440"}
	if _, err := repo.CreateIdentifier(ctx, ident); err != nil {
		t.Fatalf("first CreateIdentifier: %v", err)
	}

	ident2 := &models.Identifier{BookID: bookID, Type: "isbn13", Value: "9780134190440"}
	if _, err := repo.CreateIdentifier(ctx, ident2); err == nil {
		t.Fatal("second CreateIdentifier expected error for duplicate, got nil")
	}
}

func TestMetadataRepository_GetIdentifierByTypeAndValue_NotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewMetadataRepository(database)
	ctx := context.Background()

	got, err := repo.GetIdentifierByTypeAndValue(ctx, "isbn13", "0000000000000")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetIdentifierByTypeAndValue() error = %v, want ErrNotFound", err)
	}
	if got != nil {
		t.Errorf("GetIdentifierByTypeAndValue() returned %v, want nil", got)
	}
}

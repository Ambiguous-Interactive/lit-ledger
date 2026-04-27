package services

import (
	"context"
	"testing"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/metadata"
	"github.com/wallstop/lit-ledger/internal/models"
)

// newTestEnrichmentSvc spins up an EnrichmentService backed by the
// real BookRepository / MetadataRepository / AuthorRepository against
// an in-memory SQLite + migrations. The Enricher is left nil — these
// tests exercise the ApplyMergedToBook surface, which never touches
// it (apply consumes a caller-supplied EnrichmentResult).
func newTestEnrichmentSvc(t *testing.T) (*EnrichmentService, *db.DB) {
	t.Helper()
	database := newTestDB(t)
	bookRepo := db.NewBookRepository(database)
	metaRepo := db.NewMetadataRepository(database)
	authorRepo := db.NewAuthorRepository(database)
	svc := NewEnrichmentService(nil, metaRepo, bookRepo, authorRepo)
	return svc, database
}

// seedBlankBook inserts a minimal book with the given title and
// returns its ID. Used by the apply-path tests so the merged result
// has empty fields to fill in.
func seedBlankBook(t *testing.T, database *db.DB, title string) int64 {
	t.Helper()
	repo := db.NewBookRepository(database)
	id, err := repo.Create(context.Background(), &models.Book{Title: title, Source: "manual"})
	if err != nil {
		t.Fatalf("seed book: %v", err)
	}
	return id
}

func TestApplyMergedToBook_FillsBlankFields(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	id := seedBlankBook(t, database, "Original Title")

	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:           "Original Title",
			Subtitle:        "A Story",
			Description:     "A long blurb.",
			Language:        "en",
			PublicationDate: "2025",
			PageCount:       300,
		},
	}

	changed, err := svc.ApplyMergedToBook(context.Background(), id, result)
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if !changed {
		t.Fatal("changed = false, want true (every blank field had a merged value)")
	}

	bookRepo := db.NewBookRepository(database)
	got, err := bookRepo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Subtitle != "A Story" {
		t.Errorf("Subtitle = %q, want %q", got.Subtitle, "A Story")
	}
	if got.Description != "A long blurb." {
		t.Errorf("Description = %q, want %q", got.Description, "A long blurb.")
	}
	if got.Language != "en" {
		t.Errorf("Language = %q, want %q", got.Language, "en")
	}
	if got.PublicationDate != "2025" {
		t.Errorf("PublicationDate = %q, want %q", got.PublicationDate, "2025")
	}
	if got.PageCount != 300 {
		t.Errorf("PageCount = %d, want 300", got.PageCount)
	}
}

func TestApplyMergedToBook_PreservesCuratedValues(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)

	bookRepo := db.NewBookRepository(database)
	id, err := bookRepo.Create(context.Background(), &models.Book{
		Title:       "Original Title",
		Subtitle:    "Curated Subtitle",
		Description: "Curated description by user.",
		PageCount:   200,
		Source:      "manual",
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:       "Different Title",
			Subtitle:    "Provider Subtitle",
			Description: "Provider description.",
			Language:    "en", // book has no language → should fill
			PageCount:   500,
		},
	}

	changed, err := svc.ApplyMergedToBook(context.Background(), id, result)
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if !changed {
		t.Fatal("changed = false, want true (language was blank and merged had a value)")
	}

	got, err := bookRepo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	// Curated fields preserved exactly.
	if got.Subtitle != "Curated Subtitle" {
		t.Errorf("Subtitle = %q, want curated value", got.Subtitle)
	}
	if got.Description != "Curated description by user." {
		t.Errorf("Description = %q, want curated value", got.Description)
	}
	if got.PageCount != 200 {
		t.Errorf("PageCount = %d, want curated 200", got.PageCount)
	}
	// Blank field filled.
	if got.Language != "en" {
		t.Errorf("Language = %q, want en (filled from merged)", got.Language)
	}
}

func TestApplyMergedToBook_NoOpWhenAllFieldsWouldNotChange(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)

	bookRepo := db.NewBookRepository(database)
	id, err := bookRepo.Create(context.Background(), &models.Book{
		Title:           "Title",
		Subtitle:        "Sub",
		Description:     "Desc",
		PageCount:       100,
		Language:        "en",
		PublicationDate: "2024",
		CoverImageURL:   "https://example.com/cover.jpg",
		Source:          "manual",
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Merged would overwrite every field — but every field on the book
	// is non-blank, so the "blank wins" rule must yield no-op.
	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:           "Provider Title",
			Subtitle:        "Provider Sub",
			Description:     "Provider Desc",
			PageCount:       999,
			Language:        "fr",
			PublicationDate: "2030",
			CoverURL:        "https://provider.example/x.jpg",
		},
	}

	changed, err := svc.ApplyMergedToBook(context.Background(), id, result)
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if changed {
		t.Fatal("changed = true, want false (every field already populated)")
	}
}

func TestApplyMergedToBook_NilResultIsNoOp(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	id := seedBlankBook(t, database, "T")

	changed, err := svc.ApplyMergedToBook(context.Background(), id, nil)
	if err != nil {
		t.Fatalf("ApplyMergedToBook(nil): %v", err)
	}
	if changed {
		t.Fatal("changed = true, want false for nil result")
	}
}

func TestApplyMergedToBook_CoverURLRoutesToURLColumn(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	id := seedBlankBook(t, database, "T")

	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:    "T",
			CoverURL: "https://covers.openlibrary.org/b/id/12345-L.jpg",
		},
	}
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result)
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if !changed {
		t.Fatal("changed = false, want true")
	}

	bookRepo := db.NewBookRepository(database)
	got, _ := bookRepo.GetByID(context.Background(), id)
	if got.CoverImageURL != "https://covers.openlibrary.org/b/id/12345-L.jpg" {
		t.Errorf("CoverImageURL = %q, want URL", got.CoverImageURL)
	}
	if got.CoverImagePath != "" {
		t.Errorf("CoverImagePath = %q, want empty (URL must be promoted off path column)", got.CoverImagePath)
	}
}

func TestApplyMergedToBook_CoverPathStaysOnPathColumn(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	id := seedBlankBook(t, database, "T")

	// Non-URL-shaped cover value (e.g. a Calibre-style relative path
	// returned by some hypothetical local provider) must NOT be
	// promoted to the URL column.
	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:    "T",
			CoverURL: "Smith/Book/cover.jpg",
		},
	}
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result)
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if !changed {
		t.Fatal("changed = false, want true")
	}

	bookRepo := db.NewBookRepository(database)
	got, _ := bookRepo.GetByID(context.Background(), id)
	if got.CoverImagePath != "Smith/Book/cover.jpg" {
		t.Errorf("CoverImagePath = %q, want Calibre-style path", got.CoverImagePath)
	}
	if got.CoverImageURL != "" {
		t.Errorf("CoverImageURL = %q, want empty (path must NOT be promoted)", got.CoverImageURL)
	}
}

func TestApplyMergedToBook_PreservesExistingCover(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	bookRepo := db.NewBookRepository(database)
	id, err := bookRepo.Create(context.Background(), &models.Book{
		Title:         "T",
		CoverImageURL: "https://existing.example/x.jpg",
		Source:        "manual",
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:    "T",
			CoverURL: "https://provider.example/y.jpg",
		},
	}
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result)
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if changed {
		t.Fatal("changed = true, want false (existing cover URL must be preserved)")
	}
	got, _ := bookRepo.GetByID(context.Background(), id)
	if got.CoverImageURL != "https://existing.example/x.jpg" {
		t.Errorf("CoverImageURL = %q, want preserved value", got.CoverImageURL)
	}
}

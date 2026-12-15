package services

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/metadata"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

type unverifiedISBNProvider struct{}

func TestEnrichmentApplyPreservesMediaType(t *testing.T) {
	t.Parallel()

	service, database := newTestEnrichmentSvc(t)
	id := seedBlankBook(t, database, "Enriched book")
	if err := service.bookRepo.UpdateMediaType(t.Context(), id, models.MediaTypeBoth); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(t.Context(), `
		CREATE TRIGGER reject_media_type_edit BEFORE UPDATE OF media_type ON books
		BEGIN SELECT RAISE(ABORT, 'enrichment rewrites media_type'); END`); err != nil {
		t.Fatal(err)
	}
	const description = "An enriched description"
	result := &metadata.EnrichmentResult{Merged: metadata.BookMetadata{Description: description}}
	changed, err := service.ApplyMergedToBook(t.Context(), id, result, BulkApplyPolicy{Strategy: MergeStrategyBlankWins})
	if err != nil || !changed {
		t.Fatalf("applying enrichment changed = %v, error = %v", changed, err)
	}
	book, err := service.bookRepo.GetByID(t.Context(), id)
	if err != nil || book.Description != description || book.MediaType != models.MediaTypeBoth {
		t.Fatalf("enriched book = %+v, error = %v, want description %q and mixed media", book, err, description)
	}
}

func (unverifiedISBNProvider) Name() string { return "loc" }

func (unverifiedISBNProvider) SearchByISBN(_ context.Context, _ string) (*metadata.BookMetadata, string, error) {
	return &metadata.BookMetadata{
		Title: "Another Edition", PageCount: 512, LCCN: "12345",
	}, `{"title":"Another Edition"}`, nil
}

func (unverifiedISBNProvider) SearchByTitle(_ context.Context, _, _ string) ([]metadata.Candidate, string, error) {
	return nil, "", errors.New("unexpected title lookup")
}

func TestEnrichBookAndApply_UnverifiedISBNPreservesBookAndSources(t *testing.T) {
	t.Parallel()
	for _, strategy := range []string{MergeStrategyBlankWins, MergeStrategyConfidentOverwrite} {
		t.Run(strategy, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			svc, database := newTestEnrichmentSvc(t)
			svc.enricher = metadata.NewEnricher(unverifiedISBNProvider{})
			id := seedBlankBook(t, database, "Requested Edition")
			if _, err := svc.metadataRepo.CreateIdentifier(ctx, &models.Identifier{
				BookID: id, Type: "isbn13", Value: "9780441172719",
			}); err != nil {
				t.Fatal(err)
			}
			sourceID, err := svc.metadataRepo.CreateSource(ctx, &models.MetadataSource{
				BookID: id, Source: "loc", ExternalID: "existing", FetchedAt: models.Now(), RawData: `{"title":"Requested Edition"}`,
			})
			if err != nil {
				t.Fatal(err)
			}
			before, err := svc.bookRepo.GetByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			result, changed, err := svc.EnrichBookAndApply(ctx, id, BulkApplyPolicy{Floor: 0, Strategy: strategy})
			if changed || !errors.Is(err, ErrUnverifiedISBN) {
				t.Errorf("unverified automatic apply changed = %v, err = %v; want intentional skip", changed, err)
			}
			requireManualISBNCandidate(t, result)

			after, err := svc.bookRepo.GetByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, after) {
				t.Errorf("book changed from %+v to %+v", before, after)
			}
			manualResult, err := svc.EnrichBook(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			requireManualISBNCandidate(t, manualResult)
			sources, err := svc.GetEnrichmentSources(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if len(sources) != 1 || sources[0].ID != sourceID || sources[0].ExternalID != "existing" {
				t.Errorf("stored metadata sources changed: %+v", sources)
			}
		})
	}
}

func requireManualISBNCandidate(t *testing.T, result *metadata.EnrichmentResult) {
	t.Helper()
	if result == nil || len(result.Sources) != 1 || len(result.Sources[0].Candidates) != 1 {
		t.Fatalf("expected a manual candidate, got %+v", result)
	}
	if got := result.Sources[0].Candidates[0].Metadata.Title; got != "Another Edition" {
		t.Errorf("manual candidate title = %q", got)
	}
	if !reflect.DeepEqual(result.Merged, metadata.BookMetadata{}) || result.TopConfidence != 0 ||
		len(result.ContributingSources) != 0 || len(result.ContributingByField) != 0 {
		t.Errorf("unverified source contributed automatic metadata or confidence: %+v", result)
	}
}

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

	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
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

	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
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
			PublicationDate: "2024-03-01",
			CoverURL:        "https://provider.example/x.jpg",
		},
	}

	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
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

	changed, err := svc.ApplyMergedToBook(context.Background(), id, nil, BulkApplyPolicy{})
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
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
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
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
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
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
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

// TestApplyMergedToBook_RejectsBelowConfidenceFloor pins the new floor
// guard: a low-confidence result with a non-zero floor MUST short-
// circuit before any book mutation and surface ErrBelowConfidenceFloor
// so the bulk worker can record the per-book audit row as Skipped.
func TestApplyMergedToBook_RejectsBelowConfidenceFloor(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	id := seedBlankBook(t, database, "Original Title")

	result := &metadata.EnrichmentResult{
		Merged:        metadata.BookMetadata{Title: "Original Title", Description: "Lores"},
		TopConfidence: 0.40,
	}
	policy := BulkApplyPolicy{Floor: 0.85, Strategy: MergeStrategyBlankWins}
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, policy)
	if !errors.Is(err, ErrBelowConfidenceFloor) {
		t.Fatalf("err = %v, want ErrBelowConfidenceFloor", err)
	}
	if changed {
		t.Fatal("changed = true, want false (book row must NOT be mutated below floor)")
	}

	bookRepo := db.NewBookRepository(database)
	got, _ := bookRepo.GetByID(context.Background(), id)
	if got.Description != "" {
		t.Errorf("Description = %q, want empty (book row must not have been touched)", got.Description)
	}
}

// TestApplyMergedToBook_ConfidentOverwriteReplacesCurated locks the
// confident-overwrite branch: when the policy strategy authorizes
// overwrite AND the contributing field's confidence meets the floor,
// the apply replaces a curated value rather than preserving it.
func TestApplyMergedToBook_ConfidentOverwriteReplacesCurated(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	bookRepo := db.NewBookRepository(database)
	id, err := bookRepo.Create(context.Background(), &models.Book{
		Title:  "Curated",
		Source: "manual",
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &metadata.EnrichmentResult{
		Merged:        metadata.BookMetadata{Title: "Authoritative"},
		TopConfidence: 0.95,
		ContributingByField: map[string]float64{
			"title": 0.95,
		},
	}
	policy := BulkApplyPolicy{Floor: 0.85, Strategy: MergeStrategyConfidentOverwrite}
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, policy)
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if !changed {
		t.Fatal("changed = false, want true (high-confidence overwrite expected)")
	}
	got, _ := bookRepo.GetByID(context.Background(), id)
	if got.Title != "Authoritative" {
		t.Errorf("Title = %q, want Authoritative", got.Title)
	}
}

// TestApplyMergedToBook_BlankWinsLeavesCuratedAlone is the regression
// sentinel: with the same input as the confident-overwrite test but a
// blank-wins strategy, the curated value MUST survive.
func TestApplyMergedToBook_BlankWinsLeavesCuratedAlone(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	bookRepo := db.NewBookRepository(database)
	id, err := bookRepo.Create(context.Background(), &models.Book{
		Title:  "Curated",
		Source: "manual",
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &metadata.EnrichmentResult{
		Merged:        metadata.BookMetadata{Title: "Authoritative"},
		TopConfidence: 0.95,
		ContributingByField: map[string]float64{
			"title": 0.95,
		},
	}
	policy := BulkApplyPolicy{Floor: 0.85, Strategy: MergeStrategyBlankWins}
	_, err = svc.ApplyMergedToBook(context.Background(), id, result, policy)
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	got, _ := bookRepo.GetByID(context.Background(), id)
	if got.Title != "Curated" {
		t.Errorf("Title = %q, want Curated (blank-wins must preserve)", got.Title)
	}
}

// TestApplyMergedToBook_ConfidentOverwritePreservesCuratedURLWhenMergedIsPath
// pins the M4 fix: when confident-overwrite would normally clear and
// replace the cover, but the merged value is path-shaped (not a URL),
// the curated URL on book.CoverImageURL MUST survive — wiping it
// would silently strip a valid remote cover in favor of a local path
// that may or may not actually exist on disk. The path lands on the
// path column via RouteCoverFields; the URL column is untouched.
func TestApplyMergedToBook_ConfidentOverwritePreservesCuratedURLWhenMergedIsPath(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	bookRepo := db.NewBookRepository(database)
	id, err := bookRepo.Create(context.Background(), &models.Book{
		Title:         "T",
		CoverImageURL: "https://curated.example/cover.jpg",
		Source:        "manual",
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:    "T",
			CoverURL: "Smith/Book/cover.jpg", // path-shaped, NOT a URL
		},
		TopConfidence: 0.95,
		ContributingByField: map[string]float64{
			"coverUrl": 0.95,
		},
	}
	policy := BulkApplyPolicy{Floor: 0.85, Strategy: MergeStrategyConfidentOverwrite}
	if _, err := svc.ApplyMergedToBook(context.Background(), id, result, policy); err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	got, _ := bookRepo.GetByID(context.Background(), id)
	// URL column MUST be unchanged — clearing it on a path-shaped merged
	// value would silently strip a valid curated remote cover.
	if got.CoverImageURL != "https://curated.example/cover.jpg" {
		t.Errorf("CoverImageURL = %q, want curated value preserved (merged was path-shaped)",
			got.CoverImageURL)
	}
	// Path column MUST receive the path-shaped value.
	if got.CoverImagePath != "Smith/Book/cover.jpg" {
		t.Errorf("CoverImagePath = %q, want %q", got.CoverImagePath, "Smith/Book/cover.jpg")
	}
}

// TestApplyMergedToBook_NoOpStillBumpsCoverGen pins the migration-026
// invariant: ApplyMergedToBook MUST advance `cover_generation` even
// when the merged result yields a no-op (every field already
// populated, blank-wins keeps them). The bump is the cache-bust signal
// the frontend cover URL bakes into `?v=${updatedAt}.${gen}` so the
// browser refetches the cover image even when no other column moved.
// Without this guarantee a no-op apply leaves the browser serving a
// stale cover for up to an hour (cover endpoint
// `Cache-Control: private, max-age=3600`).
func TestApplyMergedToBook_NoOpStillBumpsCoverGen(t *testing.T) {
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
	before, err := bookRepo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if before.CoverGeneration != 0 {
		t.Fatalf("seed CoverGeneration = %d, want 0", before.CoverGeneration)
	}

	// Merged would overwrite every field — but every field on the book
	// is non-blank, so blank-wins yields no-op. The cover bump must
	// still land.
	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:           "Provider Title",
			Subtitle:        "Provider Sub",
			Description:     "Provider Desc",
			PageCount:       999,
			Language:        "fr",
			PublicationDate: "2024-03-01",
			CoverURL:        "https://provider.example/x.jpg",
		},
	}
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if changed {
		t.Fatal("changed = true, want false (every field already populated)")
	}

	after, err := bookRepo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID(after): %v", err)
	}
	if after.CoverGeneration != before.CoverGeneration+1 {
		t.Errorf("CoverGeneration = %d, want %d (must advance even on no-op)",
			after.CoverGeneration, before.CoverGeneration+1)
	}
}

// TestApplyMergedToBook_ChangedAlsoBumpsCoverGen pins the symmetric
// invariant: when ApplyMergedToBook DOES mutate the row, the
// cover_generation bump still lands. This catches a refactor that
// moves the bump to a no-op-only branch.
func TestApplyMergedToBook_ChangedAlsoBumpsCoverGen(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	id := seedBlankBook(t, database, "Original Title")

	bookRepo := db.NewBookRepository(database)
	before, err := bookRepo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}

	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:       "Original Title",
			Description: "Filled",
		},
	}
	changed, err := svc.ApplyMergedToBook(context.Background(), id, result, BulkApplyPolicy{})
	if err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	if !changed {
		t.Fatal("changed = false, want true (description was blank)")
	}
	after, err := bookRepo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetByID(after): %v", err)
	}
	if after.CoverGeneration != before.CoverGeneration+1 {
		t.Errorf("CoverGeneration = %d, want %d (changed apply must also bump)",
			after.CoverGeneration, before.CoverGeneration+1)
	}
}

// TestApplyMergedToBook_ConfidentOverwriteRespectsFieldFloor ensures
// per-field confidence gates the overwrite: a field whose contributor
// scored below the floor falls back to blank-wins while a sibling
// above the floor overwrites.
func TestApplyMergedToBook_ConfidentOverwriteRespectsFieldFloor(t *testing.T) {
	t.Parallel()
	svc, database := newTestEnrichmentSvc(t)
	bookRepo := db.NewBookRepository(database)
	id, err := bookRepo.Create(context.Background(), &models.Book{
		Title:       "Curated",
		Description: "Curated description",
		Source:      "manual",
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	result := &metadata.EnrichmentResult{
		Merged: metadata.BookMetadata{
			Title:       "Authoritative",
			Description: "Replacement",
		},
		TopConfidence: 0.90,
		ContributingByField: map[string]float64{
			"title":       0.90, // above floor — overwrite OK
			"description": 0.50, // below floor — must NOT overwrite
		},
	}
	policy := BulkApplyPolicy{Floor: 0.85, Strategy: MergeStrategyConfidentOverwrite}
	if _, err := svc.ApplyMergedToBook(context.Background(), id, result, policy); err != nil {
		t.Fatalf("ApplyMergedToBook: %v", err)
	}
	got, _ := bookRepo.GetByID(context.Background(), id)
	if got.Title != "Authoritative" {
		t.Errorf("Title = %q, want Authoritative", got.Title)
	}
	if got.Description != "Curated description" {
		t.Errorf("Description = %q, want Curated description (sub-floor field must not overwrite)", got.Description)
	}
}

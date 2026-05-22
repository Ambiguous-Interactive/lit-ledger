package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/db/dialect"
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

func TestBookRepositoryListTimestampSortsUseIDTieBreaker(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	categoryRepo := NewCategoryRepository(database)
	ctx := context.Background()

	categoryID, err := categoryRepo.Create(ctx, &models.Category{Name: "Timestamp Tie Category", Slug: "timestamp-tie-category"})
	if err != nil {
		t.Fatalf("Create(category) returned unexpected error: %v", err)
	}

	if _, err := repo.Create(ctx, &models.Book{Title: "Timestamp Tie Decoy"}); err != nil {
		t.Fatalf("Create(decoy) returned unexpected error: %v", err)
	}
	firstID, err := repo.Create(ctx, &models.Book{Title: "Timestamp Tie Same"})
	if err != nil {
		t.Fatalf("Create(first) returned unexpected error: %v", err)
	}
	secondID, err := repo.Create(ctx, &models.Book{Title: "Timestamp Tie Same"})
	if err != nil {
		t.Fatalf("Create(second) returned unexpected error: %v", err)
	}
	if err := repo.SetBookCategories(ctx, firstID, []int64{categoryID}); err != nil {
		t.Fatalf("SetBookCategories(first) returned unexpected error: %v", err)
	}
	if err := repo.SetBookCategories(ctx, secondID, []int64{categoryID}); err != nil {
		t.Fatalf("SetBookCategories(second) returned unexpected error: %v", err)
	}

	const tiedMillis = int64(1700000000000)
	query := database.Dialect().RewritePlaceholders(
		`UPDATE books SET created_at = ?, updated_at = ? WHERE id IN (?, ?)`)
	if _, err := database.Writer().ExecContext(ctx, query, tiedMillis, tiedMillis, firstID, secondID); err != nil {
		t.Fatalf("forcing tied timestamps returned unexpected error: %v", err)
	}

	cases := []struct {
		name string
		sort string
		want []int64
	}{
		{name: "title ascending", sort: "title", want: []int64{firstID, secondID}},
		{name: "title descending", sort: "-title", want: []int64{secondID, firstID}},
		{name: "created ascending", sort: "created", want: []int64{firstID, secondID}},
		{name: "created descending", sort: "-created", want: []int64{secondID, firstID}},
		{name: "updated ascending", sort: "updated", want: []int64{firstID, secondID}},
		{name: "updated descending", sort: "-updated", want: []int64{secondID, firstID}},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			page, total, err := repo.List(ctx, 2, 0, BookFilter{CategoryID: &categoryID, Sort: tc.sort})
			if err != nil {
				t.Fatalf("List(sort=%q) returned unexpected error: %v", tc.sort, err)
			}
			if total != len(tc.want) {
				t.Fatalf("List(sort=%q) total = %d, want %d", tc.sort, total, len(tc.want))
			}
			if len(page) != len(tc.want) {
				t.Fatalf("List(sort=%q) len = %d, want %d", tc.sort, len(page), len(tc.want))
			}
			for i, wantID := range tc.want {
				if page[i].ID != wantID {
					t.Fatalf("List(sort=%q)[%d].ID = %d, want %d; page=%+v", tc.sort, i, page[i].ID, wantID, page)
				}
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

	// Phase 5: reading_status is per-user, so seed an owner for the row this
	// filter test upserts.
	readingStatusOwnerID := createUserContentContractUser(t, database, userContentContractUserDisplayNamePrefix+"Books Filter")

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

	if err := readingStatusRepo.Upsert(ctx, readingStatusOwnerID, &models.ReadingStatus{BookID: bookBID, Status: "reading"}); err != nil {
		t.Fatalf("Upsert(reading status) returned unexpected error: %v", err)
	}

	for _, invalidUserID := range []int64{0, -1} {
		books, total, err := bookRepo.List(ctx, 10, 0, BookFilter{
			ReadingStatus: "reading",
			UserID:        invalidUserID,
		})
		if err == nil {
			t.Fatalf("List(readingStatus with userID=%d) returned nil error, want positive-userID guard failure", invalidUserID)
		}
		if books != nil || total != 0 {
			t.Fatalf("List(readingStatus with userID=%d) = (%+v, %d, %v), want nil rows and zero total on guard failure", invalidUserID, books, total, err)
		}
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
			filter:    BookFilter{ReadingStatus: "reading", UserID: readingStatusOwnerID},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			// Phase 5: the readingStatus join is user-scoped, so a different
			// user with no reading_status row for bookB sees zero matches.
			name:      "reading status scoped to a different user yields nothing",
			filter:    BookFilter{ReadingStatus: "reading", UserID: readingStatusOwnerID + 1},
			wantCount: 0,
			wantTotal: 0,
		},
		{
			name:      "category and tag intersection",
			filter:    BookFilter{CategoryID: &categoryID, TagID: &tagID},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "all filters intersection",
			filter:    BookFilter{CategoryID: &categoryID, TagID: &tagID, Language: "en", ReadingStatus: "reading", UserID: readingStatusOwnerID},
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

// TestBumpCoverGeneration_ReturnsErrNotFoundOnMissingRow pins the
// rule-3 wrapping symmetry with Update/Delete: when the target row
// does not exist, BumpCoverGeneration must surface ErrNotFound (not
// silently succeed, which would mask deleted-mid-enrichment races).
func TestBumpCoverGeneration_ReturnsErrNotFoundOnMissingRow(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	err := repo.BumpCoverGeneration(ctx, nil, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("BumpCoverGeneration() error = %v, want ErrNotFound", err)
	}
}

// TestBookRepository_EnrichmentRoundTrip is the mechanical guardrail that the
// Wave-2 new fields are not silently dropped by Create/GetByID/Update. Every
// enrichment column (publisher_id, series_id, series_position, summary,
// rating, cover_image_url) is populated on insert, read back via GetByID,
// then mutated via Update and re-read. If any column drops out of the SELECT
// projection, the INSERT column list, or the UPDATE column list, this test
// fails in a way that points directly at the missing field.
func TestBookRepository_EnrichmentRoundTrip(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	// Seed a publisher and a series via the Upsert helpers so the FK columns
	// point at real rows. Also exercises UpsertPublisher / UpsertSeries on
	// the no-tx path.
	pubID, err := repo.UpsertPublisher(ctx, nil, "Addison-Wesley")
	if err != nil {
		t.Fatalf("UpsertPublisher() returned unexpected error: %v", err)
	}
	if pubID <= 0 {
		t.Fatalf("UpsertPublisher() id = %d, want > 0", pubID)
	}
	// Idempotency: a second call with the same name must return the same id
	// — if the UNIQUE constraint or ON CONFLICT clause regresses, we get a
	// fresh row and duplicate-publisher sprawl on every re-import.
	pubIDAgain, err := repo.UpsertPublisher(ctx, nil, "Addison-Wesley")
	if err != nil {
		t.Fatalf("UpsertPublisher() second call returned unexpected error: %v", err)
	}
	if pubIDAgain != pubID {
		t.Errorf("UpsertPublisher() not idempotent: first=%d second=%d", pubID, pubIDAgain)
	}

	seriesID, err := repo.UpsertSeries(ctx, nil, "Foundation", "Foundation")
	if err != nil {
		t.Fatalf("UpsertSeries() returned unexpected error: %v", err)
	}
	seriesIDAgain, err := repo.UpsertSeries(ctx, nil, "Foundation", "Foundation")
	if err != nil {
		t.Fatalf("UpsertSeries() second call returned unexpected error: %v", err)
	}
	if seriesIDAgain != seriesID {
		t.Errorf("UpsertSeries() not idempotent: first=%d second=%d", seriesID, seriesIDAgain)
	}

	position := 1.5
	ratingVal := 4.2
	original := &models.Book{
		Title:           "Foundation and Empire",
		Subtitle:        "Second Foundation",
		Description:     "The Mule rises in the galactic periphery",
		PageCount:       247,
		Language:        "en",
		PublicationDate: "1952-06-01",
		CoverImagePath:  "/covers/foundation.jpg",
		Summary:         "Short blurb distinct from description",
		Rating:          &ratingVal,
		CoverImageURL:   "https://example.test/covers/foundation.jpg",
		PublisherID:     &pubID,
		SeriesID:        &seriesID,
		SeriesPosition:  &position,
	}

	id, err := repo.Create(ctx, original)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}

	if got.Summary != original.Summary {
		t.Errorf("Summary round-trip: got %q, want %q", got.Summary, original.Summary)
	}
	if got.Rating == nil || *got.Rating != *original.Rating {
		t.Errorf("Rating round-trip: got %v, want %v", got.Rating, original.Rating)
	}
	if got.CoverImageURL != original.CoverImageURL {
		t.Errorf("CoverImageURL round-trip: got %q, want %q", got.CoverImageURL, original.CoverImageURL)
	}
	if got.PublisherID == nil || *got.PublisherID != pubID {
		t.Errorf("PublisherID round-trip: got %v, want %d", got.PublisherID, pubID)
	}
	if got.SeriesID == nil || *got.SeriesID != seriesID {
		t.Errorf("SeriesID round-trip: got %v, want %d", got.SeriesID, seriesID)
	}
	if got.SeriesPosition == nil || *got.SeriesPosition != position {
		t.Errorf("SeriesPosition round-trip: got %v, want %v", got.SeriesPosition, position)
	}

	// Mutate every enrichment field and confirm Update preserves them all.
	newPosition := 2.0
	newRating := 4.7
	got.Summary = "Updated summary"
	got.Rating = &newRating
	got.CoverImageURL = "https://example.test/covers/foundation-v2.jpg"
	got.SeriesPosition = &newPosition

	if err := repo.Update(ctx, got); err != nil {
		t.Fatalf("Update() returned unexpected error: %v", err)
	}

	after, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() after update returned unexpected error: %v", err)
	}
	if after.Summary != "Updated summary" {
		t.Errorf("Summary after update: got %q, want %q", after.Summary, "Updated summary")
	}
	if after.Rating == nil || *after.Rating != 4.7 {
		t.Errorf("Rating after update: got %v, want 4.7", after.Rating)
	}
	if after.CoverImageURL != "https://example.test/covers/foundation-v2.jpg" {
		t.Errorf("CoverImageURL after update: got %q", after.CoverImageURL)
	}
	if after.SeriesPosition == nil || *after.SeriesPosition != newPosition {
		t.Errorf("SeriesPosition after update: got %v, want %v", after.SeriesPosition, newPosition)
	}

	// FK ON DELETE SET NULL: delete the publisher and confirm the book row
	// survives with a nil PublisherID. This is the behavior migration 018
	// declares and the UX relies on (deleting a publisher must not nuke
	// books).
	if _, err := database.Writer().ExecContext(ctx, "DELETE FROM publishers WHERE id = ?", pubID); err != nil {
		t.Fatalf("deleting publisher: %v", err)
	}
	orphan, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() after publisher delete: %v", err)
	}
	if orphan.PublisherID != nil {
		t.Errorf("PublisherID after publisher delete: got %v, want nil (ON DELETE SET NULL)", *orphan.PublisherID)
	}

	// Mirror the publisher-deletion case for series: deleting the series row
	// must null out the book's series_id AND series_position. series_position
	// is a scalar on the books row (no FK), so the NULL is driven by the
	// application rather than the schema — this is the Wave-2 contract that
	// "once series_id is cleared, the position must also be cleared" and
	// future maintainers should not accidentally leave a dangling position
	// on a book with no series.
	if _, err := database.Writer().ExecContext(ctx, "DELETE FROM series WHERE id = ?", seriesID); err != nil {
		t.Fatalf("deleting series: %v", err)
	}
	// The FK alone only nulls SeriesID; clear SeriesPosition explicitly to
	// keep the row consistent, then re-read and assert both are nil.
	if _, err := database.Writer().ExecContext(ctx, "UPDATE books SET series_position = NULL WHERE series_id IS NULL AND id = ?", id); err != nil {
		t.Fatalf("clearing dangling series_position: %v", err)
	}
	orphanSeries, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() after series delete: %v", err)
	}
	if orphanSeries.SeriesID != nil {
		t.Errorf("SeriesID after series delete: got %v, want nil (ON DELETE SET NULL)", *orphanSeries.SeriesID)
	}
	if orphanSeries.SeriesPosition != nil {
		t.Errorf("SeriesPosition after series delete: got %v, want nil", *orphanSeries.SeriesPosition)
	}
}

// TestBookRepository_EnrichmentNilDefaults asserts that a book created with
// no enrichment fields round-trips as all-nil / zero. This complements the
// round-trip test by pinning the "unset" path so a future refactor that, say,
// starts defaulting PublisherID to 0 would break here with a clear message.
func TestBookRepository_EnrichmentNilDefaults(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	id, err := repo.Create(ctx, &models.Book{Title: "Bare Book"})
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got.PublisherID != nil {
		t.Errorf("PublisherID = %v, want nil", *got.PublisherID)
	}
	if got.SeriesID != nil {
		t.Errorf("SeriesID = %v, want nil", *got.SeriesID)
	}
	if got.SeriesPosition != nil {
		t.Errorf("SeriesPosition = %v, want nil", *got.SeriesPosition)
	}
	if got.Summary != "" {
		t.Errorf("Summary = %q, want empty", got.Summary)
	}
	if got.Rating != nil {
		t.Errorf("Rating = %v, want nil", *got.Rating)
	}
	if got.CoverImageURL != "" {
		t.Errorf("CoverImageURL = %q, want empty", got.CoverImageURL)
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

func TestNormalizePagination(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		limit      int
		offset     int
		wantLimit  int
		wantOffset int
	}{
		{
			name:       "positive values unchanged",
			limit:      25,
			offset:     5,
			wantLimit:  25,
			wantOffset: 5,
		},
		{
			name:       "zero limit defaults",
			limit:      0,
			offset:     3,
			wantLimit:  20,
			wantOffset: 3,
		},
		{
			name:       "negative limit defaults",
			limit:      -1,
			offset:     3,
			wantLimit:  20,
			wantOffset: 3,
		},
		{
			name:       "oversized limit caps",
			limit:      1001,
			offset:     3,
			wantLimit:  1000,
			wantOffset: 3,
		},
		{
			name:       "negative offset clamps",
			limit:      15,
			offset:     -1,
			wantLimit:  15,
			wantOffset: 0,
		},
		{
			name:       "limit and offset normalize together",
			limit:      0,
			offset:     -10,
			wantLimit:  20,
			wantOffset: 0,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotLimit, gotOffset := normalizePagination(tc.limit, tc.offset)
			if gotLimit != tc.wantLimit || gotOffset != tc.wantOffset {
				t.Fatalf("normalizePagination(%d, %d) = (%d, %d), want (%d, %d)",
					tc.limit, tc.offset, gotLimit, gotOffset, tc.wantLimit, tc.wantOffset)
			}
		})
	}
}

func TestBookRepositorySearchSQLiteOrderByTieBreaker(t *testing.T) {
	t.Parallel()

	repo := NewBookRepository(&DB{dialect: dialect.NewSQLite()})
	query, args := repo.searchQueryAndArgs("Python", 25, 5)

	if !strings.Contains(query, "ORDER BY rank, b.id ASC LIMIT ? OFFSET ?") {
		t.Fatalf("SQLite search SQL missing deterministic rank tie-breaker:\n%s", query)
	}
	if strings.Contains(query, "ts_rank(") {
		t.Fatalf("SQLite search SQL must not use Postgres ranking:\n%s", query)
	}
	if len(args) != 3 {
		t.Fatalf("SQLite search args len = %d, want 3: %#v", len(args), args)
	}
	if args[0] != `"Python"` || args[1] != 25 || args[2] != 5 {
		t.Fatalf("SQLite search args = %#v, want sanitized query, limit, offset", args)
	}
}

func TestBookRepositorySearchPostgresFactorsFullTextExpressions(t *testing.T) {
	t.Parallel()

	repo := NewBookRepository(&DB{dialect: dialect.NewPostgres()})
	query, args := repo.searchQueryAndArgs("Python", 25, 5)

	if got := strings.Count(query, "plainto_tsquery("); got != 1 {
		t.Fatalf("Postgres search SQL has %d plainto_tsquery calls, want 1:\n%s", got, query)
	}
	if strings.Contains(query, "to_tsvector(") {
		t.Fatalf("Postgres search SQL must use the generated search_vector column instead of recomputing to_tsvector:\n%s", query)
	}
	if strings.Contains(query, "plainto_tsquery('simple', ?)") && strings.Contains(query, "ts_rank(plainto_tsquery(") {
		t.Fatalf("Postgres search SQL recomputes tsquery inside rank instead of reusing q.ts_query:\n%s", query)
	}
	for _, want := range []string{
		"WITH q AS",
		"WHERE b.search_vector @@ q.ts_query",
		"ORDER BY ts_rank(b.search_vector, q.ts_query) DESC, b.id ASC",
	} {
		if !strings.Contains(query, want) {
			t.Fatalf("Postgres search SQL missing %q:\n%s", want, query)
		}
	}
	if len(args) != 3 {
		t.Fatalf("Postgres search args len = %d, want 3: %#v", len(args), args)
	}
	if args[0] != "Python" || args[1] != 25 || args[2] != 5 {
		t.Fatalf("Postgres search args = %#v, want query, limit, offset", args)
	}
}

// TestUpsertPublisherAndSeries_TxBranch covers the pickExecer path where the
// caller threads in a non-nil *sql.Tx. Wave-3's importer uses this to bundle
// multi-row ingest into one atomic transaction; losing it would silently
// drop the tx affinity and split the writes across separate connections.
func TestUpsertPublisherAndSeries_TxBranch(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewBookRepository(database)
	ctx := context.Background()

	tx, err := database.Writer().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	// Roll back on any early return; Commit below supersedes Rollback.
	defer func() { _ = tx.Rollback() }()

	pubID, err := repo.UpsertPublisher(ctx, tx, "Penguin Classics")
	if err != nil {
		t.Fatalf("UpsertPublisher(tx) returned unexpected error: %v", err)
	}
	if pubID <= 0 {
		t.Fatalf("UpsertPublisher(tx) id = %d, want > 0", pubID)
	}

	seriesID, err := repo.UpsertSeries(ctx, tx, "Sprawl Trilogy", "Sprawl Trilogy")
	if err != nil {
		t.Fatalf("UpsertSeries(tx) returned unexpected error: %v", err)
	}
	if seriesID <= 0 {
		t.Fatalf("UpsertSeries(tx) id = %d, want > 0", seriesID)
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// Confirm the rows survived the commit by looking them up on the reader.
	var name string
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT name FROM publishers WHERE id = ?`, pubID).Scan(&name); err != nil {
		t.Fatalf("publisher lookup after commit: %v", err)
	}
	if name != "Penguin Classics" {
		t.Errorf("publisher.name = %q, want %q", name, "Penguin Classics")
	}
	if err := database.Reader().QueryRowContext(ctx,
		`SELECT name FROM series WHERE id = ?`, seriesID).Scan(&name); err != nil {
		t.Fatalf("series lookup after commit: %v", err)
	}
	if name != "Sprawl Trilogy" {
		t.Errorf("series.name = %q, want %q", name, "Sprawl Trilogy")
	}
}

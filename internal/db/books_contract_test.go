package db

import (
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	bookContractSlug         = "book"
	bookContractTitlePrefix  = "Contract Book "
	bookContractTitlePattern = bookContractTitlePrefix + "%"
	bookContractDecoyTitle   = "Seed Decoy Book Repository Book"

	// Phase 5: owner for the per-user reading_status row the book contract
	// upserts. Shares userContentContractUserDisplayNamePrefix so the cleanup
	// can wipe it via a `display_name LIKE` pattern.
	bookContractReadingStatusUserDisplayName = userContentContractUserDisplayNamePrefix + "Book Contract"
	bookContractVisibilityUserPrefix         = userContentContractUserDisplayNamePrefix + "Book Visibility "
)

func TestBookRepositoryContract(t *testing.T) {
	runRepositoryContract(t, bookContractSlug, func(t *testing.T, database *DB) {
		cleanBookContractTables(t, database)
		t.Cleanup(func() {
			cleanBookContractTables(t, database)
		})
		runBookRepositoryContract(t, database)
	})
}

func cleanBookContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, bookContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM reading_status
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{bookContractTitlePattern, bookContractDecoyTitle},
		},
		{
			query: `DELETE FROM book_authors
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{bookContractTitlePattern, bookContractDecoyTitle},
		},
		{
			query: `DELETE FROM book_categories
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{bookContractTitlePattern, bookContractDecoyTitle},
		},
		{
			query: `DELETE FROM book_tags
				WHERE book_id IN (SELECT id FROM books WHERE title LIKE ? OR title = ?)`,
			args: []any{bookContractTitlePattern, bookContractDecoyTitle},
		},
		{
			query: "DELETE FROM books WHERE title LIKE ? OR title = ?",
			args:  []any{bookContractTitlePattern, bookContractDecoyTitle},
		},
		{
			query: "DELETE FROM libraries WHERE name LIKE ?",
			args:  []any{bookContractTitlePattern},
		},
		{
			query: "DELETE FROM publishers WHERE name LIKE ?",
			args:  []any{bookContractTitlePattern},
		},
		{
			query: "DELETE FROM series WHERE name LIKE ?",
			args:  []any{bookContractTitlePattern},
		},
		{
			query: "DELETE FROM authors WHERE name LIKE ?",
			args:  []any{bookContractTitlePattern},
		},
		{
			query: "DELETE FROM tags WHERE name LIKE ?",
			args:  []any{bookContractTitlePattern},
		},
		{
			query: "DELETE FROM categories WHERE slug LIKE ?",
			args:  []any{"contract-book-%"},
		},
		{
			query: "DELETE FROM users WHERE display_name = ? OR display_name LIKE ?",
			args:  []any{bookContractReadingStatusUserDisplayName, bookContractVisibilityUserPrefix + "%"},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; values are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning book contract table with %q: %v", query, err)
		}
	}
}

func runBookRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	books := NewBookRepository(database)
	authors := NewAuthorRepository(database)
	categories := NewCategoryRepository(database)
	tags := NewTagRepository(database)
	readingStatus := NewReadingStatusRepository(database)
	libraries := NewLibraryRepository(database)
	memberships := NewLibraryMembershipRepository(database)
	// Phase 5: reading_status is per-user, so seed an owner for the row this
	// book contract upserts to exercise the BookFilter.ReadingStatus join.
	readingStatusOwnerID := createUserContentContractUser(t, database, bookContractReadingStatusUserDisplayName)

	assertBookNotFound(t, books, -1)
	if got, err := books.FindByWorkKey(ctx, ""); !errors.Is(err, ErrNotFound) || got != nil {
		t.Fatalf("FindByWorkKey(empty) = (%+v, %v), want nil ErrNotFound", got, err)
	}

	if _, err := books.Create(ctx, &models.Book{
		Title:     bookContractDecoyTitle,
		Source:    "json",
		MediaType: models.MediaTypeDigital,
	}); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	contractLibrary := &models.Library{Name: bookContractTitlePrefix + "Library"}
	if _, err := libraries.Create(ctx, contractLibrary); err != nil {
		t.Fatalf("Create(contract library) returned error: %v", err)
	}
	visibleUserID := createUserContentContractUser(t, database, bookContractVisibilityUserPrefix+"Active")
	revokedUserID := createUserContentContractUser(t, database, bookContractVisibilityUserPrefix+"Revoked")
	noMemberUserID := createUserContentContractUser(t, database, bookContractVisibilityUserPrefix+"No Member")
	if err := memberships.Upsert(ctx, &models.LibraryMembership{
		LibraryID: contractLibrary.ID,
		UserID:    visibleUserID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("Upsert(visible user membership) returned error: %v", err)
	}
	if err := memberships.Upsert(ctx, &models.LibraryMembership{
		LibraryID: contractLibrary.ID,
		UserID:    revokedUserID,
		Role:      models.InvitationRoleRevoked,
	}); err != nil {
		t.Fatalf("Upsert(revoked user membership) returned error: %v", err)
	}

	baselineTotal, err := books.CountTotal(ctx)
	if err != nil {
		t.Fatalf("CountTotal(baseline) returned error: %v", err)
	}
	sourceBaseline, err := books.CountBySource(ctx)
	if err != nil {
		t.Fatalf("CountBySource(baseline) returned error: %v", err)
	}
	mediaBaseline, err := books.CountByMediaType(ctx)
	if err != nil {
		t.Fatalf("CountByMediaType(baseline) returned error: %v", err)
	}

	categoryID, err := categories.Create(ctx, &models.Category{Name: bookContractTitlePrefix + "Category", Slug: "contract-book-category"})
	if err != nil {
		t.Fatalf("Create(category) returned error: %v", err)
	}
	tagAID, err := tags.Create(ctx, &models.Tag{Name: bookContractTitlePrefix + "Tag A", Color: "#336699"})
	if err != nil {
		t.Fatalf("Create(tag A) returned error: %v", err)
	}
	tagBID, err := tags.Create(ctx, &models.Tag{Name: bookContractTitlePrefix + "Tag B"})
	if err != nil {
		t.Fatalf("Create(tag B) returned error: %v", err)
	}
	authorAID, err := authors.Create(ctx, &models.Author{Name: bookContractTitlePrefix + "Author A"})
	if err != nil {
		t.Fatalf("Create(author A) returned error: %v", err)
	}
	authorBID, err := authors.Create(ctx, &models.Author{Name: bookContractTitlePrefix + "Author B"})
	if err != nil {
		t.Fatalf("Create(author B) returned error: %v", err)
	}

	publisherID, seriesID := assertBookContractPublisherAndSeries(t, database)
	txBookID := assertBookContractTxBranch(t, database)

	position := 1.5
	rating := 4.25
	alpha := &models.Book{
		LibraryID:       contractLibrary.ID,
		Title:           bookContractTitlePrefix + "alpha",
		Subtitle:        "Portable create subtitle",
		Description:     "zephyrterm unique alpha search body",
		PageCount:       321,
		Language:        "EN",
		PublicationDate: "2026-01-02",
		CoverImagePath:  "/covers/contract-alpha.jpg",
		Summary:         "Portable summary",
		Rating:          &rating,
		CoverImageURL:   "https://example.test/contract-alpha.jpg",
		PublisherID:     &publisherID,
		SeriesID:        &seriesID,
		SeriesPosition:  &position,
		Source:          "manual",
		MediaType:       models.MediaTypePhysical,
		CreatedAt:       models.FromUnixMilli(110_000),
	}
	alphaID, err := books.Create(ctx, alpha)
	if err != nil {
		t.Fatalf("Create(alpha) returned error: %v", err)
	}
	if alpha.ID != alphaID || alphaID <= 0 {
		t.Fatalf("Create(alpha) assigned ID %d / returned %d, want matching positive IDs", alpha.ID, alphaID)
	}

	betaID, err := books.Create(ctx, &models.Book{
		LibraryID:   contractLibrary.ID,
		Title:       bookContractTitlePrefix + "Bravo",
		Description: "portable beta branch",
		Language:    "en",
		Source:      "librarything",
		MediaType:   models.MediaTypeDigital,
		CreatedAt:   models.FromUnixMilli(130_000),
	})
	if err != nil {
		t.Fatalf("Create(beta) returned error: %v", err)
	}
	gammaID, err := books.Create(ctx, &models.Book{
		LibraryID:   contractLibrary.ID,
		Title:       bookContractTitlePrefix + "charlie",
		Description: "zephyrterm unique gamma search body",
		Language:    "fr",
		CreatedAt:   models.FromUnixMilli(210_000),
	})
	if err != nil {
		t.Fatalf("Create(gamma) returned error: %v", err)
	}

	gotAlpha, err := books.GetByID(ctx, alphaID)
	if err != nil {
		t.Fatalf("GetByID(alpha) returned error: %v", err)
	}
	assertBookContractFields(t, gotAlpha, alpha)

	if err := books.SetBookRelationships(ctx, alphaID, []int64{authorBID, authorAID}, []int64{categoryID}, []int64{tagBID, tagAID}); err != nil {
		t.Fatalf("SetBookRelationships(alpha) returned error: %v", err)
	}
	assertBookAuthorIDs(t, books, alphaID, []int64{authorAID, authorBID})
	assertBookCategoryIDs(t, books, alphaID, []int64{categoryID})
	assertBookTagIDs(t, books, alphaID, []int64{tagAID, tagBID})

	t.Run("relationship replacement rolls back on invalid links", func(t *testing.T) {
		for _, links := range []struct {
			name                      string
			authors, categories, tags []int64
		}{
			{name: "missing author", authors: []int64{-1}},
			{name: "missing category", authors: []int64{authorAID}, categories: []int64{-1}},
			{name: "missing tag", authors: []int64{authorAID}, tags: []int64{-1}},
		} {
			t.Run(links.name, func(t *testing.T) {
				if err := books.SetBookRelationships(ctx, alphaID, links.authors, links.categories, links.tags); err == nil {
					t.Fatal("relationship replacement accepted a missing link")
				}
				assertBookAuthorIDs(t, books, alphaID, []int64{authorAID, authorBID})
				assertBookCategoryIDs(t, books, alphaID, []int64{categoryID})
				assertBookTagIDs(t, books, alphaID, []int64{tagAID, tagBID})
			})
		}
	})

	if err := books.SetBookAuthors(ctx, betaID, []int64{authorAID}); err != nil {
		t.Fatalf("SetBookAuthors(beta) returned error: %v", err)
	}
	if err := books.SetBookCategories(ctx, betaID, []int64{categoryID}); err != nil {
		t.Fatalf("SetBookCategories(beta) returned error: %v", err)
	}
	if err := books.SetBookTags(ctx, betaID, []int64{tagAID}); err != nil {
		t.Fatalf("SetBookTags(beta) returned error: %v", err)
	}
	if err := books.SetBookCategories(ctx, gammaID, []int64{categoryID}); err != nil {
		t.Fatalf("SetBookCategories(gamma) returned error: %v", err)
	}
	if got, err := books.GetBookAuthorsByBookIDs(ctx, nil); err != nil {
		t.Fatalf("GetBookAuthorsByBookIDs(nil) returned error: %v", err)
	} else if got == nil || len(got) != 0 {
		t.Fatalf("GetBookAuthorsByBookIDs(nil) = %+v, want non-nil empty map", got)
	}
	if got, err := books.GetBookCategoriesByBookIDs(ctx, nil); err != nil {
		t.Fatalf("GetBookCategoriesByBookIDs(nil) returned error: %v", err)
	} else if got == nil || len(got) != 0 {
		t.Fatalf("GetBookCategoriesByBookIDs(nil) = %+v, want non-nil empty map", got)
	}
	if got, err := books.GetBookTagsByBookIDs(ctx, nil); err != nil {
		t.Fatalf("GetBookTagsByBookIDs(nil) returned error: %v", err)
	} else if got == nil || len(got) != 0 {
		t.Fatalf("GetBookTagsByBookIDs(nil) = %+v, want non-nil empty map", got)
	}
	batchBookIDs := []int64{gammaID, alphaID, betaID, alphaID, -1}
	authorsByBook, err := books.GetBookAuthorsByBookIDs(ctx, batchBookIDs)
	if err != nil {
		t.Fatalf("GetBookAuthorsByBookIDs(unsorted with duplicate and missing) returned error: %v", err)
	}
	assertBookAuthorIDMap(t, authorsByBook, alphaID, []int64{authorAID, authorBID})
	assertBookAuthorIDMap(t, authorsByBook, betaID, []int64{authorAID})
	assertBookAuthorIDMap(t, authorsByBook, gammaID, nil)
	assertBookAuthorIDMap(t, authorsByBook, -1, nil)
	categoriesByBook, err := books.GetBookCategoriesByBookIDs(ctx, batchBookIDs)
	if err != nil {
		t.Fatalf("GetBookCategoriesByBookIDs(unsorted with duplicate and missing) returned error: %v", err)
	}
	assertBookIDMap(t, categoriesByBook, alphaID, []int64{categoryID})
	assertBookIDMap(t, categoriesByBook, betaID, []int64{categoryID})
	assertBookIDMap(t, categoriesByBook, gammaID, []int64{categoryID})
	assertBookIDMap(t, categoriesByBook, -1, nil)
	tagsByBook, err := books.GetBookTagsByBookIDs(ctx, batchBookIDs)
	if err != nil {
		t.Fatalf("GetBookTagsByBookIDs(unsorted with duplicate and missing) returned error: %v", err)
	}
	assertBookIDMap(t, tagsByBook, alphaID, []int64{tagAID, tagBID})
	assertBookIDMap(t, tagsByBook, betaID, []int64{tagAID})
	assertBookIDMap(t, tagsByBook, gammaID, nil)
	assertBookIDMap(t, tagsByBook, -1, nil)
	if err := readingStatus.Upsert(ctx, readingStatusOwnerID, &models.ReadingStatus{BookID: betaID, Status: "reading"}); err != nil {
		t.Fatalf("ReadingStatus.Upsert(beta) returned error: %v", err)
	}

	assertBookContractList(t, books, readingStatusOwnerID, categoryID, tagAID, tagBID, alphaID, betaID, gammaID)

	betaPreserveSource, err := books.GetByID(ctx, betaID)
	if err != nil {
		t.Fatalf("GetByID(beta before unset-Source update) returned error: %v", err)
	}
	betaPreserveSource.Source = ""
	betaPreserveSource.MediaType = ""
	if err := books.Update(ctx, betaPreserveSource); err != nil {
		t.Fatalf("Update(beta with unset Source/MediaType) returned error: %v", err)
	}
	if betaPreserveSource.Source != "librarything" {
		t.Fatalf("Update(beta with unset Source) model Source = %q, want preserved librarything", betaPreserveSource.Source)
	}
	if betaPreserveSource.MediaType != models.MediaTypeDigital {
		t.Fatalf("Update(beta with unset MediaType) model MediaType = %q, want preserved %q", betaPreserveSource.MediaType, models.MediaTypeDigital)
	}
	gotBetaPreservedSource, err := books.GetByID(ctx, betaID)
	if err != nil {
		t.Fatalf("GetByID(beta after unset-Source/MediaType update) returned error: %v", err)
	}
	if gotBetaPreservedSource.Source != "librarything" {
		t.Fatalf("Update(beta with unset Source) persisted Source = %q, want preserved librarything", gotBetaPreservedSource.Source)
	}
	if gotBetaPreservedSource.MediaType != models.MediaTypeDigital {
		t.Fatalf("Update(beta with unset MediaType) persisted MediaType = %q, want preserved %q", gotBetaPreservedSource.MediaType, models.MediaTypeDigital)
	}

	alpha.Title = bookContractTitlePrefix + "Alpha Updated"
	alpha.Subtitle = "Updated subtitle"
	alpha.PageCount = 654
	alpha.Language = "de"
	alpha.CoverGeneration = gotAlpha.CoverGeneration
	if err := books.Update(ctx, alpha); err != nil {
		t.Fatalf("Update(alpha) returned error: %v", err)
	}
	updatedAlpha, err := books.GetByID(ctx, alphaID)
	if err != nil {
		t.Fatalf("GetByID(updated alpha) returned error: %v", err)
	}
	assertBookContractFields(t, updatedAlpha, alpha)

	preserveLibraryUpdate := *updatedAlpha
	preserveLibraryUpdate.LibraryID = 0
	if err := books.Update(ctx, &preserveLibraryUpdate); err != nil {
		t.Fatalf("Update(alpha with unset LibraryID) returned error: %v", err)
	}
	if preserveLibraryUpdate.LibraryID != contractLibrary.ID {
		t.Fatalf("Update(alpha with unset LibraryID) model LibraryID = %d, want preserved %d", preserveLibraryUpdate.LibraryID, contractLibrary.ID)
	}
	preservedAlpha, err := books.GetByID(ctx, alphaID)
	if err != nil {
		t.Fatalf("GetByID(alpha after unset-LibraryID update) returned error: %v", err)
	}
	if preservedAlpha.LibraryID != contractLibrary.ID {
		t.Fatalf("Update(alpha with unset LibraryID) persisted LibraryID = %d, want preserved %d", preservedAlpha.LibraryID, contractLibrary.ID)
	}

	missing := *alpha
	missing.ID = -1
	if err := books.Update(ctx, &missing); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrNotFound", err)
	}

	if err := books.BumpCoverGeneration(ctx, nil, alphaID); err != nil {
		t.Fatalf("BumpCoverGeneration(alpha) returned error: %v", err)
	}
	bumped, err := books.GetByID(ctx, alphaID)
	if err != nil {
		t.Fatalf("GetByID(bumped alpha) returned error: %v", err)
	}
	if bumped.CoverGeneration != updatedAlpha.CoverGeneration+1 {
		t.Fatalf("CoverGeneration after bump = %d, want %d", bumped.CoverGeneration, updatedAlpha.CoverGeneration+1)
	}

	if err := books.SetWorkKey(ctx, alphaID, "contract-book-work-key-alpha"); err != nil {
		t.Fatalf("SetWorkKey(alpha) returned error: %v", err)
	}
	if err := books.StampWorkKeyIfUnset(ctx, alphaID, "contract-book-work-key-other"); err != nil {
		t.Fatalf("StampWorkKeyIfUnset(alpha) returned error: %v", err)
	}
	defaultLibraryPeerID, err := books.Create(ctx, &models.Book{
		Title:     bookContractTitlePrefix + "Default Library Peer",
		Source:    "manual",
		MediaType: models.MediaTypePhysical,
	})
	if err != nil {
		t.Fatalf("Create(default library peer) returned error: %v", err)
	}
	if err := books.StampWorkKeyIfUnset(ctx, defaultLibraryPeerID, "contract-book-work-key-alpha"); err != nil {
		t.Fatalf("StampWorkKeyIfUnset(default library peer) returned error: %v", err)
	}
	byWorkKey, err := books.FindByWorkKey(ctx, "contract-book-work-key-alpha")
	if err != nil {
		t.Fatalf("FindByWorkKey(alpha) returned error: %v", err)
	}
	if byWorkKey.ID != alphaID {
		t.Fatalf("FindByWorkKey(alpha) id = %d, want %d", byWorkKey.ID, alphaID)
	}
	byWorkKeyInLibrary, err := books.FindByWorkKeyInLibrary(ctx, contractLibrary.ID, "contract-book-work-key-alpha")
	if err != nil {
		t.Fatalf("FindByWorkKeyInLibrary(alpha) returned error: %v", err)
	}
	if byWorkKeyInLibrary.ID != alphaID {
		t.Fatalf("FindByWorkKeyInLibrary(alpha) id = %d, want %d", byWorkKeyInLibrary.ID, alphaID)
	}
	byWorkKeyInDefaultLibrary, err := books.FindByWorkKeyInLibrary(ctx, models.DefaultLibraryID, "contract-book-work-key-alpha")
	if err != nil {
		t.Fatalf("FindByWorkKeyInLibrary(default peer) returned error: %v", err)
	}
	if byWorkKeyInDefaultLibrary.ID != defaultLibraryPeerID {
		t.Fatalf("FindByWorkKeyInLibrary(default peer) id = %d, want %d", byWorkKeyInDefaultLibrary.ID, defaultLibraryPeerID)
	}
	legacyDefaultBookID := insertLegacyZeroLibraryBookForContract(t, database, bookContractTitlePrefix+"Legacy Default Work Key")
	if err := books.SetWorkKey(ctx, legacyDefaultBookID, "contract-book-work-key-legacy-default"); err != nil {
		t.Fatalf("SetWorkKey(legacy default) returned error: %v", err)
	}
	byLegacyWorkKey, err := books.FindByWorkKeyInLibrary(ctx, models.DefaultLibraryID, "contract-book-work-key-legacy-default")
	if err != nil {
		t.Fatalf("FindByWorkKeyInLibrary(legacy default) returned error: %v", err)
	}
	if byLegacyWorkKey.ID != legacyDefaultBookID {
		t.Fatalf("FindByWorkKeyInLibrary(legacy default) id = %d, want %d", byLegacyWorkKey.ID, legacyDefaultBookID)
	}
	if byLegacyWorkKey.LibraryID != models.DefaultLibraryID {
		t.Fatalf("FindByWorkKeyInLibrary(legacy default) LibraryID = %d, want normalized default %d", byLegacyWorkKey.LibraryID, models.DefaultLibraryID)
	}
	legacyDefaultUpdate := &models.Book{
		ID:    legacyDefaultBookID,
		Title: bookContractTitlePrefix + "Legacy Default Work Key Updated",
	}
	if err := books.Update(ctx, legacyDefaultUpdate); err != nil {
		t.Fatalf("Update(legacy default with unset LibraryID) returned error: %v", err)
	}
	if legacyDefaultUpdate.LibraryID != models.DefaultLibraryID {
		t.Fatalf("Update(legacy default with unset LibraryID) model LibraryID = %d, want normalized default %d", legacyDefaultUpdate.LibraryID, models.DefaultLibraryID)
	}
	if _, err := books.FindByWorkKey(ctx, "contract-book-work-key-missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FindByWorkKey(missing) error = %v, want ErrNotFound", err)
	}
	insertBookContractIdentifier(t, database, betaID, "isbn13", "9780306406157")
	byISBN, err := books.FindByISBN(ctx, "978-0-306-40615-7")
	if err != nil {
		t.Fatalf("FindByISBN(beta) returned error: %v", err)
	}
	if byISBN.ID != betaID {
		t.Fatalf("FindByISBN(beta) id = %d, want %d", byISBN.ID, betaID)
	}
	byISBNInLibrary, err := books.FindByISBNInLibrary(ctx, contractLibrary.ID, "978-0-306-40615-7")
	if err != nil {
		t.Fatalf("FindByISBNInLibrary(beta) returned error: %v", err)
	}
	if byISBNInLibrary.ID != betaID {
		t.Fatalf("FindByISBNInLibrary(beta) id = %d, want %d", byISBNInLibrary.ID, betaID)
	}
	if _, err := books.FindByISBN(ctx, "not an isbn"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FindByISBN(invalid) error = %v, want ErrNotFound", err)
	}
	byTitleAuthor, err := books.FindByTitleAndAuthor(ctx, "contract book alpha updated", bookContractTitlePrefix+"Author A")
	if err != nil {
		t.Fatalf("FindByTitleAndAuthor(alpha/author A) returned error: %v", err)
	}
	if byTitleAuthor.ID != alphaID {
		t.Fatalf("FindByTitleAndAuthor(alpha/author A) id = %d, want %d", byTitleAuthor.ID, alphaID)
	}
	byTitleAuthorInLibrary, err := books.FindByTitleAndAuthorInLibrary(ctx, contractLibrary.ID, "contract book alpha updated", bookContractTitlePrefix+"Author A")
	if err != nil {
		t.Fatalf("FindByTitleAndAuthorInLibrary(alpha/author A) returned error: %v", err)
	}
	if byTitleAuthorInLibrary.ID != alphaID {
		t.Fatalf("FindByTitleAndAuthorInLibrary(alpha/author A) id = %d, want %d", byTitleAuthorInLibrary.ID, alphaID)
	}
	if _, err := books.FindByTitleAndAuthor(ctx, "contract book alpha updated", "missing author"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FindByTitleAndAuthor(missing author) error = %v, want ErrNotFound", err)
	}
	byFuzzyTitleAuthor, err := books.FindByFuzzyTitleAndAuthor(ctx, "contract book alfa updated", bookContractTitlePrefix+"Author A")
	if err != nil {
		t.Fatalf("FindByFuzzyTitleAndAuthor(alpha typo/author A) returned error: %v", err)
	}
	if byFuzzyTitleAuthor.ID != alphaID {
		t.Fatalf("FindByFuzzyTitleAndAuthor(alpha typo/author A) id = %d, want %d", byFuzzyTitleAuthor.ID, alphaID)
	}
	byFuzzyTitleAuthorInLibrary, err := books.FindByFuzzyTitleAndAuthorInLibrary(ctx, contractLibrary.ID, "contract book alfa updated", bookContractTitlePrefix+"Author A")
	if err != nil {
		t.Fatalf("FindByFuzzyTitleAndAuthorInLibrary(alpha typo/author A) returned error: %v", err)
	}
	if byFuzzyTitleAuthorInLibrary.ID != alphaID {
		t.Fatalf("FindByFuzzyTitleAndAuthorInLibrary(alpha typo/author A) id = %d, want %d", byFuzzyTitleAuthorInLibrary.ID, alphaID)
	}
	if _, err := books.FindByFuzzyTitleAndAuthor(ctx, "contract book alpha updated", "missing author"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("FindByFuzzyTitleAndAuthor(missing author) error = %v, want ErrNotFound", err)
	}

	searchResults, err := books.Search(ctx, "zephyrterm", 10, 0)
	if err != nil {
		t.Fatalf("Search(zephyrterm) returned error: %v", err)
	}
	assertBookSearchIDs(t, searchResults, []int64{alphaID, gammaID})
	librarySearchResults, err := books.SearchInLibrary(ctx, contractLibrary.ID, "zephyrterm", 10, 0)
	if err != nil {
		t.Fatalf("SearchInLibrary(zephyrterm) returned error: %v", err)
	}
	assertBookSearchIDs(t, librarySearchResults, []int64{alphaID, gammaID})
	searchWithDefaultPagination, err := books.Search(ctx, "zephyrterm", -1, -1)
	if err != nil {
		t.Fatalf("Search(zephyrterm, negative pagination) returned error: %v", err)
	}
	assertBookSearchIDs(t, searchWithDefaultPagination, []int64{alphaID, gammaID})
	searchWithCappedLimit, err := books.Search(ctx, "zephyrterm", 5000, 0)
	if err != nil {
		t.Fatalf("Search(zephyrterm, capped limit) returned error: %v", err)
	}
	assertBookSearchIDs(t, searchWithCappedLimit, []int64{alphaID, gammaID})
	searchFirstTwo, err := books.Search(ctx, "zephyrterm", 2, 0)
	if err != nil {
		t.Fatalf("Search(zephyrterm, first page) returned error: %v", err)
	}
	if len(searchFirstTwo) != 2 {
		t.Fatalf("Search(zephyrterm, first page) len = %d, want 2", len(searchFirstTwo))
	}
	searchOffsetPage, err := books.Search(ctx, "zephyrterm", 1, 1)
	if err != nil {
		t.Fatalf("Search(zephyrterm, offset page) returned error: %v", err)
	}
	if len(searchOffsetPage) != 1 {
		t.Fatalf("Search(zephyrterm, offset page) len = %d, want 1", len(searchOffsetPage))
	}
	if searchOffsetPage[0].ID != searchFirstTwo[1].ID {
		t.Fatalf("Search(zephyrterm, offset page) id = %d, want second first-page id %d", searchOffsetPage[0].ID, searchFirstTwo[1].ID)
	}
	emptySearch, err := books.Search(ctx, "   ", 10, 0)
	if err != nil {
		t.Fatalf("Search(empty) returned error: %v", err)
	}
	if len(emptySearch) != 0 {
		t.Fatalf("Search(empty) len = %d, want 0", len(emptySearch))
	}

	assertBookContractCounts(t, books, baselineTotal, sourceBaseline, mediaBaseline)
	assertBookContractVisibility(t, database, books, visibleUserID, revokedUserID, noMemberUserID, contractLibrary.ID, alphaID, betaID, gammaID)

	if err := books.UpdateMediaType(ctx, gammaID, models.MediaTypeBoth); err != nil {
		t.Fatalf("UpdateMediaType(gamma) returned error: %v", err)
	}
	gotGamma, err := books.GetByID(ctx, gammaID)
	if err != nil {
		t.Fatalf("GetByID(gamma after media update) returned error: %v", err)
	}
	if gotGamma.MediaType != models.MediaTypeBoth {
		t.Fatalf("gamma MediaType = %q, want %q", gotGamma.MediaType, models.MediaTypeBoth)
	}

	affected, err := books.ReattributeManualSource(ctx, "csv", 100_000, 120_000)
	if err != nil {
		t.Fatalf("ReattributeManualSource returned error: %v", err)
	}
	if affected != 1 {
		t.Fatalf("ReattributeManualSource affected = %d, want 1", affected)
	}
	reattributed, err := books.GetByID(ctx, alphaID)
	if err != nil {
		t.Fatalf("GetByID(reattributed alpha) returned error: %v", err)
	}
	if reattributed.Source != "csv" {
		t.Fatalf("alpha Source = %q after reattribute, want csv", reattributed.Source)
	}

	if err := books.Delete(ctx, alphaID); err != nil {
		t.Fatalf("Delete(alpha) returned error: %v", err)
	}
	assertBookNotFound(t, books, alphaID)
	if err := books.Delete(ctx, alphaID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(alpha again) error = %v, want ErrNotFound", err)
	}
	if _, err := books.GetByID(ctx, txBookID); err != nil {
		t.Fatalf("GetByID(tx book after alpha delete) returned error: %v", err)
	}
	t.Run("classify editions", func(t *testing.T) {
		checkBookEditionMediaClassification(t, database)
	})
}

func checkBookEditionMediaClassification(t *testing.T, database *DB) {
	t.Helper()
	books := NewBookRepository(database)
	editions := NewEditionsRepository(database)
	cases := []struct {
		name     string
		editions []models.Edition
		want     string
	}{
		{
			name:     "empty: unknown",
			editions: nil,
			want:     models.MediaTypeUnknown,
		},
		{
			name:     "digital only",
			editions: []models.Edition{{IsPhysical: false, Format: "epub"}},
			want:     models.MediaTypeDigital,
		},
		{
			name:     "multiple digital",
			editions: []models.Edition{{IsPhysical: false, Format: "epub"}, {IsPhysical: false, Format: "pdf"}},
			want:     models.MediaTypeDigital,
		},
		{
			name:     "physical only",
			editions: []models.Edition{{IsPhysical: true, Format: "paperback"}},
			want:     models.MediaTypePhysical,
		},
		{
			name:     "multiple physical",
			editions: []models.Edition{{IsPhysical: true, Format: "paperback"}, {IsPhysical: true, Format: "hardcover"}},
			want:     models.MediaTypePhysical,
		},
		{
			name:     "both: digital then physical",
			editions: []models.Edition{{IsPhysical: false, Format: "epub"}, {IsPhysical: true, Format: "paperback"}},
			want:     models.MediaTypeBoth,
		},
		{
			name:     "both: physical then digital",
			editions: []models.Edition{{IsPhysical: true, Format: "hardcover"}, {IsPhysical: false, Format: "pdf"}},
			want:     models.MediaTypeBoth,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			book := &models.Book{
				Title: bookContractTitlePrefix + tc.name, MediaType: models.MediaTypePhysical,
				UpdatedAt: models.FromUnixMilli(1_700_000_000_000),
			}
			id, err := books.Create(ctx, book)
			if err != nil {
				t.Fatal(err)
			}
			for _, edition := range tc.editions {
				edition.BookID = id
				edition.SourceID = "manual"
				if _, err := editions.Create(ctx, &edition); err != nil {
					t.Fatal(err)
				}
			}
			if err := books.RecomputeMediaTypeFromEditions(ctx, id); err != nil {
				t.Fatal(err)
			}
			got, err := books.GetByID(ctx, id)
			if err != nil || got.MediaType != tc.want {
				t.Fatalf("classified book = %+v, error = %v, want media type %q", got, err, tc.want)
			}
			if !got.UpdatedAt.Time.Equal(book.UpdatedAt.Time) {
				t.Fatalf("classification changed updated_at from %v to %v", book.UpdatedAt, got.UpdatedAt)
			}
		})
	}
}

func assertBookContractPublisherAndSeries(t *testing.T, database *DB) (int64, int64) {
	t.Helper()

	ctx := context.Background()
	books := NewBookRepository(database)

	publisherID, err := books.UpsertPublisher(ctx, nil, bookContractTitlePrefix+"Publisher")
	if err != nil {
		t.Fatalf("UpsertPublisher returned error: %v", err)
	}
	publisherIDAgain, err := books.UpsertPublisher(ctx, nil, bookContractTitlePrefix+"Publisher")
	if err != nil {
		t.Fatalf("UpsertPublisher second call returned error: %v", err)
	}
	if publisherIDAgain != publisherID {
		t.Fatalf("UpsertPublisher second id = %d, want %d", publisherIDAgain, publisherID)
	}
	publisher, err := books.GetPublisherByID(ctx, publisherID)
	if err != nil {
		t.Fatalf("GetPublisherByID returned error: %v", err)
	}
	if publisher.Name != bookContractTitlePrefix+"Publisher" {
		t.Fatalf("publisher name = %q", publisher.Name)
	}

	seriesID, err := books.UpsertSeries(ctx, nil, bookContractTitlePrefix+"Series", "Series, Contract Book")
	if err != nil {
		t.Fatalf("UpsertSeries returned error: %v", err)
	}
	seriesIDAgain, err := books.UpsertSeries(ctx, nil, bookContractTitlePrefix+"Series", "Ignored Sort")
	if err != nil {
		t.Fatalf("UpsertSeries second call returned error: %v", err)
	}
	if seriesIDAgain != seriesID {
		t.Fatalf("UpsertSeries second id = %d, want %d", seriesIDAgain, seriesID)
	}
	series, err := books.GetSeriesByID(ctx, seriesID)
	if err != nil {
		t.Fatalf("GetSeriesByID returned error: %v", err)
	}
	if series.Name != bookContractTitlePrefix+"Series" || series.SortName != "Series, Contract Book" {
		t.Fatalf("series = %+v, want name/sort_name from first write", series)
	}

	return publisherID, seriesID
}

func assertBookContractTxBranch(t *testing.T, database *DB) int64 {
	t.Helper()

	ctx := context.Background()
	books := NewBookRepository(database)
	tx, err := database.Writer().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx returned error: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	publisherID, err := books.UpsertPublisher(ctx, tx, bookContractTitlePrefix+"Tx Publisher")
	if err != nil {
		t.Fatalf("UpsertPublisher(tx) returned error: %v", err)
	}
	seriesID, err := books.UpsertSeries(ctx, tx, bookContractTitlePrefix+"Tx Series", "Tx Series")
	if err != nil {
		t.Fatalf("UpsertSeries(tx) returned error: %v", err)
	}
	bookID, err := books.CreateInTx(ctx, tx, &models.Book{
		Title:       bookContractTitlePrefix + "Tx Created",
		PublisherID: &publisherID,
		SeriesID:    &seriesID,
	})
	if err != nil {
		t.Fatalf("CreateInTx returned error: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit(tx branch) returned error: %v", err)
	}
	return bookID
}

func insertBookContractIdentifier(t *testing.T, database *DB, bookID int64, typ, value string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(
		`INSERT INTO identifiers (book_id, type, value) VALUES (?, ?, ?)`,
	)
	//#nosec G701 -- test-owned SQL is passed through the fixed dialect placeholder rewriter; identifier values are still bound as parameters
	if _, err := database.Writer().ExecContext(context.Background(), query, bookID, typ, value); err != nil {
		t.Fatalf("inserting identifier %s/%s for book %d: %v", typ, value, bookID, err)
	}
}

func assertBookContractList(t *testing.T, repo *BookRepository, readingStatusOwnerID, categoryID, tagAID, tagBID, alphaID, betaID, gammaID int64) {
	t.Helper()

	ctx := context.Background()
	cases := []struct {
		name   string
		filter BookFilter
		want   []int64
	}{
		{
			name:   "title ascending is case insensitive",
			filter: BookFilter{CategoryID: &categoryID, Sort: "title"},
			want:   []int64{alphaID, betaID, gammaID},
		},
		{
			name:   "title descending is case insensitive",
			filter: BookFilter{CategoryID: &categoryID, Sort: "-title"},
			want:   []int64{gammaID, betaID, alphaID},
		},
		{
			name:   "language filter is case insensitive",
			filter: BookFilter{CategoryID: &categoryID, Language: "en", Sort: "title"},
			want:   []int64{alphaID, betaID},
		},
		{
			name:   "tag filter",
			filter: BookFilter{TagID: &tagAID, Sort: "title"},
			want:   []int64{alphaID, betaID},
		},
		{
			name:   "tag filter isolates second tag",
			filter: BookFilter{TagID: &tagBID},
			want:   []int64{alphaID},
		},
		{
			// Phase 5: the readingStatus join is user-scoped, so the filter
			// must carry the owning user's id to observe their reading_status
			// row.
			name:   "reading status filter is user scoped",
			filter: BookFilter{CategoryID: &categoryID, ReadingStatus: "reading", UserID: readingStatusOwnerID},
			want:   []int64{betaID},
		},
		{
			// A different user has no reading_status row for beta, so the
			// user-scoped join returns nothing — proving the filter no longer
			// leaks another user's reading state.
			name:   "reading status filter excludes other users",
			filter: BookFilter{CategoryID: &categoryID, ReadingStatus: "reading", UserID: readingStatusOwnerID + 1},
			want:   nil,
		},
		{
			name:   "source filter",
			filter: BookFilter{CategoryID: &categoryID, Sources: []string{"librarything"}},
			want:   []int64{betaID},
		},
		{
			name:   "media type filter",
			filter: BookFilter{CategoryID: &categoryID, MediaTypes: []string{models.MediaTypeDigital}},
			want:   []int64{betaID},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			page, total, err := repo.List(ctx, 10, 0, tc.filter)
			if err != nil {
				t.Fatalf("List returned error: %v", err)
			}
			if total != len(tc.want) {
				t.Fatalf("List total = %d, want %d", total, len(tc.want))
			}
			if len(page) != len(tc.want) {
				t.Fatalf("List len = %d, want %d", len(page), len(tc.want))
			}
			for i, wantID := range tc.want {
				if page[i].ID != wantID {
					t.Fatalf("List[%d].ID = %d, want %d; page=%+v", i, page[i].ID, wantID, page)
				}
			}
		})
	}
}

func assertBookContractCounts(t *testing.T, repo *BookRepository, baselineTotal int, sourceBaseline, mediaBaseline map[string]int) {
	t.Helper()

	ctx := context.Background()
	total, err := repo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("CountTotal returned error: %v", err)
	}
	if total != baselineTotal+6 {
		t.Fatalf("CountTotal = %d, want %d", total, baselineTotal+6)
	}

	sourceCounts, err := repo.CountBySource(ctx)
	if err != nil {
		t.Fatalf("CountBySource returned error: %v", err)
	}
	assertCountDelta(t, sourceCounts, sourceBaseline, "manual", 5)
	assertCountDelta(t, sourceCounts, sourceBaseline, "librarything", 1)

	mediaCounts, err := repo.CountByMediaType(ctx)
	if err != nil {
		t.Fatalf("CountByMediaType returned error: %v", err)
	}
	assertCountDelta(t, mediaCounts, mediaBaseline, models.MediaTypeUnknown, 3)
	assertCountDelta(t, mediaCounts, mediaBaseline, models.MediaTypeDigital, 1)
	assertCountDelta(t, mediaCounts, mediaBaseline, models.MediaTypePhysical, 2)
}

func assertBookContractVisibility(t *testing.T, database *DB, repo *BookRepository, visibleUserID, revokedUserID, noMemberUserID, libraryID, alphaID, betaID, gammaID int64) {
	t.Helper()

	ctx := context.Background()
	hiddenLibrary := &models.Library{Name: bookContractTitlePrefix + "Hidden Visibility Library"}
	if _, err := NewLibraryRepository(database).Create(ctx, hiddenLibrary); err != nil {
		t.Fatalf("Create(hidden visibility library) returned error: %v", err)
	}
	hiddenID, err := repo.Create(ctx, &models.Book{
		LibraryID:   hiddenLibrary.ID,
		Title:       bookContractTitlePrefix + "Hidden Visibility",
		Description: "zephyrterm hidden from visible user",
		Source:      "json",
		MediaType:   models.MediaTypeDigital,
	})
	if err != nil {
		t.Fatalf("Create(hidden visibility book) returned error: %v", err)
	}

	got, err := repo.GetByIDVisibleToUser(ctx, alphaID, visibleUserID)
	if err != nil {
		t.Fatalf("GetByIDVisibleToUser(alpha) returned error: %v", err)
	}
	if got.ID != alphaID || got.LibraryID != libraryID {
		t.Fatalf("GetByIDVisibleToUser(alpha) = %+v, want id=%d libraryID=%d", got, alphaID, libraryID)
	}
	if _, err := repo.GetByIDVisibleToUser(ctx, hiddenID, visibleUserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByIDVisibleToUser(hidden) error = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetByIDVisibleToUser(ctx, alphaID, revokedUserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByIDVisibleToUser(revoked) error = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetByIDVisibleToUser(ctx, alphaID, noMemberUserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByIDVisibleToUser(no member) error = %v, want ErrNotFound", err)
	}

	page, total, err := repo.List(ctx, 10, 0, BookFilter{VisibleToUserID: visibleUserID, Sort: "title"})
	if err != nil {
		t.Fatalf("List(visible user) returned error: %v", err)
	}
	if total != 3 {
		t.Fatalf("List(visible user) total = %d, want 3", total)
	}
	assertBookSearchIDs(t, page, []int64{alphaID, betaID, gammaID})
	page, total, err = repo.List(ctx, 10, 0, BookFilter{VisibleToUserID: revokedUserID})
	if err != nil {
		t.Fatalf("List(revoked user) returned error: %v", err)
	}
	if total != 0 || len(page) != 0 {
		t.Fatalf("List(revoked user) = total %d rows %+v, want empty", total, page)
	}

	searchResults, err := repo.SearchVisibleToUser(ctx, "zephyrterm", 10, 0, visibleUserID)
	if err != nil {
		t.Fatalf("SearchVisibleToUser(visible user) returned error: %v", err)
	}
	assertBookSearchIDs(t, searchResults, []int64{alphaID, gammaID})
	searchResults, err = repo.SearchVisibleToUser(ctx, "zephyrterm", 10, 0, revokedUserID)
	if err != nil {
		t.Fatalf("SearchVisibleToUser(revoked user) returned error: %v", err)
	}
	if len(searchResults) != 0 {
		t.Fatalf("SearchVisibleToUser(revoked user) = %+v, want empty", searchResults)
	}

	totalVisible, err := repo.CountTotalVisibleToUser(ctx, visibleUserID)
	if err != nil {
		t.Fatalf("CountTotalVisibleToUser(visible user) returned error: %v", err)
	}
	if totalVisible != 3 {
		t.Fatalf("CountTotalVisibleToUser(visible user) = %d, want 3", totalVisible)
	}
	totalVisible, err = repo.CountTotalVisibleToUser(ctx, noMemberUserID)
	if err != nil {
		t.Fatalf("CountTotalVisibleToUser(no member) returned error: %v", err)
	}
	if totalVisible != 0 {
		t.Fatalf("CountTotalVisibleToUser(no member) = %d, want 0", totalVisible)
	}

	sourceCounts, err := repo.CountBySourceVisibleToUser(ctx, visibleUserID)
	if err != nil {
		t.Fatalf("CountBySourceVisibleToUser returned error: %v", err)
	}
	if sourceCounts["manual"] != 2 || sourceCounts["librarything"] != 1 || sourceCounts["json"] != 0 {
		t.Fatalf("visible source counts = %v, want manual=2 librarything=1 json=0", sourceCounts)
	}
	mediaCounts, err := repo.CountByMediaTypeVisibleToUser(ctx, visibleUserID)
	if err != nil {
		t.Fatalf("CountByMediaTypeVisibleToUser returned error: %v", err)
	}
	if mediaCounts[models.MediaTypePhysical] != 1 || mediaCounts[models.MediaTypeDigital] != 1 || mediaCounts[models.MediaTypeUnknown] != 1 {
		t.Fatalf("visible media counts = %v, want physical=1 digital=1 unknown=1", mediaCounts)
	}
}

func assertCountDelta(t *testing.T, got, baseline map[string]int, key string, wantDelta int) {
	t.Helper()

	if got[key]-baseline[key] != wantDelta {
		t.Fatalf("%s count delta = %d, want %d (got=%v baseline=%v)", key, got[key]-baseline[key], wantDelta, got, baseline)
	}
}

func assertBookContractFields(t *testing.T, got, want *models.Book) {
	t.Helper()

	if got == nil {
		t.Fatal("book = nil, want non-nil")
	}
	if got.ID != want.ID || got.Title != want.Title || got.Subtitle != want.Subtitle ||
		got.LibraryID != want.LibraryID ||
		got.Description != want.Description || got.PageCount != want.PageCount ||
		got.Language != want.Language || got.PublicationDate != want.PublicationDate ||
		got.CoverImagePath != want.CoverImagePath || got.Summary != want.Summary ||
		got.CoverImageURL != want.CoverImageURL || got.Source != want.Source ||
		got.MediaType != want.MediaType {
		t.Fatalf("book fields mismatch\ngot:  %+v\nwant: %+v", got, want)
	}
	if !optionalFloat64Equal(got.Rating, want.Rating) ||
		!optionalInt64Equal(got.PublisherID, want.PublisherID) ||
		!optionalInt64Equal(got.SeriesID, want.SeriesID) ||
		!optionalFloat64Equal(got.SeriesPosition, want.SeriesPosition) {
		t.Fatalf("book optional fields mismatch\ngot:  %+v\nwant: %+v", got, want)
	}
	if got.CreatedAt.Time.IsZero() || got.UpdatedAt.Time.IsZero() {
		t.Fatalf("book timestamps must be populated: %+v", got)
	}
}

func optionalInt64Equal(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func optionalFloat64Equal(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func assertBookAuthorIDs(t *testing.T, repo *BookRepository, bookID int64, want []int64) {
	t.Helper()

	authors, err := repo.GetBookAuthors(context.Background(), bookID)
	if err != nil {
		t.Fatalf("GetBookAuthors(%d) returned error: %v", bookID, err)
	}
	got := make([]int64, 0, len(authors))
	for _, author := range authors {
		got = append(got, author.AuthorID)
	}
	assertInt64Set(t, got, want)
}

func assertBookCategoryIDs(t *testing.T, repo *BookRepository, bookID int64, want []int64) {
	t.Helper()

	got, err := repo.GetBookCategories(context.Background(), bookID)
	if err != nil {
		t.Fatalf("GetBookCategories(%d) returned error: %v", bookID, err)
	}
	assertInt64Set(t, got, want)
}

func assertBookTagIDs(t *testing.T, repo *BookRepository, bookID int64, want []int64) {
	t.Helper()

	got, err := repo.GetBookTags(context.Background(), bookID)
	if err != nil {
		t.Fatalf("GetBookTags(%d) returned error: %v", bookID, err)
	}
	assertInt64Set(t, got, want)
}

func assertBookAuthorIDMap(t *testing.T, got map[int64][]models.BookAuthor, bookID int64, want []int64) {
	t.Helper()

	authors, ok := got[bookID]
	if !ok {
		t.Fatalf("author map missing book %d in %+v", bookID, got)
	}
	ids := make([]int64, 0, len(authors))
	for _, author := range authors {
		ids = append(ids, author.AuthorID)
	}
	assertInt64Set(t, ids, want)
}

func assertBookIDMap(t *testing.T, got map[int64][]int64, bookID int64, want []int64) {
	t.Helper()

	ids, ok := got[bookID]
	if !ok {
		t.Fatalf("id map missing book %d in %+v", bookID, got)
	}
	assertInt64Set(t, ids, want)
}

func assertInt64Set(t *testing.T, got, want []int64) {
	t.Helper()

	sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
	sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
	if len(got) != len(want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}
}

func assertBookSearchIDs(t *testing.T, got []models.Book, wantIDs []int64) {
	t.Helper()

	gotIDs := make([]int64, 0, len(got))
	for _, book := range got {
		gotIDs = append(gotIDs, book.ID)
	}
	assertInt64Set(t, gotIDs, wantIDs)
}

func assertBookNotFound(t *testing.T, repo *BookRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) book = %+v, want nil", id, got)
	}
}

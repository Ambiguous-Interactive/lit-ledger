package services

import (
	"context"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
	ltapi "github.com/Ambiguous-Interactive/lit-ledger/internal/sources/librarything/api"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDedupeWorkKeyUniqueViolationRecognizesPostgresSQLState(t *testing.T) {
	t.Parallel()

	err := &pgconn.PgError{Code: "23505", ConstraintName: "idx_books_library_work_key_unique"}
	if !isWorkKeyUniqueViolation(err) {
		t.Fatal("Postgres unique_violation SQLSTATE 23505 was not classified as a work-key unique violation")
	}
}

// Build an ImportService wired with the editions repo so the dedupe
// pathway fires. Returns the service plus the DB so tests can inspect.
func newTestImportServiceWithEditions(t *testing.T) (*ImportService, *db.DB, *db.EditionsRepository, *db.BookRepository) {
	t.Helper()
	svc, database := newTestImportService(t)
	editions := db.NewEditionsRepository(database)
	svc = svc.WithEditions(editions)
	return svc, database, editions, db.NewBookRepository(database)
}

func TestLibraryThingMergePreservesMovedCalibreCover(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	service, database, _, books := newTestImportServiceWithEditions(t)
	calibre := db.NewCalibreRepository(database)
	library := &models.CalibreLibrary{Name: "Calibre", LibraryPath: t.TempDir(), IsActive: true}
	if _, err := calibre.CreateLibrary(ctx, library); err != nil {
		t.Fatal(err)
	}
	const oldCover, recoveredCover, movedCover = "old/cover.jpg", "recovered/cover.jpg", "moved/cover.jpg"
	const uuid = "original-calibre-book"
	book := &models.Book{Title: "Original", CoverImagePath: oldCover}
	if _, err := books.Create(ctx, book); err != nil {
		t.Fatal(err)
	}
	mapping := &models.CalibreBookMapping{LibraryID: library.ID, CalibreBookID: 1, BookID: book.ID}
	if _, err := calibre.CreateBookMapping(ctx, mapping); err != nil {
		t.Fatal(err)
	}
	if err := calibre.RecoverLegacyCover(ctx, library, mapping.CalibreBookID, book.ID, uuid, oldCover, recoveredCover); err != nil {
		t.Fatal(err)
	}
	staleBook, err := books.GetByID(ctx, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, changed, err := calibre.RefreshMappedBook(ctx, mapping.ID, library.LibraryPath, book.Title, uuid, movedCover, nil, db.CalibreSourceFields{}); err != nil || !changed {
		t.Fatalf("move selected cover changed = %t, err = %v", changed, err)
	}

	const description = "An imported description"
	if err := service.attachLibraryThingEditionWithMerge(ctx, staleBook, &models.Book{Description: description}); err != errLibraryThingRowSkipped {
		t.Fatalf("import merge error = %v, want %v", err, errLibraryThingRowSkipped)
	}
	got, err := books.GetByID(ctx, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != description || got.CoverImagePath != movedCover {
		t.Fatalf("book description and cover = %q, %q, want %q, %q", got.Description, got.CoverImagePath, description, movedCover)
	}

	incoming := &models.Book{Subtitle: "Imported subtitle", CoverImageURL: "https://example.test/cover.jpg"}
	if err := service.attachLibraryThingEditionWithMerge(ctx, got, incoming); err != errLibraryThingRowSkipped {
		t.Fatalf("import merge error = %v, want %v", err, errLibraryThingRowSkipped)
	}
	got, err = books.GetByID(ctx, book.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Subtitle != incoming.Subtitle || got.CoverImageURL != "" || got.CoverImagePath != movedCover {
		t.Fatalf("book subtitle and covers = %q, %q, %q, want %q, empty URL, %q",
			got.Subtitle, got.CoverImageURL, got.CoverImagePath, incoming.Subtitle, movedCover)
	}
}

func TestSourceMetadataMergePreservesNewerMediaType(t *testing.T) {
	t.Parallel()

	_, _, _, books := newTestImportServiceWithEditions(t)
	for _, tc := range []struct {
		name, coverURL string
	}{
		{name: "metadata only"},
		{name: "cover and metadata", coverURL: "https://example.test/cover.jpg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			id, err := books.Create(ctx, &models.Book{Title: tc.name, MediaType: models.MediaTypePhysical})
			if err != nil {
				t.Fatal(err)
			}
			staleBook, err := books.GetByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if err := books.UpdateMediaType(ctx, id, models.MediaTypeBoth); err != nil {
				t.Fatal(err)
			}
			const description = "Source description"
			if err := mergeAndUpdateBook(ctx, books, staleBook, &models.Book{Description: description, CoverImageURL: tc.coverURL}); err != nil {
				t.Fatal(err)
			}
			book, err := books.GetByID(ctx, id)
			if err != nil || book.MediaType != models.MediaTypeBoth || book.Description != description || book.CoverImageURL != tc.coverURL {
				t.Fatalf("merged book = %+v, error = %v, want mixed media, description %q and cover %q", book, err, description, tc.coverURL)
			}
		})
	}
}

// seedCalibreBookWithEdition simulates a Calibre ingest by creating a book
// and attaching a single digital edition via the editions repo. The real
// Calibre sync path does more (authors, identifiers, formats), but for
// the cross-source dedupe test we only care about the Book + Edition +
// work_key triple.
func seedCalibreBookWithEdition(t *testing.T, bookRepo *db.BookRepository, editions *db.EditionsRepository, title, author, isbn13, format string) int64 {
	t.Helper()
	book := &models.Book{
		Title:     title,
		Source:    sources.CalibreID,
		MediaType: models.MediaTypeDigital,
	}
	id, err := bookRepo.Create(context.Background(), book)
	if err != nil {
		t.Fatalf("create calibre book: %v", err)
	}
	key := WorkKey(*book, isbn13, "", title, author)
	if key != "" {
		if err := bookRepo.SetWorkKey(context.Background(), id, key); err != nil {
			t.Fatalf("set work key: %v", err)
		}
	}
	if _, err := editions.UpsertByBookSourceFormat(context.Background(), &models.Edition{
		BookID: id, SourceID: sources.CalibreID, IsPhysical: false, Format: format,
	}); err != nil {
		t.Fatalf("upsert calibre edition: %v", err)
	}
	// Recompute media_type from the edition set to reflect the ingest path.
	if err := bookRepo.RecomputeMediaTypeFromEditions(context.Background(), id); err != nil {
		t.Fatalf("recompute media_type: %v", err)
	}
	return id
}

func seedCalibreBookWithAuthorAndEditionWithoutWorkKey(t *testing.T, database *db.DB, bookRepo *db.BookRepository, editions *db.EditionsRepository, title, author string) int64 {
	t.Helper()
	ctx := context.Background()
	authorRepo := db.NewAuthorRepository(database)
	authorID, err := authorRepo.Create(ctx, &models.Author{Name: author})
	if err != nil {
		t.Fatalf("create author: %v", err)
	}
	book := &models.Book{
		Title:     title,
		Source:    sources.CalibreID,
		MediaType: models.MediaTypeDigital,
	}
	id, err := bookRepo.Create(ctx, book)
	if err != nil {
		t.Fatalf("create calibre book: %v", err)
	}
	if err := bookRepo.SetBookAuthors(ctx, id, []int64{authorID}); err != nil {
		t.Fatalf("set book authors: %v", err)
	}
	if _, err := editions.UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID: id, SourceID: sources.CalibreID, IsPhysical: false, Format: "epub",
	}); err != nil {
		t.Fatalf("upsert calibre edition: %v", err)
	}
	return id
}

func readBookWorkKey(t *testing.T, database *db.DB, bookID int64) string {
	t.Helper()
	var workKey string
	if err := database.Reader().QueryRow(`SELECT COALESCE(work_key, '') FROM books WHERE id = ?`, bookID).Scan(&workKey); err != nil {
		t.Fatalf("read work_key for book %d: %v", bookID, err)
	}
	return workKey
}

// buildLibraryThingTSV composes the minimum TSV shape the importer
// accepts: a header row plus a single data row identified by Title,
// Author, ISBNs.
func buildLibraryThingTSV(title, author, isbn string) string {
	// Use tabs between fields. Keep columns minimal.
	header := "Title\tAuthor\tISBNs"
	row := strings.Join([]string{title, author, isbn}, "\t")
	return header + "\n" + row + "\n"
}

// TestDedupe_CalibreThenLibraryThing: a book already present from
// Calibre (digital edition) plus a LibraryThing TSV row for the same
// work (physical) folds onto one Book row with two Editions and
// media_type='both'.
func TestDedupe_CalibreThenLibraryThing(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, _, editions, bookRepo := newTestImportServiceWithEditions(t)

	seedCalibreBookWithEdition(t, bookRepo, editions, "Foundation", "Isaac Asimov", "9780553293357", "epub")

	tsv := buildLibraryThingTSV("Foundation", "Isaac Asimov", "9780553293357")
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("import TSV: %v", err)
	}

	// Exactly one book should exist; it should carry two editions and
	// media_type=both.
	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected 1 book after dedupe, got %d", total)
	}

	books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if books[0].MediaType != models.MediaTypeBoth {
		t.Errorf("book media_type = %q, want %q", books[0].MediaType, models.MediaTypeBoth)
	}

	eds, err := editions.ListByBookID(ctx, books[0].ID)
	if err != nil {
		t.Fatalf("list editions: %v", err)
	}
	if len(eds) != 2 {
		t.Fatalf("expected 2 editions, got %d", len(eds))
	}
	var sawCalibre, sawLT bool
	for _, e := range eds {
		switch e.SourceID {
		case sources.CalibreID:
			if e.IsPhysical {
				t.Errorf("calibre edition marked physical")
			}
			sawCalibre = true
		case sources.LibraryThingID:
			if !e.IsPhysical {
				t.Errorf("librarything edition not marked physical")
			}
			sawLT = true
		}
	}
	if !sawCalibre || !sawLT {
		t.Errorf("missing editions: calibre=%v librarything=%v", sawCalibre, sawLT)
	}
}

// TestDedupe_LibraryThingThenCalibre is the reverse order: LT first,
// then a Calibre-like seed that matches the same work. (We simulate a
// Calibre sync by calling the same edition-upsert primitives directly —
// wiring the full CalibreSyncService into a unit test pulls in a live
// metadata.db fake that's out of scope for this dedupe test.)
func TestDedupe_LibraryThingThenCalibre(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, _, editions, bookRepo := newTestImportServiceWithEditions(t)

	// LibraryThing first.
	tsv := buildLibraryThingTSV("Dune", "Frank Herbert", "9780441172719")
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("import TSV: %v", err)
	}
	books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(books) != 1 {
		t.Fatalf("expected 1 book after LT import, got %d", len(books))
	}
	ltBookID := books[0].ID

	// Simulate Calibre seeing the same work. The work_key is already
	// stamped from the LT import, so a FindByWorkKey hit routes us to
	// the existing book id.
	key := WorkKey(models.Book{}, "9780441172719", "", "Dune", "Frank Herbert")
	existing, err := bookRepo.FindByWorkKey(ctx, key)
	if err != nil {
		t.Fatalf("FindByWorkKey: %v", err)
	}
	if existing.ID != ltBookID {
		t.Fatalf("work key lookup returned %d, want %d", existing.ID, ltBookID)
	}

	// Attach a Calibre digital edition.
	if _, err := editions.UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID: existing.ID, SourceID: sources.CalibreID, IsPhysical: false, Format: "epub",
	}); err != nil {
		t.Fatalf("upsert calibre edition: %v", err)
	}
	if err := bookRepo.RecomputeMediaTypeFromEditions(ctx, existing.ID); err != nil {
		t.Fatalf("recompute: %v", err)
	}

	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected 1 book, got %d", total)
	}
	updated, err := bookRepo.GetByID(ctx, existing.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if updated.MediaType != models.MediaTypeBoth {
		t.Errorf("media_type = %q, want both", updated.MediaType)
	}
}

// TestDedupe_DifferentBooksStaySeparate: two different books (different
// ISBN, different title/author) end up as two distinct Book rows.
func TestDedupe_DifferentBooksStaySeparate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, _, editions, bookRepo := newTestImportServiceWithEditions(t)

	seedCalibreBookWithEdition(t, bookRepo, editions, "Foundation", "Isaac Asimov", "9780553293357", "epub")

	tsv := buildLibraryThingTSV("Dune", "Frank Herbert", "9780441172719")
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("import TSV: %v", err)
	}

	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 2 {
		t.Errorf("expected 2 books, got %d", total)
	}
}

// TestDedupe_TitleAuthorFallback_SameTitleDifferentAuthorStaysSeparate:
// "The Iliad" by Homer and "The Iliad" by Fagles are two different
// books.
func TestDedupe_TitleAuthorFallback_SameTitleDifferentAuthorStaysSeparate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, _, editions, bookRepo := newTestImportServiceWithEditions(t)

	seedCalibreBookWithEdition(t, bookRepo, editions, "The Iliad", "Homer", "", "epub")

	tsv := buildLibraryThingTSV("The Iliad", "Fagles", "")
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("import TSV: %v", err)
	}

	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 2 {
		t.Errorf("expected 2 books for different-author title, got %d", total)
	}
}

// TestDedupe_TitleAuthorFallback_AccentAndCaseFold: "Les Misérables" by
// Victor Hugo and "les miserables" by victor hugo collapse to one row.
func TestDedupe_TitleAuthorFallback_AccentAndCaseFold(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, _, editions, bookRepo := newTestImportServiceWithEditions(t)

	seedCalibreBookWithEdition(t, bookRepo, editions, "Les Misérables", "Victor Hugo", "", "epub")

	tsv := buildLibraryThingTSV("les miserables", "victor hugo", "")
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("import TSV: %v", err)
	}

	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Errorf("expected 1 book after accent/case fold, got %d", total)
	}
}

// TestDedupe_LegacyNullWorkKeyFolds_ByISBN pins H-1: a pre-PR-4
// LibraryThing row with work_key=NULL (i.e., seeded before migration
// 021 ran) must still fold onto a subsequent Calibre ingest that
// computes the same work key, via the ISBN fallback in the shared
// FindExistingBook helper. Before the fix, the Calibre path only
// tried FindByWorkKey and created a duplicate Book.
//
// Also pins H-2: after the ISBN-fallback match, the matched row's
// work_key column MUST be populated so the next sync takes the fast
// path instead of re-running the identifier probe.
func TestDedupe_LegacyNullWorkKeyFolds_ByISBN(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, database, editions, bookRepo := newTestImportServiceWithEditions(t)

	// Seed a legacy LibraryThing book with NO work_key (pre-PR-4
	// shape). Attach an ISBN-13 identifier so the fallback probe
	// hits.
	legacyBook := &models.Book{
		Title:     "Foundation",
		Source:    sources.LibraryThingID,
		MediaType: models.MediaTypePhysical,
	}
	id, err := bookRepo.Create(ctx, legacyBook)
	if err != nil {
		t.Fatalf("create legacy book: %v", err)
	}
	// Attach a physical edition to reflect the LT-only state.
	if _, err := editions.UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID: id, SourceID: sources.LibraryThingID, IsPhysical: true, Format: "other",
	}); err != nil {
		t.Fatalf("seed LT edition: %v", err)
	}
	// Seed the isbn13 identifier.
	metadataRepo := db.NewMetadataRepository(database)
	if _, err := metadataRepo.CreateIdentifier(ctx, &models.Identifier{
		BookID: id, Type: "isbn13", Value: "9780553293357",
	}); err != nil {
		t.Fatalf("create identifier: %v", err)
	}

	// Confirm work_key is NULL.
	var preWorkKey *string
	if err := database.Reader().QueryRow(`SELECT work_key FROM books WHERE id = ?`, id).Scan(&preWorkKey); err != nil {
		t.Fatalf("read work_key: %v", err)
	}
	if preWorkKey != nil && *preWorkKey != "" {
		t.Fatalf("pre-condition: work_key = %q, want NULL", *preWorkKey)
	}

	// Now run FindExistingBook with the computed work_key + ISBN.
	// The work_key lookup will miss (legacy row is NULL), but the
	// ISBN lookup must hit.
	workKey := WorkKey(models.Book{}, "9780553293357", "", "Foundation", "Isaac Asimov")
	if workKey == "" {
		t.Fatalf("WorkKey returned empty")
	}
	existing, err := FindExistingBook(ctx, bookRepo, ExistingBookLookup{
		WorkKey: workKey,
		ISBNs:   []string{"9780553293357"},
		Title:   "Foundation", PrimaryAuthor: "Isaac Asimov",
	})
	if err != nil {
		t.Fatalf("FindExistingBook: %v", err)
	}
	if existing == nil || existing.ID != id {
		t.Fatalf("expected fallback match on legacy book id %d, got %+v", id, existing)
	}

	// H-2: work_key must have been stamped on the matched row.
	var postWorkKey string
	if err := database.Reader().QueryRow(`SELECT COALESCE(work_key, '') FROM books WHERE id = ?`, id).Scan(&postWorkKey); err != nil {
		t.Fatalf("read work_key post-fold: %v", err)
	}
	if postWorkKey != workKey {
		t.Errorf("work_key after fold = %q, want %q", postWorkKey, workKey)
	}

	// Attaching the calibre digital edition then leaves exactly one
	// Book row with two editions — the canonical H-1 outcome.
	if _, err := editions.UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID: existing.ID, SourceID: sources.CalibreID, IsPhysical: false, Format: "epub",
	}); err != nil {
		t.Fatalf("upsert calibre edition: %v", err)
	}
	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Errorf("expected 1 book after fold, got %d", total)
	}
	eds, err := editions.ListByBookID(ctx, existing.ID)
	if err != nil {
		t.Fatalf("list editions: %v", err)
	}
	if len(eds) != 2 {
		t.Errorf("expected 2 editions, got %d", len(eds))
	}
}

// TestDedupe_LegacyNullWorkKeyFolds_ByFuzzyTitleAuthor pins the ADR-0001
// fallback after work_key and ISBN both miss: a high-confidence title+author
// typo still folds onto the existing row, but does not stamp the typo-derived
// work_key onto that row.
func TestDedupe_LegacyNullWorkKeyFolds_ByFuzzyTitleAuthor(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, database, editions, bookRepo := newTestImportServiceWithEditions(t)
	authorRepo := db.NewAuthorRepository(database)

	authorID, err := authorRepo.Create(ctx, &models.Author{Name: "Ray Bradbury"})
	if err != nil {
		t.Fatalf("create author: %v", err)
	}
	legacyBook := &models.Book{
		Title:     "Fahrenheit 451",
		Source:    sources.LibraryThingID,
		MediaType: models.MediaTypePhysical,
	}
	id, err := bookRepo.Create(ctx, legacyBook)
	if err != nil {
		t.Fatalf("create legacy book: %v", err)
	}
	if err := bookRepo.SetBookAuthors(ctx, id, []int64{authorID}); err != nil {
		t.Fatalf("set book authors: %v", err)
	}
	if _, err := editions.UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID: id, SourceID: sources.LibraryThingID, IsPhysical: true, Format: "other",
	}); err != nil {
		t.Fatalf("seed LT edition: %v", err)
	}

	incomingWorkKey := WorkKey(models.Book{}, "", "", "Farenheit 451", "Ray Bradbery")
	if incomingWorkKey == "" {
		t.Fatalf("WorkKey returned empty")
	}
	existing, err := FindExistingBook(ctx, bookRepo, ExistingBookLookup{
		WorkKey:       incomingWorkKey,
		Title:         "Farenheit 451",
		PrimaryAuthor: "Ray Bradbery",
	})
	if err != nil {
		t.Fatalf("FindExistingBook: %v", err)
	}
	if existing == nil || existing.ID != id {
		t.Fatalf("expected fuzzy fallback match on legacy book id %d, got %+v", id, existing)
	}

	var postWorkKey string
	if err := database.Reader().QueryRow(`SELECT COALESCE(work_key, '') FROM books WHERE id = ?`, id).Scan(&postWorkKey); err != nil {
		t.Fatalf("read work_key post-fuzzy-fold: %v", err)
	}
	if postWorkKey != "" {
		t.Errorf("work_key after fuzzy fold = %q, want empty so typo-derived key is not stamped", postWorkKey)
	}

	if _, err := editions.UpsertByBookSourceFormat(ctx, &models.Edition{
		BookID: existing.ID, SourceID: sources.CalibreID, IsPhysical: false, Format: "epub",
	}); err != nil {
		t.Fatalf("upsert calibre edition: %v", err)
	}
	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Errorf("expected 1 book after fuzzy fold, got %d", total)
	}
}

func TestDedupe_LibraryThingTSVFuzzyFoldDoesNotStampWorkKey(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, database, editions, bookRepo := newTestImportServiceWithEditions(t)
	existingID := seedCalibreBookWithAuthorAndEditionWithoutWorkKey(t, database, bookRepo, editions, "Fahrenheit 451", "Ray Bradbury")

	tsv := buildLibraryThingTSV("Farenheit 451", "Ray Bradbery", "")
	res, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt-fuzzy.tsv", strings.NewReader(tsv))
	if err != nil {
		t.Fatalf("import TSV: %v", err)
	}
	if res.Skipped != 1 {
		t.Fatalf("Skipped = %d, want 1 fuzzy fold", res.Skipped)
	}
	if got := readBookWorkKey(t, database, existingID); got != "" {
		t.Fatalf("work_key after TSV fuzzy fold = %q, want empty", got)
	}

	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected 1 book after TSV fuzzy fold, got %d", total)
	}
	updated, err := bookRepo.GetByID(ctx, existingID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if updated.MediaType != models.MediaTypeBoth {
		t.Errorf("media_type after TSV fuzzy fold = %q, want %q", updated.MediaType, models.MediaTypeBoth)
	}
}

func TestDedupe_LibraryThingRSSFuzzyFoldDoesNotStampWorkKey(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, database, editions, bookRepo := newTestImportServiceWithEditions(t)
	existingID := seedCalibreBookWithAuthorAndEditionWithoutWorkKey(t, database, bookRepo, editions, "The Left Hand of Darkness", "Ursula K. Le Guin")

	res, err := svc.ImportLibraryThingRSSItems(ctx, []ltapi.RSSItem{
		{Title: "The Left Hand of Darknes", Author: "Ursula K Le Guin"},
	})
	if err != nil {
		t.Fatalf("import RSS: %v", err)
	}
	if res.Skipped != 1 {
		t.Fatalf("Skipped = %d, want 1 fuzzy fold", res.Skipped)
	}
	if got := readBookWorkKey(t, database, existingID); got != "" {
		t.Fatalf("work_key after RSS fuzzy fold = %q, want empty", got)
	}

	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected 1 book after RSS fuzzy fold, got %d", total)
	}
	updated, err := bookRepo.GetByID(ctx, existingID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if updated.MediaType != models.MediaTypeBoth {
		t.Errorf("media_type after RSS fuzzy fold = %q, want %q", updated.MediaType, models.MediaTypeBoth)
	}
}

func TestDedupe_LibraryThingTSVExactFoldStampsMissingWorkKey(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		initialKey string
		wantKey    string
	}{
		{name: "missing key", wantKey: WorkKey(models.Book{}, "", "", "Kindred", "Octavia Butler")},
		{name: "Calibre source key", initialKey: "calibre:source", wantKey: "calibre:source"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			svc, database, editions, bookRepo := newTestImportServiceWithEditions(t)
			existingID := seedCalibreBookWithAuthorAndEditionWithoutWorkKey(t, database, bookRepo, editions, "Kindred", "Octavia Butler")
			if tc.initialKey != "" {
				if err := bookRepo.SetWorkKey(ctx, existingID, tc.initialKey); err != nil {
					t.Fatal(err)
				}
			}

			tsv := buildLibraryThingTSV("Kindred", "Octavia Butler", "")
			res, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt-exact.tsv", strings.NewReader(tsv))
			if err != nil {
				t.Fatalf("import TSV: %v", err)
			}
			if res.Skipped != 1 {
				t.Fatalf("Skipped = %d, want 1 exact fold", res.Skipped)
			}
			if got := readBookWorkKey(t, database, existingID); got != tc.wantKey {
				t.Fatalf("work_key after exact fold = %q, want %q", got, tc.wantKey)
			}
		})
	}
}

// TestDedupe_ConcurrentInsert_NoDuplicates pins H-3: two goroutines
// that both miss FindByWorkKey and both call Create with the same
// work_key must end up with exactly ONE Book row. The partial UNIQUE
// index on books(work_key) is the storage-layer backstop; the losing
// writer's CreateBookWithWorkKey helper catches the conflict and
// returns the winner's row.
func TestDedupe_ConcurrentInsert_NoDuplicates(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, _, _, bookRepo := newTestImportServiceWithEditions(t)

	workKey := WorkKey(models.Book{}, "9780441172719", "", "Dune", "Frank Herbert")
	if workKey == "" {
		t.Fatalf("WorkKey empty")
	}

	// Spawn N concurrent writers. Each attempts to Create a Book
	// with the same work_key. Exactly one should produce wasCreated=true.
	const N = 8
	type result struct {
		bookID     int64
		wasCreated bool
		err        error
	}
	resCh := make(chan result, N)
	start := make(chan struct{})
	for i := 0; i < N; i++ {
		go func(idx int) {
			<-start
			book := &models.Book{
				Title:     "Dune",
				Source:    sources.LibraryThingID,
				MediaType: models.MediaTypePhysical,
			}
			out, created, err := CreateBookWithWorkKey(ctx, bookRepo, book, workKey)
			r := result{wasCreated: created, err: err}
			if out != nil {
				r.bookID = out.ID
			}
			resCh <- r
		}(i)
	}
	close(start)

	createdCount := 0
	var winnerID int64
	for i := 0; i < N; i++ {
		r := <-resCh
		if r.err != nil {
			t.Errorf("goroutine %d: unexpected error: %v", i, r.err)
			continue
		}
		if r.wasCreated {
			createdCount++
			winnerID = r.bookID
		} else if winnerID == 0 {
			winnerID = r.bookID
		} else if r.bookID != winnerID {
			t.Errorf("racer returned bookID=%d, expected winner=%d", r.bookID, winnerID)
		}
	}
	if createdCount != 1 {
		t.Errorf("wasCreated count = %d, want exactly 1", createdCount)
	}

	// Exactly one book row with this work_key.
	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Errorf("expected 1 book after concurrent inserts, got %d", total)
	}
	existing, err := bookRepo.FindByWorkKey(ctx, workKey)
	if err != nil {
		t.Fatalf("FindByWorkKey: %v", err)
	}
	if existing.ID != winnerID {
		t.Errorf("FindByWorkKey returned id=%d, want winner=%d", existing.ID, winnerID)
	}
}

// TestDedupe_LTFoldFillsBlankFields pins M-2: when LibraryThing folds
// onto an existing book that lacks pageCount, LT's pageCount must fill
// in the blank via MergeBlankFields. Before the fix,
// attachLibraryThingEditionToExisting never merged any metadata.
func TestDedupe_LTFoldFillsBlankFields(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, _, editions, bookRepo := newTestImportServiceWithEditions(t)

	// Seed a Calibre book with no pageCount, matching a later LT row.
	seedID := seedCalibreBookWithEdition(t, bookRepo, editions, "Foundation", "Isaac Asimov", "9780553293357", "epub")
	pre, err := bookRepo.GetByID(ctx, seedID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if pre.PageCount != 0 {
		t.Fatalf("pre-condition: pageCount = %d, want 0", pre.PageCount)
	}

	// Import an LT TSV that carries a Pages value.
	tsv := "Title\tAuthor\tISBNs\tPages\n" +
		"Foundation\tIsaac Asimov\t9780553293357\t256\n"
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("import TSV: %v", err)
	}

	post, err := bookRepo.GetByID(ctx, seedID)
	if err != nil {
		t.Fatalf("post GetByID: %v", err)
	}
	if post.PageCount != 256 {
		t.Errorf("pageCount after LT fold = %d, want 256 (M-2: MergeBlankFields must fill blank)", post.PageCount)
	}
}

// TestDedupe_IdempotentResync: attaching the same LibraryThing edition
// twice must not duplicate editions and must leave media_type unchanged.
func TestDedupe_IdempotentResync(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	svc, _, editions, bookRepo := newTestImportServiceWithEditions(t)

	tsv := buildLibraryThingTSV("Foundation", "Isaac Asimov", "9780553293357")
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt1.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("import 1: %v", err)
	}
	if _, err := svc.ImportLibraryThingTSVDetailed(ctx, "lt2.tsv", strings.NewReader(tsv)); err != nil {
		t.Fatalf("import 2: %v", err)
	}

	total, err := bookRepo.CountTotal(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if total != 1 {
		t.Errorf("expected 1 book after double import, got %d", total)
	}
	books, _, err := bookRepo.List(ctx, 10, 0, db.BookFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	eds, err := editions.ListByBookID(ctx, books[0].ID)
	if err != nil {
		t.Fatalf("list editions: %v", err)
	}
	if len(eds) != 1 {
		t.Errorf("expected 1 edition after idempotent resync, got %d", len(eds))
	}
}

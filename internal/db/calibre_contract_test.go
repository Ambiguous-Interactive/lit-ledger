package db

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

const (
	calibreContractSlug              = "calibre"
	calibreContractLibraryNamePrefix = "Contract Calibre Library "
	calibreContractPathPrefix        = "/tmp/lit-ledger-contract-calibre/"
	calibreContractBookTitlePrefix   = "Contract Calibre Book "
)

func TestCalibreRepositoryContract(t *testing.T) {
	runRepositoryContract(t, calibreContractSlug, func(t *testing.T, database *DB) {
		cleanCalibreContractTables(t, database)
		t.Cleanup(func() {
			cleanCalibreContractTables(t, database)
		})
		runCalibreRepositoryContract(t, database)
		t.Run("file key completion", func(t *testing.T) {
			testCalibreFileKeyCompletion(t, database)
		})
		t.Run("split a verified copy", func(t *testing.T) {
			testCalibreCopySplit(t, database)
		})
		t.Run("format hash upgrade", func(t *testing.T) {
			testCalibreFormatHashUpgrade(t, database.Dialect().Name())
		})
	})
}

func cleanCalibreContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, calibreContractSlug, "")

	ctx := context.Background()
	cleanups := []struct {
		query string
		args  []any
	}{
		{query: "DELETE FROM calibre_libraries WHERE library_path LIKE ?", args: []any{calibreContractPathPrefix + "%"}},
		{query: "DELETE FROM books WHERE title LIKE ?", args: []any{calibreContractBookTitlePrefix + "%"}},
		{query: "DELETE FROM libraries WHERE name LIKE ?", args: []any{calibreContractLibraryNamePrefix + "%"}},
	}
	for _, cleanup := range cleanups {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract prefixes are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning calibre contract table with %q: %v", query, err)
		}
	}
}

func runCalibreRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewCalibreRepository(database)
	libraryRepo := NewLibraryRepository(database)

	t.Run("persistent Calibre sources and contested keys", func(t *testing.T) {
		books := NewBookRepository(database)
		sourceKey := "contract-calibre-source"
		workKey := "contract-calibre-work"
		newBook := func(label string) *models.Book {
			return &models.Book{
				Title:  calibreContractBookTitlePrefix + label,
				Source: "calibre", LibraryID: models.DefaultLibraryID,
			}
		}
		first, err := books.CreateCalibreImport(ctx, newBook("Stable Source"), workKey, sourceKey, nil, nil)
		if err != nil {
			t.Fatal(err)
		}

		before, err := books.CountTotal(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, conflict := range []struct{ workKey, sourceKey string }{
			{workKey: workKey, sourceKey: "contract-other-source"},
			{workKey: "contract-other-work", sourceKey: sourceKey},
		} {
			if _, err := books.CreateCalibreImport(ctx, newBook("Conflicting Source"), conflict.workKey, conflict.sourceKey, nil, nil); !errors.Is(err, ErrDuplicate) {
				t.Fatalf("conflicting Calibre book creation = %v, want a uniqueness error", err)
			}
		}
		for _, link := range []struct {
			sourceKey string
			authors   []int64
			tags      []int64
		}{
			{sourceKey: "contract-calibre-missing-author", authors: []int64{-1}},
			{sourceKey: "contract-calibre-missing-tag", tags: []int64{-1}},
		} {
			if _, err := books.CreateCalibreImport(ctx, newBook("Failed Link"), link.sourceKey, link.sourceKey, link.authors, link.tags); err == nil {
				t.Fatalf("Calibre creation accepted missing links for %s", link.sourceKey)
			}
			if _, err := books.FindByCalibreSourceKey(ctx, first.LibraryID, link.sourceKey); !errors.Is(err, ErrNotFound) {
				t.Fatalf("failed Calibre link left a source binding: %v", err)
			}
		}
		if count, err := books.CountTotal(ctx); err != nil || count != before {
			t.Fatalf("failed Calibre book creation left %d books, %v, want %d", count, err, before)
		}

		peerID, err := books.Create(ctx, newBook("Source Peer"))
		if err != nil {
			t.Fatal(err)
		}
		if inserted, err := books.BindCalibreSourceKey(ctx, first.LibraryID, peerID, sourceKey, nil, nil); err != nil || inserted {
			t.Fatalf("existing source replaced = %t, %v, want false without error", inserted, err)
		}
		for _, link := range []struct{ authors, tags []int64 }{
			{authors: []int64{-1}},
			{tags: []int64{-1}},
		} {
			const failedBinding = "contract-calibre-failed-binding"
			if _, err := books.BindCalibreSourceKey(ctx, first.LibraryID, peerID, failedBinding, link.authors, link.tags); err == nil {
				t.Fatal("source binding accepted missing initial links")
			}
			if _, err := books.FindByCalibreSourceKey(ctx, first.LibraryID, failedBinding); !errors.Is(err, ErrNotFound) {
				t.Fatalf("failed link left a source binding: %v", err)
			}
		}

		otherLibrary := &models.Library{Name: calibreContractLibraryNamePrefix + "Source Owner"}
		if _, err := libraryRepo.Create(ctx, otherLibrary); err != nil {
			t.Fatal(err)
		}
		if _, err := books.FindByCalibreSourceKey(ctx, otherLibrary.ID, sourceKey); !errors.Is(err, ErrNotFound) {
			t.Fatalf("source lookup crossed owner library: %v", err)
		}
		if _, err := books.BindCalibreSourceKey(ctx, otherLibrary.ID, first.ID, sourceKey, nil, nil); err == nil {
			t.Fatal("source binding accepted a book from another library")
		}
		candidate := newBook("Independent Library Source")
		candidate.LibraryID = otherLibrary.ID
		second, err := books.CreateCalibreImport(ctx, candidate, workKey, sourceKey, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []*models.Book{first, second} {
			stored, err := books.FindByCalibreSourceKey(ctx, want.LibraryID, sourceKey)
			if err != nil || stored.ID != want.ID {
				t.Fatalf("stored source in library %d = %+v, %v, want %d", want.LibraryID, stored, err, want.ID)
			}
		}
		if err := books.Delete(ctx, first.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := books.FindByCalibreSourceKey(ctx, first.LibraryID, sourceKey); !errors.Is(err, ErrNotFound) {
			t.Fatalf("deleted book retained a source binding: %v", err)
		}
	})

	t.Run("unregister only retains verified UUID sources", func(t *testing.T) {
		library := &models.CalibreLibrary{
			Name:        calibreContractLibraryNamePrefix + "Unverified Sources",
			LibraryPath: calibreContractPathPrefix + "unverified",
		}
		if _, err := repo.CreateLibrary(ctx, library); err != nil {
			t.Fatal(err)
		}
		books := NewBookRepository(database)
		bookID, err := books.Create(ctx, &models.Book{
			Title:  calibreContractBookTitlePrefix + "Unverified Source",
			Source: "calibre", LibraryID: library.OwnerLibraryID,
		})
		if err != nil {
			t.Fatal(err)
		}
		const uuid = "unverified-uuid"
		for _, sourceID := range []int64{1, 2} {
			mapping := &models.CalibreBookMapping{
				LibraryID: library.ID, CalibreBookID: sourceID, BookID: bookID, SourceBookUUID: uuid,
			}
			if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
				t.Fatal(err)
			}
			if sourceID == 2 {
				if err := repo.WithdrawMappedAssets(ctx, mapping.ID, library.LibraryPath); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := repo.DeleteLibrary(ctx, library.ID); err != nil {
			t.Fatal(err)
		}
		root, err := NormalizeCalibreSourceRoot(library.LibraryPath)
		if err != nil {
			t.Fatal(err)
		}
		for _, sourceID := range []int64{1, 2} {
			if _, err := books.FindByCalibreSourceKey(ctx, library.OwnerLibraryID, CalibreSourceKey(root, sourceID, uuid)); !errors.Is(err, ErrNotFound) {
				t.Fatalf("unverified source %d retained a binding: %v", sourceID, err)
			}
		}
	})

	if database.Dialect().Name() == dialect.NamePostgres {
		t.Run("curation wins a concurrent first Calibre attachment", func(t *testing.T) {
			assertCalibreAttachmentSerializesWithCuration(t, database)
		})
	}

	// --- Library lifecycle ---------------------------------------------

	if _, err := repo.GetLibrary(ctx, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetLibrary(missing) error = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetLibraryByPath(ctx, calibreContractPathPrefix+"missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetLibraryByPath(missing) error = %v, want ErrNotFound", err)
	}

	ownerLibrary := &models.Library{Name: calibreContractLibraryNamePrefix + "Owner"}
	if _, err := libraryRepo.Create(ctx, ownerLibrary); err != nil {
		t.Fatalf("Create(owner library) returned error: %v", err)
	}
	lastSync := models.FromUnixMilli(1_700_000_010_000)
	alpha := &models.CalibreLibrary{
		OwnerLibraryID: ownerLibrary.ID,
		Name:           calibreContractLibraryNamePrefix + "Alpha",
		LibraryPath:    calibreContractPathPrefix + "alpha",
		IsActive:       true,
		LastSyncAt:     &lastSync,
	}
	alphaID, err := repo.CreateLibrary(ctx, alpha)
	if err != nil {
		t.Fatalf("CreateLibrary(alpha) returned error: %v", err)
	}
	if alphaID <= 0 || alpha.ID != alphaID {
		t.Fatalf("CreateLibrary(alpha) IDs = returned %d model %d, want matching > 0", alphaID, alpha.ID)
	}
	assertCalibreLibraryFields(t, repo, alpha)
	assertCalibreLibraryByPath(t, repo, alpha)

	beta := &models.CalibreLibrary{
		Name:        calibreContractLibraryNamePrefix + "Beta",
		LibraryPath: calibreContractPathPrefix + "beta",
		IsActive:    false,
	}
	if _, err := repo.CreateLibrary(ctx, beta); err != nil {
		t.Fatalf("CreateLibrary(beta) returned error: %v", err)
	}
	if beta.OwnerLibraryID != models.DefaultLibraryID {
		t.Fatalf("CreateLibrary(beta) OwnerLibraryID = %d, want default library %d", beta.OwnerLibraryID, models.DefaultLibraryID)
	}

	libraries, err := repo.ListLibraries(ctx)
	if err != nil {
		t.Fatalf("ListLibraries returned error: %v", err)
	}
	assertCalibreLibraryIDsPresent(t, libraries, alpha.ID, beta.ID)

	alpha.Name = calibreContractLibraryNamePrefix + "Alpha Updated"
	alpha.LibraryPath = calibreContractPathPrefix + "alpha-updated"
	alpha.IsActive = false
	alpha.LastSyncAt = nil
	if err := repo.UpdateLibrary(ctx, alpha); err != nil {
		t.Fatalf("UpdateLibrary(alpha) returned error: %v", err)
	}
	assertCalibreLibraryFields(t, repo, alpha)
	assertCalibreLibraryLastSyncNull(t, database, alpha.ID)

	alpha.OwnerLibraryID = 0
	if err := repo.UpdateLibrary(ctx, alpha); err != nil {
		t.Fatalf("UpdateLibrary(alpha with unset OwnerLibraryID) returned error: %v", err)
	}
	if alpha.OwnerLibraryID != ownerLibrary.ID {
		t.Fatalf("UpdateLibrary(alpha with unset OwnerLibraryID) model OwnerLibraryID = %d, want preserved %d", alpha.OwnerLibraryID, ownerLibrary.ID)
	}
	gotLibrary, err := repo.GetLibrary(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("GetLibrary(alpha after unset-OwnerLibraryID update) returned error: %v", err)
	}
	if gotLibrary.OwnerLibraryID != ownerLibrary.ID {
		t.Fatalf("UpdateLibrary(alpha with unset OwnerLibraryID) persisted OwnerLibraryID = %d, want preserved %d", gotLibrary.OwnerLibraryID, ownerLibrary.ID)
	}

	newSyncAt := models.FromUnixMilli(1_700_000_011_000)
	if err := repo.UpdateLastSyncAt(ctx, alpha.ID, newSyncAt); err != nil {
		t.Fatalf("UpdateLastSyncAt(alpha) returned error: %v", err)
	}
	gotAlpha, err := repo.GetLibrary(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("GetLibrary(alpha after UpdateLastSyncAt) returned error: %v", err)
	}
	if gotAlpha.LastSyncAt == nil || gotAlpha.LastSyncAt.Time.UnixMilli() != newSyncAt.Time.UnixMilli() {
		t.Fatalf("LastSyncAt = %+v, want %d", gotAlpha.LastSyncAt, newSyncAt.Time.UnixMilli())
	}

	missingLib := *alpha
	missingLib.ID = -1
	if err := repo.UpdateLibrary(ctx, &missingLib); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateLibrary(missing) error = %v, want ErrNotFound", err)
	}
	if err := repo.UpdateLastSyncAt(ctx, -1, newSyncAt); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateLastSyncAt(missing) error = %v, want ErrNotFound", err)
	}

	// --- Sync logs ------------------------------------------------------

	if logs, total, err := repo.ListSyncLogs(ctx, alpha.ID, 20, 0); err != nil {
		t.Fatalf("ListSyncLogs(empty) returned error: %v", err)
	} else if len(logs) != 0 || total != 0 {
		t.Fatalf("ListSyncLogs(empty) = len %d total %d, want 0/0", len(logs), total)
	}

	startOne := models.FromUnixMilli(1_700_000_020_000)
	completedOne := models.FromUnixMilli(1_700_000_021_000)
	firstLog := &models.CalibreSyncLog{
		LibraryID:    alpha.ID,
		Status:       "completed",
		BooksAdded:   1,
		BooksUpdated: 2,
		BooksSkipped: 3,
		ErrorMessage: "first warning",
		StartedAt:    startOne,
		CompletedAt:  &completedOne,
	}
	firstLogID, err := repo.CreateSyncLog(ctx, firstLog)
	if err != nil {
		t.Fatalf("CreateSyncLog(first) returned error: %v", err)
	}
	if firstLogID <= 0 || firstLog.ID != firstLogID {
		t.Fatalf("CreateSyncLog(first) IDs = returned %d model %d, want matching > 0", firstLogID, firstLog.ID)
	}
	assertCalibreSyncLogErrorNotNull(t, database, firstLog.ID)
	assertCalibreSyncLogCompletedAtNotNull(t, database, firstLog.ID)

	secondLog := &models.CalibreSyncLog{
		LibraryID: alpha.ID,
		StartedAt: models.FromUnixMilli(1_700_000_030_000),
	}
	if _, err := repo.CreateSyncLog(ctx, secondLog); err != nil {
		t.Fatalf("CreateSyncLog(second default) returned error: %v", err)
	}
	if secondLog.Status != "running" {
		t.Fatalf("CreateSyncLog default status = %q, want running", secondLog.Status)
	}
	assertCalibreSyncLogErrorNull(t, database, secondLog.ID)
	assertCalibreSyncLogCompletedAtNull(t, database, secondLog.ID)

	secondCompleted := models.FromUnixMilli(1_700_000_031_000)
	secondLog.Status = "completed"
	secondLog.BooksAdded = 4
	secondLog.ErrorMessage = ""
	secondLog.CompletedAt = &secondCompleted
	secondLog.TitleConflicts = []models.CalibreTitleConflict{
		{CalibreBookID: 501, BookID: 42, SourceTitle: "Édition corrigée", CatalogTitle: "Curator title"},
	}
	if err := repo.UpdateSyncLog(ctx, secondLog); err != nil {
		t.Fatalf("UpdateSyncLog(second) returned error: %v", err)
	}
	assertCalibreSyncLogErrorNull(t, database, secondLog.ID)
	assertCalibreSyncLogCompletedAtNotNull(t, database, secondLog.ID)
	missingLog := *secondLog
	missingLog.ID = -1
	if err := repo.UpdateSyncLog(ctx, &missingLog); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateSyncLog(missing) error = %v, want ErrNotFound", err)
	}

	page, total, err := repo.ListSyncLogs(ctx, alpha.ID, 1, 0)
	if err != nil {
		t.Fatalf("ListSyncLogs(page 1) returned error: %v", err)
	}
	if total != 2 || len(page) != 1 || page[0].ID != secondLog.ID {
		t.Fatalf("ListSyncLogs(page 1) = len %d total %d ids %+v, want latest second log", len(page), total, syncLogIDs(page))
	}
	if !reflect.DeepEqual(page[0].TitleConflicts, secondLog.TitleConflicts) {
		t.Fatalf("title conflicts = %+v, want %+v", page[0].TitleConflicts, secondLog.TitleConflicts)
	}
	page, total, err = repo.ListSyncLogs(ctx, alpha.ID, 1, 1)
	if err != nil {
		t.Fatalf("ListSyncLogs(page 2) returned error: %v", err)
	}
	if total != 2 || len(page) != 1 || page[0].ID != firstLog.ID {
		t.Fatalf("ListSyncLogs(page 2) = len %d total %d ids %+v, want first log", len(page), total, syncLogIDs(page))
	}

	t.Run("current conflicts follow completed sync IDs", func(t *testing.T) {
		library := &models.CalibreLibrary{
			Name:        "Conflict order",
			LibraryPath: "/tmp/calibre-contract-conflict-order",
			IsActive:    true,
		}
		if _, err := repo.CreateLibrary(ctx, library); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := repo.DeleteLibrary(ctx, library.ID); err != nil {
				t.Error(err)
			}
		})
		if conflicts, err := repo.CurrentTitleConflicts(ctx, library.ID); err != nil || len(conflicts) != 0 {
			t.Fatalf("current conflicts before the first sync = %+v, err=%v", conflicts, err)
		}
		conflict := models.CalibreTitleConflict{
			CalibreBookID: 1, BookID: 1, SourceTitle: "Source title", CatalogTitle: "Catalog title",
		}
		for _, log := range []models.CalibreSyncLog{
			{Status: "completed", StartedAt: startOne, TitleConflicts: []models.CalibreTitleConflict{conflict}},
			{Status: "completed", StartedAt: models.FromUnixMilli(startOne.Time.UnixMilli() - 1_000)},
			{Status: "failed", StartedAt: startOne, TitleConflicts: []models.CalibreTitleConflict{conflict}},
		} {
			log.LibraryID = library.ID
			if _, err := repo.CreateSyncLog(ctx, &log); err != nil {
				t.Fatal(err)
			}
		}
		conflicts, err := repo.CurrentTitleConflicts(ctx, library.ID)
		if err != nil || len(conflicts) != 0 {
			t.Fatalf("current conflicts = %+v, err=%v, want the clean later completed sync", conflicts, err)
		}
	})

	// --- Books, mappings, digital files --------------------------------

	bookAlphaID := createCalibreContractBook(t, database, "Alpha")
	bookBetaID := createCalibreContractBook(t, database, "Beta")
	editionID := createCalibreContractEdition(t, database, bookAlphaID)

	hashA := strings.Repeat("a", 64)
	dfID, err := repo.InsertDigitalFileForEdition(ctx, editionID, "alpha/book.epub", hashA, 1001)
	if err != nil {
		t.Fatalf("InsertDigitalFileForEdition(hash) returned error: %v", err)
	}
	if dfID <= 0 {
		t.Fatalf("InsertDigitalFileForEdition id = %d, want > 0", dfID)
	}
	assertDigitalFileHashNotNull(t, database, dfID)
	dfNoHashID, err := repo.InsertDigitalFileForEdition(ctx, editionID, "alpha/no-hash.epub", "", 1002)
	if err != nil {
		t.Fatalf("InsertDigitalFileForEdition(no hash) returned error: %v", err)
	}
	assertDigitalFileHashNull(t, database, dfNoHashID)
	if _, err := repo.InsertDigitalFileForEdition(ctx, editionID, "alpha/bad.epub", strings.Repeat("Z", 64), 1002); err == nil {
		t.Fatal("InsertDigitalFileForEdition accepted bad hash, want validation error")
	}

	hashB := strings.Repeat("b", 64)
	if err := repo.UpdateDigitalFileHash(ctx, dfID, hashB); err != nil {
		t.Fatalf("UpdateDigitalFileHash(hashB) returned error: %v", err)
	}
	if err := repo.UpdateDigitalFileHash(ctx, -1, hashB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateDigitalFileHash(missing) error = %v, want ErrNotFound", err)
	}

	mapping := &models.CalibreBookMapping{
		LibraryID:     alpha.ID,
		CalibreBookID: 501,
		BookID:        bookAlphaID,
		LastSyncAt:    models.FromUnixMilli(1_700_000_040_000),
	}
	mappingID, err := repo.CreateBookMapping(ctx, mapping)
	if err != nil {
		t.Fatalf("CreateBookMapping(mapping) returned error: %v", err)
	}
	if mappingID <= 0 || mapping.ID != mappingID {
		t.Fatalf("CreateBookMapping IDs = returned %d model %d, want matching > 0", mappingID, mapping.ID)
	}
	assertBookMappingByCalibreID(t, repo, mapping)
	assertBookMappingByBookID(t, repo, mapping)
	updatedMappingSync := models.FromUnixMilli(1_700_000_041_000)
	if err := repo.UpdateBookMappingLastSync(ctx, mapping.ID, updatedMappingSync); err != nil {
		t.Fatalf("UpdateBookMappingLastSync(mapping) returned error: %v", err)
	}
	gotMapping, err := repo.GetBookMappingByBookID(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("GetBookMappingByBookID(alpha after update) returned error: %v", err)
	}
	if gotMapping.LastSyncAt.Time.UnixMilli() != updatedMappingSync.Time.UnixMilli() {
		t.Fatalf("mapping LastSyncAt = %d, want %d", gotMapping.LastSyncAt.Time.UnixMilli(), updatedMappingSync.Time.UnixMilli())
	}
	if _, err := repo.GetBookMappingByCalibreID(ctx, alpha.ID, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetBookMappingByCalibreID(missing) error = %v, want ErrNotFound", err)
	}
	mappings, err := repo.ListBookMappings(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("ListBookMappings(alpha) returned error: %v", err)
	}
	if len(mappings) != 1 || mappings[0].ID != mapping.ID {
		t.Fatalf("ListBookMappings(alpha) = %+v, want mapping %d", mappings, mapping.ID)
	}

	t.Run("recover cover on a withdrawn root", func(t *testing.T) {
		library := &models.CalibreLibrary{
			Name: calibreContractLibraryNamePrefix + "Cover recovery", LibraryPath: calibreContractPathPrefix + "cover-recovery",
			IsActive: true,
		}
		if _, err := repo.CreateLibrary(ctx, library); err != nil {
			t.Fatal(err)
		}
		bookID := createCalibreContractBook(t, database, "Recover cover")
		bookRepo := NewBookRepository(database)
		book, err := bookRepo.GetByID(ctx, bookID)
		if err != nil {
			t.Fatal(err)
		}
		const oldCover, cover, uuid = "old/cover.jpg", "moved/cover.jpg", "recover-cover-uuid"
		book.CoverImagePath = oldCover
		if err := bookRepo.Update(ctx, book); err != nil {
			t.Fatal(err)
		}
		mapping := &models.CalibreBookMapping{LibraryID: library.ID, CalibreBookID: 555, BookID: bookID, SourceBookUUID: uuid}
		if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatal(err)
		}
		formats := []CalibreFormatAsset{{
			Format: "epub", EditionFormat: "epub", Path: "moved/book.epub", Hash: strings.Repeat("6", 64), Size: 123,
		}}
		if _, _, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, library.LibraryPath, book.Title, uuid, cover, formats, CalibreSourceFields{}); err != nil {
			t.Fatal(err)
		}
		if err := repo.WithdrawMappedAssets(ctx, mapping.ID, library.LibraryPath); err != nil {
			t.Fatal(err)
		}
		if err := repo.RecoverLegacyCover(ctx, library, mapping.CalibreBookID, bookID, uuid, oldCover, cover); err != nil {
			t.Fatal(err)
		}
		book.CoverImageURL = "https://example.test/cover.jpg"
		if err := bookRepo.UpdateSourceMerge(ctx, book); err != nil {
			t.Fatal(err)
		}
		updated, err := bookRepo.GetByID(ctx, bookID)
		if err != nil || updated.CoverImageURL != "" || updated.CoverImagePath != cover {
			t.Fatalf("source merge changed the selected cover: %+v, err=%v", updated, err)
		}
		locations, managed, err := repo.ListMediaLocations(ctx, bookID, "", cover, "", 0)
		if err != nil || !managed || !reflect.DeepEqual(locations, []CalibreMediaLocation{{Root: library.LibraryPath, Path: cover}}) {
			t.Fatalf("recovered cover = %+v, managed=%v, err=%v", locations, managed, err)
		}
		locations, managed, err = repo.ListMediaLocations(ctx, bookID, "epub", "", "", 0)
		if err != nil || !managed || len(locations) != 0 {
			t.Fatalf("cover recovery published unverified formats: %+v, managed=%v, err=%v", locations, managed, err)
		}
		if _, _, _, _, err := repo.RefreshMappedBook(ctx, mapping.ID, library.LibraryPath, book.Title, uuid, cover, formats, CalibreSourceFields{}); err != nil {
			t.Fatal(err)
		}
		locations, managed, err = repo.ListMediaLocations(ctx, bookID, "epub", "", "", 0)
		want := []CalibreMediaLocation{{Root: library.LibraryPath, Path: formats[0].Path, Size: formats[0].Size}}
		if err != nil || !managed || !reflect.DeepEqual(locations, want) {
			t.Fatalf("reverified formats = %+v, want %+v, managed=%v, err=%v", locations, want, managed, err)
		}
		if err := repo.DeleteBookMapping(ctx, mapping.ID); err != nil {
			t.Fatal(err)
		}
		afterDelete, err := bookRepo.GetByID(ctx, bookID)
		if err != nil || afterDelete.CoverImagePath != "" || afterDelete.CoverGeneration != updated.CoverGeneration+1 {
			t.Fatalf("mapping deletion did not clear and invalidate the selected cover: %+v, err=%v", afterDelete, err)
		}
		afterDelete.CoverImagePath = oldCover
		if err := bookRepo.Update(ctx, afterDelete); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatal(err)
		}
		if err := repo.RecoverLegacyCover(ctx, library, mapping.CalibreBookID, bookID, uuid, oldCover, cover); err != nil {
			t.Fatal(err)
		}
		// An older binary can edit the saved path without clearing the new selection column.
		const curatorCover = "curator/cover.jpg"
		query := database.Dialect().RewritePlaceholders("UPDATE books SET cover_image_path = ? WHERE id = ?")
		//#nosec G701 -- curator path and book ID are bound parameters
		if _, err := database.Writer().ExecContext(ctx, query, curatorCover, bookID); err != nil {
			t.Fatal(err)
		}
		if err := repo.DeleteBookMapping(ctx, mapping.ID); err != nil {
			t.Fatal(err)
		}
		curated, err := bookRepo.GetByID(ctx, bookID)
		if err != nil || curated.CoverImagePath != curatorCover || curated.CoverGeneration != afterDelete.CoverGeneration {
			t.Fatalf("mapping deletion changed the curator cover: %+v, err=%v", curated, err)
		}
	})

	t.Run("refresh title", func(t *testing.T) {
		catalogTitle := calibreContractBookTitlePrefix + "Refresh"
		bookID := createCalibreContractBook(t, database, "Refresh")
		refreshMapping := &models.CalibreBookMapping{
			LibraryID: beta.ID, CalibreBookID: 777, BookID: bookID,
		}
		if _, err := repo.CreateBookMapping(ctx, refreshMapping); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := repo.DeleteBookMapping(ctx, refreshMapping.ID); err != nil {
				t.Error(err)
			}
		})
		newTitle := calibreContractBookTitlePrefix + "Corrected Refresh"
		const sourceUUID = "source-book-uuid"
		got, _, _, err := repo.RefreshMappedTitle(ctx, refreshMapping.ID, newTitle, sourceUUID, CalibreSourceFields{})
		if err != nil || got.Updated || got.Conflict == nil || got.Conflict.CatalogTitle != catalogTitle {
			t.Fatalf("refresh legacy mismatch = %+v, err=%v", got, err)
		}
		got, _, _, err = repo.RefreshMappedTitle(ctx, refreshMapping.ID, catalogTitle, sourceUUID, CalibreSourceFields{})
		if err != nil || got.Updated || got.Conflict != nil {
			t.Fatalf("establish baseline = %+v, err=%v", got, err)
		}
		got, _, _, err = repo.RefreshMappedTitle(ctx, refreshMapping.ID, newTitle, sourceUUID, CalibreSourceFields{})
		if err != nil || !got.Updated || got.Conflict != nil {
			t.Fatalf("refresh mapped title = %+v, err=%v", got, err)
		}
		refreshed, err := NewBookRepository(database).GetByID(ctx, bookID)
		if err != nil || refreshed.Title != newTitle {
			t.Fatalf("read refreshed book = %+v, err=%v", refreshed, err)
		}
	})

	t.Run("refresh assets", func(t *testing.T) {
		assetLibrary := &models.CalibreLibrary{Name: calibreContractLibraryNamePrefix + "Assets", LibraryPath: calibreContractPathPrefix + "assets", IsActive: true}
		if _, err := repo.CreateLibrary(ctx, assetLibrary); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := repo.DeleteLibrary(ctx, assetLibrary.ID); err != nil {
				t.Error(err)
			}
		})
		bookID := createCalibreContractBook(t, database, "Asset refresh")
		mapping := &models.CalibreBookMapping{LibraryID: assetLibrary.ID, CalibreBookID: 778, BookID: bookID, SourceBookUUID: "asset-uuid"}
		if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatal(err)
		}
		legacyLibrary := &models.CalibreLibrary{
			Name: calibreContractLibraryNamePrefix + "Unscoped overlap", LibraryPath: calibreContractPathPrefix + "unscoped-overlap", IsActive: true,
		}
		if _, err := repo.CreateLibrary(ctx, legacyLibrary); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := repo.DeleteLibrary(ctx, legacyLibrary.ID); err != nil {
				t.Error(err)
			}
		})
		if _, err := repo.CreateBookMapping(ctx, &models.CalibreBookMapping{
			LibraryID: legacyLibrary.ID, CalibreBookID: 888, BookID: bookID,
		}); err != nil {
			t.Fatal(err)
		}
		legacyPath := "old/book.epub"
		legacyLocations, mapped, err := repo.ListMediaLocations(ctx, bookID, "epub", "", legacyPath, 99)
		wantLegacy := []CalibreMediaLocation{
			{Root: assetLibrary.LibraryPath, Path: legacyPath, Size: 99},
			{Root: legacyLibrary.LibraryPath, Path: legacyPath, Size: 99},
		}
		if err != nil || !mapped || !reflect.DeepEqual(legacyLocations, wantLegacy) {
			t.Fatalf("wholly legacy locations = %+v, mapped=%v, err=%v", legacyLocations, mapped, err)
		}
		editionID := createCalibreContractEdition(t, database, bookID)
		oldHash, newHash := strings.Repeat("7", 64), strings.Repeat("8", 64)
		fileID, err := repo.InsertDigitalFileForEdition(ctx, editionID, "old/book.epub", oldHash, mapping.CalibreBookID)
		if err != nil {
			t.Fatal(err)
		}
		bookRepo := NewBookRepository(database)
		book, err := bookRepo.GetByID(ctx, bookID)
		if err != nil {
			t.Fatal(err)
		}
		book.CoverImagePath = "old/cover.jpg"
		if err := bookRepo.Update(ctx, book); err != nil {
			t.Fatal(err)
		}
		format := CalibreFormatAsset{Format: "epub", EditionFormat: "epub", Path: "new/renamed.epub", Hash: newHash, Size: 100}
		for _, wantChanged := range []bool{true, false} {
			_, _, _, changed, err := repo.RefreshMappedBook(ctx, mapping.ID, assetLibrary.LibraryPath, book.Title, mapping.SourceBookUUID, "new/cover.jpg", []CalibreFormatAsset{format}, CalibreSourceFields{})
			if err != nil || changed != wantChanged {
				t.Fatalf("asset refresh changed = %v, err = %v, want changed = %v", changed, err, wantChanged)
			}
		}
		query := database.Dialect().RewritePlaceholders(`SELECT edition_id, file_path, file_hash FROM digital_files WHERE id = ?`)
		var gotEditionID int64
		var gotPath, gotHash string
		//#nosec G701 -- file identifier is bound
		if err := database.Reader().QueryRowContext(ctx, query, fileID).Scan(&gotEditionID, &gotPath, &gotHash); err != nil {
			t.Fatal(err)
		}
		if gotEditionID != editionID || gotPath != format.Path || gotHash != newHash {
			t.Fatalf("refreshed legacy file = edition %d, path %q, hash %q", gotEditionID, gotPath, gotHash)
		}
		book, err = bookRepo.GetByID(ctx, bookID)
		if err != nil || book.CoverImagePath != "new/cover.jpg" {
			t.Fatalf("refreshed cover = %+v, err = %v", book, err)
		}
		locations, mapped, err := repo.ListMediaLocations(ctx, bookID, format.Format, "", "old/book.epub", 99)
		want := []CalibreMediaLocation{{Root: assetLibrary.LibraryPath, Path: format.Path, Size: format.Size}}
		if err != nil || !mapped || !reflect.DeepEqual(locations, want) {
			t.Fatalf("mapped locations = %+v, mapped=%v, err=%v", locations, mapped, err)
		}

		// A later observation at a new root omits both files. Even if the
		// old relative coordinates exist at that root, no lookup can use them.
		assetLibrary.LibraryPath = calibreContractPathPrefix + "asset-root-moved"
		assetLibrary.IsActive = false
		if err := repo.UpdateLibrary(ctx, assetLibrary); err != nil {
			t.Fatal(err)
		}
		_, _, _, changed, err := repo.RefreshMappedBook(ctx, mapping.ID, assetLibrary.LibraryPath, book.Title, mapping.SourceBookUUID, "", nil, CalibreSourceFields{})
		if err != nil || !changed {
			t.Fatalf("inactive-library asset refresh changed = %v, err = %v", changed, err)
		}
		assetLibrary.IsActive = true
		if err := repo.UpdateLibrary(ctx, assetLibrary); err != nil {
			t.Fatal(err)
		}
		assertNoMappedAsset := func(format, cover string) {
			t.Helper()
			locations, managed, err := repo.ListMediaLocations(ctx, bookID, format, cover, "old/book.epub", 99)
			if err != nil || !managed || len(locations) != 0 {
				t.Fatalf("withdrawn media format=%q cover=%q: locations = %+v, managed=%v, err=%v", format, cover, locations, managed, err)
			}
		}
		assertNoMappedAsset(format.Format, "")
		assertNoMappedAsset("", book.CoverImagePath)

		// An unsuccessful format write rolls back a simultaneous title
		// correction. A valid later observation reuses the existing file ID
		// and can move the catalog cover after availability was lost.
		newTitle := book.Title + " corrected"
		invalid := format
		invalid.Hash = "invalid"
		_, _, _, _, err = repo.RefreshMappedBook(ctx, mapping.ID, assetLibrary.LibraryPath, newTitle, mapping.SourceBookUUID, "returned/cover.jpg", []CalibreFormatAsset{invalid}, CalibreSourceFields{})
		if err == nil {
			t.Fatal("expected failure from invalid format hash")
		}
		if got, err := bookRepo.GetByID(ctx, bookID); err != nil || got.Title != book.Title {
			t.Fatalf("failed refresh left book %+v, err=%v", got, err)
		}

		format.Path = "returned/renamed.epub"
		title, _, _, changed, err := repo.RefreshMappedBook(ctx, mapping.ID, assetLibrary.LibraryPath, newTitle, mapping.SourceBookUUID, "returned/cover.jpg", []CalibreFormatAsset{format}, CalibreSourceFields{})
		if err != nil || !changed || !title.Updated {
			t.Fatalf("restoring assets and changing title returned %+v, changed=%v, err=%v", title, changed, err)
		}
		//#nosec G701 -- file identifier is bound
		if err := database.Reader().QueryRowContext(ctx, query, fileID).Scan(&gotEditionID, &gotPath, &gotHash); err != nil {
			t.Fatal(err)
		}
		if gotEditionID != editionID || gotPath != format.Path || gotHash != newHash {
			t.Fatalf("restored file = edition %d, path %q, hash %q", gotEditionID, gotPath, gotHash)
		}
		if got, err := bookRepo.GetByID(ctx, bookID); err != nil || got.CoverImagePath != "returned/cover.jpg" {
			t.Fatalf("restored cover left book %+v, err=%v", got, err)
		}
		assetLibrary.OwnerLibraryID = ownerLibrary.ID
		if err := repo.UpdateLibrary(ctx, assetLibrary); err != nil {
			t.Fatal(err)
		}
		assertNoMappedAsset(format.Format, "")
	})

	t.Run("resolve a uniquely attributable legacy copy alongside tracked assets", func(t *testing.T) {
		bookID := createCalibreContractBook(t, database, "Mixed asset locations")
		newSource := func(name string, calibreBookID int64, uuid string) (*models.CalibreLibrary, *models.CalibreBookMapping) {
			t.Helper()
			source := &models.CalibreLibrary{
				Name: calibreContractLibraryNamePrefix + name, LibraryPath: calibreContractPathPrefix + name, IsActive: true,
			}
			if _, err := repo.CreateLibrary(ctx, source); err != nil {
				t.Fatal(err)
			}
			mapping := &models.CalibreBookMapping{
				LibraryID: source.ID, CalibreBookID: calibreBookID, BookID: bookID, SourceBookUUID: uuid,
			}
			if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
				t.Fatal(err)
			}
			return source, mapping
		}
		legacySource, legacyMapping := newSource("Legacy EPUB", 781, "")
		trackedSource, trackedMapping := newSource("Tracked PDF", 782, "tracked-pdf-uuid")
		editionID := createCalibreContractEdition(t, database, bookID)
		if _, err := repo.InsertDigitalFileForEdition(ctx, editionID, "actual/legacy.EPUB", strings.Repeat("a1", 32), legacyMapping.CalibreBookID); err != nil {
			t.Fatal(err)
		}
		format := CalibreFormatAsset{Format: "pdf", EditionFormat: "pdf", Path: "tracked/book.pdf", Hash: strings.Repeat("b1", 32), Size: 100}
		if _, _, _, _, err := repo.RefreshMappedBook(ctx, trackedMapping.ID, trackedSource.LibraryPath, calibreContractBookTitlePrefix+"Mixed asset locations",
			trackedMapping.SourceBookUUID, "", []CalibreFormatAsset{format}, CalibreSourceFields{}); err != nil {
			t.Fatal(err)
		}

		assertLocations := func(format string, want []CalibreMediaLocation) {
			t.Helper()
			locations, managed, err := repo.ListMediaLocations(ctx, bookID, format, "", "summary/other.epub", 99)
			if err != nil || !managed || !reflect.DeepEqual(locations, want) {
				t.Fatalf("locations for %q = %+v, managed=%v, err=%v, want %+v", format, locations, managed, err, want)
			}
		}
		assertLocations("pdf", []CalibreMediaLocation{{Root: trackedSource.LibraryPath, Path: format.Path, Size: format.Size}})
		assertLocations("epub", []CalibreMediaLocation{{Root: legacySource.LibraryPath, Path: "actual/legacy.EPUB", ExpectedHash: strings.Repeat("a1", 32)}})

		newSource("Ambiguous legacy EPUB", legacyMapping.CalibreBookID, "")
		assertLocations("epub", nil)
	})

	t.Run("verify legacy asset source", func(t *testing.T) {
		bookID := createCalibreContractBook(t, database, "Legacy assets")
		title := calibreContractBookTitlePrefix + "Legacy assets"
		mapping := &models.CalibreBookMapping{LibraryID: beta.ID, CalibreBookID: 779, BookID: bookID, SourceTitleBaseline: &title}
		if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatal(err)
		}
		format := CalibreFormatAsset{Format: "epub", EditionFormat: "epub", Path: "legacy/book.epub", Hash: strings.Repeat("9", 64), Size: 100}
		newUUID := "upstream-uuid"
		started := models.Now()
		for _, tc := range []struct {
			status         string
			matchingHashes []string
			wantBinding    bool
		}{
			{status: "failed", matchingHashes: []string{format.Hash}},
			{status: "completed"},
			{status: "completed", matchingHashes: []string{format.Hash}, wantBinding: true},
		} {
			log := &models.CalibreSyncLog{LibraryID: beta.ID, StartedAt: started, Status: tc.status}
			if _, err := repo.CreateSyncLog(ctx, log); err != nil {
				t.Fatal(err)
			}
			if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
				SyncLogID: log.ID, LibraryID: beta.ID, CalibreBookID: mapping.CalibreBookID,
				BookID: &bookID, ObservedAt: started, FileHash: &format.Hash, MatchingFileHashes: tc.matchingHashes,
			}); err != nil {
				t.Fatal(err)
			}
			changedTitle, _, _, changedAssets, err := repo.RefreshMappedBook(ctx, mapping.ID, beta.LibraryPath, title, newUUID, "", []CalibreFormatAsset{format}, CalibreSourceFields{})
			if err != nil || changedTitle.Updated {
				t.Fatalf("%s history returned title %+v, err=%v", tc.status, changedTitle, err)
			}
			after, err := repo.GetBookMappingByCalibreID(ctx, beta.ID, mapping.CalibreBookID)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.wantBinding {
				if changedTitle.Conflict == nil || !changedTitle.Conflict.SourceIdentityChanged || changedAssets || after.SourceBookUUID != "" {
					t.Fatalf("unverified history bound a same-title observation: title=%+v, assets=%v, mapping=%+v", changedTitle, changedAssets, after)
				}
			} else if changedTitle.Conflict != nil || !changedAssets || after.SourceBookUUID != newUUID {
				t.Fatalf("completed history did not prove the source: title=%+v, assets=%v, mapping=%+v", changedTitle, changedAssets, after)
			}
		}
	})

	// --- Presence, tombstones, overlap, versions -----------------------

	latestSync := secondLog.ID
	bookPtr := bookAlphaID
	presenceWithHash := &models.CalibreBookPresence{
		SyncLogID:     latestSync,
		LibraryID:     alpha.ID,
		CalibreBookID: 501,
		BookID:        &bookPtr,
		FileHash:      &hashB,
		ObservedAt:    models.FromUnixMilli(1_700_000_032_000),
	}
	if err := repo.CreateBookPresence(ctx, presenceWithHash); err != nil {
		t.Fatalf("CreateBookPresence(with hash) returned error: %v", err)
	}
	if presenceWithHash.ID <= 0 {
		t.Fatalf("CreateBookPresence ID = %d, want > 0", presenceWithHash.ID)
	}
	assertCalibrePresenceBookIDNotNull(t, database, presenceWithHash.ID)
	assertCalibrePresenceFileHashNotNull(t, database, presenceWithHash.ID)

	firstSeen, err := repo.GetFirstSeenForCalibreBook(ctx, alpha.ID, 501)
	if err != nil {
		t.Fatalf("GetFirstSeenForCalibreBook returned error: %v", err)
	}
	if firstSeen.Time.UnixMilli() != presenceWithHash.ObservedAt.Time.UnixMilli() {
		t.Fatalf("firstSeen = %d, want %d", firstSeen.Time.UnixMilli(), presenceWithHash.ObservedAt.Time.UnixMilli())
	}
	if _, err := repo.GetFirstSeenForCalibreBook(ctx, alpha.ID, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetFirstSeenForCalibreBook(missing) error = %v, want ErrNotFound", err)
	}

	noHashPresence := &models.CalibreBookPresence{
		SyncLogID:     latestSync,
		LibraryID:     alpha.ID,
		CalibreBookID: 502,
		ObservedAt:    models.FromUnixMilli(1_700_000_033_000),
	}
	if err := repo.CreateBookPresence(ctx, noHashPresence); err != nil {
		t.Fatalf("CreateBookPresence(no hash) returned error: %v", err)
	}
	assertCalibrePresenceBookIDNull(t, database, noHashPresence.ID)
	assertCalibrePresenceFileHashNull(t, database, noHashPresence.ID)

	laterRunningLog := &models.CalibreSyncLog{
		LibraryID: alpha.ID,
		Status:    "running",
		StartedAt: models.FromUnixMilli(1_700_000_038_000),
	}
	if _, err := repo.CreateSyncLog(ctx, laterRunningLog); err != nil {
		t.Fatalf("CreateSyncLog(later running) returned error: %v", err)
	}
	if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
		SyncLogID:     laterRunningLog.ID,
		LibraryID:     alpha.ID,
		CalibreBookID: 901,
		ObservedAt:    models.FromUnixMilli(1_700_000_038_100),
	}); err != nil {
		t.Fatalf("CreateBookPresence(later running) returned error: %v", err)
	}
	laterFailedAt := models.FromUnixMilli(1_700_000_039_000)
	laterFailedLog := &models.CalibreSyncLog{
		LibraryID:    alpha.ID,
		Status:       "failed",
		ErrorMessage: "later failure with partial presence",
		StartedAt:    models.FromUnixMilli(1_700_000_038_500),
		CompletedAt:  &laterFailedAt,
	}
	if _, err := repo.CreateSyncLog(ctx, laterFailedLog); err != nil {
		t.Fatalf("CreateSyncLog(later failed) returned error: %v", err)
	}
	if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
		SyncLogID:     laterFailedLog.ID,
		LibraryID:     alpha.ID,
		CalibreBookID: 902,
		ObservedAt:    models.FromUnixMilli(1_700_000_039_100),
	}); err != nil {
		t.Fatalf("CreateBookPresence(later failed) returned error: %v", err)
	}

	lastCompleted, err := repo.ListPresenceForLastCompletedSync(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("ListPresenceForLastCompletedSync(alpha) returned error: %v", err)
	}
	if len(lastCompleted) != 2 {
		t.Fatalf("ListPresenceForLastCompletedSync(alpha) len = %d, want 2", len(lastCompleted))
	}
	if got, want := calibrePresenceSyncLogIDs(lastCompleted), []int64{latestSync, latestSync}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ListPresenceForLastCompletedSync(alpha) sync_log_ids = %v, want %v", got, want)
	}
	if got, want := calibrePresenceCalibreBookIDs(lastCompleted), []int64{501, 502}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ListPresenceForLastCompletedSync(alpha) calibre_book_ids = %v, want %v", got, want)
	}

	rollbackBatch := []*models.CalibreBookPresence{
		{SyncLogID: latestSync, LibraryID: alpha.ID, CalibreBookID: 601, ObservedAt: models.FromUnixMilli(1_700_000_034_000)},
		{SyncLogID: latestSync, LibraryID: alpha.ID, CalibreBookID: 501, ObservedAt: models.FromUnixMilli(1_700_000_035_000)},
	}
	if err := repo.BulkCreateBookPresence(ctx, rollbackBatch); err == nil {
		t.Fatal("BulkCreateBookPresence duplicate batch succeeded, want rollback error")
	}
	lastCompleted, err = repo.ListPresenceForLastCompletedSync(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("ListPresenceForLastCompletedSync(after rollback) returned error: %v", err)
	}
	if len(lastCompleted) != 2 {
		t.Fatalf("presence rows after rollback = %d, want original 2", len(lastCompleted))
	}
	if got, want := calibrePresenceCalibreBookIDs(lastCompleted), []int64{501, 502}; !reflect.DeepEqual(got, want) {
		t.Fatalf("presence rows after rollback calibre_book_ids = %v, want %v", got, want)
	}

	goodBatch := []*models.CalibreBookPresence{
		{SyncLogID: latestSync, LibraryID: alpha.ID, CalibreBookID: 601, BookID: &bookPtr, FileHash: &hashB, ObservedAt: models.FromUnixMilli(1_700_000_036_000)},
		{SyncLogID: latestSync, LibraryID: alpha.ID, CalibreBookID: 602, BookID: &bookPtr, FileHash: &hashA, ObservedAt: models.FromUnixMilli(1_700_000_037_000)},
	}
	if err := repo.BulkCreateBookPresence(ctx, goodBatch); err != nil {
		t.Fatalf("BulkCreateBookPresence(good) returned error: %v", err)
	}
	for i, p := range goodBatch {
		if p.ID <= 0 {
			t.Fatalf("BulkCreateBookPresence entry %d ID = %d, want > 0", i, p.ID)
		}
	}

	presenceForBook, err := repo.ListPresenceForBook(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListPresenceForBook(alpha) returned error: %v", err)
	}
	if len(presenceForBook) != 3 {
		t.Fatalf("ListPresenceForBook(alpha) len = %d, want 3", len(presenceForBook))
	}
	assertObservedAtAscending(t, presenceForBook)

	versions, err := repo.ListVersionsForBook(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListVersionsForBook(alpha) returned error: %v", err)
	}
	if got, want := versionHashes(versions), []string{hashB, hashA}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ListVersionsForBook(alpha) hashes = %v, want %v", got, want)
	}
	if len(versions[0].LibraryIDs) != 1 || versions[0].LibraryIDs[0] != alpha.ID {
		t.Fatalf("ListVersionsForBook library IDs = %+v, want [%d]", versions[0].LibraryIDs, alpha.ID)
	}

	t.Run("completed file hash resolves only an unambiguous book in the owner library", func(t *testing.T) {
		books := NewBookRepository(database)
		digest := strings.Repeat("9", 64)
		representative := strings.Repeat("8", 64)
		observe := func(logID, sourceID, bookID int64, hash string, additional ...string) {
			t.Helper()
			if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
				SyncLogID: logID, LibraryID: alpha.ID, CalibreBookID: sourceID,
				BookID: &bookID, FileHash: &hash, MatchingFileHashes: additional,
			}); err != nil {
				t.Fatal(err)
			}
		}
		createBook := func(label string) int64 {
			t.Helper()
			id, err := books.Create(ctx, &models.Book{
				LibraryID: alpha.OwnerLibraryID, Title: calibreContractBookTitlePrefix + label,
				Source: "calibre", MediaType: models.MediaTypeDigital,
			})
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		verifiedID := createBook("Verified Hash")
		otherID := createBook("Other Hash Candidate")
		observe(firstLog.ID, 603, verifiedID, representative, digest)
		observe(laterFailedLog.ID, 604, otherID, representative, digest)
		id, ambiguous, err := repo.FindCalibreFileMatch(ctx, alpha.OwnerLibraryID, digest, nil)
		if err != nil || ambiguous || id != verifiedID {
			t.Fatalf("hash lookup with a failed observation = %d, ambiguous %t, %v, want %d", id, ambiguous, err, verifiedID)
		}
		anotherOwner := &models.Library{Name: calibreContractLibraryNamePrefix + "Other Hash Owner"}
		if _, err := libraryRepo.Create(ctx, anotherOwner); err != nil {
			t.Fatal(err)
		}
		if id, ambiguous, err := repo.FindCalibreFileMatch(ctx, anotherOwner.ID, digest, nil); err != nil || ambiguous || id != 0 {
			t.Fatalf("hash lookup in owner %d = %d, ambiguous %t, %v, want no match (source owner %d)", anotherOwner.ID, id, ambiguous, err, alpha.OwnerLibraryID)
		}
		if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
			SyncLogID: firstLog.ID, LibraryID: alpha.ID, CalibreBookID: 604,
			BookID: &otherID, FileHash: &representative, MatchingFileHashes: []string{digest, "invalid"},
		}); err == nil {
			t.Fatal("accepted an invalid additional file hash")
		}
		observe(firstLog.ID, 605, otherID, digest)
		if id, ambiguous, err := repo.FindCalibreFileMatch(ctx, alpha.OwnerLibraryID, digest, nil); id != verifiedID || ambiguous || err != nil {
			t.Fatalf("hash lookup with an unverified completed observation = %d, ambiguous %t, %v, want %d", id, ambiguous, err, verifiedID)
		}
		observe(firstLog.ID, 604, otherID, digest, digest)
		if id, ambiguous, err := repo.FindCalibreFileMatch(ctx, alpha.OwnerLibraryID, digest, nil); id != 0 || !ambiguous || err != nil {
			t.Fatalf("hash lookup = %d, ambiguous %t, %v, want ambiguity", id, ambiguous, err)
		}
	})

	t.Run("old UUID-less observations need corroboration", func(t *testing.T) {
		const sourceID = 606
		original := strings.Repeat("ca", 32)
		replacement := strings.Repeat("cb", 32)
		bookID, err := NewBookRepository(database).Create(ctx, &models.Book{
			LibraryID: alpha.OwnerLibraryID, Title: calibreContractBookTitlePrefix + "Legacy File History",
			Source: "calibre", MediaType: models.MediaTypeDigital,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.CreateBookMapping(ctx, &models.CalibreBookMapping{
			LibraryID: alpha.ID, CalibreBookID: sourceID, BookID: bookID,
		}); err != nil {
			t.Fatal(err)
		}
		editionID, err := NewEditionsRepository(database).UpsertByBookSourceFormat(ctx, &models.Edition{
			BookID: bookID, SourceID: sources.CalibreID, Format: "epub",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.InsertDigitalFileForEdition(ctx, editionID, "original/book.epub", original, sourceID); err != nil {
			t.Fatal(err)
		}
		recorded, err := repo.RecordedLegacySourceFileHashes(ctx, alpha.ID, sourceID, bookID)
		if _, ok := recorded[original]; err != nil || !ok || len(recorded) != 1 {
			t.Fatalf("recorded file evidence = %v, %v, want only the original hash", recorded, err)
		}
		if foreign, err := repo.RecordedLegacySourceFileHashes(ctx, beta.ID, sourceID, bookID); err != nil || len(foreign) != 0 {
			t.Fatalf("another source received unscoped evidence: %v, %v", foreign, err)
		}
		for _, tc := range []struct {
			logID, want int64
			hash        string
		}{
			{logID: firstLog.ID, hash: original, want: bookID},
			{logID: latestSync, hash: replacement},
		} {
			if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
				SyncLogID: tc.logID, LibraryID: alpha.ID, CalibreBookID: sourceID, BookID: &bookID, FileHash: &tc.hash,
			}); err != nil {
				t.Fatal(err)
			}
			id, ambiguous, err := repo.FindCalibreFileMatch(ctx, alpha.OwnerLibraryID, tc.hash, nil)
			if err != nil || ambiguous || id != tc.want {
				t.Fatalf("old observation %q: match %d, ambiguous %t, error %v, want %d", tc.hash[:4], id, ambiguous, err, tc.want)
			}
		}
		versions, err := repo.ListVersionsForBook(ctx, bookID)
		if err != nil || !slices.Equal(versionHashes(versions), []string{original, replacement}) {
			t.Fatalf("old versions = %+v, %v, want both observations in order", versions, err)
		}
	})

	t.Run("recover the mapping, ISBN and assets together", func(t *testing.T) {
		registration := &models.CalibreLibrary{
			Name: "Recovery source", LibraryPath: calibreContractPathPrefix + "recovered-legacy", IsActive: true,
		}
		if _, err := repo.CreateLibrary(ctx, registration); err != nil {
			t.Fatal(err)
		}
		const sourceID = 607
		const isbn = "9780312932084"
		title := calibreContractBookTitlePrefix + "Recovered Legacy"
		sourceKey := CalibreSourceKey(registration.LibraryPath, sourceID, "", title)
		book, err := NewBookRepository(database).CreateCalibreImport(ctx, &models.Book{
			LibraryID: registration.OwnerLibraryID, Title: title, Source: sources.CalibreID, MediaType: models.MediaTypeDigital,
		}, "isbn:"+isbn, sourceKey, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		mapping := &models.CalibreBookMapping{LibraryID: registration.ID, CalibreBookID: sourceID, BookID: book.ID}
		observation := CalibreISBNObservation{Root: registration.LibraryPath, SourceKey: sourceKey, SourceTitle: title, ISBN13: isbn}
		format := CalibreFormatAsset{Format: "epub", EditionFormat: "epub", Path: "recovered/book.epub", Hash: "invalid", Size: 10}
		if err := repo.CreateRecoveredLegacyBookMapping(ctx, mapping, observation, registration.LibraryPath, []CalibreFormatAsset{format}); err == nil {
			t.Fatal("recovery accepted an invalid asset digest")
		}
		if _, err := repo.GetBookMappingByCalibreID(ctx, registration.ID, sourceID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("mapping after failed recovery = %v, want no mapping", err)
		}
		assertISBNCount := func(want int) {
			t.Helper()
			identifiers, err := NewMetadataRepository(database).GetIdentifiersByBookID(ctx, book.ID)
			if err != nil || len(identifiers) != want {
				t.Fatalf("identifiers = %+v, %v, want %d entries", identifiers, err, want)
			}
			if want > 0 && (identifiers[0].Type != "isbn13" || identifiers[0].Value != isbn) {
				t.Fatalf("identifiers = %+v, want ISBN-13 %q", identifiers, isbn)
			}
		}
		assertISBNCount(0)
		format.Hash = strings.Repeat("cd", 32)
		if err := repo.CreateRecoveredLegacyBookMapping(ctx, mapping, observation, registration.LibraryPath, []CalibreFormatAsset{format}); err != nil {
			t.Fatal(err)
		}
		assertISBNCount(1)
		locations, managed, err := repo.ListMediaLocations(ctx, book.ID, format.Format, "", "", 0)
		want := []CalibreMediaLocation{{Root: registration.LibraryPath, Path: format.Path, Size: format.Size, ExpectedHash: format.Hash}}
		if err != nil || !managed || !reflect.DeepEqual(locations, want) {
			t.Fatalf("recovered locations = %+v, managed %t, %v, want %+v", locations, managed, err, want)
		}
	})

	removedAt := models.FromUnixMilli(1_700_000_050_000)
	tombstone := &models.CalibreBookTombstone{
		LibraryID:     alpha.ID,
		CalibreBookID: 701,
		BookID:        &bookPtr,
		LastHash:      &hashA,
		FirstSeenAt:   models.FromUnixMilli(1_700_000_045_000),
		LastSeenAt:    models.FromUnixMilli(1_700_000_046_000),
		RemovedAt:     &removedAt,
	}
	if err := repo.UpsertTombstone(ctx, tombstone); err != nil {
		t.Fatalf("UpsertTombstone(insert) returned error: %v", err)
	}
	assertTombstoneFields(t, repo, tombstone)
	assertCalibreTombstoneRemovedAtNotNull(t, database, alpha.ID, 701)

	earlierFirstSeen := models.FromUnixMilli(1_700_000_040_000)
	earlierLastSeen := models.FromUnixMilli(1_700_000_041_000)
	if err := repo.UpsertTombstone(ctx, &models.CalibreBookTombstone{
		LibraryID:     alpha.ID,
		CalibreBookID: 701,
		FirstSeenAt:   earlierFirstSeen,
		LastSeenAt:    earlierLastSeen,
		RemovedAt:     nil,
	}); err != nil {
		t.Fatalf("UpsertTombstone(older update) returned error: %v", err)
	}
	gotTombstone, err := repo.GetTombstone(ctx, alpha.ID, 701)
	if err != nil {
		t.Fatalf("GetTombstone(after older update) returned error: %v", err)
	}
	if gotTombstone.FirstSeenAt.Time.UnixMilli() != tombstone.FirstSeenAt.Time.UnixMilli() {
		t.Fatalf("first_seen_at changed to %d, want preserved %d", gotTombstone.FirstSeenAt.Time.UnixMilli(), tombstone.FirstSeenAt.Time.UnixMilli())
	}
	if gotTombstone.LastSeenAt.Time.UnixMilli() != tombstone.LastSeenAt.Time.UnixMilli() {
		t.Fatalf("last_seen_at regressed to %d, want preserved %d", gotTombstone.LastSeenAt.Time.UnixMilli(), tombstone.LastSeenAt.Time.UnixMilli())
	}
	assertCalibreTombstoneRemovedAtNull(t, database, alpha.ID, 701)

	laterLastSeen := models.FromUnixMilli(1_700_000_060_000)
	if err := repo.ClearTombstone(ctx, alpha.ID, 701, laterLastSeen); err != nil {
		t.Fatalf("ClearTombstone(return) returned error: %v", err)
	}
	gotTombstone, err = repo.GetTombstone(ctx, alpha.ID, 701)
	if err != nil {
		t.Fatalf("GetTombstone(after clear) returned error: %v", err)
	}
	if gotTombstone.RemovedAt != nil || gotTombstone.LastSeenAt.Time.UnixMilli() != laterLastSeen.Time.UnixMilli() {
		t.Fatalf("tombstone after clear = %+v, want removed_at nil and last_seen_at %d", gotTombstone, laterLastSeen.Time.UnixMilli())
	}

	activeRemovedAt := models.FromUnixMilli(1_700_000_070_000)
	if err := repo.UpsertTombstone(ctx, &models.CalibreBookTombstone{
		LibraryID:     alpha.ID,
		CalibreBookID: 702,
		BookID:        &bookPtr,
		FirstSeenAt:   models.FromUnixMilli(1_700_000_065_000),
		LastSeenAt:    models.FromUnixMilli(1_700_000_066_000),
		RemovedAt:     &activeRemovedAt,
	}); err != nil {
		t.Fatalf("UpsertTombstone(active) returned error: %v", err)
	}
	activeTombstones, err := repo.ListActiveTombstones(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("ListActiveTombstones(alpha) returned error: %v", err)
	}
	if len(activeTombstones) != 1 || activeTombstones[0].CalibreBookID != 702 {
		t.Fatalf("ListActiveTombstones(alpha) = %+v, want only calibre book 702", activeTombstones)
	}
	tombstonesForBook, err := repo.ListTombstonesForBook(ctx, bookAlphaID)
	if err != nil {
		t.Fatalf("ListTombstonesForBook(alpha) returned error: %v", err)
	}
	if len(tombstonesForBook) != 2 {
		t.Fatalf("ListTombstonesForBook(alpha) len = %d, want 2", len(tombstonesForBook))
	}

	sharedBookID := bookBetaID
	sharedHash := strings.Repeat("c", 64)
	betaCompleted := &models.CalibreSyncLog{
		LibraryID:   beta.ID,
		Status:      "completed",
		StartedAt:   models.FromUnixMilli(1_700_000_080_000),
		CompletedAt: ptrCalibreUnixTime(models.FromUnixMilli(1_700_000_081_000)),
	}
	if _, err := repo.CreateSyncLog(ctx, betaCompleted); err != nil {
		t.Fatalf("CreateSyncLog(beta completed) returned error: %v", err)
	}
	if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
		SyncLogID:     betaCompleted.ID,
		LibraryID:     beta.ID,
		CalibreBookID: 801,
		BookID:        &sharedBookID,
		FileHash:      &sharedHash,
		ObservedAt:    models.FromUnixMilli(1_700_000_082_000),
	}); err != nil {
		t.Fatalf("CreateBookPresence(beta shared) returned error: %v", err)
	}
	if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
		SyncLogID:     latestSync,
		LibraryID:     alpha.ID,
		CalibreBookID: 802,
		BookID:        &sharedBookID,
		FileHash:      &sharedHash,
		ObservedAt:    models.FromUnixMilli(1_700_000_083_000),
	}); err != nil {
		t.Fatalf("CreateBookPresence(alpha shared) returned error: %v", err)
	}
	overlap, err := repo.ListOverlap(ctx)
	if err != nil {
		t.Fatalf("ListOverlap returned error: %v", err)
	}
	assertOverlapForBook(t, overlap, sharedBookID, []int64{alpha.ID, beta.ID})
	sharedVersions, err := repo.ListVersionsForBook(ctx, sharedBookID)
	if err != nil {
		t.Fatalf("ListVersionsForBook(shared) returned error: %v", err)
	}
	if len(sharedVersions) != 1 {
		t.Fatalf("ListVersionsForBook(shared) len = %d, want 1", len(sharedVersions))
	}
	if sharedVersions[0].Hash != sharedHash || !reflect.DeepEqual(sharedVersions[0].LibraryIDs, []int64{alpha.ID, beta.ID}) {
		t.Fatalf("ListVersionsForBook(shared) = %+v, want hash %s libraries [%d %d]", sharedVersions[0], sharedHash, alpha.ID, beta.ID)
	}

	// --- Schedules ------------------------------------------------------

	syncInterval := int64(300)
	schedule := &models.CalibreSchedule{
		LibraryID:       alpha.ID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: &syncInterval,
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, schedule); err != nil {
		t.Fatalf("CreateSchedule(sync) returned error: %v", err)
	}
	if schedule.ID <= 0 {
		t.Fatalf("CreateSchedule(sync) ID = %d, want > 0", schedule.ID)
	}
	if err := repo.CreateSchedule(ctx, &models.CalibreSchedule{
		LibraryID:       alpha.ID,
		Kind:            models.ScheduleKindSync,
		IntervalSeconds: &syncInterval,
		Enabled:         true,
	}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("CreateSchedule(duplicate) error = %v, want ErrDuplicate", err)
	}

	cron := "0 */6 * * *"
	updated := &models.CalibreSchedule{
		LibraryID:  alpha.ID,
		Kind:       models.ScheduleKindSync,
		Cron:       &cron,
		Generation: schedule.Generation,
	}
	if err := repo.UpdateSchedule(ctx, updated); err != nil {
		t.Fatalf("UpdateSchedule(sync) returned error: %v", err)
	}
	if updated.ID != schedule.ID {
		t.Fatalf("UpdateSchedule(sync) ID = %d, want existing %d", updated.ID, schedule.ID)
	}
	if schedule.Generation == "" || updated.Generation != schedule.Generation {
		t.Fatalf("update changed schedule generation from %q to %q", schedule.Generation, updated.Generation)
	}
	gotSchedule, err := repo.GetSchedule(ctx, schedule.ID)
	if err != nil {
		t.Fatalf("GetSchedule(sync after update) returned error: %v", err)
	}
	if gotSchedule.Cron == nil || *gotSchedule.Cron != cron || gotSchedule.IntervalSeconds != nil || gotSchedule.Enabled {
		t.Fatalf("GetSchedule(sync after update) = %+v, want cron disabled schedule", gotSchedule)
	}

	backupInterval := int64(600)
	backupSchedule := &models.CalibreSchedule{
		LibraryID:       beta.ID,
		Kind:            models.ScheduleKindBackup,
		IntervalSeconds: &backupInterval,
		Enabled:         true,
	}
	if err := repo.CreateSchedule(ctx, backupSchedule); err != nil {
		t.Fatalf("CreateSchedule(backup) returned error: %v", err)
	}
	enabledSchedules, err := repo.ListEnabledSchedules(ctx)
	if err != nil {
		t.Fatalf("ListEnabledSchedules returned error: %v", err)
	}
	assertScheduleIDsPresent(t, enabledSchedules, backupSchedule.ID)
	assertScheduleIDsAbsent(t, enabledSchedules, schedule.ID)

	nextRun := models.FromUnixMilli(gotSchedule.CreatedAt.Time.UnixMilli() + 60_000)
	lastErr := "tick failed once"
	if err := repo.UpdateScheduleTick(ctx, schedule.ID, schedule.Generation, gotSchedule.CreatedAt, &nextRun, string(models.ScheduleStatusFailure), &lastErr); err != nil {
		t.Fatalf("UpdateScheduleTick(sync) returned error: %v", err)
	}
	gotSchedule, err = repo.GetScheduleByLibraryAndKind(ctx, alpha.ID, models.ScheduleKindSync)
	if err != nil {
		t.Fatalf("GetScheduleByLibraryAndKind(sync) returned error: %v", err)
	}
	if gotSchedule.LastStatus == nil || *gotSchedule.LastStatus != models.ScheduleStatusFailure || gotSchedule.LastError == nil || *gotSchedule.LastError != lastErr {
		t.Fatalf("schedule tick state = %+v, want failure and error", gotSchedule)
	}
	assertCalibreScheduleNextRunNotNull(t, database, schedule.ID)
	assertCalibreScheduleLastErrorNotNull(t, database, schedule.ID)

	if err := repo.UpdateScheduleTick(ctx, schedule.ID, schedule.Generation, gotSchedule.CreatedAt, nil, string(models.ScheduleStatusSuccess), nil); err != nil {
		t.Fatalf("UpdateScheduleTick(sync clear nullable) returned error: %v", err)
	}
	assertCalibreScheduleNextRunNull(t, database, schedule.ID)
	assertCalibreScheduleLastErrorNull(t, database, schedule.ID)
	if err := repo.UpdateScheduleTick(ctx, -1, schedule.Generation, gotSchedule.CreatedAt, nil, string(models.ScheduleStatusSuccess), nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateScheduleTick(missing) error = %v, want ErrNotFound", err)
	}

	schedulesForAlpha, err := repo.ListSchedulesForLibrary(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("ListSchedulesForLibrary(alpha) returned error: %v", err)
	}
	if len(schedulesForAlpha) != 1 || schedulesForAlpha[0].ID != schedule.ID {
		t.Fatalf("ListSchedulesForLibrary(alpha) = %+v, want schedule %d", schedulesForAlpha, schedule.ID)
	}
	allSchedules, err := repo.ListSchedules(ctx)
	if err != nil {
		t.Fatalf("ListSchedules returned error: %v", err)
	}
	assertScheduleIDsPresent(t, allSchedules, schedule.ID, backupSchedule.ID)

	if err := repo.DeleteScheduleForLibrary(ctx, beta.ID, schedule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteScheduleForLibrary(wrong library) error = %v, want ErrNotFound", err)
	}
	if err := repo.DeleteScheduleForLibrary(ctx, alpha.ID, schedule.ID); err != nil {
		t.Fatalf("DeleteScheduleForLibrary(alpha) returned error: %v", err)
	}
	if _, err := repo.GetSchedule(ctx, schedule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSchedule(deleted) error = %v, want ErrNotFound", err)
	}
	if err := repo.UpdateSchedule(ctx, updated); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateSchedule(deleted) error = %v, want ErrNotFound", err)
	}
	if err := repo.DeleteSchedule(ctx, backupSchedule.ID); err != nil {
		t.Fatalf("DeleteSchedule(backup) returned error: %v", err)
	}
	if err := repo.DeleteSchedule(ctx, backupSchedule.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteSchedule(backup again) error = %v, want ErrNotFound", err)
	}

	// Simulate an old generation presenting the current ID. SQLite may
	// reuse it naturally; Postgres normally allocates a new sequence value.
	replacement := &models.CalibreSchedule{
		LibraryID: alpha.ID, Kind: models.ScheduleKindSync, IntervalSeconds: &syncInterval,
		Enabled: true, CreatedAt: gotSchedule.CreatedAt,
	}
	if err := repo.CreateSchedule(ctx, replacement); err != nil {
		t.Fatalf("recreate schedule: %v", err)
	}
	if replacement.Generation == "" || replacement.Generation == schedule.Generation {
		t.Fatalf("recreated schedule generation = %q, want a new one", replacement.Generation)
	}
	if err := repo.UpdateSchedule(ctx, updated); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateSchedule(replaced) error = %v, want ErrNotFound", err)
	}
	if err := repo.UpdateScheduleTick(ctx, replacement.ID, schedule.Generation, gotSchedule.CreatedAt, &nextRun, string(models.ScheduleStatusFailure), &lastErr); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale generation write error = %v, want ErrNotFound", err)
	}
	persisted, err := repo.GetSchedule(ctx, replacement.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.LastRunAt != nil || persisted.NextRunAt != nil || persisted.LastStatus != nil ||
		persisted.LastError != nil || !persisted.Enabled || persisted.Cron != nil ||
		persisted.IntervalSeconds == nil || *persisted.IntervalSeconds != syncInterval {
		t.Fatalf("stale generation changed replacement schedule: %+v", persisted)
	}

	if err := repo.DeleteBookMapping(ctx, mapping.ID); err != nil {
		t.Fatalf("DeleteBookMapping(mapping) returned error: %v", err)
	}
	if err := repo.DeleteBookMapping(ctx, mapping.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteBookMapping(mapping again) error = %v, want ErrNotFound", err)
	}
	if err := repo.DeleteLibrary(ctx, beta.ID); err != nil {
		t.Fatalf("DeleteLibrary(beta) returned error: %v", err)
	}
	if err := repo.DeleteLibrary(ctx, beta.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteLibrary(beta again) error = %v, want ErrNotFound", err)
	}
}

func assertCalibreAttachmentSerializesWithCuration(t *testing.T, database *DB) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	books := NewBookRepository(database)
	bookID, err := books.Create(ctx, &models.Book{Title: calibreContractBookTitlePrefix + "Concurrent Curation"})
	if err != nil {
		t.Fatal(err)
	}
	authors := NewAuthorRepository(database)
	sourceAuthor, err := authors.Create(ctx, &models.Author{Name: "Calibre repository concurrent source author"})
	if err != nil {
		t.Fatal(err)
	}
	curatorAuthor, err := authors.Create(ctx, &models.Author{Name: "Calibre repository concurrent curator author"})
	if err != nil {
		t.Fatal(err)
	}

	// Let both transactions read the empty author set before either inserts.
	if _, err := database.Writer().ExecContext(ctx, `CREATE FUNCTION pause_calibre_contract_author_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			PERFORM pg_advisory_xact_lock((SELECT oid::int FROM pg_namespace WHERE nspname = current_schema()), 8249137);
			RETURN NEW;
		END
		$$`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(ctx, `CREATE TRIGGER pause_calibre_contract_author_insert
		BEFORE INSERT ON book_authors FOR EACH ROW EXECUTE FUNCTION pause_calibre_contract_author_insert()`); err != nil {
		t.Fatal(err)
	}
	blocker, err := database.Writer().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := blocker.Close(); err != nil {
			t.Error(err)
		}
	}()
	const lockArgs = "(SELECT oid::int FROM pg_namespace WHERE nspname = current_schema()), 8249137"
	if _, err := blocker.ExecContext(ctx, "SELECT pg_advisory_lock("+lockArgs+")"); err != nil {
		t.Fatal(err)
	}
	const unlock = "SELECT pg_advisory_unlock(" + lockArgs + ")"
	defer func() {
		_, _ = blocker.ExecContext(context.Background(), unlock)
	}()

	results := make(chan error, 2)
	go func() {
		_, err := books.BindCalibreSourceKey(ctx, models.DefaultLibraryID, bookID, "concurrent-calibre-source", []int64{sourceAuthor}, nil)
		results <- err
	}()
	go func() {
		results <- books.SetBookRelationships(ctx, bookID, []int64{curatorAuthor}, nil, nil)
	}()
	for {
		var waiting int
		if err := database.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_locks
			WHERE locktype = 'advisory' AND objid = 8249137 AND NOT granted
			AND classid = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			break
		}
		select {
		case err := <-results:
			t.Fatalf("relationship write returned before the barrier: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if _, err := blocker.ExecContext(ctx, unlock); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	links, err := books.GetBookAuthors(ctx, bookID)
	if err != nil || len(links) != 1 || links[0].AuthorID != curatorAuthor {
		t.Fatalf("concurrent Calibre attachment and curator edit left %+v, %v, want only curator author %d", links, err, curatorAuthor)
	}
}

func createCalibreContractBook(t *testing.T, database *DB, label string) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO books (title, source, media_type, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; book fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		calibreContractBookTitlePrefix+label,
		"calibre",
		models.MediaTypeDigital,
		int64(1_700_000_000_000),
		int64(1_700_000_000_000),
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating calibre contract book %q: %v", label, err)
	}
	return id
}

func createCalibreContractEdition(t *testing.T, database *DB, bookID int64) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO editions (book_id, source_id, format, is_physical, created_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; edition fields are still bound as parameters
	err := database.Writer().QueryRowContext(
		context.Background(),
		query,
		bookID,
		"calibre",
		"epub",
		int64(0),
		int64(1_700_000_000_000),
	).Scan(&id)
	if err != nil {
		t.Fatalf("creating calibre contract edition for book %d: %v", bookID, err)
	}
	return id
}

func ptrCalibreUnixTime(v models.UnixTime) *models.UnixTime { return &v }

func assertCalibreLibraryFields(t *testing.T, repo *CalibreRepository, want *models.CalibreLibrary) {
	t.Helper()

	got, err := repo.GetLibrary(context.Background(), want.ID)
	if err != nil {
		t.Fatalf("GetLibrary(%d) returned error: %v", want.ID, err)
	}
	if got.Name != want.Name || got.LibraryPath != want.LibraryPath || got.IsActive != want.IsActive || got.OwnerLibraryID != want.OwnerLibraryID {
		t.Fatalf("library fields = %+v, want %+v", got, want)
	}
	if (got.LastSyncAt == nil) != (want.LastSyncAt == nil) {
		t.Fatalf("library LastSyncAt nil = %v, want %v", got.LastSyncAt == nil, want.LastSyncAt == nil)
	}
	if got.LastSyncAt != nil && got.LastSyncAt.Time.UnixMilli() != want.LastSyncAt.Time.UnixMilli() {
		t.Fatalf("library LastSyncAt = %d, want %d", got.LastSyncAt.Time.UnixMilli(), want.LastSyncAt.Time.UnixMilli())
	}
}

func assertCalibreLibraryByPath(t *testing.T, repo *CalibreRepository, want *models.CalibreLibrary) {
	t.Helper()

	got, err := repo.GetLibraryByPath(context.Background(), want.LibraryPath)
	if err != nil {
		t.Fatalf("GetLibraryByPath(%q) returned error: %v", want.LibraryPath, err)
	}
	if got.ID != want.ID {
		t.Fatalf("GetLibraryByPath(%q) ID = %d, want %d", want.LibraryPath, got.ID, want.ID)
	}
}

func assertCalibreLibraryIDsPresent(t *testing.T, libraries []models.CalibreLibrary, ids ...int64) {
	t.Helper()

	seen := make(map[int64]bool)
	for _, lib := range libraries {
		seen[lib.ID] = true
	}
	for _, id := range ids {
		if !seen[id] {
			t.Fatalf("library id %d missing from %+v", id, libraries)
		}
	}
}

func assertBookMappingByCalibreID(t *testing.T, repo *CalibreRepository, want *models.CalibreBookMapping) {
	t.Helper()

	got, err := repo.GetBookMappingByCalibreID(context.Background(), want.LibraryID, want.CalibreBookID)
	if err != nil {
		t.Fatalf("GetBookMappingByCalibreID returned error: %v", err)
	}
	if got.ID != want.ID || got.BookID != want.BookID {
		t.Fatalf("mapping by calibre id = %+v, want %+v", got, want)
	}
}

func assertBookMappingByBookID(t *testing.T, repo *CalibreRepository, want *models.CalibreBookMapping) {
	t.Helper()

	got, err := repo.GetBookMappingByBookID(context.Background(), want.BookID)
	if err != nil {
		t.Fatalf("GetBookMappingByBookID returned error: %v", err)
	}
	if got.ID != want.ID || got.CalibreBookID != want.CalibreBookID {
		t.Fatalf("mapping by book id = %+v, want %+v", got, want)
	}
}

func assertTombstoneFields(t *testing.T, repo *CalibreRepository, want *models.CalibreBookTombstone) {
	t.Helper()

	got, err := repo.GetTombstone(context.Background(), want.LibraryID, want.CalibreBookID)
	if err != nil {
		t.Fatalf("GetTombstone(%d, %d) returned error: %v", want.LibraryID, want.CalibreBookID, err)
	}
	if got.LibraryID != want.LibraryID || got.CalibreBookID != want.CalibreBookID ||
		got.FirstSeenAt.Time.UnixMilli() != want.FirstSeenAt.Time.UnixMilli() ||
		got.LastSeenAt.Time.UnixMilli() != want.LastSeenAt.Time.UnixMilli() {
		t.Fatalf("tombstone = %+v, want %+v", got, want)
	}
}

func assertObservedAtAscending(t *testing.T, rows []models.CalibreBookPresence) {
	t.Helper()

	for i := 1; i < len(rows); i++ {
		if rows[i].ObservedAt.Time.UnixMilli() < rows[i-1].ObservedAt.Time.UnixMilli() {
			t.Fatalf("presence observed_at not ascending at %d: %+v", i, rows)
		}
	}
}

func assertOverlapForBook(t *testing.T, rows []models.CalibreOverlapRow, bookID int64, wantLibraryIDs []int64) {
	t.Helper()

	sortInt64s(wantLibraryIDs)
	for _, row := range rows {
		if row.BookID != bookID {
			continue
		}
		if row.LibraryCount != len(wantLibraryIDs) || !reflect.DeepEqual(row.LibraryIDs, wantLibraryIDs) {
			t.Fatalf("overlap row = %+v, want library IDs %v", row, wantLibraryIDs)
		}
		return
	}
	t.Fatalf("overlap rows %+v did not include book %d", rows, bookID)
}

func syncLogIDs(logs []models.CalibreSyncLog) []int64 {
	ids := make([]int64, 0, len(logs))
	for _, log := range logs {
		ids = append(ids, log.ID)
	}
	return ids
}

func calibrePresenceSyncLogIDs(rows []models.CalibreBookPresence) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.SyncLogID)
	}
	return ids
}

func calibrePresenceCalibreBookIDs(rows []models.CalibreBookPresence) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.CalibreBookID)
	}
	return ids
}

func versionHashes(versions []models.BookVersion) []string {
	hashes := make([]string, 0, len(versions))
	for _, version := range versions {
		hashes = append(hashes, version.Hash)
	}
	return hashes
}

func assertScheduleIDsPresent(t *testing.T, schedules []models.CalibreSchedule, ids ...int64) {
	t.Helper()

	seen := make(map[int64]bool)
	for _, schedule := range schedules {
		seen[schedule.ID] = true
	}
	for _, id := range ids {
		if !seen[id] {
			t.Fatalf("schedule id %d missing from %+v", id, schedules)
		}
	}
}

func assertScheduleIDsAbsent(t *testing.T, schedules []models.CalibreSchedule, ids ...int64) {
	t.Helper()

	seen := make(map[int64]bool)
	for _, schedule := range schedules {
		seen[schedule.ID] = true
	}
	for _, id := range ids {
		if seen[id] {
			t.Fatalf("schedule id %d unexpectedly present in %+v", id, schedules)
		}
	}
}

func assertCalibreColumnNullState(t *testing.T, database *DB, query string, wantNull bool, args ...any) {
	t.Helper()

	query = database.Dialect().RewritePlaceholders(query)
	var isNull int
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; row IDs are still bound as parameters
	if err := database.Reader().QueryRowContext(context.Background(), query, args...).Scan(&isNull); err != nil {
		t.Fatalf("querying nullable column state with %q: %v", query, err)
	}
	gotNull := isNull == 1
	if gotNull != wantNull {
		t.Fatalf("nullable column state for %q = %v, want %v", query, gotNull, wantNull)
	}
}

func assertCalibreLibraryLastSyncNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN last_sync_at IS NULL THEN 1 ELSE 0 END FROM calibre_libraries WHERE id = ?", true, id)
}

func assertCalibreSyncLogErrorNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN error_message IS NULL THEN 1 ELSE 0 END FROM calibre_sync_log WHERE id = ?", true, id)
}

func assertCalibreSyncLogErrorNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN error_message IS NULL THEN 1 ELSE 0 END FROM calibre_sync_log WHERE id = ?", false, id)
}

func assertCalibreSyncLogCompletedAtNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN completed_at IS NULL THEN 1 ELSE 0 END FROM calibre_sync_log WHERE id = ?", true, id)
}

func assertCalibreSyncLogCompletedAtNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN completed_at IS NULL THEN 1 ELSE 0 END FROM calibre_sync_log WHERE id = ?", false, id)
}

func assertDigitalFileHashNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN file_hash IS NULL THEN 1 ELSE 0 END FROM digital_files WHERE id = ?", false, id)
}

func assertDigitalFileHashNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN file_hash IS NULL THEN 1 ELSE 0 END FROM digital_files WHERE id = ?", true, id)
}

func assertCalibrePresenceBookIDNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN book_id IS NULL THEN 1 ELSE 0 END FROM calibre_book_presence WHERE id = ?", true, id)
}

func assertCalibrePresenceBookIDNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN book_id IS NULL THEN 1 ELSE 0 END FROM calibre_book_presence WHERE id = ?", false, id)
}

func assertCalibrePresenceFileHashNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN file_hash IS NULL THEN 1 ELSE 0 END FROM calibre_book_presence WHERE id = ?", true, id)
}

func assertCalibrePresenceFileHashNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN file_hash IS NULL THEN 1 ELSE 0 END FROM calibre_book_presence WHERE id = ?", false, id)
}

func assertCalibreTombstoneRemovedAtNull(t *testing.T, database *DB, libraryID, calibreBookID int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN removed_at IS NULL THEN 1 ELSE 0 END FROM calibre_book_tombstones WHERE library_id = ? AND calibre_book_id = ?", true, libraryID, calibreBookID)
}

func assertCalibreTombstoneRemovedAtNotNull(t *testing.T, database *DB, libraryID, calibreBookID int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN removed_at IS NULL THEN 1 ELSE 0 END FROM calibre_book_tombstones WHERE library_id = ? AND calibre_book_id = ?", false, libraryID, calibreBookID)
}

func assertCalibreScheduleNextRunNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN next_run_at IS NULL THEN 1 ELSE 0 END FROM calibre_schedules WHERE id = ?", true, id)
}

func assertCalibreScheduleNextRunNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN next_run_at IS NULL THEN 1 ELSE 0 END FROM calibre_schedules WHERE id = ?", false, id)
}

func assertCalibreScheduleLastErrorNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN last_error IS NULL THEN 1 ELSE 0 END FROM calibre_schedules WHERE id = ?", true, id)
}

func assertCalibreScheduleLastErrorNotNull(t *testing.T, database *DB, id int64) {
	t.Helper()
	assertCalibreColumnNullState(t, database, "SELECT CASE WHEN last_error IS NULL THEN 1 ELSE 0 END FROM calibre_schedules WHERE id = ?", false, id)
}

package db

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

func testCalibreCopySplit(t *testing.T, database *DB) {
	t.Helper()
	ctx := t.Context()
	libraryRepo := NewLibraryRepository(database)
	owner := &models.Library{Name: calibreContractLibraryNamePrefix + "Split owner"}
	if _, err := libraryRepo.Create(ctx, owner); err != nil {
		t.Fatal(err)
	}
	repo := NewCalibreRepository(database)
	registration := &models.CalibreLibrary{
		OwnerLibraryID: owner.ID, Name: "Copies", LibraryPath: calibreContractPathPrefix + "-split", IsActive: true,
	}
	if _, err := repo.CreateLibrary(ctx, registration); err != nil {
		t.Fatal(err)
	}

	books := NewBookRepository(database)
	const title = calibreContractBookTitlePrefix + "Duplicate title"
	selectedHash, keptHash := strings.Repeat("d", 64), strings.Repeat("e", 64)
	const sourceKey = "calibre-copy-split-selected"
	original, err := books.CreateCalibreImport(ctx, &models.Book{
		LibraryID: owner.ID, Title: title, Source: sources.CalibreID,
	}, CalibreFileWorkKey(selectedHash), sourceKey, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	createCompletedLog := func() int64 {
		t.Helper()
		log := &models.CalibreSyncLog{LibraryID: registration.ID, Status: "completed", StartedAt: models.Now()}
		if _, err := repo.CreateSyncLog(ctx, log); err != nil {
			t.Fatal(err)
		}
		return log.ID
	}
	recordPresence := func(logID, bookID, calibreID int64, hash string) {
		t.Helper()
		if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
			SyncLogID: logID, LibraryID: registration.ID, CalibreBookID: calibreID,
			BookID: &bookID, FileHash: &hash, MatchingFileHashes: []string{hash},
		}); err != nil {
			t.Fatal(err)
		}
	}
	addCopy := func(logID, bookID, calibreID int64, uuid, hash string) int64 {
		t.Helper()
		mapping := &models.CalibreBookMapping{
			LibraryID: registration.ID, BookID: bookID, CalibreBookID: calibreID,
			SourceBookUUID: uuid, SourceTitleBaseline: &original.Title,
		}
		mappingID, err := repo.CreateBookMapping(ctx, mapping)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, _, err := repo.RefreshMappedBook(ctx, mappingID, registration.LibraryPath, title, uuid, uuid+"-cover.jpg", []CalibreFormatAsset{{
			Format: "epub", EditionFormat: "epub", Path: uuid + ".epub", Hash: hash, Size: 128,
		}}, CalibreSourceFields{}); err != nil {
			t.Fatal(err)
		}
		recordPresence(logID, bookID, calibreID, hash)
		return mappingID
	}
	logID := createCompletedLog()
	addCopy(logID, original.ID, 1, "kept-source", keptHash)
	selected := addCopy(logID, original.ID, 2, "selected-source", selectedHash)
	query := database.Dialect().RewritePlaceholders(`UPDATE books SET cover_image_path = ?, cover_calibre_mapping_id = ? WHERE id = ?`)
	//#nosec G701 -- fixture SQL is fixed and the cover path and IDs are bound
	if _, err := database.Writer().ExecContext(ctx, query, "selected-source-cover.jpg", selected, original.ID); err != nil {
		t.Fatal(err)
	}
	query = database.Dialect().RewritePlaceholders(`UPDATE book_formats SET relative_path = ? WHERE book_id = ? AND format = 'epub'`)
	//#nosec G701 -- fixture SQL is fixed and the format path and book ID are bound
	if _, err := database.Writer().ExecContext(ctx, query, "selected-source.epub", original.ID); err != nil {
		t.Fatal(err)
	}

	assertMatch := func(hash string, want int64) {
		t.Helper()
		id, ambiguous, err := repo.FindCalibreFileMatch(ctx, owner.ID, hash, nil)
		if err != nil || ambiguous || id != want {
			t.Fatalf("bytes %q match = %d, ambiguous %t, %v, want %d", hash, id, ambiguous, err, want)
		}
	}
	assertMatch(selectedHash, original.ID)
	assertMatch(keptHash, original.ID)
	snapshot, err := repo.GetCopySplitSnapshot(ctx, owner.ID, original.ID, selected)
	if err != nil || len(snapshot.Assets) != 1 {
		t.Fatalf("copy snapshot = %+v, %v, want one attachment", snapshot, err)
	}
	authorName := fmt.Sprintf("Contract Calibre Split Author %d", owner.ID)
	tagName := fmt.Sprintf("Contract Calibre Split Tag %d", owner.ID)
	split := CalibreCopySplit{
		Snapshot: snapshot, Token: "confirmed-proposal", SourceKey: sourceKey,
		Book: models.Book{Title: title, Source: sources.CalibreID, MediaType: models.MediaTypeDigital,
			CoverImagePath: "selected-source-cover.jpg"},
		Authors: []models.Author{{Name: authorName}},
		Tags:    []string{tagName, " " + tagName + " ", " "},
	}
	countBefore, err := books.CountTotal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const contestedKey = "calibre-copy-split-competing-source"
	competitor, err := books.CreateCalibreImport(ctx, &models.Book{
		LibraryID: owner.ID, Title: title + " competitor", Source: sources.CalibreID,
	}, CalibreFileWorkKey(strings.Repeat("f", 64)), contestedKey, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	contested := split
	contested.SourceKey = contestedKey
	if _, err := repo.SplitTrackedCopy(ctx, contested); !errors.Is(err, ErrCalibreCopySplitChanged) {
		t.Fatalf("split with a source key owned by another book = %v, want a conflict", err)
	}
	if count, err := books.CountTotal(ctx); err != nil || count != countBefore+1 {
		t.Fatalf("catalog count after split conflict = %d, %v, want %d", count, err, countBefore+1)
	}
	if _, err := NewAuthorRepository(database).GetByName(ctx, split.Authors[0].Name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlinked author after split conflict = %v, want not found", err)
	}
	if _, err := NewTagRepository(database).GetByName(ctx, split.Tags[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlinked tag after split conflict = %v, want not found", err)
	}
	if bound, err := books.FindByCalibreSourceKey(ctx, owner.ID, contestedKey); err != nil || bound.ID != competitor.ID {
		t.Fatalf("competing source binding = %+v, %v, want %d", bound, err, competitor.ID)
	}
	assertMatch(selectedHash, original.ID)

	const originalISBN10 = "0306406152"
	const originalISBN13 = "9780306406157"
	const selectedISBN13 = "9780140328721"
	addISBN := database.Dialect().RewritePlaceholders(`INSERT INTO identifiers (book_id, type, value) VALUES (?, 'isbn10', ?)`)
	//#nosec G701 -- fixture SQL is fixed and the book ID and ISBN are bound
	if _, err := database.Writer().ExecContext(ctx, addISBN, original.ID, originalISBN10); err != nil {
		t.Fatal(err)
	}
	sharedISBN := split
	sharedISBN.ISBN13 = originalISBN13
	if _, err := repo.SplitTrackedCopy(ctx, sharedISBN); !errors.Is(err, ErrCalibreCopySplitISBN) {
		t.Fatalf("split with an ISBN anchored to the original book = %v, want an ISBN conflict", err)
	}
	if _, err := repo.SplitTrackedCopy(ctx, split); !errors.Is(err, ErrCalibreCopySplitChanged) {
		t.Fatalf("split confirmed against a stale catalog ISBN snapshot = %v, want a conflict", err)
	}
	split.Snapshot, err = repo.GetCopySplitSnapshot(ctx, owner.ID, original.ID, selected)
	if err != nil || !slices.Equal(split.Snapshot.ISBNAnchors, []string{originalISBN13}) {
		t.Fatalf("catalog ISBN anchors = %v, %v, want [%s]", split.Snapshot.ISBNAnchors, err, originalISBN13)
	}
	split.ISBN13 = selectedISBN13
	separate, err := repo.SplitTrackedCopy(ctx, split)
	if err != nil || separate == 0 || separate == original.ID {
		t.Fatalf("separate copy = %d, %v, original %d", separate, err, original.ID)
	}
	assertMatch(selectedHash, separate)
	assertMatch(keptHash, original.ID)
	anchors, err := repo.copySplitISBNAnchors(ctx, database.Reader(), separate)
	if err != nil || !slices.Equal(anchors, []string{selectedISBN13}) {
		t.Fatalf("separate catalog ISBN anchors = %v, %v, want [%s]", anchors, err, selectedISBN13)
	}
	keptBook, err := books.GetByID(ctx, original.ID)
	if err != nil || keptBook.CoverImagePath != "" {
		t.Fatalf("original cover after moving its source = %+v, %v", keptBook, err)
	}
	cover, managedCover, err := repo.ListMediaLocations(ctx, separate, "", "selected-source-cover.jpg", "", 0)
	if err != nil || !managedCover || len(cover) != 1 || cover[0].Path != "selected-source-cover.jpg" {
		t.Fatalf("separate source cover = %+v, managed %t, %v", cover, managedCover, err)
	}
	summary, err := NewBookFormatRepository(database).GetByBookAndFormat(ctx, original.ID, "epub")
	if err != nil || summary.RelativePath != "kept-source.epub" {
		t.Fatalf("retained EPUB summary = %+v, %v, want kept source", summary, err)
	}

	if retried, err := repo.SplitTrackedCopy(ctx, split); err != nil || retried != separate {
		t.Fatalf("retry = %d, %v, want %d", retried, err, separate)
	}
	if _, err := repo.GetCompletedCopySplit(ctx, owner.ID, original.ID, selected, "different-proposal"); !errors.Is(err, ErrCalibreCopySplitChanged) {
		t.Fatalf("receipt lookup with a different token = %v, want a conflict", err)
	}
	if _, err := repo.GetCompletedCopySplit(ctx, owner.ID+1000, original.ID, selected, split.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("retry outside library = %v, want not found", err)
	}
	if rebound, err := books.FindByCalibreSourceKey(ctx, owner.ID, sourceKey); err != nil || rebound.ID != separate {
		t.Fatalf("source key = %+v, %v, want %d", rebound, err, separate)
	}
	locations, managed, err := repo.ListMediaLocations(ctx, separate, "epub", "", "", 0)
	if err != nil || !managed || len(locations) != 1 || locations[0].Path != "selected-source.epub" {
		t.Fatalf("separate copy downloads = %+v, managed %t, %v", locations, managed, err)
	}

	// Preserve both inherited observations and observations recorded after
	// the first split if this source is separated from a different peer.
	nativeHash, secondPeerHash := strings.Repeat("c", 64), strings.Repeat("a", 64)
	secondLogID := createCompletedLog()
	recordPresence(secondLogID, separate, 2, nativeHash)
	addCopy(secondLogID, separate, 3, "second-peer", secondPeerHash)
	assertMatch(nativeHash, separate)
	assertMatch(secondPeerHash, separate)
	followup, err := repo.GetCopySplitSnapshot(ctx, owner.ID, separate, selected)
	if err != nil {
		t.Fatal(err)
	}
	movedAgain := split
	movedAgain.Snapshot, movedAgain.Token = followup, "second-proposal"
	movedAgain.ISBN13 = ""
	destination, err := repo.SplitTrackedCopy(ctx, movedAgain)
	if err != nil {
		t.Fatal(err)
	}
	assertMatch(selectedHash, destination)
	assertMatch(nativeHash, destination)
	assertMatch(keptHash, original.ID)
	assertMatch(secondPeerHash, separate)

	if err := books.Delete(ctx, destination); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetCompletedCopySplit(ctx, owner.ID, separate, selected, movedAgain.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("split receipt after deleting the destination = %v, want not found", err)
	}
	assertMatch(selectedHash, 0)
	assertMatch(nativeHash, 0)
	assertMatch(keptHash, original.ID)
	assertMatch(secondPeerHash, separate)
	formats, err := repo.ListSplitDownloadFormats(ctx, separate)
	if err != nil || !slices.Equal(formats, []string{"epub"}) {
		t.Fatalf("retained split formats after deleting the destination = %v, %v, want EPUB", formats, err)
	}

	// A newly recorded source can be split without reclaiming the retired
	// observations at the same Calibre coordinates.
	newHash := strings.Repeat("b", 64)
	reattached := addCopy(createCompletedLog(), original.ID, 2, "new-source", newHash)
	assertMatch(newHash, original.ID)
	fresh, err := repo.GetCopySplitSnapshot(ctx, owner.ID, original.ID, reattached)
	if err != nil {
		t.Fatal(err)
	}
	resplit := split
	resplit.Snapshot, resplit.Token = fresh, "new-source-proposal"
	newDestination, err := repo.SplitTrackedCopy(ctx, resplit)
	if err != nil {
		t.Fatal(err)
	}
	assertMatch(newHash, newDestination)
	assertMatch(selectedHash, 0)
	assertMatch(nativeHash, 0)
	assertMatch(keptHash, original.ID)
}

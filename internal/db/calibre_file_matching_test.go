package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestCalibreFileMatchingCoordinatesByOwner(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	database := &DB{}
	first, peer := NewCalibreRepository(database), NewCalibreRepository(database)
	releaseFirst, err := first.LockFileMatching(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	releaseOther, err := peer.LockFileMatching(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	releaseOther()

	waitCtx, cancelWait := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancelWait()
	if release, err := peer.LockFileMatching(waitCtx, 1); !errors.Is(err, context.DeadlineExceeded) || release != nil {
		t.Fatalf("same-owner wait = %v, want a deadline without a release function", err)
	}
	if release, err := peer.LockFileMatching(waitCtx, 2); !errors.Is(err, context.DeadlineExceeded) || release != nil {
		t.Fatalf("expired acquisition = %v, want a deadline without a release function", err)
	}
	releaseFirst()

	releasePeer, err := peer.LockFileMatching(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	releasePeer()
}

func testCalibreFileKeyCompletion(t *testing.T, database *DB) {
	t.Helper()
	ctx := t.Context()
	repo := NewCalibreRepository(database)
	books := NewBookRepository(database)
	library := &models.CalibreLibrary{
		Name:        calibreContractLibraryNamePrefix + "File Completion",
		LibraryPath: calibreContractPathPrefix + "file-completion",
	}
	if _, err := repo.CreateLibrary(ctx, library); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	sourceKey := CalibreSourceKey(library.LibraryPath, 1, "source")
	book, err := books.CreateCalibreImport(ctx, &models.Book{
		LibraryID: library.OwnerLibraryID,
		Title:     calibreContractBookTitlePrefix + "File Completion",
		Source:    "calibre",
		MediaType: models.MediaTypeDigital,
	}, PendingCalibreFileWorkKey(hash, sourceKey), sourceKey, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := func(matchingHashes []string) *models.CalibreSyncLog {
		t.Helper()
		log := &models.CalibreSyncLog{LibraryID: library.ID}
		if _, err := repo.CreateSyncLog(ctx, log); err != nil {
			t.Fatal(err)
		}
		if err := repo.CreateBookPresence(ctx, &models.CalibreBookPresence{
			SyncLogID: log.ID, LibraryID: library.ID, CalibreBookID: 1,
			BookID: &book.ID, FileHash: &hash, MatchingFileHashes: matchingHashes,
		}); err != nil {
			t.Fatal(err)
		}
		return log
	}
	assertMatch := func(want int64) {
		t.Helper()
		got, ambiguous, err := repo.FindCalibreFileMatch(ctx, library.OwnerLibraryID, hash, nil)
		if err != nil || ambiguous || got != want {
			t.Fatalf("file match = %d, ambiguous %t, %v, want %d", got, ambiguous, err, want)
		}
	}

	first := start([]string{hash})
	assertMatch(0)
	if updated, err := repo.FailRunningSyncLog(ctx, first); err != nil || !updated {
		t.Fatalf("FailRunningSyncLog(running) = %t, %v", updated, err)
	}
	assertMatch(0)

	unverified := start(nil)
	unverified.Status = "completed"
	if err := repo.UpdateSyncLog(ctx, unverified); err != nil {
		t.Fatal(err)
	}
	assertMatch(0)
	if pending, err := books.FindByWorkKeyInLibrary(ctx, library.OwnerLibraryID, PendingCalibreFileWorkKey(hash, sourceKey)); err != nil || pending.ID != book.ID {
		t.Fatalf("unverified observation changed the original reservation: book %+v, %v", pending, err)
	}

	retry := start([]string{hash})
	retry.Status = "completed"
	if err := repo.UpdateSyncLog(ctx, retry); err != nil {
		t.Fatal(err)
	}
	if updated, err := repo.FailRunningSyncLog(ctx, retry); err != nil || updated {
		t.Fatalf("FailRunningSyncLog(completed) = %t, %v, want unchanged", updated, err)
	}
	assertMatch(book.ID)
	if err := repo.DeleteLibrary(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	assertMatch(book.ID)
}

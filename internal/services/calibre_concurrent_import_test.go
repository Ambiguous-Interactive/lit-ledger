package services_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

func TestCalibreConcurrentFirstImportServiceDBContract(t *testing.T) {
	for _, tc := range []struct {
		name, secondYear                 string
		reverse, cancelFirst, otherOwner bool
		retryFirst, ambiguous            bool
	}{
		{name: "shared EPUB matched", secondYear: "1985-02-01"},
		{name: "EPUB-only first", secondYear: "1985-02-01", reverse: true},
		{name: "cancelled publication", secondYear: "1985-02-01", cancelFirst: true},
		{name: "conflicting years", secondYear: "1990-02-01"},
		{name: "independent owner", secondYear: "1985-02-01", otherOwner: true},
		{name: "first recovers a canceled sync", secondYear: "1985-02-01", retryFirst: true},
		{name: "shared digest has two catalog candidates", secondYear: "1985-02-01", ambiguous: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services.RunServiceDBContractForTest(t, "calibre-concurrent-import", func(t *testing.T, database *db.DB) {
				firstService, secondService := newSyncService(t, database), newSyncService(t, database)
				repo := db.NewCalibreRepository(database)
				const shared = "shared EPUB bytes"
				firstAZW3, secondAZW3 := "AZW3 bytes", ""
				if tc.reverse {
					firstAZW3, secondAZW3 = secondAZW3, firstAZW3
				}
				if tc.cancelFirst {
					firstAZW3 = ""
				}
				var ownerID int64
				if tc.otherOwner {
					var err error
					ownerID, err = db.NewLibraryRepository(database).Create(t.Context(), &models.Library{Name: "Other owner"})
					if err != nil {
						t.Fatal(err)
					}
				}
				var priorBooks []int64
				if tc.ambiguous {
					for i, year := range []string{"1970-01-01", "1995-01-01"} {
						prior, _ := seedCalibreSharedFormatLibrary(t, repo, []string{"earlier", "later"}[i], year, shared, "", 0)
						mapping := syncCalibreSharedFormatLibrary(t, firstService, repo, prior)
						priorBooks = append(priorBooks, mapping.BookID)
					}
					if priorBooks[0] == priorBooks[1] {
						t.Fatal("expected two catalog candidates")
					}
				}
				first, firstPath := seedCalibreSharedFormatLibrary(t, repo, "first", "1985-01-01", shared, firstAZW3, 0)
				second, secondPath := seedCalibreSharedFormatLibrary(t, repo, "second", tc.secondYear, shared, secondAZW3, ownerID)

				// Fixture setup uses the Go test timeout. Keep a fresh budget for synchronization.
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				beginFirst := func(runCtx context.Context) (<-chan error, func()) {
					t.Helper()
					atPublication, publish := pauseCalibreReader(t, firstService, first.LibraryPath, "close")
					done := make(chan error, 1)
					go func() {
						_, err := firstService.Sync(runCtx, first.ID)
						done <- err
					}()
					if err := awaitCalibreSyncPause(runCtx, atPublication, done, "first sync publication"); err != nil {
						t.Fatal(err)
					}
					return done, publish
				}
				wait := func(done <-chan error, wantErr error) {
					t.Helper()
					select {
					case err := <-done:
						if !errors.Is(err, wantErr) {
							t.Fatalf("sync = %v, want %v", err, wantErr)
						}
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
				}
				firstCtx, cancelFirst := context.WithCancel(ctx)
				defer cancelFirst()
				if tc.retryFirst {
					abandonedCtx, cancelAbandoned := context.WithCancel(ctx)
					defer cancelAbandoned()
					abandoned, finishAbandoned := beginFirst(abandonedCtx)
					cancelAbandoned()
					finishAbandoned()
					wait(abandoned, context.Canceled)
				}
				firstDone, publishFirst := beginFirst(firstCtx)
				defer publishFirst()

				if tc.otherOwner {
					// An unrelated owner can publish even with the first one paused.
					if _, err := secondService.Sync(ctx, second.ID); err != nil {
						t.Fatal(err)
					}
				} else {
					// The first run cannot publish yet. A canceled waiter must leave
					// no source binding and record a terminal outcome.
					secondCtx, cancelSecond := context.WithTimeout(ctx, 500*time.Millisecond)
					secondLog, err := secondService.Sync(secondCtx, second.ID)
					cancelSecond()
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("second sync while the first cannot publish = %v, want a canceled wait", err)
					}
					if _, err := repo.GetBookMappingByCalibreID(ctx, second.ID, 1); !errors.Is(err, db.ErrNotFound) {
						t.Fatalf("second sync published a mapping before the first completed: %v", err)
					}
					log, err := secondService.GetSyncStatus(ctx, second.ID)
					if err != nil || secondLog == nil || log.ID != secondLog.ID || log.Status != "failed" {
						t.Fatalf("canceled wait persisted sync log %+v, %v, want failed", log, err)
					}
				}

				var secondDone chan error
				if !tc.otherOwner {
					// Admit a retry while the first run still owns publication.
					secondAtMatching, resumeSecond := pauseCalibreReader(t, secondService, second.LibraryPath, "tags")
					defer resumeSecond()
					secondDone = make(chan error, 1)
					go func() {
						_, err := secondService.Sync(ctx, second.ID)
						secondDone <- err
					}()
					if err := awaitCalibreSyncPause(ctx, secondAtMatching, secondDone, "second sync matching"); err != nil {
						t.Fatal(err)
					}
					resumeSecond()
				}
				if tc.cancelFirst {
					cancelFirst()
				}
				publishFirst()
				var firstError error
				if tc.cancelFirst {
					firstError = context.Canceled
				}
				wait(firstDone, firstError)
				if secondDone != nil {
					wait(secondDone, nil)
				}

				firstMapping, err := repo.GetBookMappingByCalibreID(ctx, first.ID, 1)
				if err != nil {
					t.Fatal(err)
				}
				secondMapping, err := repo.GetBookMappingByCalibreID(ctx, second.ID, 1)
				if err != nil {
					t.Fatal(err)
				}
				wantMatch := !tc.cancelFirst && !tc.otherOwner && !tc.ambiguous && tc.secondYear == "1985-02-01"
				if matched := firstMapping.BookID == secondMapping.BookID; matched != wantMatch {
					t.Fatalf("simultaneous first imports mapped to books %d and %d, want match = %t", firstMapping.BookID, secondMapping.BookID, wantMatch)
				}
				for _, priorID := range priorBooks {
					if firstMapping.BookID == priorID || secondMapping.BookID == priorID {
						t.Fatalf("ambiguous bytes attached to prior catalog book %d", priorID)
					}
				}
				for i, library := range []*models.CalibreLibrary{first, second} {
					mapping := []*models.CalibreBookMapping{firstMapping, secondMapping}[i]
					if repeat := syncCalibreSharedFormatLibrary(t, newSyncService(t, database), repo, library); repeat.ID != mapping.ID || repeat.BookID != mapping.BookID {
						t.Fatalf("retry mapping = %d/%d, want original %d/%d", repeat.ID, repeat.BookID, mapping.ID, mapping.BookID)
					}
				}
				if !wantMatch {
					return
				}
				locations, managed, err := repo.ListMediaLocations(ctx, firstMapping.BookID, "epub", "", "", 0)
				if err != nil || !managed || len(locations) != 2 ||
					locations[0].Root != first.LibraryPath || filepath.FromSlash(locations[0].Path) != firstPath ||
					locations[1].Root != second.LibraryPath || filepath.FromSlash(locations[1].Path) != secondPath {
					t.Fatalf("EPUB download locations = %+v, managed %t, %v, want both original paths", locations, managed, err)
				}
			})
		})
	}
}

func awaitCalibreSyncPause(ctx context.Context, entered <-chan struct{}, done <-chan error, stage string) error {
	select {
	case <-entered:
		return nil
	case err := <-done:
		if err == nil {
			return fmt.Errorf("%s completed before reaching the Calibre reader pause", stage)
		}
		return fmt.Errorf("%s returned before reaching the Calibre reader pause: %w", stage, err)
	case <-ctx.Done():
		return fmt.Errorf("waiting for the Calibre reader pause at %s: %w", stage, ctx.Err())
	}
}

func TestAwaitCalibreSyncPause(t *testing.T) {
	t.Parallel()

	syncErr := errors.New("reader open failed")
	for _, tc := range []struct {
		name    string
		entered bool
		done    bool
		syncErr error
		wantErr error
		wantMsg string
	}{
		{name: "reader paused", entered: true},
		{
			name: "sync returned an error", done: true, syncErr: syncErr, wantErr: syncErr,
			wantMsg: "first sync publication returned before reaching the Calibre reader pause: reader open failed",
		},
		{
			name: "sync completed early", done: true,
			wantMsg: "first sync publication completed before reaching the Calibre reader pause",
		},
		{
			name: "reader wait timed out", wantErr: context.DeadlineExceeded,
			wantMsg: "waiting for the Calibre reader pause at first sync publication: context deadline exceeded",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entered := make(chan struct{})
			done := make(chan error, 1)
			ctx := t.Context()
			if tc.entered {
				close(entered)
			}
			if tc.done {
				done <- tc.syncErr
			}
			if errors.Is(tc.wantErr, context.DeadlineExceeded) {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Time{})
				defer cancel()
			}
			err := awaitCalibreSyncPause(ctx, entered, done, "first sync publication")
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || err.Error() != tc.wantMsg || (tc.wantErr != nil && !errors.Is(err, tc.wantErr)) {
				t.Fatalf("awaitCalibreSyncPause() = %v, want %q wrapping %v", err, tc.wantMsg, tc.wantErr)
			}
		})
	}
}

func TestCalibreSyncMatchesVerifiedRowsWithinOneRegistrationServiceDBContract(t *testing.T) {
	services.RunServiceDBContractForTest(t, "calibre-same-registration-file-matching", func(t *testing.T, database *db.DB) {
		ctx := t.Context()
		root := seedCalibreRegistrationRoot(t, ctx, "First", "Other")
		if err := os.WriteFile(filepath.Join(root, "Other", "copy.epub"), []byte("First"), 0o600); err != nil {
			t.Fatal(err)
		}
		service := newSyncService(t, database)
		repo := db.NewCalibreRepository(database)
		library, err := service.AddLibrary(ctx, "Both copies", root)
		if err != nil {
			t.Fatal(err)
		}

		first := syncCalibreSharedFormatLibrary(t, service, repo, library)
		second, err := repo.GetBookMappingByCalibreID(ctx, library.ID, 2)
		if err != nil || second.BookID != first.BookID {
			t.Fatalf("second source mapping = %+v, %v, want book %d", second, err, first.BookID)
		}
		locations, managed, err := repo.ListMediaLocations(ctx, first.BookID, "epub", "", "", 0)
		if err != nil || !managed || len(locations) != 2 {
			t.Fatalf("download locations = %+v, managed %t, %v, want both files", locations, managed, err)
		}
	})
}

func TestCalibreSyncRetainsVerifiedFileKeyAfterRemovingRegistrationServiceDBContract(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cancelPeer bool
	}{
		{name: "completed source keeps its file key"},
		{name: "canceled same-file peer does not prevent promotion", cancelPeer: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services.RunServiceDBContractForTest(t, "calibre-completed-file-key", func(t *testing.T, database *db.DB) {
				const shared = "shared EPUB bytes"
				const year = "1985-01-01"
				repo := db.NewCalibreRepository(database)
				service := newSyncService(t, database)
				var canceledBookID int64
				if tc.cancelPeer {
					peer, _ := seedCalibreSharedFormatLibrary(t, repo, "canceled peer", year, shared, "", 0)
					ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
					defer cancel()
					peerService := newSyncService(t, database)
					entered, resume := pauseCalibreReader(t, peerService, peer.LibraryPath, "close")
					defer resume()
					peerCtx, cancelPeer := context.WithCancel(ctx)
					defer cancelPeer()
					done := make(chan error, 1)
					go func() {
						_, err := peerService.Sync(peerCtx, peer.ID)
						done <- err
					}()
					if err := awaitCalibreSyncPause(ctx, entered, done, "peer sync publication"); err != nil {
						t.Fatal(err)
					}
					cancelPeer()
					resume()
					select {
					case err := <-done:
						if !errors.Is(err, context.Canceled) {
							t.Fatalf("peer sync = %v, want canceled", err)
						}
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					}
					mapping, err := repo.GetBookMappingByCalibreID(ctx, peer.ID, 1)
					if err != nil {
						t.Fatal(err)
					}
					canceledBookID = mapping.BookID
				}

				first, _ := seedCalibreSharedFormatLibrary(t, repo, "first", year, shared, "", 0)
				firstMapping := syncCalibreSharedFormatLibrary(t, service, repo, first)
				if firstMapping.BookID == canceledBookID {
					t.Fatalf("completed source used the canceled peer's catalog book %d", canceledBookID)
				}
				if err := repo.DeleteLibrary(t.Context(), first.ID); err != nil {
					t.Fatal(err)
				}
				second, _ := seedCalibreSharedFormatLibrary(t, repo, "second", year, shared, "", 0)
				secondMapping := syncCalibreSharedFormatLibrary(t, service, repo, second)
				if secondMapping.BookID != firstMapping.BookID {
					t.Fatalf("reconnecting the same bytes mapped to %d, want retained catalog book %d", secondMapping.BookID, firstMapping.BookID)
				}
			})
		})
	}
}

func TestCalibreSyncIgnoresReplacementBytesFromMappedLegacyRowServiceDBContract(t *testing.T) {
	services.RunServiceDBContractForTest(t, "calibre-same-registration-legacy-replacement", func(t *testing.T, database *db.DB) {
		ctx := t.Context()
		repo := db.NewCalibreRepository(database)
		root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{{
			id: 1, title: "Same title", relPath: "old",
			formats: []seedFormat{{format: "epub", name: "book", content: "original"}},
		}})
		service := newSyncService(t, database)
		registration, err := service.AddLibrary(ctx, "Legacy", root)
		if err != nil {
			t.Fatal(err)
		}
		original := syncCalibreSharedFormatLibrary(t, service, repo, registration)
		source := openCalibreSharedFormatSource(t, root)
		if _, err := source.ExecContext(ctx, `UPDATE books SET path = 'replacement' WHERE id = 1;
			INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified)
			VALUES (2, 'Different title', '', '2020-01-01', '2020-01-01', 0.0, '', 'incoming', 0, '2024-01-01');
			INSERT INTO data (book, format, uncompressed_size, name) VALUES (2, 'EPUB', 8, 'book');`); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{"replacement", "incoming"} {
			if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, dir, "book.epub"), []byte("replaced"), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		repeat := syncCalibreSharedFormatLibrary(t, service, repo, registration)
		if repeat.ID != original.ID || repeat.BookID != original.BookID {
			t.Fatalf("legacy source mapping = %d/%d, want original %d/%d", repeat.ID, repeat.BookID, original.ID, original.BookID)
		}
		incoming, err := repo.GetBookMappingByCalibreID(ctx, registration.ID, 2)
		if err != nil {
			t.Fatal(err)
		}
		if incoming.BookID == original.BookID {
			t.Fatalf("replacement bytes from a legacy row attached a new row to catalog book %d", original.BookID)
		}
	})
}

func TestCalibreCompletedLegacyFileMatchingServiceDBContract(t *testing.T) {
	const originalPDF = "original PDF"
	for _, tc := range []struct {
		name                                              string
		replace, uuid, reconnect, move, pending, wantSame bool
		changePDF, missingPDF, ambiguousLegacyFiles       bool
	}{
		{name: "unchanged legacy source", wantSame: true},
		{name: "reused legacy ID", replace: true},
		{name: "re-register unchanged legacy root", reconnect: true, wantSame: true},
		{name: "re-register equivalent bytes at a new path", reconnect: true, move: true, wantSame: true},
		{name: "re-register moved EPUB with duplicate unscoped paths", reconnect: true, move: true, ambiguousLegacyFiles: true, wantSame: true},
		{name: "re-register moved copy with changed secondary format", reconnect: true, move: true, changePDF: true, wantSame: true},
		{name: "re-register moved ISBN copy with missing secondary format", reconnect: true, move: true, missingPDF: true},
		{name: "retry pending legacy import before asset writes", pending: true, wantSame: true},
		{name: "re-register reused legacy ID", reconnect: true, replace: true},
		{name: "UUID-backed format change", replace: true, uuid: true, wantSame: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services.RunServiceDBContractForTest(t, "calibre-completed-legacy-file", func(t *testing.T, database *db.DB) {
				ctx := t.Context()
				repo := db.NewCalibreRepository(database)
				formats := []seedFormat{{format: "epub", name: "book", content: "original"}}
				if tc.move {
					formats = append(formats, seedFormat{format: "pdf", name: "book", content: originalPDF})
				}
				root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{{
					id: 1, title: "Same title", relPath: "original",
					formats: formats,
				}})
				service := newSyncService(t, database)
				registration, err := service.AddLibrary(ctx, "Legacy", root)
				if err != nil {
					t.Fatal(err)
				}
				source := openCalibreSharedFormatSource(t, root)
				if tc.uuid {
					if _, err := source.ExecContext(ctx, "ALTER TABLE books ADD COLUMN uuid TEXT; UPDATE books SET uuid = 'original-uuid' WHERE id = 1"); err != nil {
						t.Fatal(err)
					}
				}
				if tc.missingPDF {
					if _, err := source.ExecContext(ctx, "INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', '9780312932084')"); err != nil {
						t.Fatal(err)
					}
				}
				var original *models.CalibreBookMapping
				if tc.pending {
					normalizedRoot, err := db.NormalizeCalibreSourceRoot(root)
					if err != nil {
						t.Fatal(err)
					}
					sourceKey := db.CalibreSourceKey(normalizedRoot, 1, "", "same title", "2020-01-01")
					digest := fmt.Sprintf("%x", sha256.Sum256([]byte("original")))
					book, err := db.NewBookRepository(database).CreateCalibreImport(ctx, &models.Book{
						LibraryID: registration.OwnerLibraryID, Title: "Same title", PublicationDate: "2020-01-01",
						Source: "calibre", MediaType: models.MediaTypeDigital,
					}, db.PendingCalibreFileWorkKey(digest, sourceKey), sourceKey, nil, nil)
					if err != nil {
						t.Fatal(err)
					}
					original = &models.CalibreBookMapping{BookID: book.ID}
				} else {
					original = syncCalibreSharedFormatLibrary(t, service, repo, registration)
				}
				if tc.ambiguousLegacyFiles {
					edition, err := db.NewEditionsRepository(database).UpsertByBookSourceFormat(ctx, &models.Edition{
						BookID: original.BookID, SourceID: "calibre", Format: "epub",
					})
					if err != nil {
						t.Fatal(err)
					}
					hash := fmt.Sprintf("%x", sha256.Sum256([]byte("earlier recorded bytes")))
					if _, err := repo.InsertDigitalFileForEdition(ctx, edition, "legacy/earlier.epub", hash, 1); err != nil {
						t.Fatal(err)
					}
				}
				if tc.reconnect {
					if err := service.DeleteLibrary(ctx, registration.ID); err != nil {
						t.Fatal(err)
					}
					if mapping, err := repo.GetBookMappingByCalibreID(ctx, registration.ID, 1); !errors.Is(err, db.ErrNotFound) {
						t.Fatalf("deleted registration mapping = %+v, %v, want missing", mapping, err)
					}
				}
				content := "original"
				if tc.replace {
					content = "replaced"
					if _, err := source.ExecContext(ctx, "UPDATE books SET path = 'replacement' WHERE id = 1"); err != nil {
						t.Fatal(err)
					}
					dir := filepath.Join(root, "replacement")
					if err := os.Mkdir(dir, 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, "book.epub"), []byte(content), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if tc.move {
					if err := os.Rename(filepath.Join(root, "original"), filepath.Join(root, "moved")); err != nil {
						t.Fatal(err)
					}
					if _, err := source.ExecContext(ctx, "UPDATE books SET path = 'moved' WHERE id = 1"); err != nil {
						t.Fatal(err)
					}
				}
				if tc.changePDF {
					if err := os.WriteFile(filepath.Join(root, "moved", "book.pdf"), []byte("replaced PDF"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if tc.missingPDF {
					if err := os.Remove(filepath.Join(root, "moved", "book.pdf")); err != nil {
						t.Fatal(err)
					}
				}
				if tc.reconnect {
					registration, err = service.AddLibrary(ctx, "Legacy re-registered", root)
					if err != nil {
						t.Fatal(err)
					}
				}
				repeat := syncCalibreSharedFormatLibrary(t, service, repo, registration)
				if repeat.BookID != original.BookID || repeat.SourceBookUUID != original.SourceBookUUID || (!tc.reconnect && !tc.pending && repeat.ID != original.ID) {
					t.Fatalf("source retry changed original mapping %+v to %+v", original, repeat)
				}
				if tc.reconnect || tc.pending {
					format, err := db.NewBookFormatRepository(database).GetByBookAndFormat(ctx, original.BookID, "epub")
					wantPath, wantHash := filepath.Join("original", "book.epub"), fmt.Sprintf("%x", sha256.Sum256([]byte("original")))
					if tc.move {
						wantPath = filepath.Join("moved", "book.epub")
					}
					if err != nil || filepath.FromSlash(format.RelativePath) != wantPath {
						t.Fatalf("re-registered download format = %+v, %v, want %q", format, err, wantPath)
					}
					locations, managed, err := repo.ListMediaLocations(ctx, original.BookID, "epub", "", format.RelativePath, format.SizeBytes)
					if err != nil || !managed || len(locations) != 1 || locations[0].Root != root || filepath.FromSlash(locations[0].Path) != wantPath || locations[0].ExpectedHash != wantHash {
						t.Fatalf("download = %+v, managed %t, %v, want path %q, hash %q", locations, managed, err, wantPath, wantHash)
					}
					bytes, err := os.ReadFile(filepath.Join(locations[0].Root, locations[0].Path))
					if err != nil || string(bytes) != "original" {
						t.Fatalf("saved download = %q, %v, want original bytes", bytes, err)
					}
				}
				if tc.move {
					format, err := db.NewBookFormatRepository(database).GetByBookAndFormat(ctx, original.BookID, "pdf")
					if err != nil {
						t.Fatal(err)
					}
					locations, managed, err := repo.ListMediaLocations(ctx, original.BookID, "pdf", "", format.RelativePath, format.SizeBytes)
					if err != nil || !managed {
						t.Fatalf("PDF download locations = %+v, managed %t, %v", locations, managed, err)
					}
					movedPath := filepath.Join("moved", "book.pdf")
					wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte(originalPDF)))
					if tc.changePDF || tc.missingPDF {
						for _, location := range locations {
							if filepath.FromSlash(location.Path) == movedPath || location.ExpectedHash != wantHash {
								t.Fatalf("changed PDF leaked into catalog downloads: %+v", locations)
							}
						}
					} else {
						if len(locations) != 1 || locations[0].Root != root || filepath.FromSlash(locations[0].Path) != movedPath || locations[0].ExpectedHash != wantHash {
							t.Fatalf("PDF download = %+v, want relocated path %q, hash %q", locations, movedPath, wantHash)
						}
						bytes, err := os.ReadFile(filepath.Join(locations[0].Root, locations[0].Path))
						if err != nil || string(bytes) != originalPDF {
							t.Fatalf("saved PDF download = %q, %v, want original bytes", bytes, err)
						}
					}

				}
				versions, err := repo.ListVersionsForBook(ctx, original.BookID)
				wantVersions := []string{fmt.Sprintf("%x", sha256.Sum256([]byte("original")))}
				if tc.missingPDF {
					wantVersions = nil
				} else if tc.reconnect {
					wantVersions[0] = fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
				} else if tc.replace {
					wantVersions = append(wantVersions, fmt.Sprintf("%x", sha256.Sum256([]byte(content))))
				}
				gotVersions := make([]string, 0, len(versions))
				for _, version := range versions {
					gotVersions = append(gotVersions, version.Hash)
				}
				slices.Sort(wantVersions)
				slices.Sort(gotVersions)
				if err != nil || !slices.Equal(gotVersions, wantVersions) {
					t.Fatalf("observed versions = %v, %v, want %v", gotVersions, err, wantVersions)
				}

				peer, peerPath := seedCalibreSharedFormatLibrary(t, repo, "Peer", "2020-01-01", content, "", registration.OwnerLibraryID)
				copy := syncCalibreSharedFormatLibrary(t, service, repo, peer)
				if same := copy.BookID == original.BookID; same != tc.wantSame {
					t.Fatalf("peer book = %d, original = %d, want same = %t", copy.BookID, original.BookID, tc.wantSame)
				}
				locations, _, err := repo.ListMediaLocations(ctx, copy.BookID, "epub", "", "", 0)
				if err != nil || !slices.ContainsFunc(locations, func(location db.CalibreMediaLocation) bool {
					return location.Root == peer.LibraryPath && filepath.FromSlash(location.Path) == peerPath
				}) {
					t.Fatalf("peer download locations = %+v, %v, want path %q", locations, err, peerPath)
				}
				if tc.uuid && !slices.ContainsFunc(locations, func(location db.CalibreMediaLocation) bool {
					return location.Root == root && filepath.FromSlash(location.Path) == filepath.Join("replacement", "book.epub")
				}) {
					t.Fatalf("download locations lost the changed UUID-backed EPUB: %+v", locations)
				}
			})
		})
	}
}

func TestCalibreLegacyDownloadUsesVerifiedOlderCatalogPathServiceDBContract(t *testing.T) {
	services.RunServiceDBContractForTest(t, "calibre-legacy-moved-summary", func(t *testing.T, database *db.DB) {
		ctx := t.Context()
		repo := db.NewCalibreRepository(database)
		service := newSyncService(t, database)
		root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{{
			id: 1, title: "Legacy title", relPath: "old",
			formats: []seedFormat{{format: "epub", name: "book", content: "original"}},
		}})
		library, err := service.AddLibrary(ctx, "Legacy", root)
		if err != nil {
			t.Fatal(err)
		}
		mapping := syncCalibreSharedFormatLibrary(t, service, repo, library)
		if err := os.Rename(filepath.Join(root, "old"), filepath.Join(root, "moved")); err != nil {
			t.Fatal(err)
		}
		// An older retry replaced the catalog format before the unique file
		// hash stopped it from inserting the new digital_files path.
		moved := filepath.Join("moved", "book.epub")
		if err := db.NewBookFormatRepository(database).Replace(ctx, mapping.BookID, []models.BookFormat{
			{Format: "epub", RelativePath: moved, SizeBytes: 8},
		}); err != nil {
			t.Fatal(err)
		}
		locations, managed, err := repo.ListMediaLocations(ctx, mapping.BookID, "epub", "", moved, 8)
		wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte("original")))
		if err != nil || !managed || !slices.ContainsFunc(locations, func(location db.CalibreMediaLocation) bool {
			return location.Root == root && filepath.FromSlash(location.Path) == moved && location.ExpectedHash == wantHash && location.Size == 8
		}) {
			t.Fatalf("download locations = %+v, managed %t, %v, want moved path with original digest", locations, managed, err)
		}
	})
}

func TestCalibreSyncRecordsCancellationDuringCompletionServiceDBContract(t *testing.T) {
	services.RunServiceDBContractForTest(t, "calibre-cancel-completion", func(t *testing.T, database *db.DB) {
		if database.Dialect().Name() != dialect.NamePostgres {
			t.Skip("requires a row-level lock")
		}
		repo := db.NewCalibreRepository(database)
		first, _ := seedCalibreSharedFormatLibrary(t, repo, "first", "1985-01-01", "bytes", "", 0)
		service := newSyncService(t, database)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		runCtx, cancelRun := context.WithCancel(ctx)
		defer cancelRun()
		entered, resume := pauseCalibreReader(t, service, first.LibraryPath, "close")
		defer resume()
		result := make(chan error, 1)
		go func() { _, err := service.Sync(runCtx, first.ID); result <- err }()
		if err := awaitCalibreSyncPause(ctx, entered, result, "sync publication"); err != nil {
			t.Fatal(err)
		}
		running, err := service.GetSyncStatus(ctx, first.ID)
		if err != nil || running.Status != "running" {
			t.Fatalf("initial log = %+v, %v", running, err)
		}
		tx, err := database.Writer().BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var blockerPID int
		if err := tx.QueryRowContext(ctx, "SELECT pg_backend_pid() FROM calibre_sync_log WHERE id = $1 FOR NO KEY UPDATE", running.ID).Scan(&blockerPID); err != nil {
			t.Fatal(err)
		}
		resume()
		// This row lock lets the presence write proceed but holds the
		// terminal status transaction open until the caller cancels.
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			var waiting bool
			query := "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)) AND query LIKE 'UPDATE calibre_sync_log SET status%')"
			if err := database.Reader().QueryRowContext(ctx, query, blockerPID).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal("sync did not reach its completion write")
			case <-ticker.C:
			}
		}
		cancelRun()
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-result:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("sync = %v, want cancellation", err)
			}
		case <-ctx.Done():
			t.Fatal("sync did not stop")
		}
		terminal, err := service.GetSyncStatus(t.Context(), first.ID)
		if err != nil || terminal.Status != "failed" {
			t.Fatalf("status = %+v, %v, want failure", terminal, err)
		}
		peer, _ := seedCalibreSharedFormatLibrary(t, repo, "peer", "1985-01-01", "bytes", "", 0)
		peerMapping := syncCalibreSharedFormatLibrary(t, newSyncService(t, database), repo, peer)
		canceledMapping, err := repo.GetBookMappingByCalibreID(t.Context(), first.ID, 1)
		if err != nil || canceledMapping.BookID == peerMapping.BookID {
			t.Fatalf("peer book %d used canceled completion evidence from %+v, %v", peerMapping.BookID, canceledMapping, err)
		}
	})
}

func TestCalibreSyncMatchesVerifiedMappedRetryWithinOneRegistrationServiceDBContract(t *testing.T) {
	for _, tc := range []struct {
		name   string
		legacy bool
	}{
		{name: "source UUID"},
		{name: "legacy reservation", legacy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services.RunServiceDBContractForTest(t, "calibre-retry-within", func(t *testing.T, database *db.DB) {
				fixtureCtx := t.Context()
				repo := db.NewCalibreRepository(database)
				first, _ := seedCalibreSharedFormatLibrary(t, repo, "first", "1985-01-01", "bytes", "", 0)
				source := openCalibreSharedFormatSource(t, first.LibraryPath)
				var secondUUID any = "second"
				if tc.legacy {
					if _, err := source.ExecContext(fixtureCtx, "UPDATE books SET uuid = NULL"); err != nil {
						t.Fatal(err)
					}
					secondUUID = nil
				}
				service := newSyncService(t, database)
				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				runCtx, cancelRun := context.WithCancel(ctx)
				defer cancelRun()
				entered, resume := pauseCalibreReader(t, service, first.LibraryPath, "close")
				defer resume()
				result := make(chan error, 1)
				go func() { _, err := service.Sync(runCtx, first.ID); result <- err }()
				if err := awaitCalibreSyncPause(ctx, entered, result, "first sync publication"); err != nil {
					t.Fatal(err)
				}
				cancelRun()
				resume()
				select {
				case err := <-result:
					if !errors.Is(err, context.Canceled) {
						t.Fatalf("sync = %v, want cancellation", err)
					}
				case <-ctx.Done():
					t.Fatal("sync did not stop")
				}
				if _, err := source.ExecContext(fixtureCtx, `INSERT INTO books (id, title, sort, timestamp, pubdate, series_index, author_sort, path, has_cover, last_modified, uuid)
			VALUES (2, 'One Title', '', '2020-01-01', '1985-01-01', 0.0, '', 'second', 0, '2024-01-01', ?)`, secondUUID); err != nil {
					t.Fatal(err)
				}
				if _, err := source.ExecContext(fixtureCtx, "INSERT INTO data (book, format, uncompressed_size, name) VALUES (2, 'EPUB', 5, 'second')"); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(first.LibraryPath, "second")
				if err := os.Mkdir(path, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(path, "second.epub"), []byte("bytes"), 0o600); err != nil {
					t.Fatal(err)
				}
				bookA := syncCalibreSharedFormatLibrary(t, newSyncService(t, database), repo, first)
				bookB, err := repo.GetBookMappingByCalibreID(fixtureCtx, first.ID, 2)
				if err != nil || bookB.BookID != bookA.BookID {
					t.Fatalf("second mapping = %+v, %v; want book %d", bookB, err, bookA.BookID)
				}
			})
		})
	}
}

func TestCalibreSyncUnverifiedLegacyRefreshDoesNotDelayFirstImportServiceDBContract(t *testing.T) {
	services.RunServiceDBContractForTest(t, "calibre-concurrent-legacy-replacement", func(t *testing.T, database *db.DB) {
		fixtureCtx := t.Context()
		repo := db.NewCalibreRepository(database)
		service := newSyncService(t, database)
		root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{{
			id: 1, title: "Same title", relPath: "old",
			formats: []seedFormat{{format: "epub", name: "book", content: "original"}},
		}})
		legacy, err := service.AddLibrary(fixtureCtx, "Legacy", root)
		if err != nil {
			t.Fatal(err)
		}
		original := syncCalibreSharedFormatLibrary(t, service, repo, legacy)
		source := openCalibreSharedFormatSource(t, root)
		if _, err := source.ExecContext(fixtureCtx, "UPDATE books SET path = 'replacement' WHERE id = 1"); err != nil {
			t.Fatal(err)
		}
		const replacement = "replaced"
		dir := filepath.Join(root, "replacement")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "book.epub"), []byte(replacement), 0o600); err != nil {
			t.Fatal(err)
		}

		peer, _ := seedCalibreSharedFormatLibrary(t, repo, "peer", "2020-01-01", replacement, "", 0)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		atPublication, publish := pauseCalibreReader(t, service, root, "close")
		defer publish()
		done := make(chan error, 1)
		go func() {
			_, err := service.Sync(ctx, legacy.ID)
			done <- err
		}()
		if err := awaitCalibreSyncPause(ctx, atPublication, done, "legacy sync publication"); err != nil {
			t.Fatal(err)
		}

		peerCtx, cancelPeer := context.WithTimeout(ctx, 5*time.Second)
		defer cancelPeer()
		if _, err := newSyncService(t, database).Sync(peerCtx, peer.ID); err != nil {
			t.Fatalf("first import waited for an unverified legacy observation: %v", err)
		}
		publish()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		mapping, err := repo.GetBookMappingByCalibreID(fixtureCtx, peer.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if mapping.BookID == original.BookID {
			t.Fatalf("replacement bytes attached the peer to original book %d", original.BookID)
		}
	})
}

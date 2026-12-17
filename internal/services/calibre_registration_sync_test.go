package services_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
)

type pausedCalibreReader struct {
	*calibre.Reader
	pauseAt string
	entered chan struct{}
	resume  chan struct{}
}

func pauseCalibreReader(t *testing.T, service *services.CalibreSyncService, root, pauseAt string) (<-chan struct{}, func()) {
	t.Helper()
	entered, resume := make(chan struct{}), make(chan struct{})
	service.SetReaderOpenerForTest(func(path string) (services.CalibreReaderForTest, error) {
		reader, err := calibre.NewReader(filepath.Join(path, "metadata.db"))
		if err != nil || path != root {
			return reader, err
		}
		return pausedCalibreReader{reader, pauseAt, entered, resume}, nil
	})
	release := sync.OnceFunc(func() { close(resume) })
	t.Cleanup(release)
	return entered, release
}

func (r pausedCalibreReader) wait(stage string) {
	if r.pauseAt == stage {
		close(r.entered)
		<-r.resume
	}
}

func (r pausedCalibreReader) ListBooksForSync(ctx context.Context, includeFormats func(*calibre.CalibreBook) bool, observe func(*calibre.CalibreBook)) ([]calibre.CalibreBook, error) {
	books, err := r.Reader.ListBooksForSync(ctx, includeFormats, observe)
	r.wait("list")
	return books, err
}

func (r pausedCalibreReader) GetBookForSync(ctx context.Context, id int64) (*calibre.CalibreBook, error) {
	r.wait(fmt.Sprintf("file recheck %d", id))
	return r.Reader.GetBookForSync(ctx, id)
}

func (r pausedCalibreReader) GetBookTags(ctx context.Context, id int64) ([]string, error) {
	tags, err := r.Reader.GetBookTags(ctx, id)
	r.wait("tags")
	return tags, err
}

func (r pausedCalibreReader) Close() error {
	err := r.Reader.Close()
	r.wait("close")
	return err
}

func seedCalibreRegistrationRoot(t *testing.T, ctx context.Context, titles ...string) string {
	t.Helper()
	root := t.TempDir()
	books := make([]seedBookWithFormats, 0, len(titles))
	for i, title := range titles {
		books = append(books, seedBookWithFormats{
			id: int64(i) + 1, title: title, relPath: title,
			formats: []seedFormat{{format: "epub", name: "copy", content: title}},
		})
	}
	createTestCalibreDBWithFormats(t, root, books)
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if _, err := source.ExecContext(ctx, "ALTER TABLE books ADD COLUMN uuid TEXT; UPDATE books SET uuid = title"); err != nil {
		t.Fatal(err)
	}
	return root
}

func waitForCalibreRead(t *testing.T, ctx context.Context, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("old sync did not reach the Calibre reader")
	}
}

func changePausedCalibreRegistration(t *testing.T, ctx context.Context, change func() error, release func()) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- change() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		release()
		t.Fatal("changing the registration waited for a paused Calibre reader")
	}
}

func TestCalibreRegistrationPublicationServiceDBContract(t *testing.T) {
	for _, tc := range []struct {
		name      string
		pauseAt   string
		replace   bool
		omitOwner bool
	}{
		{name: "repoint after list", pauseAt: "list"},
		{name: "repoint during import", pauseAt: "tags"},
		{name: "legacy repoint with omitted owner", pauseAt: "list", omitOwner: true},
		{name: "remove and replace", pauseAt: "list", replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services.RunServiceDBContractForTest(t, "calibre_registration", func(t *testing.T, database *db.DB) {
				fixtureCtx := t.Context()
				bus := eventbus.New()
				t.Cleanup(bus.Close)
				_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicJobs}, 16)
				t.Cleanup(unsubscribe)
				service := newSyncService(t, database, services.WithBus(bus))
				repo := db.NewCalibreRepository(database)
				books := db.NewBookRepository(database)

				oldRoot := seedCalibreRegistrationRoot(t, fixtureCtx, "Old work")
				newRoot := seedCalibreRegistrationRoot(t, fixtureCtx, "New work")
				owner := &models.Library{Name: "Calibre owner"}
				if _, err := db.NewLibraryRepository(database).Create(fixtureCtx, owner); err != nil {
					t.Fatal(err)
				}
				retained := &models.Book{LibraryID: owner.ID, Title: "Old work", Description: "Curated description"}
				retainedID, err := books.Create(fixtureCtx, retained)
				if err != nil {
					t.Fatal(err)
				}
				library := &models.CalibreLibrary{Name: "Library", LibraryPath: oldRoot, IsActive: true, OwnerLibraryID: owner.ID}
				if _, err := repo.CreateLibrary(fixtureCtx, library); err != nil {
					t.Fatal(err)
				}

				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				entered, release := pauseCalibreReader(t, service, oldRoot, tc.pauseAt)
				type syncResult struct {
					log *models.CalibreSyncLog
					err error
				}
				done := make(chan syncResult, 1)
				go func() {
					log, err := service.Sync(ctx, library.ID)
					done <- syncResult{log: log, err: err}
				}()
				defer release()
				waitForCalibreRead(t, ctx, entered)

				current := library
				changePausedCalibreRegistration(t, ctx, func() error {
					if tc.omitOwner {
						current = &models.CalibreLibrary{ID: library.ID, Name: library.Name, LibraryPath: newRoot, IsActive: true}
						return service.UpdateLibrary(ctx, current)
					}
					if !tc.replace {
						var err error
						current, err = service.UpdateLibrarySettings(ctx, library.ID, library.Name, newRoot, nil)
						return err
					}
					if err := service.DeleteLibrary(ctx, library.ID); err != nil {
						return err
					}
					var err error
					current, err = service.AddLibrary(ctx, "Replacement", newRoot)
					return err
				}, release)
				if tc.replace {
					removed := waitForCalibreSyncEvent(t, ctx, events, eventbus.ActionDeleted)
					if !slices.ContainsFunc(removed.Invalidate, func(key []string) bool {
						return slices.Equal(key, []string{"jobs", "active"})
					}) {
						t.Errorf("removed sync event does not invalidate active jobs: %+v", removed)
					}
					if database.Dialect().Name() == dialect.NameSQLite && current.ID != library.ID {
						t.Fatalf("SQLite registration ID = %d, want reused ID %d", current.ID, library.ID)
					}
					if _, err := service.Sync(ctx, current.ID); err != nil {
						t.Fatalf("replacement sync while old reader is paused: %v", err)
					}
				}
				release()
				var oldLog *models.CalibreSyncLog
				select {
				case result := <-done:
					oldLog = result.log
					wantReason := "calibre registration changed during sync"
					if tc.replace {
						wantReason = "calibre registration removed during sync"
					}
					if result.err == nil || !strings.Contains(result.err.Error(), wantReason) {
						t.Errorf("old sync error = %v, want registration change", result.err)
					}
				case <-ctx.Done():
					t.Fatal("old sync did not return after releasing the Calibre reader")
				}

				if !tc.replace {
					if current.OwnerLibraryID != owner.ID {
						t.Fatalf("repoint changed the owner to %d, want %d", current.OwnerLibraryID, owner.ID)
					}
					if count, err := books.CountTotal(ctx); err != nil || count != 1 {
						t.Errorf("catalog contains %d books before replacement sync, want only the curated book (%v)", count, err)
					}
					if mapping, err := repo.GetBookMappingByCalibreID(ctx, current.ID, 1); !errors.Is(err, db.ErrNotFound) {
						t.Errorf("old sync left a mapping in the current registration: %+v, %v", mapping, err)
					}
					if _, err := service.Sync(ctx, current.ID); err != nil {
						t.Fatal(err)
					}
				}
				if count, err := books.CountTotal(ctx); err != nil || count != 2 {
					t.Errorf("catalog contains %d books, want curated and replacement books (%v)", count, err)
				}
				if book, err := books.GetByID(ctx, retainedID); err != nil || book.LibraryID != owner.ID ||
					book.Title != retained.Title || book.Description != retained.Description {
					t.Errorf("curated book changed: %+v, %v", book, err)
				}
				log, err := service.GetSyncStatus(ctx, current.ID)
				if err != nil || log.Status != "completed" || log.BooksAdded != 1 {
					t.Fatalf("replacement sync outcome = %+v, %v", log, err)
				}
				if tc.replace && database.Dialect().Name() == dialect.NameSQLite && (oldLog == nil || oldLog.ID != log.ID) {
					t.Fatalf("SQLite did not reuse the old sync log ID: old %+v, replacement %+v", oldLog, log)
				}
				mapping, err := repo.GetBookMappingByCalibreID(ctx, current.ID, 1)
				if err != nil {
					t.Fatal(err)
				}
				book, err := books.GetByID(ctx, mapping.BookID)
				if err != nil || book.Title != "New work" || book.LibraryID != current.OwnerLibraryID {
					t.Fatalf("replacement catalog book = %+v, %v", book, err)
				}
				locations, managed, err := repo.ListMediaLocations(ctx, book.ID, "epub", "", "", 0)
				if err != nil || !managed || len(locations) != 1 || locations[0].Root != newRoot ||
					filepath.FromSlash(locations[0].Path) != filepath.Join("New work", "copy.epub") {
					t.Fatalf("replacement EPUB locations = %+v, managed %t, %v", locations, managed, err)
				}
			})
		})
	}
}

func TestCalibreRegistrationFinalSnapshotServiceDBContract(t *testing.T) {
	services.RunServiceDBContractForTest(t, "calibre_final_snapshot", func(t *testing.T, database *db.DB) {
		fixtureCtx := t.Context()
		service := newSyncService(t, database)
		repo := db.NewCalibreRepository(database)
		oldRoot := seedCalibreRegistrationRoot(t, fixtureCtx, "Still available", "Previously available")
		library, err := service.AddLibrary(fixtureCtx, "Library", oldRoot)
		if err != nil {
			t.Fatal(err)
		}
		firstSync, err := service.Sync(fixtureCtx, library.ID)
		if err != nil {
			t.Fatal(err)
		}
		initial, err := repo.GetLibrary(fixtureCtx, library.ID)
		if err != nil || initial.LastSyncAt == nil {
			t.Fatalf("initial library = %+v, %v", initial, err)
		}

		source, err := sql.Open(db.DriverName(), filepath.Join(oldRoot, "metadata.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		if _, err := source.ExecContext(fixtureCtx, "DELETE FROM books WHERE id = ?", 2); err != nil {
			t.Fatal(err)
		}
		newRoot := seedCalibreRegistrationRoot(t, fixtureCtx)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		entered, release := pauseCalibreReader(t, service, oldRoot, "close")
		defer release()
		running, err := service.SyncAsync(ctx, library.ID)
		if err != nil || running.Status != "running" {
			t.Fatalf("async sync start = %+v, %v", running, err)
		}
		waitForCalibreRead(t, ctx, entered)

		changePausedCalibreRegistration(t, ctx, func() error {
			updated, err := service.UpdateLibrarySettings(ctx, library.ID, library.Name, newRoot, nil)
			if err != nil {
				return err
			}
			if updated.LastSyncAt == nil || !updated.LastSyncAt.Time.Equal(initial.LastSyncAt.Time) {
				return errors.New("registration edit did not retain the previous last-sync timestamp")
			}
			return nil
		}, release)
		release()

		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			log, err := service.GetSyncStatus(ctx, library.ID)
			if err != nil || log.ID != running.ID {
				t.Fatalf("async sync status = %+v, %v", log, err)
			}
			if log.Status != "running" {
				if log.Status != "failed" || !strings.Contains(log.ErrorMessage, "calibre registration changed during sync") {
					t.Fatalf("async sync outcome = %+v", log)
				}
				break
			}
			select {
			case <-ticker.C:
			case <-ctx.Done():
				t.Fatal("async sync did not finalize")
			}
		}
		for _, sourceID := range []int64{1, 2} {
			mapping, err := repo.GetBookMappingByCalibreID(ctx, library.ID, sourceID)
			if err != nil {
				t.Fatal(err)
			}
			presence, err := repo.ListPresenceForBook(ctx, mapping.BookID)
			if err != nil || len(presence) != 1 || presence[0].SyncLogID != firstSync.ID {
				t.Errorf("source book %d presence = %+v, %v, want only first-sync observation", sourceID, presence, err)
			}
		}
		if tombstones, err := repo.ListActiveTombstones(ctx, library.ID); err != nil || len(tombstones) != 0 {
			t.Fatalf("stopped sync left tombstones: %+v, %v", tombstones, err)
		}
	})
}

// The timestamp is secondary to the completed sync log. A timestamp failure
// must still notify clients that the job has left the active list.
func TestCalibreAsyncSyncPublishesCompletionWhenLastSyncTimestampUpdateFails(t *testing.T) {
	t.Parallel()
	database := setupTestDB(t)
	fixtureCtx := t.Context()
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	_, events, unsubscribe := bus.Subscribe([]string{eventbus.TopicJobs}, 16)
	t.Cleanup(unsubscribe)
	service := newSyncService(t, database, services.WithBus(bus))
	root := seedCalibreRegistrationRoot(t, fixtureCtx, "Book")
	library, err := service.AddLibrary(fixtureCtx, "Library", root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(fixtureCtx, `CREATE TRIGGER fail_calibre_last_sync
		BEFORE UPDATE OF last_sync_at ON calibre_libraries
		BEGIN SELECT RAISE(ABORT, 'test refuses timestamp'); END;`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	started, err := service.SyncAsync(ctx, library.ID)
	if err != nil {
		t.Fatal(err)
	}
	for {
		event := waitForCalibreSyncEvent(t, ctx, events, eventbus.ActionStatus)
		var update struct {
			SyncLogID int64  `json:"syncLogId"`
			Status    string `json:"status"`
		}
		if err := json.Unmarshal(event.Payload, &update); err != nil {
			t.Fatal(err)
		}
		if update.SyncLogID != started.ID || update.Status == "running" {
			continue
		}
		if update.Status != "completed" {
			t.Fatalf("terminal sync event = %q, want completed", update.Status)
		}
		break
	}
	log, err := service.GetSyncStatus(ctx, library.ID)
	if err != nil || log.Status != "completed" {
		t.Fatalf("persisted sync status = %+v, %v", log, err)
	}
}

func waitForCalibreSyncEvent(t *testing.T, ctx context.Context, events <-chan eventbus.Event, action string) eventbus.Event {
	t.Helper()
	for {
		select {
		case event := <-events:
			if event.Action == action {
				return event
			}
		case <-ctx.Done():
			t.Fatalf("sync did not publish %q event", action)
		}
	}
}

func TestCalibreRegistrationInvalidationReleasesFileMatchingServiceDBContract(t *testing.T) {
	for _, tc := range []struct {
		name       string
		remove     bool
		wantReason string
	}{
		{name: "remove", remove: true, wantReason: "calibre registration removed during sync"},
		{name: "repoint", wantReason: "calibre registration changed during sync"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			services.RunServiceDBContractForTest(t, "calibre-registration-file-matching", func(t *testing.T, database *db.DB) {
				repo := db.NewCalibreRepository(database)
				service := newSyncService(t, database)
				const year = "1985-01-01"
				original, _ := seedCalibreSharedFormatLibrary(t, repo, "original", year, "original copy", "", 0)
				peer, _ := seedCalibreSharedFormatLibrary(t, repo, "peer", year, "another copy", "", 0)
				var replacement string
				if !tc.remove {
					replacement = seedCalibreRegistrationRoot(t, t.Context(), "Another source")
				}

				ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
				defer cancel()
				atPublication, finishOriginal := pauseCalibreReader(t, service, original.LibraryPath, "close")
				defer finishOriginal()
				originalDone := make(chan error, 1)
				go func() {
					_, err := service.Sync(ctx, original.ID)
					originalDone <- err
				}()
				if err := awaitCalibreSyncPause(ctx, atPublication, originalDone, "original sync publication"); err != nil {
					t.Fatal(err)
				}

				if tc.remove {
					if err := service.DeleteLibrary(ctx, original.ID); err != nil {
						t.Fatal(err)
					}
				} else {
					if _, err := service.UpdateLibrarySettings(ctx, original.ID, original.Name, replacement, nil); err != nil {
						t.Fatal(err)
					}
				}

				peerCtx, cancelPeer := context.WithTimeout(ctx, 5*time.Second)
				defer cancelPeer()
				log, err := service.Sync(peerCtx, peer.ID)
				if err != nil || log.Status != "completed" {
					t.Fatalf("peer sync = %+v, %v while invalidated reader remains paused", log, err)
				}

				finishOriginal()
				select {
				case err := <-originalDone:
					if err == nil || !strings.Contains(err.Error(), tc.wantReason) {
						t.Fatalf("invalidated sync error = %v, want %q", err, tc.wantReason)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			})
		})
	}
}

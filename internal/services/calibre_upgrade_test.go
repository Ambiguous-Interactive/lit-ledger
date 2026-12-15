package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
)

func TestCalibreFirstSyncAfterRepresentativeUpgradeServiceDBContract(t *testing.T) {
	services.RunServiceDBContractForTest(t, "calibre-representative-upgrade", func(t *testing.T, database *db.DB) {
		fixtureCtx := t.Context()
		repo := db.NewCalibreRepository(database)
		service := newSyncService(t, database)
		const shared, year = "original EPUB bytes", "1985-01-01"
		first, _ := seedCalibreSharedFormatLibrary(t, repo, "first", year, shared, "", 0)
		source := openCalibreSharedFormatSource(t, first.LibraryPath)
		if _, err := source.ExecContext(fixtureCtx, "INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', '9780312932084')"); err != nil {
			t.Fatal(err)
		}
		original := syncCalibreSharedFormatLibrary(t, service, repo, first)
		var workKey string
		query := database.Dialect().RewritePlaceholders("SELECT work_key FROM books WHERE id = ?")
		if err := database.Reader().QueryRowContext(fixtureCtx, query, original.BookID).Scan(&workKey); err != nil || workKey != "isbn:9780312932084" {
			t.Fatalf("catalog work key = %q, %v, want ISBN key", workKey, err)
		}

		// Restore the old on-disk state: the source has a scoped file and
		// representative history, and the evidence upgrade has yet to run.
		query = database.Dialect().RewritePlaceholders(`DELETE FROM calibre_book_presence_formats
			WHERE presence_id IN (SELECT id FROM calibre_book_presence WHERE library_id = ?)`)
		if _, err := database.Writer().ExecContext(fixtureCtx, query, first.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := database.Writer().ExecContext(fixtureCtx, "DELETE FROM schema_migrations WHERE name LIKE '%_calibre_representative_hash_backfill.sql'"); err != nil {
			t.Fatal(err)
		}
		if err := db.RunMigrationsWithDialect(fixtureCtx, database.Writer(), database.Dialect()); err != nil {
			t.Fatal(err)
		}

		peer, _ := seedCalibreSharedFormatLibrary(t, repo, "peer", year, shared, "", 0)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		pause, resume := pauseCalibreReader(t, service, first.LibraryPath, "list")
		done := make(chan error, 1)
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			_, err := service.Sync(ctx, first.ID)
			done <- err
		}()
		defer func() {
			cancel()
			resume()
			<-stopped
		}()
		if err := awaitCalibreSyncPause(ctx, pause, done, "first post-upgrade sync list"); err != nil {
			t.Fatal(err)
		}
		active, err := service.GetSyncStatus(ctx, first.ID)
		if err != nil || active == nil || active.Status != "running" {
			t.Fatalf("first post-upgrade sync status = %+v, %v, want running", active, err)
		}
		if _, err := newSyncService(t, database).Sync(ctx, peer.ID); err != nil {
			t.Fatal(err)
		}
		mapping, err := repo.GetBookMappingByCalibreID(ctx, peer.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		resume()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if mapping.BookID != original.BookID {
			t.Fatalf("concurrent first import mapped to book %d, want existing book %d", mapping.BookID, original.BookID)
		}
	})
}

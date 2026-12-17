package services_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/api"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/backup"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
	"github.com/labstack/echo/v5"
)

func TestCuratedCatalogRestoreDrill(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	root := createTestCalibreDBWithFormats(t, t.TempDir(), []seedBookWithFormats{{
		id: 1, title: "Original source title", relPath: "Book (1)",
		formats: []seedFormat{{format: "epub", name: "Book", content: "source EPUB bytes"}},
	}})
	sourceDB, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sourceDB.Close() })
	if _, err := sourceDB.ExecContext(ctx, `
		ALTER TABLE books ADD COLUMN uuid TEXT;
		UPDATE books SET uuid = 'restore-fixture-1', title = 'Revised source title', series_index = 2, has_cover = 1;
		INSERT INTO series (id, name, sort) VALUES (1, 'Revised source series', 'Revised source series');
		INSERT INTO books_series_link (book, series) VALUES (1, 1);
	`); err != nil {
		t.Fatal(err)
	}
	if err := sourceDB.Close(); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{"cover.jpg": "revised source cover", "curated.jpg": "local curated cover"} {
		if err := os.WriteFile(filepath.Join(root, "Book (1)", name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	registration, err := service.AddLibrary(ctx, "Recovery drill", root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, registration.ID); err != nil {
		t.Fatal(err)
	}
	books := db.NewBookRepository(database)
	mapping, err := db.NewCalibreRepository(database).GetBookMappingByCalibreID(ctx, registration.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	book, err := books.GetByID(ctx, mapping.BookID)
	if err != nil {
		t.Fatal(err)
	}
	series, err := books.UpsertSeries(ctx, nil, "Local curated series", "Local curated series")
	if err != nil {
		t.Fatal(err)
	}
	pos := 7.0
	book.Title, book.SeriesID, book.SeriesPosition = "Local curated title", &series, &pos
	curatedCover := filepath.Join("Book (1)", "curated.jpg")
	book.CoverImagePath = curatedCover
	if err := books.Update(ctx, book); err != nil {
		t.Fatal(err)
	}
	manualID, err := books.Create(ctx, &models.Book{
		LibraryID: book.LibraryID,
		Title:     "Manually cataloged print book",
		Source:    sources.ManualID,
		MediaType: models.MediaTypePhysical,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, readerToken := seedAssetReader(t, database, "recovery-reader@example.test", book.LibraryID)
	calibreEngine := backup.NewMegaLibraryEngine()
	snapshot := t.TempDir()
	calibreBackup, err := calibreEngine.RunBackup(ctx, root, snapshot, nil)
	if err != nil {
		t.Fatal(err)
	}
	archives := t.TempDir()
	backupService := services.NewBackupService(db.NewBackupRepository(database), backup.NewEngine("", archives), database)
	archive, err := backupService.CreateBackup(ctx, "manual")
	if err != nil || archive.Status != models.BackupStatusCompleted {
		t.Fatalf("backup archive = %+v, %v", archive, err)
	}
	if err := backupService.VerifyBackup(ctx, archive.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(root, root+"-offline"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root + "-offline") })

	restoreSource := func(target string) {
		t.Helper()
		result, err := calibreEngine.Restore(ctx, snapshot, target, "", true, calibreBackup.ManifestEntries, false)
		if err != nil || !result.DBRestored || result.FilesRestored != 3 || len(result.Errors) > 0 {
			t.Fatalf("Calibre restore = %+v, %v", result, err)
		}
	}
	checkBook := func(catalog *db.DB, id int64, title, seriesName string, pos float64, coverPath string) *models.Book {
		t.Helper()
		books := db.NewBookRepository(catalog)
		got, err := books.GetByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.Title != title || got.SeriesID == nil || got.SeriesPosition == nil || *got.SeriesPosition != pos || got.CoverImagePath != coverPath {
			t.Fatalf("book = %+v, want title %q, series position %v and cover %q", got, title, pos, coverPath)
		}
		gotSeries, err := books.GetSeriesByID(ctx, *got.SeriesID)
		if err != nil || gotSeries.Name != seriesName {
			t.Fatalf("series = %+v, %v, want %q", gotSeries, err, seriesName)
		}
		return got
	}

	newReaderServer := func(catalog *db.DB, syncService *services.CalibreSyncService) *echo.Echo {
		t.Helper()
		e := echo.New()
		e.HTTPErrorHandler = api.ErrorHandler
		routes := api.RegisterRoutes(e, catalog, &config.Config{DataDir: t.TempDir()}, nil, syncService, nil, nil)
		t.Cleanup(routes.StopBackground)
		return e
	}
	assertMedia := func(e *echo.Echo, token string, id int64, suffix string, status int, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/%s", id, suffix), nil)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
		response := httptest.NewRecorder()
		e.ServeHTTP(response, req)
		if response.Code != status || (status == http.StatusOK && response.Body.String() != body) {
			t.Fatalf("GET %s: status %d, body %q, want %d / %q", suffix, response.Code, response.Body, status, body)
		}
	}
	const download = "formats/epub/download"

	rebuiltRoot := t.TempDir()
	restoreSource(rebuiltRoot)
	rebuilt := setupTestDB(t)
	rebuiltService := newSyncService(t, rebuilt)
	rebuiltLibrary, err := rebuiltService.AddLibrary(ctx, "Rebuilt", rebuiltRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rebuiltService.Sync(ctx, rebuiltLibrary.ID); err != nil {
		t.Fatal(err)
	}
	rebuiltCopy, err := db.NewCalibreRepository(rebuilt).GetBookMappingByCalibreID(ctx, rebuiltLibrary.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	rebuiltBook := checkBook(rebuilt, rebuiltCopy.BookID, "Revised source title", "Revised source series", 2, filepath.Join("Book (1)", "cover.jpg"))
	_, rebuiltToken := seedAssetReader(t, rebuilt, "recovery-reader@example.test", rebuiltBook.LibraryID)
	rebuiltServer := newReaderServer(rebuilt, rebuiltService)
	assertMedia(rebuiltServer, rebuiltToken, rebuiltCopy.BookID, "cover", http.StatusOK, "revised source cover")
	assertMedia(rebuiltServer, rebuiltToken, rebuiltCopy.BookID, download, http.StatusOK, "source EPUB bytes")
	var counts int
	if err := rebuilt.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM books").Scan(&counts); err != nil || counts != 1 {
		t.Fatalf("rebuilt books = %d, %v, want one Calibre work", counts, err)
	}
	t.Log("Calibre-only rebuild: source title, series and cover recovered 3/3; Lit Ledger edits 0/3; EPUB bytes 1/1; manual print records 0/1")

	restoredPath := filepath.Join(t.TempDir(), "lit-ledger.db")
	if err := backup.NewEngine(restoredPath, archives).RestoreBackup(ctx, archive.Filename); err != nil {
		t.Fatal(err)
	}
	restored, err := db.NewDB(restoredPath, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.Close() })
	if err := db.RunMigrations(ctx, restored.Writer()); err != nil {
		t.Fatal(err)
	}
	restoredService := newSyncService(t, restored)
	restoredServer := newReaderServer(restored, restoredService)
	checkBook(restored, book.ID, "Local curated title", "Local curated series", 7, curatedCover)
	assertMedia(restoredServer, readerToken, book.ID, "cover", http.StatusNotFound, "")
	assertMedia(restoredServer, readerToken, book.ID, download, http.StatusNotFound, "")
	t.Log("Database archive with original Calibre directory offline: Lit Ledger catalog edits recovered 3/3; local cover and EPUB bytes 0/2")

	restoreSource(root)
	if sync, err := restoredService.Sync(ctx, registration.ID); err != nil || sync.Status != "completed" || len(sync.TitleConflicts) != 0 {
		t.Fatalf("sync after restoring both backups = %+v, %v", sync, err)
	}
	checkBook(restored, book.ID, "Local curated title", "Local curated series", 7, curatedCover)
	assertMedia(restoredServer, readerToken, book.ID, "cover", http.StatusOK, "local curated cover")
	assertMedia(restoredServer, readerToken, book.ID, download, http.StatusOK, "source EPUB bytes")
	manual, err := db.NewBookRepository(restored).GetByID(ctx, manualID)
	if err != nil || manual.Title != "Manually cataloged print book" || manual.MediaType != models.MediaTypePhysical {
		t.Fatalf("manually cataloged book after restore = %+v, %v", manual, err)
	}
	t.Log("Combined restore and resync: Lit Ledger edits 3/3; EPUB bytes 1/1; manual print records 1/1")
}

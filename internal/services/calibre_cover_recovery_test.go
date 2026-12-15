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
	"github.com/Ambiguous-Interactive/lit-ledger/internal/config"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/labstack/echo/v5"
)

func TestRecoverLegacyCalibreCover(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := setupTestDB(t)
	syncService := newSyncService(t, database)
	repo := db.NewCalibreRepository(database)
	bookRepo := db.NewBookRepository(database)
	const oldDir = "Original (1)"
	const movedDir = "Moved (1)"
	oldCover := filepath.Join(oldDir, "cover.jpg")
	movedCover := filepath.Join(movedDir, "cover.jpg")
	root := t.TempDir()
	otherRoot := t.TempDir()

	source := func(root, dir, uuid, cover string) *sql.DB {
		t.Helper()
		createTestCalibreDBWithFormats(t, root, []seedBookWithFormats{{id: 1, title: "Same title", relPath: dir}})
		writer, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = writer.Close() })
		if _, err := writer.ExecContext(ctx, "ALTER TABLE books ADD COLUMN uuid TEXT"); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.ExecContext(ctx, "UPDATE books SET uuid = ?, has_cover = 1", uuid); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "cover.jpg"), []byte(cover), 0o644); err != nil {
			t.Fatal(err)
		}
		return writer
	}
	firstDB := source(root, oldDir, "verified-original", "original cover")
	source(otherRoot, movedDir, "other-copy", "overlap cover")
	other, err := syncService.AddLibrary(ctx, "Overlapping copy", otherRoot)
	if err != nil {
		t.Fatal(err)
	}
	first, err := syncService.AddLibrary(ctx, "Chosen copy", root)
	if err != nil {
		t.Fatal(err)
	}
	bookID, err := bookRepo.Create(ctx, &models.Book{Title: "Same title", CoverImagePath: oldCover})
	if err != nil {
		t.Fatal(err)
	}
	for _, mapping := range []*models.CalibreBookMapping{
		{LibraryID: first.ID, CalibreBookID: 1, BookID: bookID},
		{LibraryID: other.ID, CalibreBookID: 1, BookID: bookID, SourceBookUUID: "other-copy"},
	} {
		if _, err := repo.CreateBookMapping(ctx, mapping); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Rename(filepath.Join(root, oldDir), filepath.Join(root, movedDir)); err != nil {
		t.Fatal(err)
	}
	if _, err := firstDB.ExecContext(ctx, "UPDATE books SET path = ?", movedDir); err != nil {
		t.Fatal(err)
	}
	run := func(id int64) *models.CalibreSyncLog {
		t.Helper()
		log, err := syncService.Sync(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return log
	}
	run(other.ID)
	before := run(first.ID)
	if len(before.TitleConflicts) != 1 || !before.TitleConflicts[0].SourceIdentityChanged {
		t.Fatalf("legacy scan adopted source without evidence: %+v", before)
	}

	book, err := bookRepo.GetByID(ctx, bookID)
	if err != nil {
		t.Fatal(err)
	}
	_, reader := seedAssetReader(t, database, "recovered-cover@example.test", book.LibraryID)
	_, outsider := seedAssetReader(t, database, "recovered-cover-outsider@example.test", 0)
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	routes := api.RegisterRoutes(e, database, &config.Config{DataDir: t.TempDir()}, nil, syncService, nil, nil)
	t.Cleanup(routes.StopBackground)
	assertCover := func(token string, status int, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/cover", bookID), nil)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
		response := httptest.NewRecorder()
		e.ServeHTTP(response, req)
		if response.Code != status || (status == http.StatusOK && response.Body.String() != body) {
			t.Fatalf("cover status/body = %d %q, want %d %q", response.Code, response.Body, status, body)
		}
	}
	assertCover(reader, http.StatusNotFound, "")

	recoverCover := func(uuid, expected string) error {
		return services.RecoverLegacyCalibreCover(ctx, repo, first.ID, 1, bookID, uuid, expected)
	}
	if err := recoverCover("other-copy", oldCover); err == nil {
		t.Fatal("recovered a cover for a mismatched source UUID")
	}
	book.CoverImagePath = "curator.jpg"
	if err := os.WriteFile(filepath.Join(otherRoot, book.CoverImagePath), []byte("curator cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := bookRepo.Update(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := recoverCover("verified-original", oldCover); err == nil {
		t.Fatal("overwrote a curator cover")
	}
	assertCover(reader, http.StatusOK, "curator cover")
	book.CoverImagePath = oldCover
	if err := bookRepo.Update(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := recoverCover("verified-original", oldCover); err != nil {
		t.Fatalf("recover verified cover: %v", err)
	}
	assertCover(reader, http.StatusOK, "original cover")
	assertCover(outsider, http.StatusNotFound, "")
	if err := recoverCover("verified-original", oldCover); err != nil {
		t.Fatalf("retry cover recovery: %v", err)
	}
	for _, libraryID := range []int64{other.ID, first.ID} {
		if log := run(libraryID); log.BooksUpdated != 0 || len(log.TitleConflicts) != 0 {
			t.Fatalf("repeat scan changed recovered state: %+v", log)
		}
	}
	assertCover(reader, http.StatusOK, "original cover")
	if updated, err := bookRepo.GetByID(ctx, bookID); err != nil || updated.CoverImagePath != movedCover {
		t.Fatalf("stored recovered book = %+v, %v", updated, err)
	}

	if _, err := firstDB.ExecContext(ctx, "UPDATE books SET uuid = 'replacement'"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, movedCover), []byte("replacement cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	if log := run(first.ID); len(log.TitleConflicts) != 1 || !log.TitleConflicts[0].SourceIdentityChanged {
		t.Fatalf("reused ID was accepted: %+v", log)
	}
	assertCover(reader, http.StatusNotFound, "")
	if err := recoverCover("replacement", oldCover); err == nil {
		t.Fatal("rebound the saved source UUID")
	}
	if _, err := firstDB.ExecContext(ctx, "UPDATE books SET uuid = 'verified-original'"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, movedCover), []byte("original cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recoverCover("verified-original", oldCover); err != nil {
		t.Fatalf("restore a previously withdrawn cover: %v", err)
	}
	assertCover(reader, http.StatusOK, "original cover")

	if err := syncService.DeleteLibrary(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	assertCover(reader, http.StatusNotFound, "")

	book, err = bookRepo.GetByID(ctx, bookID)
	if err != nil {
		t.Fatal(err)
	}
	book.CoverImagePath = "curator.jpg"
	if err := bookRepo.Update(ctx, book); err != nil {
		t.Fatal(err)
	}
	run(other.ID)
	assertCover(reader, http.StatusOK, "curator cover")
}

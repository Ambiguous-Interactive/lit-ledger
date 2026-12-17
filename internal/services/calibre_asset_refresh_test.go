package services_test

import (
	"context"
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
	"github.com/labstack/echo/v5"
)

func TestCalibreSyncRefreshesMovedAssets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	root := t.TempDir()
	createTestCalibreDBWithFormats(t, root, []seedBookWithFormats{
		{id: 1, title: "Original", relPath: "Original (1)", formats: []seedFormat{
			{format: "epub", name: "Original", content: "original bytes"},
		}},
		{id: 2, title: "Neighbor", relPath: "Neighbor (2)", formats: []seedFormat{
			{format: "epub", name: "Neighbor", content: "neighbor bytes"},
		}},
	})
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT;
		UPDATE books SET uuid = 'source-book-' || id;
		UPDATE books SET has_cover = 1 WHERE id = 1;
		INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', '9780140328721')`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Original (1)", "cover.jpg"), []byte("test cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	library, err := service.AddLibrary(ctx, "Assets", root)
	if err != nil {
		t.Fatal(err)
	}
	run := func() *models.CalibreSyncLog {
		t.Helper()
		log, err := service.Sync(ctx, library.ID)
		if err != nil {
			t.Fatal(err)
		}
		return log
	}
	run()
	repo := db.NewCalibreRepository(database)
	mapping, err := repo.GetBookMappingByCalibreID(ctx, library.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	neighbor, err := repo.GetBookMappingByCalibreID(ctx, library.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	file := func(mappingID int64) (int64, int64, string, string) {
		t.Helper()
		var editionID, fileID int64
		var path, hash string
		if err := database.Reader().QueryRowContext(ctx, `SELECT f.edition_id, f.id, f.file_path, f.file_hash
			FROM digital_files f WHERE f.calibre_mapping_id = ? AND f.calibre_format = 'epub'`, mappingID).
			Scan(&editionID, &fileID, &path, &hash); err != nil {
			t.Fatal(err)
		}
		return editionID, fileID, path, hash
	}
	editionID, fileID, originalPath, originalHash := file(mapping.ID)
	if originalPath != filepath.Join("Original (1)", "Original.epub") || !db.IsCanonicalSHA256Hex(originalHash) {
		t.Fatalf("initial file = %q with hash %q", originalPath, originalHash)
	}
	bookRepo := db.NewBookRepository(database)
	book, err := bookRepo.GetByID(ctx, mapping.BookID)
	if err != nil {
		t.Fatal(err)
	}
	reader, readerToken := seedAssetReader(t, database, "asset-reader@example.test", book.LibraryID)
	_, outsiderToken := seedAssetReader(t, database, "asset-outsider@example.test", 0)
	reading := db.NewReadingStatusRepository(database)
	if err := reading.Upsert(ctx, reader, &models.ReadingStatus{BookID: book.ID, Status: "reading"}); err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	e.HTTPErrorHandler = api.ErrorHandler
	routes := api.RegisterRoutes(e, database, &config.Config{DataDir: t.TempDir()}, nil, service, nil, nil)
	t.Cleanup(routes.StopBackground)
	assertMedia := func(token, suffix string, status int, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/books/%d/%s", book.ID, suffix), nil)
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+token)
		response := httptest.NewRecorder()
		e.ServeHTTP(response, req)
		if response.Code != status || (status == http.StatusOK && response.Body.String() != body) {
			t.Fatalf("GET %s: status %d, body %q, want %d / %q", suffix, response.Code, response.Body, status, body)
		}
	}
	const download = "formats/epub/download"
	assertMedia(readerToken, "cover", http.StatusOK, "test cover")
	assertMedia(readerToken, download, http.StatusOK, "original bytes")

	book.Title = "Curator title"
	if err := bookRepo.Update(ctx, book); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "Original (1)"), filepath.Join(root, "Moved (1)")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "Moved (1)", "Original.epub"), filepath.Join(root, "Moved (1)", "Renamed.epub")); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, `UPDATE books SET path = 'Moved (1)' WHERE id = 1;
		UPDATE data SET name = 'Renamed' WHERE book = 1`); err != nil {
		t.Fatal(err)
	}
	// Also change a source title with no local edits so the same failed
	// asset write exercises title, cover, and format rollback.
	book.Title = "Original"
	if err := bookRepo.Update(ctx, book); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, `UPDATE books SET title = 'Source correction' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}

	if _, err := database.Writer().ExecContext(ctx, `CREATE TRIGGER fail_asset_source BEFORE UPDATE OF source_cover_path ON calibre_book_mappings
		WHEN NEW.source_cover_path <> OLD.source_cover_path
		BEGIN SELECT RAISE(ABORT, 'injected asset failure'); END`); err != nil {
		t.Fatal(err)
	}
	if log, err := service.Sync(ctx, library.ID); err == nil || log.Status != "failed" {
		t.Fatalf("interrupted sync = %+v, err=%v", log, err)
	}
	if _, _, path, hash := file(mapping.ID); path != originalPath || hash != originalHash {
		t.Fatalf("interrupted sync left format path %q and hash %q", path, hash)
	}
	if got, err := bookRepo.GetByID(ctx, book.ID); err != nil || got.CoverImagePath != book.CoverImagePath || got.Title != "Original" {
		t.Fatalf("interrupted sync left book %+v, err=%v", got, err)
	}
	if _, err := database.Writer().ExecContext(ctx, `DROP TRIGGER fail_asset_source`); err != nil {
		t.Fatal(err)
	}
	// Reapply the curator edit before retrying. The corrected source
	// location should still be adopted while the title conflict remains.
	book.Title = "Curator title"
	if err := bookRepo.Update(ctx, book); err != nil {
		t.Fatal(err)
	}
	if log := run(); len(log.TitleConflicts) != 1 || log.BooksUpdated != 1 || log.BooksAdded != 0 || log.BooksSkipped != 1 {
		t.Fatalf("retry sync = %+v", log)
	}
	gotEditionID, gotFileID, path, hash := file(mapping.ID)
	if path != filepath.Join("Moved (1)", "Renamed.epub") || gotEditionID != editionID || gotFileID != fileID || hash != originalHash {
		t.Fatalf("refreshed file = edition %d, ID %d, path %q, hash %q", gotEditionID, gotFileID, path, hash)
	}
	refreshed, err := bookRepo.GetByID(ctx, book.ID)
	if err != nil || refreshed.Title != book.Title || refreshed.LibraryID != book.LibraryID || refreshed.CoverImagePath != filepath.Join("Moved (1)", "cover.jpg") {
		t.Fatalf("refreshed catalog book = %+v, err=%v", refreshed, err)
	}
	if got, err := reading.GetByBookID(ctx, reader, book.ID); err != nil || got.Status != "reading" {
		t.Fatalf("reading status = %+v, err=%v", got, err)
	}
	assertMedia(readerToken, "cover", http.StatusOK, "test cover")
	assertMedia(readerToken, download, http.StatusOK, "original bytes")
	assertMedia(outsiderToken, "cover", http.StatusNotFound, "")
	assertMedia(outsiderToken, download, http.StatusNotFound, "")

	if log := run(); log.BooksUpdated != 0 || log.BooksSkipped != 1 {
		t.Fatalf("unchanged sync = %+v", log)
	}
	if _, id, stillPath, stillHash := file(mapping.ID); id != fileID || stillPath != path || stillHash != hash {
		t.Fatalf("unchanged sync rewrote tracked file %d, %q, %q", id, stillPath, stillHash)
	}
	if _, _, path, _ := file(neighbor.ID); path != filepath.Join("Neighbor (2)", "Neighbor.epub") {
		t.Fatalf("neighbor path = %q", path)
	}

	// A failed write for the first book must not keep a known wrong
	// second book available for download.
	if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'neighbor-replacement' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Moved (1)", "Renamed.epub"), []byte("new edition bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Writer().ExecContext(ctx, `CREATE TRIGGER fail_file_update BEFORE UPDATE OF file_hash ON digital_files
		BEGIN SELECT RAISE(ABORT, 'injected format write failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, library.ID); err == nil {
		t.Fatal("expected format write failure")
	}
	neighborLocations, managed, err := repo.ListMediaLocations(ctx, neighbor.BookID, "epub", "", filepath.Join("Neighbor (2)", "Neighbor.epub"), 0)
	if err != nil || !managed || len(neighborLocations) != 0 {
		t.Fatalf("assets for replacement after early failure = %+v, managed = %v, err = %v", neighborLocations, managed, err)
	}
	if _, err := database.Writer().ExecContext(ctx, `DROP TRIGGER fail_file_update`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Moved (1)", "Renamed.epub"), []byte("original bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'source-book-2' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	run()

	overlapRoot := t.TempDir()
	createTestCalibreDBWithFormats(t, overlapRoot, []seedBookWithFormats{
		{id: 1, title: "Original", relPath: "Second copy (1)", formats: []seedFormat{
			{format: "epub", name: "Copy", content: "original bytes"},
			{format: "pdf", name: "Copy", content: "pdf bytes"},
		}},
	})
	overlapSource, err := sql.Open(db.DriverName(), filepath.Join(overlapRoot, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = overlapSource.Close() })
	if _, err := overlapSource.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT DEFAULT 'overlap-uuid';
		UPDATE books SET has_cover = 1;
		INSERT INTO identifiers (book, type, val) VALUES (1, 'isbn', '9780140328721')`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(overlapRoot, "Second copy (1)", "cover.jpg"), []byte("second cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	overlapLib, err := service.AddLibrary(ctx, "Overlap", overlapRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, overlapLib.ID); err != nil {
		t.Fatal(err)
	}
	overlap, err := repo.GetBookMappingByCalibreID(ctx, overlapLib.ID, 1)
	if err != nil || overlap.BookID != book.ID {
		t.Fatalf("overlapping mapping = %+v, err=%v", overlap, err)
	}
	if secondEdition, id, copyPath, copyHash := file(overlap.ID); secondEdition != editionID || id == fileID ||
		copyPath != filepath.Join("Second copy (1)", "Copy.epub") || copyHash != originalHash {
		t.Fatalf("overlap file = edition %d, ID %d, path %q, hash %q", secondEdition, id, copyPath, copyHash)
	}

	listed, err := db.NewBookFormatRepository(database).ListByBook(ctx, book.ID)
	if err != nil || len(listed) != 2 || listed[0].Format != "epub" || listed[1].Format != "pdf" {
		t.Fatalf("formats across both sources = %+v, err = %v", listed, err)
	}
	assertMedia(readerToken, "formats/pdf/download", http.StatusOK, "pdf bytes")

	// Move the second copy while both sources are already mapped. Its new
	// coordinates must stay local to that copy, even with identical bytes.
	if err := os.Rename(filepath.Join(overlapRoot, "Second copy (1)"), filepath.Join(overlapRoot, "Moved copy (1)")); err != nil {
		t.Fatal(err)
	}
	if _, err := overlapSource.ExecContext(ctx, `UPDATE books SET path = 'Moved copy (1)' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, overlapLib.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, copyPath, _ := file(overlap.ID); copyPath != filepath.Join("Moved copy (1)", "Copy.epub") {
		t.Fatalf("moved overlap file has path %q", copyPath)
	}
	if _, _, firstPath, _ := file(mapping.ID); firstPath != path {
		t.Fatalf("sync of another source changed first path to %q", firstPath)
	}

	// Simulate replacing metadata.db in place, even reusing the prior path.
	if _, err := source.ExecContext(ctx, `UPDATE books SET uuid = 'replacement-uuid' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Moved (1)", "Renamed.epub"), []byte("unrelated bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Moved (1)", "cover.jpg"), []byte("unrelated cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	if log := run(); len(log.TitleConflicts) != 1 || !log.TitleConflicts[0].SourceIdentityChanged {
		t.Fatalf("replacement sync = %+v", log)
	}
	if _, id, stillPath, stillHash := file(mapping.ID); id != fileID || stillPath != path || stillHash != originalHash {
		t.Fatalf("replacement changed mapped asset %d, %q, %q", id, stillPath, stillHash)
	}
	assertMedia(readerToken, "cover", http.StatusOK, "second cover")
	assertMedia(readerToken, download, http.StatusOK, "original bytes")

	// A matching UUID verifies the source book after a library root move,
	// but an unobserved format must not inherit the new root.
	repointedRoot := t.TempDir()
	createTestCalibreDBWithFormats(t, repointedRoot, []seedBookWithFormats{
		{id: 1, title: "Original", relPath: "New path (1)", formats: []seedFormat{
			{format: "epub", name: "Missing", skipFile: true},
		}},
	})
	repointedSource, err := sql.Open(db.DriverName(), filepath.Join(repointedRoot, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repointedSource.Close() })
	if _, err := repointedSource.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT DEFAULT 'overlap-uuid'`); err != nil {
		t.Fatal(err)
	}
	staleDir := filepath.Join(repointedRoot, "Moved copy (1)")
	if err := os.Mkdir(staleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Copy.epub", "cover.jpg"} {
		if err := os.WriteFile(filepath.Join(staleDir, name), []byte("unrelated media"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	overlapLib.LibraryPath = repointedRoot
	if err := service.UpdateLibrary(ctx, overlapLib); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, overlapLib.ID); err != nil {
		t.Fatal(err)
	}
	assertMedia(readerToken, "cover", http.StatusNotFound, "")
	assertMedia(readerToken, download, http.StatusNotFound, "")
}

func TestCalibreLegacyMappingRequiresFileEvidenceBeforeAdoptingUUID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := setupTestDB(t)
	service := newSyncService(t, database)
	root := t.TempDir()
	createTestCalibreDBWithFormats(t, root, []seedBookWithFormats{
		{id: 1, title: "Same title", relPath: "Book (1)", formats: []seedFormat{
			{format: "epub", name: "Book", content: "original bytes"},
		}},
	})
	library, err := service.AddLibrary(ctx, "Legacy assets", root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, library.ID); err != nil {
		t.Fatal(err)
	}
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, `ALTER TABLE books ADD COLUMN uuid TEXT DEFAULT 'new-uuid'`); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("Book (1)", "Book.epub")
	if err := os.WriteFile(filepath.Join(root, path), []byte("unrelated bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := db.NewCalibreRepository(database)
	for range 2 {
		log, err := service.Sync(ctx, library.ID)
		if err != nil || len(log.TitleConflicts) != 1 || !log.TitleConflicts[0].SourceIdentityChanged {
			t.Fatalf("unproven legacy sync = %+v, err = %v", log, err)
		}
		mapping, err := repo.GetBookMappingByCalibreID(ctx, library.ID, 1)
		if err != nil || mapping.SourceBookUUID != "" {
			t.Fatalf("unproven legacy mapping = %+v, err = %v", mapping, err)
		}
		locations, managed, err := repo.ListMediaLocations(ctx, mapping.BookID, "epub", "", path, 14)
		if err != nil || !managed || len(locations) != 0 {
			t.Fatalf("unproven legacy media = %+v, managed = %v, err = %v", locations, managed, err)
		}
	}

	if err := os.WriteFile(filepath.Join(root, path), []byte("original bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if log, err := service.Sync(ctx, library.ID); err != nil || len(log.TitleConflicts) != 0 {
		t.Fatalf("historically verified legacy sync = %+v, err = %v", log, err)
	}
	mapped, err := repo.GetBookMappingByCalibreID(ctx, library.ID, 1)
	if err != nil || mapped.SourceBookUUID != "new-uuid" {
		t.Fatalf("verified legacy mapping = %+v, err = %v", mapped, err)
	}
}

func seedAssetReader(t *testing.T, database *db.DB, email string, libraryID int64) (int64, string) {
	t.Helper()
	ctx := context.Background()
	id, err := db.NewUserRepository(database).Create(ctx, &models.User{DisplayName: email, Email: email, Status: models.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	token := "asset-test-reader-token-" + email
	tokenHash, err := models.HashSessionToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.NewSessionRepository(database).Create(ctx, &models.Session{
		UserID: id, TokenHash: tokenHash, ExpiresAt: models.FromUnixMilli(4_102_444_800_000),
	}); err != nil {
		t.Fatal(err)
	}
	if libraryID > 0 {
		if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
			LibraryID: libraryID, UserID: id, Role: models.InvitationRoleReader,
		}); err != nil {
			t.Fatal(err)
		}
	}
	return id, token
}

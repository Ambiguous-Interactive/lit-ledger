package main

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestRunCalibreCoverRecoveryRequiresExistingDatabase(t *testing.T) {
	t.Parallel()
	if err := runCalibreCoverRecovery([]string{"--help"}); err != nil {
		t.Fatalf("cover recovery help: %v", err)
	}
	if err := runCalibreCoverRecovery(nil); err == nil {
		t.Fatal("cover recovery accepted missing arguments")
	}
	path := filepath.Join(t.TempDir(), "missing.db")
	err := runCalibreCoverRecovery([]string{
		"--db", path, "--calibre-library", "1", "--calibre-book", "2", "--book", "3",
		"--source-uuid", "original-uuid", "--previous-cover", "Original (2)/cover.jpg",
	})
	if err == nil || !strings.Contains(err.Error(), "checking Lit Ledger database") {
		t.Fatalf("missing database error = %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cover recovery created a database: stat error = %v", err)
	}
}

func TestRunCalibreCoverRecoveryRestoresCatalogCover(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "catalog.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.RunMigrations(ctx, database.Writer()); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	source, err := sql.Open(db.DriverName(), filepath.Join(root, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	if _, err := source.ExecContext(ctx, `
		CREATE TABLE books (
			id INTEGER PRIMARY KEY, title TEXT, sort TEXT, timestamp TEXT, pubdate TEXT,
			series_index REAL, author_sort TEXT, path TEXT, has_cover INTEGER, last_modified TEXT, uuid TEXT
		);
		CREATE TABLE comments (book INTEGER, text TEXT);
		INSERT INTO books (id, title, path, has_cover, uuid) VALUES (2, 'Original', 'Moved (2)', 1, 'original-uuid');
	`); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "Moved (2)"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Moved (2)", "cover.jpg"), []byte("cover image"), 0o600); err != nil {
		t.Fatal(err)
	}

	calibreRepo := db.NewCalibreRepository(database)
	library := &models.CalibreLibrary{Name: "Source", LibraryPath: root, IsActive: true}
	libraryID, err := calibreRepo.CreateLibrary(ctx, library)
	if err != nil {
		t.Fatal(err)
	}
	bookRepo := db.NewBookRepository(database)
	book := &models.Book{Title: "Original", CoverImagePath: filepath.Join("Original (2)", "cover.jpg")}
	bookID, err := bookRepo.Create(ctx, book)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := calibreRepo.CreateBookMapping(ctx, &models.CalibreBookMapping{
		LibraryID: libraryID, CalibreBookID: 2, BookID: bookID,
	}); err != nil {
		t.Fatal(err)
	}
	args := []string{
		"--db", dbPath, "--calibre-library", strconv.FormatInt(libraryID, 10), "--calibre-book", "2",
		"--book", strconv.FormatInt(bookID, 10), "--previous-cover", book.CoverImagePath,
	}
	if err := runCalibreCoverRecovery(append(args, "--source-uuid", "different-uuid")); err == nil {
		t.Fatal("cover recovery accepted the wrong UUID")
	}
	if err := runCalibreCoverRecovery(append(args, "--source-uuid", "original-uuid")); err != nil {
		t.Fatal(err)
	}
	updated, err := bookRepo.GetByID(ctx, bookID)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("Moved (2)", "cover.jpg"); updated.CoverImagePath != want {
		t.Fatalf("cover path = %q, want %q", updated.CoverImagePath, want)
	}
}

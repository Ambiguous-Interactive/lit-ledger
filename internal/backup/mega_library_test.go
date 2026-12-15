package backup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	dbpkg "github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
)

// createTestFiles creates a set of test files in the given directory.
func createTestFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("creating directory for %q: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("writing file %q: %v", name, err)
		}
	}
}

// createTestMetadataDB creates a minimal SQLite database as metadata.db.
func createTestMetadataDB(t *testing.T, dir string) {
	t.Helper()
	dbPath := filepath.Join(dir, "metadata.db")
	db, err := sql.Open(dbpkg.DriverName(), dbPath)
	if err != nil {
		t.Fatalf("opening test metadata db: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(`CREATE TABLE books (id INTEGER PRIMARY KEY, title TEXT NOT NULL)`); err != nil {
		t.Fatalf("creating test table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO books (title) VALUES ('Book One'), ('Book Two'), ('Book Three')`); err != nil {
		t.Fatalf("inserting test data: %v", err)
	}
}

func TestMegaLibraryEngine_RunBackup(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")

	createTestFiles(t, sourceDir, map[string]string{
		"Author One/Book A/book.epub":    "epub content A",
		"Author One/Book A/cover.jpg":    "cover A",
		"Author Two/Book B/book.pdf":     "pdf content B",
		"Author Two/Book B/metadata.opf": "<opf/>",
	})

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	result, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("RunBackup() returned unexpected error: %v", err)
	}

	if result.TotalFiles != 4 {
		t.Errorf("TotalFiles = %d, want 4", result.TotalFiles)
	}
	if result.FilesCopied != 4 {
		t.Errorf("FilesCopied = %d, want 4", result.FilesCopied)
	}
	if result.FilesSkipped != 0 {
		t.Errorf("FilesSkipped = %d, want 0", result.FilesSkipped)
	}
	if len(result.ManifestEntries) != 4 {
		t.Errorf("ManifestEntries = %d, want 4", len(result.ManifestEntries))
	}

	// Verify files exist in destination.
	for _, entry := range result.ManifestEntries {
		destFile := filepath.Join(destDir, filepath.FromSlash(entry.RelativePath))
		if _, err := os.Stat(destFile); err != nil {
			t.Errorf("expected file %q in backup, got error: %v", entry.RelativePath, err)
		}
	}
}

func TestMegaLibraryEngine_IncrementalBackup(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")

	createTestFiles(t, sourceDir, map[string]string{
		"Author/Book A/book.epub": "epub content A",
		"Author/Book B/book.pdf":  "pdf content B",
		"Author/Book C/book.txt":  "text content C",
	})

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	// First backup (full).
	result1, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("first RunBackup() returned unexpected error: %v", err)
	}
	if result1.FilesCopied != 3 {
		t.Errorf("first backup FilesCopied = %d, want 3", result1.FilesCopied)
	}

	// Second backup with same manifest (incremental, nothing changed).
	result2, err := engine.RunBackup(ctx, sourceDir, destDir, result1.ManifestEntries)
	if err != nil {
		t.Fatalf("second RunBackup() returned unexpected error: %v", err)
	}
	if result2.FilesCopied != 0 {
		t.Errorf("second backup FilesCopied = %d, want 0 (no changes)", result2.FilesCopied)
	}
	if result2.FilesSkipped != 3 {
		t.Errorf("second backup FilesSkipped = %d, want 3", result2.FilesSkipped)
	}
	if result2.TotalFiles != 3 {
		t.Errorf("second backup TotalFiles = %d, want 3", result2.TotalFiles)
	}
	if len(result2.ManifestEntries) != 3 {
		t.Errorf("second backup ManifestEntries = %d, want 3", len(result2.ManifestEntries))
	}
}

func TestMegaLibraryEngine_Verify(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")

	createTestFiles(t, sourceDir, map[string]string{
		"Author/Book A/book.epub": "epub content A",
		"Author/Book B/book.pdf":  "pdf content B",
	})
	createTestMetadataDB(t, sourceDir)

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	result, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("RunBackup() returned unexpected error: %v", err)
	}

	if !result.MetadataDBBackedUp {
		t.Error("MetadataDBBackedUp = false, want true")
	}

	verifyResult, err := engine.Verify(ctx, destDir, result.ManifestEntries, 100)
	if err != nil {
		t.Fatalf("Verify() returned unexpected error: %v", err)
	}

	if verifyResult.Status != "passed" {
		t.Errorf("verification Status = %q, want %q; details: %s", verifyResult.Status, "passed", verifyResult.Details)
	}
	if !verifyResult.MetadataDBOK {
		t.Error("MetadataDBOK = false, want true")
	}
	if !verifyResult.FileCountMatch {
		t.Error("FileCountMatch = false, want true")
	}
	if !verifyResult.FileSizeMatch {
		t.Error("FileSizeMatch = false, want true")
	}
}

func TestMegaLibraryEngine_Restore(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")
	restoreDir := filepath.Join(t.TempDir(), "restore")

	files := map[string]string{
		"Author/Book A/book.epub": "epub content A",
		"Author/Book B/book.pdf":  "pdf content B",
	}
	createTestFiles(t, sourceDir, files)

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	result, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("RunBackup() returned unexpected error: %v", err)
	}

	restoreResult, err := engine.Restore(ctx, destDir, restoreDir, "", false, result.ManifestEntries, false)
	if err != nil {
		t.Fatalf("Restore() returned unexpected error: %v", err)
	}

	if restoreResult.DryRun {
		t.Error("DryRun = true, want false")
	}
	if restoreResult.FilesRestored != 2 {
		t.Errorf("FilesRestored = %d, want 2", restoreResult.FilesRestored)
	}

	// Verify restored files match original content.
	for relPath, expectedContent := range files {
		restoredPath := filepath.Join(restoreDir, filepath.FromSlash(relPath))
		data, err := os.ReadFile(restoredPath)
		if err != nil {
			t.Errorf("reading restored file %q: %v", relPath, err)
			continue
		}
		if string(data) != expectedContent {
			t.Errorf("restored file %q content = %q, want %q", relPath, string(data), expectedContent)
		}
	}
}

func TestMegaLibraryEngine_RestoreDryRun(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")
	restoreDir := filepath.Join(t.TempDir(), "restore")

	createTestFiles(t, sourceDir, map[string]string{
		"Author/Book A/book.epub": "epub content A",
		"Author/Book B/book.pdf":  "pdf content B",
		"Author/Book C/book.txt":  "text content C",
	})

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	result, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("RunBackup() returned unexpected error: %v", err)
	}

	restoreResult, err := engine.Restore(ctx, destDir, restoreDir, "", false, result.ManifestEntries, true)
	if err != nil {
		t.Fatalf("Restore() dry run returned unexpected error: %v", err)
	}

	if !restoreResult.DryRun {
		t.Error("DryRun = false, want true")
	}
	if restoreResult.FilesRestored != 3 {
		t.Errorf("FilesRestored = %d, want 3", restoreResult.FilesRestored)
	}

	// Verify no files were actually created in the restore directory.
	entries, err := os.ReadDir(restoreDir)
	if err != nil {
		// Directory shouldn't exist at all in dry run mode.
		if !testutil.PathDoesNotExist(err) {
			t.Fatalf("reading restore dir %q: %v", restoreDir, err)
		}
		return
	}
	if len(entries) > 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("dry run created %d entries in restore dir %q, want 0; entries=%v",
			len(entries), restoreDir, names)
	}
}

func TestMegaLibraryEngine_RestoreSelective(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")
	restoreDir := filepath.Join(t.TempDir(), "restore")

	createTestFiles(t, sourceDir, map[string]string{
		"Author One/Book A/book.epub":    "epub content A",
		"Author One/Book A/cover.jpg":    "cover A",
		"Author Two/Book B/book.pdf":     "pdf content B",
		"Author Two/Book B/metadata.opf": "<opf/>",
	})

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	result, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("RunBackup() returned unexpected error: %v", err)
	}

	// Restore only files from "Author One".
	restoreResult, err := engine.Restore(ctx, destDir, restoreDir, "Author One", false, result.ManifestEntries, false)
	if err != nil {
		t.Fatalf("Restore() selective returned unexpected error: %v", err)
	}

	if restoreResult.FilesRestored != 2 {
		t.Errorf("FilesRestored = %d, want 2", restoreResult.FilesRestored)
	}

	// Verify only Author One files exist.
	epubPath := filepath.Join(restoreDir, "Author One", "Book A", "book.epub")
	if _, err := os.Stat(epubPath); err != nil {
		t.Errorf("expected file %q to exist: %v", epubPath, err)
	}

	// Verify Author Two files do NOT exist.
	pdfPath := filepath.Join(restoreDir, "Author Two", "Book B", "book.pdf")
	if _, err := os.Stat(pdfPath); !testutil.PathDoesNotExist(err) {
		t.Errorf("expected file %q to not exist, got err: %v\nrestoreDir listing: %v",
			pdfPath, err, testutil.DirSnapshot(t, restoreDir))
	}
}

func TestMegaLibraryEngine_MetadataDBBackup(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")

	// Create a proper SQLite database as metadata.db.
	createTestMetadataDB(t, sourceDir)

	// Add some book files too.
	createTestFiles(t, sourceDir, map[string]string{
		"Author/Book/book.epub": "epub data",
	})

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	result, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("RunBackup() returned unexpected error: %v", err)
	}

	if !result.MetadataDBBackedUp {
		t.Fatal("MetadataDBBackedUp = false, want true")
	}

	// Verify the backed-up metadata.db passes integrity check.
	destMetadataDB := filepath.Join(destDir, "metadata.db")
	if _, err := os.Stat(destMetadataDB); err != nil {
		t.Fatalf("metadata.db not found in backup: %v", err)
	}

	if err := checkIntegrity(ctx, destMetadataDB); err != nil {
		t.Fatalf("metadata.db integrity check failed: %v", err)
	}

	// Verify the data is actually there.
	db, err := sql.Open(dbpkg.DriverName(), destMetadataDB)
	if err != nil {
		t.Fatalf("opening backed up metadata.db: %v", err)
	}
	defer db.Close()

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM books").Scan(&count); err != nil {
		t.Fatalf("counting books: %v", err)
	}
	if count != 3 {
		t.Errorf("backed up metadata.db has %d books, want 3", count)
	}
}

func TestMegaLibraryEngine_VerifyMissingFile(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")

	createTestFiles(t, sourceDir, map[string]string{
		"Author/Book A/book.epub": "epub content A",
		"Author/Book B/book.pdf":  "pdf content B",
	})

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	result, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("RunBackup() returned unexpected error: %v", err)
	}

	// Delete one file from the backup to simulate a missing file.
	os.Remove(filepath.Join(destDir, "Author", "Book A", "book.epub"))

	verifyResult, err := engine.Verify(ctx, destDir, result.ManifestEntries, 0)
	if err != nil {
		t.Fatalf("Verify() returned unexpected error: %v", err)
	}

	if verifyResult.Status != "failed" {
		t.Errorf("verification Status = %q, want %q", verifyResult.Status, "failed")
	}
	if verifyResult.FileCountMatch {
		t.Error("FileCountMatch = true, want false")
	}
	if !strings.Contains(verifyResult.Details, "missing") {
		t.Errorf("Details should mention missing files, got: %s", verifyResult.Details)
	}
}

func TestMegaLibraryEngine_RestoreWithDB(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	destDir := filepath.Join(t.TempDir(), "backup")
	restoreDir := filepath.Join(t.TempDir(), "restore")

	createTestMetadataDB(t, sourceDir)
	createTestFiles(t, sourceDir, map[string]string{
		"Author/Book/book.epub": "epub data",
	})

	engine := NewMegaLibraryEngine()
	ctx := context.Background()

	result, err := engine.RunBackup(ctx, sourceDir, destDir, nil)
	if err != nil {
		t.Fatalf("RunBackup() returned unexpected error: %v", err)
	}

	restoreResult, err := engine.Restore(ctx, destDir, restoreDir, "", true, result.ManifestEntries, false)
	if err != nil {
		t.Fatalf("Restore() returned unexpected error: %v", err)
	}

	if !restoreResult.DBRestored {
		t.Error("DBRestored = false, want true")
	}

	// Verify the restored metadata.db is valid.
	restoredDB := filepath.Join(restoreDir, "metadata.db")
	db, err := sql.Open(dbpkg.DriverName(), restoredDB)
	if err != nil {
		t.Fatalf("opening restored metadata.db: %v", err)
	}
	defer db.Close()

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM books").Scan(&count); err != nil {
		t.Fatalf("counting books: %v", err)
	}
	if count != 3 {
		t.Errorf("restored metadata.db has %d books, want 3", count)
	}
}

// TestVacuumIntoRoutesThroughBuildFileURI verifies vacuumInto's DSN
// construction routes through dbpkg.BuildFileURI so paths with
// special characters (spaces, `#`, …) produce correctly percent-
// encoded URIs instead of the old `srcDBPath + "?..."` concatenation.
func TestVacuumIntoRoutesThroughBuildFileURI(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	spacedDir := filepath.Join(dir, "cal library")
	if err := os.MkdirAll(spacedDir, 0o755); err != nil {
		t.Fatalf("mkdir spaced dir: %v", err)
	}
	createTestMetadataDB(t, spacedDir)
	srcPath := filepath.Join(spacedDir, "metadata.db")
	destPath := filepath.Join(dir, "out.db")

	if err := vacuumInto(context.Background(), srcPath, destPath); err != nil {
		t.Fatalf("vacuumInto(spaced src): %v", err)
	}
	// Confirm the destination is a usable SQLite file.
	db, err := sql.Open(dbpkg.DriverName(), destPath)
	if err != nil {
		t.Fatalf("open destination: %v", err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM books`).Scan(&count); err != nil {
		t.Fatalf("count books in vacuumed db: %v", err)
	}
	if count != 3 {
		t.Errorf("vacuumed destination has %d books, want 3", count)
	}
}

// TestVacuumIntoAcceptsFileURISource is a regression guard for the
// resolveLocalDBPath refactor: a `file:` URI as the source path must
// reach the SQLite driver as a well-formed canonical DSN. The stat
// guard resolves the URI to a plain filesystem path; vacuumInto then
// forwards that local path to dbpkg.BuildFileURI, which re-encodes it
// as a canonical file URI. User URI → local path → canonical file URI,
// using the normalized path consistently for both the stat check and
// the DSN build.
func TestVacuumIntoAcceptsFileURISource(t *testing.T) {
	t.Parallel()

	sourceDir := t.TempDir()
	createTestMetadataDB(t, sourceDir)
	src := filepath.Join(sourceDir, "metadata.db")
	dest := filepath.Join(t.TempDir(), "out.db")

	uri := testutil.LocalFileURI(src)
	if err := vacuumInto(context.Background(), uri, dest); err != nil {
		t.Fatalf("vacuumInto(%q) err = %v", uri, err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("dest not created: %v", err)
	}
}

// TestVacuumIntoRejectsMissingSource pins the os.Stat guard added
// alongside the BuildFileURI refactor: a missing source path returns a
// clear error before modernc.org/sqlite silently creates a 0-byte
// file under it.
func TestVacuumIntoRejectsMissingSource(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	missing := filepath.Join(dir, "no-such-metadata.db")
	dest := filepath.Join(dir, "out.db")
	err := vacuumInto(context.Background(), missing, dest)
	if err == nil {
		t.Fatal("vacuumInto(missing src) returned nil err; want ENOENT error")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("vacuumInto(missing src) err = %q, want substring 'does not exist'", err)
	}
	// Source file must not be created as a side effect.
	testutil.AssertPathDoesNotExist(t, missing, "vacuumInto must not create the source file on ENOENT")
}

func TestMegaLibraryEngineBacksUpLinkedSourceRoot(t *testing.T) {
	t.Parallel()
	source, destination := t.TempDir(), t.TempDir()
	createTestMetadataDB(t, source)
	createTestFiles(t, source, map[string]string{"Book/Book.epub": "exact EPUB bytes"})
	rootLink := filepath.Join(t.TempDir(), "calibre-link")
	testutil.RequireSymlink(t, source, rootLink)
	testutil.RequireSymlink(t, filepath.Join(source, "Book"), filepath.Join(source, "descendant-link"))

	result, err := NewMegaLibraryEngine().RunBackup(t.Context(), rootLink, destination, nil)
	if err != nil || !result.MetadataDBBackedUp || result.TotalFiles != 1 || len(result.ManifestEntries) != 1 {
		t.Fatalf("linked source backup = %+v, %v", result, err)
	}
	path := filepath.Join(destination, filepath.FromSlash(result.ManifestEntries[0].RelativePath))
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "exact EPUB bytes" {
		t.Fatalf("backup EPUB = %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(destination, "descendant-link")); !os.IsNotExist(err) {
		t.Fatalf("linked descendant reached the backup: %v", err)
	}
}

// Package backup provides database backup and restore operations for the
// lit-ledger application.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	dbpkg "github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

// backupPattern matches valid backup filenames produced by this engine.
// The optional -N suffix handles collisions when multiple backups are created
// within the same second.
var backupPattern = regexp.MustCompile(`^lit-ledger-backup-\d{8}-\d{6}(-\d+)?\.tar\.gz$`)

// dbFilenameInArchive is the name used for the database file inside the tar.gz.
const dbFilenameInArchive = "lit-ledger.db"

const ownerOnlyDirPerm = 0o700

// maxExtractSize limits the size of the database file extracted from a backup
// archive to 10 GiB to prevent resource exhaustion.
const maxExtractSize = 10 << 30

// BackupFileInfo describes a backup file on disk.
type BackupFileInfo struct {
	Filename  string
	SizeBytes int64
	CreatedAt time.Time
}

// Engine performs database backup and restore operations. It serializes backup
// creation to prevent concurrent VACUUM INTO calls and filename collisions.
type Engine struct {
	dbPath    string
	backupDir string
	mu        sync.Mutex
}

// NewEngine creates a backup engine that stores archives in backupDir and
// operates on the SQLite database at dbPath.
func NewEngine(dbPath, backupDir string) *Engine {
	return &Engine{
		dbPath:    dbPath,
		backupDir: backupDir,
	}
}

// CreateBackup performs a hot backup of the SQLite database into a tar.gz
// archive. It returns the filename and size of the created backup.
func (e *Engine) CreateBackup(ctx context.Context, db *sql.DB) (filename string, sizeBytes int64, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if err := os.MkdirAll(e.backupDir, ownerOnlyDirPerm); err != nil {
		return "", 0, fmt.Errorf("creating backup directory: %w", err)
	}

	timestamp := time.Now().UTC().Format("20060102-150405")
	filename = fmt.Sprintf("lit-ledger-backup-%s.tar.gz", timestamp)

	// Handle filename collisions when multiple backups happen in the same second.
	archivePath := filepath.Join(e.backupDir, filename)
	for i := 1; ; i++ {
		if _, statErr := os.Stat(archivePath); os.IsNotExist(statErr) {
			break
		}
		filename = fmt.Sprintf("lit-ledger-backup-%s-%d.tar.gz", timestamp, i)
		archivePath = filepath.Join(e.backupDir, filename)
	}

	// Create a temporary file for the VACUUM INTO copy.
	tmpDir, err := os.MkdirTemp("", "lit-ledger-backup-*")
	if err != nil {
		return "", 0, fmt.Errorf("creating temp directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	tmpDBPath := filepath.Join(tmpDir, dbFilenameInArchive)

	// VACUUM INTO creates a clean, consistent copy of the database.
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", tmpDBPath); err != nil {
		return "", 0, fmt.Errorf("vacuum into: %w", err)
	}

	// Create the tar.gz archive.
	archivePath = filepath.Join(e.backupDir, filename)
	if err := createTarGz(archivePath, tmpDBPath, dbFilenameInArchive); err != nil {
		// Clean up partial archive on failure.
		os.Remove(archivePath)
		return "", 0, fmt.Errorf("creating archive: %w", err)
	}

	info, err := os.Stat(archivePath)
	if err != nil {
		return "", 0, fmt.Errorf("stat archive: %w", err)
	}

	return filename, info.Size(), nil
}

// RestoreBackup extracts a backup archive and replaces the current database.
// The caller MUST close the database before calling this, and reopen it after.
func (e *Engine) RestoreBackup(ctx context.Context, filename string) error {
	if err := validateFilename(filename); err != nil {
		return err
	}

	archivePath := filepath.Join(e.backupDir, filename)
	if _, err := os.Stat(archivePath); err != nil {
		return fmt.Errorf("backup file not found: %w", err)
	}

	// Extract to a temp directory first.
	tmpDir, err := os.MkdirTemp("", "lit-ledger-restore-*")
	if err != nil {
		return fmt.Errorf("creating temp directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	extractedDB := filepath.Join(tmpDir, dbFilenameInArchive)
	if err := extractDBFromTarGz(archivePath, extractedDB); err != nil {
		return fmt.Errorf("extracting backup: %w", err)
	}

	// Verify integrity before restoring.
	if err := checkIntegrity(ctx, extractedDB); err != nil {
		return fmt.Errorf("integrity check failed: %w", err)
	}

	// Remove stale WAL and SHM files from the previous database. If these
	// companion files survive the restore, SQLite will replay the old WAL on
	// next open, corrupting the freshly restored database.
	os.Remove(e.dbPath + "-wal")
	os.Remove(e.dbPath + "-shm")

	// Copy the extracted database to the DB path, overwriting the existing one.
	if err := copyFile(extractedDB, e.dbPath); err != nil {
		return fmt.Errorf("restoring database: %w", err)
	}

	return nil
}

// ListBackups returns all backup files in the backup directory, sorted newest
// first by modification time.
func (e *Engine) ListBackups() ([]BackupFileInfo, error) {
	if err := os.MkdirAll(e.backupDir, ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating backup directory: %w", err)
	}

	entries, err := os.ReadDir(e.backupDir)
	if err != nil {
		return nil, fmt.Errorf("reading backup directory: %w", err)
	}

	backups := make([]BackupFileInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !backupPattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		backups = append(backups, BackupFileInfo{
			Filename:  entry.Name(),
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime(),
		})
	}

	sort.Slice(backups, func(i, j int) bool {
		return backups[i].CreatedAt.After(backups[j].CreatedAt)
	})

	return backups, nil
}

// DeleteBackup removes a backup file from disk.
func (e *Engine) DeleteBackup(filename string) error {
	if err := validateFilename(filename); err != nil {
		return err
	}

	path := filepath.Join(e.backupDir, filename)
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("backup file %q: %w", filename, errors.New("not found"))
		}
		return fmt.Errorf("deleting backup file: %w", err)
	}
	return nil
}

// VerifyBackup opens a backup archive and runs PRAGMA integrity_check on the
// database inside.
func (e *Engine) VerifyBackup(ctx context.Context, filename string) error {
	if err := validateFilename(filename); err != nil {
		return err
	}

	archivePath := filepath.Join(e.backupDir, filename)
	if _, err := os.Stat(archivePath); err != nil {
		return fmt.Errorf("backup file not found: %w", err)
	}

	tmpDir, err := os.MkdirTemp("", "lit-ledger-verify-*")
	if err != nil {
		return fmt.Errorf("creating temp directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	extractedDB := filepath.Join(tmpDir, dbFilenameInArchive)
	if err := extractDBFromTarGz(archivePath, extractedDB); err != nil {
		return fmt.Errorf("extracting backup: %w", err)
	}

	if err := checkIntegrity(ctx, extractedDB); err != nil {
		return fmt.Errorf("integrity check failed: %w", err)
	}

	return nil
}

// BackupDir returns the path to the backup directory.
func (e *Engine) BackupDir() string {
	return e.backupDir
}

// validateFilename checks that a filename is safe and matches the expected
// backup naming pattern. It rejects path traversal attempts.
func validateFilename(filename string) error {
	if filename == "" {
		return fmt.Errorf("filename is empty")
	}
	if strings.Contains(filename, "/") || strings.Contains(filename, "\\") || strings.Contains(filename, "..") {
		return fmt.Errorf("invalid filename: path traversal not allowed")
	}
	if filepath.Clean(filename) != filename {
		return fmt.Errorf("invalid filename: path traversal not allowed")
	}
	if !backupPattern.MatchString(filename) {
		return fmt.Errorf("invalid backup filename format")
	}
	return nil
}

// createTarGz creates a gzipped tar archive containing a single file. Writers
// are closed explicitly (not deferred) so that flush errors during Close are
// not silently discarded — the gzip trailer and tar EOF records are written at
// Close time.
func createTarGz(archivePath, sourcePath, nameInArchive string) error {
	info, err := os.Stat(sourcePath)
	if err != nil {
		return fmt.Errorf("stat source file: %w", err)
	}

	//#nosec G304 -- archivePath is built from Engine.backupDir (operator config) + validateFilename-checked filename
	outFile, err := os.Create(archivePath)
	if err != nil {
		return fmt.Errorf("creating archive file: %w", err)
	}
	// Safety-net defer in case we return early on error.
	closed := false
	defer func() {
		if !closed {
			outFile.Close()
		}
	}()

	gw := gzip.NewWriter(outFile)
	tw := tar.NewWriter(gw)

	header := &tar.Header{
		Name:    nameInArchive,
		Size:    info.Size(),
		Mode:    0o644,
		ModTime: info.ModTime(),
	}
	if err := tw.WriteHeader(header); err != nil {
		return fmt.Errorf("writing tar header: %w", err)
	}

	//#nosec G304 -- sourcePath is the temp DB path produced by Engine.CreateBackup from project-controlled paths; not request-derived
	src, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("opening source file: %w", err)
	}
	defer src.Close()

	if _, err := io.Copy(tw, src); err != nil {
		return fmt.Errorf("writing file to archive: %w", err)
	}

	// Close in order: tar → gzip → file. Each Close flushes critical
	// trailer bytes; errors here mean the archive is corrupt.
	var closeErrs []error
	if err := tw.Close(); err != nil {
		closeErrs = append(closeErrs, fmt.Errorf("closing tar writer: %w", err))
	}
	if err := gw.Close(); err != nil {
		closeErrs = append(closeErrs, fmt.Errorf("closing gzip writer: %w", err))
	}
	if err := outFile.Sync(); err != nil {
		closeErrs = append(closeErrs, fmt.Errorf("syncing archive file: %w", err))
	}
	if err := outFile.Close(); err != nil {
		closeErrs = append(closeErrs, fmt.Errorf("closing archive file: %w", err))
	}
	closed = true
	if len(closeErrs) > 0 {
		return fmt.Errorf("finalizing archive file: %w", errors.Join(closeErrs...))
	}
	return nil
}

// extractDBFromTarGz extracts the database file from a backup archive.
func extractDBFromTarGz(archivePath, destPath string) error {
	//#nosec G304 -- archivePath is built from Engine.backupDir + validateFilename-checked filename in the only callers (RestoreBackup, VerifyBackup)
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("opening archive: %w", err)
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("creating gzip reader: %w", err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)

	for {
		header, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("database file not found in archive")
		}
		if err != nil {
			return fmt.Errorf("reading tar entry: %w", err)
		}

		cleanName, ok := sanitizeArchiveEntryName(header.Name)
		if !ok {
			continue
		}

		if cleanName == dbFilenameInArchive {
			//#nosec G304 -- destPath is the temp extraction path passed by RestoreBackup/VerifyBackup, both project-controlled
			outFile, err := os.Create(destPath)
			if err != nil {
				return fmt.Errorf("creating output file: %w", err)
			}
			defer outFile.Close()

			if _, err := io.Copy(outFile, io.LimitReader(tr, maxExtractSize)); err != nil {
				return fmt.Errorf("extracting database file: %w", err)
			}

			// Verify the entire entry was read — if data remains, the file
			// exceeded maxExtractSize and was silently truncated.
			probe := make([]byte, 1)
			if n, _ := tr.Read(probe); n > 0 {
				return fmt.Errorf("database file exceeds maximum allowed size of %d bytes", maxExtractSize)
			}

			if err := outFile.Sync(); err != nil {
				return fmt.Errorf("syncing extracted database: %w", err)
			}

			return nil
		}
	}
}

func sanitizeArchiveEntryName(name string) (string, bool) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", false
	}

	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", false
	}

	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return "", false
		}
	}

	cleanName := filepath.Clean(normalized)
	if cleanName == "" || cleanName == "." {
		return "", false
	}
	if filepath.IsAbs(cleanName) {
		return "", false
	}
	if len(cleanName) >= 2 && ((cleanName[0] >= 'A' && cleanName[0] <= 'Z') || (cleanName[0] >= 'a' && cleanName[0] <= 'z')) && cleanName[1] == ':' {
		return "", false
	}

	return cleanName, true
}

// checkIntegrity opens a SQLite database and runs PRAGMA integrity_check.
//
// checkIntegrity is only ever called after a backup archive has been
// extracted to dbPath (or in mega-library restore paths that stat the
// destination first), so the target file MUST exist. We validate the path
// via dbpkg.StatLocalDBPath up front and return a clear error for ENOENT /
// non-regular-file inputs before handing the path to modernc.org/sqlite,
// which would otherwise silently create an empty 0-byte file and report
// "integrity_check = ok" against a database that was never really there.
//
// dbPath may be either a plain filesystem path or a `file:` URI. The
// resolved local filesystem path is forwarded to dbpkg.BuildFileURI, which
// re-encodes it as a canonical file URI for the DSN — the normalized path
// is used consistently for both the stat check and the DSN build.
func checkIntegrity(ctx context.Context, dbPath string) error {
	local, err := dbpkg.StatLocalDBPath(dbPath)
	if err != nil {
		return fmt.Errorf("integrity-check %w", err)
	}
	dsn := dbpkg.BuildFileURI(local,
		"_pragma=query_only(ON)",
		"_pragma=busy_timeout(5000)",
	)
	db, err := sql.Open(dbpkg.DriverName(), dsn)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("running integrity check: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("integrity check failed: %s", result)
	}
	return nil
}

// copyFile copies src to dst, overwriting dst if it exists. It syncs data to
// disk before closing to guard against power failure leaving a partial file.
func copyFile(src, dst string) error {
	//#nosec G304 -- src/dst are project-controlled (RestoreBackup temp extracts + Engine.dbPath, mega-library snapshot/source dirs); not request-derived
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("opening source: %w", err)
	}
	defer in.Close()

	//#nosec G304 -- src/dst are project-controlled (RestoreBackup temp extracts + Engine.dbPath, mega-library snapshot/source dirs); not request-derived
	out, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("creating destination: %w", err)
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("copying file: %w", err)
	}

	if err := out.Sync(); err != nil {
		out.Close()
		return fmt.Errorf("syncing file: %w", err)
	}

	return out.Close()
}

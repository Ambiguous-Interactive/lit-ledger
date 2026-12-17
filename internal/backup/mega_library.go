package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"

	dbpkg "github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// MegaBackupResult holds the outcome of a mega library backup run.
type MegaBackupResult struct {
	FilesCopied        int64
	BytesCopied        int64
	FilesSkipped       int64
	TotalFiles         int64
	TotalSize          int64
	MetadataDBBackedUp bool
	ManifestEntries    []models.MegaBackupManifestEntry
}

// MegaLibraryEngine performs backup, verification, and restore operations for a
// Calibre mega library.
type MegaLibraryEngine struct {
	mu sync.Mutex
}

// NewMegaLibraryEngine creates a new MegaLibraryEngine.
func NewMegaLibraryEngine() *MegaLibraryEngine {
	return &MegaLibraryEngine{}
}

// RunBackup performs a full or incremental backup of the source directory to the
// destination. It compares files against the previous manifest to skip unchanged files.
func (e *MegaLibraryEngine) RunBackup(ctx context.Context, sourcePath, destPath string, previousManifest []models.MegaBackupManifestEntry) (*MegaBackupResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	sourcePath, err := filepath.EvalSymlinks(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("resolving source directory: %w", err)
	}

	if err := os.MkdirAll(destPath, ownerOnlyDirPerm); err != nil {
		return nil, fmt.Errorf("creating destination directory: %w", err)
	}

	// Build map of previous manifest for incremental comparison.
	prevMap := make(map[string]manifestInfo, len(previousManifest))
	for _, entry := range previousManifest {
		prevMap[entry.RelativePath] = manifestInfo{
			size:    entry.FileSize,
			modTime: entry.ModTime.Time.UnixMilli(),
		}
	}

	result := &MegaBackupResult{}

	// Back up metadata.db first using VACUUM INTO.
	metadataDBPath := filepath.Join(sourcePath, "metadata.db")
	if _, err := os.Stat(metadataDBPath); err == nil {
		destMetadataDB := filepath.Join(destPath, "metadata.db")
		if backupErr := vacuumInto(ctx, metadataDBPath, destMetadataDB); backupErr != nil {
			return nil, fmt.Errorf("backing up metadata.db: %w", backupErr)
		}
		result.MetadataDBBackedUp = true
	} else if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("checking source metadata.db: %w", err)
	}

	// Walk source directory and build file list.
	err = filepath.WalkDir(sourcePath, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		// Skip symlinks to prevent data exfiltration and infinite loops.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}

		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("getting file info for %q: %w", path, err)
		}

		relPath, err := filepath.Rel(sourcePath, path)
		if err != nil {
			return fmt.Errorf("computing relative path for %q: %w", path, err)
		}
		// Normalize to forward slashes for cross-platform manifest consistency.
		relPath = filepath.ToSlash(relPath)

		// Skip metadata.db and its WAL-mode sidecar files — metadata.db is
		// handled separately via VACUUM INTO, and the sidecar files are
		// transient.
		if relPath == "metadata.db" || relPath == "metadata.db-shm" || relPath == "metadata.db-wal" {
			return nil
		}

		result.TotalFiles++
		result.TotalSize += info.Size()

		// Check if unchanged from previous manifest.
		if prev, ok := prevMap[relPath]; ok {
			if prev.size == info.Size() && prev.modTime == info.ModTime().UnixMilli() {
				// Verify file actually exists at destination before skipping.
				destFilePath := filepath.Join(destPath, filepath.FromSlash(relPath))
				if _, statErr := os.Stat(destFilePath); statErr == nil {
					result.FilesSkipped++
					// Still add to manifest so the new backup's manifest is complete.
					result.ManifestEntries = append(result.ManifestEntries, models.MegaBackupManifestEntry{
						FilePath:     path,
						RelativePath: relPath,
						FileSize:     info.Size(),
						ModTime:      models.FromUnixMilli(info.ModTime().UnixMilli()),
					})
					return nil
				}
				// File doesn't exist at destination; fall through to copy it.
			}
		}

		// Copy the file.
		destFilePath := filepath.Join(destPath, filepath.FromSlash(relPath))
		if err := os.MkdirAll(filepath.Dir(destFilePath), ownerOnlyDirPerm); err != nil {
			return fmt.Errorf("creating directory for %q: %w", relPath, err)
		}

		if err := copyFile(path, destFilePath); err != nil {
			return fmt.Errorf("copying %q: %w", relPath, err)
		}

		result.FilesCopied++
		result.BytesCopied += info.Size()
		result.ManifestEntries = append(result.ManifestEntries, models.MegaBackupManifestEntry{
			FilePath:     path,
			RelativePath: relPath,
			FileSize:     info.Size(),
			ModTime:      models.FromUnixMilli(info.ModTime().UnixMilli()),
		})

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walking source directory: %w", err)
	}

	return result, nil
}

// Verify checks the integrity of a backup at destPath against the provided manifest.
// It verifies metadata.db integrity, file counts, sizes, and optionally SHA-256 hashes
// for a random sample of files.
func (e *MegaLibraryEngine) Verify(ctx context.Context, destPath string, manifest []models.MegaBackupManifestEntry, hashSamplePct int) (*models.MegaBackupVerifyResult, error) {
	result := &models.MegaBackupVerifyResult{
		Status:         "passed",
		MetadataDBOK:   true,
		FileCountMatch: true,
		FileSizeMatch:  true,
	}

	details := make([]string, 0, len(manifest)+4)

	// Check metadata.db integrity.
	metadataDBPath := filepath.Join(destPath, "metadata.db")
	if _, err := os.Stat(metadataDBPath); err == nil {
		if intErr := checkIntegrity(ctx, metadataDBPath); intErr != nil {
			result.MetadataDBOK = false
			result.Status = "failed"
			details = append(details, fmt.Sprintf("metadata.db integrity check failed: %v", intErr))
		} else {
			details = append(details, "metadata.db integrity check passed")
		}
	} else {
		result.MetadataDBOK = false
		details = append(details, "metadata.db not found in backup")
	}

	// Verify file count and sizes.
	missingFiles := make([]string, 0, len(manifest))
	sizeMismatches := make([]string, 0, len(manifest))

	for _, entry := range manifest {
		destFilePath := filepath.Join(destPath, filepath.FromSlash(entry.RelativePath))
		info, err := os.Stat(destFilePath)
		if err != nil {
			missingFiles = append(missingFiles, entry.RelativePath)
			continue
		}
		if info.Size() != entry.FileSize {
			sizeMismatches = append(sizeMismatches, fmt.Sprintf("%s: expected %d bytes, got %d", entry.RelativePath, entry.FileSize, info.Size()))
		}
	}

	if len(missingFiles) > 0 {
		result.FileCountMatch = false
		result.Status = "failed"
		details = append(details, fmt.Sprintf("%d files missing from backup", len(missingFiles)))
	} else {
		details = append(details, fmt.Sprintf("all %d manifest files present", len(manifest)))
	}

	if len(sizeMismatches) > 0 {
		result.FileSizeMatch = false
		result.Status = "failed"
		details = append(details, fmt.Sprintf("%d file size mismatches", len(sizeMismatches)))
	}

	// SHA-256 spot check.
	if hashSamplePct > 0 && len(manifest) > 0 {
		sampleSize := (len(manifest) * hashSamplePct) / 100
		if sampleSize < 1 {
			sampleSize = 1
		}
		if sampleSize > len(manifest) {
			sampleSize = len(manifest)
		}

		//#nosec G404 -- statistical spot-check sampling requires no cryptographic randomness
		indices := rand.Perm(len(manifest))[:sampleSize]

		for _, idx := range indices {
			if err := ctx.Err(); err != nil {
				return nil, err
			}

			entry := manifest[idx]
			destFilePath := filepath.Join(destPath, filepath.FromSlash(entry.RelativePath))
			srcHash, err := hashFile(entry.FilePath)
			if err != nil {
				// Source file might not be accessible; skip.
				continue
			}
			destHash, err := hashFile(destFilePath)
			if err != nil {
				result.HashChecksRun++
				result.Status = "failed"
				details = append(details, fmt.Sprintf("cannot hash backup file %s: %v", entry.RelativePath, err))
				continue
			}
			result.HashChecksRun++
			if srcHash == destHash {
				result.HashChecksPassed++
			} else {
				result.Status = "failed"
				details = append(details, fmt.Sprintf("hash mismatch for %s", entry.RelativePath))
			}
		}

		details = append(details, fmt.Sprintf("hash checks: %d/%d passed", result.HashChecksPassed, result.HashChecksRun))
	}

	result.Details = strings.Join(details, "; ")
	return result, nil
}

// Restore copies files from a backup at destPath to targetPath. If pathPattern is
// non-empty, only files whose relative path contains the pattern are restored.
// If dryRun is true, no files are actually copied.
func (e *MegaLibraryEngine) Restore(ctx context.Context, destPath, targetPath, pathPattern string, restoreDB bool, manifest []models.MegaBackupManifestEntry, dryRun bool) (*models.MegaBackupRestoreResult, error) {
	result := &models.MegaBackupRestoreResult{
		DryRun: dryRun,
	}

	if !dryRun {
		if err := os.MkdirAll(targetPath, ownerOnlyDirPerm); err != nil {
			return nil, fmt.Errorf("creating target directory: %w", err)
		}
	}

	// Restore metadata.db if requested.
	if restoreDB {
		srcDB := filepath.Join(destPath, "metadata.db")
		if _, err := os.Stat(srcDB); err == nil {
			if dryRun {
				result.DBRestored = true
			} else {
				destDB := filepath.Join(targetPath, "metadata.db")
				if err := copyFile(srcDB, destDB); err != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("restoring metadata.db: %v", err))
				} else {
					result.DBRestored = true
				}
			}
		} else {
			result.Errors = append(result.Errors, "metadata.db not found in backup")
		}
	}

	// Restore manifest files.
	for _, entry := range manifest {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		// Apply path pattern filter.
		if pathPattern != "" && !strings.Contains(entry.RelativePath, pathPattern) {
			continue
		}

		srcFile := filepath.Join(destPath, filepath.FromSlash(entry.RelativePath))
		if _, err := os.Stat(srcFile); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("source file missing: %s", entry.RelativePath))
			continue
		}

		if dryRun {
			result.FilesRestored++
			result.BytesRestored += entry.FileSize
			continue
		}

		targetFile := filepath.Join(targetPath, filepath.FromSlash(entry.RelativePath))
		if err := os.MkdirAll(filepath.Dir(targetFile), ownerOnlyDirPerm); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("creating directory for %s: %v", entry.RelativePath, err))
			continue
		}

		if err := copyFile(srcFile, targetFile); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("copying %s: %v", entry.RelativePath, err))
			continue
		}

		result.FilesRestored++
		result.BytesRestored += entry.FileSize
	}

	return result, nil
}

// manifestInfo holds size and mod time for incremental comparison.
type manifestInfo struct {
	size    int64
	modTime int64
}

// vacuumInto creates a clean copy of a SQLite database using VACUUM INTO.
//
// The source database MUST exist; vacuumInto validates srcDBPath via
// dbpkg.StatLocalDBPath up front and returns a clear error for ENOENT /
// non-regular-file inputs before handing the path to modernc.org/sqlite,
// which would otherwise silently create an empty 0-byte file in place of a
// missing Calibre library.
//
// srcDBPath may be either a plain filesystem path or a `file:` URI. The
// resolved local filesystem path is forwarded to dbpkg.BuildFileURI, which
// re-encodes it as a canonical file URI for the source DSN — the
// normalized path is used consistently for both the stat check and the
// DSN build.
func vacuumInto(ctx context.Context, srcDBPath, destDBPath string) error {
	local, err := dbpkg.StatLocalDBPath(srcDBPath)
	if err != nil {
		return fmt.Errorf("vacuum-into source %w", err)
	}

	// Remove any existing destination file to avoid VACUUM INTO errors.
	if err := os.Remove(destDBPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("removing existing destination: %w", err)
	}

	// VACUUM INTO requires a writable connection even though it only reads
	// from the source database (it creates the destination as a side effect).
	// busy_timeout prevents SQLITE_BUSY if Calibre is writing concurrently.
	// We intentionally avoid setting _journal_mode here because the source
	// database belongs to Calibre and we must not mutate its journal mode.
	dsn := dbpkg.BuildFileURI(local, "_pragma=busy_timeout(10000)")
	db, err := sql.Open(dbpkg.DriverName(), dsn)
	if err != nil {
		return fmt.Errorf("opening source database: %w", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", destDBPath); err != nil {
		return fmt.Errorf("vacuum into: %w", err)
	}

	return nil
}

// hashFile computes the SHA-256 hash of a file and returns it as a hex string.
func hashFile(path string) (string, error) {
	//#nosec G304 -- path is project-controlled (mega-library walks under operator-configured snapshot/source dirs); not derived from request input
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("opening file: %w", err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hashing file: %w", err)
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

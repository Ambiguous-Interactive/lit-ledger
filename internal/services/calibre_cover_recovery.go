package services

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/calibre"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
)

// RecoverLegacyCalibreCover restores a moved cover after the operator verifies its source.
func RecoverLegacyCalibreCover(ctx context.Context, repo *db.CalibreRepository, libraryID, calibreBookID, bookID int64, uuid, oldPath string) error {
	oldRelative, ok := calibre.SafeRelativeLibraryPath(oldPath)
	if !ok || filepath.Base(oldRelative) != "cover.jpg" || strings.TrimSpace(uuid) == "" {
		return fmt.Errorf("cover recovery requires a verified source UUID and the previous relative path to cover.jpg")
	}
	library, err := repo.GetLibrary(ctx, libraryID)
	if err != nil {
		return fmt.Errorf("looking up the Calibre library: %w", err)
	}
	if !library.IsActive {
		return fmt.Errorf("selected Calibre library %d is inactive", libraryID)
	}
	reader, err := calibre.NewReader(filepath.Join(library.LibraryPath, "metadata.db"))
	if err != nil {
		return fmt.Errorf("opening the Calibre library: %w", err)
	}
	defer reader.Close()

	source, err := reader.GetBook(ctx, calibreBookID)
	if err != nil {
		return fmt.Errorf("looking up the Calibre book: %w", err)
	}
	if source.UUID != uuid {
		return fmt.Errorf("selected Calibre book %d in library %d does not have the verified UUID", calibreBookID, libraryID)
	}

	root, err := os.OpenRoot(library.LibraryPath)
	if err != nil {
		return fmt.Errorf("opening the Calibre library directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	cover, _ := mappedAssetPaths(root, source, nil)
	if cover == "" || cover == oldRelative {
		return fmt.Errorf("selected Calibre book %d has no readable cover at a new path", calibreBookID)
	}
	return repo.RecoverLegacyCover(ctx, library, calibreBookID, bookID, uuid, oldPath, cover)
}

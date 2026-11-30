package db

import (
	"context"
	"fmt"
)

// Existing nonempty paths were verified in the original publication transaction.
// Resolve the book through the known edition to avoid scanning its library per copy.
const pendingEPUBCover = `epub_cover_checked = 0 AND epub_cover_path = '' AND published_at IS NOT NULL
	AND edition_id IS NOT NULL AND library_id IS NOT NULL
	AND provider = 'local' AND format = 'epub' AND scan_status = 'clean'
	AND library_id = (
		SELECT b.library_id FROM editions e JOIN books b ON b.id = e.book_id
		WHERE e.id = storage_assets.edition_id
		  AND e.is_physical = 0 AND e.format = 'epub'
	)`

// PendingEPUBCoverIDs pages clean, attached copies that have no cover result.
func (r *UploadSessionRepository) PendingEPUBCoverIDs(ctx context.Context, after string) ([]string, error) {
	return r.epubAssetIDPage(ctx, after, pendingEPUBCover)
}

// GetPendingEPUBCover checks that the selected copy still needs a cover result.
func (r *UploadSessionRepository) GetPendingEPUBCover(ctx context.Context, id string) (PublishedEPUBMedia, error) {
	return r.epubAssetForIndex(ctx, id, pendingEPUBCover)
}

// FinishEPUBCoverIndex saves a completed cover check for the observed bytes.
// An empty path records that the copy has no supported embedded cover.
func (r *UploadSessionRepository) FinishEPUBCoverIndex(ctx context.Context, id string, media PublishedEPUBMedia, path string) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE storage_assets SET epub_cover_checked = 1, epub_cover_path = ?
		WHERE id = ? AND library_id = ? AND storage_key = ? AND size_bytes = ? AND sha256 = ?
		  AND ` + pendingEPUBCover)
	//#nosec G701 -- fixed SQL with bound asset identity, digest and cover path
	if _, err := r.db.Writer().ExecContext(ctx, query, path, id, media.LibraryID, media.StorageKey, media.SizeBytes, media.SHA256); err != nil {
		return fmt.Errorf("saving EPUB cover check: %w", err)
	}
	return nil
}

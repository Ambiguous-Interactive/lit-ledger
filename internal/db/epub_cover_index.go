package db

import (
	"context"
	"fmt"
)

// EPUBCoverPaths separates paths older readers can serve from GIF and WebP paths.
// The zero value records a completed check without a supported cover.
type EPUBCoverPaths struct {
	Legacy   string
	Extended string
}

// epubCoverIndexAssignment records the cover-check result: the embedded-art
// paths older readers resolve, and the SHA-256 of the exact served JPEG so a
// conditional request can skip the storage read. Every writer of a cover
// result shares the assignment so no write site can drop the digest.
const epubCoverIndexAssignment = `epub_cover_path = ?, epub_extended_cover_path = ?, epub_cover_sha256 = ?`

// A NULL extended path leaves previously checked copies eligible for the new
// decoders without resetting state written by older binaries.
// Resolve the book through the known edition to avoid scanning its library per copy.
const pendingEPUBCover = `epub_extended_cover_path IS NULL AND ` + coverlessPublishedEPUB

const coverlessPublishedEPUB = `epub_cover_path = '' AND published_at IS NOT NULL
	AND edition_id IS NOT NULL AND library_id IS NOT NULL
	AND format = 'epub' AND scan_status IN ('clean', 'unscanned')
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

// FinishEPUBCoverIndex saves a completed cover check for the observed bytes,
// including the served-cover digest the reader already paid one full read
// (or one publication-time decode) to compute.
func (r *UploadSessionRepository) FinishEPUBCoverIndex(ctx context.Context, id string, media PublishedEPUBMedia, paths EPUBCoverPaths, coverSHA256 string) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE storage_assets SET epub_cover_checked = 1, ` + epubCoverIndexAssignment + `
		WHERE id = ? AND library_id = ? AND storage_key = ? AND size_bytes = ? AND sha256 = ?
		  AND ` + pendingEPUBCover)
	//#nosec G701 -- fixed SQL with bound asset identity, digest and cover digest
	if _, err := r.db.Writer().ExecContext(ctx, query, paths.Legacy, paths.Extended, nullIfEmpty(coverSHA256), id, media.LibraryID, media.StorageKey, media.SizeBytes, media.SHA256); err != nil {
		return fmt.Errorf("saving EPUB cover check: %w", err)
	}
	return nil
}

// nullIfEmpty keeps an absent digest NULL so the column's 64-hex CHECK never
// trips on an empty string, and a missing digest keeps its fallback shape.
func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// SaveEPUBCoverSHA256 records the served-cover digest after a full read of
// the observed bytes, backfilling rows that an older binary wrote without
// one. The identity guard ties the digest to the same copy the read produced,
// and the digest guard keeps the write off rows that already carry it.
func (r *UploadSessionRepository) SaveEPUBCoverSHA256(ctx context.Context, id string, media PublishedEPUBMedia, coverSHA256 string) error {
	if coverSHA256 == "" {
		return nil
	}
	query := r.db.Dialect().RewritePlaceholders(`UPDATE storage_assets SET epub_cover_sha256 = ?
		WHERE id = ? AND library_id = ? AND storage_key = ? AND size_bytes = ? AND sha256 = ?
		  AND (epub_cover_sha256 IS NULL OR epub_cover_sha256 <> ?)`)
	//#nosec G701 -- fixed SQL with bound asset identity, digest and cover digest
	if _, err := r.db.Writer().ExecContext(ctx, query, coverSHA256, id, media.LibraryID, media.StorageKey, media.SizeBytes, media.SHA256, coverSHA256); err != nil {
		return fmt.Errorf("saving EPUB cover digest: %w", err)
	}
	return nil
}

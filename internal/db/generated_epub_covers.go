package db

import (
	"context"
	"database/sql"
)

const generatedEPUBCoverSHA256 = `COALESCE((SELECT g.sha256 FROM epub_generated_covers g WHERE g.asset_id = a.id), '')`

const generatedEPUBCoverReady = generatedEPUBCoverSHA256 + ` <> ''`

const generatedEPUBCoverCandidate = `epub_extended_cover_path = '' AND ` + coverlessPublishedEPUB

const pendingGeneratedEPUBCover = generatedEPUBCoverCandidate + ` AND NOT EXISTS (
	SELECT 1 FROM epub_generated_covers g WHERE g.asset_id = storage_assets.id AND g.sha256 <> '')`

const generatedEPUBCoverHasSource = `EXISTS (SELECT 1 FROM storage_assets
	WHERE id = epub_generated_covers.asset_id AND ` + generatedEPUBCoverCandidate + `)`

const orphanedGeneratedEPUBCover = `NOT ` + generatedEPUBCoverHasSource

// PendingGeneratedEPUBCoverIDs pages published copies whose embedded cover check found no usable image.
func (r *UploadSessionRepository) PendingGeneratedEPUBCoverIDs(ctx context.Context, after string) ([]string, error) {
	return r.epubAssetIDPage(ctx, after, pendingGeneratedEPUBCover)
}

// ReserveGeneratedEPUBCover records ownership before any derived bytes are written.
func (r *UploadSessionRepository) ReserveGeneratedEPUBCover(ctx context.Context, id string) (PublishedEPUBMedia, error) {
	var media PublishedEPUBMedia
	return withDurablePublicationTx(ctx, r.db, "reserve generated EPUB cover", func(tx *sql.Tx) (PublishedEPUBMedia, error) {
		lookup := r.db.Dialect().RewritePlaceholders(`SELECT storage_key, sha256, size_bytes, library_id,
			(SELECT b.title FROM editions e JOIN books b ON b.id = e.book_id WHERE e.id = storage_assets.edition_id)
			FROM storage_assets WHERE id = ? AND ` + pendingGeneratedEPUBCover)
		//#nosec G701 -- fixed SQL with bound asset ID
		if err := tx.QueryRowContext(ctx, lookup, id).Scan(&media.StorageKey, &media.SHA256, &media.SizeBytes, &media.LibraryID, &media.Title); err != nil {
			return media, uploadSessionError(err)
		}
		reserve := r.db.Dialect().RewritePlaceholders(`INSERT INTO epub_generated_covers (asset_id) VALUES (?)
			` + r.db.Dialect().OnConflictDoNothing(" (asset_id)"))
		//#nosec G701 -- fixed SQL with bound asset ID
		_, err := tx.ExecContext(ctx, reserve, id)
		return media, err
	})
}

// FinishGeneratedEPUBCover advertises derived bytes only if the observed attachment is still eligible.
func (r *UploadSessionRepository) FinishGeneratedEPUBCover(ctx context.Context, id string, media PublishedEPUBMedia, coverSHA256 string) error {
	query := r.db.Dialect().RewritePlaceholders(`UPDATE epub_generated_covers SET sha256 = ?
		WHERE asset_id = ? AND EXISTS (SELECT 1 FROM storage_assets WHERE id = epub_generated_covers.asset_id
		AND library_id = ? AND storage_key = ? AND size_bytes = ? AND sha256 = ? AND ` + generatedEPUBCoverCandidate + `)`)
	//#nosec G701 -- fixed SQL with bound asset identity and digest
	_, err := r.db.Writer().ExecContext(ctx, query, coverSHA256, id, media.LibraryID, media.StorageKey, media.SizeBytes, media.SHA256)
	return err
}

// RequeueGeneratedEPUBCover clears the observed digest without overwriting a newer result.
func (r *UploadSessionRepository) RequeueGeneratedEPUBCover(ctx context.Context, id, expectedSHA256 string) error {
	query := r.db.Dialect().RewritePlaceholders(`UPDATE epub_generated_covers SET sha256 = ''
		WHERE asset_id = ? AND sha256 = ? AND ` + generatedEPUBCoverHasSource)
	//#nosec G701 -- fixed SQL with bound asset identity and digest
	_, err := r.db.Writer().ExecContext(ctx, query, id, expectedSHA256)
	return err
}

// OrphanedGeneratedEPUBCoverIDs pages derived objects whose EPUB has been detached or removed.
func (r *UploadSessionRepository) OrphanedGeneratedEPUBCoverIDs(ctx context.Context, after string) ([]string, error) {
	return r.storageKeyPage(ctx, after, `SELECT asset_id AS id FROM epub_generated_covers WHERE asset_id > ? AND `+
		orphanedGeneratedEPUBCover+` ORDER BY id LIMIT ?`)
}

// IsGeneratedEPUBCoverOrphan rechecks eligibility while the worker holds the object lock.
func (r *UploadSessionRepository) IsGeneratedEPUBCoverOrphan(ctx context.Context, id string) (bool, error) {
	query := r.db.Dialect().RewritePlaceholders(`SELECT EXISTS (SELECT 1 FROM epub_generated_covers
		WHERE asset_id = ? AND ` + orphanedGeneratedEPUBCover + `)`)
	var orphan bool
	//#nosec G701 -- fixed SQL with bound asset ID
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(&orphan)
	return orphan, err
}

// FinishGeneratedEPUBCoverCleanup forgets an orphan after deleting its object.
func (r *UploadSessionRepository) FinishGeneratedEPUBCoverCleanup(ctx context.Context, id string) error {
	query := r.db.Dialect().RewritePlaceholders(`DELETE FROM epub_generated_covers WHERE asset_id = ? AND ` + orphanedGeneratedEPUBCover)
	//#nosec G701 -- fixed SQL with bound asset ID
	_, err := r.db.Writer().ExecContext(ctx, query, id)
	return err
}

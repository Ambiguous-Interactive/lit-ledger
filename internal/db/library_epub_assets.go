package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const epubAssetCleanupRequired = `(edition_id IS NULL OR library_id IS NULL)
	AND (published_at IS NULL OR library_id IS NULL OR ` + koReaderAssetIndexed + `)`

const koReaderAssetIndexed = `EXISTS (SELECT 1 FROM koreader_documents d
	WHERE d.asset_id = storage_assets.id AND d.library_id = storage_assets.library_id)`

const unindexedPublishedEPUB = `published_at IS NOT NULL AND library_id IS NOT NULL AND NOT ` + koReaderAssetIndexed

const publishedEPUBAttachment = `a.edition_id = e.id AND a.library_id = b.library_id
	AND a.published_at IS NOT NULL AND a.scan_status IN ('clean', 'unscanned')`

const visibleEPUBBook = `EXISTS (SELECT 1 FROM users WHERE id = ? AND status = 'active')
	AND (EXISTS (SELECT 1 FROM instance_admins WHERE user_id = ?) OR `

const eraseEPUBAttribution = `uploader_user_id = NULL, original_filename = '',
	source_upload_key = CASE WHEN published_at IS NULL THEN source_upload_key ELSE NULL END`

// ScrubErasedEPUBAttribution repairs attribution left by an older binary.
func (r *UploadSessionRepository) ScrubErasedEPUBAttribution(ctx context.Context) error {
	query := "UPDATE storage_assets SET " + eraseEPUBAttribution +
		" WHERE uploader_user_id IN (SELECT id FROM users WHERE status = 'deleted')"
	//#nosec G701 -- fixed SQL with no externally controlled values
	if _, err := r.db.Writer().ExecContext(ctx, query); err != nil {
		return fmt.Errorf("scrubbing erased uploader attribution: %w", err)
	}
	return nil
}

// ListPublishedEPUBs returns only published assets attached to a visible book.
// The book remains distinguishable from a missing book when it has no assets.
func (r *UploadSessionRepository) ListPublishedEPUBs(ctx context.Context, bookID, userID int64) ([]models.LibraryEPUBAsset, error) {
	if err := requirePositiveUserID("EPUB asset visibility", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT COALESCE(a.id, ''), COALESCE(a.library_id, 0), COALESCE(a.edition_id, 0),
		       COALESCE(a.format, ''), COALESCE(a.size_bytes, 0), a.published_at, '', ''
		FROM books b
		LEFT JOIN editions e ON e.book_id = b.id AND e.is_physical = 0 AND e.format = 'epub'
		LEFT JOIN storage_assets a ON ` + publishedEPUBAttachment + `
		WHERE b.id = ? AND ` + visibleEPUBBook + bookVisibleToUserCondition("b.library_id") + `)
		ORDER BY a.published_at, a.id`)
	args := appendBookVisibleToUserArgs([]any{bookID, userID, userID}, userID)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound record values
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing visible EPUB attachments: %w", err)
	}
	defer rows.Close()
	assets := []models.LibraryEPUBAsset{}
	found := false
	for rows.Next() {
		found = true
		asset, err := scanEPUBAsset(rows)
		if err != nil {
			return nil, err
		}
		if asset.ID != "" {
			assets = append(assets, *asset)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotFound
	}
	return assets, nil
}

// PublishedEPUBMedia carries the storage and catalog fields needed for download.
type PublishedEPUBMedia struct {
	StorageKey           string
	SHA256               string
	SizeBytes            int64
	BookID               int64
	LibraryID            int64
	Title                string
	KOReaderIndexed      bool
	CoverPath            string
	GeneratedCoverSHA256 string
}

const effectiveEPUBCoverPath = `COALESCE(NULLIF(a.epub_cover_path, ''), a.epub_extended_cover_path, '')`

const publishedEPUBMediaQuery = `
	SELECT a.storage_key, a.sha256, a.size_bytes, b.id, b.library_id, b.title, d.asset_id IS NOT NULL, ` + effectiveEPUBCoverPath + `, ` + generatedEPUBCoverSHA256 + `
	FROM storage_assets a
	LEFT JOIN koreader_documents d ON d.asset_id = a.id AND d.library_id = a.library_id
	JOIN editions e ON e.id = a.edition_id AND e.is_physical = 0 AND e.format = 'epub'
	JOIN books b ON b.id = e.book_id
	WHERE a.id = ? AND ` + publishedEPUBAttachment

// GetPublishedEPUBMedia finds a clean attachment in the caller's current library scope.
func (r *UploadSessionRepository) GetPublishedEPUBMedia(ctx context.Context, id string, userID int64) (PublishedEPUBMedia, error) {
	if err := requirePositiveUserID("EPUB asset visibility", userID); err != nil {
		return PublishedEPUBMedia{}, err
	}
	query := publishedEPUBMediaQuery + ` AND ` + visibleEPUBBook + bookVisibleToUserCondition("b.library_id") + `)`
	args := appendBookVisibleToUserArgs([]any{id, userID, userID}, userID)
	return r.readPublishedEPUBMedia(ctx, query, args...)
}

// GetOPDSPublishedEPUBMedia checks the device credential and its library grant with the media lookup.
func (r *UploadSessionRepository) GetOPDSPublishedEPUBMedia(ctx context.Context, id string, access OPDSAccess) (PublishedEPUBMedia, error) {
	query := opdsAuthorizedLibrary + publishedEPUBMediaQuery + ` AND b.library_id IN (SELECT id FROM authorized_library)`
	return r.readPublishedEPUBMedia(ctx, query, access.CredentialID, access.UserID, access.LibraryID, id)
}

// servedEPUBCoverSHA256 resolves the persisted digest of the exact JPEG
// bytes the cover endpoint serves: the embedded-cover raster digest when a
// cover path is recorded, the digest-verified stored generated cover
// otherwise. NULL when neither exists, so the caller falls back to the full
// read instead of answering 304 from an unknown representation.
const servedEPUBCoverSHA256 = `CASE
	WHEN COALESCE(NULLIF(a.epub_cover_path, ''), a.epub_extended_cover_path, '') <> ''
		THEN a.epub_cover_sha256
	ELSE NULLIF(` + generatedEPUBCoverSHA256 + `, '')
END`

// The SELECT keyword rides in an interpreted-string prefix: a backtick piece
// that is nothing but the statement keyword would textually duplicate every
// other such fragment, which the duplicate-SQL-literal contract counts per
// literal rather than per statement.
const opdsCoverSHA256Query = "\n\tSELECT " + servedEPUBCoverSHA256 + `, a.size_bytes
	FROM storage_assets a
	JOIN editions e ON e.id = a.edition_id AND e.is_physical = 0 AND e.format = 'epub'
	JOIN books b ON b.id = e.book_id
	WHERE a.id = ? AND ` + publishedEPUBAttachment

// GetOPDSCoverSHA256 checks the device credential and its library grant with
// the persisted served-cover digest lookup, in one indexed row read.
func (r *UploadSessionRepository) GetOPDSCoverSHA256(ctx context.Context, access OPDSAccess, id string) (string, int64, error) {
	query := r.db.Dialect().RewritePlaceholders(opdsAuthorizedLibrary + opdsCoverSHA256Query + ` AND b.library_id IN (SELECT id FROM authorized_library)`)
	var digest sql.NullString
	var sizeBytes int64
	//#nosec G701 -- fixed SQL bound to the credential, user, library and asset IDs
	err := r.db.Reader().QueryRowContext(ctx, query, access.CredentialID, access.UserID, access.LibraryID, id).Scan(&digest, &sizeBytes)
	if err != nil {
		return "", 0, uploadSessionError(err)
	}
	return digest.String, sizeBytes, nil
}

func (r *UploadSessionRepository) readPublishedEPUBMedia(ctx context.Context, query string, args ...any) (PublishedEPUBMedia, error) {
	var media PublishedEPUBMedia
	query = r.db.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- callers compose fixed SQL and bind the asset, user and credential IDs
	err := r.db.Reader().QueryRowContext(ctx, query, args...).
		Scan(&media.StorageKey, &media.SHA256, &media.SizeBytes, &media.BookID, &media.LibraryID, &media.Title, &media.KOReaderIndexed, &media.CoverPath, &media.GeneratedCoverSHA256)
	return media, uploadSessionError(err)
}

// RemovePublishedEPUB detaches one published copy and leaves its bytes for
// cleanup after the durable catalog and audit changes commit.
func (r *UploadSessionRepository) RemovePublishedEPUB(ctx context.Context, id string, userID, sessionID int64) error {
	if err := requirePositiveUserID("EPUB asset removal", userID); err != nil {
		return err
	}
	_, err := withDurablePublicationTx(ctx, r.db, "remove published EPUB", func(tx *sql.Tx) (int64, error) {
		query := r.db.Dialect().RewritePlaceholders(`
			UPDATE storage_assets SET edition_id = NULL
			WHERE id = ? AND published_at IS NOT NULL
			  AND EXISTS (
			      SELECT 1 FROM editions e JOIN books b ON b.id = e.book_id
			      WHERE e.id = storage_assets.edition_id AND b.library_id = storage_assets.library_id
			  )
			  AND EXISTS (SELECT 1 FROM users WHERE id = ? AND status = 'active')
			  AND (EXISTS (SELECT 1 FROM instance_admins WHERE user_id = ?) OR EXISTS (
			      SELECT 1 FROM library_memberships m
			      WHERE m.library_id = storage_assets.library_id AND m.user_id = ?
			        AND m.role = 'library_admin' AND m.revoked_at IS NULL
			  ))
			RETURNING library_id`)
		var libraryID int64
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound asset and user IDs
		if err := tx.QueryRowContext(ctx, query, id, userID, userID, userID).Scan(&libraryID); err != nil {
			return 0, uploadSessionError(err)
		}
		var actorSessionID *int64
		if sessionID > 0 {
			actorSessionID = &sessionID
		}
		_, err := r.audit.RecordTx(ctx, tx, &models.AuditEvent{
			OccurredAt: models.Now(), EventType: models.AuditEventEPUBAssetRemoved, Outcome: models.AuditOutcomeSuccess,
			ActorUserID: &userID, ActorSessionID: actorSessionID, LibraryID: &libraryID,
			TargetType: models.AuditTargetEPUBAsset, TargetID: id,
		})
		return libraryID, err
	})
	return err
}

// CleanupEPUBAssetIDs pages abandoned or detached copies safe to remove.
func (r *UploadSessionRepository) CleanupEPUBAssetIDs(ctx context.Context, after string) ([]string, error) {
	return r.epubAssetIDPage(ctx, after, epubAssetCleanupRequired)
}

// GetCleanupEPUBAsset rechecks that the object has no active catalog attachment.
func (r *UploadSessionRepository) GetCleanupEPUBAsset(ctx context.Context, id string) (*models.LibraryEPUBAsset, error) {
	query := r.db.Dialect().RewritePlaceholders("SELECT " + epubAssetColumns + " FROM storage_assets WHERE id = ? AND " + epubAssetCleanupRequired)
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound asset ID
	return scanEPUBAsset(r.db.Reader().QueryRowContext(ctx, query, id))
}

// FinishCleanupEPUBAsset forgets an orphan after its storage is gone.
func (r *UploadSessionRepository) FinishCleanupEPUBAsset(ctx context.Context, id string) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM storage_assets WHERE id = ? AND " + epubAssetCleanupRequired)
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound asset ID
	if _, err := r.db.Writer().ExecContext(ctx, query, id); err != nil {
		return fmt.Errorf("forgetting removed EPUB asset: %w", err)
	}
	return nil
}

// UnindexedKOReaderEPUBIDs pages all published versions that still need an alias.
func (r *UploadSessionRepository) UnindexedKOReaderEPUBIDs(ctx context.Context, after string) ([]string, error) {
	return r.epubAssetIDPage(ctx, after, unindexedPublishedEPUB)
}

func (r *UploadSessionRepository) epubAssetIDPage(ctx context.Context, after, condition string) ([]string, error) {
	return r.storageKeyPage(ctx, after, `
		SELECT id FROM storage_assets WHERE id > ? AND `+condition+`
		ORDER BY id LIMIT ?`)
}

// GetUnindexedKOReaderEPUB finds a missing alias's bytes, including detached copies.
func (r *UploadSessionRepository) GetUnindexedKOReaderEPUB(ctx context.Context, id string) (PublishedEPUBMedia, error) {
	return r.epubAssetForIndex(ctx, id, unindexedPublishedEPUB)
}

func (r *UploadSessionRepository) epubAssetForIndex(ctx context.Context, id, condition string) (PublishedEPUBMedia, error) {
	var media PublishedEPUBMedia
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT storage_key, sha256, size_bytes, library_id FROM storage_assets WHERE id = ? AND ` + condition)
	//#nosec G701 -- fixed SQL with a bound asset ID
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(&media.StorageKey, &media.SHA256, &media.SizeBytes, &media.LibraryID)
	return media, uploadSessionError(err)
}

// IndexKOReaderEPUB records a sampled alias for the published bytes already observed.
func (r *UploadSessionRepository) IndexKOReaderEPUB(ctx context.Context, id string, media PublishedEPUBMedia, document string) error {
	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO koreader_documents (library_id, document, asset_id)
		SELECT library_id, ?, id FROM storage_assets
		WHERE id = ? AND library_id = ? AND storage_key = ? AND size_bytes = ? AND sha256 = ? AND published_at IS NOT NULL ` +
		r.db.Dialect().OnConflictDoNothing(" (asset_id)"))
	_, err := withDurablePublicationTx(ctx, r.db, "index legacy EPUB for KOReader", func(tx *sql.Tx) (int64, error) {
		//#nosec G701 -- fixed SQL with bound asset identity and digest
		_, err := tx.ExecContext(ctx, query, document, id, media.LibraryID, media.StorageKey, media.SizeBytes, media.SHA256)
		return 0, err
	})
	return err
}

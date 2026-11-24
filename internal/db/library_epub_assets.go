package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

const epubAssetCleanupRequired = `(edition_id IS NULL OR library_id IS NULL)`

const publishedEPUBAttachment = `a.edition_id = e.id AND a.library_id = b.library_id
	AND a.published_at IS NOT NULL AND a.scan_status = 'clean'`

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
	StorageKey string
	SizeBytes  int64
	BookID     int64
	LibraryID  int64
	Title      string
}

// GetPublishedEPUBMedia finds a clean attachment in the caller's current library scope.
func (r *UploadSessionRepository) GetPublishedEPUBMedia(ctx context.Context, id string, userID int64) (PublishedEPUBMedia, error) {
	if err := requirePositiveUserID("EPUB asset visibility", userID); err != nil {
		return PublishedEPUBMedia{}, err
	}
	return r.getPublishedEPUBMedia(ctx, id, userID, 0)
}

// GetLibraryPublishedEPUBMedia narrows download visibility to one library.
func (r *UploadSessionRepository) GetLibraryPublishedEPUBMedia(ctx context.Context, id string, userID, libraryID int64) (PublishedEPUBMedia, error) {
	if err := requirePositiveUserID("EPUB asset visibility", userID); err != nil {
		return PublishedEPUBMedia{}, err
	}
	if libraryID <= 0 {
		return PublishedEPUBMedia{}, ErrNotFound
	}
	return r.getPublishedEPUBMedia(ctx, id, userID, libraryID)
}

func (r *UploadSessionRepository) getPublishedEPUBMedia(ctx context.Context, id string, userID, libraryID int64) (PublishedEPUBMedia, error) {
	var media PublishedEPUBMedia
	if err := requirePositiveUserID("EPUB asset visibility", userID); err != nil {
		return media, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT a.storage_key, a.size_bytes, b.id, b.library_id, b.title
		FROM storage_assets a
		JOIN editions e ON e.id = a.edition_id AND e.is_physical = 0 AND e.format = 'epub'
		JOIN books b ON b.id = e.book_id
		WHERE a.id = ? AND (CAST(? AS BIGINT) = 0 OR b.library_id = ?) AND ` + publishedEPUBAttachment + ` AND ` +
		visibleEPUBBook + bookVisibleToUserCondition("b.library_id") + `)`)
	args := appendBookVisibleToUserArgs([]any{id, libraryID, libraryID, userID, userID}, userID)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound asset and user IDs
	err := r.db.Reader().QueryRowContext(ctx, query, args...).
		Scan(&media.StorageKey, &media.SizeBytes, &media.BookID, &media.LibraryID, &media.Title)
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

// CleanupEPUBAssetIDs pages abandoned copies and deleted catalog attachments.
func (r *UploadSessionRepository) CleanupEPUBAssetIDs(ctx context.Context, after string) ([]string, error) {
	return r.storageKeyPage(ctx, after, `
		SELECT id FROM storage_assets WHERE id > ? AND (edition_id IS NULL OR library_id IS NULL)
		ORDER BY id LIMIT ?`)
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

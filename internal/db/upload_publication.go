package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrUploadNotPublishable means an upload needs a clean scan and a valid choice.
var ErrUploadNotPublishable = errors.New("upload must pass scanning and have a current edition choice before publication")

// ErrEPUBReviewChanged means the saved choice differs from the confirmed target.
var ErrEPUBReviewChanged = errors.New("the saved edition choice changed. Check the upload status and confirm the edition again")

// ErrEPUBAlreadyPublished means a conditional request found a completed publication.
var ErrEPUBAlreadyPublished = errors.New("this upload was already published. Check the upload status")

// EPUBPublication pairs a staging receipt with its independent library asset.
type EPUBPublication struct {
	Upload      *models.UploadSession
	Asset       *models.LibraryEPUBAsset
	CoverPaths  EPUBCoverPaths
	CoverSHA256 string
}

const epubAssetColumns = `id, COALESCE(library_id, 0), COALESCE(edition_id, 0), format, size_bytes,
	published_at, storage_key, COALESCE(source_upload_key, '')`

// PrepareEPUBPublication records the asset before the caller copies any bytes.
// provider names the configured durable backend the copy is about to land in;
// the ledger stores it so an operator can audit where every copy lives. The
// caller holds the stage guard through the copy and finalization.
func (r *UploadSessionRepository) PrepareEPUBPublication(ctx context.Context, owner UploadOwner, id, assetID, provider string, expected *models.UploadEditionReview) (EPUBPublication, error) {
	if provider == "" {
		return EPUBPublication{}, fmt.Errorf("prepare EPUB publication: no storage provider is configured")
	}
	return withDurablePublicationTx(ctx, r.db, "prepare EPUB publication", func(tx *sql.Tx) (EPUBPublication, error) {
		session, err := r.get(ctx, tx, owner, id)
		if err != nil {
			return EPUBPublication{}, err
		}
		if expected != nil {
			if session.Status == models.UploadPublished {
				return EPUBPublication{}, ErrEPUBAlreadyPublished
			}
			if !sameEPUBPublicationTarget(session.EditionReview, expected) {
				return EPUBPublication{}, ErrEPUBReviewChanged
			}
		}
		existing, lookupErr := r.epubAssetForIntake(ctx, tx, session.StorageKey)
		if session.Status == models.UploadPublished {
			return completedEPUBPublication(session, existing, lookupErr)
		}
		if err := r.checkEPUBPublicationTarget(ctx, tx, session); err != nil {
			return EPUBPublication{}, err
		}
		if lookupErr == nil {
			return EPUBPublication{Upload: session, Asset: existing}, nil
		}
		if !errors.Is(lookupErr, ErrNotFound) {
			return EPUBPublication{}, lookupErr
		}
		if err := r.fenceAccountErasure(ctx, tx, owner.UserID); err != nil {
			return EPUBPublication{}, err
		}
		insert := r.db.Dialect().RewritePlaceholders(`
			INSERT INTO storage_assets (id, library_id, uploader_user_id, source_upload_key, storage_key,
				provider, format, content_type, size_bytes, sha256, original_filename, scan_status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 'epub', 'application/epub+zip', ?, ?, ?, ?, ?)
			RETURNING ` + epubAssetColumns)
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound record values
		asset, err := scanEPUBAsset(tx.QueryRowContext(ctx, insert, assetID, owner.LibraryID, owner.UserID, session.StorageKey,
			"library-asset-"+assetID+".epub", provider, session.SizeBytes, session.SHA256, session.FileName, session.ScanStatus, models.Now()))
		return EPUBPublication{Upload: session, Asset: asset}, err
	})
}

// FinishEPUBPublication exposes only the verified copy. It rechecks the saved
// target and completes the edition, asset, staging receipt, and audit together.
func (r *UploadSessionRepository) FinishEPUBPublication(ctx context.Context, owner UploadOwner, prepared EPUBPublication, document string) (*models.LibraryEPUBAsset, error) {
	return withDurablePublicationTx(ctx, r.db, "finish EPUB publication", func(tx *sql.Tx) (*models.LibraryEPUBAsset, error) {
		session, err := r.get(ctx, tx, owner, prepared.Upload.ID)
		if err != nil {
			return nil, err
		}
		asset, err := r.epubAssetForIntake(ctx, tx, session.StorageKey)
		if session.Status == models.UploadPublished {
			completed, err := completedEPUBPublication(session, asset, err)
			return completed.Asset, err
		}
		if err != nil {
			return nil, err
		}
		if asset.ID != prepared.Asset.ID || !sameEPUBPublicationTarget(session.EditionReview, prepared.Upload.EditionReview) {
			return nil, ErrUploadNotPublishable
		}
		if err := r.checkEPUBPublicationTarget(ctx, tx, session); err != nil {
			return nil, err
		}
		now := models.Now()
		review := session.EditionReview
		if err := r.refreshBookForEPUBPublication(ctx, tx, owner.LibraryID, review.BookID, now); err != nil {
			return nil, err
		}
		var editionID int64
		if review.NewEdition {
			editionID, err = NewEditionsRepository(r.db).createUploadEdition(ctx, tx, review.BookID, now)
			if err != nil {
				return nil, epubPublicationTargetError(err)
			}
		} else {
			editionID = *review.EditionID
		}
		publish := r.db.Dialect().RewritePlaceholders(`
			UPDATE storage_assets SET edition_id = ?, published_at = ?, epub_cover_checked = 1,
			` + epubCoverIndexAssignment + `
			WHERE id = ? AND library_id = ? AND published_at IS NULL RETURNING ` + epubAssetColumns)
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound record values
		asset, err = scanEPUBAsset(tx.QueryRowContext(ctx, publish, editionID, now, prepared.CoverPaths.Legacy, prepared.CoverPaths.Extended, nullIfEmpty(prepared.CoverSHA256), asset.ID, owner.LibraryID))
		if err != nil {
			return nil, epubPublicationTargetError(err)
		}
		index := r.db.Dialect().RewritePlaceholders(`INSERT INTO koreader_documents (library_id, document, asset_id) VALUES (?, ?, ?)`)
		//#nosec G701 -- fixed SQL with bound publication values
		if _, err := tx.ExecContext(ctx, index, owner.LibraryID, document, asset.ID); err != nil {
			return nil, fmt.Errorf("indexing published EPUB bytes for KOReader: %w", err)
		}
		if err := r.finishEPUBPublicationReceipt(ctx, tx, owner, session.ID, now); err != nil {
			return nil, err
		}
		return asset, r.record(ctx, tx, owner, session.ID, "upload.published", now)
	})
}

func (r *UploadSessionRepository) finishEPUBPublicationReceipt(ctx context.Context, tx *sql.Tx, owner UploadOwner, id string, now models.UnixTime) error {
	// Rejected is the staging table's terminal cleanup state, including for
	// older binaries. published_at distinguishes a successful handoff.
	receipt := r.db.Dialect().RewritePlaceholders(`
		UPDATE upload_sessions SET status = 'rejected', published_at = ?, updated_at = ?,
		    ` + clearUploadEditionReview + `
		WHERE ` + uploadSessionScope + ` AND ` + uploadReviewReady + ` RETURNING id`)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound record values
	return uploadSessionError(tx.QueryRowContext(ctx, receipt, now, now, owner.LibraryID, owner.UserID, id, owner.UserID, owner.LibraryID).Scan(&id))
}

func (r *UploadSessionRepository) refreshBookForEPUBPublication(ctx context.Context, tx *sql.Tx, libraryID, bookID int64, now models.UnixTime) error {
	updateBook := r.db.Dialect().RewritePlaceholders(`
		UPDATE books SET media_type = CASE
		    WHEN media_type IN ('physical', 'both') OR EXISTS (
		        SELECT 1 FROM editions e WHERE e.book_id = books.id AND e.is_physical = 1
		    ) THEN 'both' ELSE 'digital' END, updated_at = ?
		WHERE id = ? AND library_id = ? RETURNING id`)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound record values
	err := tx.QueryRowContext(ctx, updateBook, now, bookID, libraryID).Scan(&bookID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUploadNotPublishable
	}
	if err != nil {
		return fmt.Errorf("refreshing book media type after EPUB publication: %w", err)
	}
	return nil
}

func epubPublicationTargetError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return ErrUploadNotPublishable
	}
	return err
}

func (r *UploadSessionRepository) checkEPUBPublicationTarget(ctx context.Context, tx *sql.Tx, session *models.UploadSession) error {
	if !uploadReadyForEditionReview(session) || session.EditionReview == nil {
		return ErrUploadNotPublishable
	}
	review := session.EditionReview
	var newEdition, editionID int64
	if review.NewEdition {
		newEdition = 1
	} else {
		editionID = *review.EditionID
	}
	query := r.db.Dialect().RewritePlaceholders("SELECT " + uploadReviewTargetExists)
	var eligible bool
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound record values
	if err := tx.QueryRowContext(ctx, query, review.BookID, session.LibraryID, newEdition, editionID).Scan(&eligible); err != nil {
		return uploadSessionError(err)
	}
	if !eligible {
		return ErrUploadNotPublishable
	}
	return nil
}

func sameEPUBPublicationTarget(a, b *models.UploadEditionReview) bool {
	if a == nil || b == nil || a.BookID != b.BookID || a.NewEdition != b.NewEdition {
		return false
	}
	return a.NewEdition || (a.EditionID != nil && b.EditionID != nil && *a.EditionID == *b.EditionID)
}

func (r *UploadSessionRepository) epubAssetForIntake(ctx context.Context, tx *sql.Tx, stageKey string) (*models.LibraryEPUBAsset, error) {
	query := r.db.Dialect().RewritePlaceholders("SELECT " + epubAssetColumns + " FROM storage_assets WHERE source_upload_key = ?")
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound staging key
	return scanEPUBAsset(tx.QueryRowContext(ctx, query, stageKey))
}

func completedEPUBPublication(session *models.UploadSession, asset *models.LibraryEPUBAsset, err error) (EPUBPublication, error) {
	if err != nil {
		return EPUBPublication{}, err
	}
	if asset.PublishedAt == nil || asset.EditionID == 0 || asset.LibraryID != session.LibraryID {
		return EPUBPublication{}, ErrNotFound
	}
	return EPUBPublication{Upload: session, Asset: asset}, nil
}

func scanEPUBAsset(row interface{ Scan(...any) error }) (*models.LibraryEPUBAsset, error) {
	var a models.LibraryEPUBAsset
	if err := row.Scan(&a.ID, &a.LibraryID, &a.EditionID, &a.Format, &a.SizeBytes, &a.PublishedAt, &a.StorageKey, &a.IntakeKey); err != nil {
		return nil, uploadSessionError(err)
	}
	return &a, nil
}

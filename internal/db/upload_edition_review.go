package db

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrInvalidUploadReview means the choice does not identify one edition action.
var ErrInvalidUploadReview = errors.New("provide a positive book ID and either a positive edition ID or newEdition=true")

// ErrUploadReviewNotReady means an owned upload has yet to pass processing.
var ErrUploadReviewNotReady = errors.New("upload must pass validation and scanning before edition review")

// Review and publication accept a scan verdict of "clean" or, on servers
// with no scanner configured, the explicit "unscanned" marker recorded at
// validation time. An empty or scanning status is never ready.
const uploadReviewReady = `status = 'uploaded' AND scan_status IN ('clean', 'unscanned') AND epub_title <> ''`

const uploadReviewTargetExists = `EXISTS (
	SELECT 1 FROM books b WHERE b.id = ? AND b.library_id = ?
	AND (? = 1 OR EXISTS (
		SELECT 1 FROM editions e
		WHERE e.id = ? AND e.book_id = b.id AND e.is_physical = 0 AND e.format = 'epub'
	))
)`

// SaveEditionReview records the owner's choice without changing the catalog.
// The write checks library scope, upload readiness, and target eligibility together.
func (r *UploadSessionRepository) SaveEditionReview(ctx context.Context, owner UploadOwner, id string, choice models.UploadEditionReview) (*models.UploadSession, error) {
	if !choice.Valid() {
		return nil, ErrInvalidUploadReview
	}
	newEdition := int64(0)
	if choice.NewEdition {
		newEdition = 1
	}
	var editionID int64
	if choice.EditionID != nil {
		editionID = *choice.EditionID
	}
	// The no-op retry lookup must see the same snapshot as the guarded
	// update, even when another request saves a different choice.
	return withSerializableTx(ctx, r.db.Writer(), "upload edition review", func(tx *sql.Tx) (*models.UploadSession, error) {
		now := models.Now()
		query := r.db.Dialect().RewritePlaceholders(`
			UPDATE upload_sessions
			SET review_book_id = ?, review_edition_id = ?, review_new_edition = ?, updated_at = ?
			WHERE ` + uploadSessionScope + ` AND ` + uploadReviewReady + `
			AND ` + uploadReviewTargetExists + `
			AND (COALESCE(review_book_id, 0) <> ? OR COALESCE(review_edition_id, 0) <> ? OR review_new_edition <> ?)
			RETURNING ` + uploadSessionColumns)
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound record values
		session, err := scanUploadSession(tx.QueryRowContext(ctx, query, choice.BookID, choice.EditionID, newEdition, now,
			owner.LibraryID, owner.UserID, id, owner.UserID, owner.LibraryID,
			choice.BookID, owner.LibraryID, newEdition, editionID, choice.BookID, editionID, newEdition))
		if errors.Is(err, ErrNotFound) {
			return r.existingEditionReview(ctx, tx, owner, id, choice.BookID, editionID, newEdition)
		}
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23503" {
				return nil, ErrNotFound
			}
			return nil, err
		}
		return session, r.record(ctx, tx, owner, id, "upload.edition_reviewed", now)
	})
}

func (r *UploadSessionRepository) existingEditionReview(ctx context.Context, tx *sql.Tx, owner UploadOwner, id string, bookID, editionID, newEdition int64) (*models.UploadSession, error) {
	session, err := r.get(ctx, tx, owner, id)
	if err != nil {
		return nil, err
	}
	if !uploadReadyForEditionReview(session) {
		return nil, ErrUploadReviewNotReady
	}
	review := session.EditionReview
	if review != nil && review.BookID == bookID && review.NewEdition == (newEdition == 1) &&
		((review.EditionID == nil && editionID == 0) || (review.EditionID != nil && *review.EditionID == editionID)) {
		query := r.db.Dialect().RewritePlaceholders("SELECT " + uploadReviewTargetExists)
		var eligible bool
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound record values
		if err := tx.QueryRowContext(ctx, query, bookID, owner.LibraryID, newEdition, editionID).Scan(&eligible); err != nil {
			return nil, uploadSessionError(err)
		}
		if eligible {
			return session, nil
		}
	}
	return nil, ErrNotFound
}

func uploadReadyForEditionReview(session *models.UploadSession) bool {
	return session.Status == models.UploadUploaded &&
		(session.ScanStatus == models.UploadScanClean || session.ScanStatus == models.UploadScanUnscanned) &&
		session.EPUBMetadata != nil
}

package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	uploadNeedsScan       = `status = 'uploaded' AND epub_title <> '' AND purge_requested_at IS NULL`
	uploadScanFailedEvent = "upload.scan_failed"
)

// ScanKeys returns a page of format-checked uploads awaiting a scan. Scheduled
// passes can also include failed and interrupted scans.
func (r *UploadSessionRepository) ScanKeys(ctx context.Context, after string, retry bool) ([]string, error) {
	return r.storageKeyPage(ctx, after, `SELECT storage_key FROM upload_sessions
		WHERE storage_key > ? AND status = 'uploaded' AND epub_title <> '' AND purge_requested_at IS NULL
		AND scan_status IN ('', 'scanning', 'failed') AND (? OR scan_status = '')
		ORDER BY storage_key LIMIT ?`, retry)
}

// StartScan claims an eligible upload. The caller holds the object guard for
// the entire scan, so a persisted scanning row here means an interrupted scan.
func (r *UploadSessionRepository) StartScan(ctx context.Context, key string, retry bool) (*models.UploadSession, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE upload_sessions SET scan_status = 'scanning', updated_at = ?
		WHERE storage_key = ? AND ` + uploadNeedsScan + ` AND scan_status IN ('', 'scanning', 'failed')
		AND (? OR scan_status = '') AND NOT ` + uploadCleanupRequired + ` RETURNING ` + uploadSessionColumns)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	return scanUploadSession(r.db.Writer().QueryRowContext(ctx, query, models.Now(), key, retry))
}

// FinishScan stores a verdict while the upload still has its write grant.
// Content mismatches restore the original reservation for a same-ID transfer.
func (r *UploadSessionRepository) FinishScan(ctx context.Context, key string, verdict models.UploadScanStatus, mismatch bool) error {
	status, validationError := models.UploadUploaded, models.UploadValidationError("")
	var event string
	outcome := models.AuditOutcomeSuccess
	switch {
	case mismatch:
		status, verdict, validationError, event = models.UploadUploading, "", models.UploadContentMismatch, "upload.content_mismatch"
	case verdict == models.UploadScanClean:
		event = "upload.scan_clean"
	case verdict == models.UploadScanInfected:
		status, event = models.UploadRejected, "upload.scan_infected"
	case verdict == models.UploadScanFailed:
		event, outcome = uploadScanFailedEvent, models.AuditOutcomeFailure
	default:
		return errors.New("invalid upload scan verdict")
	}
	keepMetadata := status == models.UploadUploaded
	_, err := r.withTx(ctx, func(tx *sql.Tx) (*models.UploadSession, error) {
		now := models.Now()
		query := r.db.Dialect().RewritePlaceholders(`
			UPDATE upload_sessions SET status = ?, scan_status = ?, validation_error = ?, updated_at = ?,
				epub_title = CASE WHEN ? THEN epub_title ELSE '' END,
				epub_creator = CASE WHEN ? THEN epub_creator ELSE '' END
			WHERE storage_key = ? AND ` + uploadNeedsScan + ` AND scan_status = 'scanning'
			AND NOT ` + uploadCleanupRequired + ` RETURNING library_id, uploader_user_id, id`)
		var libraryID, uploaderID int64
		var id string
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
		err := tx.QueryRowContext(ctx, query, status, verdict, validationError, now, keepMetadata, keepMetadata, key).
			Scan(&libraryID, &uploaderID, &id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, uploadSessionError(err)
		}
		if verdict == models.UploadScanFailed {
			recorded, err := r.recordedScanFailure(ctx, tx, libraryID, uploaderID, id)
			if err != nil || recorded {
				return nil, err
			}
		}
		_, err = r.audit.RecordTx(ctx, tx, &models.AuditEvent{
			OccurredAt: now, LibraryID: &libraryID, TargetType: "upload_session", TargetID: id,
			EventType: event, Outcome: outcome, TargetUserID: &uploaderID,
		})
		return nil, err
	})
	return err
}

// MarkUnscanned records the explicit no-scanner verdict after validation
// succeeded. A server with no scanner configured would otherwise leave the
// empty pending status forever: the review gate accepts only a terminal
// verdict, and without clamd no scan worker ever runs. The marker keeps the
// record honest — these bytes were never scanned — so review and publication
// can proceed and the published asset carries the same state.
func (r *UploadSessionRepository) MarkUnscanned(ctx context.Context, key string) error {
	_, err := r.withTx(ctx, func(tx *sql.Tx) (*models.UploadSession, error) {
		now := models.Now()
		query := r.db.Dialect().RewritePlaceholders(`
			UPDATE upload_sessions SET scan_status = 'unscanned', updated_at = ?
			WHERE storage_key = ? AND status = 'uploaded' AND scan_status = '' AND epub_title <> ''
			AND NOT ` + uploadCleanupRequired + ` RETURNING library_id, uploader_user_id, id`)
		var libraryID, uploaderID int64
		var id string
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
		err := tx.QueryRowContext(ctx, query, now, key).Scan(&libraryID, &uploaderID, &id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, uploadSessionError(err)
		}
		_, err = r.audit.RecordTx(ctx, tx, &models.AuditEvent{
			OccurredAt: now, LibraryID: &libraryID, TargetType: "upload_session", TargetID: id,
			EventType: "upload.scan_unscanned", Outcome: models.AuditOutcomeSuccess, TargetUserID: &uploaderID,
		})
		return nil, err
	})
	return err
}

// recordedScanFailure keeps scheduled retries of the same validated transfer
// from flooding the append-only audit log.
func (r *UploadSessionRepository) recordedScanFailure(ctx context.Context, tx *sql.Tx, libraryID, uploaderID int64, id string) (bool, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT event_type FROM audit_events
		WHERE target_type = 'upload_session' AND target_id = ? AND library_id = ? AND target_user_id = ?
		    AND event_type IN (?, ?)
		ORDER BY id DESC LIMIT 1`)
	var lastEvent string
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	err := tx.QueryRowContext(ctx, query, id, libraryID, uploaderID, uploadEPUBValidatedEvent, uploadScanFailedEvent).Scan(&lastEvent)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("checking prior scan failure: %w", err)
	}
	return lastEvent == uploadScanFailedEvent, nil
}

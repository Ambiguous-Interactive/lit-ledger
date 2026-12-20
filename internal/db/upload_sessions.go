package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	// MaxStagedUploadBytes bounds one private EPUB transfer at 50 MiB.
	MaxStagedUploadBytes = 50 * 1024 * 1024

	maxLibraryPendingUploads = 32
	maxLibraryPendingBytes   = 512 * 1024 * 1024

	uploadSessionColumns = `id, library_id, uploader_user_id, file_name, size_bytes, sha256,
		storage_key, status, created_at, updated_at, discarded_at, epub_title, epub_creator, validation_error, scan_status,
		review_book_id, review_edition_id, review_new_edition, published_at`
	clearUploadEditionReview = `review_book_id = NULL, review_edition_id = NULL, review_new_edition = 0`
	uploadWriterExists       = `EXISTS (
		SELECT 1 FROM users u
		WHERE u.id = ? AND u.status = 'active'
		AND (EXISTS (SELECT 1 FROM instance_admins a WHERE a.user_id = u.id)
		     OR EXISTS (SELECT 1 FROM library_memberships m
		                WHERE m.library_id = ? AND m.user_id = u.id AND m.revoked_at IS NULL
		                AND m.role IN ('contributor', 'library_admin')))
	)`
	uploadSessionScope    = `library_id = ? AND uploader_user_id = ? AND id = ? AND purge_requested_at IS NULL AND ` + uploadWriterExists
	uploadCleanupRequired = `(status = 'rejected' OR NOT EXISTS (
		SELECT 1 FROM users u
		WHERE u.id = upload_sessions.uploader_user_id AND u.status = 'active'
		AND (EXISTS (SELECT 1 FROM instance_admins a WHERE a.user_id = u.id)
		     OR EXISTS (SELECT 1 FROM library_memberships m
		                WHERE m.library_id = upload_sessions.library_id
		                AND m.user_id = u.id AND m.revoked_at IS NULL
		                AND m.role IN ('contributor', 'library_admin')))
	))`
	uploadOwnerDeleted = `EXISTS (
		SELECT 1 FROM users u WHERE u.id = upload_sessions.uploader_user_id AND u.status = 'deleted'
	)`
	uploadEPUBValidatedEvent = "upload.epub_validated"
	uploadNeedsValidation    = `status = 'uploaded' AND epub_title = '' AND purge_requested_at IS NULL`
	uploadCleanupBatchSize   = 64
)

// ErrUploadCapacity means the library has no remaining staging reservations.
var ErrUploadCapacity = errors.New("upload staging capacity reached")

// UploadOwner identifies an authenticated actor and the library of a private upload.
type UploadOwner struct {
	LibraryID int64
	UserID    int64
	SessionID int64
}

// UploadSessionRepository persists private upload sessions.
type UploadSessionRepository struct {
	db    *DB
	audit *AuditEventRepository
}

// NewUploadSessionRepository returns a repository for private staging.
func NewUploadSessionRepository(database *DB) *UploadSessionRepository {
	return &UploadSessionRepository{db: database, audit: NewAuditEventRepository(database)}
}

// Reserve fixes the expected bytes and digest before any storage is written.
// Retrying the same reservation returns the existing session.
func (r *UploadSessionRepository) Reserve(ctx context.Context, owner UploadOwner, session models.UploadSession) (*models.UploadSession, error) {
	return r.withTx(ctx, func(tx *sql.Tx) (*models.UploadSession, error) {
		if err := r.fenceAccountErasure(ctx, tx, owner.UserID); err != nil {
			return nil, err
		}
		if err := r.lockLibrary(ctx, tx, owner); err != nil {
			return nil, err
		}
		existing, err := r.get(ctx, tx, owner, session.ID)
		if err == nil {
			if existing.FileName != session.FileName || existing.SizeBytes != session.SizeBytes || existing.SHA256 != session.SHA256 {
				return nil, ErrDuplicate
			}
			return existing, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if err := r.checkCapacity(ctx, tx, owner.LibraryID, session.SizeBytes); err != nil {
			return nil, err
		}
		now := models.Now()
		query := r.db.Dialect().RewritePlaceholders(`
			INSERT INTO upload_sessions (id, library_id, uploader_user_id, file_name, size_bytes, sha256,
				storage_key, status, created_at, updated_at)
			SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE ` + uploadWriterExists + `
			RETURNING ` + uploadSessionColumns)
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
		inserted, err := scanUploadSession(tx.QueryRowContext(ctx, query, session.ID, owner.LibraryID, owner.UserID,
			session.FileName, session.SizeBytes, session.SHA256, session.StorageKey, models.UploadUploading, now, now, owner.UserID, owner.LibraryID))
		if err != nil {
			return nil, err
		}
		return inserted, r.record(ctx, tx, owner, session.ID, "upload.reserved", now)
	})
}

// Get returns a session only to its uploader with a current write grant.
func (r *UploadSessionRepository) Get(ctx context.Context, owner UploadOwner, id string) (*models.UploadSession, error) {
	return r.get(ctx, r.db.Reader(), owner, id)
}

// ListOwned returns the uploader's staging history for profile export.
func (r *UploadSessionRepository) ListOwned(ctx context.Context, userID int64) ([]models.UploadSession, error) {
	if err := requirePositiveUserID("upload session repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders("SELECT " + uploadSessionColumns + ` FROM upload_sessions
		WHERE uploader_user_id = ? AND purge_requested_at IS NULL
		ORDER BY library_id, id`)
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound user ID
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing private upload history: %w", err)
	}
	defer rows.Close()

	var sessions []models.UploadSession
	for rows.Next() {
		session, err := scanUploadSession(rows)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, *session)
	}
	return sessions, rows.Err()
}

// MarkUploaded records that the entire file has been stored and verified.
func (r *UploadSessionRepository) MarkUploaded(ctx context.Context, owner UploadOwner, id string) (*models.UploadSession, error) {
	return r.transition(ctx, owner, id, models.UploadUploaded, "upload.staged", `status = 'uploading'`)
}

// Reject stops an uploading or uploaded session and clears its EPUB suggestions.
func (r *UploadSessionRepository) Reject(ctx context.Context, owner UploadOwner, id string) (*models.UploadSession, error) {
	return r.transition(ctx, owner, id, models.UploadRejected, "upload.rejected", `status IN ('uploading', 'uploaded')`)
}

// MarkDiscarded releases the reservation after the private object is gone.
func (r *UploadSessionRepository) MarkDiscarded(ctx context.Context, owner UploadOwner, id string) error {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE upload_sessions SET discarded_at = COALESCE(discarded_at, ?)
		WHERE status = 'rejected' AND ` + uploadSessionScope + ` RETURNING id`)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	if err := r.db.Writer().QueryRowContext(ctx, query, models.Now(), owner.LibraryID, owner.UserID, id, owner.UserID, owner.LibraryID).Scan(&id); err != nil {
		return uploadSessionError(err)
	}
	return nil
}

// CleanupKeys returns a bounded page of undiscarded sessions. Even an
// uploaded session can have scratch left by an interrupted replay.
func (r *UploadSessionRepository) CleanupKeys(ctx context.Context, after string) ([]string, error) {
	return r.storageKeyPage(ctx, after, `
		SELECT storage_key FROM upload_sessions
		WHERE storage_key > ? AND discarded_at IS NULL
		ORDER BY storage_key LIMIT ?`)
}

// ValidationKeys returns a page of private completed transfers awaiting validation.
func (r *UploadSessionRepository) ValidationKeys(ctx context.Context, after string) ([]string, error) {
	return r.storageKeyPage(ctx, after, `SELECT storage_key FROM upload_sessions
		WHERE storage_key > ? AND status = 'uploaded' AND epub_title = '' AND purge_requested_at IS NULL
		ORDER BY storage_key LIMIT ?`)
}

func (r *UploadSessionRepository) storageKeyPage(ctx context.Context, after, statement string, filters ...any) ([]string, error) {
	query := r.db.Dialect().RewritePlaceholders(statement)
	args := append([]any{after}, filters...)
	args = append(args, uploadCleanupBatchSize)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing staged objects: %w", err)
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("reading staged object key: %w", err)
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// GetPendingValidation rechecks the upload and its write grant under the object's guard.
func (r *UploadSessionRepository) GetPendingValidation(ctx context.Context, key string) (*models.UploadSession, error) {
	query := r.db.Dialect().RewritePlaceholders("SELECT " + uploadSessionColumns + ` FROM upload_sessions
		WHERE storage_key = ? AND ` + uploadNeedsValidation + ` AND NOT ` + uploadCleanupRequired)
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound storage key
	return scanUploadSession(r.db.Reader().QueryRowContext(ctx, query, key))
}

// FinishValidation records the private result only while the session remains
// eligible. On a server with no scanner configured, a format-valid upload is
// marked with the explicit "unscanned" verdict in the same transaction — the
// scan worker never runs there, so the empty pending status would otherwise
// stall edition review forever. With a scanner configured the status stays
// empty and the scan worker owns the verdict.
func (r *UploadSessionRepository) FinishValidation(ctx context.Context, key string, metadata models.UploadEPUBMetadata, validationError models.UploadValidationError, scannerless bool) error {
	_, err := r.withTx(ctx, func(tx *sql.Tx) (*models.UploadSession, error) {
		status, event := models.UploadUploaded, uploadEPUBValidatedEvent
		switch validationError {
		case models.UploadInvalidEPUB:
			status, event = models.UploadRejected, "upload.epub_invalid"
		case models.UploadContentMismatch:
			status, event = models.UploadUploading, "upload.content_mismatch"
		}
		unscanned := scannerless && status == models.UploadUploaded && metadata.Title != ""
		now := models.Now()
		query := r.db.Dialect().RewritePlaceholders(`
			UPDATE upload_sessions SET status = ?, epub_title = ?, epub_creator = ?, validation_error = ?,
				scan_status = CASE WHEN ? THEN 'unscanned' ELSE scan_status END, updated_at = ?
			WHERE storage_key = ? AND ` + uploadNeedsValidation + ` AND NOT ` + uploadCleanupRequired + `
			RETURNING library_id, uploader_user_id, id`)
		var libraryID, uploaderID int64
		var id string
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
		err := tx.QueryRowContext(ctx, query, status, metadata.Title, metadata.Creator, validationError, unscanned, now, key).
			Scan(&libraryID, &uploaderID, &id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, uploadSessionError(err)
		}
		_, err = r.audit.RecordTx(ctx, tx, &models.AuditEvent{
			OccurredAt: now, LibraryID: &libraryID, TargetType: "upload_session", TargetID: id,
			EventType: event, Outcome: "success", TargetUserID: &uploaderID,
		})
		if err != nil {
			return nil, err
		}
		if unscanned {
			_, err = r.audit.RecordTx(ctx, tx, &models.AuditEvent{
				OccurredAt: now, LibraryID: &libraryID, TargetType: "upload_session", TargetID: id,
				EventType: "upload.scan_unscanned", Outcome: "success", TargetUserID: &uploaderID,
			})
		}
		return nil, err
	})
	return err
}

// ClaimCleanup rechecks eligibility and rejects the session before removal.
// The caller must hold the same object guard used for staging and discard.
func (r *UploadSessionRepository) ClaimCleanup(ctx context.Context, key string) (bool, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE upload_sessions
		SET updated_at = CASE WHEN status = 'rejected' THEN updated_at ELSE ? END,
		    status = 'rejected',
		    epub_title = '', epub_creator = '',
		    ` + clearUploadEditionReview + `,
		    scan_status = CASE WHEN scan_status = 'infected' AND NOT ` + uploadOwnerDeleted + ` THEN scan_status ELSE '' END,
		    validation_error = CASE WHEN ` + uploadOwnerDeleted + ` THEN '' ELSE validation_error END,
		    file_name = CASE WHEN ` + uploadOwnerDeleted + ` THEN '' ELSE file_name END,
		    sha256 = CASE WHEN ` + uploadOwnerDeleted + ` THEN '' ELSE sha256 END,
		    purge_requested_at = CASE WHEN ` + uploadOwnerDeleted + `
		                              THEN COALESCE(purge_requested_at, ?) ELSE purge_requested_at END
		WHERE storage_key = ? AND discarded_at IS NULL AND ` + uploadCleanupRequired + ` RETURNING storage_key`)
	now := models.Now()
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	err := r.db.Writer().QueryRowContext(ctx, query, now, now, key).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, uploadSessionError(err)
}

// FinishCleanup releases quota after removal and purges erased-user records.
func (r *UploadSessionRepository) FinishCleanup(ctx context.Context, key string) error {
	_, err := r.withTx(ctx, func(tx *sql.Tx) (*models.UploadSession, error) {
		update := r.db.Dialect().RewritePlaceholders(`
			UPDATE upload_sessions SET discarded_at = ?
			WHERE storage_key = ? AND status = 'rejected' AND discarded_at IS NULL`)
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
		if _, err := tx.ExecContext(ctx, update, models.Now(), key); err != nil {
			return nil, fmt.Errorf("releasing cleaned upload reservation: %w", err)
		}
		remove := r.db.Dialect().RewritePlaceholders(`
			DELETE FROM upload_sessions WHERE storage_key = ?
			AND purge_requested_at IS NOT NULL AND discarded_at IS NOT NULL`)
		//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
		if _, err := tx.ExecContext(ctx, remove, key); err != nil {
			return nil, fmt.Errorf("purging cleaned upload session: %w", err)
		}
		return nil, nil
	})
	return err
}

func (r *UploadSessionRepository) fenceAccountErasure(ctx context.Context, tx *sql.Tx, userID int64) error {
	if err := requirePositiveUserID("upload session repository", userID); err != nil {
		return err
	}
	if r.db.Dialect().Name() != dialect.NamePostgres {
		return nil
	}
	// An actual write makes an erasure with a stale serializable snapshot
	// retry so it sees the reservation. A read lock only makes erasure wait.
	query := r.db.Dialect().RewritePlaceholders(`
		UPDATE users SET status = status WHERE id = ? AND status = 'active' RETURNING id`)
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound user ID
	return uploadSessionError(tx.QueryRowContext(ctx, query, userID).Scan(&userID))
}

func (r *UploadSessionRepository) lockLibrary(ctx context.Context, tx *sql.Tx, owner UploadOwner) error {
	query := `SELECT id FROM libraries WHERE id = ? AND ` + uploadWriterExists
	// SQLite's writer transactions begin IMMEDIATE. On PostgreSQL, lock the
	// single library row so simultaneous reservations cannot exceed capacity.
	if r.db.Dialect().Name() == dialect.NamePostgres {
		query += " FOR NO KEY UPDATE"
	}
	query = r.db.Dialect().RewritePlaceholders(query)
	var libraryID int64
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	return uploadSessionError(tx.QueryRowContext(ctx, query, owner.LibraryID, owner.UserID, owner.LibraryID).Scan(&libraryID))
}

func (r *UploadSessionRepository) checkCapacity(ctx context.Context, tx *sql.Tx, libraryID, size int64) error {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT COUNT(*), COALESCE(SUM(size_bytes), 0)
		FROM upload_sessions WHERE library_id = ? AND discarded_at IS NULL`)
	var count, bytes int64
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	if err := tx.QueryRowContext(ctx, query, libraryID).Scan(&count, &bytes); err != nil {
		return fmt.Errorf("checking upload staging capacity: %w", err)
	}
	if count >= maxLibraryPendingUploads || size > maxLibraryPendingBytes-bytes {
		return ErrUploadCapacity
	}
	return nil
}

func (r *UploadSessionRepository) transition(ctx context.Context, owner UploadOwner, id string, status models.UploadStatus, event, from string) (*models.UploadSession, error) {
	return r.withTx(ctx, func(tx *sql.Tx) (*models.UploadSession, error) {
		now := models.Now()
		query := r.db.Dialect().RewritePlaceholders(`
			UPDATE upload_sessions SET status = ?, updated_at = ?, epub_title = '', epub_creator = '', validation_error = '', scan_status = '',
			    ` + clearUploadEditionReview + `
			WHERE ` + from + " AND " + uploadSessionScope + " RETURNING " + uploadSessionColumns)
		//#nosec G701 -- from is a fixed repository predicate and all record values are bound
		session, err := scanUploadSession(tx.QueryRowContext(ctx, query, status, now, owner.LibraryID, owner.UserID, id, owner.UserID, owner.LibraryID))
		if errors.Is(err, ErrNotFound) {
			existing, lookupErr := r.get(ctx, tx, owner, id)
			if lookupErr == nil && existing.Status != status {
				return nil, ErrDuplicate
			}
			return existing, lookupErr
		}
		if err != nil {
			return nil, err
		}
		return session, r.record(ctx, tx, owner, id, event, now)
	})
}

func (r *UploadSessionRepository) get(ctx context.Context, queryer auditEventQueryRower, owner UploadOwner, id string) (*models.UploadSession, error) {
	query := r.db.Dialect().RewritePlaceholders(`SELECT ` + uploadSessionColumns + ` FROM upload_sessions WHERE ` + uploadSessionScope)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	return scanUploadSession(queryer.QueryRowContext(ctx, query, owner.LibraryID, owner.UserID, id, owner.UserID, owner.LibraryID))
}

func scanUploadSession(row interface{ Scan(...any) error }) (*models.UploadSession, error) {
	var session models.UploadSession
	var metadata models.UploadEPUBMetadata
	var reviewBookID, reviewEditionID sql.NullInt64
	var reviewNewEdition int64
	if err := row.Scan(&session.ID, &session.LibraryID, &session.UploaderUserID, &session.FileName,
		&session.SizeBytes, &session.SHA256, &session.StorageKey, &session.Status,
		&session.CreatedAt, &session.UpdatedAt, &session.DiscardedAt,
		&metadata.Title, &metadata.Creator, &session.ValidationError, &session.ScanStatus,
		&reviewBookID, &reviewEditionID, &reviewNewEdition, &session.PublishedAt); err != nil {
		return nil, uploadSessionError(err)
	}
	if metadata.Title != "" {
		session.EPUBMetadata = &metadata
	}
	if session.PublishedAt != nil {
		session.Status = models.UploadPublished
	}
	if reviewBookID.Valid && reviewEditionID.Valid != (reviewNewEdition == 1) && uploadReadyForEditionReview(&session) {
		session.EditionReview = &models.UploadEditionReview{
			BookID: reviewBookID.Int64, EditionID: toInt64Ptr(reviewEditionID), NewEdition: reviewNewEdition == 1,
		}
	}
	return &session, nil
}

func purgeAccountUploadSessions(ctx context.Context, tx *sql.Tx, d dialect.Dialect, userID int64, now models.UnixTime) error {
	eraseAssetAttribution := d.RewritePlaceholders(`
		UPDATE storage_assets SET ` + eraseEPUBAttribution + `
		WHERE uploader_user_id = ?`)
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound user ID
	if _, err := tx.ExecContext(ctx, eraseAssetAttribution, userID); err != nil {
		return fmt.Errorf("erasing uploader attribution for EPUB assets: %w", err)
	}
	remove := d.RewritePlaceholders(`
		DELETE FROM upload_sessions WHERE uploader_user_id = ? AND discarded_at IS NOT NULL`)
	//#nosec G701 -- fixed, dialect-rewritten SQL with a bound user ID
	if _, err := tx.ExecContext(ctx, remove, userID); err != nil {
		return fmt.Errorf("purging discarded upload history: %w", err)
	}
	scrub := d.RewritePlaceholders(`
		UPDATE upload_sessions SET status = 'rejected', file_name = '', sha256 = '',
		                           epub_title = '', epub_creator = '', validation_error = '', scan_status = '',
		                           ` + clearUploadEditionReview + `,
		                           updated_at = ?, purge_requested_at = ?
		WHERE uploader_user_id = ? AND discarded_at IS NULL`)
	//#nosec G701 -- fixed, dialect-rewritten SQL with bound values
	if _, err := tx.ExecContext(ctx, scrub, now, now, userID); err != nil {
		return fmt.Errorf("queuing erased account uploads for cleanup: %w", err)
	}
	return nil
}

func uploadSessionError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("accessing upload session: %w", err)
	}
	return nil
}

func (r *UploadSessionRepository) withTx(ctx context.Context, fn func(*sql.Tx) (*models.UploadSession, error)) (*models.UploadSession, error) {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin upload transaction: %w", err)
	}
	defer tx.Rollback()

	session, err := fn(tx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit upload transaction: %w", err)
	}
	return session, nil
}

func (r *UploadSessionRepository) record(ctx context.Context, tx *sql.Tx, owner UploadOwner, id, event string, at models.UnixTime) error {
	var sessionID *int64
	if owner.SessionID > 0 {
		sessionID = &owner.SessionID
	}
	_, err := r.audit.RecordTx(ctx, tx, &models.AuditEvent{
		OccurredAt: at, ActorUserID: &owner.UserID, ActorSessionID: sessionID,
		LibraryID: &owner.LibraryID, TargetType: "upload_session", TargetID: id,
		EventType: event, Outcome: "success",
	})
	return err
}

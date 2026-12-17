package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ErrKOReaderDocumentNotFound reports a missing or ambiguous published copy.
var ErrKOReaderDocumentNotFound = errors.New("KOReader document does not identify an available EPUB")

// ErrKOReaderIndexPending reports an incomplete library alias index.
var ErrKOReaderIndexPending = errors.New("KOReader's library index is incomplete")

// ErrKOReaderUpdateConflict reports reuse of an explicit update key for new content.
var ErrKOReaderUpdateConflict = errors.New("KOReader update key already identifies a different position")

// ErrKOReaderUpdateLimit reports that a reader's recent update budget is exhausted.
var ErrKOReaderUpdateLimit = errors.New("KOReader progress update limit reached")

const (
	maxKOReaderUpdatesPerDay = 2000
	// The stock KOReader client discards its queued updates after 28 days.
	koReaderReceiptRetention = 35 * 24 * time.Hour
)

// RegisterKOReaderDocument associates a digest obtained from an authorized
// acquisition with its asset. The digest is an alias, never a storage key.
func (r *OPDSRepository) RegisterKOReaderDocument(ctx context.Context, access OPDSAccess, assetID, sha256, document string) error {
	query := r.db.Dialect().RewritePlaceholders(opdsAuthorizedLibrary + `
		INSERT INTO koreader_documents (library_id, document, asset_id)
		SELECT l.id, ?, a.id FROM authorized_library l
		JOIN storage_assets a ON a.id = ? AND a.library_id = l.id
		WHERE a.published_at IS NOT NULL AND a.sha256 = ? ` + r.db.Dialect().OnConflictDoNothing(" (asset_id)"))
	_, err := withDurablePublicationTx(ctx, r.db, "register KOReader document", func(tx *sql.Tx) (int64, error) {
		//#nosec G701 -- fixed SQL with bound credential, library, asset and digest
		_, err := tx.ExecContext(ctx, query, access.CredentialID, access.UserID, access.LibraryID, document, assetID, sha256)
		return 0, err
	})
	return err
}

// GetKOReaderPosition resolves the user's progress on a visible, unambiguous copy.
func (r *OPDSRepository) GetKOReaderPosition(ctx context.Context, access OPDSAccess, document string) (models.KOReaderPosition, error) {
	_, _, pos, err := r.resolveKOReaderDocument(ctx, r.db.Reader(), access, document)
	return pos, err
}

func (r *OPDSRepository) resolveKOReaderDocument(ctx context.Context, reader editionQueryer, access OPDSAccess, document string) (string, int64, models.KOReaderPosition, error) {
	query := r.db.Dialect().RewritePlaceholders(`WITH authorized AS (
		SELECT l.id, u.id AS user_id FROM opds_credentials c
		JOIN libraries l ON l.id = c.library_id
		JOIN users u ON u.id = c.user_id
		WHERE c.id = ? AND c.user_id = ? AND l.id = ? AND c.koreader_key_hash IS NOT NULL AND ` + opdsLibraryGrant + `
	), indexed AS (
		SELECT x.id, x.user_id, NOT EXISTS (SELECT 1 FROM storage_assets
			WHERE library_id = x.id AND ` + unindexedPublishedEPUB + `) AS complete
		FROM authorized x
	), candidate AS (
		SELECT d.library_id, MIN(d.asset_id) AS asset_id FROM koreader_documents d
		JOIN indexed x ON x.id = d.library_id AND x.complete
		WHERE d.document = ?
		GROUP BY d.library_id HAVING COUNT(*) = 1
	)
	SELECT COALESCE(a.id, ''), COALESCE(b.id, 0), COALESCE(p.locator, ''),
		COALESCE(p.percentage, 0), COALESCE(p.device, ''), COALESCE(p.device_id, ''), p.updated_at, x.complete
	FROM indexed x
	LEFT JOIN candidate d ON d.library_id = x.id
	LEFT JOIN storage_assets a ON a.id = d.asset_id AND a.library_id = x.id
		AND a.published_at IS NOT NULL AND a.scan_status = 'clean'
	LEFT JOIN editions e ON e.id = a.edition_id AND e.is_physical = 0 AND e.format = 'epub'
	LEFT JOIN books b ON b.id = e.book_id AND b.library_id = x.id
	LEFT JOIN koreader_positions p ON p.asset_id = a.id AND p.user_id = x.user_id`)
	var assetID string
	var bookID int64
	var updated sql.NullInt64
	var complete bool
	var pos models.KOReaderPosition
	//#nosec G701 -- fixed SQL with bound grant and digest data
	err := reader.QueryRowContext(ctx, query, access.CredentialID, access.UserID, access.LibraryID, document).
		Scan(&assetID, &bookID, &pos.Locator, &pos.Percentage, &pos.Device, &pos.DeviceID, &updated, &complete)
	if err != nil {
		return "", 0, models.KOReaderPosition{}, opdsRowError("resolving KOReader document", err)
	}
	if !complete {
		return "", 0, models.KOReaderPosition{}, ErrKOReaderIndexPending
	}
	if bookID == 0 {
		return "", 0, models.KOReaderPosition{}, ErrKOReaderDocumentNotFound
	}
	if updated.Valid {
		pos.UpdatedAt = models.FromUnixMilli(updated.Int64)
	}
	return assetID, bookID, pos, nil
}

// SaveKOReaderPosition atomically confirms an update receipt and stores the
// version-specific locator. A replay returns its original timestamp.
func (r *OPDSRepository) SaveKOReaderPosition(ctx context.Context, access OPDSAccess, document, updateKey, payloadHash string, pos models.KOReaderPosition) (models.UnixTime, error) {
	writer, release, err := r.lockKOReaderWriter(ctx, access.UserID)
	if err != nil {
		return models.UnixTime{}, err
	}
	defer release()
	return withSerializableTx(ctx, writer, "save KOReader progress", func(tx *sql.Tx) (models.UnixTime, error) {
		assetID, bookID, _, err := r.resolveKOReaderDocument(ctx, tx, access, document)
		if err != nil {
			return models.UnixTime{}, err
		}
		now := models.Now()
		timestamp, inserted, err := r.recordKOReaderReceipt(ctx, tx, access.UserID, assetID, updateKey, payloadHash, now)
		if err != nil || !inserted {
			return timestamp, err
		}
		if err := r.enforceKOReaderUpdateBudget(ctx, tx, access.UserID, now); err != nil {
			return models.UnixTime{}, err
		}
		query := r.db.Dialect().RewritePlaceholders(`
			INSERT INTO koreader_positions (user_id, asset_id, locator, percentage, device, device_id, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?) ` + r.db.Dialect().OnConflictDoUpdate(" (user_id, asset_id)", `
			locator = excluded.locator, percentage = excluded.percentage, device = excluded.device,
			device_id = excluded.device_id, updated_at = excluded.updated_at`))
		//#nosec G701 -- fixed SQL with bound position and user data
		if _, err := tx.ExecContext(ctx, query, access.UserID, assetID, pos.Locator, pos.Percentage, pos.Device, pos.DeviceID, now); err != nil {
			return models.UnixTime{}, fmt.Errorf("storing KOReader position: %w", err)
		}
		status := r.db.Dialect().RewritePlaceholders(`INSERT INTO reading_status (book_id, user_id, status, started_at, updated_at)
			VALUES (?, ?, 'reading', ?, ?) ` + r.db.Dialect().OnConflictDoNothing(" (user_id, book_id)"))
		//#nosec G701 -- fixed SQL with bound book and reader data
		if _, err := tx.ExecContext(ctx, status, bookID, access.UserID, now, now); err != nil {
			return models.UnixTime{}, fmt.Errorf("starting work-level reading status: %w", err)
		}
		return timestamp, nil
	})
}

// ExportKOReaderPositions reads the user's own saved positions, including
// positions on retired EPUB versions that the device protocol no longer serves.
func (r *ReadingStatusRepository) ExportKOReaderPositions(ctx context.Context, userID int64) ([]models.KOReaderPositionExport, error) {
	if err := requirePositiveUserID("export KOReader positions", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT p.asset_id, d.library_id, p.locator, p.percentage, p.device, p.device_id, p.updated_at
		FROM koreader_positions p JOIN koreader_documents d ON d.asset_id = p.asset_id
		WHERE p.user_id = ? ORDER BY p.updated_at DESC, p.asset_id`)
	//#nosec G701 -- fixed SQL with a bound owner ID
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("querying owned KOReader positions: %w", err)
	}
	defer rows.Close()
	positions := []models.KOReaderPositionExport{}
	for rows.Next() {
		var position models.KOReaderPositionExport
		if err := rows.Scan(&position.AssetID, &position.LibraryID, &position.Locator, &position.Percentage,
			&position.Device, &position.DeviceID, &position.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning an owned KOReader position: %w", err)
		}
		positions = append(positions, position)
	}
	return positions, rows.Err()
}

func (r *OPDSRepository) recordKOReaderReceipt(ctx context.Context, tx *sql.Tx, userID int64, assetID, key, hash string, now models.UnixTime) (models.UnixTime, bool, error) {
	if err := requirePositiveUserID("record KOReader receipt", userID); err != nil {
		return models.UnixTime{}, false, err
	}
	create := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO koreader_receipts (user_id, asset_id, update_key, payload_hash, updated_at)
		VALUES (?, ?, ?, ?, ?) ` + r.db.Dialect().OnConflictDoNothing(" (user_id, asset_id, update_key)") + ` RETURNING updated_at`)
	var time models.UnixTime
	//#nosec G701 -- fixed SQL with bound receipt time and keys
	err := tx.QueryRowContext(ctx, create, userID, assetID, key, hash, now).Scan(&time)
	if !errors.Is(err, sql.ErrNoRows) {
		if err != nil {
			return time, false, fmt.Errorf("creating KOReader progress receipt: %w", err)
		}
		return time, true, nil
	}
	read := r.db.Dialect().RewritePlaceholders(`
		SELECT payload_hash, updated_at FROM koreader_receipts WHERE user_id = ? AND asset_id = ? AND update_key = ?`)
	var previous string
	//#nosec G701 -- fixed SQL with bound receipt keys
	if err := tx.QueryRowContext(ctx, read, userID, assetID, key).Scan(&previous, &time); err != nil {
		return time, false, fmt.Errorf("reading KOReader progress receipt: %w", err)
	}
	if hash != previous {
		return time, false, ErrKOReaderUpdateConflict
	}
	return time, false, nil
}

func (r *OPDSRepository) enforceKOReaderUpdateBudget(ctx context.Context, tx *sql.Tx, userID int64, now models.UnixTime) error {
	if err := requirePositiveUserID("check KOReader update budget", userID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM koreader_receipts WHERE user_id = ? AND updated_at > ?`)
	var recent int
	//#nosec G701 -- fixed SQL with bound reader and start time
	if err := tx.QueryRowContext(ctx, query, userID, now.Time.Add(-24*time.Hour).UnixMilli()).Scan(&recent); err != nil {
		return fmt.Errorf("checking KOReader update budget: %w", err)
	}
	if recent > maxKOReaderUpdatesPerDay {
		return ErrKOReaderUpdateLimit
	}
	return nil
}

// PruneKOReaderReceipts removes old retry identities without changing positions.
func (r *OPDSRepository) PruneKOReaderReceipts(ctx context.Context, now models.UnixTime) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`DELETE FROM koreader_receipts WHERE updated_at < ?`)
	//#nosec G701 -- fixed SQL with a bound retention cutoff
	result, err := r.db.Writer().ExecContext(ctx, query, now.Time.Add(-koReaderReceiptRetention).UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("pruning expired KOReader receipts: %w", err)
	}
	return result.RowsAffected()
}

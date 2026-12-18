package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// nullableString converts an optional Go string to sql.NullString for
// nullable TEXT columns.
func nullableString(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}

// ReadingProgressRepository provides database operations for per-user
// reading progress positions.
type ReadingProgressRepository struct {
	db *DB
}

// NewReadingProgressRepository returns a ReadingProgressRepository backed by the given DB.
func NewReadingProgressRepository(db *DB) *ReadingProgressRepository {
	return &ReadingProgressRepository{db: db}
}

// Upsert inserts or updates the reading progress for a book scoped to the
// given user, and — mirroring the KOReader device protocol — records a
// work-level "reading" status for the book when the user has none yet, in
// the same transaction. An existing status is never overwritten: progress
// updates only start the status, they do not move it.
func (r *ReadingProgressRepository) Upsert(ctx context.Context, userID int64, progress *models.ReadingProgress) error {
	if err := requirePositiveUserID("reading progress repository", userID); err != nil {
		return err
	}
	progress.UpdatedAt = models.Now()

	writer := r.db.Writer()
	_, err := withSerializableTx(ctx, writer, "save reading progress", func(tx *sql.Tx) (struct{}, error) {
		query := r.db.Dialect().RewritePlaceholders(
			`INSERT INTO reading_progress (book_id, user_id, asset_id, locator, percentage, device, device_id, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			` + r.db.Dialect().OnConflictDoUpdate(" (user_id, book_id)", `
				asset_id = excluded.asset_id,
				locator = excluded.locator,
				percentage = excluded.percentage,
				device = excluded.device,
				device_id = excluded.device_id,
				updated_at = excluded.updated_at`))
		//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and reading progress fields are still bound as parameters
		if _, err := tx.ExecContext(ctx, query,
			progress.BookID,
			userID,
			nullableString(progress.AssetID),
			nullableString(progress.Locator),
			progress.Percentage,
			progress.Device,
			progress.DeviceID,
			progress.UpdatedAt,
		); err != nil {
			return struct{}{}, fmt.Errorf("upserting reading progress: %w", err)
		}

		status := r.db.Dialect().RewritePlaceholders(ensureReadingStatusSQL + r.db.Dialect().OnConflictDoNothing(" (user_id, book_id)"))
		//#nosec G701 -- fixed SQL with bound book and reader data
		if _, err := tx.ExecContext(ctx, status, progress.BookID, userID, progress.UpdatedAt, progress.UpdatedAt); err != nil {
			return struct{}{}, fmt.Errorf("starting work-level reading status: %w", err)
		}
		return struct{}{}, nil
	})
	return err
}

// GetByBookID retrieves the reading progress for the given user by book ID.
func (r *ReadingProgressRepository) GetByBookID(ctx context.Context, userID, bookID int64) (*models.ReadingProgress, error) {
	if err := requirePositiveUserID("reading progress repository", userID); err != nil {
		return nil, err
	}
	var progress models.ReadingProgress
	var assetID, locator sql.NullString

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, asset_id, locator, percentage, device, device_id, updated_at
		FROM reading_progress WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, userID, bookID).Scan(
		&progress.ID, &progress.BookID, &assetID, &locator, &progress.Percentage,
		&progress.Device, &progress.DeviceID, &progress.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning reading progress: %w", err)
	}

	if assetID.Valid {
		progress.AssetID = &assetID.String
	}
	if locator.Valid {
		progress.Locator = &locator.String
	}
	return &progress, nil
}

// Delete removes the reading progress for the given user by book ID.
func (r *ReadingProgressRepository) Delete(ctx context.Context, userID, bookID int64) error {
	if err := requirePositiveUserID("reading progress repository", userID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders(
		"DELETE FROM reading_progress WHERE user_id = ? AND book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, userID, bookID)
	if err != nil {
		return fmt.Errorf("deleting reading progress: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("reading progress for book %d: %w", bookID, ErrNotFound)
	}
	return nil
}

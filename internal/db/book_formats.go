package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// BookFormatRepository provides database operations for book_formats rows.
//
// The Calibre sync service owns these rows: each sync replaces the full
// per-book format set so the table always reflects Calibre's current view.
// Callers outside the sync path should only ListByBook — mutating formats
// from elsewhere would be overwritten on the next sync.
type BookFormatRepository struct {
	db *DB
}

// NewBookFormatRepository returns a BookFormatRepository backed by the given DB.
func NewBookFormatRepository(db *DB) *BookFormatRepository {
	return &BookFormatRepository{db: db}
}

// Replace atomically replaces the full set of format rows for a book.
//
// The delete + per-format insert run inside a single transaction so a book
// can never be left with a partial format set; a panicking driver or a
// ctx-cancel between statements leaves the old rows in place. Duplicate
// formats in the input (same book_id + format) collide on the uniqueness
// index and cause the tx to roll back — callers should dedupe upstream
// (the sync service does this via map iteration).
//
// SizeBytes writes the caller's int64 verbatim — including 0 — instead of
// translating 0 to SQL NULL. The read path scans NULL into 0 via
// sql.NullInt64, so a "store NULL for 0" write would round-trip as 0
// anyway; the contract is simply "0 means size unknown or zero". See the
// BookFormat model doc for the shared invariant.
func (r *BookFormatRepository) Replace(ctx context.Context, bookID int64, formats []models.BookFormat) error {
	tx, err := r.db.Writer().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning book_formats tx for book %d: %w", bookID, err)
	}
	// Best-effort rollback on any error path; swallowed if commit already ran.
	defer func() {
		_ = tx.Rollback()
	}()

	deleteQuery := r.db.Dialect().RewritePlaceholders(`DELETE FROM book_formats WHERE book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	if _, err := tx.ExecContext(ctx, deleteQuery, bookID); err != nil {
		return fmt.Errorf("deleting existing formats for book %d: %w", bookID, err)
	}

	insertQuery := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO book_formats (book_id, format, relative_path, size_bytes)
		 VALUES (?, ?, ?, ?)`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book format fields are still bound as parameters
	stmt, err := tx.PrepareContext(ctx, insertQuery)
	if err != nil {
		return fmt.Errorf("preparing book_formats insert for book %d: %w", bookID, err)
	}
	defer stmt.Close()

	for i := range formats {
		f := &formats[i]
		if _, err := stmt.ExecContext(ctx,
			bookID,
			f.Format,
			nullString(f.RelativePath),
			f.SizeBytes,
		); err != nil {
			return fmt.Errorf("inserting format %q for book %d: %w", f.Format, bookID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing book_formats tx for book %d: %w", bookID, err)
	}
	return nil
}

// ListByBook returns the formats for a book, sorted alphabetically by
// format name so responses are stable across calls.
func (r *BookFormatRepository) ListByBook(ctx context.Context, bookID int64) ([]models.BookFormat, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, format, relative_path, size_bytes, created_at
		 FROM book_formats
		 WHERE book_id = ?
		 ORDER BY format ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing formats for book %d: %w", bookID, err)
	}
	defer rows.Close()

	var out []models.BookFormat
	for rows.Next() {
		var bf models.BookFormat
		var relPath sql.NullString
		var size sql.NullInt64
		if err := rows.Scan(&bf.ID, &bf.BookID, &bf.Format, &relPath, &size, &bf.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning book_formats row: %w", err)
		}
		bf.RelativePath = relPath.String
		if size.Valid {
			bf.SizeBytes = size.Int64
		}
		out = append(out, bf)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating book_formats rows: %w", err)
	}
	return out, nil
}

// GetByBookAndFormat returns the matching format row or ErrNotFound.
// Used by the download endpoint to resolve relative_path for an on-disk
// file stream.
func (r *BookFormatRepository) GetByBookAndFormat(ctx context.Context, bookID int64, format string) (*models.BookFormat, error) {
	var bf models.BookFormat
	var relPath sql.NullString
	var size sql.NullInt64
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, format, relative_path, size_bytes, created_at
		 FROM book_formats
		 WHERE book_id = ? AND format = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id and format are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, bookID, format).Scan(&bf.ID, &bf.BookID, &bf.Format, &relPath, &size, &bf.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("getting format %q for book %d: %w", format, bookID, err)
	}
	bf.RelativePath = relPath.String
	if size.Valid {
		bf.SizeBytes = size.Int64
	}
	return &bf, nil
}

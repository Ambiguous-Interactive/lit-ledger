package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ReadingHistoryEntry combines a reader's activity with visible catalog fields.
type ReadingHistoryEntry struct {
	Title      string
	Author     string
	ISBNs      []string
	Rating     int
	Review     string
	Status     string
	StartedAt  models.UnixTime
	FinishedAt models.UnixTime
	UpdatedAt  models.UnixTime
}

// ExportHistory returns active library records with a reading status owned by
// the given user. Access and all activity are read in the same snapshot.
func (r *ReadingStatusRepository) ExportHistory(ctx context.Context, userID int64) ([]ReadingHistoryEntry, error) {
	if err := requirePositiveUserID("export reading history", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT rs.id, b.title, COALESCE((
			SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
			WHERE ba.book_id = b.id AND ba.role = 'author'
			ORDER BY a.id LIMIT 1
		), ''), i.value, COALESCE(r.rating, 0), COALESCE(v.review_text, ''),
			rs.status, rs.started_at, rs.finished_at, rs.updated_at
		FROM reading_status rs
		JOIN users u ON u.id = rs.user_id AND u.status = 'active'
		JOIN books b ON b.id = rs.book_id
		LEFT JOIN user_ratings r ON r.book_id = b.id AND r.user_id = rs.user_id
		LEFT JOIN user_reviews v ON v.book_id = b.id AND v.user_id = rs.user_id
		LEFT JOIN identifiers i ON i.book_id = b.id AND i.type IN ('isbn10', 'isbn13')
		WHERE rs.user_id = ? AND (EXISTS (SELECT 1 FROM instance_admins WHERE user_id = rs.user_id)
			OR ` + bookVisibleToUserCondition("b.library_id") + `)
		ORDER BY rs.updated_at DESC, rs.id DESC, i.id`)
	args := appendBookVisibleToUserArgs([]any{userID}, userID)
	//#nosec G701 -- fixed SQL with the caller's user ID and allowed roles bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing reading history: %w", err)
	}
	defer rows.Close()

	var history []ReadingHistoryEntry
	// The query keeps a status and all its identifier rows together.
	var previousID int64
	for rows.Next() {
		var id int64
		var item ReadingHistoryEntry
		var isbn sql.NullString
		if err := rows.Scan(&id, &item.Title, &item.Author, &isbn, &item.Rating, &item.Review,
			&item.Status, &item.StartedAt, &item.FinishedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning reading history row: %w", err)
		}
		if len(history) == 0 || id != previousID {
			history = append(history, item)
			previousID = id
		}
		if isbn.Valid {
			entry := &history[len(history)-1]
			entry.ISBNs = append(entry.ISBNs, isbn.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating reading history rows: %w", err)
	}
	return history, nil
}

package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// RecommendationRepository provides CRUD operations for book recommendations.
type RecommendationRepository struct {
	db *DB
}

// NewRecommendationRepository creates a new RecommendationRepository.
func NewRecommendationRepository(db *DB) *RecommendationRepository {
	return &RecommendationRepository{db: db}
}

// Create inserts a new recommendation.
func (r *RecommendationRepository) Create(ctx context.Context, rec *models.Recommendation) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO recommendations (book_id, title, author, reason, confidence, source, generated_at, dismissed)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; recommendation fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		rec.BookID,
		rec.Title,
		nullString(rec.Author),
		nullString(rec.Reason),
		rec.Confidence,
		rec.Source,
		rec.GeneratedAt.Time.UnixMilli(),
		boolToInt(rec.Dismissed),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting recommendation: %w", err)
	}

	rec.ID = id
	return id, nil
}

// GetByID returns a single recommendation by ID.
func (r *RecommendationRepository) GetByID(ctx context.Context, id int64) (*models.Recommendation, error) {
	var rec models.Recommendation
	var author, reason sql.NullString
	var generatedAt int64
	var dismissed int

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, title, author, reason, confidence, source, generated_at, dismissed
		FROM recommendations WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
		&rec.ID, &rec.BookID, &rec.Title, &author, &reason,
		&rec.Confidence, &rec.Source, &generatedAt, &dismissed,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning recommendation: %w", err)
	}

	rec.Author = author.String
	rec.Reason = reason.String
	rec.GeneratedAt = models.FromUnixMilli(generatedAt)
	rec.Dismissed = dismissed != 0
	return &rec, nil
}

// ListByBookID returns all non-dismissed recommendations for a book.
func (r *RecommendationRepository) ListByBookID(ctx context.Context, bookID int64, includeDismissed bool) ([]models.Recommendation, error) {
	query := `SELECT id, book_id, title, author, reason, confidence, source, generated_at, dismissed
		FROM recommendations WHERE book_id = ?`
	if !includeDismissed {
		query += " AND dismissed = 0"
	}
	query += " ORDER BY confidence DESC LIMIT 100"

	query = r.db.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing recommendations: %w", err)
	}
	defer rows.Close()

	var recs []models.Recommendation
	for rows.Next() {
		var rec models.Recommendation
		var author, reason sql.NullString
		var generatedAt int64
		var dismissed int

		if err := rows.Scan(
			&rec.ID, &rec.BookID, &rec.Title, &author, &reason,
			&rec.Confidence, &rec.Source, &generatedAt, &dismissed,
		); err != nil {
			return nil, fmt.Errorf("scanning recommendation row: %w", err)
		}

		rec.Author = author.String
		rec.Reason = reason.String
		rec.GeneratedAt = models.FromUnixMilli(generatedAt)
		rec.Dismissed = dismissed != 0
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating recommendation rows: %w", err)
	}
	return recs, nil
}

// ListRecent returns the most recent recommendations across all books.
// When source is a non-empty string the result is filtered to rows whose
// `source` column matches exactly; passing an empty string returns every
// engine's contributions. This lets the frontend engine switcher surface
// a meaningful per-engine history while preserving cross-engine default.
func (r *RecommendationRepository) ListRecent(ctx context.Context, limit, offset int, source string) ([]models.Recommendation, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	countQuery := `SELECT COUNT(*) FROM recommendations WHERE dismissed = 0`
	listQuery := `SELECT id, book_id, title, author, reason, confidence, source, generated_at, dismissed
		FROM recommendations
		WHERE dismissed = 0`
	countArgs := []any{}
	listArgs := []any{}
	if source != "" {
		countQuery += ` AND source = ?`
		listQuery += ` AND source = ?`
		countArgs = append(countArgs, source)
		listArgs = append(listArgs, source)
	}
	listQuery += ` ORDER BY generated_at DESC LIMIT ? OFFSET ?`
	listArgs = append(listArgs, limit, offset)

	countQuery = r.db.Dialect().RewritePlaceholders(countQuery)
	listQuery = r.db.Dialect().RewritePlaceholders(listQuery)

	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; optional source filter is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting recent recommendations (limit=%d offset=%d source=%q): %w", limit, offset, source, err)
	}

	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination and optional source filter are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing recent recommendations (limit=%d offset=%d source=%q): %w", limit, offset, source, err)
	}
	defer rows.Close()

	var recs []models.Recommendation
	for rows.Next() {
		var rec models.Recommendation
		var author, reason sql.NullString
		var generatedAt int64
		var dismissed int

		if err := rows.Scan(
			&rec.ID, &rec.BookID, &rec.Title, &author, &reason,
			&rec.Confidence, &rec.Source, &generatedAt, &dismissed,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning recent recommendation row: %w", err)
		}

		rec.Author = author.String
		rec.Reason = reason.String
		rec.GeneratedAt = models.FromUnixMilli(generatedAt)
		rec.Dismissed = dismissed != 0
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating recent recommendation rows: %w", err)
	}
	return recs, total, nil
}

// Dismiss marks a recommendation as dismissed.
func (r *RecommendationRepository) Dismiss(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("UPDATE recommendations SET dismissed = 1 WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("dismissing recommendation: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("recommendation %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteByBookID removes all recommendations for a book.
func (r *RecommendationRepository) DeleteByBookID(ctx context.Context, bookID int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM recommendations WHERE book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	_, err := r.db.Writer().ExecContext(ctx, query, bookID)
	if err != nil {
		return fmt.Errorf("deleting recommendations for book %d: %w", bookID, err)
	}
	return nil
}

// DeleteByBookIDAndSource removes recommendations for a book from a specific source.
func (r *RecommendationRepository) DeleteByBookIDAndSource(ctx context.Context, bookID int64, source string) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM recommendations WHERE book_id = ? AND source = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id and source are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx, query, bookID, source)
	if err != nil {
		return fmt.Errorf("deleting %s recommendations for book %d: %w", source, bookID, err)
	}
	return nil
}

// boolToInt converts a bool to 0/1 for shared boolean-shaped INTEGER/BIGINT
// columns (recommendations.dismissed, notifications.is_read,
// user_content.contains_spoilers). SQLite stores these as INTEGER and
// Postgres stores them as BIGINT; both dialects accept integer literals, so
// the shared 0/1 idiom is portable.
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

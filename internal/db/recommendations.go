package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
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
//
// Recommendations are global broadcast rows. Per-user dismissal state lives in
// the recommendation_dismissals join table, not on the recommendation row. The
// dismissed column is still written (at its zero/default value) for old-binary
// rolling-deploy compatibility, but it is vestigial for new reads — the per-user
// read paths derive Dismissed via a LEFT JOIN and ignore the global column.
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

// GetByID returns a single recommendation by ID with the Dismissed flag computed
// for the given user via a LEFT JOIN on recommendation_dismissals. The global
// dismissed column is ignored for this per-user read.
func (r *RecommendationRepository) GetByID(ctx context.Context, userID, id int64) (*models.Recommendation, error) {
	if err := requirePositiveUserID("RecommendationRepository.GetByID", userID); err != nil {
		return nil, err
	}

	var rec models.Recommendation
	var author, reason sql.NullString
	var generatedAt int64
	var dismissedState sql.NullInt64

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT r.id, r.book_id, r.title, r.author, r.reason, r.confidence, r.source, r.generated_at, rd.user_id
		FROM recommendations r
		LEFT JOIN recommendation_dismissals rd
			ON rd.recommendation_id = r.id AND rd.user_id = ?
		WHERE r.id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, userID, id).Scan(
		&rec.ID, &rec.BookID, &rec.Title, &author, &reason,
		&rec.Confidence, &rec.Source, &generatedAt, &dismissedState,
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
	rec.Dismissed = dismissedState.Valid
	return &rec, nil
}

// GetByIDVisibleToUser returns a recommendation only when its source book is in
// a library where the user has an active membership.
func (r *RecommendationRepository) GetByIDVisibleToUser(ctx context.Context, userID, id int64) (*models.Recommendation, error) {
	if err := requirePositiveUserID("RecommendationRepository.GetByIDVisibleToUser", userID); err != nil {
		return nil, err
	}

	var rec models.Recommendation
	var author, reason sql.NullString
	var generatedAt int64
	var dismissedState sql.NullInt64

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT r.id, r.book_id, r.title, r.author, r.reason, r.confidence, r.source, r.generated_at, rd.user_id
		FROM recommendations r
		JOIN books b ON b.id = r.book_id
		LEFT JOIN recommendation_dismissals rd
			ON rd.recommendation_id = r.id AND rd.user_id = ?
		WHERE r.id = ? AND ` + bookVisibleToUserCondition("b.library_id"))
	args := appendBookVisibleToUserArgs([]any{userID, id}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, args...).Scan(
		&rec.ID, &rec.BookID, &rec.Title, &author, &reason,
		&rec.Confidence, &rec.Source, &generatedAt, &dismissedState,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning visible recommendation: %w", err)
	}

	rec.Author = author.String
	rec.Reason = reason.String
	rec.GeneratedAt = models.FromUnixMilli(generatedAt)
	rec.Dismissed = dismissedState.Valid
	return &rec, nil
}

// ListByBookID returns recommendations for a book with the Dismissed flag
// computed per user via a LEFT JOIN on recommendation_dismissals. When
// includeDismissed is false, rows dismissed by THIS user are excluded.
func (r *RecommendationRepository) ListByBookID(ctx context.Context, userID, bookID int64, includeDismissed bool) ([]models.Recommendation, error) {
	if err := requirePositiveUserID("RecommendationRepository.ListByBookID", userID); err != nil {
		return nil, err
	}

	query := `SELECT r.id, r.book_id, r.title, r.author, r.reason, r.confidence, r.source, r.generated_at, rd.user_id
		FROM recommendations r
		LEFT JOIN recommendation_dismissals rd
			ON rd.recommendation_id = r.id AND rd.user_id = ?
		WHERE r.book_id = ?`
	if !includeDismissed {
		query += " AND rd.user_id IS NULL"
	}
	query += " ORDER BY r.confidence DESC, r.id DESC LIMIT 100"

	query = r.db.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, userID, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing recommendations: %w", err)
	}
	defer rows.Close()

	var recs []models.Recommendation
	for rows.Next() {
		var rec models.Recommendation
		var author, reason sql.NullString
		var generatedAt int64
		var dismissedState sql.NullInt64

		if err := rows.Scan(
			&rec.ID, &rec.BookID, &rec.Title, &author, &reason,
			&rec.Confidence, &rec.Source, &generatedAt, &dismissedState,
		); err != nil {
			return nil, fmt.Errorf("scanning recommendation row: %w", err)
		}

		rec.Author = author.String
		rec.Reason = reason.String
		rec.GeneratedAt = models.FromUnixMilli(generatedAt)
		rec.Dismissed = dismissedState.Valid
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating recommendation rows: %w", err)
	}
	return recs, nil
}

// ListRecent returns the most recent recommendations across all books that the
// given user has not dismissed, with the Dismissed flag computed per user (it is
// always false in this result because dismissed rows are excluded, but the field
// is populated from the join for forward-compatibility).
// When source is a non-empty string the result is filtered to rows whose
// `source` column matches exactly; passing an empty string returns every
// engine's contributions. This lets the frontend engine switcher surface
// a meaningful per-engine history while preserving cross-engine default.
func (r *RecommendationRepository) ListRecent(ctx context.Context, userID int64, limit, offset int, source string) ([]models.Recommendation, int, error) {
	if err := requirePositiveUserID("RecommendationRepository.ListRecent", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := `SELECT COUNT(*)
		FROM recommendations r
		LEFT JOIN recommendation_dismissals rd
			ON rd.recommendation_id = r.id AND rd.user_id = ?
		WHERE rd.user_id IS NULL`
	listQuery := `SELECT r.id, r.book_id, r.title, r.author, r.reason, r.confidence, r.source, r.generated_at, rd.user_id
		FROM recommendations r
		LEFT JOIN recommendation_dismissals rd
			ON rd.recommendation_id = r.id AND rd.user_id = ?
		WHERE rd.user_id IS NULL`
	countArgs := []any{userID}
	listArgs := []any{userID}
	if source != "" {
		countQuery += ` AND r.source = ?`
		listQuery += ` AND r.source = ?`
		countArgs = append(countArgs, source)
		listArgs = append(listArgs, source)
	}
	listQuery += ` ORDER BY r.generated_at DESC, r.id DESC LIMIT ? OFFSET ?`
	listArgs = append(listArgs, limit, offset)

	countQuery = r.db.Dialect().RewritePlaceholders(countQuery)
	listQuery = r.db.Dialect().RewritePlaceholders(listQuery)

	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and optional source filter are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting recent recommendations (userID=%d limit=%d offset=%d source=%q): %w", userID, limit, offset, source, err)
	}

	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination, user id and optional source filter are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing recent recommendations (userID=%d limit=%d offset=%d source=%q): %w", userID, limit, offset, source, err)
	}
	defer rows.Close()

	var recs []models.Recommendation
	for rows.Next() {
		var rec models.Recommendation
		var author, reason sql.NullString
		var generatedAt int64
		var dismissedState sql.NullInt64

		if err := rows.Scan(
			&rec.ID, &rec.BookID, &rec.Title, &author, &reason,
			&rec.Confidence, &rec.Source, &generatedAt, &dismissedState,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning recent recommendation row: %w", err)
		}

		rec.Author = author.String
		rec.Reason = reason.String
		rec.GeneratedAt = models.FromUnixMilli(generatedAt)
		rec.Dismissed = dismissedState.Valid
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating recent recommendation rows: %w", err)
	}
	return recs, total, nil
}

// ListRecentVisibleToUser returns recent recommendations restricted to books in
// libraries where the user has an active membership.
func (r *RecommendationRepository) ListRecentVisibleToUser(ctx context.Context, userID int64, limit, offset int, source string) ([]models.Recommendation, int, error) {
	if err := requirePositiveUserID("RecommendationRepository.ListRecentVisibleToUser", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := `SELECT COUNT(*)
		FROM recommendations r
		JOIN books b ON b.id = r.book_id
		LEFT JOIN recommendation_dismissals rd
			ON rd.recommendation_id = r.id AND rd.user_id = ?
		WHERE rd.user_id IS NULL AND ` + bookVisibleToUserCondition("b.library_id")
	listQuery := `SELECT r.id, r.book_id, r.title, r.author, r.reason, r.confidence, r.source, r.generated_at, rd.user_id
		FROM recommendations r
		JOIN books b ON b.id = r.book_id
		LEFT JOIN recommendation_dismissals rd
			ON rd.recommendation_id = r.id AND rd.user_id = ?
		WHERE rd.user_id IS NULL AND ` + bookVisibleToUserCondition("b.library_id")
	countArgs := appendBookVisibleToUserArgs([]any{userID}, userID)
	listArgs := appendBookVisibleToUserArgs([]any{userID}, userID)
	if source != "" {
		countQuery += ` AND r.source = ?`
		listQuery += ` AND r.source = ?`
		countArgs = append(countArgs, source)
		listArgs = append(listArgs, source)
	}
	listQuery += ` ORDER BY r.generated_at DESC, r.id DESC LIMIT ? OFFSET ?`
	listArgs = append(listArgs, limit, offset)

	countQuery = r.db.Dialect().RewritePlaceholders(countQuery)
	listQuery = r.db.Dialect().RewritePlaceholders(listQuery)

	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and optional source filter are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting visible recent recommendations (userID=%d limit=%d offset=%d source=%q): %w", userID, limit, offset, source, err)
	}

	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination, user id and optional source filter are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing visible recent recommendations (userID=%d limit=%d offset=%d source=%q): %w", userID, limit, offset, source, err)
	}
	defer rows.Close()

	var recs []models.Recommendation
	for rows.Next() {
		var rec models.Recommendation
		var author, reason sql.NullString
		var generatedAt int64
		var dismissedState sql.NullInt64

		if err := rows.Scan(
			&rec.ID, &rec.BookID, &rec.Title, &author, &reason,
			&rec.Confidence, &rec.Source, &generatedAt, &dismissedState,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning visible recent recommendation row: %w", err)
		}

		rec.Author = author.String
		rec.Reason = reason.String
		rec.GeneratedAt = models.FromUnixMilli(generatedAt)
		rec.Dismissed = dismissedState.Valid
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating visible recent recommendation rows: %w", err)
	}
	return recs, total, nil
}

// Dismiss records that the given user has dismissed the recommendation with the
// given ID. It verifies the recommendation exists (returning ErrNotFound wrapped
// with the id otherwise, preserving the prior behavior), then idempotently
// inserts a recommendation_dismissals row (ON CONFLICT DO NOTHING), so calling
// it twice is a no-op rather than an error. dismissed_at stores Unix
// milliseconds, matching the generated_at convention.
func (r *RecommendationRepository) Dismiss(ctx context.Context, userID, id int64) error {
	if err := requirePositiveUserID("RecommendationRepository.Dismiss", userID); err != nil {
		return err
	}

	if err := r.recommendationExists(ctx, id); err != nil {
		return err
	}

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO recommendation_dismissals (recommendation_id, user_id, dismissed_at)
		VALUES (?, ?, ?)
		` + r.db.Dialect().OnConflictDoNothing(""))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id, user id and timestamp are still bound as parameters
	if _, err := r.db.Writer().ExecContext(ctx, query, id, userID, models.Now().Time.UnixMilli()); err != nil {
		return fmt.Errorf("dismissing recommendation %d for user %d: %w", id, userID, err)
	}
	return nil
}

// recommendationExists returns ErrNotFound (wrapped with the id) when no
// recommendation row has the given id, and nil when it exists. This preserves
// the pre-per-user Dismiss behavior where dismissing a missing recommendation
// returned ErrNotFound.
func (r *RecommendationRepository) recommendationExists(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders(`SELECT 1 FROM recommendations WHERE id = ?`)
	var exists int
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("recommendation %d: %w", id, ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("checking recommendation %d exists: %w", id, err)
	}
	return nil
}

// DeleteByBookID removes all recommendations for a book. Recommendations are
// global broadcast rows; this deletes them for everyone and the per-user
// recommendation_dismissals rows cascade via the FK.
func (r *RecommendationRepository) DeleteByBookID(ctx context.Context, bookID int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM recommendations WHERE book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	_, err := r.db.Writer().ExecContext(ctx, query, bookID)
	if err != nil {
		return fmt.Errorf("deleting recommendations for book %d: %w", bookID, err)
	}
	return nil
}

// DeleteByBookIDAndSource removes recommendations for a book from a specific
// source. Recommendations are global broadcast rows; this deletes them for
// everyone and the per-user recommendation_dismissals rows cascade via the FK.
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

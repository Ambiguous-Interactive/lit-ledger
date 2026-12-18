package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// unixTimeToNullInt64 converts a nullable UnixTime pointer to sql.NullInt64 for storage.
func unixTimeToNullInt64(t *models.UnixTime) sql.NullInt64 {
	if t == nil || t.Time.IsZero() {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: t.Time.UnixMilli(), Valid: true}
}

// ---------------------------------------------------------------------------
// UserRatingRepository
// ---------------------------------------------------------------------------

// UserRatingRepository provides database operations for user book ratings.
type UserRatingRepository struct {
	db *DB
}

// NewUserRatingRepository returns a UserRatingRepository backed by the given DB.
func NewUserRatingRepository(db *DB) *UserRatingRepository {
	return &UserRatingRepository{db: db}
}

// Create inserts a new user rating for the given user and returns its ID.
func (r *UserRatingRepository) Create(ctx context.Context, userID int64, rating *models.UserRating) (int64, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return 0, err
	}
	now := models.Now()
	rating.CreatedAt = now
	rating.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO user_ratings (book_id, user_id, rating, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and rating fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		rating.BookID,
		userID,
		rating.Rating,
		rating.CreatedAt,
		rating.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting user rating: %w", err)
	}

	rating.ID = id
	return id, nil
}

// GetByBookID retrieves a single user rating for the given user by book ID.
func (r *UserRatingRepository) GetByBookID(ctx context.Context, userID, bookID int64) (*models.UserRating, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, err
	}
	var rating models.UserRating

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, rating, created_at, updated_at
		FROM user_ratings WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, userID, bookID).Scan(
		&rating.ID, &rating.BookID, &rating.Rating, &rating.CreatedAt, &rating.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning user rating: %w", err)
	}
	return &rating, nil
}

// Update modifies an existing user rating for the given user by book ID.
func (r *UserRatingRepository) Update(ctx context.Context, userID int64, rating *models.UserRating) error {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return err
	}
	rating.UpdatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(
		`UPDATE user_ratings SET rating = ?, updated_at = ? WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; rating fields, user id, and book id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		rating.Rating,
		rating.UpdatedAt,
		userID,
		rating.BookID,
	)
	if err != nil {
		return fmt.Errorf("updating user rating: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("user rating for book %d: %w", rating.BookID, ErrNotFound)
	}
	return nil
}

// Upsert inserts or updates a user rating for a book scoped to the given user,
// preserving created_at on updates.
//
// Note: `rating.CreatedAt` on the caller's in-memory struct is unconditionally set
// to `now` regardless of whether this call inserts a new row or updates an existing
// one. The on-disk `created_at` column, however, is preserved on the UPDATE branch
// because the `ON CONFLICT(user_id, book_id) DO UPDATE SET ...` clause does not
// include `created_at = excluded.created_at`. As a result, after an UPDATE-branch
// upsert the caller's `rating.CreatedAt` will diverge from the on-disk value; callers
// that need the persisted `created_at` after Upsert should re-fetch via
// `GetByBookID`.
func (r *UserRatingRepository) Upsert(ctx context.Context, userID int64, rating *models.UserRating) error {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return err
	}
	now := models.Now()
	rating.CreatedAt = now
	rating.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO user_ratings (book_id, user_id, rating, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		` + r.db.Dialect().OnConflictDoUpdate(" (user_id, book_id)", `
			rating = excluded.rating,
			updated_at = excluded.updated_at`))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and rating fields are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx,
		query,
		rating.BookID,
		userID,
		rating.Rating,
		rating.CreatedAt,
		rating.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upserting user rating: %w", err)
	}
	return nil
}

// Delete removes a user rating for the given user by book ID.
func (r *UserRatingRepository) Delete(ctx context.Context, userID, bookID int64) error {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders(
		"DELETE FROM user_ratings WHERE user_id = ? AND book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, userID, bookID)
	if err != nil {
		return fmt.Errorf("deleting user rating: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("user rating for book %d: %w", bookID, ErrNotFound)
	}
	return nil
}

// List retrieves the given user's ratings with pagination, newest first.
func (r *UserRatingRepository) List(ctx context.Context, userID int64, limit, offset int) ([]models.UserRating, int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM user_ratings WHERE user_id = ?`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting user ratings for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, rating, created_at, updated_at
		FROM user_ratings
		WHERE user_id = ?
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing user ratings (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var ratings []models.UserRating
	for rows.Next() {
		var rating models.UserRating

		if err := rows.Scan(
			&rating.ID, &rating.BookID, &rating.Rating, &rating.CreatedAt, &rating.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning user rating row: %w", err)
		}

		ratings = append(ratings, rating)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating user rating rows: %w", err)
	}
	return ratings, total, nil
}

// ListVisibleToUser retrieves the given user's ratings for books in libraries
// where that same user has an active membership.
func (r *UserRatingRepository) ListVisibleToUser(ctx context.Context, userID int64, limit, offset int) ([]models.UserRating, int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*)
		FROM user_ratings ur
		JOIN books b ON b.id = ur.book_id
		WHERE ur.user_id = ? AND ` + bookVisibleToUserCondition("b.library_id"))
	countArgs := appendBookVisibleToUserArgs([]any{userID}, userID)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting visible user ratings for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT ur.id, ur.book_id, ur.rating, ur.created_at, ur.updated_at
		FROM user_ratings ur
		JOIN books b ON b.id = ur.book_id
		WHERE ur.user_id = ? AND ` + bookVisibleToUserCondition("b.library_id") + `
		ORDER BY ur.created_at DESC, ur.id DESC
		LIMIT ? OFFSET ?`)
	listArgs := appendBookVisibleToUserArgs([]any{userID}, userID)
	listArgs = append(listArgs, limit, offset)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing visible user ratings (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var ratings []models.UserRating
	for rows.Next() {
		var rating models.UserRating

		if err := rows.Scan(
			&rating.ID, &rating.BookID, &rating.Rating, &rating.CreatedAt, &rating.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning visible user rating row: %w", err)
		}

		ratings = append(ratings, rating)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating visible user rating rows: %w", err)
	}
	return ratings, total, nil
}

// ListAllByUser returns every rating owned by userID, ordered by id ascending,
// for data export. There is no LIMIT — this is a full dump of the user's rows.
func (r *UserRatingRepository) ListAllByUser(ctx context.Context, userID int64) ([]models.UserRating, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, err
	}

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, rating, created_at, updated_at
		FROM user_ratings
		WHERE user_id = ?
		ORDER BY id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing all user ratings for user %d: %w", userID, err)
	}
	defer rows.Close()

	var ratings []models.UserRating
	for rows.Next() {
		var rating models.UserRating
		if err := rows.Scan(
			&rating.ID, &rating.BookID, &rating.Rating, &rating.CreatedAt, &rating.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning user rating row: %w", err)
		}
		ratings = append(ratings, rating)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating user rating rows: %w", err)
	}
	return ratings, nil
}

// ---------------------------------------------------------------------------
// UserReviewRepository
// ---------------------------------------------------------------------------

// UserReviewRepository provides database operations for user book reviews.
type UserReviewRepository struct {
	db *DB
}

// NewUserReviewRepository returns a UserReviewRepository backed by the given DB.
func NewUserReviewRepository(db *DB) *UserReviewRepository {
	return &UserReviewRepository{db: db}
}

// Create inserts a new user review for the given user and returns its ID.
func (r *UserReviewRepository) Create(ctx context.Context, userID int64, review *models.UserReview) (int64, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return 0, err
	}
	now := models.Now()
	review.CreatedAt = now
	review.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO user_reviews (book_id, user_id, review_text, contains_spoilers, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and review fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		review.BookID,
		userID,
		review.ReviewText,
		boolToInt(review.ContainsSpoilers),
		review.CreatedAt,
		review.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting user review: %w", err)
	}

	review.ID = id
	return id, nil
}

// GetByBookID retrieves a single user review for the given user by book ID.
func (r *UserReviewRepository) GetByBookID(ctx context.Context, userID, bookID int64) (*models.UserReview, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, err
	}
	var review models.UserReview
	var containsSpoilersInt int64

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, review_text, contains_spoilers, created_at, updated_at
		FROM user_reviews WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, userID, bookID).Scan(
		&review.ID, &review.BookID, &review.ReviewText, &containsSpoilersInt,
		&review.CreatedAt, &review.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning user review: %w", err)
	}

	review.ContainsSpoilers = containsSpoilersInt != 0
	return &review, nil
}

// Update modifies an existing user review for the given user by book ID.
func (r *UserReviewRepository) Update(ctx context.Context, userID int64, review *models.UserReview) error {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return err
	}
	review.UpdatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(
		`UPDATE user_reviews SET review_text = ?, contains_spoilers = ?, updated_at = ? WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; review fields, user id, and book id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		review.ReviewText,
		boolToInt(review.ContainsSpoilers),
		review.UpdatedAt,
		userID,
		review.BookID,
	)
	if err != nil {
		return fmt.Errorf("updating user review: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("user review for book %d: %w", review.BookID, ErrNotFound)
	}
	return nil
}

// Delete removes a user review for the given user by book ID.
func (r *UserReviewRepository) Delete(ctx context.Context, userID, bookID int64) error {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders(
		"DELETE FROM user_reviews WHERE user_id = ? AND book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, userID, bookID)
	if err != nil {
		return fmt.Errorf("deleting user review: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("user review for book %d: %w", bookID, ErrNotFound)
	}
	return nil
}

// List retrieves the given user's reviews with pagination, newest first.
func (r *UserReviewRepository) List(ctx context.Context, userID int64, limit, offset int) ([]models.UserReview, int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM user_reviews WHERE user_id = ?`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting user reviews for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, review_text, contains_spoilers, created_at, updated_at
		FROM user_reviews
		WHERE user_id = ?
		ORDER BY created_at DESC, id DESC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing user reviews (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var reviews []models.UserReview
	for rows.Next() {
		var review models.UserReview
		var containsSpoilersInt int64

		if err := rows.Scan(
			&review.ID, &review.BookID, &review.ReviewText, &containsSpoilersInt,
			&review.CreatedAt, &review.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning user review row: %w", err)
		}

		review.ContainsSpoilers = containsSpoilersInt != 0
		reviews = append(reviews, review)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating user review rows: %w", err)
	}
	return reviews, total, nil
}

// ListVisibleToUser retrieves the given user's reviews for books in libraries
// where that same user has an active membership.
func (r *UserReviewRepository) ListVisibleToUser(ctx context.Context, userID int64, limit, offset int) ([]models.UserReview, int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*)
		FROM user_reviews ur
		JOIN books b ON b.id = ur.book_id
		WHERE ur.user_id = ? AND ` + bookVisibleToUserCondition("b.library_id"))
	countArgs := appendBookVisibleToUserArgs([]any{userID}, userID)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting visible user reviews for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT ur.id, ur.book_id, ur.review_text, ur.contains_spoilers, ur.created_at, ur.updated_at
		FROM user_reviews ur
		JOIN books b ON b.id = ur.book_id
		WHERE ur.user_id = ? AND ` + bookVisibleToUserCondition("b.library_id") + `
		ORDER BY ur.created_at DESC, ur.id DESC
		LIMIT ? OFFSET ?`)
	listArgs := appendBookVisibleToUserArgs([]any{userID}, userID)
	listArgs = append(listArgs, limit, offset)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing visible user reviews (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var reviews []models.UserReview
	for rows.Next() {
		var review models.UserReview
		var containsSpoilersInt int64

		if err := rows.Scan(
			&review.ID, &review.BookID, &review.ReviewText, &containsSpoilersInt,
			&review.CreatedAt, &review.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning visible user review row: %w", err)
		}

		review.ContainsSpoilers = containsSpoilersInt != 0
		reviews = append(reviews, review)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating visible user review rows: %w", err)
	}
	return reviews, total, nil
}

// ListAllByUser returns every review owned by userID, ordered by id ascending,
// for data export. There is no LIMIT — this is a full dump of the user's rows.
func (r *UserReviewRepository) ListAllByUser(ctx context.Context, userID int64) ([]models.UserReview, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, err
	}

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, review_text, contains_spoilers, created_at, updated_at
		FROM user_reviews
		WHERE user_id = ?
		ORDER BY id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing all user reviews for user %d: %w", userID, err)
	}
	defer rows.Close()

	var reviews []models.UserReview
	for rows.Next() {
		var review models.UserReview
		var containsSpoilersInt int64
		if err := rows.Scan(
			&review.ID, &review.BookID, &review.ReviewText, &containsSpoilersInt,
			&review.CreatedAt, &review.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning user review row: %w", err)
		}
		review.ContainsSpoilers = containsSpoilersInt != 0
		reviews = append(reviews, review)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating user review rows: %w", err)
	}
	return reviews, nil
}

// ---------------------------------------------------------------------------
// ReadingStatusRepository
// ---------------------------------------------------------------------------

// ReadingStatusRepository provides database operations for reading statuses.
type ReadingStatusRepository struct {
	db *DB
}

// NewReadingStatusRepository returns a ReadingStatusRepository backed by the given DB.
func NewReadingStatusRepository(db *DB) *ReadingStatusRepository {
	return &ReadingStatusRepository{db: db}
}

// ensureReadingStatusSQL records a work-level "reading" status for a book
// without ever overwriting an existing one (ON CONFLICT DO NOTHING keeps the
// recorded status and its stamps). It is the shared side-write for the two
// progress paths — the KOReader device protocol (SaveKOReaderPosition) and
// the session-authenticated progress API (ReadingProgressRepository.Upsert)
// — so the "first progress starts the status, later progress never moves
// it" rule cannot drift between them. Bound parameters, in order: book_id,
// user_id, started_at, updated_at.
const ensureReadingStatusSQL = `INSERT INTO reading_status (book_id, user_id, status, started_at, updated_at)
			VALUES (?, ?, 'reading', ?, ?) `

// Upsert inserts or updates a reading status for a book scoped to the given user.
// It auto-sets started_at when status is "reading" and finished_at when status is
// "read" or "abandoned". On conflict, existing non-null started_at/finished_at
// values are preserved; the auto-set stamps only fill a missing value, so
// re-entering reading or switching read ↔ abandoned never erases the recorded
// timestamps.
func (r *ReadingStatusRepository) Upsert(ctx context.Context, userID int64, status *models.ReadingStatus) error {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return err
	}
	status.UpdatedAt = models.Now()

	if status.Status == "reading" && status.StartedAt == nil {
		now := models.Now()
		status.StartedAt = &now
	}
	if (status.Status == "read" || status.Status == "abandoned") && status.FinishedAt == nil {
		now := models.Now()
		status.FinishedAt = &now
	}

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO reading_status (book_id, user_id, status, started_at, finished_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		` + r.db.Dialect().OnConflictDoUpdate(" (user_id, book_id)", `
			status = excluded.status,
			started_at = COALESCE(reading_status.started_at, excluded.started_at),
			finished_at = COALESCE(reading_status.finished_at, excluded.finished_at),
			updated_at = excluded.updated_at`))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and reading status fields are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx,
		query,
		status.BookID,
		userID,
		status.Status,
		unixTimeToNullInt64(status.StartedAt),
		unixTimeToNullInt64(status.FinishedAt),
		status.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upserting reading status: %w", err)
	}
	return nil
}

// GetByBookID retrieves a single reading status for the given user by book ID.
func (r *ReadingStatusRepository) GetByBookID(ctx context.Context, userID, bookID int64) (*models.ReadingStatus, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, err
	}
	var status models.ReadingStatus
	var startedAt, finishedAt sql.NullInt64

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, status, started_at, finished_at, updated_at
		FROM reading_status WHERE user_id = ? AND book_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, userID, bookID).Scan(
		&status.ID, &status.BookID, &status.Status, &startedAt, &finishedAt, &status.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning reading status: %w", err)
	}

	if startedAt.Valid {
		t := models.FromUnixMilli(startedAt.Int64)
		status.StartedAt = &t
	}
	if finishedAt.Valid {
		t := models.FromUnixMilli(finishedAt.Int64)
		status.FinishedAt = &t
	}
	return &status, nil
}

// Delete removes a reading status for the given user by book ID.
func (r *ReadingStatusRepository) Delete(ctx context.Context, userID, bookID int64) error {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders(
		"DELETE FROM reading_status WHERE user_id = ? AND book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, userID, bookID)
	if err != nil {
		return fmt.Errorf("deleting reading status: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("reading status for book %d: %w", bookID, ErrNotFound)
	}
	return nil
}

// ListByStatus retrieves the given user's reading statuses filtered by status with pagination.
func (r *ReadingStatusRepository) ListByStatus(ctx context.Context, userID int64, status string, limit, offset int) ([]models.ReadingStatus, int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT COUNT(*) FROM reading_status WHERE user_id = ? AND status = ?`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and status filter are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, userID, status).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting reading statuses by status for list (status=%q limit=%d offset=%d): %w", status, limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, status, started_at, finished_at, updated_at
		FROM reading_status
		WHERE user_id = ? AND status = ?
		ORDER BY updated_at DESC, id DESC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id, status filter, and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, userID, status, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing reading statuses by status (status=%q limit=%d offset=%d): %w", status, limit, offset, err)
	}
	defer rows.Close()

	var statuses []models.ReadingStatus
	for rows.Next() {
		var s models.ReadingStatus
		var startedAt, finishedAt sql.NullInt64

		if err := rows.Scan(
			&s.ID, &s.BookID, &s.Status, &startedAt, &finishedAt, &s.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning reading status row: %w", err)
		}

		if startedAt.Valid {
			t := models.FromUnixMilli(startedAt.Int64)
			s.StartedAt = &t
		}
		if finishedAt.Valid {
			t := models.FromUnixMilli(finishedAt.Int64)
			s.FinishedAt = &t
		}
		statuses = append(statuses, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating reading status rows: %w", err)
	}
	return statuses, total, nil
}

// ListByStatusVisibleToUser retrieves reading statuses filtered by status for
// books in libraries where the user has an active membership.
func (r *ReadingStatusRepository) ListByStatusVisibleToUser(ctx context.Context, userID int64, status string, limit, offset int) ([]models.ReadingStatus, int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT COUNT(*)
		FROM reading_status rs
		JOIN books b ON b.id = rs.book_id
		WHERE rs.user_id = ? AND rs.status = ? AND ` + bookVisibleToUserCondition("b.library_id"))
	countArgs := appendBookVisibleToUserArgs([]any{userID, status}, userID)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and status filter are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting visible reading statuses by status for list (status=%q limit=%d offset=%d): %w", status, limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT rs.id, rs.book_id, rs.status, rs.started_at, rs.finished_at, rs.updated_at
		FROM reading_status rs
		JOIN books b ON b.id = rs.book_id
		WHERE rs.user_id = ? AND rs.status = ? AND ` + bookVisibleToUserCondition("b.library_id") + `
		ORDER BY rs.updated_at DESC, rs.id DESC
		LIMIT ? OFFSET ?`)
	listArgs := appendBookVisibleToUserArgs([]any{userID, status}, userID)
	listArgs = append(listArgs, limit, offset)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id, status filter, and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing visible reading statuses by status (status=%q limit=%d offset=%d): %w", status, limit, offset, err)
	}
	defer rows.Close()

	var statuses []models.ReadingStatus
	for rows.Next() {
		var s models.ReadingStatus
		var startedAt, finishedAt sql.NullInt64

		if err := rows.Scan(
			&s.ID, &s.BookID, &s.Status, &startedAt, &finishedAt, &s.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning visible reading status row: %w", err)
		}

		if startedAt.Valid {
			t := models.FromUnixMilli(startedAt.Int64)
			s.StartedAt = &t
		}
		if finishedAt.Valid {
			t := models.FromUnixMilli(finishedAt.Int64)
			s.FinishedAt = &t
		}
		statuses = append(statuses, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating visible reading status rows: %w", err)
	}
	return statuses, total, nil
}

// List retrieves all of the given user's reading statuses with pagination, newest updated_at first.
func (r *ReadingStatusRepository) List(ctx context.Context, userID int64, limit, offset int) ([]models.ReadingStatus, int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM reading_status WHERE user_id = ?`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, userID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting reading statuses for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, status, started_at, finished_at, updated_at
		FROM reading_status
		WHERE user_id = ?
		ORDER BY updated_at DESC, id DESC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing reading statuses (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var statuses []models.ReadingStatus
	for rows.Next() {
		var s models.ReadingStatus
		var startedAt, finishedAt sql.NullInt64

		if err := rows.Scan(
			&s.ID, &s.BookID, &s.Status, &startedAt, &finishedAt, &s.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning reading status row: %w", err)
		}

		if startedAt.Valid {
			t := models.FromUnixMilli(startedAt.Int64)
			s.StartedAt = &t
		}
		if finishedAt.Valid {
			t := models.FromUnixMilli(finishedAt.Int64)
			s.FinishedAt = &t
		}
		statuses = append(statuses, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating reading status rows: %w", err)
	}
	return statuses, total, nil
}

// ListVisibleToUser retrieves the given user's reading statuses for books in
// libraries where that same user has an active membership.
func (r *ReadingStatusRepository) ListVisibleToUser(ctx context.Context, userID int64, limit, offset int) ([]models.ReadingStatus, int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*)
		FROM reading_status rs
		JOIN books b ON b.id = rs.book_id
		WHERE rs.user_id = ? AND ` + bookVisibleToUserCondition("b.library_id"))
	countArgs := appendBookVisibleToUserArgs([]any{userID}, userID)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting visible reading statuses for list (limit=%d offset=%d): %w", limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT rs.id, rs.book_id, rs.status, rs.started_at, rs.finished_at, rs.updated_at
		FROM reading_status rs
		JOIN books b ON b.id = rs.book_id
		WHERE rs.user_id = ? AND ` + bookVisibleToUserCondition("b.library_id") + `
		ORDER BY rs.updated_at DESC, rs.id DESC
		LIMIT ? OFFSET ?`)
	listArgs := appendBookVisibleToUserArgs([]any{userID}, userID)
	listArgs = append(listArgs, limit, offset)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing visible reading statuses (limit=%d offset=%d): %w", limit, offset, err)
	}
	defer rows.Close()

	var statuses []models.ReadingStatus
	for rows.Next() {
		var s models.ReadingStatus
		var startedAt, finishedAt sql.NullInt64

		if err := rows.Scan(
			&s.ID, &s.BookID, &s.Status, &startedAt, &finishedAt, &s.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning visible reading status row: %w", err)
		}

		if startedAt.Valid {
			t := models.FromUnixMilli(startedAt.Int64)
			s.StartedAt = &t
		}
		if finishedAt.Valid {
			t := models.FromUnixMilli(finishedAt.Int64)
			s.FinishedAt = &t
		}
		statuses = append(statuses, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating visible reading status rows: %w", err)
	}
	return statuses, total, nil
}

// CountByStatus returns a map of status to count for the given user's reading statuses.
func (r *ReadingStatusRepository) CountByStatus(ctx context.Context, userID int64) (map[string]int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT status, COUNT(*) FROM reading_status WHERE user_id = ? GROUP BY status`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("counting reading statuses: %w", err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scanning reading status count row: %w", err)
		}
		counts[status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating reading status count rows: %w", err)
	}
	return counts, nil
}

// CountByStatusVisibleToUser returns reading-status counts for books in
// libraries where the user has an active membership.
func (r *ReadingStatusRepository) CountByStatusVisibleToUser(ctx context.Context, userID int64) (map[string]int, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT rs.status, COUNT(*)
		FROM reading_status rs
		JOIN books b ON b.id = rs.book_id
		WHERE rs.user_id = ? AND ` + bookVisibleToUserCondition("b.library_id") + `
		GROUP BY rs.status`)
	args := appendBookVisibleToUserArgs([]any{userID}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("counting visible reading statuses: %w", err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scanning visible reading status count row: %w", err)
		}
		counts[status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating visible reading status count rows: %w", err)
	}
	return counts, nil
}

// ListAllByUser returns every reading status owned by userID, ordered by id
// ascending, for data export. There is no LIMIT — this is a full dump of the
// user's rows.
func (r *ReadingStatusRepository) ListAllByUser(ctx context.Context, userID int64) ([]models.ReadingStatus, error) {
	if err := requirePositiveUserID("user content repository", userID); err != nil {
		return nil, err
	}

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, status, started_at, finished_at, updated_at
		FROM reading_status
		WHERE user_id = ?
		ORDER BY id ASC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing all reading statuses for user %d: %w", userID, err)
	}
	defer rows.Close()

	var statuses []models.ReadingStatus
	for rows.Next() {
		var s models.ReadingStatus
		var startedAt, finishedAt sql.NullInt64
		if err := rows.Scan(
			&s.ID, &s.BookID, &s.Status, &startedAt, &finishedAt, &s.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning reading status row: %w", err)
		}
		if startedAt.Valid {
			t := models.FromUnixMilli(startedAt.Int64)
			s.StartedAt = &t
		}
		if finishedAt.Valid {
			t := models.FromUnixMilli(finishedAt.Int64)
			s.FinishedAt = &t
		}
		statuses = append(statuses, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating reading status rows: %w", err)
	}
	return statuses, nil
}

// ---------------------------------------------------------------------------
// PersonalRecommendationRepository
// ---------------------------------------------------------------------------

// PersonalRecommendationRepository provides database operations for personal recommendations.
type PersonalRecommendationRepository struct {
	db *DB
}

// NewPersonalRecommendationRepository returns a PersonalRecommendationRepository backed by the given DB.
func NewPersonalRecommendationRepository(db *DB) *PersonalRecommendationRepository {
	return &PersonalRecommendationRepository{db: db}
}

// Create inserts a new personal recommendation owned by the given user and
// returns its ID.
func (r *PersonalRecommendationRepository) Create(ctx context.Context, userID int64, rec *models.PersonalRecommendation) (int64, error) {
	if err := requirePositiveUserID("PersonalRecommendationRepository", userID); err != nil {
		return 0, err
	}
	rec.CreatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO personal_recommendations (book_id, contact_id, user_id, note, created_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and recommendation fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		rec.BookID,
		rec.ContactID,
		userID,
		nullString(rec.Note),
		rec.CreatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting personal recommendation: %w", err)
	}

	rec.ID = id
	return id, nil
}

// GetByID retrieves a single personal recommendation owned by the given user by
// ID. A recommendation owned by a different user is invisible: cross-user access
// returns ErrNotFound.
func (r *PersonalRecommendationRepository) GetByID(ctx context.Context, userID, id int64) (*models.PersonalRecommendation, error) {
	if err := requirePositiveUserID("PersonalRecommendationRepository", userID); err != nil {
		return nil, err
	}
	var rec models.PersonalRecommendation
	var note sql.NullString

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, contact_id, note, created_at
		FROM personal_recommendations WHERE id = ? AND user_id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id and user id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, id, userID).Scan(
		&rec.ID, &rec.BookID, &rec.ContactID, &note, &rec.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning personal recommendation: %w", err)
	}

	rec.Note = note.String
	return &rec, nil
}

// GetByIDVisibleToUser retrieves a personal recommendation only when its book
// is in a library where the owning user has an active membership.
func (r *PersonalRecommendationRepository) GetByIDVisibleToUser(ctx context.Context, userID, id int64) (*models.PersonalRecommendation, error) {
	if err := requirePositiveUserID("PersonalRecommendationRepository", userID); err != nil {
		return nil, err
	}
	var rec models.PersonalRecommendation
	var note sql.NullString

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT pr.id, pr.book_id, pr.contact_id, pr.note, pr.created_at
		FROM personal_recommendations pr
		JOIN books b ON b.id = pr.book_id
		WHERE pr.id = ? AND pr.user_id = ? AND ` + bookVisibleToUserCondition("b.library_id"))
	args := appendBookVisibleToUserArgs([]any{id, userID}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id and user id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, args...).Scan(
		&rec.ID, &rec.BookID, &rec.ContactID, &note, &rec.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning visible personal recommendation: %w", err)
	}

	rec.Note = note.String
	return &rec, nil
}

// ListByBookID returns all of the given user's personal recommendations for a book.
func (r *PersonalRecommendationRepository) ListByBookID(ctx context.Context, userID, bookID int64) ([]models.PersonalRecommendation, error) {
	if err := requirePositiveUserID("PersonalRecommendationRepository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, contact_id, note, created_at
		FROM personal_recommendations WHERE user_id = ? AND book_id = ?
		ORDER BY created_at DESC, id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and book id are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, userID, bookID)
	if err != nil {
		return nil, fmt.Errorf("listing personal recommendations by book: %w", err)
	}
	defer rows.Close()

	var recs []models.PersonalRecommendation
	for rows.Next() {
		var rec models.PersonalRecommendation
		var note sql.NullString

		if err := rows.Scan(
			&rec.ID, &rec.BookID, &rec.ContactID, &note, &rec.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning personal recommendation row: %w", err)
		}

		rec.Note = note.String
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating personal recommendation rows: %w", err)
	}
	return recs, nil
}

// ListByContactID returns all of the given user's personal recommendations for a contact.
func (r *PersonalRecommendationRepository) ListByContactID(ctx context.Context, userID, contactID int64) ([]models.PersonalRecommendation, error) {
	if err := requirePositiveUserID("PersonalRecommendationRepository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, contact_id, note, created_at
		FROM personal_recommendations WHERE user_id = ? AND contact_id = ?
		ORDER BY created_at DESC, id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and contact id are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, userID, contactID)
	if err != nil {
		return nil, fmt.Errorf("listing personal recommendations by contact: %w", err)
	}
	defer rows.Close()

	var recs []models.PersonalRecommendation
	for rows.Next() {
		var rec models.PersonalRecommendation
		var note sql.NullString

		if err := rows.Scan(
			&rec.ID, &rec.BookID, &rec.ContactID, &note, &rec.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning personal recommendation row: %w", err)
		}

		rec.Note = note.String
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating personal recommendation rows: %w", err)
	}
	return recs, nil
}

// ListByContactIDVisibleToUser returns personal recommendations for a contact
// restricted to books in libraries where the user has an active membership.
func (r *PersonalRecommendationRepository) ListByContactIDVisibleToUser(ctx context.Context, userID, contactID int64) ([]models.PersonalRecommendation, error) {
	if err := requirePositiveUserID("PersonalRecommendationRepository", userID); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(
		`SELECT pr.id, pr.book_id, pr.contact_id, pr.note, pr.created_at
		FROM personal_recommendations pr
		JOIN books b ON b.id = pr.book_id
		WHERE pr.user_id = ? AND pr.contact_id = ? AND ` + bookVisibleToUserCondition("b.library_id") + `
		ORDER BY pr.created_at DESC, pr.id DESC`)
	args := appendBookVisibleToUserArgs([]any{userID, contactID}, userID)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and contact id are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing visible personal recommendations by contact: %w", err)
	}
	defer rows.Close()

	var recs []models.PersonalRecommendation
	for rows.Next() {
		var rec models.PersonalRecommendation
		var note sql.NullString

		if err := rows.Scan(
			&rec.ID, &rec.BookID, &rec.ContactID, &note, &rec.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning visible personal recommendation row: %w", err)
		}

		rec.Note = note.String
		recs = append(recs, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating visible personal recommendation rows: %w", err)
	}
	return recs, nil
}

// Delete removes the given user's personal recommendation by ID. A
// recommendation owned by a different user is invisible: cross-user deletion
// returns ErrNotFound and the victim row survives.
func (r *PersonalRecommendationRepository) Delete(ctx context.Context, userID, id int64) error {
	if err := requirePositiveUserID("PersonalRecommendationRepository", userID); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders(
		"DELETE FROM personal_recommendations WHERE id = ? AND user_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id and user id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, id, userID)
	if err != nil {
		return fmt.Errorf("deleting personal recommendation: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("personal recommendation %d: %w", id, ErrNotFound)
	}
	return nil
}

// ---------------------------------------------------------------------------
// RecommendationCacheRepository
// ---------------------------------------------------------------------------

// RecommendationCacheRepository provides database operations for recommendation cache entries.
type RecommendationCacheRepository struct {
	db *DB
}

// NewRecommendationCacheRepository returns a RecommendationCacheRepository backed by the given DB.
func NewRecommendationCacheRepository(db *DB) *RecommendationCacheRepository {
	return &RecommendationCacheRepository{db: db}
}

// Upsert inserts or updates a recommendation cache entry, keyed by (book_id, recommended_title, source).
func (r *RecommendationCacheRepository) Upsert(ctx context.Context, entry *models.RecommendationCacheEntry) error {
	entry.FetchedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(
		`INSERT INTO recommendation_cache (book_id, recommended_title, recommended_author, source, score, reason, fetched_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		` + r.db.Dialect().OnConflictDoUpdate(" (book_id, recommended_title, source)", `
			recommended_author = excluded.recommended_author,
			score = excluded.score,
			reason = excluded.reason,
			fetched_at = excluded.fetched_at`))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; cache entry fields are still bound as parameters
	_, err := r.db.Writer().ExecContext(ctx,
		query,
		entry.BookID,
		entry.RecommendedTitle,
		nullString(entry.RecommendedAuthor),
		entry.Source,
		entry.Score,
		nullString(entry.Reason),
		entry.FetchedAt,
	)
	if err != nil {
		return fmt.Errorf("upserting recommendation cache entry: %w", err)
	}
	return nil
}

// ListByBookID returns cached recommendations for a book with pagination.
func (r *RecommendationCacheRepository) ListByBookID(ctx context.Context, bookID int64, limit, offset int) ([]models.RecommendationCacheEntry, int, error) {
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT COUNT(*) FROM recommendation_cache WHERE book_id = ?`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, bookID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting recommendation cache entries by book for list (book_id=%d limit=%d offset=%d): %w", bookID, limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, recommended_title, recommended_author, source, score, reason, fetched_at
		FROM recommendation_cache WHERE book_id = ?
		ORDER BY score DESC, id ASC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, bookID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing recommendation cache by book (book_id=%d limit=%d offset=%d): %w", bookID, limit, offset, err)
	}
	defer rows.Close()

	var entries []models.RecommendationCacheEntry
	for rows.Next() {
		var entry models.RecommendationCacheEntry
		var recommendedAuthor, reason sql.NullString

		if err := rows.Scan(
			&entry.ID, &entry.BookID, &entry.RecommendedTitle, &recommendedAuthor,
			&entry.Source, &entry.Score, &reason, &entry.FetchedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning recommendation cache row: %w", err)
		}

		entry.RecommendedAuthor = recommendedAuthor.String
		entry.Reason = reason.String
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating recommendation cache rows: %w", err)
	}
	return entries, total, nil
}

// ListBySource returns cached recommendations filtered by source with pagination.
func (r *RecommendationCacheRepository) ListBySource(ctx context.Context, source string, limit, offset int) ([]models.RecommendationCacheEntry, int, error) {
	limit, offset = normalizePagination(limit, offset)

	countQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT COUNT(*) FROM recommendation_cache WHERE source = ?`)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; source filter is still bound as a parameter
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, source).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting recommendation cache entries by source for list (source=%q limit=%d offset=%d): %w", source, limit, offset, err)
	}

	listQuery := r.db.Dialect().RewritePlaceholders(
		`SELECT id, book_id, recommended_title, recommended_author, source, score, reason, fetched_at
		FROM recommendation_cache
		WHERE source = ?
		ORDER BY fetched_at DESC, id DESC
		LIMIT ? OFFSET ?`)
	//#nosec G701 -- listQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; source filter and pagination params are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, listQuery, source, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing recommendation cache by source (source=%q limit=%d offset=%d): %w", source, limit, offset, err)
	}
	defer rows.Close()

	var entries []models.RecommendationCacheEntry
	for rows.Next() {
		var entry models.RecommendationCacheEntry
		var recommendedAuthor, reason sql.NullString

		if err := rows.Scan(
			&entry.ID, &entry.BookID, &entry.RecommendedTitle, &recommendedAuthor,
			&entry.Source, &entry.Score, &reason, &entry.FetchedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning recommendation cache row: %w", err)
		}

		entry.RecommendedAuthor = recommendedAuthor.String
		entry.Reason = reason.String
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating recommendation cache rows: %w", err)
	}
	return entries, total, nil
}

// DeleteByBookID removes all cached recommendations for a book.
func (r *RecommendationCacheRepository) DeleteByBookID(ctx context.Context, bookID int64) error {
	query := r.db.Dialect().RewritePlaceholders(
		"DELETE FROM recommendation_cache WHERE book_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; book id is still bound as a parameter
	_, err := r.db.Writer().ExecContext(ctx, query, bookID)
	if err != nil {
		return fmt.Errorf("deleting recommendation cache for book %d: %w", bookID, err)
	}
	return nil
}

// DeleteBySource removes all cached recommendations from a specific source.
func (r *RecommendationCacheRepository) DeleteBySource(ctx context.Context, source string) error {
	query := r.db.Dialect().RewritePlaceholders(
		"DELETE FROM recommendation_cache WHERE source = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; source filter is still bound as a parameter
	_, err := r.db.Writer().ExecContext(ctx, query, source)
	if err != nil {
		return fmt.Errorf("deleting recommendation cache for source %q: %w", source, err)
	}
	return nil
}

// DeleteOlderThan removes all cached recommendations fetched before the given timestamp
// and returns the number of deleted rows.
func (r *RecommendationCacheRepository) DeleteOlderThan(ctx context.Context, before models.UnixTime) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(
		`DELETE FROM recommendation_cache WHERE fetched_at < ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; cutoff timestamp is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, before)
	if err != nil {
		return 0, fmt.Errorf("deleting old recommendation cache entries: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("getting rows affected: %w", err)
	}
	return affected, nil
}

package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// validReadingStatuses lists the allowed reading status values.
var validReadingStatuses = map[string]bool{
	"want_to_read": true,
	"reading":      true,
	"read":         true,
	"abandoned":    true,
}

// UserContentService manages user-generated content: ratings, reviews,
// reading statuses, and personal recommendations.
type UserContentService struct {
	ratingRepo      *db.UserRatingRepository
	reviewRepo      *db.UserReviewRepository
	statusRepo      *db.ReadingStatusRepository
	personalRecRepo *db.PersonalRecommendationRepository
}

// NewUserContentService returns a UserContentService backed by the given repositories.
func NewUserContentService(
	ratingRepo *db.UserRatingRepository,
	reviewRepo *db.UserReviewRepository,
	statusRepo *db.ReadingStatusRepository,
	personalRecRepo *db.PersonalRecommendationRepository,
) *UserContentService {
	return &UserContentService{
		ratingRepo:      ratingRepo,
		reviewRepo:      reviewRepo,
		statusRepo:      statusRepo,
		personalRecRepo: personalRecRepo,
	}
}

// SetRating validates the rating value and upserts a rating for the given book.
func (s *UserContentService) SetRating(ctx context.Context, bookID int64, rating int) (*models.UserRating, error) {
	if rating < 1 || rating > 5 {
		return nil, &ValidationError{Field: "rating", Message: "must be between 1 and 5"}
	}

	r := &models.UserRating{
		BookID: bookID,
		Rating: rating,
	}
	if err := s.ratingRepo.Upsert(ctx, r); err != nil {
		return nil, fmt.Errorf("upserting rating: %w", err)
	}

	return s.ratingRepo.GetByBookID(ctx, bookID)
}

// GetRating retrieves the user's rating for the given book.
func (s *UserContentService) GetRating(ctx context.Context, bookID int64) (*models.UserRating, error) {
	return s.ratingRepo.GetByBookID(ctx, bookID)
}

// DeleteRating removes the user's rating for the given book.
func (s *UserContentService) DeleteRating(ctx context.Context, bookID int64) error {
	return s.ratingRepo.Delete(ctx, bookID)
}

// ListRatings returns a paginated list of all user ratings.
func (s *UserContentService) ListRatings(ctx context.Context, limit, offset int) ([]models.UserRating, int, error) {
	return s.ratingRepo.List(ctx, limit, offset)
}

// SetReview validates the review text and creates or updates a review for the given book.
func (s *UserContentService) SetReview(ctx context.Context, bookID int64, reviewText string, containsSpoilers bool) (*models.UserReview, error) {
	if reviewText == "" {
		return nil, &ValidationError{Field: "reviewText", Message: "is required"}
	}

	existing, err := s.reviewRepo.GetByBookID(ctx, bookID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, fmt.Errorf("checking existing review: %w", err)
	}

	if existing != nil {
		existing.ReviewText = reviewText
		existing.ContainsSpoilers = containsSpoilers
		if err := s.reviewRepo.Update(ctx, existing); err != nil {
			return nil, fmt.Errorf("updating review: %w", err)
		}
		return s.reviewRepo.GetByBookID(ctx, bookID)
	}

	review := &models.UserReview{
		BookID:           bookID,
		ReviewText:       reviewText,
		ContainsSpoilers: containsSpoilers,
	}
	if _, err := s.reviewRepo.Create(ctx, review); err != nil {
		return nil, fmt.Errorf("creating review: %w", err)
	}
	return review, nil
}

// GetReview retrieves the user's review for the given book.
func (s *UserContentService) GetReview(ctx context.Context, bookID int64) (*models.UserReview, error) {
	return s.reviewRepo.GetByBookID(ctx, bookID)
}

// DeleteReview removes the user's review for the given book.
func (s *UserContentService) DeleteReview(ctx context.Context, bookID int64) error {
	return s.reviewRepo.Delete(ctx, bookID)
}

// ListReviews returns a paginated list of all user reviews.
func (s *UserContentService) ListReviews(ctx context.Context, limit, offset int) ([]models.UserReview, int, error) {
	return s.reviewRepo.List(ctx, limit, offset)
}

// SetReadingStatus validates the status value and upserts a reading status for the given book.
func (s *UserContentService) SetReadingStatus(ctx context.Context, bookID int64, status string) (*models.ReadingStatus, error) {
	if !validReadingStatuses[status] {
		return nil, &ValidationError{Field: "status", Message: "must be one of: want_to_read, reading, read, abandoned"}
	}

	rs := &models.ReadingStatus{
		BookID: bookID,
		Status: status,
	}
	if err := s.statusRepo.Upsert(ctx, rs); err != nil {
		return nil, fmt.Errorf("upserting reading status: %w", err)
	}

	return s.statusRepo.GetByBookID(ctx, bookID)
}

// GetReadingStatus retrieves the reading status for the given book.
func (s *UserContentService) GetReadingStatus(ctx context.Context, bookID int64) (*models.ReadingStatus, error) {
	return s.statusRepo.GetByBookID(ctx, bookID)
}

// DeleteReadingStatus removes the reading status for the given book.
func (s *UserContentService) DeleteReadingStatus(ctx context.Context, bookID int64) error {
	return s.statusRepo.Delete(ctx, bookID)
}

// ListReadingStatuses returns a paginated list of all reading statuses.
func (s *UserContentService) ListReadingStatuses(ctx context.Context, limit, offset int) ([]models.ReadingStatus, int, error) {
	return s.statusRepo.List(ctx, limit, offset)
}

// ListByStatus returns a paginated list of reading statuses filtered by status value.
func (s *UserContentService) ListByStatus(ctx context.Context, status string, limit, offset int) ([]models.ReadingStatus, int, error) {
	if !validReadingStatuses[status] {
		return nil, 0, &ValidationError{Field: "status", Message: "must be one of: want_to_read, reading, read, abandoned"}
	}

	return s.statusRepo.ListByStatus(ctx, status, limit, offset)
}

// ReadingStatusCounts returns the number of books in each reading status.
func (s *UserContentService) ReadingStatusCounts(ctx context.Context) (map[string]int, error) {
	return s.statusRepo.CountByStatus(ctx)
}

// RecommendToContact creates a personal recommendation for a contact.
func (s *UserContentService) RecommendToContact(ctx context.Context, bookID, contactID int64, note string) (*models.PersonalRecommendation, error) {
	if bookID <= 0 {
		return nil, &ValidationError{Field: "bookId", Message: "must be a positive integer"}
	}
	if contactID <= 0 {
		return nil, &ValidationError{Field: "contactId", Message: "must be a positive integer"}
	}

	rec := &models.PersonalRecommendation{
		BookID:    bookID,
		ContactID: contactID,
		Note:      note,
	}
	if _, err := s.personalRecRepo.Create(ctx, rec); err != nil {
		return nil, fmt.Errorf("creating personal recommendation: %w", err)
	}
	return rec, nil
}

// GetPersonalRecommendation retrieves a personal recommendation by ID.
func (s *UserContentService) GetPersonalRecommendation(ctx context.Context, id int64) (*models.PersonalRecommendation, error) {
	return s.personalRecRepo.GetByID(ctx, id)
}

// ListRecommendationsForBook returns all personal recommendations for a book.
func (s *UserContentService) ListRecommendationsForBook(ctx context.Context, bookID int64) ([]models.PersonalRecommendation, error) {
	return s.personalRecRepo.ListByBookID(ctx, bookID)
}

// ListRecommendationsForContact returns all personal recommendations for a contact.
func (s *UserContentService) ListRecommendationsForContact(ctx context.Context, contactID int64) ([]models.PersonalRecommendation, error) {
	return s.personalRecRepo.ListByContactID(ctx, contactID)
}

// DeletePersonalRecommendation removes a personal recommendation by ID.
func (s *UserContentService) DeletePersonalRecommendation(ctx context.Context, id int64) error {
	return s.personalRecRepo.Delete(ctx, id)
}

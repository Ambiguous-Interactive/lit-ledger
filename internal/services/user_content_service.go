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
	bookRepo        *db.BookRepository
	contactRepo     *db.ContactRepository
}

// NewUserContentService returns a UserContentService backed by the given repositories.
func NewUserContentService(
	ratingRepo *db.UserRatingRepository,
	reviewRepo *db.UserReviewRepository,
	statusRepo *db.ReadingStatusRepository,
	personalRecRepo *db.PersonalRecommendationRepository,
	bookRepo *db.BookRepository,
	contactRepo *db.ContactRepository,
) *UserContentService {
	return &UserContentService{
		ratingRepo:      ratingRepo,
		reviewRepo:      reviewRepo,
		statusRepo:      statusRepo,
		personalRecRepo: personalRecRepo,
		bookRepo:        bookRepo,
		contactRepo:     contactRepo,
	}
}

// SetRating validates the rating value and upserts a rating for the given user and book.
func (s *UserContentService) SetRating(ctx context.Context, userID, bookID int64, rating int) (*models.UserRating, error) {
	if rating < 1 || rating > 5 {
		return nil, &ValidationError{Field: "rating", Message: "must be between 1 and 5"}
	}
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}

	r := &models.UserRating{
		BookID: bookID,
		Rating: rating,
	}
	if err := s.ratingRepo.Upsert(ctx, userID, r); err != nil {
		return nil, fmt.Errorf("upserting rating: %w", err)
	}

	return s.ratingRepo.GetByBookID(ctx, userID, bookID)
}

// GetRating retrieves the given user's rating for the given book.
func (s *UserContentService) GetRating(ctx context.Context, userID, bookID int64) (*models.UserRating, error) {
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}
	return s.ratingRepo.GetByBookID(ctx, userID, bookID)
}

// DeleteRating removes the given user's rating for the given book.
func (s *UserContentService) DeleteRating(ctx context.Context, userID, bookID int64) error {
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return err
	}
	return s.ratingRepo.Delete(ctx, userID, bookID)
}

// ListRatings returns a paginated list of the given user's ratings.
func (s *UserContentService) ListRatings(ctx context.Context, userID int64, limit, offset int) ([]models.UserRating, int, error) {
	return s.ratingRepo.List(ctx, userID, limit, offset)
}

// SetReview validates the review text and creates or updates a review for the given user and book.
func (s *UserContentService) SetReview(ctx context.Context, userID, bookID int64, reviewText string, containsSpoilers bool) (*models.UserReview, error) {
	if reviewText == "" {
		return nil, &ValidationError{Field: "reviewText", Message: "is required"}
	}
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}

	existing, err := s.reviewRepo.GetByBookID(ctx, userID, bookID)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return nil, fmt.Errorf("checking existing review: %w", err)
	}

	if existing != nil {
		existing.ReviewText = reviewText
		existing.ContainsSpoilers = containsSpoilers
		if err := s.reviewRepo.Update(ctx, userID, existing); err != nil {
			return nil, fmt.Errorf("updating review: %w", err)
		}
		return s.reviewRepo.GetByBookID(ctx, userID, bookID)
	}

	review := &models.UserReview{
		BookID:           bookID,
		ReviewText:       reviewText,
		ContainsSpoilers: containsSpoilers,
	}
	if _, err := s.reviewRepo.Create(ctx, userID, review); err != nil {
		return nil, fmt.Errorf("creating review: %w", err)
	}
	return review, nil
}

// GetReview retrieves the given user's review for the given book.
func (s *UserContentService) GetReview(ctx context.Context, userID, bookID int64) (*models.UserReview, error) {
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}
	return s.reviewRepo.GetByBookID(ctx, userID, bookID)
}

// DeleteReview removes the given user's review for the given book.
func (s *UserContentService) DeleteReview(ctx context.Context, userID, bookID int64) error {
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return err
	}
	return s.reviewRepo.Delete(ctx, userID, bookID)
}

// ListReviews returns a paginated list of the given user's reviews.
func (s *UserContentService) ListReviews(ctx context.Context, userID int64, limit, offset int) ([]models.UserReview, int, error) {
	return s.reviewRepo.List(ctx, userID, limit, offset)
}

// SetReadingStatus validates the status value and upserts a reading status for the given user and book.
func (s *UserContentService) SetReadingStatus(ctx context.Context, userID, bookID int64, status string) (*models.ReadingStatus, error) {
	if !validReadingStatuses[status] {
		return nil, &ValidationError{Field: "status", Message: "must be one of: want_to_read, reading, read, abandoned"}
	}
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}

	rs := &models.ReadingStatus{
		BookID: bookID,
		Status: status,
	}
	if err := s.statusRepo.Upsert(ctx, userID, rs); err != nil {
		return nil, fmt.Errorf("upserting reading status: %w", err)
	}

	return s.statusRepo.GetByBookID(ctx, userID, bookID)
}

// GetReadingStatus retrieves the given user's reading status for the given book.
func (s *UserContentService) GetReadingStatus(ctx context.Context, userID, bookID int64) (*models.ReadingStatus, error) {
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}
	return s.statusRepo.GetByBookID(ctx, userID, bookID)
}

// DeleteReadingStatus removes the given user's reading status for the given book.
func (s *UserContentService) DeleteReadingStatus(ctx context.Context, userID, bookID int64) error {
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return err
	}
	return s.statusRepo.Delete(ctx, userID, bookID)
}

// ListReadingStatuses returns a paginated list of the given user's reading statuses.
func (s *UserContentService) ListReadingStatuses(ctx context.Context, userID int64, limit, offset int) ([]models.ReadingStatus, int, error) {
	return s.statusRepo.List(ctx, userID, limit, offset)
}

// ListByStatus returns a paginated list of the given user's reading statuses filtered by status value.
func (s *UserContentService) ListByStatus(ctx context.Context, userID int64, status string, limit, offset int) ([]models.ReadingStatus, int, error) {
	if !validReadingStatuses[status] {
		return nil, 0, &ValidationError{Field: "status", Message: "must be one of: want_to_read, reading, read, abandoned"}
	}

	return s.statusRepo.ListByStatus(ctx, userID, status, limit, offset)
}

// ReadingStatusCounts returns the number of the given user's books in each reading status.
func (s *UserContentService) ReadingStatusCounts(ctx context.Context, userID int64) (map[string]int, error) {
	return s.statusRepo.CountByStatus(ctx, userID)
}

// RecommendToContact creates a personal recommendation for a contact owned by the given user.
func (s *UserContentService) RecommendToContact(ctx context.Context, userID, bookID, contactID int64, note string) (*models.PersonalRecommendation, error) {
	if bookID <= 0 {
		return nil, &ValidationError{Field: "bookId", Message: "must be a positive integer"}
	}
	if contactID <= 0 {
		return nil, &ValidationError{Field: "contactId", Message: "must be a positive integer"}
	}
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}
	if err := s.requireContactExists(ctx, contactID); err != nil {
		return nil, err
	}

	rec := &models.PersonalRecommendation{
		BookID:    bookID,
		ContactID: contactID,
		Note:      note,
	}
	if _, err := s.personalRecRepo.Create(ctx, userID, rec); err != nil {
		return nil, fmt.Errorf("creating personal recommendation: %w", err)
	}
	return rec, nil
}

// GetPersonalRecommendation retrieves the given user's personal recommendation by ID.
func (s *UserContentService) GetPersonalRecommendation(ctx context.Context, userID, id int64) (*models.PersonalRecommendation, error) {
	return s.personalRecRepo.GetByID(ctx, userID, id)
}

// ListRecommendationsForBook returns all of the given user's personal recommendations for a book.
func (s *UserContentService) ListRecommendationsForBook(ctx context.Context, userID, bookID int64) ([]models.PersonalRecommendation, error) {
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}
	return s.personalRecRepo.ListByBookID(ctx, userID, bookID)
}

// ListRecommendationsForContact returns all of the given user's personal recommendations for a contact.
func (s *UserContentService) ListRecommendationsForContact(ctx context.Context, userID, contactID int64) ([]models.PersonalRecommendation, error) {
	if err := s.requireContactExists(ctx, contactID); err != nil {
		return nil, err
	}
	return s.personalRecRepo.ListByContactID(ctx, userID, contactID)
}

// DeletePersonalRecommendation removes the given user's personal recommendation by ID.
func (s *UserContentService) DeletePersonalRecommendation(ctx context.Context, userID, id int64) error {
	return s.personalRecRepo.Delete(ctx, userID, id)
}

func (s *UserContentService) requireBookExists(ctx context.Context, bookID int64) error {
	_, err := s.bookRepo.GetByID(ctx, bookID)
	return err
}

func (s *UserContentService) requireContactExists(ctx context.Context, contactID int64) error {
	_, err := s.contactRepo.GetByID(ctx, contactID)
	return err
}

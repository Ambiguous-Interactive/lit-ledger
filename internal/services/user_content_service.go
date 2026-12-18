package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// validReadingStatuses lists the allowed reading status values.
var validReadingStatuses = map[string]bool{
	"want_to_read": true,
	"reading":      true,
	"read":         true,
	"abandoned":    true,
}

// UserContentService manages user-generated content: ratings, reviews,
// reading statuses, reading progress, and personal recommendations.
type UserContentService struct {
	ratingRepo      *db.UserRatingRepository
	reviewRepo      *db.UserReviewRepository
	statusRepo      *db.ReadingStatusRepository
	personalRecRepo *db.PersonalRecommendationRepository
	progressRepo    *db.ReadingProgressRepository
	bookRepo        *db.BookRepository
	contactRepo     *db.ContactRepository
}

// NewUserContentService returns a UserContentService backed by the given repositories.
func NewUserContentService(
	ratingRepo *db.UserRatingRepository,
	reviewRepo *db.UserReviewRepository,
	statusRepo *db.ReadingStatusRepository,
	personalRecRepo *db.PersonalRecommendationRepository,
	progressRepo *db.ReadingProgressRepository,
	bookRepo *db.BookRepository,
	contactRepo *db.ContactRepository,
) *UserContentService {
	return &UserContentService{
		ratingRepo:      ratingRepo,
		reviewRepo:      reviewRepo,
		statusRepo:      statusRepo,
		personalRecRepo: personalRecRepo,
		progressRepo:    progressRepo,
		bookRepo:        bookRepo,
		contactRepo:     contactRepo,
	}
}

func userContentScopeForPrincipal(principal *AuthPrincipal) (userID int64, unrestricted bool, err error) {
	if principal == nil || principal.User.ID <= 0 {
		return 0, false, ErrUnauthenticated
	}
	return principal.User.ID, principal.InstanceAdmin, nil
}

func (s *UserContentService) requireBookVisibleForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) error {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if unrestricted {
		return s.requireBookExists(ctx, bookID)
	}
	_, err = s.bookRepo.GetByIDVisibleToUser(ctx, bookID, userID)
	return err
}

// SetRatingForPrincipal validates and upserts a rating only when the principal
// can view the target book.
func (s *UserContentService) SetRatingForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64, rating int) (*models.UserRating, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if rating < 1 || rating > 5 {
		return nil, &ValidationError{Field: "rating", Message: "must be between 1 and 5"}
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	return s.setRatingValidated(ctx, userID, bookID, rating)
}

// GetRatingForPrincipal retrieves a rating only when the principal can view the
// target book.
func (s *UserContentService) GetRatingForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) (*models.UserRating, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	return s.ratingRepo.GetByBookID(ctx, userID, bookID)
}

// DeleteRatingForPrincipal removes a rating only when the principal can view
// the target book.
func (s *UserContentService) DeleteRatingForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) error {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return err
	}
	return s.ratingRepo.Delete(ctx, userID, bookID)
}

// ListRatingsForPrincipal returns user-owned ratings, scoped to visible books
// for non-admin principals.
func (s *UserContentService) ListRatingsForPrincipal(ctx context.Context, principal *AuthPrincipal, limit, offset int) ([]models.UserRating, int, error) {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	if unrestricted {
		return s.ListRatings(ctx, userID, limit, offset)
	}
	return s.ratingRepo.ListVisibleToUser(ctx, userID, limit, offset)
}

// SetReviewForPrincipal creates or updates a review only when the principal can
// view the target book.
func (s *UserContentService) SetReviewForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64, reviewText string, containsSpoilers bool) (*models.UserReview, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if reviewText == "" {
		return nil, &ValidationError{Field: "reviewText", Message: "is required"}
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	return s.setReviewValidated(ctx, userID, bookID, reviewText, containsSpoilers)
}

// GetReviewForPrincipal retrieves a review only when the principal can view the
// target book.
func (s *UserContentService) GetReviewForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) (*models.UserReview, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	return s.reviewRepo.GetByBookID(ctx, userID, bookID)
}

// DeleteReviewForPrincipal removes a review only when the principal can view
// the target book.
func (s *UserContentService) DeleteReviewForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) error {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return err
	}
	return s.reviewRepo.Delete(ctx, userID, bookID)
}

// ListReviewsForPrincipal returns user-owned reviews, scoped to visible books
// for non-admin principals.
func (s *UserContentService) ListReviewsForPrincipal(ctx context.Context, principal *AuthPrincipal, limit, offset int) ([]models.UserReview, int, error) {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	if unrestricted {
		return s.ListReviews(ctx, userID, limit, offset)
	}
	return s.reviewRepo.ListVisibleToUser(ctx, userID, limit, offset)
}

// SetReadingStatusForPrincipal upserts reading status only when the principal
// can view the target book.
func (s *UserContentService) SetReadingStatusForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64, status string) (*models.ReadingStatus, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if !validReadingStatuses[status] {
		return nil, &ValidationError{Field: "status", Message: "must be one of: want_to_read, reading, read, abandoned"}
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	return s.setReadingStatusValidated(ctx, userID, bookID, status)
}

// GetReadingStatusForPrincipal retrieves reading status only when the principal
// can view the target book.
func (s *UserContentService) GetReadingStatusForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) (*models.ReadingStatus, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	return s.statusRepo.GetByBookID(ctx, userID, bookID)
}

// DeleteReadingStatusForPrincipal removes reading status only when the
// principal can view the target book.
func (s *UserContentService) DeleteReadingStatusForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) error {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return err
	}
	return s.statusRepo.Delete(ctx, userID, bookID)
}

// SetReadingProgressForPrincipal validates and upserts the caller's reading
// progress only when the principal can view the target book. Percentage is
// required and must lie in [0,1]; the optional asset ID must be the 36-char
// published-asset identifier, and the optional locator and device fields are
// length-bounded the same way the device protocol bounds them.
func (s *UserContentService) SetReadingProgressForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64, progress *models.ReadingProgress) (*models.ReadingProgress, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if progress.Percentage < 0 || progress.Percentage > 1 {
		return nil, &ValidationError{Field: "percentage", Message: "must be between 0 and 1"}
	}
	// Character counts, not bytes: the reading_progress CHECK constraints
	// bound the same fields with SQL length(), which counts characters in
	// both dialects, so a locator of 2,049 Japanese characters is valid
	// exactly when the database will also accept it.
	// Embedded NULs are rejected before the write: PostgreSQL refuses NUL in
	// TEXT with a database error (500) and SQLite's length() stops at one,
	// so a NUL that survived validation would turn a client mistake into a
	// server error.
	if progress.Locator != nil && strings.ContainsRune(*progress.Locator, '\x00') {
		return nil, &ValidationError{Field: clientValidationField("locator"), Message: "must not contain NUL characters"}
	}
	if progress.AssetID != nil && strings.ContainsRune(*progress.AssetID, '\x00') {
		return nil, &ValidationError{Field: clientValidationField("assetId"), Message: "must not contain NUL characters"}
	}
	if strings.ContainsRune(progress.Device, '\x00') {
		return nil, &ValidationError{Field: clientValidationField("device"), Message: "must not contain NUL characters"}
	}
	if strings.ContainsRune(progress.DeviceID, '\x00') {
		return nil, &ValidationError{Field: clientValidationField("deviceId"), Message: "must not contain NUL characters"}
	}
	if progress.Locator != nil && (utf8.RuneCountInString(*progress.Locator) < 1 || utf8.RuneCountInString(*progress.Locator) > 4096) {
		return nil, &ValidationError{Field: "locator", Message: "must be between 1 and 4096 characters"}
	}
	if progress.AssetID != nil && utf8.RuneCountInString(*progress.AssetID) != 36 {
		return nil, &ValidationError{Field: "assetId", Message: "must be the 36-character published asset identifier"}
	}
	if progress.Device != "" && utf8.RuneCountInString(progress.Device) > 255 {
		return nil, &ValidationError{Field: "device", Message: "must be at most 255 characters"}
	}
	if progress.DeviceID != "" && utf8.RuneCountInString(progress.DeviceID) > 255 {
		return nil, &ValidationError{Field: "deviceId", Message: "must be at most 255 characters"}
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	progress.BookID = bookID
	if progress.Device == "" {
		progress.Device = "unknown"
	}
	if progress.DeviceID == "" {
		progress.DeviceID = "unknown"
	}
	stored, err := s.progressRepo.Upsert(ctx, userID, progress)
	if err != nil {
		return nil, fmt.Errorf("upserting reading progress: %w", err)
	}
	return stored, nil
}

// GetReadingProgressForPrincipal retrieves reading progress only when the
// principal can view the target book.
func (s *UserContentService) GetReadingProgressForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) (*models.ReadingProgress, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	return s.progressRepo.GetByBookID(ctx, userID, bookID)
}

// DeleteReadingProgressForPrincipal removes reading progress only when the
// principal can view the target book.
func (s *UserContentService) DeleteReadingProgressForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) error {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return err
	}
	return s.progressRepo.Delete(ctx, userID, bookID)
}

// ListReadingStatusesForPrincipal returns user-owned reading statuses, scoped
// to visible books for non-admin principals.
func (s *UserContentService) ListReadingStatusesForPrincipal(ctx context.Context, principal *AuthPrincipal, limit, offset int) ([]models.ReadingStatus, int, error) {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	if unrestricted {
		return s.ListReadingStatuses(ctx, userID, limit, offset)
	}
	return s.statusRepo.ListVisibleToUser(ctx, userID, limit, offset)
}

// ListByStatusForPrincipal returns user-owned reading statuses by status,
// scoped to visible books for non-admin principals.
func (s *UserContentService) ListByStatusForPrincipal(ctx context.Context, principal *AuthPrincipal, status string, limit, offset int) ([]models.ReadingStatus, int, error) {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, 0, err
	}
	if !validReadingStatuses[status] {
		return nil, 0, &ValidationError{Field: "status", Message: "must be one of: want_to_read, reading, read, abandoned"}
	}
	if unrestricted {
		return s.statusRepo.ListByStatus(ctx, userID, status, limit, offset)
	}
	return s.statusRepo.ListByStatusVisibleToUser(ctx, userID, status, limit, offset)
}

// ReadingStatusCountsForPrincipal returns reading-status counts, scoped to
// visible books for non-admin principals.
func (s *UserContentService) ReadingStatusCountsForPrincipal(ctx context.Context, principal *AuthPrincipal) (map[string]int, error) {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if unrestricted {
		return s.ReadingStatusCounts(ctx, userID)
	}
	return s.statusRepo.CountByStatusVisibleToUser(ctx, userID)
}

// RecommendToContactForPrincipal creates a personal recommendation only when
// the principal can view the target book.
func (s *UserContentService) RecommendToContactForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID, contactID int64, note string) (*models.PersonalRecommendation, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if bookID <= 0 {
		return nil, &ValidationError{Field: "bookId", Message: "must be a positive integer"}
	}
	if contactID <= 0 {
		return nil, &ValidationError{Field: "contactId", Message: "must be a positive integer"}
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	if err := s.requireContactExists(ctx, contactID); err != nil {
		return nil, err
	}
	return s.recommendToContactValidated(ctx, userID, bookID, contactID, note)
}

// GetPersonalRecommendationForPrincipal retrieves an owned recommendation only
// when its book is visible to the principal.
func (s *UserContentService) GetPersonalRecommendationForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) (*models.PersonalRecommendation, error) {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if unrestricted {
		return s.GetPersonalRecommendation(ctx, userID, id)
	}
	return s.personalRecRepo.GetByIDVisibleToUser(ctx, userID, id)
}

// ListRecommendationsForBookForPrincipal returns owned personal
// recommendations for a book only when the book is visible to the principal.
func (s *UserContentService) ListRecommendationsForBookForPrincipal(ctx context.Context, principal *AuthPrincipal, bookID int64) ([]models.PersonalRecommendation, error) {
	userID, _, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if err := s.requireBookVisibleForPrincipal(ctx, principal, bookID); err != nil {
		return nil, err
	}
	return s.personalRecRepo.ListByBookID(ctx, userID, bookID)
}

// ListRecommendationsForContactForPrincipal returns owned personal
// recommendations for a contact, scoped to visible books for non-admin
// principals.
func (s *UserContentService) ListRecommendationsForContactForPrincipal(ctx context.Context, principal *AuthPrincipal, contactID int64) ([]models.PersonalRecommendation, error) {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return nil, err
	}
	if err := s.requireContactExists(ctx, contactID); err != nil {
		return nil, err
	}
	if unrestricted {
		return s.personalRecRepo.ListByContactID(ctx, userID, contactID)
	}
	return s.personalRecRepo.ListByContactIDVisibleToUser(ctx, userID, contactID)
}

// DeletePersonalRecommendationForPrincipal deletes an owned recommendation only
// when its book is visible to the principal.
func (s *UserContentService) DeletePersonalRecommendationForPrincipal(ctx context.Context, principal *AuthPrincipal, id int64) error {
	userID, unrestricted, err := userContentScopeForPrincipal(principal)
	if err != nil {
		return err
	}
	if !unrestricted {
		if _, err := s.personalRecRepo.GetByIDVisibleToUser(ctx, userID, id); err != nil {
			return err
		}
	}
	return s.personalRecRepo.Delete(ctx, userID, id)
}

// SetRating validates the rating value and upserts a rating for the given user and book.
func (s *UserContentService) SetRating(ctx context.Context, userID, bookID int64, rating int) (*models.UserRating, error) {
	if rating < 1 || rating > 5 {
		return nil, &ValidationError{Field: "rating", Message: "must be between 1 and 5"}
	}
	if err := s.requireBookExists(ctx, bookID); err != nil {
		return nil, err
	}
	return s.setRatingValidated(ctx, userID, bookID, rating)
}

func (s *UserContentService) setRatingValidated(ctx context.Context, userID, bookID int64, rating int) (*models.UserRating, error) {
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
	return s.setReviewValidated(ctx, userID, bookID, reviewText, containsSpoilers)
}

func (s *UserContentService) setReviewValidated(ctx context.Context, userID, bookID int64, reviewText string, containsSpoilers bool) (*models.UserReview, error) {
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
	return s.setReadingStatusValidated(ctx, userID, bookID, status)
}

func (s *UserContentService) setReadingStatusValidated(ctx context.Context, userID, bookID int64, status string) (*models.ReadingStatus, error) {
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
	return s.recommendToContactValidated(ctx, userID, bookID, contactID, note)
}

func (s *UserContentService) recommendToContactValidated(ctx context.Context, userID, bookID, contactID int64, note string) (*models.PersonalRecommendation, error) {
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

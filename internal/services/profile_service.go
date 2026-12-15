package services

import (
	"context"
	"errors"
	"strings"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// ErrLastInstanceAdmin is returned when deactivating OR deleting an account
// would remove the last active instance admin, leaving the instance with no
// administrator. The API layer maps this to HTTP 409 Conflict for both paths.
var ErrLastInstanceAdmin = errors.New("cannot remove the last active instance admin")

// ProfileView is the authenticated user's profile plus resolved preferences.
type ProfileView struct {
	User        UserView
	Preferences models.UserPreferences
}

// UpdateProfileInput carries optional profile and preference updates. A nil
// field is left untouched; a non-nil preferences pointer replaces that whole
// namespace.
type UpdateProfileInput struct {
	DisplayName             *string
	NotificationPreferences *models.NotificationPreferences
	ReadingPreferences      *models.ReadingPreferences
}

// ProfileExport is a full export of a user's profile and owned content.
type ProfileExport struct {
	ExportedAt        models.UnixTime
	Profile           ProfileView
	Ratings           []models.UserRating
	Reviews           []models.UserReview
	ReadingStatus     []models.ReadingStatus
	KOReaderPositions []models.KOReaderPositionExport
	UploadSessions    []models.UploadSession
}

// ProfileService owns per-user profile reads/updates, data export, and account
// deactivation.
type ProfileService struct {
	userRepo          *db.UserRepository
	preferenceRepo    *db.UserPreferenceRepository
	ratingRepo        *db.UserRatingRepository
	reviewRepo        *db.UserReviewRepository
	readingStatusRepo *db.ReadingStatusRepository
	uploadSessionRepo *db.UploadSessionRepository
	now               func() models.UnixTime
}

// NewProfileService returns a ProfileService backed by the given repositories.
func NewProfileService(
	userRepo *db.UserRepository,
	preferenceRepo *db.UserPreferenceRepository,
	ratingRepo *db.UserRatingRepository,
	reviewRepo *db.UserReviewRepository,
	readingStatusRepo *db.ReadingStatusRepository,
) *ProfileService {
	return &ProfileService{
		userRepo:          userRepo,
		preferenceRepo:    preferenceRepo,
		ratingRepo:        ratingRepo,
		reviewRepo:        reviewRepo,
		readingStatusRepo: readingStatusRepo,
		now:               models.Now,
	}
}

// WithUploadSessions includes private upload metadata in the owner's export.
func (s *ProfileService) WithUploadSessions(repo *db.UploadSessionRepository) *ProfileService {
	s.uploadSessionRepo = repo
	return s
}

// GetProfile returns the profile and resolved preferences for userID. A user
// with no stored preferences row gets models.DefaultUserPreferences(). Returns
// db.ErrNotFound when the user does not exist.
func (s *ProfileService) GetProfile(ctx context.Context, userID int64) (*ProfileView, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	prefs, err := s.loadPreferences(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &ProfileView{User: userView(*user), Preferences: prefs}, nil
}

// UpdateProfile applies the non-nil fields of input to the user's profile and
// preferences, then returns the updated profile. Preference namespaces are
// replaced wholesale. Returns a *ValidationError for an empty display name or an
// out-of-range theme / default book view; db.ErrNotFound when the user does not
// exist.
func (s *ProfileService) UpdateProfile(ctx context.Context, userID int64, input UpdateProfileInput) (*ProfileView, error) {
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	prefs, err := s.loadPreferences(ctx, userID)
	if err != nil {
		return nil, err
	}

	userDirty := false
	prefsDirty := false

	if input.DisplayName != nil {
		trimmed := strings.TrimSpace(*input.DisplayName)
		if trimmed == "" {
			return nil, &ValidationError{Field: "displayName", Message: "must not be empty"}
		}
		user.DisplayName = trimmed
		userDirty = true
	}

	if input.NotificationPreferences != nil {
		prefs.NotificationPreferences = *input.NotificationPreferences
		prefsDirty = true
	}

	if input.ReadingPreferences != nil {
		reading := *input.ReadingPreferences
		if !validTheme(reading.Theme) {
			return nil, &ValidationError{Field: "readingPreferences.theme", Message: "must be one of system, light, dark"}
		}
		if !validBookView(reading.DefaultBookView) {
			return nil, &ValidationError{Field: "readingPreferences.defaultBookView", Message: "must be one of grid, list"}
		}
		prefs.ReadingPreferences = reading
		prefsDirty = true
	}

	if userDirty && prefsDirty {
		if err := s.userRepo.UpdateProfileAndPreferences(ctx, user, &prefs); err != nil {
			return nil, err
		}
	} else if userDirty {
		if err := s.userRepo.Update(ctx, user); err != nil {
			return nil, err
		}
	} else if prefsDirty {
		if err := s.preferenceRepo.Upsert(ctx, userID, &prefs); err != nil {
			return nil, err
		}
	}

	// Re-read the stored preferences rather than reusing the in-memory `prefs`:
	// preferenceRepo.Upsert clobbers prefs.CreatedAt to now even on the UPDATE
	// branch (the on-disk created_at is correctly preserved via the omitted
	// ON CONFLICT SET-list), so composing from `prefs` would lie about createdAt
	// for any update to a pre-existing row. loadPreferences returns the stored
	// row when present and models.DefaultUserPreferences() (zero/null timestamps)
	// when absent, so this is correct for both the "row exists" and
	// "display-name-only, no prefs row" cases.
	resolved, err := s.loadPreferences(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &ProfileView{User: userView(*user), Preferences: resolved}, nil
}

// ExportData returns a full export of the user's profile and owned content
// (ratings, reviews, reading status, KOReader positions, and upload history). Empty collections are returned as empty
// (non-nil) slices. Returns db.ErrNotFound when the user does not exist.
func (s *ProfileService) ExportData(ctx context.Context, userID int64) (*ProfileExport, error) {
	profile, err := s.GetProfile(ctx, userID)
	if err != nil {
		return nil, err
	}

	ratings, err := s.ratingRepo.ListAllByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	reviews, err := s.reviewRepo.ListAllByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	readingStatus, err := s.readingStatusRepo.ListAllByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	positions, err := s.readingStatusRepo.ExportKOReaderPositions(ctx, userID)
	if err != nil {
		return nil, err
	}
	var uploads []models.UploadSession
	if s.uploadSessionRepo != nil {
		uploads, err = s.uploadSessionRepo.ListOwned(ctx, userID)
		if err != nil {
			return nil, err
		}
	}

	if ratings == nil {
		ratings = []models.UserRating{}
	}
	if reviews == nil {
		reviews = []models.UserReview{}
	}
	if readingStatus == nil {
		readingStatus = []models.ReadingStatus{}
	}
	if uploads == nil {
		uploads = []models.UploadSession{}
	}

	return &ProfileExport{
		ExportedAt:        s.now(),
		Profile:           *profile,
		Ratings:           ratings,
		Reviews:           reviews,
		ReadingStatus:     readingStatus,
		KOReaderPositions: positions,
		UploadSessions:    uploads,
	}, nil
}

// DeactivateAccount disables the user and revokes every active session in one
// transaction. It is idempotent: a user already disabled or deleted returns nil
// after ensuring any still-active sessions are revoked. If the user is the last
// active instance admin, it returns ErrLastInstanceAdmin and makes no changes.
// Returns db.ErrNotFound when the user does not exist.
//
// The last-admin guard runs inside
// UserRepository.DeactivateAndRevokeSessionsGuardingLastActiveAdmin's
// serializable transaction so concurrent admin deactivations cannot both leave
// the instance without an active administrator.
func (s *ProfileService) DeactivateAccount(ctx context.Context, userID int64) error {
	result, err := s.userRepo.DeactivateAndRevokeSessionsGuardingLastActiveAdmin(ctx, userID, s.now())
	if err != nil {
		return err
	}
	if result.LastActiveAdminBlocked {
		return ErrLastInstanceAdmin
	}
	return nil
}

// DeleteAccount performs a GDPR right-to-erasure hard delete of the user using
// the anonymize-tombstone model: in one serializable transaction the users row
// is kept but anonymized (status='deleted', display name replaced, email/avatar
// nulled) and every per-user content row is erased. It is idempotent: a user
// already 'deleted' returns nil with no further changes. If the user is the
// last active instance admin, it returns ErrLastInstanceAdmin and erases
// nothing (the whole transaction rolls back). Returns db.ErrNotFound when the
// user does not exist.
//
// The last-admin guard runs inside
// UserRepository.PurgeAndTombstoneAccountGuardingLastActiveAdmin's serializable
// transaction so concurrent admin self-erasures cannot both leave the instance
// without an active administrator.
func (s *ProfileService) DeleteAccount(ctx context.Context, userID int64) error {
	result, err := s.userRepo.PurgeAndTombstoneAccountGuardingLastActiveAdmin(ctx, userID, s.now())
	if err != nil {
		return err
	}
	if result.LastActiveAdminBlocked {
		return ErrLastInstanceAdmin
	}
	return nil
}

// loadPreferences returns the user's stored preferences, falling back to
// models.DefaultUserPreferences() when the user has no preferences row.
func (s *ProfileService) loadPreferences(ctx context.Context, userID int64) (models.UserPreferences, error) {
	prefs, err := s.preferenceRepo.Get(ctx, userID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return models.DefaultUserPreferences(), nil
		}
		return models.UserPreferences{}, err
	}
	return *prefs, nil
}

func validTheme(theme string) bool {
	switch theme {
	case models.PreferenceThemeSystem, models.PreferenceThemeLight, models.PreferenceThemeDark:
		return true
	default:
		return false
	}
}

func validBookView(view string) bool {
	switch view {
	case models.PreferenceBookViewGrid, models.PreferenceBookViewList:
		return true
	default:
		return false
	}
}

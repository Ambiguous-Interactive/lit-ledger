package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// UserPreferenceRepository provides database operations for per-user
// preferences. Each user has at most one row in user_preferences; a missing row
// means the user has never written preferences and the service layer resolves
// them to models.DefaultUserPreferences().
type UserPreferenceRepository struct {
	db *DB
}

type sqlContextExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// NewUserPreferenceRepository returns a UserPreferenceRepository backed by the given DB.
func NewUserPreferenceRepository(db *DB) *UserPreferenceRepository {
	return &UserPreferenceRepository{db: db}
}

// Get returns the stored preferences for userID, or ErrNotFound when the user
// has no preferences row. The two JSON TEXT columns are unmarshalled into the
// typed sub-structs.
func (r *UserPreferenceRepository) Get(ctx context.Context, userID int64) (*models.UserPreferences, error) {
	if err := requirePositiveUserID("user preference repository", userID); err != nil {
		return nil, err
	}

	query := r.db.Dialect().RewritePlaceholders(
		`SELECT notification_preferences, reading_preferences, created_at, updated_at
		FROM user_preferences WHERE user_id = ?`)

	var (
		notificationJSON string
		readingJSON      string
		prefs            models.UserPreferences
	)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, userID).Scan(
		&notificationJSON, &readingJSON, &prefs.CreatedAt, &prefs.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning user preferences for user %d: %w", userID, err)
	}

	defaults := models.DefaultUserPreferences()
	prefs.NotificationPreferences = defaults.NotificationPreferences
	prefs.ReadingPreferences = defaults.ReadingPreferences

	if err := json.Unmarshal([]byte(notificationJSON), &prefs.NotificationPreferences); err != nil {
		return nil, fmt.Errorf("unmarshalling notification preferences for user %d: %w", userID, err)
	}
	if err := json.Unmarshal([]byte(readingJSON), &prefs.ReadingPreferences); err != nil {
		return nil, fmt.Errorf("unmarshalling reading preferences for user %d: %w", userID, err)
	}
	return &prefs, nil
}

// Upsert writes the complete preference document for userID. created_at is set
// to now on insert and preserved on conflict (the ON CONFLICT SET-list omits
// created_at); updated_at is set to now on every call. The two sub-structs are
// marshalled to JSON TEXT. After the write, prefs.UpdatedAt is set to now so
// the caller's in-memory struct reflects the persisted updated_at; prefs.CreatedAt
// is set to now as well (it diverges from the on-disk value on the UPDATE branch,
// matching the documented UserRatingRepository.Upsert behavior — re-fetch via Get
// when the persisted created_at is required).
func (r *UserPreferenceRepository) Upsert(ctx context.Context, userID int64, prefs *models.UserPreferences) error {
	if err := requirePositiveUserID("user preference repository", userID); err != nil {
		return err
	}
	return upsertUserPreferences(ctx, r.db.Dialect(), r.db.Writer(), userID, prefs)
}

func upsertUserPreferences(ctx context.Context, d dialect.Dialect, execer sqlContextExecutor, userID int64, prefs *models.UserPreferences) error {
	if prefs == nil {
		return fmt.Errorf("user preferences is nil")
	}

	notificationJSON, err := json.Marshal(prefs.NotificationPreferences)
	if err != nil {
		return fmt.Errorf("marshalling notification preferences for user %d: %w", userID, err)
	}
	readingJSON, err := json.Marshal(prefs.ReadingPreferences)
	if err != nil {
		return fmt.Errorf("marshalling reading preferences for user %d: %w", userID, err)
	}

	now := models.Now()
	prefs.CreatedAt = now
	prefs.UpdatedAt = now

	query := d.RewritePlaceholders(
		`INSERT INTO user_preferences (user_id, notification_preferences, reading_preferences, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		` + d.OnConflictDoUpdate(" (user_id)", `
			notification_preferences = excluded.notification_preferences,
			reading_preferences = excluded.reading_preferences,
			updated_at = excluded.updated_at`))
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and preference fields are still bound as parameters
	_, err = execer.ExecContext(ctx,
		query,
		userID,
		string(notificationJSON),
		string(readingJSON),
		prefs.CreatedAt,
		prefs.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upserting user preferences for user %d: %w", userID, err)
	}
	return nil
}

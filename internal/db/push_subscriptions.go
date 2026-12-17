package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// PushSubscriptionRepository provides database operations for web push subscriptions.
type PushSubscriptionRepository struct {
	db *DB
}

const pushEnabledSubscriptionSelectSQL = `
		SELECT ps.id, ps.endpoint, ps.key_p256dh, ps.key_auth, ps.user_agent, ps.created_at
		FROM push_subscriptions ps
		JOIN users u ON u.id = ps.user_id AND u.status = ?
		LEFT JOIN user_preferences up ON up.user_id = ps.user_id
		WHERE `

// NewPushSubscriptionRepository returns a PushSubscriptionRepository backed by the given DB.
func NewPushSubscriptionRepository(db *DB) *PushSubscriptionRepository {
	return &PushSubscriptionRepository{db: db}
}

// Create inserts a new push subscription owned by the given user and returns
// its ID. A non-positive userID is rejected before any DB access so a
// subscription is never written without an owner.
func (r *PushSubscriptionRepository) Create(ctx context.Context, sub *models.PushSubscription, userID int64) (int64, error) {
	if err := requirePositiveUserID("push subscription repository", userID); err != nil {
		return 0, err
	}
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return 0, err
	}
	sub.CreatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO push_subscriptions (endpoint, key_p256dh, key_auth, user_agent, user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; subscription fields and user id are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		sub.Endpoint,
		sub.KeyP256dh,
		sub.KeyAuth,
		nullString(sub.UserAgent),
		userID,
		sub.CreatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting push subscription: %w", err)
	}

	sub.ID = id
	return id, nil
}

// GetByEndpoint retrieves a single push subscription by its endpoint URL.
func (r *PushSubscriptionRepository) GetByEndpoint(ctx context.Context, endpoint string) (*models.PushSubscription, error) {
	var sub models.PushSubscription
	var userAgent sql.NullString

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, endpoint, key_p256dh, key_auth, user_agent, created_at
		FROM push_subscriptions WHERE endpoint = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; endpoint is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, endpoint).Scan(
		&sub.ID, &sub.Endpoint, &sub.KeyP256dh, &sub.KeyAuth, &userAgent, &sub.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning push subscription: %w", err)
	}

	sub.UserAgent = userAgent.String
	return &sub, nil
}

// List retrieves all push subscriptions ordered by creation time descending.
func (r *PushSubscriptionRepository) List(ctx context.Context) ([]models.PushSubscription, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, endpoint, key_p256dh, key_auth, user_agent, created_at
		FROM push_subscriptions ORDER BY created_at DESC, id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing push subscriptions: %w", err)
	}
	defer rows.Close()

	var subs []models.PushSubscription
	for rows.Next() {
		var sub models.PushSubscription
		var userAgent sql.NullString

		if err := rows.Scan(
			&sub.ID, &sub.Endpoint, &sub.KeyP256dh, &sub.KeyAuth, &userAgent, &sub.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning push subscription row: %w", err)
		}

		sub.UserAgent = userAgent.String
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating push subscription rows: %w", err)
	}
	return subs, nil
}

// ListPushEnabled retrieves subscriptions owned by active users whose push
// notification preference is enabled. A missing preference row, or a legacy
// preference document without pushEnabled, resolves to the default enabled
// value from models.DefaultNotificationPreferences.
func (r *PushSubscriptionRepository) ListPushEnabled(ctx context.Context) ([]models.PushSubscription, error) {
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(pushEnabledSubscriptionSelectSQL + pushEnabledPreferencePredicate(r.db.Dialect(), "up") + `
		ORDER BY ps.created_at DESC, ps.id DESC`)
	//#nosec G701 -- query is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; status is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, models.UserStatusActive)
	if err != nil {
		return nil, fmt.Errorf("listing push-enabled subscriptions: %w", err)
	}
	defer rows.Close()

	var subs []models.PushSubscription
	for rows.Next() {
		var sub models.PushSubscription
		var userAgent sql.NullString

		if err := rows.Scan(
			&sub.ID, &sub.Endpoint, &sub.KeyP256dh, &sub.KeyAuth, &userAgent, &sub.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning push-enabled subscription row: %w", err)
		}

		sub.UserAgent = userAgent.String
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating push-enabled subscription rows: %w", err)
	}
	return subs, nil
}

// ListPushEnabledForNotification retrieves subscriptions owned by active users
// whose push notification preference is enabled and who are in the delivery
// audience for the notification. SYSTEM notifications (nil libraryID) are sent
// only to active instance admins; library-scoped notifications are sent to
// active instance admins and active members of the target library.
func (r *PushSubscriptionRepository) ListPushEnabledForNotification(ctx context.Context, libraryID *int64) ([]models.PushSubscription, error) {
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return nil, err
	}
	audiencePredicate, audienceArgs, err := notificationDeliveryAudiencePredicate("u", libraryID)
	if err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(pushEnabledSubscriptionSelectSQL + pushEnabledPreferencePredicate(r.db.Dialect(), "up") + `
			AND ` + audiencePredicate + `
		ORDER BY ps.created_at DESC, ps.id DESC`)
	args := append([]any{models.UserStatusActive}, audienceArgs...)
	//#nosec G701 -- query is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; status and audience values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing notification-audience push subscriptions: %w", err)
	}
	defer rows.Close()

	var subs []models.PushSubscription
	for rows.Next() {
		var sub models.PushSubscription
		var userAgent sql.NullString

		if err := rows.Scan(
			&sub.ID, &sub.Endpoint, &sub.KeyP256dh, &sub.KeyAuth, &userAgent, &sub.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning notification-audience push subscription row: %w", err)
		}

		sub.UserAgent = userAgent.String
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating notification-audience push subscription rows: %w", err)
	}
	return subs, nil
}

// ListByUser retrieves the push subscriptions owned by the given user, ordered
// by creation time descending. The global List is retained for the system
// broadcast path; this scoped variant backs the per-user subscription listing.
func (r *PushSubscriptionRepository) ListByUser(ctx context.Context, userID int64) ([]models.PushSubscription, error) {
	if err := requirePositiveUserID("push subscription repository", userID); err != nil {
		return nil, err
	}
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, endpoint, key_p256dh, key_auth, user_agent, created_at
		FROM push_subscriptions WHERE user_id = ? ORDER BY created_at DESC, id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing push subscriptions by user: %w", err)
	}
	defer rows.Close()

	var subs []models.PushSubscription
	for rows.Next() {
		var sub models.PushSubscription
		var userAgent sql.NullString

		if err := rows.Scan(
			&sub.ID, &sub.Endpoint, &sub.KeyP256dh, &sub.KeyAuth, &userAgent, &sub.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning push subscription row: %w", err)
		}

		sub.UserAgent = userAgent.String
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating push subscription rows: %w", err)
	}
	return subs, nil
}

// Delete removes a push subscription by ID.
func (r *PushSubscriptionRepository) Delete(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM push_subscriptions WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting push subscription: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("push subscription %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteByEndpoint removes a push subscription by its endpoint URL.
func (r *PushSubscriptionRepository) DeleteByEndpoint(ctx context.Context, endpoint string) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM push_subscriptions WHERE endpoint = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; endpoint is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, endpoint)
	if err != nil {
		return fmt.Errorf("deleting push subscription by endpoint: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("push subscription endpoint %q: %w", endpoint, ErrNotFound)
	}
	return nil
}

// DeleteByEndpointAndUser removes a push subscription by its endpoint URL,
// scoped to the owning user. It returns ErrNotFound when no row matches both
// the endpoint and the user, so one user cannot delete another user's
// subscription. The global DeleteByEndpoint is retained for the system
// stale-subscription cleanup and re-subscribe-replace paths.
func (r *PushSubscriptionRepository) DeleteByEndpointAndUser(ctx context.Context, endpoint string, userID int64) error {
	if err := requirePositiveUserID("push subscription repository", userID); err != nil {
		return err
	}
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM push_subscriptions WHERE endpoint = ? AND user_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; endpoint and user id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, endpoint, userID)
	if err != nil {
		return fmt.Errorf("deleting push subscription by endpoint and user: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("push subscription endpoint %q for user %d: %w", endpoint, userID, ErrNotFound)
	}
	return nil
}

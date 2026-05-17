package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// PushSubscriptionRepository provides database operations for web push subscriptions.
type PushSubscriptionRepository struct {
	db *DB
}

// NewPushSubscriptionRepository returns a PushSubscriptionRepository backed by the given DB.
func NewPushSubscriptionRepository(db *DB) *PushSubscriptionRepository {
	return &PushSubscriptionRepository{db: db}
}

// Create inserts a new push subscription and returns its ID.
func (r *PushSubscriptionRepository) Create(ctx context.Context, sub *models.PushSubscription) (int64, error) {
	sub.CreatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO push_subscriptions (endpoint, key_p256dh, key_auth, user_agent, created_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; subscription fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		sub.Endpoint,
		sub.KeyP256dh,
		sub.KeyAuth,
		nullString(sub.UserAgent),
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

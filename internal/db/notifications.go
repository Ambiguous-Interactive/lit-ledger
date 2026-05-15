package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// NotificationRepository provides database operations for notifications.
type NotificationRepository struct {
	db *DB
}

// NewNotificationRepository returns a NotificationRepository backed by the given DB.
func NewNotificationRepository(db *DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

// Create inserts a new notification and returns its ID.
func (r *NotificationRepository) Create(ctx context.Context, notification *models.Notification) (int64, error) {
	notification.CreatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO notifications (type, title, body, category, is_read, metadata, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; notification fields are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		notification.Type,
		notification.Title,
		nullString(notification.Body),
		notification.Category,
		boolToInt(notification.IsRead),
		nullString(notification.Metadata),
		notification.CreatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting notification: %w", err)
	}

	notification.ID = id
	return id, nil
}

// GetByID retrieves a single notification by ID.
func (r *NotificationRepository) GetByID(ctx context.Context, id int64) (*models.Notification, error) {
	var n models.Notification
	var body, metadata sql.NullString
	var isReadInt int64

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, type, title, body, category, is_read, metadata, created_at
		FROM notifications WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
		&n.ID, &n.Type, &n.Title, &body, &n.Category, &isReadInt, &metadata, &n.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning notification: %w", err)
	}

	n.Body = body.String
	n.Metadata = metadata.String
	n.IsRead = isReadInt != 0
	return &n, nil
}

// List retrieves notifications with pagination, newest first. If unreadOnly is
// true, only unread notifications are returned.
func (r *NotificationRepository) List(ctx context.Context, limit, offset int, unreadOnly bool) ([]models.Notification, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	countQuery := `SELECT COUNT(*)
		FROM notifications`
	query := `SELECT id, type, title, body, category, is_read, metadata, created_at
		FROM notifications`
	args := []any{}

	if unreadOnly {
		countQuery += ` WHERE is_read = 0`
		query += ` WHERE is_read = 0`
	}

	countQuery = r.db.Dialect().RewritePlaceholders(countQuery)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting notifications for list (limit=%d offset=%d unreadOnly=%t): %w", limit, offset, unreadOnly, err)
	}

	query += ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	query = r.db.Dialect().RewritePlaceholders(query)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing notifications (limit=%d offset=%d unreadOnly=%t): %w", limit, offset, unreadOnly, err)
	}
	defer rows.Close()

	var notifications []models.Notification
	for rows.Next() {
		var n models.Notification
		var body, metadata sql.NullString
		var isReadInt int64

		if err := rows.Scan(
			&n.ID, &n.Type, &n.Title, &body, &n.Category, &isReadInt, &metadata, &n.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning notification row: %w", err)
		}

		n.Body = body.String
		n.Metadata = metadata.String
		n.IsRead = isReadInt != 0
		notifications = append(notifications, n)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating notification rows: %w", err)
	}
	return notifications, total, nil
}

// UnreadCount returns the number of unread notifications.
func (r *NotificationRepository) UnreadCount(ctx context.Context) (int, error) {
	var count int
	query := r.db.Dialect().RewritePlaceholders(`SELECT COUNT(*) FROM notifications WHERE is_read = 0`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	err := r.db.Reader().QueryRowContext(ctx, query).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting unread notifications: %w", err)
	}
	return count, nil
}

// MarkAsRead sets is_read=1 for the notification with the given ID.
func (r *NotificationRepository) MarkAsRead(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders(`UPDATE notifications SET is_read = 1 WHERE id = ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("marking notification as read: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("notification %d: %w", id, ErrNotFound)
	}
	return nil
}

// MarkAllAsRead sets is_read=1 for all unread notifications.
func (r *NotificationRepository) MarkAllAsRead(ctx context.Context) error {
	query := r.db.Dialect().RewritePlaceholders(`UPDATE notifications SET is_read = 1 WHERE is_read = 0`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	_, err := r.db.Writer().ExecContext(ctx, query)
	if err != nil {
		return fmt.Errorf("marking all notifications as read: %w", err)
	}
	return nil
}

// Delete removes a notification by ID.
func (r *NotificationRepository) Delete(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM notifications WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting notification: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("notification %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteOlderThan removes all notifications created before the given timestamp
// and returns the number of deleted rows.
func (r *NotificationRepository) DeleteOlderThan(ctx context.Context, before models.UnixTime) (int64, error) {
	query := r.db.Dialect().RewritePlaceholders(`DELETE FROM notifications WHERE created_at < ?`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; cutoff timestamp is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, before)
	if err != nil {
		return 0, fmt.Errorf("deleting old notifications: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("getting rows affected: %w", err)
	}
	return affected, nil
}

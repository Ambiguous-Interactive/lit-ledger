package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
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
//
// Notifications are library-scoped broadcast rows: notification.LibraryID nil
// persists a SYSTEM notification (instance-admin-only); a non-nil value scopes
// the notification to that library's active members. Per-user read and hidden
// state live in join tables, not on the notification row. The is_read column is
// still written (at its zero/default value) for old-binary rolling-deploy
// compatibility, but it is vestigial for new reads — the per-user read paths
// derive IsRead via a LEFT JOIN and ignore the global column. Create persists
// whatever LibraryID is on the model; there are no production producers yet, so
// there is no creation site to thread a library id through here.
func (r *NotificationRepository) Create(ctx context.Context, notification *models.Notification) (int64, error) {
	notification.CreatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO notifications (type, title, body, category, is_read, library_id, metadata, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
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
		nullInt64Ptr(notification.LibraryID),
		nullString(notification.Metadata),
		notification.CreatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting notification: %w", err)
	}

	notification.ID = id
	return id, nil
}

// GetByID retrieves a single notification by ID with the IsRead flag computed
// for the given user via a LEFT JOIN on notification_read_state. The global
// is_read column is ignored for this per-user read.
//
// When unrestricted is false the caller only sees a notification scoped to a
// library they are an active member of; SYSTEM notifications (NULL library_id)
// and other libraries' notifications behave as ErrNotFound. When unrestricted
// is true (instance admin) every notification is visible.
func (r *NotificationRepository) GetByID(ctx context.Context, userID int64, unrestricted bool, id int64) (*models.Notification, error) {
	if err := requirePositiveUserID("NotificationRepository.GetByID", userID); err != nil {
		return nil, err
	}

	var n models.Notification
	var body, metadata sql.NullString
	var libraryID, readState sql.NullInt64

	query := `
		SELECT n.id, n.type, n.title, n.body, n.category, n.library_id, n.metadata, n.created_at, nrs.user_id
		FROM notifications n
		LEFT JOIN notification_read_state nrs
			ON nrs.notification_id = n.id AND nrs.user_id = ?
		LEFT JOIN notification_hidden_state nhs
			ON nhs.notification_id = n.id AND nhs.user_id = ?
		WHERE n.id = ? AND nhs.user_id IS NULL`
	args := []any{userID, userID, id}
	if !unrestricted {
		query += ` AND ` + libraryVisibleToUserCondition("n.library_id")
		args = appendLibraryVisibleToUserArgs(args, userID)
	}
	query = r.db.Dialect().RewritePlaceholders(query)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id, id and membership roles are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, args...).Scan(
		&n.ID, &n.Type, &n.Title, &body, &n.Category, &libraryID, &metadata, &n.CreatedAt, &readState,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning notification: %w", err)
	}

	n.Body = body.String
	n.LibraryID = notificationLibraryIDPtr(libraryID)
	n.Metadata = metadata.String
	n.IsRead = readState.Valid
	return &n, nil
}

// List retrieves notifications with pagination, newest first, with the IsRead
// flag computed per user via a LEFT JOIN on notification_read_state. Hidden
// notifications are excluded for the given user. If unreadOnly is true, only
// visible notifications the given user has not read are returned (no read-state
// row for that user).
//
// When unrestricted is false the result is restricted to notifications scoped
// to a library the user is an active member of (SYSTEM/NULL and other
// libraries' notifications are excluded by the membership EXISTS); when
// unrestricted is true (instance admin) every notification is in scope.
func (r *NotificationRepository) List(ctx context.Context, userID int64, unrestricted bool, limit, offset int, unreadOnly bool) ([]models.Notification, int, error) {
	if err := requirePositiveUserID("NotificationRepository.List", userID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePagination(limit, offset)

	countQuery := `SELECT COUNT(*)
		FROM notifications n
		LEFT JOIN notification_read_state nrs
			ON nrs.notification_id = n.id AND nrs.user_id = ?
		LEFT JOIN notification_hidden_state nhs
			ON nhs.notification_id = n.id AND nhs.user_id = ?
		WHERE nhs.user_id IS NULL`
	query := `SELECT n.id, n.type, n.title, n.body, n.category, n.library_id, n.metadata, n.created_at, nrs.user_id
		FROM notifications n
		LEFT JOIN notification_read_state nrs
			ON nrs.notification_id = n.id AND nrs.user_id = ?
		LEFT JOIN notification_hidden_state nhs
			ON nhs.notification_id = n.id AND nhs.user_id = ?
		WHERE nhs.user_id IS NULL`
	countArgs := []any{userID, userID}
	listArgs := []any{userID, userID}

	if unreadOnly {
		countQuery += ` AND nrs.user_id IS NULL`
		query += ` AND nrs.user_id IS NULL`
	}

	if !unrestricted {
		visibility := ` AND ` + libraryVisibleToUserCondition("n.library_id")
		countQuery += visibility
		query += visibility
		countArgs = appendLibraryVisibleToUserArgs(countArgs, userID)
		listArgs = appendLibraryVisibleToUserArgs(listArgs, userID)
	}

	countQuery = r.db.Dialect().RewritePlaceholders(countQuery)
	var total int
	//#nosec G701 -- countQuery is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and membership roles are still bound as parameters
	if err := r.db.Reader().QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting notifications for list (userID=%d limit=%d offset=%d unreadOnly=%t): %w", userID, limit, offset, unreadOnly, err)
	}

	query += ` ORDER BY n.created_at DESC, n.id DESC LIMIT ? OFFSET ?`
	listArgs = append(listArgs, limit, offset)
	query = r.db.Dialect().RewritePlaceholders(query)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; pagination values, user id and membership roles are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing notifications (userID=%d limit=%d offset=%d unreadOnly=%t): %w", userID, limit, offset, unreadOnly, err)
	}
	defer rows.Close()

	var notifications []models.Notification
	for rows.Next() {
		var n models.Notification
		var body, metadata sql.NullString
		var libraryID, readState sql.NullInt64

		if err := rows.Scan(
			&n.ID, &n.Type, &n.Title, &body, &n.Category, &libraryID, &metadata, &n.CreatedAt, &readState,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning notification row: %w", err)
		}

		n.Body = body.String
		n.LibraryID = notificationLibraryIDPtr(libraryID)
		n.Metadata = metadata.String
		n.IsRead = readState.Valid
		notifications = append(notifications, n)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating notification rows: %w", err)
	}
	return notifications, total, nil
}

func notificationLibraryIDPtr(libraryID sql.NullInt64) *int64 {
	if !libraryID.Valid {
		return nil
	}
	normalized := models.NormalizeLibraryIDForRead(libraryID.Int64)
	return &normalized
}

// EventVisibleToUser reports whether a notification event naming notification
// id may be written to a live /api/events stream for userID. Unlike the regular
// principal read path, this delivery-time probe re-checks active user status
// and current instance-admin/library membership from the database so a
// long-lived SSE connection cannot keep receiving notification frames after the
// account or grant is revoked.
func (r *NotificationRepository) EventVisibleToUser(ctx context.Context, userID, id int64) (bool, error) {
	if err := requirePositiveUserID("NotificationRepository.EventVisibleToUser", userID); err != nil {
		return false, err
	}
	query := `
		SELECT 1
		FROM notifications n
		JOIN users u ON u.id = ? AND u.status = ?
		WHERE n.id = ?
			AND (
				EXISTS (
					SELECT 1 FROM instance_admins ia
					WHERE ia.user_id = u.id
				)
				OR (
					n.library_id IS NOT NULL
					AND ` + libraryVisibleToUserCondition("n.library_id") + `
				)
			)`
	args := appendLibraryVisibleToUserArgs([]any{userID, models.UserStatusActive, id}, userID)
	query = r.db.Dialect().RewritePlaceholders(query)
	var exists int
	//#nosec G701 -- query is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; ids, status, and membership roles are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, args...).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("checking notification event visibility for notification %d user %d: %w", id, userID, err)
	}
	return true, nil
}

// UnreadCount returns the number of visible notifications the given user has
// not read (no notification_read_state row for that user). When unrestricted is
// false the count is restricted to notifications scoped to a library the user
// is an active member of; when true (instance admin) every notification counts.
func (r *NotificationRepository) UnreadCount(ctx context.Context, userID int64, unrestricted bool) (int, error) {
	if err := requirePositiveUserID("NotificationRepository.UnreadCount", userID); err != nil {
		return 0, err
	}
	var count int
	query := `
		SELECT COUNT(*)
		FROM notifications n
		LEFT JOIN notification_read_state nrs
			ON nrs.notification_id = n.id AND nrs.user_id = ?
		LEFT JOIN notification_hidden_state nhs
			ON nhs.notification_id = n.id AND nhs.user_id = ?
		WHERE nrs.user_id IS NULL AND nhs.user_id IS NULL`
	args := []any{userID, userID}
	if !unrestricted {
		query += ` AND ` + libraryVisibleToUserCondition("n.library_id")
		args = appendLibraryVisibleToUserArgs(args, userID)
	}
	query = r.db.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id and membership roles are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, args...).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting unread notifications for user %d: %w", userID, err)
	}
	return count, nil
}

// MarkAsRead records that the given user has read the notification with the
// given ID. It verifies the notification exists AND is visible to the user
// (returning ErrNotFound wrapped with the id otherwise), then idempotently
// inserts a notification_read_state row (ON CONFLICT DO NOTHING), so calling it
// twice is a no-op rather than an error. When unrestricted is false a
// notification the user cannot see behaves as ErrNotFound — the INSERT...SELECT
// membership EXISTS prevents creating read state for (or probing the existence
// of) an invisible notification.
func (r *NotificationRepository) MarkAsRead(ctx context.Context, userID int64, unrestricted bool, id int64) error {
	if err := requirePositiveUserID("NotificationRepository.MarkAsRead", userID); err != nil {
		return err
	}

	query := `
		INSERT INTO notification_read_state (notification_id, user_id, read_at)
		SELECT n.id, ?, ?
		FROM notifications n
		LEFT JOIN notification_hidden_state nhs
			ON nhs.notification_id = n.id AND nhs.user_id = ?
		WHERE n.id = ? AND nhs.user_id IS NULL`
	args := []any{userID, models.Now(), userID, id}
	if !unrestricted {
		query += ` AND ` + libraryVisibleToUserCondition("n.library_id")
		args = appendLibraryVisibleToUserArgs(args, userID)
	}
	query += `
		` + r.db.Dialect().OnConflictDoNothing("")
	query = r.db.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id, user id, timestamp and membership roles are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("marking notification %d as read for user %d: %w", id, userID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		if err := r.notificationVisibleForUser(ctx, userID, unrestricted, id); err != nil {
			return err
		}
	}
	return nil
}

// MarkAllAsRead records that the given user has read every notification they
// have not yet read. Each insert is idempotent (ON CONFLICT DO NOTHING) and the
// INSERT...SELECT only targets notifications without an existing read_state row
// for the user, so already-read rows keep their original read_at. When
// unrestricted is false only notifications scoped to a library the user is an
// active member of are marked; SYSTEM/other-library notifications are skipped.
func (r *NotificationRepository) MarkAllAsRead(ctx context.Context, userID int64, unrestricted bool) error {
	if err := requirePositiveUserID("NotificationRepository.MarkAllAsRead", userID); err != nil {
		return err
	}

	query := `
		INSERT INTO notification_read_state (notification_id, user_id, read_at)
		SELECT n.id, ?, ?
		FROM notifications n
		LEFT JOIN notification_hidden_state nhs
			ON nhs.notification_id = n.id AND nhs.user_id = ?
		WHERE NOT EXISTS (
			SELECT 1 FROM notification_read_state nrs
			WHERE nrs.notification_id = n.id AND nrs.user_id = ?
		) AND nhs.user_id IS NULL`
	args := []any{userID, models.Now(), userID, userID}
	if !unrestricted {
		query += ` AND ` + libraryVisibleToUserCondition("n.library_id")
		args = appendLibraryVisibleToUserArgs(args, userID)
	}
	query += `
		` + r.db.Dialect().OnConflictDoNothing("")
	query = r.db.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id, timestamp and membership roles are still bound as parameters
	if _, err := r.db.Writer().ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("marking all notifications as read for user %d: %w", userID, err)
	}
	return nil
}

// notificationVisibleForUser returns ErrNotFound (wrapped with the id) when no
// notification row has the given id, when the given user has hidden it, or
// (when unrestricted is false) when the notification is not scoped to a library
// the user is an active member of. The membership EXISTS makes the existence
// probe return ErrNotFound for SYSTEM/other-library notifications so a
// non-member cannot distinguish "does not exist" from "not visible to me".
func (r *NotificationRepository) notificationVisibleForUser(ctx context.Context, userID int64, unrestricted bool, id int64) error {
	if err := requirePositiveUserID("NotificationRepository.notificationVisibleForUser", userID); err != nil {
		return err
	}
	query := `
		SELECT 1
		FROM notifications n
		LEFT JOIN notification_hidden_state nhs
			ON nhs.notification_id = n.id AND nhs.user_id = ?
		WHERE n.id = ? AND nhs.user_id IS NULL`
	args := []any{userID, id}
	if !unrestricted {
		query += ` AND ` + libraryVisibleToUserCondition("n.library_id")
		args = appendLibraryVisibleToUserArgs(args, userID)
	}
	query = r.db.Dialect().RewritePlaceholders(query)
	var exists int
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id, user id and membership roles are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, args...).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("notification %d: %w", id, ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("checking notification %d exists: %w", id, err)
	}
	return nil
}

// HideForUser hides a notification from the given user's notification views
// without deleting the shared broadcast row or any other user's state. When
// unrestricted is false a notification the user cannot see behaves as
// ErrNotFound — the membership EXISTS prevents creating hide state for (or
// probing the existence of) an invisible notification.
func (r *NotificationRepository) HideForUser(ctx context.Context, userID int64, unrestricted bool, id int64) error {
	if err := requirePositiveUserID("NotificationRepository.HideForUser", userID); err != nil {
		return err
	}
	query := `
		INSERT INTO notification_hidden_state (notification_id, user_id, hidden_at)
		SELECT n.id, ?, ?
		FROM notifications n
		LEFT JOIN notification_hidden_state nhs
			ON nhs.notification_id = n.id AND nhs.user_id = ?
		WHERE n.id = ? AND nhs.user_id IS NULL`
	args := []any{userID, models.Now(), userID, id}
	if !unrestricted {
		query += ` AND ` + libraryVisibleToUserCondition("n.library_id")
		args = appendLibraryVisibleToUserArgs(args, userID)
	}
	query += `
		` + r.db.Dialect().OnConflictDoNothing("")
	query = r.db.Dialect().RewritePlaceholders(query)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id, user id, timestamp and membership roles are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("hiding notification %d for user %d: %w", id, userID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		if err := r.notificationVisibleForUser(ctx, userID, unrestricted, id); err != nil {
			return err
		}
	}
	return nil
}

// DeleteGlobal removes a notification by ID for every user. Notifications are
// broadcast rows; this deletes the row for everyone and the per-user
// notification_read_state / notification_hidden_state rows cascade via the FK.
// Public user-facing delete flows must call HideForUser instead.
func (r *NotificationRepository) DeleteGlobal(ctx context.Context, id int64) error {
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
// and returns the number of deleted rows. This is a global retention purge:
// it deletes shared broadcast rows for everyone and cascades per-user read and
// hidden state through the FKs. Public user-facing delete flows must call
// HideForUser instead.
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

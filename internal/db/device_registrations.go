package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// DeviceRegistrationRepository provides database operations for mobile device registrations.
type DeviceRegistrationRepository struct {
	db *DB
}

const pushEnabledDeviceRegistrationSelectSQL = `
		SELECT dr.id, dr.device_token, dr.platform, dr.device_name, dr.sns_endpoint_arn, dr.created_at, dr.updated_at
		FROM device_registrations dr
		JOIN users u ON u.id = dr.user_id AND u.status = ?
		LEFT JOIN user_preferences up ON up.user_id = dr.user_id
		WHERE `

// NewDeviceRegistrationRepository returns a DeviceRegistrationRepository backed by the given DB.
func NewDeviceRegistrationRepository(db *DB) *DeviceRegistrationRepository {
	return &DeviceRegistrationRepository{db: db}
}

// Create inserts a new device registration owned by the given user and returns
// its ID. A non-positive userID is rejected before any DB access so a
// registration is never written without an owner.
func (r *DeviceRegistrationRepository) Create(ctx context.Context, reg *models.DeviceRegistration, userID int64) (int64, error) {
	if err := requirePositiveUserID("device registration repository", userID); err != nil {
		return 0, err
	}
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return 0, err
	}
	now := models.Now()
	reg.CreatedAt = now
	reg.UpdatedAt = now

	query := r.db.Dialect().RewritePlaceholders(`
		INSERT INTO device_registrations (device_token, platform, device_name, sns_endpoint_arn, user_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`)

	var id int64
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; device registration fields and user id are still bound as parameters
	err := r.db.Writer().QueryRowContext(ctx,
		query,
		reg.DeviceToken,
		reg.Platform,
		nullString(reg.DeviceName),
		nullString(reg.SNSEndpointARN),
		userID,
		reg.CreatedAt,
		reg.UpdatedAt,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("inserting device registration: %w", err)
	}

	reg.ID = id
	return id, nil
}

// GetByToken retrieves a single device registration by its device token.
func (r *DeviceRegistrationRepository) GetByToken(ctx context.Context, token string) (*models.DeviceRegistration, error) {
	var reg models.DeviceRegistration
	var deviceName, snsEndpointARN sql.NullString

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations WHERE device_token = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; token is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, token).Scan(
		&reg.ID, &reg.DeviceToken, &reg.Platform, &deviceName, &snsEndpointARN, &reg.CreatedAt, &reg.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning device registration: %w", err)
	}

	reg.DeviceName = deviceName.String
	reg.SNSEndpointARN = snsEndpointARN.String
	return &reg, nil
}

// GetByID retrieves a single device registration by its ID.
func (r *DeviceRegistrationRepository) GetByID(ctx context.Context, id int64) (*models.DeviceRegistration, error) {
	var reg models.DeviceRegistration
	var deviceName, snsEndpointARN sql.NullString

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	err := r.db.Reader().QueryRowContext(ctx, query, id).Scan(
		&reg.ID, &reg.DeviceToken, &reg.Platform, &deviceName, &snsEndpointARN, &reg.CreatedAt, &reg.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning device registration: %w", err)
	}

	reg.DeviceName = deviceName.String
	reg.SNSEndpointARN = snsEndpointARN.String
	return &reg, nil
}

// GetByIDForUser retrieves a single device registration by its ID, scoped to
// the owning user. It returns ErrNotFound when no row matches both the id and
// the user, so the SNS delete path can look up the endpoint ARN of a device
// without exposing another user's registration.
func (r *DeviceRegistrationRepository) GetByIDForUser(ctx context.Context, id, userID int64) (*models.DeviceRegistration, error) {
	if err := requirePositiveUserID("device registration repository", userID); err != nil {
		return nil, err
	}
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return nil, err
	}
	var reg models.DeviceRegistration
	var deviceName, snsEndpointARN sql.NullString

	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations WHERE id = ? AND user_id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id and user id are still bound as parameters
	err := r.db.Reader().QueryRowContext(ctx, query, id, userID).Scan(
		&reg.ID, &reg.DeviceToken, &reg.Platform, &deviceName, &snsEndpointARN, &reg.CreatedAt, &reg.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scanning device registration: %w", err)
	}

	reg.DeviceName = deviceName.String
	reg.SNSEndpointARN = snsEndpointARN.String
	return &reg, nil
}

// List retrieves all device registrations ordered by creation time descending.
func (r *DeviceRegistrationRepository) List(ctx context.Context) ([]models.DeviceRegistration, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations ORDER BY created_at DESC, id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter and contains no caller-controlled text
	rows, err := r.db.Reader().QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("listing device registrations: %w", err)
	}
	defer rows.Close()

	var regs []models.DeviceRegistration
	for rows.Next() {
		var reg models.DeviceRegistration
		var deviceName, snsEndpointARN sql.NullString

		if err := rows.Scan(
			&reg.ID, &reg.DeviceToken, &reg.Platform, &deviceName, &snsEndpointARN, &reg.CreatedAt, &reg.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning device registration row: %w", err)
		}

		reg.DeviceName = deviceName.String
		reg.SNSEndpointARN = snsEndpointARN.String
		regs = append(regs, reg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating device registration rows: %w", err)
	}
	return regs, nil
}

// ListPushEnabled retrieves device registrations owned by active users whose
// push notification preference is enabled. A missing preference row, or a
// legacy preference document without pushEnabled, resolves to the default
// enabled value from models.DefaultNotificationPreferences.
func (r *DeviceRegistrationRepository) ListPushEnabled(ctx context.Context) ([]models.DeviceRegistration, error) {
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(pushEnabledDeviceRegistrationSelectSQL + pushEnabledPreferencePredicate(r.db.Dialect(), "up") + `
		ORDER BY dr.created_at DESC, dr.id DESC`)
	//#nosec G701 -- query is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; status is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, models.UserStatusActive)
	if err != nil {
		return nil, fmt.Errorf("listing push-enabled device registrations: %w", err)
	}
	defer rows.Close()

	var regs []models.DeviceRegistration
	for rows.Next() {
		var reg models.DeviceRegistration
		var deviceName, snsEndpointARN sql.NullString

		if err := rows.Scan(
			&reg.ID, &reg.DeviceToken, &reg.Platform, &deviceName, &snsEndpointARN, &reg.CreatedAt, &reg.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning push-enabled device registration row: %w", err)
		}

		reg.DeviceName = deviceName.String
		reg.SNSEndpointARN = snsEndpointARN.String
		regs = append(regs, reg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating push-enabled device registration rows: %w", err)
	}
	return regs, nil
}

// ListPushEnabledForNotification retrieves device registrations owned by
// active users whose push notification preference is enabled and who are in the
// delivery audience for the notification. SYSTEM notifications (nil libraryID)
// are sent only to active instance admins; library-scoped notifications are
// sent to active instance admins and active members of the target library.
func (r *DeviceRegistrationRepository) ListPushEnabledForNotification(ctx context.Context, libraryID *int64) ([]models.DeviceRegistration, error) {
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return nil, err
	}
	audiencePredicate, audienceArgs, err := notificationDeliveryAudiencePredicate("u", libraryID)
	if err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(pushEnabledDeviceRegistrationSelectSQL + pushEnabledPreferencePredicate(r.db.Dialect(), "up") + `
			AND ` + audiencePredicate + `
		ORDER BY dr.created_at DESC, dr.id DESC`)
	args := append([]any{models.UserStatusActive}, audienceArgs...)
	//#nosec G701 -- query is repository-owned SQL assembled from fixed fragments and passed through the dialect placeholder rewriter; status and audience values are still bound as parameters
	rows, err := r.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing notification-audience device registrations: %w", err)
	}
	defer rows.Close()

	var regs []models.DeviceRegistration
	for rows.Next() {
		var reg models.DeviceRegistration
		var deviceName, snsEndpointARN sql.NullString

		if err := rows.Scan(
			&reg.ID, &reg.DeviceToken, &reg.Platform, &deviceName, &snsEndpointARN, &reg.CreatedAt, &reg.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning notification-audience device registration row: %w", err)
		}

		reg.DeviceName = deviceName.String
		reg.SNSEndpointARN = snsEndpointARN.String
		regs = append(regs, reg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating notification-audience device registration rows: %w", err)
	}
	return regs, nil
}

// ListByUser retrieves the device registrations owned by the given user,
// ordered by creation time descending. The global List is retained for the
// system broadcast path; this scoped variant backs the per-user device listing.
func (r *DeviceRegistrationRepository) ListByUser(ctx context.Context, userID int64) ([]models.DeviceRegistration, error) {
	if err := requirePositiveUserID("device registration repository", userID); err != nil {
		return nil, err
	}
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return nil, err
	}
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations WHERE user_id = ? ORDER BY created_at DESC, id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; user id is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("listing device registrations by user: %w", err)
	}
	defer rows.Close()

	var regs []models.DeviceRegistration
	for rows.Next() {
		var reg models.DeviceRegistration
		var deviceName, snsEndpointARN sql.NullString

		if err := rows.Scan(
			&reg.ID, &reg.DeviceToken, &reg.Platform, &deviceName, &snsEndpointARN, &reg.CreatedAt, &reg.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning device registration row: %w", err)
		}

		reg.DeviceName = deviceName.String
		reg.SNSEndpointARN = snsEndpointARN.String
		regs = append(regs, reg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating device registration rows: %w", err)
	}
	return regs, nil
}

// ListByPlatform retrieves device registrations filtered by platform, ordered by creation time descending.
func (r *DeviceRegistrationRepository) ListByPlatform(ctx context.Context, platform string) ([]models.DeviceRegistration, error) {
	query := r.db.Dialect().RewritePlaceholders(`
		SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations WHERE platform = ? ORDER BY created_at DESC, id DESC`)
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; platform is still bound as a parameter
	rows, err := r.db.Reader().QueryContext(ctx, query, platform)
	if err != nil {
		return nil, fmt.Errorf("listing device registrations by platform: %w", err)
	}
	defer rows.Close()

	var regs []models.DeviceRegistration
	for rows.Next() {
		var reg models.DeviceRegistration
		var deviceName, snsEndpointARN sql.NullString

		if err := rows.Scan(
			&reg.ID, &reg.DeviceToken, &reg.Platform, &deviceName, &snsEndpointARN, &reg.CreatedAt, &reg.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning device registration row: %w", err)
		}

		reg.DeviceName = deviceName.String
		reg.SNSEndpointARN = snsEndpointARN.String
		regs = append(regs, reg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating device registration rows: %w", err)
	}
	return regs, nil
}

// Update modifies the SNS endpoint ARN and updated_at timestamp for a device registration.
func (r *DeviceRegistrationRepository) Update(ctx context.Context, reg *models.DeviceRegistration) error {
	reg.UpdatedAt = models.Now()

	query := r.db.Dialect().RewritePlaceholders(
		`UPDATE device_registrations SET sns_endpoint_arn = ?, updated_at = ? WHERE id = ?`)

	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; SNS endpoint, timestamp, and ID are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx,
		query,
		nullString(reg.SNSEndpointARN),
		reg.UpdatedAt,
		reg.ID,
	)
	if err != nil {
		return fmt.Errorf("updating device registration: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("device registration %d: %w", reg.ID, ErrNotFound)
	}
	return nil
}

// Delete removes a device registration by ID.
func (r *DeviceRegistrationRepository) Delete(ctx context.Context, id int64) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM device_registrations WHERE id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting device registration: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("device registration %d: %w", id, ErrNotFound)
	}
	return nil
}

// DeleteByIDForUser removes a device registration by ID, scoped to the owning
// user. It returns ErrNotFound when no row matches both the id and the user, so
// one user cannot delete another user's device registration. The global Delete
// is retained for system paths.
func (r *DeviceRegistrationRepository) DeleteByIDForUser(ctx context.Context, id, userID int64) error {
	if err := requirePositiveUserID("device registration repository", userID); err != nil {
		return err
	}
	if _, err := claimLegacyUserlessPushDeviceRows(ctx, r.db); err != nil {
		return err
	}
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM device_registrations WHERE id = ? AND user_id = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; id and user id are still bound as parameters
	result, err := r.db.Writer().ExecContext(ctx, query, id, userID)
	if err != nil {
		return fmt.Errorf("deleting device registration by id and user: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("device registration %d for user %d: %w", id, userID, ErrNotFound)
	}
	return nil
}

// DeleteByToken removes a device registration by its device token.
func (r *DeviceRegistrationRepository) DeleteByToken(ctx context.Context, token string) error {
	query := r.db.Dialect().RewritePlaceholders("DELETE FROM device_registrations WHERE device_token = ?")
	//#nosec G701 -- query is repository-owned SQL passed through the fixed dialect placeholder rewriter; token is still bound as a parameter
	result, err := r.db.Writer().ExecContext(ctx, query, token)
	if err != nil {
		return fmt.Errorf("deleting device registration by token: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("getting rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("device registration token %q: %w", token, ErrNotFound)
	}
	return nil
}

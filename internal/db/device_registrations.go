package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/wallstop/lit-ledger/internal/models"
)

// DeviceRegistrationRepository provides database operations for mobile device registrations.
type DeviceRegistrationRepository struct {
	db *DB
}

// NewDeviceRegistrationRepository returns a DeviceRegistrationRepository backed by the given DB.
func NewDeviceRegistrationRepository(db *DB) *DeviceRegistrationRepository {
	return &DeviceRegistrationRepository{db: db}
}

// Create inserts a new device registration and returns its ID.
func (r *DeviceRegistrationRepository) Create(ctx context.Context, reg *models.DeviceRegistration) (int64, error) {
	now := models.Now()
	reg.CreatedAt = now
	reg.UpdatedAt = now

	result, err := r.db.Writer().ExecContext(ctx,
		`INSERT INTO device_registrations (device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		reg.DeviceToken,
		reg.Platform,
		nullString(reg.DeviceName),
		nullString(reg.SNSEndpointARN),
		reg.CreatedAt,
		reg.UpdatedAt,
	)
	if err != nil {
		return 0, fmt.Errorf("inserting device registration: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("getting last insert id: %w", err)
	}
	reg.ID = id
	return id, nil
}

// GetByToken retrieves a single device registration by its device token.
func (r *DeviceRegistrationRepository) GetByToken(ctx context.Context, token string) (*models.DeviceRegistration, error) {
	var reg models.DeviceRegistration
	var deviceName, snsEndpointARN sql.NullString

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations WHERE device_token = ?`, token).Scan(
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

	err := r.db.Reader().QueryRowContext(ctx,
		`SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations WHERE id = ?`, id).Scan(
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
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations ORDER BY created_at DESC`)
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

// ListByPlatform retrieves device registrations filtered by platform, ordered by creation time descending.
func (r *DeviceRegistrationRepository) ListByPlatform(ctx context.Context, platform string) ([]models.DeviceRegistration, error) {
	rows, err := r.db.Reader().QueryContext(ctx,
		`SELECT id, device_token, platform, device_name, sns_endpoint_arn, created_at, updated_at
		FROM device_registrations WHERE platform = ? ORDER BY created_at DESC`, platform)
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

	result, err := r.db.Writer().ExecContext(ctx,
		`UPDATE device_registrations SET sns_endpoint_arn = ?, updated_at = ? WHERE id = ?`,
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
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM device_registrations WHERE id = ?", id)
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

// DeleteByToken removes a device registration by its device token.
func (r *DeviceRegistrationRepository) DeleteByToken(ctx context.Context, token string) error {
	result, err := r.db.Writer().ExecContext(ctx, "DELETE FROM device_registrations WHERE device_token = ?", token)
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

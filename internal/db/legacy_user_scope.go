package db

import (
	"context"
	"fmt"
	"log/slog"
)

type legacyUserlessClaimResult struct {
	pushSubscriptions   int64
	deviceRegistrations int64
}

type legacyUserlessClaimCandidate struct {
	name  string
	count *int64
}

func (r legacyUserlessClaimResult) total() int64 {
	return r.pushSubscriptions + r.deviceRegistrations
}

func claimLegacyUserlessPushDeviceRows(ctx context.Context, database *DB) (legacyUserlessClaimResult, error) {
	var claimed legacyUserlessClaimResult
	tables := []legacyUserlessClaimCandidate{
		{name: "push_subscriptions", count: &claimed.pushSubscriptions},
		{name: "device_registrations", count: &claimed.deviceRegistrations},
	}

	for _, table := range tables {
		needsClaim, err := legacyUserlessTableNeedsClaim(ctx, database, table.name)
		if err != nil {
			return claimed, err
		}
		if !needsClaim {
			continue
		}

		query := database.Dialect().RewritePlaceholders(
			"UPDATE " + table.name + " SET user_id = (SELECT completed_by_user_id FROM identity_bootstrap WHERE id = ?) WHERE user_id IS NULL AND EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = ?)")
		//#nosec G701 -- table name is a repository-owned constant from a fixed allow-list; bootstrap id values are bound parameters
		result, err := database.Writer().ExecContext(ctx, query, int64(1), int64(1))
		if err != nil {
			return claimed, fmt.Errorf("claiming legacy userless %s rows: %w", table.name, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return claimed, fmt.Errorf("counting claimed legacy userless %s rows: %w", table.name, err)
		}
		*table.count = affected
	}

	if claimed.total() > 0 {
		database.logger.Info("claimed legacy userless push/device rows",
			slog.Int64("push_subscriptions", claimed.pushSubscriptions),
			slog.Int64("device_registrations", claimed.deviceRegistrations),
		)
	}
	return claimed, nil
}

func legacyUserlessTableNeedsClaim(ctx context.Context, database *DB, tableName string) (bool, error) {
	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN EXISTS (SELECT 1 FROM identity_bootstrap WHERE id = ?) AND EXISTS (SELECT 1 FROM " + tableName + " WHERE user_id IS NULL) THEN 1 ELSE 0 END")
	//#nosec G701 -- table name is a repository-owned constant from a fixed allow-list; bootstrap id value is bound as a parameter
	row := database.Reader().QueryRowContext(ctx, query, int64(1))

	var needsClaim int
	if err := row.Scan(&needsClaim); err != nil {
		return false, fmt.Errorf("checking legacy userless %s rows: %w", tableName, err)
	}
	return needsClaim == 1, nil
}

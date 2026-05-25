package db

import (
	"context"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	notificationDeliveryPreferenceContractSlug               = "notification_delivery_preferences"
	notificationDeliveryPreferenceUserDisplayNamePrefix      = userContentContractUserDisplayNamePrefix + "Delivery Preference "
	notificationDeliveryPreferenceUserDisplayNamePattern     = notificationDeliveryPreferenceUserDisplayNamePrefix + "%"
	notificationDeliveryPreferenceEndpointPrefix             = "https://notification-delivery-preferences.example/"
	notificationDeliveryPreferenceEndpointPattern            = notificationDeliveryPreferenceEndpointPrefix + "%"
	notificationDeliveryPreferenceDeviceTokenPrefix          = "notification-delivery-preference-token-"
	notificationDeliveryPreferenceDeviceTokenPattern         = notificationDeliveryPreferenceDeviceTokenPrefix + "%"
	notificationDeliveryPreferenceSNSEndpointARNPrefix       = "arn:aws:sns:us-east-1:000000000000:endpoint/GCM/notification-delivery-preference-"
	notificationDeliveryPreferenceDisabledUserDisplayName    = notificationDeliveryPreferenceUserDisplayNamePrefix + "Disabled"
	notificationDeliveryPreferenceDefaultUserDisplayName     = notificationDeliveryPreferenceUserDisplayNamePrefix + "Default"
	notificationDeliveryPreferencePushEnabledUserDisplayName = notificationDeliveryPreferenceUserDisplayNamePrefix + "Push Enabled"
	notificationDeliveryPreferencePushOffUserDisplayName     = notificationDeliveryPreferenceUserDisplayNamePrefix + "Push Off"
	notificationDeliveryPreferenceRawEmptyUserDisplayName    = notificationDeliveryPreferenceUserDisplayNamePrefix + "Raw Empty"
)

func TestNotificationDeliveryPreferencesContract(t *testing.T) {
	runRepositoryContract(t, notificationDeliveryPreferenceContractSlug, func(t *testing.T, database *DB) {
		cleanNotificationDeliveryPreferenceContractTables(t, database)
		t.Cleanup(func() {
			cleanNotificationDeliveryPreferenceContractTables(t, database)
		})
		runNotificationDeliveryPreferencesContract(t, database)
	})
}

func cleanNotificationDeliveryPreferenceContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, notificationDeliveryPreferenceContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: "DELETE FROM push_subscriptions WHERE endpoint LIKE ?",
			args:  []any{notificationDeliveryPreferenceEndpointPattern},
		},
		{
			query: "DELETE FROM device_registrations WHERE device_token LIKE ?",
			args:  []any{notificationDeliveryPreferenceDeviceTokenPattern},
		},
		{
			query: `DELETE FROM user_preferences
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{notificationDeliveryPreferenceUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{notificationDeliveryPreferenceUserDisplayNamePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning notification delivery preference contract table with %q: %v", query, err)
		}
	}
}

func runNotificationDeliveryPreferencesContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	preferences := NewUserPreferenceRepository(database)
	pushSubscriptions := NewPushSubscriptionRepository(database)
	deviceRegistrations := NewDeviceRegistrationRepository(database)

	defaultUser := createUserContentContractUser(t, database, notificationDeliveryPreferenceDefaultUserDisplayName)
	enabledUser := createUserContentContractUser(t, database, notificationDeliveryPreferencePushEnabledUserDisplayName)
	pushOffUser := createUserContentContractUser(t, database, notificationDeliveryPreferencePushOffUserDisplayName)
	rawEmptyUser := createUserContentContractUser(t, database, notificationDeliveryPreferenceRawEmptyUserDisplayName)
	disabledUser := createUserContentContractUser(t, database, notificationDeliveryPreferenceDisabledUserDisplayName)
	setNotificationDeliveryPreferenceUserStatus(t, database, disabledUser, models.UserStatusDisabled)

	if err := preferences.Upsert(ctx, enabledUser, &models.UserPreferences{
		NotificationPreferences: models.NotificationPreferences{EmailEnabled: true, PushEnabled: true, RecommendationsEnabled: true},
		ReadingPreferences:      models.DefaultReadingPreferences(),
	}); err != nil {
		t.Fatalf("Upsert(enabledUser) returned error: %v", err)
	}
	if err := preferences.Upsert(ctx, pushOffUser, &models.UserPreferences{
		NotificationPreferences: models.NotificationPreferences{EmailEnabled: true, PushEnabled: false, RecommendationsEnabled: true},
		ReadingPreferences:      models.DefaultReadingPreferences(),
	}); err != nil {
		t.Fatalf("Upsert(pushOffUser) returned error: %v", err)
	}
	insertRawNotificationDeliveryPreference(t, database, rawEmptyUser, `{}`, `{}`)
	rawEmptyPrefs, err := preferences.Get(ctx, rawEmptyUser)
	if err != nil {
		t.Fatalf("Get(rawEmptyUser) returned error: %v", err)
	}
	if rawEmptyPrefs.NotificationPreferences != models.DefaultNotificationPreferences() {
		t.Fatalf("raw empty notification prefs = %+v, want defaults", rawEmptyPrefs.NotificationPreferences)
	}

	users := []struct {
		userID   int64
		slug     string
		wantPush bool
	}{
		{userID: defaultUser, slug: "default", wantPush: true},
		{userID: enabledUser, slug: "enabled", wantPush: true},
		{userID: pushOffUser, slug: "push-off", wantPush: false},
		{userID: rawEmptyUser, slug: "raw-empty", wantPush: true},
		{userID: disabledUser, slug: "disabled", wantPush: false},
	}

	for _, user := range users {
		sub := &models.PushSubscription{
			Endpoint:  notificationDeliveryPreferenceEndpointPrefix + user.slug,
			KeyP256dh: "contract-p256dh-" + user.slug,
			KeyAuth:   "contract-auth-" + user.slug,
			UserAgent: "Contract/1.0",
		}
		if _, err := pushSubscriptions.Create(ctx, sub, user.userID); err != nil {
			t.Fatalf("Create(push subscription %s) returned error: %v", user.slug, err)
		}
		device := &models.DeviceRegistration{
			DeviceToken:    notificationDeliveryPreferenceDeviceTokenPrefix + user.slug,
			Platform:       "android",
			DeviceName:     "Contract " + user.slug,
			SNSEndpointARN: notificationDeliveryPreferenceSNSEndpointARNPrefix + user.slug,
		}
		if _, err := deviceRegistrations.Create(ctx, device, user.userID); err != nil {
			t.Fatalf("Create(device registration %s) returned error: %v", user.slug, err)
		}
	}

	subs, err := pushSubscriptions.ListPushEnabled(ctx)
	if err != nil {
		t.Fatalf("ListPushEnabled(push subscriptions) returned error: %v", err)
	}
	devices, err := deviceRegistrations.ListPushEnabled(ctx)
	if err != nil {
		t.Fatalf("ListPushEnabled(device registrations) returned error: %v", err)
	}

	gotEndpoints := map[string]bool{}
	for _, sub := range subs {
		if len(sub.Endpoint) >= len(notificationDeliveryPreferenceEndpointPrefix) &&
			sub.Endpoint[:len(notificationDeliveryPreferenceEndpointPrefix)] == notificationDeliveryPreferenceEndpointPrefix {
			gotEndpoints[sub.Endpoint] = true
		}
	}
	gotTokens := map[string]bool{}
	for _, device := range devices {
		if len(device.DeviceToken) >= len(notificationDeliveryPreferenceDeviceTokenPrefix) &&
			device.DeviceToken[:len(notificationDeliveryPreferenceDeviceTokenPrefix)] == notificationDeliveryPreferenceDeviceTokenPrefix {
			gotTokens[device.DeviceToken] = true
		}
	}

	for _, user := range users {
		endpoint := notificationDeliveryPreferenceEndpointPrefix + user.slug
		if gotEndpoints[endpoint] != user.wantPush {
			t.Fatalf("push subscription eligibility for %s = %t, want %t", user.slug, gotEndpoints[endpoint], user.wantPush)
		}
		token := notificationDeliveryPreferenceDeviceTokenPrefix + user.slug
		if gotTokens[token] != user.wantPush {
			t.Fatalf("device registration eligibility for %s = %t, want %t", user.slug, gotTokens[token], user.wantPush)
		}
	}
}

func insertRawNotificationDeliveryPreference(t *testing.T, database *DB, userID int64, notificationJSON, readingJSON string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO user_preferences (user_id, notification_preferences, reading_preferences, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; JSON documents and user id are still bound as parameters
	if _, err := database.Writer().ExecContext(
		context.Background(),
		query,
		userID,
		notificationJSON,
		readingJSON,
		models.Now(),
		models.Now(),
	); err != nil {
		t.Fatalf("inserting raw user preferences for user %d: %v", userID, err)
	}
}

func setNotificationDeliveryPreferenceUserStatus(t *testing.T, database *DB, userID int64, status string) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("UPDATE users SET status = ?, updated_at = ? WHERE id = ?")
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; status and user id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, status, models.Now(), userID)
	if err != nil {
		t.Fatalf("setting user %d status to %q: %v", userID, status, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("setting user %d status RowsAffected: %v", userID, err)
	}
	if affected != 1 {
		t.Fatalf("setting user %d status affected = %d, want 1", userID, affected)
	}
}

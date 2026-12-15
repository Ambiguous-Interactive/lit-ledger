package db

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db/dialect"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

func TestLegacyUserlessPushDeviceRowsClaimedByScopedRepositories(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		slug string
		run  func(*testing.T, *DB, legacyUserlessRuntimeFixture)
	}{
		{
			name: "push list by user",
			slug: "push_list",
			run: func(t *testing.T, database *DB, fixture legacyUserlessRuntimeFixture) {
				t.Helper()
				rows, err := NewPushSubscriptionRepository(database).ListByUser(context.Background(), fixture.userID)
				if err != nil {
					t.Fatalf("ListByUser(push) returned error: %v", err)
				}
				if !pushSubscriptionListContainsEndpoint(rows, fixture.pushEndpoint) {
					t.Fatalf("ListByUser(push) did not return repaired legacy row: %+v", rows)
				}
				assertPushDeviceRowsClaimedByUser(t, database, fixture.pushID, fixture.deviceID, fixture.userID)
			},
		},
		{
			name: "push delete by endpoint and user",
			slug: "push_delete",
			run: func(t *testing.T, database *DB, fixture legacyUserlessRuntimeFixture) {
				t.Helper()
				repo := NewPushSubscriptionRepository(database)
				if err := repo.DeleteByEndpointAndUser(context.Background(), fixture.pushEndpoint, fixture.userID); err != nil {
					t.Fatalf("DeleteByEndpointAndUser(push) returned error: %v", err)
				}
				if _, err := repo.GetByEndpoint(context.Background(), fixture.pushEndpoint); !errors.Is(err, ErrNotFound) {
					t.Fatalf("GetByEndpoint(push after delete) error = %v, want ErrNotFound", err)
				}
				if got := rollingDeployRowUserID(t, database, "device_registrations", fixture.deviceID); !got.Valid || got.Int64 != fixture.userID {
					t.Fatalf("paired device row was not repaired by push delete path: %+v", got)
				}
			},
		},
		{
			name: "push create",
			slug: "push_create",
			run: func(t *testing.T, database *DB, fixture legacyUserlessRuntimeFixture) {
				t.Helper()
				if _, err := NewPushSubscriptionRepository(database).Create(context.Background(), &models.PushSubscription{
					Endpoint:  "https://legacy-user-scope.example/new-push",
					KeyP256dh: "new-p256dh",
					KeyAuth:   "new-auth",
				}, fixture.userID); err != nil {
					t.Fatalf("Create(push) returned error: %v", err)
				}
				assertPushDeviceRowsClaimedByUser(t, database, fixture.pushID, fixture.deviceID, fixture.userID)
			},
		},
		{
			name: "device list by user",
			slug: "device_list",
			run: func(t *testing.T, database *DB, fixture legacyUserlessRuntimeFixture) {
				t.Helper()
				rows, err := NewDeviceRegistrationRepository(database).ListByUser(context.Background(), fixture.userID)
				if err != nil {
					t.Fatalf("ListByUser(device) returned error: %v", err)
				}
				if !deviceRegistrationListContainsToken(rows, fixture.deviceToken) {
					t.Fatalf("ListByUser(device) did not return repaired legacy row: %+v", rows)
				}
				assertPushDeviceRowsClaimedByUser(t, database, fixture.pushID, fixture.deviceID, fixture.userID)
			},
		},
		{
			name: "device get by id for user",
			slug: "device_get",
			run: func(t *testing.T, database *DB, fixture legacyUserlessRuntimeFixture) {
				t.Helper()
				got, err := NewDeviceRegistrationRepository(database).GetByIDForUser(context.Background(), fixture.deviceID, fixture.userID)
				if err != nil {
					t.Fatalf("GetByIDForUser(device) returned error: %v", err)
				}
				if got.DeviceToken != fixture.deviceToken {
					t.Fatalf("GetByIDForUser(device).DeviceToken = %q, want %q", got.DeviceToken, fixture.deviceToken)
				}
				assertPushDeviceRowsClaimedByUser(t, database, fixture.pushID, fixture.deviceID, fixture.userID)
			},
		},
		{
			name: "device delete by id for user",
			slug: "device_delete",
			run: func(t *testing.T, database *DB, fixture legacyUserlessRuntimeFixture) {
				t.Helper()
				repo := NewDeviceRegistrationRepository(database)
				if err := repo.DeleteByIDForUser(context.Background(), fixture.deviceID, fixture.userID); err != nil {
					t.Fatalf("DeleteByIDForUser(device) returned error: %v", err)
				}
				if _, err := repo.GetByID(context.Background(), fixture.deviceID); !errors.Is(err, ErrNotFound) {
					t.Fatalf("GetByID(device after delete) error = %v, want ErrNotFound", err)
				}
				if got := rollingDeployRowUserID(t, database, "push_subscriptions", fixture.pushID); !got.Valid || got.Int64 != fixture.userID {
					t.Fatalf("paired push row was not repaired by device delete path: %+v", got)
				}
			},
		},
		{
			name: "device create",
			slug: "device_create",
			run: func(t *testing.T, database *DB, fixture legacyUserlessRuntimeFixture) {
				t.Helper()
				if _, err := NewDeviceRegistrationRepository(database).Create(context.Background(), &models.DeviceRegistration{
					DeviceToken: "legacy-user-scope-new-device",
					Platform:    "android",
				}, fixture.userID); err != nil {
					t.Fatalf("Create(device) returned error: %v", err)
				}
				assertPushDeviceRowsClaimedByUser(t, database, fixture.pushID, fixture.deviceID, fixture.userID)
			},
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runRepositoryContract(t, "legacy_user_scope_"+tc.slug, func(t *testing.T, database *DB) {
				fixture := seedLegacyUserlessRuntimeFixture(t, database)
				tc.run(t, database, fixture)
				assertLegacyUserlessRepairLogged(t, fixture.logs)
			})
		})
	}
}

type legacyUserlessRuntimeFixture struct {
	userID       int64
	pushID       int64
	pushEndpoint string
	deviceID     int64
	deviceToken  string
	logs         *bytes.Buffer
}

func seedLegacyUserlessRuntimeFixture(t *testing.T, database *DB) legacyUserlessRuntimeFixture {
	t.Helper()

	var logs bytes.Buffer
	database.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))

	now := int64(1_700_000_004_000)
	pushEndpoint := "https://legacy-user-scope.example/pre-bootstrap-push"
	deviceToken := "legacy-user-scope-pre-bootstrap-device"
	pushID := insertRollingDeployLegacyPushSubscription(t, database, pushEndpoint, now)
	deviceID := insertRollingDeployLegacyDeviceRegistration(t, database, deviceToken, now)

	adminUserID := seedRollingDeployCompletedBootstrap(t, database, now+1)

	return legacyUserlessRuntimeFixture{
		userID:       adminUserID,
		pushID:       pushID,
		pushEndpoint: pushEndpoint,
		deviceID:     deviceID,
		deviceToken:  deviceToken,
		logs:         &logs,
	}
}

func assertLegacyUserlessRepairLogged(t *testing.T, logs *bytes.Buffer) {
	t.Helper()

	if !strings.Contains(logs.String(), "claimed legacy userless push/device rows") {
		t.Fatalf("repair log = %q, want claimed-row diagnostic", logs.String())
	}
}

func TestClaimLegacyUserlessPushDeviceRowsSteadyStateDoesNotWrite(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy-user-scope-steady-state.db")
	setupDB, err := NewDBWithDialect(dialect.NewSQLite(), dbPath, 1)
	if err != nil {
		t.Fatalf("NewDBWithDialect(sqlite setup) returned error: %v", err)
	}
	if err := RunMigrationsWithDialect(ctx, setupDB.Writer(), dialect.NewSQLite()); err != nil {
		t.Fatalf("RunMigrationsWithDialect(sqlite setup) returned error: %v", err)
	}

	userID := seedRollingDeployCompletedBootstrap(t, setupDB, userContentContractBookTimestampMillis)
	pushID, err := NewPushSubscriptionRepository(setupDB).Create(ctx, &models.PushSubscription{
		Endpoint:  "https://legacy-user-scope.example/steady-state",
		KeyP256dh: "steady-state-p256dh",
		KeyAuth:   "steady-state-auth",
	}, userID)
	if err != nil {
		t.Fatalf("Create(push steady-state) returned error: %v", err)
	}
	deviceID, err := NewDeviceRegistrationRepository(setupDB).Create(ctx, &models.DeviceRegistration{
		DeviceToken: "legacy-user-scope-steady-state",
		Platform:    "ios",
	}, userID)
	if err != nil {
		t.Fatalf("Create(device steady-state) returned error: %v", err)
	}
	if err := setupDB.Close(); err != nil {
		t.Fatalf("Close(setupDB) returned error: %v", err)
	}

	readonlyWriter, err := OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly(writer) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := readonlyWriter.Close(); err != nil {
			t.Errorf("Close(readonlyWriter) returned error: %v", err)
		}
	})
	readonlyReader, err := OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly(reader) returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := readonlyReader.Close(); err != nil {
			t.Errorf("Close(readonlyReader) returned error: %v", err)
		}
	})

	var logs bytes.Buffer
	database := &DB{
		writer:  readonlyWriter,
		reader:  readonlyReader,
		logger:  slog.New(slog.NewTextHandler(&logs, nil)),
		dialect: dialect.NewSQLite(),
	}

	claimed, err := claimLegacyUserlessPushDeviceRows(ctx, database)
	if err != nil {
		t.Fatalf("claimLegacyUserlessPushDeviceRows steady-state returned error: %v", err)
	}
	if claimed.total() != 0 || claimed.pushSubscriptions != 0 || claimed.deviceRegistrations != 0 {
		t.Fatalf("steady-state claimed rows = %+v, want zero", claimed)
	}
	if logs.String() != "" {
		t.Fatalf("steady-state repair log = %q, want no claimed-row diagnostic", logs.String())
	}
	assertPushDeviceRowsClaimedByUser(t, database, pushID, deviceID, userID)
}

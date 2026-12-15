package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// seedDeviceRegistrationTestUser inserts a single users row so device
// registration repository tests can satisfy the user_id FK added by migration
// 031. Each test runs against its own isolated newTestDBWithMigrations
// database, so the fixed email never collides across tests.
func seedDeviceRegistrationTestUser(t *testing.T, database *DB) int64 {
	t.Helper()
	return createUserContentContractUser(t, database, userContentContractUserDisplayNamePrefix+"Device Registration")
}

func TestDeviceRegistrationCreate(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()
	userID := seedDeviceRegistrationTestUser(t, database)

	reg := &models.DeviceRegistration{
		DeviceToken: "test-token-create-1",
		Platform:    "android",
		DeviceName:  "Pixel 7",
	}

	id, err := repo.Create(ctx, reg, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}
	if reg.ID != id {
		t.Errorf("reg.ID = %d, want %d", reg.ID, id)
	}
	if reg.CreatedAt.Time.IsZero() {
		t.Error("reg.CreatedAt should not be zero")
	}
	if reg.UpdatedAt.Time.IsZero() {
		t.Error("reg.UpdatedAt should not be zero")
	}
}

func TestDeviceRegistrationCreateDuplicateToken(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()
	userID := seedDeviceRegistrationTestUser(t, database)

	reg := &models.DeviceRegistration{
		DeviceToken: "test-token-duplicate-1",
		Platform:    "ios",
		DeviceName:  "iPhone 15",
	}

	_, err := repo.Create(ctx, reg, userID)
	if err != nil {
		t.Fatalf("Create() first call returned unexpected error: %v", err)
	}

	duplicate := &models.DeviceRegistration{
		DeviceToken: "test-token-duplicate-1",
		Platform:    "android",
		DeviceName:  "Different device",
	}

	_, err = repo.Create(ctx, duplicate, userID)
	if err == nil {
		t.Fatal("Create() with duplicate token should have returned an error")
	}
}

func TestDeviceRegistrationGetByToken(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()
	userID := seedDeviceRegistrationTestUser(t, database)

	reg := &models.DeviceRegistration{
		DeviceToken: "test-token-get-1",
		Platform:    "android",
		DeviceName:  "Galaxy S24",
	}

	_, err := repo.Create(ctx, reg, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	got, err := repo.GetByToken(ctx, reg.DeviceToken)
	if err != nil {
		t.Fatalf("GetByToken() returned unexpected error: %v", err)
	}
	if got.ID != reg.ID {
		t.Errorf("got.ID = %d, want %d", got.ID, reg.ID)
	}
	if got.DeviceToken != reg.DeviceToken {
		t.Errorf("got.DeviceToken = %q, want %q", got.DeviceToken, reg.DeviceToken)
	}
	if got.Platform != reg.Platform {
		t.Errorf("got.Platform = %q, want %q", got.Platform, reg.Platform)
	}
	if got.DeviceName != reg.DeviceName {
		t.Errorf("got.DeviceName = %q, want %q", got.DeviceName, reg.DeviceName)
	}
	if got.CreatedAt.Time.IsZero() {
		t.Error("got.CreatedAt should not be zero")
	}
	if got.UpdatedAt.Time.IsZero() {
		t.Error("got.UpdatedAt should not be zero")
	}
}

func TestDeviceRegistrationGetByTokenNotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()

	_, err := repo.GetByToken(ctx, "nonexistent-token")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByToken() error = %v, want ErrNotFound", err)
	}
}

func TestDeviceRegistrationList(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()
	userID := seedDeviceRegistrationTestUser(t, database)

	tokens := []string{
		"test-token-list-1",
		"test-token-list-2",
		"test-token-list-3",
	}
	baseTS := time.Now().UTC().UnixMilli()

	for i, token := range tokens {
		reg := &models.DeviceRegistration{
			DeviceToken: token,
			Platform:    "android",
			DeviceName:  "Device",
		}
		id, err := repo.Create(ctx, reg, userID)
		if err != nil {
			t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
		}
		ts := baseTS + int64(i)
		if _, err := database.Writer().ExecContext(ctx,
			"UPDATE device_registrations SET created_at = ?, updated_at = ? WHERE id = ?", ts, ts, id); err != nil {
			t.Fatalf("setting deterministic created_at for #%d: %v", i, err)
		}
	}

	regs, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned unexpected error: %v", err)
	}
	if len(regs) != 3 {
		t.Fatalf("List() returned %d registrations, want 3", len(regs))
	}

	// Newest first based on created_at DESC.
	if regs[0].DeviceToken != tokens[2] {
		t.Errorf("regs[0].DeviceToken = %q, want %q (newest first)", regs[0].DeviceToken, tokens[2])
	}
	if regs[2].DeviceToken != tokens[0] {
		t.Errorf("regs[2].DeviceToken = %q, want %q (oldest last)", regs[2].DeviceToken, tokens[0])
	}
}

func TestDeviceRegistrationListEmpty(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()

	regs, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned unexpected error: %v", err)
	}
	if len(regs) != 0 {
		t.Errorf("List() returned %d registrations, want 0", len(regs))
	}
}

func TestDeviceRegistrationListByPlatform(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()
	userID := seedDeviceRegistrationTestUser(t, database)

	devices := []struct {
		token    string
		platform string
	}{
		{"token-android-1", "android"},
		{"token-ios-1", "ios"},
		{"token-android-2", "android"},
		{"token-ios-2", "ios"},
		{"token-android-3", "android"},
	}

	for i, d := range devices {
		reg := &models.DeviceRegistration{
			DeviceToken: d.token,
			Platform:    d.platform,
		}
		if _, err := repo.Create(ctx, reg, userID); err != nil {
			t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
		}
	}

	androidRegs, err := repo.ListByPlatform(ctx, "android")
	if err != nil {
		t.Fatalf("ListByPlatform(android) returned unexpected error: %v", err)
	}
	if len(androidRegs) != 3 {
		t.Errorf("ListByPlatform(android) returned %d, want 3", len(androidRegs))
	}
	for _, r := range androidRegs {
		if r.Platform != "android" {
			t.Errorf("ListByPlatform(android) returned platform %q", r.Platform)
		}
	}

	iosRegs, err := repo.ListByPlatform(ctx, "ios")
	if err != nil {
		t.Fatalf("ListByPlatform(ios) returned unexpected error: %v", err)
	}
	if len(iosRegs) != 2 {
		t.Errorf("ListByPlatform(ios) returned %d, want 2", len(iosRegs))
	}
	for _, r := range iosRegs {
		if r.Platform != "ios" {
			t.Errorf("ListByPlatform(ios) returned platform %q", r.Platform)
		}
	}
}

func TestDeviceRegistrationUpdate(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()
	userID := seedDeviceRegistrationTestUser(t, database)

	reg := &models.DeviceRegistration{
		DeviceToken: "test-token-update-1",
		Platform:    "android",
		DeviceName:  "Pixel 7",
	}

	_, err := repo.Create(ctx, reg, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	originalUpdatedAt := reg.UpdatedAt
	baselineTS := originalUpdatedAt.Time.UnixMilli() - 1000
	if _, err := database.Writer().ExecContext(ctx,
		"UPDATE device_registrations SET updated_at = ? WHERE id = ?", baselineTS, reg.ID); err != nil {
		t.Fatalf("setting deterministic baseline updated_at: %v", err)
	}
	originalUpdatedAt = models.FromUnixMilli(baselineTS)

	reg.SNSEndpointARN = "arn:aws:sns:us-east-1:123456789012:endpoint/GCM/app/token123"
	if err := repo.Update(ctx, reg); err != nil {
		t.Fatalf("Update() returned unexpected error: %v", err)
	}

	got, err := repo.GetByToken(ctx, reg.DeviceToken)
	if err != nil {
		t.Fatalf("GetByToken() returned unexpected error: %v", err)
	}
	if got.SNSEndpointARN != reg.SNSEndpointARN {
		t.Errorf("got.SNSEndpointARN = %q, want %q", got.SNSEndpointARN, reg.SNSEndpointARN)
	}
	if !got.UpdatedAt.Time.After(originalUpdatedAt.Time) {
		t.Errorf("UpdatedAt should have advanced: got=%d baseline=%d", got.UpdatedAt.Time.UnixMilli(), originalUpdatedAt.Time.UnixMilli())
	}
}

func TestDeviceRegistrationUpdateNotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()

	reg := &models.DeviceRegistration{
		ID:             99999,
		SNSEndpointARN: "arn:aws:sns:us-east-1:123456789012:endpoint/GCM/app/token-nonexistent",
	}

	err := repo.Update(ctx, reg)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update() error = %v, want ErrNotFound", err)
	}
}

func TestDeviceRegistrationDelete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()
	userID := seedDeviceRegistrationTestUser(t, database)

	reg := &models.DeviceRegistration{
		DeviceToken: "test-token-delete-1",
		Platform:    "ios",
		DeviceName:  "iPhone 15",
	}

	id, err := repo.Create(ctx, reg, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	if err := repo.Delete(ctx, id); err != nil {
		t.Fatalf("Delete() returned unexpected error: %v", err)
	}

	_, err = repo.GetByToken(ctx, reg.DeviceToken)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByToken() after delete error = %v, want ErrNotFound", err)
	}
}

func TestDeviceRegistrationDeleteNotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()

	err := repo.Delete(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete() error = %v, want ErrNotFound", err)
	}
}

func TestDeviceRegistrationDeleteByToken(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()
	userID := seedDeviceRegistrationTestUser(t, database)

	reg := &models.DeviceRegistration{
		DeviceToken: "test-token-delete-by-token-1",
		Platform:    "android",
	}

	_, err := repo.Create(ctx, reg, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	if err := repo.DeleteByToken(ctx, reg.DeviceToken); err != nil {
		t.Fatalf("DeleteByToken() returned unexpected error: %v", err)
	}

	_, err = repo.GetByToken(ctx, reg.DeviceToken)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByToken() after DeleteByToken error = %v, want ErrNotFound", err)
	}
}

func TestDeviceRegistrationDeleteByTokenNotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewDeviceRegistrationRepository(database)
	ctx := context.Background()

	err := repo.DeleteByToken(ctx, "nonexistent-token")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByToken() error = %v, want ErrNotFound", err)
	}
}

package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

// seedPushSubscriptionTestUser inserts a single users row so push subscription
// repository tests can satisfy the user_id FK added by migration 031. Each test
// runs against its own isolated newTestDBWithMigrations database, so the fixed
// email never collides across tests.
func seedPushSubscriptionTestUser(t *testing.T, database *DB) int64 {
	t.Helper()
	return createUserContentContractUser(t, database, userContentContractUserDisplayNamePrefix+"Push Subscription")
}

func TestPushSubscriptionCreate(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()
	userID := seedPushSubscriptionTestUser(t, database)

	sub := &models.PushSubscription{
		Endpoint:  "https://fcm.googleapis.com/fcm/send/test-create-1",
		KeyP256dh: "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8p8REfEG8=",
		KeyAuth:   "tBHItJI5svbpC7-WqL1RIQ==",
		UserAgent: "Mozilla/5.0 (Test)",
	}

	id, err := repo.Create(ctx, sub, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}
	if sub.ID != id {
		t.Errorf("sub.ID = %d, want %d", sub.ID, id)
	}
	if sub.CreatedAt.Time.IsZero() {
		t.Error("sub.CreatedAt should not be zero")
	}
}

func TestPushSubscriptionGetByEndpoint(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()
	userID := seedPushSubscriptionTestUser(t, database)

	sub := &models.PushSubscription{
		Endpoint:  "https://fcm.googleapis.com/fcm/send/test-get-1",
		KeyP256dh: "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8p8REfEG8=",
		KeyAuth:   "tBHItJI5svbpC7-WqL1RIQ==",
		UserAgent: "Mozilla/5.0 (Test)",
	}

	_, err := repo.Create(ctx, sub, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	got, err := repo.GetByEndpoint(ctx, sub.Endpoint)
	if err != nil {
		t.Fatalf("GetByEndpoint() returned unexpected error: %v", err)
	}
	if got.ID != sub.ID {
		t.Errorf("got.ID = %d, want %d", got.ID, sub.ID)
	}
	if got.Endpoint != sub.Endpoint {
		t.Errorf("got.Endpoint = %q, want %q", got.Endpoint, sub.Endpoint)
	}
	if got.KeyP256dh != sub.KeyP256dh {
		t.Errorf("got.KeyP256dh = %q, want %q", got.KeyP256dh, sub.KeyP256dh)
	}
	if got.KeyAuth != sub.KeyAuth {
		t.Errorf("got.KeyAuth = %q, want %q", got.KeyAuth, sub.KeyAuth)
	}
	if got.UserAgent != sub.UserAgent {
		t.Errorf("got.UserAgent = %q, want %q", got.UserAgent, sub.UserAgent)
	}
	if got.CreatedAt.Time.IsZero() {
		t.Error("got.CreatedAt should not be zero")
	}
}

func TestPushSubscriptionGetByEndpointNotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()

	_, err := repo.GetByEndpoint(ctx, "https://fcm.googleapis.com/fcm/send/nonexistent")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByEndpoint() error = %v, want ErrNotFound", err)
	}
}

func TestPushSubscriptionList(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()
	userID := seedPushSubscriptionTestUser(t, database)

	endpoints := []string{
		"https://fcm.googleapis.com/fcm/send/test-list-1",
		"https://fcm.googleapis.com/fcm/send/test-list-2",
		"https://fcm.googleapis.com/fcm/send/test-list-3",
	}
	baseTS := time.Now().UTC().UnixMilli()

	for i, endpoint := range endpoints {
		sub := &models.PushSubscription{
			Endpoint:  endpoint,
			KeyP256dh: "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8p8REfEG8=",
			KeyAuth:   "tBHItJI5svbpC7-WqL1RIQ==",
			UserAgent: "Mozilla/5.0 (Test)",
		}
		id, err := repo.Create(ctx, sub, userID)
		if err != nil {
			t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
		}
		ts := baseTS + int64(i)
		if _, err := database.Writer().ExecContext(ctx,
			"UPDATE push_subscriptions SET created_at = ? WHERE id = ?", ts, id); err != nil {
			t.Fatalf("setting deterministic created_at for #%d: %v", i, err)
		}
	}

	subs, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned unexpected error: %v", err)
	}
	if len(subs) != 3 {
		t.Fatalf("List() returned %d subscriptions, want 3", len(subs))
	}

	// List returns newest first (ORDER BY created_at DESC).
	if subs[0].Endpoint != endpoints[2] {
		t.Errorf("subs[0].Endpoint = %q, want %q (newest first)", subs[0].Endpoint, endpoints[2])
	}
	if subs[2].Endpoint != endpoints[0] {
		t.Errorf("subs[2].Endpoint = %q, want %q (oldest last)", subs[2].Endpoint, endpoints[0])
	}
}

func TestPushSubscriptionListEmpty(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()

	subs, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned unexpected error: %v", err)
	}
	if len(subs) != 0 {
		t.Errorf("List() returned %d subscriptions, want 0", len(subs))
	}
}

func TestPushSubscriptionDelete(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()
	userID := seedPushSubscriptionTestUser(t, database)

	sub := &models.PushSubscription{
		Endpoint:  "https://fcm.googleapis.com/fcm/send/test-delete-1",
		KeyP256dh: "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8p8REfEG8=",
		KeyAuth:   "tBHItJI5svbpC7-WqL1RIQ==",
		UserAgent: "Mozilla/5.0 (Test)",
	}

	id, err := repo.Create(ctx, sub, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	if err := repo.Delete(ctx, id); err != nil {
		t.Fatalf("Delete() returned unexpected error: %v", err)
	}

	_, err = repo.GetByEndpoint(ctx, sub.Endpoint)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByEndpoint() after delete error = %v, want ErrNotFound", err)
	}
}

func TestPushSubscriptionDeleteNotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()

	err := repo.Delete(ctx, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete() error = %v, want ErrNotFound", err)
	}
}

func TestPushSubscriptionDeleteByEndpoint(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()
	userID := seedPushSubscriptionTestUser(t, database)

	sub := &models.PushSubscription{
		Endpoint:  "https://fcm.googleapis.com/fcm/send/test-delete-endpoint-1",
		KeyP256dh: "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8p8REfEG8=",
		KeyAuth:   "tBHItJI5svbpC7-WqL1RIQ==",
		UserAgent: "Mozilla/5.0 (Test)",
	}

	_, err := repo.Create(ctx, sub, userID)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	if err := repo.DeleteByEndpoint(ctx, sub.Endpoint); err != nil {
		t.Fatalf("DeleteByEndpoint() returned unexpected error: %v", err)
	}

	_, err = repo.GetByEndpoint(ctx, sub.Endpoint)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByEndpoint() after DeleteByEndpoint error = %v, want ErrNotFound", err)
	}
}

func TestPushSubscriptionDeleteByEndpointNotFound(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()

	err := repo.DeleteByEndpoint(ctx, "https://fcm.googleapis.com/fcm/send/nonexistent-endpoint")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByEndpoint() error = %v, want ErrNotFound", err)
	}
}

func TestPushSubscriptionCreateDuplicateEndpoint(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewPushSubscriptionRepository(database)
	ctx := context.Background()
	userID := seedPushSubscriptionTestUser(t, database)

	sub := &models.PushSubscription{
		Endpoint:  "https://fcm.googleapis.com/fcm/send/test-duplicate-1",
		KeyP256dh: "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8p8REfEG8=",
		KeyAuth:   "tBHItJI5svbpC7-WqL1RIQ==",
		UserAgent: "Mozilla/5.0 (Test)",
	}

	_, err := repo.Create(ctx, sub, userID)
	if err != nil {
		t.Fatalf("Create() first call returned unexpected error: %v", err)
	}

	duplicate := &models.PushSubscription{
		Endpoint:  "https://fcm.googleapis.com/fcm/send/test-duplicate-1",
		KeyP256dh: "BDifferentKey_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8p8REfEG8=",
		KeyAuth:   "xDifferentAuth==",
		UserAgent: "Mozilla/5.0 (Different)",
	}

	_, err = repo.Create(ctx, duplicate, userID)
	if err == nil {
		t.Fatal("Create() with duplicate endpoint should have returned an error")
	}
}

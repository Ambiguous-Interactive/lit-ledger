package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	pushSubscriptionContractSlug            = "push_subscription"
	pushSubscriptionContractEndpointPrefix  = "https://contract.push-subscriptions.example/"
	pushSubscriptionContractEndpointPattern = pushSubscriptionContractEndpointPrefix + "%"
)

func TestPushSubscriptionRepositoryContract(t *testing.T) {
	runRepositoryContract(t, pushSubscriptionContractSlug, func(t *testing.T, database *DB) {
		cleanPushSubscriptionContractTables(t, database)
		t.Cleanup(func() {
			cleanPushSubscriptionContractTables(t, database)
		})
		runPushSubscriptionRepositoryContract(t, database)
	})
}

func cleanPushSubscriptionContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, pushSubscriptionContractSlug, "")

	query := database.Dialect().RewritePlaceholders("DELETE FROM push_subscriptions WHERE endpoint LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract endpoint pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, pushSubscriptionContractEndpointPattern); err != nil {
		t.Fatalf("cleaning push subscription contract table with %q: %v", query, err)
	}
}

func runPushSubscriptionRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewPushSubscriptionRepository(database)

	assertPushSubscriptionNotFound(t, repo, pushSubscriptionContractEndpointPrefix+"missing")

	alpha := &models.PushSubscription{
		Endpoint:  pushSubscriptionContractEndpointPrefix + "alpha",
		KeyP256dh: "alpha-p256dh",
		KeyAuth:   "alpha-auth",
		UserAgent: "ContractAgent/1.0",
	}
	beta := &models.PushSubscription{
		Endpoint:  pushSubscriptionContractEndpointPrefix + "beta",
		KeyP256dh: "beta-p256dh",
		KeyAuth:   "beta-auth",
	}
	gamma := &models.PushSubscription{
		Endpoint:  pushSubscriptionContractEndpointPrefix + "gamma",
		KeyP256dh: "gamma-p256dh",
		KeyAuth:   "gamma-auth",
		UserAgent: "ContractAgent/2.0",
	}
	for _, sub := range []*models.PushSubscription{alpha, beta, gamma} {
		id, err := repo.Create(ctx, sub)
		if err != nil {
			t.Fatalf("Create(%q) returned error: %v", sub.Endpoint, err)
		}
		if id <= 0 {
			t.Fatalf("Create(%q) id = %d, want > 0", sub.Endpoint, id)
		}
		if sub.ID != id {
			t.Fatalf("Create(%q) subscription.ID = %d, want %d", sub.Endpoint, sub.ID, id)
		}
	}

	gotAlpha, err := repo.GetByEndpoint(ctx, alpha.Endpoint)
	if err != nil {
		t.Fatalf("GetByEndpoint(alpha) returned error: %v", err)
	}
	assertPushSubscriptionFields(t, gotAlpha, alpha)

	gotBeta, err := repo.GetByEndpoint(ctx, beta.Endpoint)
	if err != nil {
		t.Fatalf("GetByEndpoint(beta) returned error: %v", err)
	}
	assertPushSubscriptionFields(t, gotBeta, beta)

	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	decoy := &models.PushSubscription{
		Endpoint:  "https://seed.decoy.push-subscriptions.example/alpha",
		KeyP256dh: "decoy-p256dh",
		KeyAuth:   "decoy-auth",
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	subs, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List() returned error: %v", err)
	}
	// Create() stamps CreatedAt via models.Now(); back-to-back inserts can land
	// on the same millisecond so the ORDER BY created_at DESC tie-break is
	// undefined. Assert set-membership over contract endpoints rather than
	// order, and verify the decoy is excluded from the contract slice.
	contractSubs := filterPushSubscriptionContractRows(subs)
	if len(contractSubs) != 3 {
		t.Fatalf("List() contract push subscriptions len = %d, want 3 in all rows %+v", len(contractSubs), subs)
	}
	gotEndpoints := map[string]models.PushSubscription{}
	for _, sub := range contractSubs {
		if !strings.HasPrefix(sub.Endpoint, pushSubscriptionContractEndpointPrefix) {
			t.Fatalf("List() contract slice included non-contract endpoint %q", sub.Endpoint)
		}
		gotEndpoints[sub.Endpoint] = sub
	}
	for _, want := range []*models.PushSubscription{alpha, beta, gamma} {
		got, ok := gotEndpoints[want.Endpoint]
		if !ok {
			t.Fatalf("List() missing contract endpoint %q in rows %+v", want.Endpoint, contractSubs)
		}
		assertPushSubscriptionFields(t, &got, want)
	}

	if err := repo.Delete(ctx, alpha.ID); err != nil {
		t.Fatalf("Delete(alpha) returned error: %v", err)
	}
	assertPushSubscriptionNotFound(t, repo, alpha.Endpoint)
	if err := repo.Delete(ctx, alpha.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(alpha again) error = %v, want ErrNotFound", err)
	}

	if err := repo.DeleteByEndpoint(ctx, beta.Endpoint); err != nil {
		t.Fatalf("DeleteByEndpoint(beta) returned error: %v", err)
	}
	assertPushSubscriptionNotFound(t, repo, beta.Endpoint)
	if err := repo.DeleteByEndpoint(ctx, beta.Endpoint); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByEndpoint(beta again) error = %v, want ErrNotFound", err)
	}

	remaining, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List(after deletes) returned error: %v", err)
	}
	survivors := filterPushSubscriptionContractRows(remaining)
	if len(survivors) != 1 || survivors[0].Endpoint != gamma.Endpoint {
		t.Fatalf("List(after deletes) contract survivors = %+v, want only endpoint %q", survivors, gamma.Endpoint)
	}
	gotGamma, err := repo.GetByEndpoint(ctx, gamma.Endpoint)
	if err != nil {
		t.Fatalf("GetByEndpoint(gamma after deletes) returned error: %v", err)
	}
	assertPushSubscriptionFields(t, gotGamma, gamma)
	if _, err := repo.GetByEndpoint(ctx, alpha.Endpoint); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByEndpoint(alpha after id delete) error = %v, want ErrNotFound", err)
	}
}

func filterPushSubscriptionContractRows(subs []models.PushSubscription) []models.PushSubscription {
	var contractSubs []models.PushSubscription
	for _, sub := range subs {
		if strings.HasPrefix(sub.Endpoint, pushSubscriptionContractEndpointPrefix) {
			contractSubs = append(contractSubs, sub)
		}
	}
	return contractSubs
}

func assertPushSubscriptionFields(t *testing.T, got, want *models.PushSubscription) {
	t.Helper()

	if got == nil {
		t.Fatal("push subscription = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("push subscription.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Endpoint != want.Endpoint {
		t.Fatalf("push subscription.Endpoint = %q, want %q", got.Endpoint, want.Endpoint)
	}
	if got.KeyP256dh != want.KeyP256dh {
		t.Fatalf("push subscription.KeyP256dh = %q, want %q", got.KeyP256dh, want.KeyP256dh)
	}
	if got.KeyAuth != want.KeyAuth {
		t.Fatalf("push subscription.KeyAuth = %q, want %q", got.KeyAuth, want.KeyAuth)
	}
	if got.UserAgent != want.UserAgent {
		t.Fatalf("push subscription.UserAgent = %q, want %q", got.UserAgent, want.UserAgent)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("push subscription.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
}

func assertPushSubscriptionNotFound(t *testing.T, repo *PushSubscriptionRepository, endpoint string) {
	t.Helper()

	got, err := repo.GetByEndpoint(context.Background(), endpoint)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByEndpoint(%q) error = %v, want ErrNotFound", endpoint, err)
	}
	if got != nil {
		t.Fatalf("GetByEndpoint(%q) subscription = %+v, want nil", endpoint, got)
	}
}

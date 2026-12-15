package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	pushSubscriptionContractSlug            = "push_subscription"
	pushSubscriptionContractEndpointPrefix  = "https://contract.push-subscriptions.example/"
	pushSubscriptionContractEndpointPattern = pushSubscriptionContractEndpointPrefix + "%"

	// Per-user (Phase 5) contract user display names. Both share the
	// userContentContractUserDisplayNamePrefix so cleanPushSubscriptionContractTables
	// can wipe them via a `display_name LIKE` pattern after the child rows.
	pushSubscriptionContractUserDisplayNamePrefix  = userContentContractUserDisplayNamePrefix + "Push "
	pushSubscriptionContractUserDisplayNamePattern = pushSubscriptionContractUserDisplayNamePrefix + "%"
	pushSubscriptionContractUserADisplayName       = pushSubscriptionContractUserDisplayNamePrefix + "A"
	pushSubscriptionContractUserBDisplayName       = pushSubscriptionContractUserDisplayNamePrefix + "B"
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

// cleanPushSubscriptionContractTables wipes the contract subscription rows (by
// endpoint prefix and by owning contract user, so the decoy that is NOT under
// the contract endpoint prefix is also removed), then the seeded contract users
// — in FK order (child rows before users).
func cleanPushSubscriptionContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, pushSubscriptionContractSlug, "")

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: "DELETE FROM push_subscriptions WHERE endpoint LIKE ?",
			args:  []any{pushSubscriptionContractEndpointPattern},
		},
		{
			query: `DELETE FROM push_subscriptions
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{pushSubscriptionContractUserDisplayNamePattern},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{pushSubscriptionContractUserDisplayNamePattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning push subscription contract table with %q: %v", query, err)
		}
	}
}

func runPushSubscriptionRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewPushSubscriptionRepository(database)

	// Per-user (Phase 5) seed: a primary user (userA) the per-user assertions
	// are scoped to, and a second user (userB) that owns the decoy so the
	// ListByUser isolation assertion is meaningful.
	userA := createUserContentContractUser(t, database, pushSubscriptionContractUserADisplayName)
	userB := createUserContentContractUser(t, database, pushSubscriptionContractUserBDisplayName)

	// --- userID guard: a non-positive principal must fail fast before the DB. ---
	if _, err := repo.Create(ctx, &models.PushSubscription{Endpoint: pushSubscriptionContractEndpointPrefix + "guard", KeyP256dh: "k", KeyAuth: "a"}, 0); err == nil {
		t.Fatalf("Create(userID=0) returned nil error, want positive-userID guard failure")
	}
	if _, err := repo.ListByUser(ctx, 0); err == nil {
		t.Fatalf("ListByUser(userID=0) returned nil error, want positive-userID guard failure")
	}
	if err := repo.DeleteByEndpointAndUser(ctx, pushSubscriptionContractEndpointPrefix+"guard", 0); err == nil {
		t.Fatalf("DeleteByEndpointAndUser(userID=0) returned nil error, want positive-userID guard failure")
	}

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
		id, err := repo.Create(ctx, sub, userA)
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

	// --- Create stamps the owning user_id. ---
	if got := pushSubscriptionRowUserID(t, database, alpha.ID); got != userA {
		t.Fatalf("alpha.user_id = %d after Create(userA=%d), want %d", got, userA, userA)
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

	// Decoy row owned by a SECOND user (userB) so ListByUser isolation is
	// meaningful. It also keeps the global List exercised even when no migration
	// seeds this table.
	decoy := &models.PushSubscription{
		Endpoint:  "https://seed.decoy.push-subscriptions.example/alpha",
		KeyP256dh: "decoy-p256dh",
		KeyAuth:   "decoy-auth",
	}
	if _, err := repo.Create(ctx, decoy, userB); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}

	// --- ListByUser returns only the caller's rows; the decoy (userB) is excluded. ---
	userARows, err := repo.ListByUser(ctx, userA)
	if err != nil {
		t.Fatalf("ListByUser(userA) returned error: %v", err)
	}
	if len(userARows) != 3 {
		t.Fatalf("ListByUser(userA) len = %d, want 3 in %+v", len(userARows), userARows)
	}
	for _, sub := range userARows {
		if sub.Endpoint == decoy.Endpoint {
			t.Fatalf("ListByUser(userA) leaked userB's decoy subscription %q", decoy.Endpoint)
		}
	}
	userBRows, err := repo.ListByUser(ctx, userB)
	if err != nil {
		t.Fatalf("ListByUser(userB) returned error: %v", err)
	}
	if len(userBRows) != 1 || userBRows[0].Endpoint != decoy.Endpoint {
		t.Fatalf("ListByUser(userB) = %+v, want only the decoy endpoint %q", userBRows, decoy.Endpoint)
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
	// Global List (system broadcast) still returns userB's decoy too.
	if !pushSubscriptionListContainsEndpoint(subs, decoy.Endpoint) {
		t.Fatalf("global List() missing decoy endpoint %q owned by userB; system broadcast must see all rows", decoy.Endpoint)
	}

	// --- User-scoped delete cannot remove another user's row. userB cannot
	// delete userA's alpha subscription; it must report ErrNotFound and leave
	// the row intact. ---
	if err := repo.DeleteByEndpointAndUser(ctx, alpha.Endpoint, userB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByEndpointAndUser(alpha, userB) error = %v, want ErrNotFound (cross-user delete must not succeed)", err)
	}
	if _, err := repo.GetByEndpoint(ctx, alpha.Endpoint); err != nil {
		t.Fatalf("alpha subscription must remain after a cross-user delete attempt: %v", err)
	}

	// --- The owner can delete via the user-scoped path. ---
	if err := repo.DeleteByEndpointAndUser(ctx, alpha.Endpoint, userA); err != nil {
		t.Fatalf("DeleteByEndpointAndUser(alpha, userA) returned error: %v", err)
	}
	assertPushSubscriptionNotFound(t, repo, alpha.Endpoint)
	if err := repo.DeleteByEndpointAndUser(ctx, alpha.Endpoint, userA); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteByEndpointAndUser(alpha again, userA) error = %v, want ErrNotFound", err)
	}

	// --- Global Delete / DeleteByEndpoint (system paths) still work. ---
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
		t.Fatalf("GetByEndpoint(alpha after delete) error = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, gamma.ID); err != nil {
		t.Fatalf("Delete(gamma) returned error: %v", err)
	}
	if err := repo.Delete(ctx, gamma.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(gamma again) error = %v, want ErrNotFound", err)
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

func pushSubscriptionListContainsEndpoint(subs []models.PushSubscription, endpoint string) bool {
	for _, sub := range subs {
		if sub.Endpoint == endpoint {
			return true
		}
	}
	return false
}

// pushSubscriptionRowUserID reads back the owning user_id of a single push
// subscription row via a raw probe (the model intentionally omits user_id), so
// the contract can prove Create stamps the caller's id.
func pushSubscriptionRowUserID(t *testing.T, database *DB, id int64) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("SELECT user_id FROM push_subscriptions WHERE id = ?")
	var userID int64
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&userID); err != nil {
		t.Fatalf("reading push_subscriptions.user_id for id %d: %v", id, err)
	}
	return userID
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

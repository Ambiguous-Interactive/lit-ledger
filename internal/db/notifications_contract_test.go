package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/wallstop/lit-ledger/internal/models"
)

const (
	notificationContractSlug            = "notification"
	notificationContractCategoryPrefix  = "contract.notification."
	notificationContractCategoryPattern = notificationContractCategoryPrefix + "%"
)

func TestNotificationRepositoryContract(t *testing.T) {
	runRepositoryContract(t, notificationContractSlug, func(t *testing.T, database *DB) {
		cleanNotificationContractTables(t, database)
		t.Cleanup(func() {
			cleanNotificationContractTables(t, database)
		})
		runNotificationRepositoryContract(t, database)
	})
}

func cleanNotificationContractTables(t *testing.T, database *DB) {
	t.Helper()

	assertRepositoryContractPostgresIsolation(t, database, notificationContractSlug, "")

	query := database.Dialect().RewritePlaceholders("DELETE FROM notifications WHERE category LIKE ?")
	//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract category pattern is still bound as a parameter
	if _, err := database.Writer().ExecContext(context.Background(), query, notificationContractCategoryPattern); err != nil {
		t.Fatalf("cleaning notification contract table with %q: %v", query, err)
	}
}

func runNotificationRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewNotificationRepository(database)

	assertNotificationNotFound(t, repo, -1)

	// non-contract decoy row keeps the List-isolation logic exercised even when no migration seeds this table
	decoy := &models.Notification{
		Type:     "info",
		Title:    "Decoy Notification",
		Category: "seed.decoy.notification",
		IsRead:   false,
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	// Capture repository-wide baselines after the decoy but before contract
	// rows so List/UnreadCount assertions remain seed-resilient.
	_, baselineTotal, err := repo.List(ctx, 1, 0, false)
	if err != nil {
		t.Fatalf("List(baseline all) returned error: %v", err)
	}
	_, baselineUnreadTotal, err := repo.List(ctx, 1, 0, true)
	if err != nil {
		t.Fatalf("List(baseline unreadOnly=true) returned error: %v", err)
	}
	baselineUnreadCount, err := repo.UnreadCount(ctx)
	if err != nil {
		t.Fatalf("UnreadCount(baseline) returned error: %v", err)
	}
	if baselineUnreadCount != baselineUnreadTotal {
		t.Fatalf("UnreadCount(baseline) = %d, want List(unreadOnly=true) total %d", baselineUnreadCount, baselineUnreadTotal)
	}

	alpha := &models.Notification{
		Type:     "info",
		Title:    "Contract Alpha",
		Body:     "alpha contract body",
		Category: notificationContractCategoryPrefix + "alpha",
		IsRead:   false,
		Metadata: `{"id":"alpha"}`,
	}
	beta := &models.Notification{
		Type:     "success",
		Title:    "Contract Beta",
		Category: notificationContractCategoryPrefix + "beta",
		IsRead:   true,
	}
	gamma := &models.Notification{
		Type:     "warning",
		Title:    "Contract Gamma",
		Body:     "gamma contract body",
		Category: notificationContractCategoryPrefix + "gamma",
		IsRead:   false,
		Metadata: `{"id":"gamma"}`,
	}
	for _, n := range []*models.Notification{alpha, beta, gamma} {
		id, err := repo.Create(ctx, n)
		if err != nil {
			t.Fatalf("Create(%q) returned error: %v", n.Category, err)
		}
		if id <= 0 {
			t.Fatalf("Create(%q) id = %d, want > 0", n.Category, id)
		}
		if n.ID != id {
			t.Fatalf("Create(%q) notification.ID = %d, want %d", n.Category, n.ID, id)
		}
	}

	gotAlpha, err := repo.GetByID(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("GetByID(alpha) returned error: %v", err)
	}
	assertNotificationFields(t, gotAlpha, alpha)

	gotBeta, err := repo.GetByID(ctx, beta.ID)
	if err != nil {
		t.Fatalf("GetByID(beta) returned error: %v", err)
	}
	assertNotificationFields(t, gotBeta, beta)

	// Create() stamps CreatedAt via models.Now(); back-to-back inserts can land
	// on the same millisecond so the ORDER BY created_at DESC tie-break is
	// undefined. Assert set-membership over contract categories rather than
	// order, and verify the decoy is excluded from the contract slice.
	listed, listedTotal, err := repo.List(ctx, 100, 0, false)
	if err != nil {
		t.Fatalf("List(all) returned error: %v", err)
	}
	if listedTotal != baselineTotal+3 {
		t.Fatalf("List(all) total = %d, want %d", listedTotal, baselineTotal+3)
	}
	contractListed := filterNotificationContractRows(listed)
	if len(contractListed) != 3 {
		t.Fatalf("List(all) contract notifications len = %d, want 3 in all rows %+v", len(contractListed), listed)
	}
	gotCategories := map[string]models.Notification{}
	for _, n := range contractListed {
		if !strings.HasPrefix(n.Category, notificationContractCategoryPrefix) {
			t.Fatalf("List(all) contract slice included non-contract category %q", n.Category)
		}
		gotCategories[n.Category] = n
	}
	for _, want := range []*models.Notification{alpha, beta, gamma} {
		got, ok := gotCategories[want.Category]
		if !ok {
			t.Fatalf("List(all) missing contract category %q in rows %+v", want.Category, contractListed)
		}
		assertNotificationFields(t, &got, want)
	}

	unreadListed, unreadTotal, err := repo.List(ctx, 100, 0, true)
	if err != nil {
		t.Fatalf("List(unreadOnly=true) returned error: %v", err)
	}
	if unreadTotal != baselineUnreadTotal+2 {
		t.Fatalf("List(unreadOnly=true) total = %d, want %d", unreadTotal, baselineUnreadTotal+2)
	}
	contractUnread := filterNotificationContractRows(unreadListed)
	if len(contractUnread) != 2 {
		t.Fatalf("List(unreadOnly=true) contract notifications len = %d, want 2 in %+v", len(contractUnread), unreadListed)
	}
	gotUnreadCategories := map[string]models.Notification{}
	for _, n := range contractUnread {
		if n.IsRead {
			t.Fatalf("List(unreadOnly=true) returned read notification %q", n.Category)
		}
		gotUnreadCategories[n.Category] = n
	}
	for _, want := range []*models.Notification{alpha, gamma} {
		got, ok := gotUnreadCategories[want.Category]
		if !ok {
			t.Fatalf("List(unreadOnly=true) missing contract category %q in rows %+v", want.Category, contractUnread)
		}
		assertNotificationFields(t, &got, want)
	}

	unreadBefore, err := repo.UnreadCount(ctx)
	if err != nil {
		t.Fatalf("UnreadCount() returned error: %v", err)
	}
	if unreadBefore != baselineUnreadCount+2 {
		t.Fatalf("UnreadCount() = %d, want %d", unreadBefore, baselineUnreadCount+2)
	}

	if err := repo.MarkAsRead(ctx, alpha.ID); err != nil {
		t.Fatalf("MarkAsRead(alpha) returned error: %v", err)
	}
	gotAlpha, err = repo.GetByID(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("GetByID(alpha after MarkAsRead) returned error: %v", err)
	}
	if !gotAlpha.IsRead {
		t.Fatalf("GetByID(alpha after MarkAsRead).IsRead = false, want true")
	}
	alpha.IsRead = true

	if err := repo.MarkAsRead(ctx, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkAsRead(-1) error = %v, want ErrNotFound", err)
	}

	unreadAfter, err := repo.UnreadCount(ctx)
	if err != nil {
		t.Fatalf("UnreadCount() after MarkAsRead returned error: %v", err)
	}
	if unreadAfter != unreadBefore-1 {
		t.Fatalf("UnreadCount() after MarkAsRead = %d, want %d", unreadAfter, unreadBefore-1)
	}

	if err := repo.MarkAllAsRead(ctx); err != nil {
		t.Fatalf("MarkAllAsRead() returned error: %v", err)
	}
	zeroUnread, err := repo.UnreadCount(ctx)
	if err != nil {
		t.Fatalf("UnreadCount() after MarkAllAsRead returned error: %v", err)
	}
	if zeroUnread != 0 {
		t.Fatalf("UnreadCount() after MarkAllAsRead = %d, want 0", zeroUnread)
	}
	gotGamma, err := repo.GetByID(ctx, gamma.ID)
	if err != nil {
		t.Fatalf("GetByID(gamma after MarkAllAsRead) returned error: %v", err)
	}
	if !gotGamma.IsRead {
		t.Fatalf("GetByID(gamma after MarkAllAsRead).IsRead = false, want true")
	}
	gamma.IsRead = true
	decoy.IsRead = true

	// beta was created with IsRead: true; MarkAllAsRead must leave already-read rows alone.
	// A regression that swapped WHERE is_read = 0 to WHERE is_read = 1 would otherwise pass.
	gotBetaAfterMarkAll, err := repo.GetByID(ctx, beta.ID)
	if err != nil {
		t.Fatalf("GetByID(beta after MarkAllAsRead) returned error: %v", err)
	}
	if !gotBetaAfterMarkAll.IsRead {
		t.Fatalf("GetByID(beta after MarkAllAsRead).IsRead = false, want true (already-read row must remain read)")
	}

	// MarkAllAsRead with no unread rows should not error and should leave counts at 0.
	if err := repo.MarkAllAsRead(ctx); err != nil {
		t.Fatalf("MarkAllAsRead() repeated returned error: %v", err)
	}
	zeroUnread, err = repo.UnreadCount(ctx)
	if err != nil {
		t.Fatalf("UnreadCount() after repeated MarkAllAsRead returned error: %v", err)
	}
	if zeroUnread != 0 {
		t.Fatalf("UnreadCount() after repeated MarkAllAsRead = %d, want 0", zeroUnread)
	}

	// Drive a deterministic DeleteOlderThan by rewriting created_at directly:
	// Create() stamps CreatedAt via models.Now(), so we cannot inject a past
	// timestamp through the public API. Set alpha's created_at to a known past
	// time and gamma's to a known future time, then DeleteOlderThan(cutoff)
	// must remove alpha but keep gamma.
	const alphaCreatedAtMs = int64(1_700_000_000_001)
	const gammaCreatedAtMs = int64(1_700_000_000_500)
	const cutoffMs = int64(1_700_000_000_100)
	setNotificationCreatedAt(t, database, alpha.ID, alphaCreatedAtMs)
	alpha.CreatedAt = models.FromUnixMilli(alphaCreatedAtMs)
	setNotificationCreatedAt(t, database, gamma.ID, gammaCreatedAtMs)
	gamma.CreatedAt = models.FromUnixMilli(gammaCreatedAtMs)

	deleted, err := repo.DeleteOlderThan(ctx, models.FromUnixMilli(cutoffMs))
	if err != nil {
		t.Fatalf("DeleteOlderThan returned error: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("DeleteOlderThan returned affected = %d, want 1", deleted)
	}
	assertNotificationNotFound(t, repo, alpha.ID)
	// Re-fetch each survivor and re-assert full field content — a regression
	// that turned DeleteOlderThan into an UPDATE on survivors would otherwise
	// pass a presence-only check.
	gotGammaAfterDelete, err := repo.GetByID(ctx, gamma.ID)
	if err != nil {
		t.Fatalf("GetByID(gamma after DeleteOlderThan) returned error: %v", err)
	}
	assertNotificationFields(t, gotGammaAfterDelete, gamma)
	gotBetaAfterDelete, err := repo.GetByID(ctx, beta.ID)
	if err != nil {
		t.Fatalf("GetByID(beta after DeleteOlderThan) returned error: %v", err)
	}
	assertNotificationFields(t, gotBetaAfterDelete, beta)
	gotDecoyAfterDelete, err := repo.GetByID(ctx, decoy.ID)
	if err != nil {
		t.Fatalf("GetByID(decoy after DeleteOlderThan) returned error: %v", err)
	}
	assertNotificationFields(t, gotDecoyAfterDelete, decoy)

	// DeleteOlderThan with a cutoff older than every remaining row deletes
	// nothing and must NOT return ErrNotFound — it returns affected = 0.
	deletedNone, err := repo.DeleteOlderThan(ctx, models.FromUnixMilli(0))
	if err != nil {
		t.Fatalf("DeleteOlderThan(epoch) returned error: %v", err)
	}
	if deletedNone != 0 {
		t.Fatalf("DeleteOlderThan(epoch) returned affected = %d, want 0", deletedNone)
	}

	if err := repo.Delete(ctx, gamma.ID); err != nil {
		t.Fatalf("Delete(gamma) returned error: %v", err)
	}
	assertNotificationNotFound(t, repo, gamma.ID)
	if err := repo.Delete(ctx, gamma.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete(gamma again) error = %v, want ErrNotFound", err)
	}

	// beta should still exist and be readable
	if _, err := repo.GetByID(ctx, beta.ID); err != nil {
		t.Fatalf("GetByID(beta after deletes) returned error: %v", err)
	}
}

func setNotificationCreatedAt(t *testing.T, database *DB, id, createdAtMs int64) {
	t.Helper()

	query := database.Dialect().RewritePlaceholders("UPDATE notifications SET created_at = ? WHERE id = ?")
	//#nosec G701 -- test helper SQL is test-owned and only dialect placeholder rewriting changes it; createdAtMs and id are still bound as parameters
	result, err := database.Writer().ExecContext(context.Background(), query, createdAtMs, id)
	if err != nil {
		t.Fatalf("setNotificationCreatedAt(%d, %d) returned error: %v", id, createdAtMs, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("setNotificationCreatedAt(%d, %d) rows affected error: %v", id, createdAtMs, err)
	}
	if affected != 1 {
		t.Fatalf("setNotificationCreatedAt(%d, %d) affected = %d, want 1", id, createdAtMs, affected)
	}
}

func filterNotificationContractRows(notifications []models.Notification) []models.Notification {
	var contractNotifications []models.Notification
	for _, n := range notifications {
		if strings.HasPrefix(n.Category, notificationContractCategoryPrefix) {
			contractNotifications = append(contractNotifications, n)
		}
	}
	return contractNotifications
}

func assertNotificationFields(t *testing.T, got, want *models.Notification) {
	t.Helper()

	if got == nil {
		t.Fatal("notification = nil, want non-nil")
	}
	if got.ID != want.ID {
		t.Fatalf("notification.ID = %d, want %d", got.ID, want.ID)
	}
	if got.Type != want.Type {
		t.Fatalf("notification.Type = %q, want %q", got.Type, want.Type)
	}
	if got.Title != want.Title {
		t.Fatalf("notification.Title = %q, want %q", got.Title, want.Title)
	}
	if got.Body != want.Body {
		t.Fatalf("notification.Body = %q, want %q", got.Body, want.Body)
	}
	if got.Category != want.Category {
		t.Fatalf("notification.Category = %q, want %q", got.Category, want.Category)
	}
	if got.IsRead != want.IsRead {
		t.Fatalf("notification.IsRead = %v, want %v", got.IsRead, want.IsRead)
	}
	if got.Metadata != want.Metadata {
		t.Fatalf("notification.Metadata = %q, want %q", got.Metadata, want.Metadata)
	}
	if got.CreatedAt.Time.UnixMilli() != want.CreatedAt.Time.UnixMilli() {
		t.Fatalf("notification.CreatedAt = %d, want %d", got.CreatedAt.Time.UnixMilli(), want.CreatedAt.Time.UnixMilli())
	}
}

func assertNotificationNotFound(t *testing.T, repo *NotificationRepository, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d) error = %v, want ErrNotFound", id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d) notification = %+v, want nil", id, got)
	}
}

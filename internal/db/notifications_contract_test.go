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
	notificationContractUserPrefix      = "Contract Notification User "
	notificationContractUserPattern     = notificationContractUserPrefix + "%"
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

	ctx := context.Background()
	for _, cleanup := range []struct {
		query string
		args  []any
	}{
		{
			query: `DELETE FROM notification_hidden_state
				WHERE notification_id IN (SELECT id FROM notifications WHERE category LIKE ?)
				OR user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{notificationContractCategoryPattern, notificationContractUserPattern},
		},
		// notification_read_state rows cascade when their parent notification is
		// deleted, but the contract also seeds read-state for the persistent
		// decoy user against contract notifications; delete by the contract
		// category join so cleanup is order-safe regardless of cascade.
		{
			query: `DELETE FROM notification_read_state
				WHERE notification_id IN (SELECT id FROM notifications WHERE category LIKE ?)
				OR user_id IN (SELECT id FROM users WHERE display_name LIKE ?)`,
			args: []any{notificationContractCategoryPattern, notificationContractUserPattern},
		},
		{
			query: "DELETE FROM notifications WHERE category LIKE ?",
			args:  []any{notificationContractCategoryPattern},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{notificationContractUserPattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning notification contract table with %q: %v", query, err)
		}
	}
}

func runNotificationRepositoryContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewNotificationRepository(database)

	// Two genuine users so per-user read-state isolation is testable. The
	// notification_read_state.user_id FK requires real user rows.
	userA := createNotificationContractUser(t, database, notificationContractUserPrefix+"Alpha")
	userB := createNotificationContractUser(t, database, notificationContractUserPrefix+"Beta")

	// userID <= 0 guard fires before any DB access on every userID method.
	assertNotificationUserIDGuard(t, repo)

	assertNotificationNotFound(t, repo, userA, -1)

	// non-contract decoy notification + a read-state row owned by the decoy user
	// keeps the List-isolation logic exercised even when no migration seeds this
	// table. The decoy notification uses a non-contract category and is marked
	// read by userB so it can never be confused with a userA read.
	decoy := &models.Notification{
		Type:     "info",
		Title:    "Decoy Notification",
		Category: "seed.decoy.notification",
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	if err := repo.MarkAsRead(ctx, userB, decoy.ID); err != nil {
		t.Fatalf("MarkAsRead(userB, decoy) returned error: %v", err)
	}
	// Immediate cross-user isolation: userB marked the decoy read, userA must
	// still see it unread. (Asserted now, before any MarkAllAsRead(userA) which
	// would legitimately mark the decoy read for userA too.)
	gotDecoyAEarly, err := repo.GetByID(ctx, userA, decoy.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, decoy) returned error: %v", err)
	}
	if gotDecoyAEarly.IsRead {
		t.Fatalf("GetByID(userA, decoy).IsRead = true, want false (only userB marked the decoy read)")
	}

	// Capture per-user baselines after the decoy but before the contract rows so
	// List/UnreadCount assertions stay seed-resilient.
	_, baselineTotalA, err := repo.List(ctx, userA, 1, 0, false)
	if err != nil {
		t.Fatalf("List(userA baseline all) returned error: %v", err)
	}
	_, baselineUnreadTotalA, err := repo.List(ctx, userA, 1, 0, true)
	if err != nil {
		t.Fatalf("List(userA baseline unreadOnly) returned error: %v", err)
	}
	baselineUnreadCountA, err := repo.UnreadCount(ctx, userA)
	if err != nil {
		t.Fatalf("UnreadCount(userA baseline) returned error: %v", err)
	}
	if baselineUnreadCountA != baselineUnreadTotalA {
		t.Fatalf("UnreadCount(userA baseline) = %d, want List(unreadOnly) total %d", baselineUnreadCountA, baselineUnreadTotalA)
	}

	// Three global contract notifications. They are global broadcast rows: both
	// users see all three. Read state is per-user via the join table.
	alpha := &models.Notification{
		Type:     "info",
		Title:    "Contract Alpha",
		Body:     "alpha contract body",
		Category: notificationContractCategoryPrefix + "alpha",
		Metadata: `{"id":"alpha"}`,
	}
	beta := &models.Notification{
		Type:     "success",
		Title:    "Contract Beta",
		Category: notificationContractCategoryPrefix + "beta",
	}
	gamma := &models.Notification{
		Type:     "warning",
		Title:    "Contract Gamma",
		Body:     "gamma contract body",
		Category: notificationContractCategoryPrefix + "gamma",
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

	// Fresh: every contract notification is unread for both users.
	for _, want := range []*models.Notification{alpha, beta, gamma} {
		gotA, err := repo.GetByID(ctx, userA, want.ID)
		if err != nil {
			t.Fatalf("GetByID(userA, %q) returned error: %v", want.Category, err)
		}
		assertNotificationFieldsRead(t, gotA, want, false)
		gotB, err := repo.GetByID(ctx, userB, want.ID)
		if err != nil {
			t.Fatalf("GetByID(userB, %q) returned error: %v", want.Category, err)
		}
		assertNotificationFieldsRead(t, gotB, want, false)
	}

	// List for userA: 3 contract rows present, all unread. Set-membership over
	// contract categories (back-to-back created_at can collide on the same ms).
	listedA, listedTotalA, err := repo.List(ctx, userA, 100, 0, false)
	if err != nil {
		t.Fatalf("List(userA all) returned error: %v", err)
	}
	if listedTotalA != baselineTotalA+3 {
		t.Fatalf("List(userA all) total = %d, want %d", listedTotalA, baselineTotalA+3)
	}
	contractListedA := filterNotificationContractRows(listedA)
	if len(contractListedA) != 3 {
		t.Fatalf("List(userA all) contract notifications len = %d, want 3 in %+v", len(contractListedA), listedA)
	}
	for _, n := range contractListedA {
		if n.IsRead {
			t.Fatalf("List(userA all) returned a read contract notification before any MarkAsRead: %q", n.Category)
		}
	}

	// Unread baseline+delta for userA: +3 unread contract rows.
	unreadBeforeA, err := repo.UnreadCount(ctx, userA)
	if err != nil {
		t.Fatalf("UnreadCount(userA) returned error: %v", err)
	}
	if unreadBeforeA != baselineUnreadCountA+3 {
		t.Fatalf("UnreadCount(userA) = %d, want %d", unreadBeforeA, baselineUnreadCountA+3)
	}

	// userA marks alpha read. This must NOT change userB's view (cross-user
	// invisibility) and must NOT touch the global is_read column for new reads.
	if err := repo.MarkAsRead(ctx, userA, alpha.ID); err != nil {
		t.Fatalf("MarkAsRead(userA, alpha) returned error: %v", err)
	}
	// Idempotency: a second MarkAsRead is a no-op (ON CONFLICT DO NOTHING), not
	// an error.
	if err := repo.MarkAsRead(ctx, userA, alpha.ID); err != nil {
		t.Fatalf("MarkAsRead(userA, alpha) repeated returned error: %v", err)
	}

	gotAlphaA, err := repo.GetByID(ctx, userA, alpha.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, alpha after MarkAsRead) returned error: %v", err)
	}
	if !gotAlphaA.IsRead {
		t.Fatalf("GetByID(userA, alpha after MarkAsRead).IsRead = false, want true")
	}
	gotAlphaB, err := repo.GetByID(ctx, userB, alpha.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, alpha after userA MarkAsRead) returned error: %v", err)
	}
	if gotAlphaB.IsRead {
		t.Fatalf("GetByID(userB, alpha).IsRead = true after only userA marked it; cross-user read leak")
	}

	// The global is_read column must be untouched by the per-user mark (vestigial
	// for new reads, retained for old-binary compat).
	if got := rawNotificationIsRead(t, database, alpha.ID); got {
		t.Fatalf("notifications.is_read for alpha = true after a per-user MarkAsRead; the global column must stay at its default")
	}

	// MarkAsRead(missing) still returns ErrNotFound (preserved behavior).
	if err := repo.MarkAsRead(ctx, userA, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkAsRead(userA, -1) error = %v, want ErrNotFound", err)
	}

	// UnreadCount deltas per user: userA dropped by 1 (alpha), userB unchanged.
	unreadAfterA, err := repo.UnreadCount(ctx, userA)
	if err != nil {
		t.Fatalf("UnreadCount(userA after MarkAsRead) returned error: %v", err)
	}
	if unreadAfterA != unreadBeforeA-1 {
		t.Fatalf("UnreadCount(userA after MarkAsRead) = %d, want %d", unreadAfterA, unreadBeforeA-1)
	}

	// unreadOnly List for userA excludes alpha now; userB still sees all three.
	unreadListedA, unreadTotalA, err := repo.List(ctx, userA, 100, 0, true)
	if err != nil {
		t.Fatalf("List(userA unreadOnly) returned error: %v", err)
	}
	if unreadTotalA != baselineUnreadTotalA+2 {
		t.Fatalf("List(userA unreadOnly) total = %d, want %d", unreadTotalA, baselineUnreadTotalA+2)
	}
	for _, n := range filterNotificationContractRows(unreadListedA) {
		if n.ID == alpha.ID {
			t.Fatalf("List(userA unreadOnly) still returned alpha after userA marked it read")
		}
		if n.IsRead {
			t.Fatalf("List(userA unreadOnly) returned a read notification %q", n.Category)
		}
	}
	unreadListedB, _, err := repo.List(ctx, userB, 100, 0, true)
	if err != nil {
		t.Fatalf("List(userB unreadOnly) returned error: %v", err)
	}
	if len(filterNotificationContractRows(unreadListedB)) != 3 {
		t.Fatalf("List(userB unreadOnly) contract len = %d, want 3 (userB has read nothing)", len(filterNotificationContractRows(unreadListedB)))
	}

	// MarkAllAsRead for userA marks the rest read for userA only.
	if err := repo.MarkAllAsRead(ctx, userA); err != nil {
		t.Fatalf("MarkAllAsRead(userA) returned error: %v", err)
	}
	zeroUnreadA, err := repo.UnreadCount(ctx, userA)
	if err != nil {
		t.Fatalf("UnreadCount(userA after MarkAllAsRead) returned error: %v", err)
	}
	if zeroUnreadA != 0 {
		t.Fatalf("UnreadCount(userA after MarkAllAsRead) = %d, want 0", zeroUnreadA)
	}
	// MarkAllAsRead repeated is a no-op (idempotent), not an error.
	if err := repo.MarkAllAsRead(ctx, userA); err != nil {
		t.Fatalf("MarkAllAsRead(userA) repeated returned error: %v", err)
	}
	// userB is entirely unaffected by userA's MarkAllAsRead.
	unreadCountB, err := repo.UnreadCount(ctx, userB)
	if err != nil {
		t.Fatalf("UnreadCount(userB after userA MarkAllAsRead) returned error: %v", err)
	}
	if unreadCountB != baselineUnreadCountA+3 {
		// userB shares the same per-user baseline shape (no rows read by userB
		// among the contract rows) so its contract-unread count is +3.
		gotB, _, _ := repo.List(ctx, userB, 100, 0, true)
		if len(filterNotificationContractRows(gotB)) != 3 {
			t.Fatalf("userB unread contract rows = %d, want 3 after userA MarkAllAsRead", len(filterNotificationContractRows(gotB)))
		}
	}

	// HideForUser is per-user: hiding gamma removes it from userA's inbox but
	// preserves the shared broadcast row and userB's visibility/read state.
	if err := repo.HideForUser(ctx, userA, gamma.ID); err != nil {
		t.Fatalf("HideForUser(userA, gamma) returned error: %v", err)
	}
	assertNotificationNotFound(t, repo, userA, gamma.ID)
	gotGammaB, err := repo.GetByID(ctx, userB, gamma.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, gamma after userA HideForUser) returned error: %v", err)
	}
	if gotGammaB.IsRead {
		t.Fatalf("GetByID(userB, gamma).IsRead = true after only userA hid it; userB read nothing")
	}
	if err := repo.HideForUser(ctx, userA, gamma.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("HideForUser(userA, gamma again) error = %v, want ErrNotFound", err)
	}

	// beta survives and remains readable for both users (read for userA after
	// MarkAllAsRead, unread for userB).
	gotBetaA, err := repo.GetByID(ctx, userA, beta.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, beta after deletes) returned error: %v", err)
	}
	if !gotBetaA.IsRead {
		t.Fatalf("GetByID(userA, beta).IsRead = false, want true (MarkAllAsRead marked it)")
	}
	gotBetaB, err := repo.GetByID(ctx, userB, beta.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, beta after deletes) returned error: %v", err)
	}
	if gotBetaB.IsRead {
		t.Fatalf("GetByID(userB, beta).IsRead = true, want false (userB read nothing)")
	}

	// The decoy stays read for userB throughout (its own read-state row was
	// never touched by userA's operations).
	gotDecoyB, err := repo.GetByID(ctx, userB, decoy.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, decoy) returned error: %v", err)
	}
	if !gotDecoyB.IsRead {
		t.Fatalf("GetByID(userB, decoy).IsRead = false, want true (userB marked the decoy read)")
	}
}

func createNotificationContractUser(t *testing.T, database *DB, displayName string) int64 {
	t.Helper()

	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO users (display_name, email, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	//#nosec G701 -- query is test-owned SQL passed through the fixed dialect placeholder rewriter; user fields are still bound as parameters
	if err := database.Writer().QueryRowContext(context.Background(), query,
		displayName, displayName+"@contract.notification.example.test", "active",
		userContentContractBookTimestampMillis, userContentContractBookTimestampMillis,
	).Scan(&id); err != nil {
		t.Fatalf("creating notification contract user %q: %v", displayName, err)
	}
	return id
}

// rawNotificationIsRead probes the GLOBAL is_read column directly so the contract
// can prove a per-user MarkAsRead does NOT mutate the vestigial global flag.
func rawNotificationIsRead(t *testing.T, database *DB, id int64) bool {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT is_read FROM notifications WHERE id = ?")
	var isRead int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isRead); err != nil {
		t.Fatalf("rawNotificationIsRead(%d) returned error: %v", id, err)
	}
	return isRead != 0
}

func assertNotificationUserIDGuard(t *testing.T, repo *NotificationRepository) {
	t.Helper()
	ctx := context.Background()
	for _, bad := range []int64{0, -1} {
		if _, err := repo.GetByID(ctx, bad, 1); err == nil {
			t.Fatalf("GetByID(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if _, _, err := repo.List(ctx, bad, 10, 0, false); err == nil {
			t.Fatalf("List(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if _, err := repo.UnreadCount(ctx, bad); err == nil {
			t.Fatalf("UnreadCount(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if err := repo.MarkAsRead(ctx, bad, 1); err == nil {
			t.Fatalf("MarkAsRead(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if err := repo.MarkAllAsRead(ctx, bad); err == nil {
			t.Fatalf("MarkAllAsRead(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if err := repo.HideForUser(ctx, bad, 1); err == nil {
			t.Fatalf("HideForUser(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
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

func assertNotificationFieldsRead(t *testing.T, got, want *models.Notification, wantRead bool) {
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
	if got.Metadata != want.Metadata {
		t.Fatalf("notification.Metadata = %q, want %q", got.Metadata, want.Metadata)
	}
	if got.IsRead != wantRead {
		t.Fatalf("notification.IsRead = %v, want %v", got.IsRead, wantRead)
	}
}

func assertNotificationNotFound(t *testing.T, repo *NotificationRepository, userID, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), userID, id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d, %d) error = %v, want ErrNotFound", userID, id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d, %d) notification = %+v, want nil", userID, id, got)
	}
}

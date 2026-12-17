package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
)

const (
	notificationContractSlug            = "notification"
	notificationContractCategoryPrefix  = "contract.notification."
	notificationContractCategoryPattern = notificationContractCategoryPrefix + "%"
	notificationContractUserPrefix      = "Contract Notification User "
	notificationContractUserPattern     = notificationContractUserPrefix + "%"
	notificationContractLibraryPrefix   = "Contract Notification Library "
	notificationContractLibraryPattern  = notificationContractLibraryPrefix + "%"
	// notificationContractScopePrefix isolates the library-scope contract's own
	// notifications from the SYSTEM-notification contract rows so each section's
	// List assertions count only its own rows.
	notificationContractScopePrefix = notificationContractCategoryPrefix + "scoped."
)

func TestNotificationRepositoryContract(t *testing.T) {
	runRepositoryContract(t, notificationContractSlug, func(t *testing.T, database *DB) {
		cleanNotificationContractTables(t, database)
		t.Cleanup(func() {
			cleanNotificationContractTables(t, database)
		})
		runNotificationRepositoryContract(t, database)
		runNotificationLibraryScopeContract(t, database)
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
			query: `DELETE FROM library_memberships
				WHERE user_id IN (SELECT id FROM users WHERE display_name LIKE ?)
				OR library_id IN (SELECT id FROM libraries WHERE name LIKE ?)`,
			args: []any{notificationContractUserPattern, notificationContractLibraryPattern},
		},
		{
			query: "DELETE FROM users WHERE display_name LIKE ?",
			args:  []any{notificationContractUserPattern},
		},
		{
			query: "DELETE FROM libraries WHERE name LIKE ?",
			args:  []any{notificationContractLibraryPattern},
		},
	} {
		query := database.Dialect().RewritePlaceholders(cleanup.query)
		//#nosec G701 -- cleanup SQL is test-owned and only dialect placeholder rewriting changes it; the contract patterns are still bound as parameters
		if _, err := database.Writer().ExecContext(ctx, query, cleanup.args...); err != nil {
			t.Fatalf("cleaning notification contract table with %q: %v", query, err)
		}
	}
}

// runNotificationRepositoryContract exercises the per-user read/hide state on
// SYSTEM notifications (nil library_id). SYSTEM notifications are visible only
// to instance admins, so every read/state-write here passes unrestricted=true.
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

	assertNotificationNotFound(t, repo, userA, true, -1)

	// non-contract decoy notification + a read-state row owned by the decoy user
	// keeps the List-isolation logic exercised even when no migration seeds this
	// table. The decoy notification uses a non-contract category and is marked
	// read by userB so it can never be confused with a userA read. It is a
	// SYSTEM notification (nil library_id), seen only with unrestricted=true.
	decoy := &models.Notification{
		Type:     "info",
		Title:    "Decoy Notification",
		Category: "seed.decoy.notification",
	}
	if _, err := repo.Create(ctx, decoy); err != nil {
		t.Fatalf("Create(decoy) returned error: %v", err)
	}
	if err := repo.MarkAsRead(ctx, userB, true, decoy.ID); err != nil {
		t.Fatalf("MarkAsRead(userB, decoy) returned error: %v", err)
	}
	// Immediate cross-user isolation: userB marked the decoy read, userA must
	// still see it unread. (Asserted now, before any MarkAllAsRead(userA) which
	// would legitimately mark the decoy read for userA too.)
	gotDecoyAEarly, err := repo.GetByID(ctx, userA, true, decoy.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, decoy) returned error: %v", err)
	}
	if gotDecoyAEarly.IsRead {
		t.Fatalf("GetByID(userA, decoy).IsRead = true, want false (only userB marked the decoy read)")
	}

	// Capture per-user baselines after the decoy but before the contract rows so
	// List/UnreadCount assertions stay seed-resilient.
	_, baselineTotalA, err := repo.List(ctx, userA, true, 1, 0, false)
	if err != nil {
		t.Fatalf("List(userA baseline all) returned error: %v", err)
	}
	_, baselineUnreadTotalA, err := repo.List(ctx, userA, true, 1, 0, true)
	if err != nil {
		t.Fatalf("List(userA baseline unreadOnly) returned error: %v", err)
	}
	baselineUnreadCountA, err := repo.UnreadCount(ctx, userA, true)
	if err != nil {
		t.Fatalf("UnreadCount(userA baseline) returned error: %v", err)
	}
	if baselineUnreadCountA != baselineUnreadTotalA {
		t.Fatalf("UnreadCount(userA baseline) = %d, want List(unreadOnly) total %d", baselineUnreadCountA, baselineUnreadTotalA)
	}

	// Three SYSTEM contract notifications. They have nil library_id: both users
	// (as admins) see all three. Read state is per-user via the join table.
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

	// Raw on-disk probe: a SYSTEM notification persists library_id = NULL. This
	// pins the system-notification write (mirrors the rawNotificationIsRead
	// nullable-column probe style) so a future default-stamp regression is caught.
	if got := rawNotificationLibraryIDIsNull(t, database, alpha.ID); !got {
		t.Fatalf("notifications.library_id for SYSTEM alpha is NOT NULL; system notifications must persist a NULL library_id")
	}

	// Fresh: every contract notification is unread for both users (as admins).
	for _, want := range []*models.Notification{alpha, beta, gamma} {
		gotA, err := repo.GetByID(ctx, userA, true, want.ID)
		if err != nil {
			t.Fatalf("GetByID(userA, %q) returned error: %v", want.Category, err)
		}
		assertNotificationFieldsRead(t, gotA, want, false)
		if gotA.LibraryID != nil {
			t.Fatalf("GetByID(userA, %q).LibraryID = %v, want nil (SYSTEM)", want.Category, gotA.LibraryID)
		}
		gotB, err := repo.GetByID(ctx, userB, true, want.ID)
		if err != nil {
			t.Fatalf("GetByID(userB, %q) returned error: %v", want.Category, err)
		}
		assertNotificationFieldsRead(t, gotB, want, false)
	}

	// A non-admin (unrestricted=false) sees NONE of the SYSTEM notifications, and
	// a GetByID/MarkAsRead/HideForUser of one behaves as ErrNotFound.
	if _, restrictedTotal, err := repo.List(ctx, userA, false, 100, 0, false); err != nil || restrictedTotal != 0 {
		t.Fatalf("List(userA restricted) total = %d, err = %v; want 0, nil (SYSTEM notifications hidden from non-admins)", restrictedTotal, err)
	}
	if got, err := repo.UnreadCount(ctx, userA, false); err != nil || got != 0 {
		t.Fatalf("UnreadCount(userA restricted) = %d, err = %v; want 0, nil", got, err)
	}
	assertNotificationNotFound(t, repo, userA, false, alpha.ID)
	if err := repo.MarkAsRead(ctx, userA, false, alpha.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkAsRead(userA restricted, SYSTEM alpha) err = %v, want ErrNotFound", err)
	}
	if err := repo.HideForUser(ctx, userA, false, alpha.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("HideForUser(userA restricted, SYSTEM alpha) err = %v, want ErrNotFound", err)
	}

	// List for userA (admin): 3 contract rows present, all unread. Set-membership
	// over contract categories (back-to-back created_at can collide on same ms).
	listedA, listedTotalA, err := repo.List(ctx, userA, true, 100, 0, false)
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
	unreadBeforeA, err := repo.UnreadCount(ctx, userA, true)
	if err != nil {
		t.Fatalf("UnreadCount(userA) returned error: %v", err)
	}
	if unreadBeforeA != baselineUnreadCountA+3 {
		t.Fatalf("UnreadCount(userA) = %d, want %d", unreadBeforeA, baselineUnreadCountA+3)
	}

	// userA marks alpha read. This must NOT change userB's view (cross-user
	// invisibility) and must NOT touch the global is_read column for new reads.
	if err := repo.MarkAsRead(ctx, userA, true, alpha.ID); err != nil {
		t.Fatalf("MarkAsRead(userA, alpha) returned error: %v", err)
	}
	// Idempotency: a second MarkAsRead is a no-op (ON CONFLICT DO NOTHING), not
	// an error.
	if err := repo.MarkAsRead(ctx, userA, true, alpha.ID); err != nil {
		t.Fatalf("MarkAsRead(userA, alpha) repeated returned error: %v", err)
	}

	gotAlphaA, err := repo.GetByID(ctx, userA, true, alpha.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, alpha after MarkAsRead) returned error: %v", err)
	}
	if !gotAlphaA.IsRead {
		t.Fatalf("GetByID(userA, alpha after MarkAsRead).IsRead = false, want true")
	}
	gotAlphaB, err := repo.GetByID(ctx, userB, true, alpha.ID)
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
	if err := repo.MarkAsRead(ctx, userA, true, -1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkAsRead(userA, -1) error = %v, want ErrNotFound", err)
	}

	// UnreadCount deltas per user: userA dropped by 1 (alpha), userB unchanged.
	unreadAfterA, err := repo.UnreadCount(ctx, userA, true)
	if err != nil {
		t.Fatalf("UnreadCount(userA after MarkAsRead) returned error: %v", err)
	}
	if unreadAfterA != unreadBeforeA-1 {
		t.Fatalf("UnreadCount(userA after MarkAsRead) = %d, want %d", unreadAfterA, unreadBeforeA-1)
	}

	// unreadOnly List for userA excludes alpha now; userB still sees all three.
	unreadListedA, unreadTotalA, err := repo.List(ctx, userA, true, 100, 0, true)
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
	unreadListedB, _, err := repo.List(ctx, userB, true, 100, 0, true)
	if err != nil {
		t.Fatalf("List(userB unreadOnly) returned error: %v", err)
	}
	if len(filterNotificationContractRows(unreadListedB)) != 3 {
		t.Fatalf("List(userB unreadOnly) contract len = %d, want 3 (userB has read nothing)", len(filterNotificationContractRows(unreadListedB)))
	}

	// MarkAllAsRead for userA marks the rest read for userA only.
	if err := repo.MarkAllAsRead(ctx, userA, true); err != nil {
		t.Fatalf("MarkAllAsRead(userA) returned error: %v", err)
	}
	zeroUnreadA, err := repo.UnreadCount(ctx, userA, true)
	if err != nil {
		t.Fatalf("UnreadCount(userA after MarkAllAsRead) returned error: %v", err)
	}
	if zeroUnreadA != 0 {
		t.Fatalf("UnreadCount(userA after MarkAllAsRead) = %d, want 0", zeroUnreadA)
	}
	// MarkAllAsRead repeated is a no-op (idempotent), not an error.
	if err := repo.MarkAllAsRead(ctx, userA, true); err != nil {
		t.Fatalf("MarkAllAsRead(userA) repeated returned error: %v", err)
	}
	// userB is entirely unaffected by userA's MarkAllAsRead.
	unreadCountB, err := repo.UnreadCount(ctx, userB, true)
	if err != nil {
		t.Fatalf("UnreadCount(userB after userA MarkAllAsRead) returned error: %v", err)
	}
	if unreadCountB != baselineUnreadCountA+3 {
		// userB shares the same per-user baseline shape (no rows read by userB
		// among the contract rows) so its contract-unread count is +3.
		gotB, _, _ := repo.List(ctx, userB, true, 100, 0, true)
		if len(filterNotificationContractRows(gotB)) != 3 {
			t.Fatalf("userB unread contract rows = %d, want 3 after userA MarkAllAsRead", len(filterNotificationContractRows(gotB)))
		}
	}

	// HideForUser is per-user: hiding gamma removes it from userA's inbox but
	// preserves the shared broadcast row and userB's visibility/read state.
	if err := repo.HideForUser(ctx, userA, true, gamma.ID); err != nil {
		t.Fatalf("HideForUser(userA, gamma) returned error: %v", err)
	}
	assertNotificationNotFound(t, repo, userA, true, gamma.ID)
	gotGammaB, err := repo.GetByID(ctx, userB, true, gamma.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, gamma after userA HideForUser) returned error: %v", err)
	}
	if gotGammaB.IsRead {
		t.Fatalf("GetByID(userB, gamma).IsRead = true after only userA hid it; userB read nothing")
	}
	if err := repo.HideForUser(ctx, userA, true, gamma.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("HideForUser(userA, gamma again) error = %v, want ErrNotFound", err)
	}

	// beta survives and remains readable for both users (read for userA after
	// MarkAllAsRead, unread for userB).
	gotBetaA, err := repo.GetByID(ctx, userA, true, beta.ID)
	if err != nil {
		t.Fatalf("GetByID(userA, beta after deletes) returned error: %v", err)
	}
	if !gotBetaA.IsRead {
		t.Fatalf("GetByID(userA, beta).IsRead = false, want true (MarkAllAsRead marked it)")
	}
	gotBetaB, err := repo.GetByID(ctx, userB, true, beta.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, beta after deletes) returned error: %v", err)
	}
	if gotBetaB.IsRead {
		t.Fatalf("GetByID(userB, beta).IsRead = true, want false (userB read nothing)")
	}

	// The decoy stays read for userB throughout (its own read-state row was
	// never touched by userA's operations).
	gotDecoyB, err := repo.GetByID(ctx, userB, true, decoy.ID)
	if err != nil {
		t.Fatalf("GetByID(userB, decoy) returned error: %v", err)
	}
	if !gotDecoyB.IsRead {
		t.Fatalf("GetByID(userB, decoy).IsRead = false, want true (userB marked the decoy read)")
	}
}

// runNotificationLibraryScopeContract proves the Phase 6 library scoping: a
// member of library A sees only library A's notification via
// List/GetByID/UnreadCount (NOT library B's, NOT SYSTEM/NULL); an admin
// (unrestricted) sees A + B + SYSTEM; and MarkAsRead/MarkAllAsRead/HideForUser
// on an invisible notification return ErrNotFound for a non-member while
// succeeding for a member/admin.
func runNotificationLibraryScopeContract(t *testing.T, database *DB) {
	t.Helper()

	ctx := context.Background()
	repo := NewNotificationRepository(database)

	libraryA := createNotificationContractLibrary(t, database, notificationContractLibraryPrefix+"A")
	libraryB := createNotificationContractLibrary(t, database, notificationContractLibraryPrefix+"B")
	memberA := createNotificationContractUser(t, database, notificationContractUserPrefix+"MemberA")
	adminUser := createNotificationContractUser(t, database, notificationContractUserPrefix+"ScopeAdmin")
	createNotificationContractMembership(t, database, libraryA, memberA, models.InvitationRoleReader)

	notifA := &models.Notification{
		Type:      "info",
		Title:     "Scoped A",
		Category:  notificationContractScopePrefix + "a",
		LibraryID: &libraryA,
	}
	// notifAread is a second VISIBLE (library-A) row that memberA marks read
	// below. It exists so the unreadOnly=true & unrestricted=false assertion can
	// prove the unread branch is load-bearing: an already-read visible row must
	// be excluded from the member's unread list even though it IS visible.
	notifAread := &models.Notification{
		Type:      "info",
		Title:     "Scoped A Read",
		Category:  notificationContractScopePrefix + "a.read",
		LibraryID: &libraryA,
	}
	notifB := &models.Notification{
		Type:      "info",
		Title:     "Scoped B",
		Category:  notificationContractScopePrefix + "b",
		LibraryID: &libraryB,
	}
	system := &models.Notification{
		Type:     "info",
		Title:    "Scoped System",
		Category: notificationContractScopePrefix + "system",
	}
	for _, n := range []*models.Notification{notifA, notifAread, notifB, system} {
		if _, err := repo.Create(ctx, n); err != nil {
			t.Fatalf("Create(%q) returned error: %v", n.Category, err)
		}
	}

	// memberA reads the second library-A row up front so the unreadOnly list
	// below has a VISIBLE-but-READ row to exclude (distinguishing the unread
	// branch from the visibility EXISTS).
	if err := repo.MarkAsRead(ctx, memberA, false, notifAread.ID); err != nil {
		t.Fatalf("member A MarkAsRead(notifAread) returned error: %v", err)
	}

	// Raw probe: a library-scoped notification persists its library_id (not NULL).
	if rawNotificationLibraryIDIsNull(t, database, notifA.ID) {
		t.Fatalf("notifications.library_id for scoped A is NULL; library-scoped notifications must persist their library id")
	}

	// Member of A: the full (all) restricted list sees exactly the two visible
	// library-A scoped rows (notifA unread + notifAread read), and NEITHER
	// library B's row NOR the SYSTEM row.
	listedMember, _, err := repo.List(ctx, memberA, false, 100, 0, false)
	if err != nil {
		t.Fatalf("List(memberA restricted) returned error: %v", err)
	}
	scopedMember := filterNotificationScopeRows(listedMember)
	if got := notificationIDSet(scopedMember); !idSetEquals(got, notifA.ID, notifAread.ID) {
		t.Fatalf("member A scoped list ids = %v, want {%d, %d} (both library-A rows, no B/SYSTEM)", got, notifA.ID, notifAread.ID)
	}
	for _, n := range scopedMember {
		if n.LibraryID == nil || *n.LibraryID != libraryA {
			t.Fatalf("member A scoped list row %d LibraryID = %v, want %d", n.ID, n.LibraryID, libraryA)
		}
	}

	// Composition: unreadOnly=true AND unrestricted=false returns EXACTLY the
	// member's library's UNREAD visible rows — notifA only. This is load-bearing
	// on BOTH branches: dropping the unread filter would readmit the already-read
	// notifAread (a visible library-A row), and dropping the visibility EXISTS
	// would readmit library B's unread row and/or the SYSTEM row.
	unreadScopedMember, _, err := repo.List(ctx, memberA, false, 100, 0, true)
	if err != nil {
		t.Fatalf("List(memberA restricted unreadOnly) returned error: %v", err)
	}
	scopedUnreadMember := filterNotificationScopeRows(unreadScopedMember)
	if got := notificationIDSet(scopedUnreadMember); !idSetEquals(got, notifA.ID) {
		t.Fatalf("member A unread scoped list ids = %v, want only notifA id=%d "+
			"(excludes read notifAread, library-B notifB, and SYSTEM)", got, notifA.ID)
	}
	for _, n := range scopedUnreadMember {
		if n.IsRead {
			t.Fatalf("member A unread scoped list returned a read row %d", n.ID)
		}
		if n.LibraryID == nil || *n.LibraryID != libraryA {
			t.Fatalf("member A unread scoped list row %d LibraryID = %v, want %d", n.ID, n.LibraryID, libraryA)
		}
	}

	if _, err := repo.GetByID(ctx, memberA, false, notifA.ID); err != nil {
		t.Fatalf("member A GetByID(notifA) returned error: %v", err)
	}
	if _, err := repo.GetByID(ctx, memberA, false, notifB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("member A GetByID(notifB) err = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetByID(ctx, memberA, false, system.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("member A GetByID(system) err = %v, want ErrNotFound", err)
	}

	// Member-A UnreadCount counts exactly the one visible scoped row (plus any
	// pre-existing visible rows: capture a baseline-delta instead of an absolute).
	beforeRead, err := repo.UnreadCount(ctx, memberA, false)
	if err != nil {
		t.Fatalf("UnreadCount(memberA before) returned error: %v", err)
	}

	// Admin (unrestricted) sees all four scoped rows (A + A-read + B + SYSTEM).
	listedAdmin, _, err := repo.List(ctx, adminUser, true, 100, 0, false)
	if err != nil {
		t.Fatalf("List(adminUser unrestricted) returned error: %v", err)
	}
	scopedAdmin := filterNotificationScopeRows(listedAdmin)
	if len(scopedAdmin) != 4 {
		t.Fatalf("admin scoped list len = %d, want 4 (A + A-read + B + SYSTEM) in %+v", len(scopedAdmin), scopedAdmin)
	}

	defaultMember := createNotificationContractUser(t, database, notificationContractUserPrefix+"DefaultMember")
	createNotificationContractMembership(t, database, models.DefaultLibraryID, defaultMember, models.InvitationRoleReader)
	ensureLegacyZeroLibraryForContract(t, database, notificationContractLibraryPrefix+"Legacy Default")
	legacyLibraryID := int64(0)
	legacyDefault := &models.Notification{
		Type:      "info",
		Title:     "Scoped Legacy Default",
		Category:  notificationContractScopePrefix + "legacy-default",
		LibraryID: &legacyLibraryID,
	}
	if _, err := repo.Create(ctx, legacyDefault); err != nil {
		t.Fatalf("Create(legacy default notification) returned error: %v", err)
	}
	if rawNotificationLibraryID(t, database, legacyDefault.ID) != 0 {
		t.Fatalf("notifications.library_id for legacy default notification was not persisted as 0")
	}
	legacyDefaultForMember, err := repo.GetByID(ctx, defaultMember, false, legacyDefault.ID)
	if err != nil {
		t.Fatalf("default member GetByID(legacy default) returned error: %v", err)
	}
	if legacyDefaultForMember.LibraryID == nil || *legacyDefaultForMember.LibraryID != models.DefaultLibraryID {
		t.Fatalf("default member GetByID(legacy default) LibraryID = %v, want normalized default %d", legacyDefaultForMember.LibraryID, models.DefaultLibraryID)
	}
	listedDefaultMember, _, err := repo.List(ctx, defaultMember, false, 100, 0, false)
	if err != nil {
		t.Fatalf("List(default member restricted) returned error: %v", err)
	}
	scopedDefaultMember := filterNotificationScopeRows(listedDefaultMember)
	if got := notificationIDSet(scopedDefaultMember); !idSetEquals(got, legacyDefault.ID) {
		t.Fatalf("default member scoped list ids = %v, want only legacy default id=%d", got, legacyDefault.ID)
	}
	if scopedDefaultMember[0].LibraryID == nil || *scopedDefaultMember[0].LibraryID != models.DefaultLibraryID {
		t.Fatalf("default member scoped list LibraryID = %v, want normalized default %d", scopedDefaultMember[0].LibraryID, models.DefaultLibraryID)
	}
	legacyDefaultForAdmin, err := repo.GetByID(ctx, adminUser, true, legacyDefault.ID)
	if err != nil {
		t.Fatalf("admin GetByID(legacy default) returned error: %v", err)
	}
	if legacyDefaultForAdmin.LibraryID == nil || *legacyDefaultForAdmin.LibraryID != models.DefaultLibraryID {
		t.Fatalf("admin GetByID(legacy default) LibraryID = %v, want normalized default %d", legacyDefaultForAdmin.LibraryID, models.DefaultLibraryID)
	}

	// Non-member mutate of an invisible notification → ErrNotFound (no read/hide
	// state created, existence not probable).
	if err := repo.MarkAsRead(ctx, memberA, false, notifB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("member A MarkAsRead(notifB) err = %v, want ErrNotFound", err)
	}
	if err := repo.HideForUser(ctx, memberA, false, system.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("member A HideForUser(system) err = %v, want ErrNotFound", err)
	}

	// Member mutate of a VISIBLE notification succeeds.
	if err := repo.MarkAsRead(ctx, memberA, false, notifA.ID); err != nil {
		t.Fatalf("member A MarkAsRead(notifA) returned error: %v", err)
	}
	afterRead, err := repo.UnreadCount(ctx, memberA, false)
	if err != nil {
		t.Fatalf("UnreadCount(memberA after) returned error: %v", err)
	}
	if afterRead != beforeRead-1 {
		t.Fatalf("UnreadCount(memberA) after reading notifA = %d, want %d", afterRead, beforeRead-1)
	}

	// MarkAllAsRead is membership-scoped for the member: it only clears visible
	// rows and never errors on the invisible ones.
	if err := repo.MarkAllAsRead(ctx, memberA, false); err != nil {
		t.Fatalf("member A MarkAllAsRead returned error: %v", err)
	}
	if got, err := repo.UnreadCount(ctx, memberA, false); err != nil || got != 0 {
		t.Fatalf("member A UnreadCount after MarkAllAsRead = %d, err = %v; want 0, nil", got, err)
	}
	// notifB / system remain untouched for the admin (member's MarkAllAsRead did
	// not reach them): the admin still sees them unread.
	if got, err := repo.GetByID(ctx, adminUser, true, notifB.ID); err != nil || got.IsRead {
		t.Fatalf("admin GetByID(notifB) after member MarkAllAsRead = read=%v err=%v; want unread, nil", got != nil && got.IsRead, err)
	}

	// Member can hide a visible notification; admin still sees it.
	if err := repo.HideForUser(ctx, memberA, false, notifA.ID); err != nil {
		t.Fatalf("member A HideForUser(notifA) returned error: %v", err)
	}
	if _, err := repo.GetByID(ctx, memberA, false, notifA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("member A GetByID(notifA) after hide err = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetByID(ctx, adminUser, true, notifA.ID); err != nil {
		t.Fatalf("admin GetByID(notifA) after member hide returned error: %v", err)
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

func createNotificationContractLibrary(t *testing.T, database *DB, name string) int64 {
	t.Helper()
	library := &models.Library{Name: name}
	if _, err := NewLibraryRepository(database).Create(context.Background(), library); err != nil {
		t.Fatalf("creating notification contract library %q: %v", name, err)
	}
	return library.ID
}

func createNotificationContractMembership(t *testing.T, database *DB, libraryID, userID int64, role string) {
	t.Helper()
	if err := NewLibraryMembershipRepository(database).Upsert(context.Background(), &models.LibraryMembership{
		LibraryID: libraryID,
		UserID:    userID,
		Role:      role,
	}); err != nil {
		t.Fatalf("upserting notification contract membership lib=%d user=%d role=%q: %v", libraryID, userID, role, err)
	}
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

// rawNotificationLibraryIDIsNull probes the library_id column directly via a
// CASE expression so the contract can pin SYSTEM (NULL) vs library-scoped writes
// without depending on driver NULL-scan behavior.
func rawNotificationLibraryIDIsNull(t *testing.T, database *DB, id int64) bool {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(
		"SELECT CASE WHEN library_id IS NULL THEN 1 ELSE 0 END FROM notifications WHERE id = ?")
	var isNull int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&isNull); err != nil {
		t.Fatalf("rawNotificationLibraryIDIsNull(%d) returned error: %v", id, err)
	}
	return isNull != 0
}

func rawNotificationLibraryID(t *testing.T, database *DB, id int64) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("SELECT library_id FROM notifications WHERE id = ?")
	var libraryID int64
	//#nosec G701 -- probe SQL is test-owned and only dialect placeholder rewriting changes it; id is still bound as a parameter
	if err := database.Reader().QueryRowContext(context.Background(), query, id).Scan(&libraryID); err != nil {
		t.Fatalf("rawNotificationLibraryID(%d) returned error: %v", id, err)
	}
	return libraryID
}

func assertNotificationUserIDGuard(t *testing.T, repo *NotificationRepository) {
	t.Helper()
	ctx := context.Background()
	for _, bad := range []int64{0, -1} {
		if _, err := repo.GetByID(ctx, bad, true, 1); err == nil {
			t.Fatalf("GetByID(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if _, _, err := repo.List(ctx, bad, true, 10, 0, false); err == nil {
			t.Fatalf("List(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if _, err := repo.UnreadCount(ctx, bad, true); err == nil {
			t.Fatalf("UnreadCount(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if err := repo.MarkAsRead(ctx, bad, true, 1); err == nil {
			t.Fatalf("MarkAsRead(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if err := repo.MarkAllAsRead(ctx, bad, true); err == nil {
			t.Fatalf("MarkAllAsRead(userID=%d) error = nil, want non-positive userID rejection", bad)
		}
		if err := repo.HideForUser(ctx, bad, true, 1); err == nil {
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

// filterNotificationScopeRows narrows to the library-scope contract's own rows
// (notificationContractScopePrefix) so its List assertions are not perturbed by
// the SYSTEM-notification contract rows created earlier in the same invocation.
func filterNotificationScopeRows(notifications []models.Notification) []models.Notification {
	var scopeNotifications []models.Notification
	for _, n := range notifications {
		if strings.HasPrefix(n.Category, notificationContractScopePrefix) {
			scopeNotifications = append(scopeNotifications, n)
		}
	}
	return scopeNotifications
}

// notificationIDSet returns the set of notification ids in notifications. It is
// used for order-independent membership assertions: back-to-back Create calls
// can share a created_at millisecond, so the List ORDER BY is not a reliable
// positional key and tests compare by id set instead.
func notificationIDSet(notifications []models.Notification) map[int64]struct{} {
	set := make(map[int64]struct{}, len(notifications))
	for _, n := range notifications {
		set[n.ID] = struct{}{}
	}
	return set
}

// idSetEquals reports whether set contains exactly the given ids (no more, no
// fewer). Duplicate wantIDs collapse, matching set semantics.
func idSetEquals(set map[int64]struct{}, wantIDs ...int64) bool {
	want := make(map[int64]struct{}, len(wantIDs))
	for _, id := range wantIDs {
		want[id] = struct{}{}
	}
	if len(set) != len(want) {
		return false
	}
	for id := range want {
		if _, ok := set[id]; !ok {
			return false
		}
	}
	return true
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

func assertNotificationNotFound(t *testing.T, repo *NotificationRepository, userID int64, unrestricted bool, id int64) {
	t.Helper()

	got, err := repo.GetByID(context.Background(), userID, unrestricted, id)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(%d, %d) error = %v, want ErrNotFound", userID, id, err)
	}
	if got != nil {
		t.Fatalf("GetByID(%d, %d) notification = %+v, want nil", userID, id, got)
	}
}

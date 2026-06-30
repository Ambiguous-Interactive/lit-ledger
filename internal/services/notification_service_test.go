package services

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// newTestNotificationService creates a NotificationService backed by a fresh
// test DB and returns the service plus the database so callers can seed users,
// libraries, and memberships for the principal-aware paths.
func newTestNotificationService(t *testing.T) (*NotificationService, *db.DB) {
	t.Helper()

	database, err := db.NewDB(filepath.Join(t.TempDir(), "notification-svc-test.db"), 1)
	if err != nil {
		t.Fatalf("NewDB() returned unexpected error: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close() returned error during cleanup: %v", err)
		}
	})

	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations() returned unexpected error: %v", err)
	}

	return newNotificationServiceForDB(database), database
}

func newNotificationServiceForDB(database *db.DB) *NotificationService {
	repo := db.NewNotificationRepository(database)
	membershipRepo := db.NewLibraryMembershipRepository(database)
	return NewNotificationService(repo, membershipRepo, nil, nil)
}

// adminNotificationPrincipal returns an instance-admin principal (unrestricted
// notification visibility) for the given user id.
func adminNotificationPrincipal(userID int64) *AuthPrincipal {
	return &AuthPrincipal{User: UserView{ID: userID}, InstanceAdmin: true}
}

// memberNotificationPrincipal returns a non-admin principal (membership-scoped
// notification visibility) for the given user id.
func memberNotificationPrincipal(userID int64) *AuthPrincipal {
	return &AuthPrincipal{User: UserView{ID: userID}, InstanceAdmin: false}
}

func seedNotificationServiceUser(t *testing.T, database *db.DB, email string) int64 {
	t.Helper()
	userID, err := db.NewUserRepository(database).Create(context.Background(), &models.User{
		DisplayName: "Notification Service " + email,
		Email:       email,
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating notification service user %q: %v", email, err)
	}
	return userID
}

func seedNotificationServiceLibrary(t *testing.T, database *db.DB, name string) int64 {
	t.Helper()
	library := &models.Library{Name: name}
	if _, err := db.NewLibraryRepository(database).Create(context.Background(), library); err != nil {
		t.Fatalf("creating notification service library %q: %v", name, err)
	}
	return library.ID
}

func seedNotificationServiceMembership(t *testing.T, database *db.DB, libraryID, userID int64, role string) {
	t.Helper()
	if err := db.NewLibraryMembershipRepository(database).Upsert(context.Background(), &models.LibraryMembership{
		LibraryID: libraryID,
		UserID:    userID,
		Role:      role,
	}); err != nil {
		t.Fatalf("upserting notification service membership lib=%d user=%d role=%q: %v", libraryID, userID, role, err)
	}
}

func TestNotificationServiceValidation(t *testing.T) {
	t.Parallel()

	svc, _ := newTestNotificationService(t)
	ctx := context.Background()

	t.Run("empty title", func(t *testing.T) {
		t.Parallel()

		n := &models.Notification{
			Type:     "info",
			Title:    "",
			Category: "book_saved",
		}

		_, err := svc.Create(ctx, n)
		if err == nil {
			t.Fatal("Create() expected error for empty title, got nil")
		}
		valErr, ok := err.(*ValidationError)
		if !ok {
			t.Fatalf("Create() error type = %T, want *ValidationError", err)
		}
		if valErr.Field != "title" {
			t.Errorf("valErr.Field = %q, want %q", valErr.Field, "title")
		}
	})

	t.Run("invalid category", func(t *testing.T) {
		t.Parallel()

		n := &models.Notification{
			Type:     "info",
			Title:    "Test",
			Category: "nonexistent_category",
		}

		_, err := svc.Create(ctx, n)
		if err == nil {
			t.Fatal("Create() expected error for invalid category, got nil")
		}
		valErr, ok := err.(*ValidationError)
		if !ok {
			t.Fatalf("Create() error type = %T, want *ValidationError", err)
		}
		if valErr.Field != "category" {
			t.Errorf("valErr.Field = %q, want %q", valErr.Field, "category")
		}
	})

	t.Run("invalid type", func(t *testing.T) {
		t.Parallel()

		n := &models.Notification{
			Type:     "critical",
			Title:    "Test",
			Category: "book_saved",
		}

		_, err := svc.Create(ctx, n)
		if err == nil {
			t.Fatal("Create() expected error for invalid type, got nil")
		}
		valErr, ok := err.(*ValidationError)
		if !ok {
			t.Fatalf("Create() error type = %T, want *ValidationError", err)
		}
		if valErr.Field != "type" {
			t.Errorf("valErr.Field = %q, want %q", valErr.Field, "type")
		}
	})
}

func TestNotificationServiceCreate(t *testing.T) {
	t.Parallel()

	svc, _ := newTestNotificationService(t)
	ctx := context.Background()

	n := &models.Notification{
		Type:     "success",
		Title:    "Import complete",
		Body:     "42 books imported.",
		Category: "import_complete",
	}

	id, err := svc.Create(ctx, n)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}
	if id <= 0 {
		t.Errorf("Create() returned id = %d, want > 0", id)
	}

	// Create persists a SYSTEM notification (nil LibraryID) here; only an
	// instance-admin principal can read it back.
	got, err := svc.GetByIDForPrincipal(ctx, adminNotificationPrincipal(1), id)
	if err != nil {
		t.Fatalf("GetByIDForPrincipal() returned unexpected error: %v", err)
	}
	if got.Title != "Import complete" {
		t.Errorf("got.Title = %q, want %q", got.Title, "Import complete")
	}
}

func TestNotificationServiceSubscribeUnsubscribe(t *testing.T) {
	t.Parallel()

	svc, _ := newTestNotificationService(t)

	clientID, ch := svc.Subscribe()
	if clientID <= 0 {
		t.Errorf("Subscribe() returned clientID = %d, want > 0", clientID)
	}

	// Verify channel is open by checking it doesn't block with a select.
	select {
	case <-ch:
		t.Fatal("channel should be empty initially")
	default:
		// Expected: channel is empty.
	}

	svc.Unsubscribe(clientID)

	// Channel should be closed after unsubscribe.
	_, ok := <-ch
	if ok {
		t.Error("channel should be closed after Unsubscribe()")
	}
}

func TestNotificationServiceBroadcast(t *testing.T) {
	t.Parallel()

	svc, _ := newTestNotificationService(t)
	ctx := context.Background()

	clientID1, ch1 := svc.Subscribe()
	defer svc.Unsubscribe(clientID1)

	clientID2, ch2 := svc.Subscribe()
	defer svc.Unsubscribe(clientID2)

	n := &models.Notification{
		Type:     "info",
		Title:    "Broadcast test",
		Category: "book_saved",
	}

	_, err := svc.Create(ctx, n)
	if err != nil {
		t.Fatalf("Create() returned unexpected error: %v", err)
	}

	// Both clients should receive the notification.
	timeout := time.After(2 * time.Second)

	select {
	case got := <-ch1:
		if got.Title != "Broadcast test" {
			t.Errorf("ch1 got.Title = %q, want %q", got.Title, "Broadcast test")
		}
	case <-timeout:
		t.Fatal("ch1 timed out waiting for notification")
	}

	select {
	case got := <-ch2:
		if got.Title != "Broadcast test" {
			t.Errorf("ch2 got.Title = %q, want %q", got.Title, "Broadcast test")
		}
	case <-timeout:
		t.Fatal("ch2 timed out waiting for notification")
	}
}

func TestNotificationServiceBroadcastSlowClient(t *testing.T) {
	t.Parallel()

	svc, _ := newTestNotificationService(t)
	ctx := context.Background()

	clientID, ch := svc.Subscribe()
	defer svc.Unsubscribe(clientID)

	// Fill the channel buffer (capacity 64).
	for i := 0; i < 64; i++ {
		n := &models.Notification{
			Type:     "info",
			Title:    "Filling buffer",
			Category: "book_saved",
		}
		if _, err := svc.Create(ctx, n); err != nil {
			t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
		}
	}

	// This create should NOT block even though the channel is full.
	n := &models.Notification{
		Type:     "info",
		Title:    "Should not block",
		Category: "book_saved",
	}
	done := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		_, err := svc.Create(ctx, n)
		errCh <- err
		close(done)
	}()

	select {
	case <-done:
		if err := <-errCh; err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Create() blocked when channel was full")
	}

	// Drain and verify we got the buffered messages.
	drained := 0
	for {
		select {
		case <-ch:
			drained++
		default:
			goto drained
		}
	}
drained:
	if drained != 64 {
		t.Errorf("drained %d messages, want 64", drained)
	}
}

func TestRunAsyncNotificationSendRecoversPanic(t *testing.T) {
	t.Parallel()

	invoked := make(chan struct{})
	runAsyncNotificationSend(discardLogger(), "test channel", func() error {
		close(invoked)
		panic("intentional panic")
	})

	select {
	case <-invoked:
		// If panic recovery is removed, this test process crashes.
	case <-time.After(2 * time.Second):
		t.Fatal("async send function was not invoked")
	}
}

func TestCloneNotificationForFanoutSnapshotsLibraryID(t *testing.T) {
	t.Parallel()

	libraryID := int64(7)
	wantLibraryID := libraryID
	original := &models.Notification{
		ID:        11,
		Type:      "info",
		Title:     "Snapshot",
		Body:      "body",
		Category:  "book_saved",
		LibraryID: &libraryID,
	}
	clone := cloneNotificationForFanout(original)
	if clone == original {
		t.Fatal("cloneNotificationForFanout returned the original pointer")
	}
	if clone.LibraryID == nil || *clone.LibraryID != libraryID {
		t.Fatalf("clone.LibraryID = %v, want %d", clone.LibraryID, libraryID)
	}
	if clone.LibraryID == original.LibraryID {
		t.Fatal("cloneNotificationForFanout reused the LibraryID pointer")
	}
	*original.LibraryID = 99
	original.Title = "mutated"
	if *clone.LibraryID != wantLibraryID {
		t.Fatalf("clone.LibraryID changed after original mutation: got %d want %d", *clone.LibraryID, wantLibraryID)
	}
	if clone.Title != "Snapshot" {
		t.Fatalf("clone.Title changed after original mutation: got %q", clone.Title)
	}
}

// TestNotificationServicePrincipalVisibilityServiceDBContract proves the
// principal-aware service methods enforce library-scoped visibility: a member
// of library A sees only library A's notification, an instance admin sees A's +
// the SYSTEM one, and a non-member's read/mutate of an invisible notification is
// ErrNotFound while a member's succeeds.
func TestNotificationServicePrincipalVisibilityServiceDBContract(t *testing.T) {
	t.Parallel()

	runServiceDBContract(t, "notification_principal_visibility", runNotificationServicePrincipalVisibilityContract)
}

func runNotificationServicePrincipalVisibilityContract(t *testing.T, database *db.DB) {
	t.Helper()

	svc := newNotificationServiceForDB(database)
	ctx := context.Background()

	libraryA := seedNotificationServiceLibrary(t, database, "Svc Library A")
	libraryB := seedNotificationServiceLibrary(t, database, "Svc Library B")
	memberAID := seedNotificationServiceUser(t, database, "svc-member-a@example.test")
	seedNotificationServiceMembership(t, database, libraryA, memberAID, models.InvitationRoleReader)
	memberA := memberNotificationPrincipal(memberAID)
	adminID := seedNotificationServiceUser(t, database, "svc-admin@example.test")
	admin := adminNotificationPrincipal(adminID)

	repo := db.NewNotificationRepository(database)
	notifA := &models.Notification{Type: "info", Title: "A", Category: "book_saved", LibraryID: &libraryA}
	notifB := &models.Notification{Type: "info", Title: "B", Category: "book_saved", LibraryID: &libraryB}
	system := &models.Notification{Type: "info", Title: "System", Category: "backup_failed"}
	for _, n := range []*models.Notification{notifA, notifB, system} {
		if _, err := repo.Create(ctx, n); err != nil {
			t.Fatalf("seeding notification %q: %v", n.Title, err)
		}
	}

	// Member of A: List/UnreadCount/GetByID see only notifA.
	listed, total, err := svc.ListForPrincipal(ctx, memberA, 100, 0, false)
	if err != nil {
		t.Fatalf("ListForPrincipal(memberA): %v", err)
	}
	if total != 1 || len(listed) != 1 || listed[0].ID != notifA.ID {
		t.Fatalf("member A list = %+v total=%d, want only notifA id=%d", listed, total, notifA.ID)
	}
	if listed[0].LibraryID == nil || *listed[0].LibraryID != libraryA {
		t.Fatalf("member A list[0].LibraryID = %v, want %d", listed[0].LibraryID, libraryA)
	}
	if got, err := svc.UnreadCountForPrincipal(ctx, memberA); err != nil || got != 1 {
		t.Fatalf("UnreadCountForPrincipal(memberA) = %d, %v; want 1, nil", got, err)
	}
	if _, err := svc.GetByIDForPrincipal(ctx, memberA, notifB.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("member A GetByID(notifB) err = %v, want ErrNotFound", err)
	}
	if _, err := svc.GetByIDForPrincipal(ctx, memberA, system.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("member A GetByID(system) err = %v, want ErrNotFound", err)
	}

	// Instance admin: sees all three (A + B + SYSTEM).
	_, adminTotal, err := svc.ListForPrincipal(ctx, admin, 100, 0, false)
	if err != nil {
		t.Fatalf("ListForPrincipal(admin): %v", err)
	}
	if adminTotal != 3 {
		t.Fatalf("admin list total = %d, want 3", adminTotal)
	}
	if got, err := svc.GetByIDForPrincipal(ctx, admin, system.ID); err != nil || got.LibraryID != nil {
		t.Fatalf("admin GetByID(system) = %+v, %v; want SYSTEM (nil LibraryID), nil", got, err)
	}

	// Non-member mutate of invisible notification → ErrNotFound; member → ok.
	if err := svc.MarkAsReadForPrincipal(ctx, memberA, notifB.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("member A MarkAsRead(notifB) err = %v, want ErrNotFound", err)
	}
	if err := svc.DeleteForPrincipal(ctx, memberA, system.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("member A Delete(system) err = %v, want ErrNotFound", err)
	}
	if err := svc.MarkAsReadForPrincipal(ctx, memberA, notifA.ID); err != nil {
		t.Fatalf("member A MarkAsRead(notifA) err = %v, want nil", err)
	}
	if got, err := svc.UnreadCountForPrincipal(ctx, memberA); err != nil || got != 0 {
		t.Fatalf("UnreadCountForPrincipal(memberA after read) = %d, %v; want 0, nil", got, err)
	}

	// Admin MarkAllAsRead clears all visible; admin can mark/delete the SYSTEM one.
	if err := svc.MarkAllAsReadForPrincipal(ctx, admin); err != nil {
		t.Fatalf("admin MarkAllAsRead: %v", err)
	}
	if got, err := svc.UnreadCountForPrincipal(ctx, admin); err != nil || got != 0 {
		t.Fatalf("admin UnreadCount after MarkAllAsRead = %d, %v; want 0, nil", got, err)
	}
	if err := svc.DeleteForPrincipal(ctx, admin, system.ID); err != nil {
		t.Fatalf("admin Delete(system): %v", err)
	}

	// Unauthenticated principal is rejected.
	if _, _, err := svc.ListForPrincipal(ctx, nil, 100, 0, false); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("ListForPrincipal(nil) err = %v, want ErrUnauthenticated", err)
	}
}

func TestNotificationStreamVisibilityForPrincipal(t *testing.T) {
	t.Parallel()

	svc, database := newTestNotificationService(t)
	ctx := context.Background()

	libraryA := seedNotificationServiceLibrary(t, database, "Stream Library A")
	libraryB := seedNotificationServiceLibrary(t, database, "Stream Library B")
	userID := seedNotificationServiceUser(t, database, "stream-user@example.test")
	seedNotificationServiceMembership(t, database, libraryA, userID, models.InvitationRoleContributor)
	seedNotificationServiceMembership(t, database, libraryB, userID, models.InvitationRoleRevoked)
	member := memberNotificationPrincipal(userID)

	set, unrestricted, err := svc.StreamVisibilityForPrincipal(ctx, member)
	if err != nil {
		t.Fatalf("StreamVisibilityForPrincipal(member): %v", err)
	}
	if unrestricted {
		t.Fatal("member StreamVisibility unrestricted = true, want false")
	}
	if _, ok := set[libraryA]; !ok {
		t.Fatalf("member visibility set missing active library A %d: %v", libraryA, set)
	}
	if _, ok := set[libraryB]; ok {
		t.Fatalf("member visibility set must exclude revoked library B %d: %v", libraryB, set)
	}

	adminID := seedNotificationServiceUser(t, database, "stream-admin@example.test")
	_, adminUnrestricted, err := svc.StreamVisibilityForPrincipal(ctx, adminNotificationPrincipal(adminID))
	if err != nil {
		t.Fatalf("StreamVisibilityForPrincipal(admin): %v", err)
	}
	if !adminUnrestricted {
		t.Fatal("admin StreamVisibility unrestricted = false, want true")
	}

	if _, _, err := svc.StreamVisibilityForPrincipal(ctx, nil); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("StreamVisibilityForPrincipal(nil) err = %v, want ErrUnauthenticated", err)
	}
}

// TestMembershipGrantsStreamVisibilityRevokedGuardIsIndependent pins the
// `RevokedAt != nil` guard in StreamVisibilityForPrincipal SEPARATELY from the
// role filter. The DB-backed TestNotificationStreamVisibilityForPrincipal can
// only seed a revoked membership through Upsert, which couples role='revoked'
// with a non-nil revoked_at (the library_memberships CHECK constraint forbids a
// visibility-granting role carrying revoked_at), so on its own it cannot tell
// whether the role check or the revoked check did the excluding. This pure-unit
// case feeds the predicate a membership with a VISIBILITY-GRANTING role
// (reader/contributor) BUT a non-nil RevokedAt and asserts it is excluded — so a
// future refactor that drops the revoked guard (relying only on the role) is
// caught here even though no such row can be persisted.
func TestMembershipGrantsStreamVisibilityRevokedGuardIsIndependent(t *testing.T) {
	t.Parallel()

	revokedAt := models.Now()
	cases := []struct {
		name string
		m    models.LibraryMembership
		want bool
	}{
		{
			name: "active reader is visible",
			m:    models.LibraryMembership{LibraryID: 1, Role: models.InvitationRoleReader},
			want: true,
		},
		{
			name: "active contributor is visible",
			m:    models.LibraryMembership{LibraryID: 1, Role: models.InvitationRoleContributor},
			want: true,
		},
		{
			name: "active library admin is visible",
			m:    models.LibraryMembership{LibraryID: 1, Role: models.InvitationRoleLibraryAdmin},
			want: true,
		},
		{
			name: "revoked role is excluded",
			m:    models.LibraryMembership{LibraryID: 1, Role: models.InvitationRoleRevoked, RevokedAt: &revokedAt},
			want: false,
		},
		{
			// The independence pin: a visibility-granting role string with
			// revoked_at set must STILL be excluded by the RevokedAt guard.
			name: "reader role with RevokedAt set is excluded by the revoked guard",
			m:    models.LibraryMembership{LibraryID: 1, Role: models.InvitationRoleReader, RevokedAt: &revokedAt},
			want: false,
		},
		{
			name: "contributor role with RevokedAt set is excluded by the revoked guard",
			m:    models.LibraryMembership{LibraryID: 1, Role: models.InvitationRoleContributor, RevokedAt: &revokedAt},
			want: false,
		},
		{
			name: "unknown role is excluded",
			m:    models.LibraryMembership{LibraryID: 1, Role: "instance_admin"},
			want: false,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := membershipGrantsStreamVisibility(tc.m); got != tc.want {
				t.Fatalf("membershipGrantsStreamVisibility(%+v) = %v, want %v", tc.m, got, tc.want)
			}
		})
	}
}

func TestNotificationVisibleToStreamScope(t *testing.T) {
	t.Parallel()

	libraryA := int64(7)
	libraryB := int64(8)
	legacyDefault := int64(0)
	scopedA := &models.Notification{LibraryID: &libraryA}
	scopedB := &models.Notification{LibraryID: &libraryB}
	scopedLegacyDefault := &models.Notification{LibraryID: &legacyDefault}
	system := &models.Notification{LibraryID: nil}
	set := map[int64]struct{}{libraryA: {}}
	defaultSet := map[int64]struct{}{models.DefaultLibraryID: {}}

	cases := []struct {
		name         string
		n            *models.Notification
		set          map[int64]struct{}
		unrestricted bool
		want         bool
	}{
		{name: "admin sees scoped", n: scopedA, set: nil, unrestricted: true, want: true},
		{name: "admin sees system", n: system, set: nil, unrestricted: true, want: true},
		{name: "member sees own library", n: scopedA, set: set, unrestricted: false, want: true},
		{name: "member excluded other library", n: scopedB, set: set, unrestricted: false, want: false},
		{name: "member sees legacy default library", n: scopedLegacyDefault, set: defaultSet, unrestricted: false, want: true},
		{name: "member excluded system", n: system, set: set, unrestricted: false, want: false},
		{name: "nil notification excluded for member", n: nil, set: set, unrestricted: false, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := notificationVisibleToStreamScope(tc.n, tc.set, tc.unrestricted); got != tc.want {
				t.Fatalf("notificationVisibleToStreamScope = %v, want %v", got, tc.want)
			}
		})
	}
}

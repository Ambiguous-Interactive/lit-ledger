package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
	"github.com/labstack/echo/v5"
)

// TestNotificationStreamDeliversOnlyVisibleFrames wires the real
// NotificationHandler.Stream against a live SSE server and asserts that a
// non-admin member of library A receives the broadcast frame for a library-A
// notification but NOT the frame for a library-B notification or a SYSTEM
// notification. The principal is injected through the same context key the
// production auth middleware uses.
func TestNotificationStreamDeliversOnlyVisibleFrames(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "notif-stream.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}

	ctx := context.Background()
	libraryA := &models.Library{Name: "Stream Internal Library A"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, libraryA); err != nil {
		t.Fatalf("creating library A: %v", err)
	}
	libraryB := &models.Library{Name: "Stream Internal Library B"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, libraryB); err != nil {
		t.Fatalf("creating library B: %v", err)
	}
	memberID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Stream Internal Member",
		Email:       "stream-internal-member@example.test",
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating member: %v", err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
		LibraryID: libraryA.ID,
		UserID:    memberID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("upserting membership: %v", err)
	}

	notificationSvc := services.NewNotificationService(
		db.NewNotificationRepository(database),
		db.NewLibraryMembershipRepository(database),
		nil, nil,
	)
	handler := NewNotificationHandler(notificationSvc)

	memberPrincipal := &services.AuthPrincipal{
		User:          services.UserView{ID: memberID},
		InstanceAdmin: false,
	}

	e := echo.New()
	e.HTTPErrorHandler = ErrorHandler
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			c.Set(authPrincipalContextKey, memberPrincipal)
			return next(c)
		}
	})
	e.GET("/api/notifications/stream", handler.Stream)
	server := httptest.NewServer(e)
	t.Cleanup(server.Close)

	streamCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, server.URL+"/api/notifications/stream", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, frames := testutil.OpenSSEStream(t, http.DefaultClient, req)
	t.Cleanup(func() { _ = resp.Body.Close() })

	// NotificationHandler.Stream writes the initial keepalive after Subscribe,
	// so receiving it proves the subscriber is registered before broadcasting.
	testutil.WaitForSSEFrameContaining(t, frames, time.Second, "keepalive", "initial keepalive frame")

	// Broadcast (via Create) an invisible library-B notification, an invisible
	// SYSTEM notification, then a visible library-A notification last so the
	// only delivered frame must be the library-A one.
	for _, n := range []*models.Notification{
		{Type: "info", Title: "Invisible B", Category: "book_saved", LibraryID: &libraryB.ID},
		{Type: "info", Title: "Invisible System", Category: "backup_failed"},
		{Type: "info", Title: "VisibleNeedleA", Category: "book_saved", LibraryID: &libraryA.ID},
	} {
		if _, err := notificationSvc.Create(ctx, n); err != nil {
			t.Fatalf("Create(%q): %v", n.Title, err)
		}
	}

	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	var received strings.Builder
	gotVisible := false
	for !gotVisible {
		select {
		case frame, ok := <-frames:
			if !ok {
				t.Fatalf("stream closed before the visible notification arrived; got=%q", received.String())
			}
			received.WriteString(frame)
			if strings.Contains(frame, "VisibleNeedleA") {
				gotVisible = true
			}
		case <-deadline.C:
			t.Fatalf("did not receive the visible library-A notification frame; got=%q", received.String())
		}
	}
	if strings.Contains(received.String(), "Invisible B") {
		t.Fatalf("member received an invisible library-B notification frame; got=%q", received.String())
	}
	if strings.Contains(received.String(), "Invisible System") {
		t.Fatalf("member received an invisible SYSTEM notification frame; got=%q", received.String())
	}
}

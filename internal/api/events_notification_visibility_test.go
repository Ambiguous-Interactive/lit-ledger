package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/db"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/models"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/services/eventbus"
	"github.com/Ambiguous-Interactive/lit-ledger/internal/testutil"
	"github.com/labstack/echo/v5"
)

func TestEventsHandlerStreamHidesResourceDetailsFromNonInstanceAdmin(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	handler := NewEventsHandler(bus)
	for _, tc := range []struct {
		name  string
		admin bool
	}{
		{name: "reader"},
		{name: "operator", admin: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newEventsNotificationTestServer(t, handler, &services.AuthPrincipal{InstanceAdmin: tc.admin})
			t.Cleanup(server.Close)
			_, frames := openEventsNotificationStream(t, server.URL+"/api/events?topics=jobs")

			bus.Publish(t.Context(), eventbus.MustNewEvent(
				eventbus.TopicJobs,
				eventbus.ActionUpdated,
				eventbus.WithResource("job", "private-job"),
				eventbus.WithPayload(map[string]string{"name": "private-progress"}),
				eventbus.WithInvalidate([]string{"jobs", "private-job"}, []string{"activity"}),
			))
			frame := testutil.WaitForSSEFrameContaining(t, frames, time.Second, "event: jobs", "job update")
			for _, value := range []string{"private-job", "private-progress"} {
				if strings.Contains(frame, value) != tc.admin {
					t.Errorf("admin=%v visibility of %q in %q", tc.admin, value, frame)
				}
			}
			if !strings.Contains(frame, `["activity"]`) {
				t.Errorf("missing snapshot invalidation in %q", frame)
			}
		})
	}
}

func TestEventsHandlerStreamFiltersNotificationCreatedByPrincipalVisibility(t *testing.T) {
	t.Parallel()

	database := newEventsNotificationTestDB(t)

	ctx := context.Background()
	libraryA := &models.Library{Name: "Events Notification Library A"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, libraryA); err != nil {
		t.Fatalf("creating library A: %v", err)
	}
	libraryB := &models.Library{Name: "Events Notification Library B"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, libraryB); err != nil {
		t.Fatalf("creating library B: %v", err)
	}
	memberID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Events Notification Member",
		Email:       "events-notification-member@example.test",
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

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	notificationSvc := services.NewNotificationService(
		db.NewNotificationRepository(database),
		db.NewLibraryMembershipRepository(database),
		nil, nil,
		services.WithBus(bus),
	)
	handler := NewEventsHandler(bus, notificationSvc)

	memberPrincipal := &services.AuthPrincipal{User: services.UserView{ID: memberID}}
	server := newEventsNotificationTestServer(t, handler, memberPrincipal)
	t.Cleanup(server.Close)

	resp, frames := openEventsNotificationStream(t, server.URL+"/api/events?topics=notifications")
	t.Cleanup(func() { _ = resp.Body.Close() })

	var invisibleIDs []string
	var visibleID string
	for _, n := range []*models.Notification{
		{Type: "info", Title: "Invisible Events Notification B", Category: "book_saved", LibraryID: &libraryB.ID},
		{Type: "info", Title: "Invisible Events Notification System", Category: "backup_failed"},
		{Type: "info", Title: "Visible Events Notification A", Category: "book_saved", LibraryID: &libraryA.ID},
	} {
		id, err := notificationSvc.Create(ctx, n)
		if err != nil {
			t.Fatalf("Create(%q): %v", n.Title, err)
		}
		if n.Title == "Visible Events Notification A" {
			visibleID = strconv.FormatInt(id, 10)
		} else {
			invisibleIDs = append(invisibleIDs, strconv.FormatInt(id, 10))
		}
	}

	received := readUntilNotificationEventID(t, frames, visibleID)
	for _, invisibleID := range invisibleIDs {
		if strings.Contains(received, `"id":"`+invisibleID+`"`) {
			t.Fatalf("events stream leaked invisible notification id %s; got=%q", invisibleID, received)
		}
	}
}

func TestEventsHandlerStreamDeliversSystemNotificationCreatedToInstanceAdmin(t *testing.T) {
	t.Parallel()

	database := newEventsNotificationTestDB(t)
	ctx := context.Background()
	adminID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Events Notification Admin",
		Email:       "events-notification-admin@example.test",
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating admin: %v", err)
	}
	seedEventsNotificationInstanceAdmin(t, database, adminID)

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	notificationSvc := services.NewNotificationService(
		db.NewNotificationRepository(database),
		db.NewLibraryMembershipRepository(database),
		nil, nil,
		services.WithBus(bus),
	)
	handler := NewEventsHandler(bus, notificationSvc)
	server := newEventsNotificationTestServer(t, handler, &services.AuthPrincipal{
		User:          services.UserView{ID: adminID},
		InstanceAdmin: true,
	})
	t.Cleanup(server.Close)

	resp, frames := openEventsNotificationStream(t, server.URL+"/api/events?topics=notifications")
	t.Cleanup(func() { _ = resp.Body.Close() })

	id, err := notificationSvc.Create(ctx, &models.Notification{
		Type:     "info",
		Title:    "Visible Events Notification System",
		Category: "backup_failed",
	})
	if err != nil {
		t.Fatalf("Create(SYSTEM): %v", err)
	}
	readUntilNotificationEventID(t, frames, strconv.FormatInt(id, 10))
}

func TestEventsHandlerStreamDropsNotificationCreatedWhenNotificationServiceMissing(t *testing.T) {
	t.Parallel()

	database := newEventsNotificationTestDB(t)
	ctx := context.Background()
	library := &models.Library{Name: "Events Notification Missing Service Library"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, library); err != nil {
		t.Fatalf("creating library: %v", err)
	}
	memberID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Events Notification Missing Service Member",
		Email:       "events-notification-missing-service-member@example.test",
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating member: %v", err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
		LibraryID: library.ID,
		UserID:    memberID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("upserting membership: %v", err)
	}

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	notificationSvc := services.NewNotificationService(
		db.NewNotificationRepository(database),
		db.NewLibraryMembershipRepository(database),
		nil, nil,
		services.WithBus(bus),
	)
	handler := NewEventsHandler(bus)
	server := newEventsNotificationTestServer(t, handler, &services.AuthPrincipal{User: services.UserView{ID: memberID}})
	t.Cleanup(server.Close)

	resp, frames := openEventsNotificationStream(t, server.URL+"/api/events")
	t.Cleanup(func() { _ = resp.Body.Close() })

	id, err := notificationSvc.Create(ctx, &models.Notification{
		Type:      "info",
		Title:     "Must Not Leak Without Notification Service",
		Category:  "book_saved",
		LibraryID: &library.ID,
	})
	if err != nil {
		t.Fatalf("Create(scoped): %v", err)
	}
	bus.Publish(ctx, eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionStatus,
		eventbus.WithResource("book", "sentinel"),
	))

	received := readUntilFrameContaining(t, frames, "event: books")
	if strings.Contains(received, `"id":"`+strconv.FormatInt(id, 10)+`"`) {
		t.Fatalf("events stream leaked notification-created frame without notification service; got=%q", received)
	}
}

func TestEventsHandlerStreamFiltersNotificationLifecycleResourceIDs(t *testing.T) {
	t.Parallel()

	database := newEventsNotificationTestDB(t)
	ctx := context.Background()
	libraryA := &models.Library{Name: "Events Notification Lifecycle Library A"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, libraryA); err != nil {
		t.Fatalf("creating library A: %v", err)
	}
	libraryB := &models.Library{Name: "Events Notification Lifecycle Library B"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, libraryB); err != nil {
		t.Fatalf("creating library B: %v", err)
	}
	memberAID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Events Notification Lifecycle Member A",
		Email:       "events-notification-lifecycle-member-a@example.test",
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating member A: %v", err)
	}
	memberBID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Events Notification Lifecycle Member B",
		Email:       "events-notification-lifecycle-member-b@example.test",
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating member B: %v", err)
	}
	for _, seed := range []struct {
		libraryID int64
		userID    int64
	}{
		{libraryID: libraryA.ID, userID: memberAID},
		{libraryID: libraryB.ID, userID: memberBID},
	} {
		if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
			LibraryID: seed.libraryID,
			UserID:    seed.userID,
			Role:      models.InvitationRoleReader,
		}); err != nil {
			t.Fatalf("upserting membership library=%d user=%d: %v", seed.libraryID, seed.userID, err)
		}
	}

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	notificationSvc := services.NewNotificationService(
		db.NewNotificationRepository(database),
		db.NewLibraryMembershipRepository(database),
		nil, nil,
		services.WithBus(bus),
	)
	handler := NewEventsHandler(bus, notificationSvc)
	server := newEventsNotificationTestServer(t, handler, &services.AuthPrincipal{
		User: services.UserView{ID: memberAID},
	})
	t.Cleanup(server.Close)

	resp, frames := openEventsNotificationStream(t, server.URL+"/api/events")
	t.Cleanup(func() { _ = resp.Body.Close() })

	id, err := notificationSvc.Create(ctx, &models.Notification{
		Type:      "info",
		Title:     "Invisible Lifecycle B",
		Category:  "book_saved",
		LibraryID: &libraryB.ID,
	})
	if err != nil {
		t.Fatalf("Create(library B): %v", err)
	}
	if err := notificationSvc.MarkAsReadForPrincipal(ctx, &services.AuthPrincipal{
		User: services.UserView{ID: memberBID},
	}, id); err != nil {
		t.Fatalf("MarkAsReadForPrincipal(memberB): %v", err)
	}
	bus.Publish(ctx, eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionStatus,
		eventbus.WithResource("book", "sentinel"),
	))

	received := readUntilFrameContaining(t, frames, "event: books")
	if strings.Contains(received, `"id":"`+strconv.FormatInt(id, 10)+`"`) {
		t.Fatalf("events stream leaked notification lifecycle id across libraries; got=%q", received)
	}
}

func TestEventsHandlerStreamRechecksSystemNotificationAudienceAfterAdminRevoked(t *testing.T) {
	t.Parallel()

	database := newEventsNotificationTestDB(t)
	ctx := context.Background()
	adminID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Events Notification Revoked Admin",
		Email:       "events-notification-revoked-admin@example.test",
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating admin: %v", err)
	}
	seedEventsNotificationInstanceAdmin(t, database, adminID)

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	notificationSvc := services.NewNotificationService(
		db.NewNotificationRepository(database),
		db.NewLibraryMembershipRepository(database),
		nil, nil,
		services.WithBus(bus),
	)
	handler := NewEventsHandler(bus, notificationSvc)
	server := newEventsNotificationTestServer(t, handler, &services.AuthPrincipal{
		User:          services.UserView{ID: adminID},
		InstanceAdmin: true,
	})
	t.Cleanup(server.Close)

	resp, frames := openEventsNotificationStream(t, server.URL+"/api/events")
	t.Cleanup(func() { _ = resp.Body.Close() })

	deleteEventsNotificationInstanceAdmin(t, database, adminID)
	id, err := notificationSvc.Create(ctx, &models.Notification{
		Type:     "info",
		Title:    "Must Not Leak After Admin Revoked",
		Category: "backup_failed",
	})
	if err != nil {
		t.Fatalf("Create(SYSTEM): %v", err)
	}
	bus.Publish(ctx, eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionStatus,
		eventbus.WithResource("book", "sentinel"),
	))

	received := readUntilFrameContaining(t, frames, "event: books")
	if strings.Contains(received, `"id":"`+strconv.FormatInt(id, 10)+`"`) {
		t.Fatalf("events stream leaked SYSTEM notification after admin revoke; got=%q", received)
	}
}

func TestEventsHandlerStreamRechecksLibraryNotificationAudienceAfterUserDisabled(t *testing.T) {
	t.Parallel()

	database := newEventsNotificationTestDB(t)
	ctx := context.Background()
	library := &models.Library{Name: "Events Notification Disabled User Library"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, library); err != nil {
		t.Fatalf("creating library: %v", err)
	}
	memberID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Events Notification Disabled User",
		Email:       "events-notification-disabled-user@example.test",
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating member: %v", err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
		LibraryID: library.ID,
		UserID:    memberID,
		Role:      models.InvitationRoleReader,
	}); err != nil {
		t.Fatalf("upserting membership: %v", err)
	}

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	notificationSvc := services.NewNotificationService(
		db.NewNotificationRepository(database),
		db.NewLibraryMembershipRepository(database),
		nil, nil,
		services.WithBus(bus),
	)
	handler := NewEventsHandler(bus, notificationSvc)
	server := newEventsNotificationTestServer(t, handler, &services.AuthPrincipal{
		User: services.UserView{ID: memberID},
	})
	t.Cleanup(server.Close)

	resp, frames := openEventsNotificationStream(t, server.URL+"/api/events")
	t.Cleanup(func() { _ = resp.Body.Close() })

	setEventsNotificationUserStatus(t, database, memberID, models.UserStatusDisabled)
	id, err := notificationSvc.Create(ctx, &models.Notification{
		Type:      "info",
		Title:     "Must Not Leak After User Disabled",
		Category:  "book_saved",
		LibraryID: &library.ID,
	})
	if err != nil {
		t.Fatalf("Create(library): %v", err)
	}
	bus.Publish(ctx, eventbus.MustNewEvent(
		eventbus.TopicBooks,
		eventbus.ActionStatus,
		eventbus.WithResource("book", "sentinel"),
	))

	received := readUntilFrameContaining(t, frames, "event: books")
	if strings.Contains(received, `"id":"`+strconv.FormatInt(id, 10)+`"`) {
		t.Fatalf("events stream leaked library notification after user disabled; got=%q", received)
	}
}

func TestEventsHandlerLogsNotificationVisibilityProbeFailures(t *testing.T) {
	t.Parallel()

	database := newEventsNotificationTestDB(t)
	ctx := context.Background()
	library := &models.Library{Name: "Events Notification Probe Failure Library"}
	if _, err := db.NewLibraryRepository(database).Create(ctx, library); err != nil {
		t.Fatalf("creating library: %v", err)
	}
	memberID, err := db.NewUserRepository(database).Create(ctx, &models.User{
		DisplayName: "Events Notification Probe Failure Member",
		Email:       "events-notification-probe-failure-member@example.test",
		Status:      models.UserStatusActive,
	})
	if err != nil {
		t.Fatalf("creating member: %v", err)
	}
	if err := db.NewLibraryMembershipRepository(database).Upsert(ctx, &models.LibraryMembership{
		LibraryID: library.ID,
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
	id, err := notificationSvc.Create(ctx, &models.Notification{
		Type:      "info",
		Title:     "Visibility probe failure should be logged",
		Category:  "book_saved",
		LibraryID: &library.ID,
	})
	if err != nil {
		t.Fatalf("Create(scoped): %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("closing db before visibility probe: %v", err)
	}

	e := echo.New()
	var logs bytes.Buffer
	e.Logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := e.NewContext(httptest.NewRequest(http.MethodGet, "/api/events", nil), httptest.NewRecorder())
	c.Set(authPrincipalContextKey, &services.AuthPrincipal{User: services.UserView{ID: memberID}})

	bus := eventbus.New()
	t.Cleanup(bus.Close)
	handler := NewEventsHandler(bus, notificationSvc)
	visible := handler.eventVisibleToPrincipal(c, eventbus.MustNewEvent(
		eventbus.TopicNotifications,
		eventbus.ActionCreated,
		eventbus.WithResource("notification", strconv.FormatInt(id, 10)),
	))
	if visible {
		t.Fatal("eventVisibleToPrincipal returned true after visibility probe failure")
	}
	logOutput := logs.String()
	if !strings.Contains(logOutput, "events stream: notification visibility check failed") {
		t.Fatalf("logger output %q does not include visibility probe failure message", logOutput)
	}
	if !strings.Contains(logOutput, "notification_id="+strconv.FormatInt(id, 10)) {
		t.Fatalf("logger output %q does not include notification id %d", logOutput, id)
	}
	if !strings.Contains(logOutput, "user_id="+strconv.FormatInt(memberID, 10)) {
		t.Fatalf("logger output %q does not include user id %d", logOutput, memberID)
	}
}

func newEventsNotificationTestDB(t *testing.T) *db.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "events-notifications.db")
	database, err := db.NewDB(dbPath, 1)
	if err != nil {
		t.Fatalf("NewDB: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := db.RunMigrations(context.Background(), database.Writer()); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	return database
}

func newEventsNotificationTestServer(t *testing.T, handler *EventsHandler, principal *services.AuthPrincipal) *httptest.Server {
	t.Helper()
	e := echo.New()
	e.HTTPErrorHandler = ErrorHandler
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			c.Set(authPrincipalContextKey, principal)
			return next(c)
		}
	})
	e.GET("/api/events", handler.Stream)
	return httptest.NewServer(e)
}

func openEventsNotificationStream(t *testing.T, url string) (*http.Response, <-chan string) {
	t.Helper()
	streamCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	resp, frames := testutil.OpenSSEStream(t, http.DefaultClient, req)
	testutil.WaitForSSEFrameContaining(t, frames, time.Second, "keepalive", "initial keepalive frame")
	return resp, frames
}

func readUntilNotificationEventID(t *testing.T, frames <-chan string, id string) string {
	t.Helper()
	return readUntilFrameContaining(t, frames, `"id":"`+id+`"`)
}

func readUntilFrameContaining(t *testing.T, frames <-chan string, needle string) string {
	t.Helper()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	var received strings.Builder
	for {
		select {
		case frame, ok := <-frames:
			if !ok {
				t.Fatalf("stream closed before frame containing %q arrived; got=%q", needle, received.String())
			}
			received.WriteString(frame)
			if strings.Contains(frame, needle) {
				return received.String()
			}
		case <-deadline.C:
			t.Fatalf("did not receive frame containing %q; got=%q", needle, received.String())
		}
	}
}

func seedEventsNotificationInstanceAdmin(t *testing.T, database *db.DB, userID int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO instance_admins (user_id, granted_by_user_id, bootstrap, granted_at)
		VALUES (?, NULL, 0, ?)
		ON CONFLICT(user_id) DO NOTHING`)
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; user id and timestamp are bound parameters
	if _, err := database.Writer().ExecContext(context.Background(), query, userID, models.Now()); err != nil {
		t.Fatalf("seeding instance admin user=%d: %v", userID, err)
	}
}

func deleteEventsNotificationInstanceAdmin(t *testing.T, database *db.DB, userID int64) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("DELETE FROM instance_admins WHERE user_id = ?")
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; user id is a bound parameter
	result, err := database.Writer().ExecContext(context.Background(), query, userID)
	if err != nil {
		t.Fatalf("deleting instance admin user=%d: %v", userID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("deleting instance admin RowsAffected: %v", err)
	}
	if affected != 1 {
		t.Fatalf("deleting instance admin affected = %d, want 1", affected)
	}
}

func setEventsNotificationUserStatus(t *testing.T, database *db.DB, userID int64, status string) {
	t.Helper()
	query := database.Dialect().RewritePlaceholders("UPDATE users SET status = ?, updated_at = ? WHERE id = ?")
	//#nosec G701 -- test-owned SQL passed through the fixed dialect placeholder rewriter; status and user id are bound parameters
	result, err := database.Writer().ExecContext(context.Background(), query, status, models.Now(), userID)
	if err != nil {
		t.Fatalf("setting user %d status to %q: %v", userID, status, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		t.Fatalf("setting user status RowsAffected: %v", err)
	}
	if affected != 1 {
		t.Fatalf("setting user status affected = %d, want 1", affected)
	}
}

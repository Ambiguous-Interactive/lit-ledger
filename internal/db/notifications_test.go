package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

// seedNotificationTestUser inserts a real user row so the per-user
// notification_read_state FK is satisfiable, returning its id.
func seedNotificationTestUser(t *testing.T, database *DB, displayName string) int64 {
	t.Helper()
	query := database.Dialect().RewritePlaceholders(`
		INSERT INTO users (display_name, email, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id`)
	var id int64
	if err := database.Writer().QueryRowContext(context.Background(), query,
		displayName, displayName+"@notification.test", "active",
		time.Now().UnixMilli(), time.Now().UnixMilli(),
	).Scan(&id); err != nil {
		t.Fatalf("seeding notification test user %q: %v", displayName, err)
	}
	return id
}

func TestNotificationRepositoryCRUD(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewNotificationRepository(database)
	ctx := context.Background()
	userID := seedNotificationTestUser(t, database, "CRUD User")

	t.Run("create and get by id", func(t *testing.T) {
		t.Parallel()

		n := &models.Notification{
			Type:     "info",
			Title:    "Book saved",
			Body:     "Your book was saved successfully.",
			Category: "book_saved",
			Metadata: `{"bookId":42}`,
		}

		id, err := repo.Create(ctx, n)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}
		if id <= 0 {
			t.Errorf("Create() returned id = %d, want > 0", id)
		}
		if n.ID != id {
			t.Errorf("notification.ID = %d, want %d", n.ID, id)
		}
		if n.CreatedAt.Time.IsZero() {
			t.Error("notification.CreatedAt should not be zero")
		}

		got, err := repo.GetByID(ctx, userID, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.Type != "info" {
			t.Errorf("got.Type = %q, want %q", got.Type, "info")
		}
		if got.Title != "Book saved" {
			t.Errorf("got.Title = %q, want %q", got.Title, "Book saved")
		}
		if got.Body != "Your book was saved successfully." {
			t.Errorf("got.Body = %q, want %q", got.Body, "Your book was saved successfully.")
		}
		if got.Category != "book_saved" {
			t.Errorf("got.Category = %q, want %q", got.Category, "book_saved")
		}
		if got.IsRead {
			t.Error("got.IsRead = true, want false")
		}
		if got.Metadata != `{"bookId":42}` {
			t.Errorf("got.Metadata = %q, want %q", got.Metadata, `{"bookId":42}`)
		}
	})

	t.Run("get not found", func(t *testing.T) {
		t.Parallel()

		_, err := repo.GetByID(ctx, userID, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("list all", func(t *testing.T) {
		t.Parallel()

		listDB := newTestDBWithMigrations(t)
		listRepo := NewNotificationRepository(listDB)
		listUser := seedNotificationTestUser(t, listDB, "List User")

		for i := 0; i < 5; i++ {
			n := &models.Notification{
				Type:     "info",
				Title:    "Test notification",
				Category: "book_saved",
			}
			if _, err := listRepo.Create(ctx, n); err != nil {
				t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
			}
		}

		notifications, total, err := listRepo.List(ctx, listUser, 10, 0, false)
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if len(notifications) != 5 {
			t.Errorf("List() returned %d notifications, want 5", len(notifications))
		}
		if total != 5 {
			t.Errorf("List() total = %d, want 5", total)
		}
	})

	t.Run("list with pagination", func(t *testing.T) {
		t.Parallel()

		pagDB := newTestDBWithMigrations(t)
		pagRepo := NewNotificationRepository(pagDB)
		pagUser := seedNotificationTestUser(t, pagDB, "Pagination User")

		for i := 0; i < 5; i++ {
			n := &models.Notification{
				Type:     "info",
				Title:    "Test notification",
				Category: "book_saved",
			}
			if _, err := pagRepo.Create(ctx, n); err != nil {
				t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
			}
		}

		tests := []struct {
			name      string
			limit     int
			offset    int
			wantCount int
			wantTotal int
		}{
			{name: "all records", limit: 10, offset: 0, wantCount: 5, wantTotal: 5},
			{name: "first page", limit: 2, offset: 0, wantCount: 2, wantTotal: 5},
			{name: "second page", limit: 2, offset: 2, wantCount: 2, wantTotal: 5},
			{name: "last page", limit: 2, offset: 4, wantCount: 1, wantTotal: 5},
			{name: "beyond range", limit: 10, offset: 10, wantCount: 0, wantTotal: 5},
		}

		for _, tc := range tests {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				records, total, err := pagRepo.List(ctx, pagUser, tc.limit, tc.offset, false)
				if err != nil {
					t.Fatalf("List(%d, %d) returned unexpected error: %v", tc.limit, tc.offset, err)
				}
				if len(records) != tc.wantCount {
					t.Errorf("List(%d, %d) returned %d records, want %d", tc.limit, tc.offset, len(records), tc.wantCount)
				}
				if total != tc.wantTotal {
					t.Errorf("List(%d, %d) total = %d, want %d", tc.limit, tc.offset, total, tc.wantTotal)
				}
			})
		}
	})

	t.Run("list unread only per user", func(t *testing.T) {
		t.Parallel()

		unreadDB := newTestDBWithMigrations(t)
		unreadRepo := NewNotificationRepository(unreadDB)
		unreadUser := seedNotificationTestUser(t, unreadDB, "Unread User")

		for i := 0; i < 3; i++ {
			n := &models.Notification{
				Type:     "info",
				Title:    "Test notification",
				Category: "book_saved",
			}
			if _, err := unreadRepo.Create(ctx, n); err != nil {
				t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
			}
		}

		notifications, _, err := unreadRepo.List(ctx, unreadUser, 10, 0, false)
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if err := unreadRepo.MarkAsRead(ctx, unreadUser, notifications[0].ID); err != nil {
			t.Fatalf("MarkAsRead() returned unexpected error: %v", err)
		}

		unread, total, err := unreadRepo.List(ctx, unreadUser, 10, 0, true)
		if err != nil {
			t.Fatalf("List(unreadOnly) returned unexpected error: %v", err)
		}
		if len(unread) != 2 {
			t.Errorf("List(unreadOnly) returned %d notifications, want 2", len(unread))
		}
		if total != 2 {
			t.Errorf("List(unreadOnly) total = %d, want 2", total)
		}
	})

	t.Run("unread count per user", func(t *testing.T) {
		t.Parallel()

		countDB := newTestDBWithMigrations(t)
		countRepo := NewNotificationRepository(countDB)
		countUser := seedNotificationTestUser(t, countDB, "Count User")

		for i := 0; i < 4; i++ {
			n := &models.Notification{
				Type:     "info",
				Title:    "Test notification",
				Category: "book_saved",
			}
			if _, err := countRepo.Create(ctx, n); err != nil {
				t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
			}
		}

		count, err := countRepo.UnreadCount(ctx, countUser)
		if err != nil {
			t.Fatalf("UnreadCount() returned unexpected error: %v", err)
		}
		if count != 4 {
			t.Errorf("UnreadCount() = %d, want 4", count)
		}

		notifications, _, _ := countRepo.List(ctx, countUser, 10, 0, false)
		if err := countRepo.MarkAsRead(ctx, countUser, notifications[0].ID); err != nil {
			t.Fatalf("MarkAsRead() returned unexpected error: %v", err)
		}

		count, err = countRepo.UnreadCount(ctx, countUser)
		if err != nil {
			t.Fatalf("UnreadCount() returned unexpected error: %v", err)
		}
		if count != 3 {
			t.Errorf("UnreadCount() = %d, want 3", count)
		}
	})

	t.Run("mark as read per user", func(t *testing.T) {
		t.Parallel()

		n := &models.Notification{
			Type:     "success",
			Title:    "Import complete",
			Category: "import_complete",
		}
		id, err := repo.Create(ctx, n)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		if err := repo.MarkAsRead(ctx, userID, id); err != nil {
			t.Fatalf("MarkAsRead() returned unexpected error: %v", err)
		}
		// Idempotent second call.
		if err := repo.MarkAsRead(ctx, userID, id); err != nil {
			t.Fatalf("MarkAsRead() repeated returned unexpected error: %v", err)
		}

		got, err := repo.GetByID(ctx, userID, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if !got.IsRead {
			t.Error("got.IsRead = false, want true")
		}
	})

	t.Run("mark as read not found", func(t *testing.T) {
		t.Parallel()

		err := repo.MarkAsRead(ctx, userID, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("MarkAsRead() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("mark all as read per user", func(t *testing.T) {
		t.Parallel()

		markAllDB := newTestDBWithMigrations(t)
		markAllRepo := NewNotificationRepository(markAllDB)
		markAllUser := seedNotificationTestUser(t, markAllDB, "MarkAll User")

		for i := 0; i < 3; i++ {
			n := &models.Notification{
				Type:     "warning",
				Title:    "Test",
				Category: "book_saved",
			}
			if _, err := markAllRepo.Create(ctx, n); err != nil {
				t.Fatalf("Create() #%d returned unexpected error: %v", i, err)
			}
		}

		if err := markAllRepo.MarkAllAsRead(ctx, markAllUser); err != nil {
			t.Fatalf("MarkAllAsRead() returned unexpected error: %v", err)
		}

		count, err := markAllRepo.UnreadCount(ctx, markAllUser)
		if err != nil {
			t.Fatalf("UnreadCount() returned unexpected error: %v", err)
		}
		if count != 0 {
			t.Errorf("UnreadCount() = %d, want 0", count)
		}
	})

	t.Run("hide for user", func(t *testing.T) {
		t.Parallel()

		delDB := newTestDBWithMigrations(t)
		delRepo := NewNotificationRepository(delDB)
		delUser := seedNotificationTestUser(t, delDB, "Delete User")
		otherUser := seedNotificationTestUser(t, delDB, "Delete Other User")

		n := &models.Notification{
			Type:     "error",
			Title:    "Backup failed",
			Category: "backup_failed",
		}
		id, err := delRepo.Create(ctx, n)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		if err := delRepo.HideForUser(ctx, delUser, id); err != nil {
			t.Fatalf("HideForUser() returned unexpected error: %v", err)
		}

		_, err = delRepo.GetByID(ctx, delUser, id)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID() after HideForUser error = %v, want ErrNotFound", err)
		}
		if _, err := delRepo.GetByID(ctx, otherUser, id); err != nil {
			t.Fatalf("GetByID(other user) after HideForUser returned error: %v", err)
		}
	})

	t.Run("hide for user not found", func(t *testing.T) {
		t.Parallel()

		err := repo.HideForUser(ctx, userID, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("HideForUser() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("global delete", func(t *testing.T) {
		t.Parallel()

		delDB := newTestDBWithMigrations(t)
		delRepo := NewNotificationRepository(delDB)
		delUser := seedNotificationTestUser(t, delDB, "Global Delete User")

		id, err := delRepo.Create(ctx, &models.Notification{Type: "error", Title: "Backup failed", Category: "backup_failed"})
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}
		if err := delRepo.DeleteGlobal(ctx, id); err != nil {
			t.Fatalf("DeleteGlobal() returned unexpected error: %v", err)
		}
		_, err = delRepo.GetByID(ctx, delUser, id)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID() after DeleteGlobal error = %v, want ErrNotFound", err)
		}
		if err := delRepo.DeleteGlobal(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("DeleteGlobal() repeated error = %v, want ErrNotFound", err)
		}
	})

	t.Run("delete older than", func(t *testing.T) {
		t.Parallel()

		olderDB := newTestDBWithMigrations(t)
		olderRepo := NewNotificationRepository(olderDB)
		olderUser := seedNotificationTestUser(t, olderDB, "Older User")

		oldTime := models.FromUnixMilli(time.Now().Add(-48 * time.Hour).UnixMilli())
		_, err := olderDB.Writer().ExecContext(ctx,
			`INSERT INTO notifications (type, title, category, is_read, created_at)
			VALUES (?, ?, ?, ?, ?)`,
			"info", "Old notification", "book_saved", 0, oldTime)
		if err != nil {
			t.Fatalf("inserting old notification: %v", err)
		}

		n := &models.Notification{
			Type:     "info",
			Title:    "Recent notification",
			Category: "book_saved",
		}
		if _, err := olderRepo.Create(ctx, n); err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		cutoff := models.FromUnixMilli(time.Now().Add(-24 * time.Hour).UnixMilli())
		deleted, err := olderRepo.DeleteOlderThan(ctx, cutoff)
		if err != nil {
			t.Fatalf("DeleteOlderThan() returned unexpected error: %v", err)
		}
		if deleted != 1 {
			t.Errorf("DeleteOlderThan() deleted = %d, want 1", deleted)
		}

		notifications, total, err := olderRepo.List(ctx, olderUser, 10, 0, false)
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if total != 1 {
			t.Errorf("List() total = %d, want 1", total)
		}
		if len(notifications) != 1 {
			t.Errorf("List() returned %d notifications, want 1", len(notifications))
		}
	})

	t.Run("optional fields empty", func(t *testing.T) {
		t.Parallel()

		n := &models.Notification{
			Type:     "info",
			Title:    "Minimal notification",
			Category: "book_saved",
		}

		id, err := repo.Create(ctx, n)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		got, err := repo.GetByID(ctx, userID, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if got.Body != "" {
			t.Errorf("got.Body = %q, want empty", got.Body)
		}
		if got.Metadata != "" {
			t.Errorf("got.Metadata = %q, want empty", got.Metadata)
		}
	})
}

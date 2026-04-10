package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/models"
)

func TestNotificationRepositoryCRUD(t *testing.T) {
	t.Parallel()

	database := newTestDBWithMigrations(t)
	repo := NewNotificationRepository(database)
	ctx := context.Background()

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

		got, err := repo.GetByID(ctx, id)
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

		_, err := repo.GetByID(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("list all", func(t *testing.T) {
		t.Parallel()

		listDB := newTestDBWithMigrations(t)
		listRepo := NewNotificationRepository(listDB)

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

		notifications, total, err := listRepo.List(ctx, 10, 0, false)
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
			{
				name:      "all records",
				limit:     10,
				offset:    0,
				wantCount: 5,
				wantTotal: 5,
			},
			{
				name:      "first page",
				limit:     2,
				offset:    0,
				wantCount: 2,
				wantTotal: 5,
			},
			{
				name:      "second page",
				limit:     2,
				offset:    2,
				wantCount: 2,
				wantTotal: 5,
			},
			{
				name:      "last page",
				limit:     2,
				offset:    4,
				wantCount: 1,
				wantTotal: 5,
			},
			{
				name:      "beyond range",
				limit:     10,
				offset:    10,
				wantCount: 0,
				wantTotal: 5,
			},
		}

		for _, tc := range tests {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				records, total, err := pagRepo.List(ctx, tc.limit, tc.offset, false)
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

	t.Run("list unread only", func(t *testing.T) {
		t.Parallel()

		unreadDB := newTestDBWithMigrations(t)
		unreadRepo := NewNotificationRepository(unreadDB)

		// Create 3 notifications, mark 1 as read.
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

		// Mark the first one as read.
		notifications, _, err := unreadRepo.List(ctx, 10, 0, false)
		if err != nil {
			t.Fatalf("List() returned unexpected error: %v", err)
		}
		if err := unreadRepo.MarkAsRead(ctx, notifications[0].ID); err != nil {
			t.Fatalf("MarkAsRead() returned unexpected error: %v", err)
		}

		unread, total, err := unreadRepo.List(ctx, 10, 0, true)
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

	t.Run("unread count", func(t *testing.T) {
		t.Parallel()

		countDB := newTestDBWithMigrations(t)
		countRepo := NewNotificationRepository(countDB)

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

		count, err := countRepo.UnreadCount(ctx)
		if err != nil {
			t.Fatalf("UnreadCount() returned unexpected error: %v", err)
		}
		if count != 4 {
			t.Errorf("UnreadCount() = %d, want 4", count)
		}

		// Mark one as read and recheck.
		notifications, _, _ := countRepo.List(ctx, 10, 0, false)
		if err := countRepo.MarkAsRead(ctx, notifications[0].ID); err != nil {
			t.Fatalf("MarkAsRead() returned unexpected error: %v", err)
		}

		count, err = countRepo.UnreadCount(ctx)
		if err != nil {
			t.Fatalf("UnreadCount() returned unexpected error: %v", err)
		}
		if count != 3 {
			t.Errorf("UnreadCount() = %d, want 3", count)
		}
	})

	t.Run("mark as read", func(t *testing.T) {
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

		if err := repo.MarkAsRead(ctx, id); err != nil {
			t.Fatalf("MarkAsRead() returned unexpected error: %v", err)
		}

		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID() returned unexpected error: %v", err)
		}
		if !got.IsRead {
			t.Error("got.IsRead = false, want true")
		}
	})

	t.Run("mark as read not found", func(t *testing.T) {
		t.Parallel()

		err := repo.MarkAsRead(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("MarkAsRead() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("mark all as read", func(t *testing.T) {
		t.Parallel()

		markAllDB := newTestDBWithMigrations(t)
		markAllRepo := NewNotificationRepository(markAllDB)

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

		if err := markAllRepo.MarkAllAsRead(ctx); err != nil {
			t.Fatalf("MarkAllAsRead() returned unexpected error: %v", err)
		}

		count, err := markAllRepo.UnreadCount(ctx)
		if err != nil {
			t.Fatalf("UnreadCount() returned unexpected error: %v", err)
		}
		if count != 0 {
			t.Errorf("UnreadCount() = %d, want 0", count)
		}
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		delDB := newTestDBWithMigrations(t)
		delRepo := NewNotificationRepository(delDB)

		n := &models.Notification{
			Type:     "error",
			Title:    "Backup failed",
			Category: "backup_failed",
		}
		id, err := delRepo.Create(ctx, n)
		if err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		if err := delRepo.Delete(ctx, id); err != nil {
			t.Fatalf("Delete() returned unexpected error: %v", err)
		}

		_, err = delRepo.GetByID(ctx, id)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID() after delete error = %v, want ErrNotFound", err)
		}
	})

	t.Run("delete not found", func(t *testing.T) {
		t.Parallel()

		err := repo.Delete(ctx, 99999)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("Delete() error = %v, want ErrNotFound", err)
		}
	})

	t.Run("delete older than", func(t *testing.T) {
		t.Parallel()

		olderDB := newTestDBWithMigrations(t)
		olderRepo := NewNotificationRepository(olderDB)

		// Create an old notification by inserting directly.
		oldTime := models.FromUnixMilli(time.Now().Add(-48 * time.Hour).UnixMilli())
		_, err := olderDB.Writer().ExecContext(ctx,
			`INSERT INTO notifications (type, title, category, is_read, created_at)
			VALUES (?, ?, ?, ?, ?)`,
			"info", "Old notification", "book_saved", 0, oldTime)
		if err != nil {
			t.Fatalf("inserting old notification: %v", err)
		}

		// Create a recent notification through the repo.
		n := &models.Notification{
			Type:     "info",
			Title:    "Recent notification",
			Category: "book_saved",
		}
		if _, err := olderRepo.Create(ctx, n); err != nil {
			t.Fatalf("Create() returned unexpected error: %v", err)
		}

		// Delete notifications older than 24 hours ago.
		cutoff := models.FromUnixMilli(time.Now().Add(-24 * time.Hour).UnixMilli())
		deleted, err := olderRepo.DeleteOlderThan(ctx, cutoff)
		if err != nil {
			t.Fatalf("DeleteOlderThan() returned unexpected error: %v", err)
		}
		if deleted != 1 {
			t.Errorf("DeleteOlderThan() deleted = %d, want 1", deleted)
		}

		// Only the recent notification should remain.
		notifications, total, err := olderRepo.List(ctx, 10, 0, false)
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

		got, err := repo.GetByID(ctx, id)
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

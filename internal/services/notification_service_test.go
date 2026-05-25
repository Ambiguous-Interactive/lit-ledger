package services

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
)

// newTestNotificationService creates a NotificationService backed by a fresh test DB.
func newTestNotificationService(t *testing.T) *NotificationService {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "notification-svc-test.db")
	database, err := db.NewDB(dbPath, 1)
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

	repo := db.NewNotificationRepository(database)
	return NewNotificationService(repo, nil, nil)
}

func TestNotificationServiceValidation(t *testing.T) {
	t.Parallel()

	svc := newTestNotificationService(t)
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

	svc := newTestNotificationService(t)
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

	got, err := svc.GetByID(ctx, int64(1), id)
	if err != nil {
		t.Fatalf("GetByID() returned unexpected error: %v", err)
	}
	if got.Title != "Import complete" {
		t.Errorf("got.Title = %q, want %q", got.Title, "Import complete")
	}
}

func TestNotificationServiceSubscribeUnsubscribe(t *testing.T) {
	t.Parallel()

	svc := newTestNotificationService(t)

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

	svc := newTestNotificationService(t)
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

	svc := newTestNotificationService(t)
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

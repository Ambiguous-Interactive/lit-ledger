package services

import (
	"context"
	"log"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/wallstop/lit-ledger/internal/db"
	"github.com/wallstop/lit-ledger/internal/models"
	"github.com/wallstop/lit-ledger/internal/notifications"
)

// validCategories lists the allowed notification category values.
var validCategories = map[string]bool{
	"book_saved":           true,
	"import_complete":      true,
	"loan_overdue":         true,
	"loan_returned":        true,
	"backup_complete":      true,
	"backup_failed":        true,
	"calibre_sync":         true,
	"recommendation_ready": true,
	"ebook_ingested":       true,
}

// validNotificationTypes lists the allowed notification type values.
var validNotificationTypes = map[string]bool{
	"success": true,
	"error":   true,
	"warning": true,
	"info":    true,
}

// NotificationService manages notifications and SSE client subscriptions.
type NotificationService struct {
	repo         *db.NotificationRepository
	webPush      *notifications.WebPushService
	snsPush      *notifications.SNSService
	mu           sync.RWMutex
	clients      map[int64]chan *models.Notification
	nextClientID atomic.Int64
}

// NewNotificationService returns a NotificationService backed by the given repository.
// The optional webPush and snsPush parameters, when non-nil, cause newly created
// notifications to also be delivered via Web Push and AWS SNS respectively.
func NewNotificationService(repo *db.NotificationRepository, webPush *notifications.WebPushService, snsPush *notifications.SNSService) *NotificationService {
	return &NotificationService{
		repo:    repo,
		webPush: webPush,
		snsPush: snsPush,
		clients: make(map[int64]chan *models.Notification),
	}
}

// Create validates and persists a notification, then broadcasts it to all SSE clients.
func (s *NotificationService) Create(ctx context.Context, notification *models.Notification) (int64, error) {
	if notification.Title == "" {
		return 0, &ValidationError{Field: "title", Message: "is required"}
	}
	if !validNotificationTypes[notification.Type] {
		return 0, &ValidationError{Field: "type", Message: "must be one of: success, error, warning, info"}
	}
	if !validCategories[notification.Category] {
		return 0, &ValidationError{Field: "category", Message: "must be a valid notification category"}
	}

	id, err := s.repo.Create(ctx, notification)
	if err != nil {
		return 0, err
	}

	s.broadcast(notification)

	if s.webPush != nil {
		runAsyncNotificationSend("web push", func() error {
			return s.webPush.SendNotificationFromModel(context.Background(), notification)
		})
	}

	if s.snsPush != nil {
		runAsyncNotificationSend("sns push", func() error {
			return s.snsPush.SendNotificationFromModel(context.Background(), notification)
		})
	}

	return id, nil
}

// GetByID retrieves a notification by its ID.
func (s *NotificationService) GetByID(ctx context.Context, id int64) (*models.Notification, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns paginated notifications, optionally filtered to unread only.
func (s *NotificationService) List(ctx context.Context, limit, offset int, unreadOnly bool) ([]models.Notification, int, error) {
	return s.repo.List(ctx, limit, offset, unreadOnly)
}

// UnreadCount returns the number of unread notifications.
func (s *NotificationService) UnreadCount(ctx context.Context) (int, error) {
	return s.repo.UnreadCount(ctx)
}

// MarkAsRead marks a single notification as read.
func (s *NotificationService) MarkAsRead(ctx context.Context, id int64) error {
	return s.repo.MarkAsRead(ctx, id)
}

// MarkAllAsRead marks all unread notifications as read.
func (s *NotificationService) MarkAllAsRead(ctx context.Context) error {
	return s.repo.MarkAllAsRead(ctx)
}

// Delete removes a notification by ID.
func (s *NotificationService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

// DeleteOlderThan removes notifications created before the given time.
func (s *NotificationService) DeleteOlderThan(ctx context.Context, before models.UnixTime) (int64, error) {
	return s.repo.DeleteOlderThan(ctx, before)
}

// Subscribe registers a new SSE client and returns its ID and a read-only
// channel that will receive notifications.
func (s *NotificationService) Subscribe() (int64, <-chan *models.Notification) {
	clientID := s.nextClientID.Add(1)
	ch := make(chan *models.Notification, 64)

	s.mu.Lock()
	s.clients[clientID] = ch
	s.mu.Unlock()

	return clientID, ch
}

// Unsubscribe removes an SSE client and closes its channel.
func (s *NotificationService) Unsubscribe(clientID int64) {
	s.mu.Lock()
	if ch, ok := s.clients[clientID]; ok {
		delete(s.clients, clientID)
		close(ch)
	}
	s.mu.Unlock()
}

// broadcast sends a notification to all connected SSE clients. Slow clients
// that cannot receive immediately are skipped to prevent blocking.
func (s *NotificationService) broadcast(notification *models.Notification) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, ch := range s.clients {
		select {
		case ch <- notification:
		default:
			// Skip slow clients to avoid blocking.
		}
	}
}

func runAsyncNotificationSend(channel string, send func() error) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				log.Print(strconv.Quote(channel), " panic recovered: ", r, "\n", string(stack))
			}
		}()

		if err := send(); err != nil {
			log.Printf("%q send error: %v", channel, err)
		}
	}()
}
